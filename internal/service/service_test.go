package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/config"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/provider"
	"freeroute-hub/internal/router"
	"freeroute-hub/internal/store"
)

func newTestService() (*Service, *store.MemoryStore, *provider.SandboxAdapter) {
	cfg := config.Config{
		Mode: "sandbox", BaseURL: "http://127.0.0.1:20128",
		Headroom: 0.20, FallbackAttempts: 5, FallbackBudget: 30 * time.Second,
		ProbeTimeout: 8 * time.Second, BaselineMin: 3,
	}
	s := store.NewMemoryStore()
	store.SeedSandbox(s, cfg.BaseURL, "sandbox:key")
	a := provider.NewSandboxAdapter()
	return New(cfg, s, a), s, a
}

func TestPR01DualChannelProbeAndWritePrecondition(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			if r.Header.Get("X-Admin") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"version":"3.8.56"}`))
			return
		}
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	svc, _, _ := newTestService()
	svc.Adapter = provider.NewOmniRouteAdapter(srv.URL, "olx_test", "", "X-Admin", "/api/health", 2*time.Second)
	svc.Router.Adapter = svc.Adapter

	inst, err := svc.CreateInstance(domain.RoleAdmin, CreateInstanceInput{
		ID: "i2", Name: "测试实例", BaseURL: srv.URL, Region: "cn", ProxyKeyRef: "env:FR_PROXY_KEY",
	})
	if err != nil {
		t.Fatalf("CreateInstance failed: %v", err)
	}
	probe, err := svc.ProbeInstance(context.Background(), inst.ID)
	if err != nil || !probe.WriteBlocked || probe.ErrorCode != apix.AdminAuthRequired {
		t.Fatalf("expected proxy-online/admin-unauthorized partial success, got %+v err=%v", probe, err)
	}
	inst = srvInstance(t, svc, inst.ID)
	if inst.State() != "代理在线/管理未登录" {
		t.Fatalf("unexpected instance state: %s", inst.State())
	}
	if _, err := svc.SaveCombo(domain.RoleAdmin, SaveComboInput{
		Name: "test", Strategy: "priority", Targets: []string{"zhipu/glm-4.6-flash"}, Confirm: true, InstanceID: inst.ID,
	}); err == nil {
		t.Fatal("management write must be blocked when admin channel unauthorized")
	}

	svc.Adapter = provider.NewOmniRouteAdapter(srv.URL, "olx_test", "secret", "X-Admin", "/api/health", 2*time.Second)
	probe2, err := svc.ProbeInstance(context.Background(), inst.ID)
	if err != nil || probe2.WriteBlocked || probe2.Instance.Version != "3.8.56" {
		t.Fatalf("expected dual online with version lock, got %+v err=%v", probe2, err)
	}
}

func srvInstance(t *testing.T, svc *Service, id string) domain.Instance {
	t.Helper()
	inst, ok := svc.Store.Instances()[id]
	if !ok {
		t.Fatal("instance missing")
	}
	return inst
}

func TestPR02CatalogFiltersTosAvoidAndOverseas(t *testing.T) {
	svc, s, _ := newTestService()
	res, err := svc.SyncCatalog(context.Background(), domain.RoleAdmin, "", "", "")
	if err != nil {
		t.Fatalf("SyncCatalog failed: %v", err)
	}
	if len(res.FilteredTosAvoid) == 0 {
		t.Fatal("tos: avoid endpoints must be excluded")
	}
	if len(res.FilteredRegion) == 0 {
		t.Fatal("overseas endpoints must be excluded for cn instance")
	}
	if _, ok := s.Endpoints()["catalog/kiro-forbidden"]; ok {
		t.Fatal("tos: avoid endpoint must not be ingested")
	}
	if len(res.PendingBalance) != 0 {
		t.Fatalf("sandbox balance reconciliation should promote candidates, got pending=%v", res.PendingBalance)
	}
	if ep := s.Endpoints()["zhipu/glm-4.6-flash"]; ep.Status != "available" {
		t.Fatalf("expected reconciled endpoint available, got %s", ep.Status)
	}
}

func TestPR03ComboValidationSnapshotRollbackIdempotency(t *testing.T) {
	svc, s, _ := newTestService()
	bad := SaveComboInput{
		Name: "bad", Strategy: "context-relay",
		Targets: []string{"local/no-tools"}, Confirm: true,
	}
	s.SaveEndpoint(domain.ModelEndpoint{
		ID: "local/no-tools", Provider: "local", ModelID: "no-tools",
		SupportsTools: false, ContextWindow: 32768, Status: "available", TosFlag: "ok", Region: "cn",
	})
	if _, err := svc.SaveCombo(domain.RoleAdmin, bad); err == nil {
		t.Fatal("no-tools target must be rejected for WorkBuddy combo")
	}
	if len(s.Snapshots("bad")) != 0 {
		t.Fatal("invalid combo must not create a snapshot")
	}

	in := SaveComboInput{
		Name: "workbuddy", Strategy: "context-relay",
		Targets: []string{"modelscope/qwen3-32b", "zhipu/glm-4.6-flash", "ollama/qwen3:14b"},
		Confirm: true, IdempotencyKey: "idem-1",
	}
	r1, err := svc.SaveCombo(domain.RoleAdmin, in)
	if err != nil {
		t.Fatalf("SaveCombo failed: %v", err)
	}
	r2, err := svc.SaveCombo(domain.RoleAdmin, in)
	if err != nil || !r2.Idempotent || r2.Snapshot.ID != r1.Snapshot.ID {
		t.Fatalf("same idempotency key must produce one snapshot, got %+v err=%v", r2, err)
	}
	snaps := s.Snapshots("workbuddy")
	if len(snaps) != 2 {
		t.Fatalf("expected initial + new snapshot, got %d", len(snaps))
	}
	rollbackSnap := snaps[1].ID
	rb, err := svc.RollbackCombo(domain.RoleAdmin, RollbackComboInput{Name: "workbuddy", SnapshotID: rollbackSnap})
	if err != nil || rb.Combo.Targets[0] != "zhipu/glm-4.6-flash" {
		t.Fatalf("rollback failed: %+v err=%v", rb, err)
	}
	if _, err := svc.SaveCombo(domain.RoleViewer, in); apix.AsAppError(err) == nil || apix.AsAppError(err).Code != apix.PermissionDenied {
		t.Fatalf("Viewer write must be denied, got %v", err)
	}
	locked := SaveComboInput{
		Name: "eval-locked", Strategy: "priority",
		Targets: []string{"zhipu/glm-4.6-flash"}, Confirm: true,
	}
	if _, err := svc.SaveCombo(domain.RoleAdmin, locked); err != nil {
		t.Fatalf("save single-model combo failed: %v", err)
	}
	c, err := svc.SetComboFreeze(domain.RoleEvalOwner, "eval-locked", true, "")
	if err != nil || c.Status != domain.ComboFrozen {
		t.Fatalf("Eval Owner freeze failed: %+v err=%v", c, err)
	}
	locked.ExpectedVersion = c.Version
	if _, err := svc.SaveCombo(domain.RoleAdmin, locked); apix.AsAppError(err) == nil || apix.AsAppError(err).Code != apix.ComboFrozen {
		t.Fatalf("frozen combo must reject edits, got %v", err)
	}
}

func TestPR05WorkBuddyDualPointingSelfCheck(t *testing.T) {
	svc, _, _ := newTestService()
	gw := "http://127.0.0.1:20128/v1"
	res := svc.WorkBuddySelfCheck(domain.RoleMember, WorkBuddyCheckInput{
		GatewayBaseURL: gw, MainBaseURL: gw, MainModelID: "workbuddy",
		AuxiliaryBaseURL: "https://official.example/v1", AuxiliaryModelID: "official",
	})
	if res.Status != "待修复" {
		t.Fatalf("expected 待修复 when auxiliary model not pointed to gateway, got %+v", res)
	}
	res2 := svc.WorkBuddySelfCheck(domain.RoleMember, WorkBuddyCheckInput{
		GatewayBaseURL: gw, MainBaseURL: gw, MainModelID: "workbuddy",
		AuxiliaryBaseURL: gw, AuxiliaryModelID: "workbuddy", AuxiliaryUsageSeen: true,
	})
	if res2.Status != "已接入" {
		t.Fatalf("expected 已接入 for dual pointing, got %+v", res2)
	}
}

func TestPR06DoctorFourMandatoryChecksAndBillingRedLine(t *testing.T) {
	svc, _, _ := newTestService()
	res, err := svc.RunDoctor(context.Background(), domain.RoleAdmin, "", "workbuddy")
	if err != nil {
		t.Fatalf("RunDoctor failed: %v", err)
	}
	if len(res.Report.Checks) != 5 || res.Report.Status == "block" || res.Report.BillingDelta != 0 {
		t.Fatalf("expected 5 checks without blocking/billing, got %+v", res.Report)
	}
	names := map[string]string{}
	for _, c := range res.Report.Checks {
		names[c.Name] = c.Status
	}
	if names["① 低额度/429 主动切换"] != "green" || names["② 首字节后中断行为"] != "yellow" {
		t.Fatalf("unexpected mandatory check results: %+v", names)
	}

	// Simulate billing during a request, then doctor check ④ must turn red and isolate.
	_, _ = svc.Router.Execute(context.Background(), routeRequest("billing:1"))
	doctor2, err := svc.RunDoctor(context.Background(), domain.RoleAdmin, "", "workbuddy")
	if err != nil {
		t.Fatalf("second RunDoctor failed: %v", err)
	}
	if doctor2.Report.Status != "block" {
		t.Fatalf("billing must block doctor report, got %+v", doctor2.Report)
	}
}

func TestPR07SnippetCompatAndMasking(t *testing.T) {
	svc, _, _ := newTestService()
	dsh, err := svc.GenerateSnippet(domain.RoleMember, SnippetInput{Client: "dsh", ComboName: "workbuddy", Key: "olx_secret123456"})
	if err != nil {
		t.Fatalf("GenerateSnippet failed: %v", err)
	}
	for _, want := range []string{
		"maxTokensField: max_tokens", "supportsDeveloperRole: false",
		"thinkingFormat: deepseek", "supportsMidConvoToolChanges: true", "reasoningEfforts",
	} {
		if !strings.Contains(dsh.Snippet, want) {
			t.Fatalf("dsh snippet missing %q: %s", want, dsh.Snippet)
		}
	}
	if strings.Contains(dsh.Snippet, "olx_secret123456") || !dsh.Masked {
		t.Fatal("key must be masked by default")
	}
	if _, err := svc.GenerateSnippet(domain.RoleViewer, SnippetInput{Client: "dsh", ComboName: "workbuddy", RevealKey: true}); apix.AsAppError(err) == nil || apix.AsAppError(err).Code != apix.PermissionDenied {
		t.Fatalf("Viewer reveal key must be denied, got %v", err)
	}
	if _, err := svc.GenerateSnippet(domain.RoleAdmin, SnippetInput{Client: "feishu", ComboName: "auto"}); err == nil {
		t.Fatal("office platform must not use full auto combo (R-07)")
	}
}

func TestPR08AttributionCountsMultiHopOnceAndPoolDedup(t *testing.T) {
	svc, s, sb := newTestService()
	sb.ResetAttempts()
	svc.Router.Now = func() time.Time { return time.Now() }
	_, err := svc.Router.Execute(context.Background(), routeRequest("429_first:1"))
	if err != nil {
		t.Fatalf("routing failed: %v", err)
	}
	view := svc.UsageView()
	if view.TotalRequests != 1 || len(view.Rows) != 1 || view.Rows[0].Model != "modelscope/qwen3-32b" {
		t.Fatalf("expected 1 request attributed to actual model, got %+v", view)
	}
	shared := 0
	for _, p := range view.Pools {
		if p.PoolID == "pool-cn-shared-daily" && len(p.SharedBy) == 2 {
			shared++
		}
	}
	if shared != 1 {
		t.Fatalf("expected single deduplicated shared pool, got %+v", view.Pools)
	}
	if len(s.SwitchEvents()) == 0 {
		t.Fatal("expected switch events derived from trace")
	}
}

func TestPR09BalanceReconcileIsolationAndAdminRestore(t *testing.T) {
	svc, s, sb := newTestService()
	sb.SetBalance("zhipu", 100)
	_, _ = svc.Router.Execute(context.Background(), routeRequest("billing:1"))
	rec, err := svc.Reconcile(context.Background(), domain.RoleAdmin, "zhipu/glm-4.6-flash")
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}
	if !rec.Isolated || rec.Delta >= 0 {
		t.Fatalf("expected billing isolation with negative delta, got %+v", rec)
	}
	if ep := s.Endpoints()["zhipu/glm-4.6-flash"]; ep.Status != "isolated" {
		t.Fatalf("expected endpoint isolated, got %s", ep.Status)
	}
	if len(svc.Alerts()) == 0 {
		t.Fatal("expected billing alert")
	}
	if _, err := svc.RestoreEndpoint(context.Background(), domain.RoleViewer, "zhipu/glm-4.6-flash"); apix.AsAppError(err) == nil || apix.AsAppError(err).Code != apix.PermissionDenied {
		t.Fatalf("Viewer restore must be denied, got %v", err)
	}
	restored, err := svc.RestoreEndpoint(context.Background(), domain.RoleAdmin, "zhipu/glm-4.6-flash")
	if err != nil || restored.Status != "available" {
		t.Fatalf("Admin restore failed: %+v err=%v", restored, err)
	}
}

func TestPR10BaselineMarksUnverifiedTos(t *testing.T) {
	svc, _, _ := newTestService()
	base := svc.BuildBaseline()
	if len(base.Entries) == 0 {
		t.Fatal("expected baseline entries")
	}
	for _, e := range base.Entries {
		if e.Verified {
			t.Fatalf("sandbox simulated endpoint must not claim verified ToS: %+v", e)
		}
		if e.ToSStatus != "待验证" && !strings.Contains(e.ToSStatus, "avoid") {
			t.Fatalf("unverified endpoint must be marked 待验证, got %+v", e)
		}
	}
}

// TestPR01InstanceDisableAndStateMachine verifies the enable/disable transition
// and that writes are blocked when an instance is disabled (PR-01 state matrix).
func TestPR01InstanceDisableAndStateMachine(t *testing.T) {
	svc, s, _ := newTestService()
	inst := srvInstance(t, svc, "cn-main")
	if inst.Disabled {
		t.Fatal("seeded instance must start enabled")
	}
	if inst.State() != "双通道在线" {
		t.Fatalf("expected 双通道在线, got %s", inst.State())
	}

	// Admin disables the instance.
	disabled, err := svc.SetInstanceDisabled(domain.RoleAdmin, "cn-main", true)
	if err != nil {
		t.Fatalf("SetInstanceDisabled(true) failed: %v", err)
	}
	if !disabled.Disabled || disabled.State() != "停用" {
		t.Fatalf("expected 停用 state, got disabled=%v state=%s", disabled.Disabled, disabled.State())
	}

	// A management write (e.g. save combo) must now be blocked.
	if _, err := svc.SaveCombo(domain.RoleAdmin, SaveComboInput{
		Name: "workbuddy", Strategy: "context-relay",
		Targets: []string{"zhipu/glm-4.6-flash"}, Confirm: true, InstanceID: "cn-main",
	}); err == nil {
		t.Fatal("combo save must be blocked when instance disabled")
	}

	// Viewer cannot disable.
	if _, err := svc.SetInstanceDisabled(domain.RoleViewer, "cn-main", false); apix.AsAppError(err) == nil ||
		apix.AsAppError(err).Code != apix.PermissionDenied {
		t.Fatalf("Viewer disable must be denied, got %v", err)
	}

	// Admin re-enables.
	reEnabled, err := svc.SetInstanceDisabled(domain.RoleAdmin, "cn-main", false)
	if err != nil || reEnabled.Disabled {
		t.Fatalf("SetInstanceDisabled(false) failed: %+v err=%v", reEnabled, err)
	}
	if reEnabled.State() != "双通道在线" {
		t.Fatalf("expected 双通道在线 after re-enable, got %s", reEnabled.State())
	}

	// Audit trail should record both transitions.
	acts := map[string]int{}
	for _, a := range svc.Audits() {
		acts[a.Action]++
	}
	if acts["instance_disabled_changed"] < 2 {
		t.Fatalf("expected 2 instance_disabled_changed audit entries, got %v", acts)
	}
	_ = s
}

// TestPR04FallbackAttemptsBounded verifies that FR_FALLBACK_MAX_ATTEMPTS caps the
// number of hops even when the chain is longer (PR-04: fallback 最多 5 跳).
func TestPR04FallbackAttemptsBounded(t *testing.T) {
	svc, _, sb := newTestService()
	// Update both the service Cfg and the Router's copy (Router holds a value copy).
	svc.Cfg.FallbackAttempts = 2
	svc.Router.Cfg.FallbackAttempts = 2
	sb.ResetAttempts()

	// Make every candidate return 429 (429_first:99 covers the full chain of 4).
	// With maxAttempts=2, we should see at most 2 hops before giving up.
	_, err := svc.Router.Execute(context.Background(), router.RouteRequest{
		RequestID:      "req-bounded",
		ClientPlatform: "workbuddy",
		RequestedModel: "workbuddy",
		Messages:       []provider.Message{{Role: "user", Content: "测试边界"}},
		Scenario:       "429_first:99", // every attempt returns 429
	})
	// err is expected because we run out of attempts.
	if err == nil {
		t.Fatal("expected exhaustion with bounded attempts")
	}
	traces := svc.Store.Traces()
	if len(traces) == 0 {
		t.Fatal("expected a trace to be persisted")
	}
	last := traces[len(traces)-1]
	if len(last.Hops) > 2 {
		t.Fatalf("expected at most 2 hops with FallbackAttempts=2, got %d", len(last.Hops))
	}
}

func routeRequest(scenario string) router.RouteRequest {
	return router.RouteRequest{
		RequestID: "req-service-" + scenario, ClientPlatform: "workbuddy", RequestedModel: "workbuddy",
		Messages: []provider.Message{{Role: "user", Content: "继续上一轮任务"}}, Stream: true, Scenario: scenario,
	}
}
