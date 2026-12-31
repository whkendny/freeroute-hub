package router

import (
	"context"
	"testing"
	"time"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/config"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/provider"
	"freeroute-hub/internal/store"
)

func newTestRouter() (*Router, *store.MemoryStore, *provider.SandboxAdapter) {
	cfg := config.Config{
		Headroom: 0.20, FallbackAttempts: 5, FallbackBudget: 30 * time.Second,
		ProbeTimeout: 8 * time.Second, SessionTTL: 30 * time.Minute,
	}
	s := store.NewMemoryStore()
	store.SeedSandbox(s, "http://127.0.0.1:20128", "sandbox:key")
	a := provider.NewSandboxAdapter()
	return New(cfg, s, a), s, a
}

func baseRequest() RouteRequest {
	return RouteRequest{
		RequestID: "req-test-1", ClientPlatform: "workbuddy", RequestedModel: "workbuddy",
		Messages: []provider.Message{{Role: "user", Content: "请总结上一轮任务并继续"}},
		Stream:   true,
	}
}

func TestPR04PreFirstByteFailoverWithHandoffAndAttribution(t *testing.T) {
	r, s, sb := newTestRouter()
	sb.ResetAttempts()
	req := baseRequest()
	req.Scenario = "429_first:1"

	res, err := r.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("expected successful failover, got %v", err)
	}
	if res.Trace.Status != "success" || res.Trace.FinalModel != "modelscope/qwen3-32b" {
		t.Fatalf("expected actual responding model modelscope/qwen3-32b, got %+v", res.Trace)
	}
	if len(res.Trace.Hops) != 2 || res.Trace.Hops[0].StatusCode != 429 {
		t.Fatalf("expected 2 hops with first 429, got %+v", res.Trace.Hops)
	}
	if res.Trace.Hops[1].HandoffChars <= 0 {
		t.Fatalf("expected context-relay handoff chars on second hop, got %+v", res.Trace.Hops[1])
	}
	if len(res.Switches) < 1 || res.Switches[0].Trigger != "429" || !res.Switches[0].FirstByteBefore {
		t.Fatalf("expected pre-first-byte 429 switch event, got %+v", res.Switches)
	}
	if res.Trace.AttributionSource != "X-OmniRoute-Model" {
		t.Fatal("attribution must be actual responding model")
	}
	if len(s.Traces()) != 1 {
		t.Fatalf("multi-hop request must count once, got %d traces", len(s.Traces()))
	}
}

func TestPR04MidstreamFailureNeverClaimsSeamless(t *testing.T) {
	r, s, sb := newTestRouter()
	sb.ResetAttempts()
	req := baseRequest()
	req.Scenario = "midstream"
	res, err := r.Execute(context.Background(), req)
	if err == nil {
		t.Fatal("midstream failure must not be reported as success")
	}
	if res.Trace.Status != "stream_error" || res.Trace.ErrorCode != "MIDSTREAM_ERROR" {
		t.Fatalf("expected stream_error trace, got %+v", res.Trace)
	}
	if len(res.Trace.Hops) != 1 || res.Trace.Hops[0].FirstByteBefore {
		t.Fatalf("expected no failover after first byte, got %+v", res.Trace.Hops)
	}
	found := false
	for _, ev := range res.Switches {
		if ev.Trigger == "midstream" && !ev.FirstByteBefore && ev.ToModel == "—" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected honest midstream switch event with firstByteBefore=false, got %+v", res.Switches)
	}
	if len(s.Traces()) != 1 {
		t.Fatal("failed request should still be traced")
	}
}

func TestR03ProactiveHeadroomDowngrade(t *testing.T) {
	r, s, _ := newTestRouter()
	// Drain first target's pool below threshold before any upstream call.
	p := s.Pools()["pool-zhipu-daily"]
	p.Used = 19_500_000
	s.SavePool(p)
	res, err := r.Execute(context.Background(), baseRequest())
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if res.Trace.FinalModel != "modelscope/qwen3-32b" {
		t.Fatalf("expected proactive downgrade to modelscope/qwen3-32b, got %q", res.Trace.FinalModel)
	}
	proactive := false
	for _, ev := range res.Switches {
		if ev.Trigger == "proactive_headroom" && ev.FirstByteBefore {
			proactive = true
		}
	}
	if !proactive {
		t.Fatalf("expected proactive_headroom switch event, got %+v", res.Switches)
	}
	if len(res.Trace.Hops) != 1 {
		t.Fatalf("proactive switch should avoid hitting low-headroom target, got %d hops", len(res.Trace.Hops))
	}
}

func TestFrozenComboForbidsFailover(t *testing.T) {
	r, s, sb := newTestRouter()
	sb.ResetAttempts()
	c := s.Combos()["workbuddy"]
	c.Targets = []string{"zhipu/glm-4.6-flash"}
	c.Status = domain.ComboFrozen
	s.SaveCombo(c)
	req := baseRequest()
	req.Scenario = "429_first:1"
	_, err := r.Execute(context.Background(), req)
	if err == nil {
		t.Fatal("frozen combo must fail instead of switching on 429")
	}
	if ae := apix.AsAppError(err); ae == nil || ae.Code != apix.UpstreamExhausted {
		t.Fatalf("expected UPSTREAM_EXHAUSTED, got %v", err)
	}
	if len(s.SwitchEvents()) != 0 {
		t.Fatalf("frozen combo must produce zero switch events, got %+v", s.SwitchEvents())
	}
}

func TestDshMinContextValidation(t *testing.T) {
	r, s, _ := newTestRouter()
	c := s.Combos()["workbuddy"]
	c.Targets = []string{"siliconflow/qwen3-8b"} // 32768 < 98304
	s.SaveCombo(c)
	req := baseRequest()
	req.ClientPlatform = "dsh"
	_, err := r.Execute(context.Background(), req)
	if err == nil {
		t.Fatal("dsh request must reject target with context < 98304")
	}
}
