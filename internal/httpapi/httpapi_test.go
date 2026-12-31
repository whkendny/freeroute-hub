package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/config"
	"freeroute-hub/internal/provider"
	"freeroute-hub/internal/service"
	"freeroute-hub/internal/store"
)

type testEnv struct {
	server *httptest.Server
	client *http.Client
	cfg    config.Config
}

// Each test starts its own isolated server (总纲 §8.4 第四项).
func newTestEnv(t *testing.T, mode string) *testEnv {
	t.Helper()
	cfg := config.Config{
		Mode: mode, ListenAddr: "127.0.0.1:0", BaseURL: "http://127.0.0.1:20128",
		ProxyKey: "olx_test_key", AdminToken: "admin-test-token", AdminTokenHeader: "X-OmniRoute-Admin-Token",
		ProbeTimeout: 2 * time.Second, FallbackAttempts: 5, FallbackBudget: 30 * time.Second,
		Headroom: 0.20, SessionTTL: 30 * time.Minute, BaselineMin: 3, AuthMode: "demo",
	}
	s := store.NewMemoryStore()
	var adapter provider.Adapter = provider.NewSandboxAdapter()
	if mode == "sandbox" {
		store.SeedSandbox(s, cfg.BaseURL, "sandbox:FR_PROXY_KEY")
	}
	srv := New(cfg, service.New(cfg, s, adapter))
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &testEnv{server: ts, client: ts.Client(), cfg: cfg}
}

func (e *testEnv) do(t *testing.T, method, path, role string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if role != "" {
		req.Header.Set("X-FreeRoute-Role", role)
	}
	if e.cfg.Mode == "omniroute" {
		req.Header.Set("Authorization", "Bearer "+e.cfg.ProxyKey)
		req.Header.Set(e.cfg.AdminTokenHeader, e.cfg.AdminToken)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&payload)
	_ = resp.Body.Close()
	return resp, payload
}

func okData(t *testing.T, resp *http.Response, payload map[string]any) map[string]any {
	t.Helper()
	if resp.StatusCode >= 400 || payload["ok"] != true {
		t.Fatalf("expected ok response, status=%d body=%v", resp.StatusCode, payload)
	}
	data, _ := payload["data"].(map[string]any)
	return data
}

func errCode(t *testing.T, resp *http.Response, payload map[string]any, want string) {
	t.Helper()
	if payload["ok"] != false {
		t.Fatalf("expected ok=false error envelope, got %v", payload)
	}
	obj, _ := payload["error"].(map[string]any)
	if obj["code"] != want {
		t.Fatalf("expected error code %s, got %v (status %d)", want, obj, resp.StatusCode)
	}
}

func TestEnvelopeRBACAndStableErrorCodes(t *testing.T) {
	e := newTestEnv(t, "sandbox")

	resp, body := e.do(t, "POST", "/api/combos", "Viewer", map[string]any{
		"name": "workbuddy", "strategy": "priority", "targets": []string{"zhipu/glm-4.6-flash"}, "confirm": true,
	})
	errCode(t, resp, body, apix.PermissionDenied)

	resp, body = e.do(t, "POST", "/api/instances/no-such/probe", "Admin", nil)
	errCode(t, resp, body, apix.InstanceNotFound)

	resp, body = e.do(t, "POST", "/api/combos", "Admin", map[string]any{
		"name": "bad", "strategy": "unknown", "targets": []string{}, "confirm": true,
	})
	errCode(t, resp, body, apix.ConfigInvalid)

	resp, body = e.do(t, "GET", "/api/health", "", nil)
	data := okData(t, resp, body)
	if data["version"] != AppVersion || data["mode"] != "sandbox" {
		t.Fatalf("unexpected health data: %v", data)
	}

	uiResp, err := e.client.Get(e.server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	if uiResp.StatusCode != http.StatusOK || !strings.Contains(string(mustReadBody(t, uiResp)), "FreeRoute Hub") {
		t.Fatal("embedded UI index should be served")
	}
}

func mustReadBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	buf := new(bytes.Buffer)
	_, _ = buf.ReadFrom(resp.Body)
	_ = resp.Body.Close()
	return buf.Bytes()
}

func TestPR01ProbeAndPR03ComboAPI(t *testing.T) {
	e := newTestEnv(t, "sandbox")
	resp, body := e.do(t, "POST", "/api/instances", "Admin", map[string]any{
		"id": "i3", "name": "测试实例", "baseUrl": "http://127.0.0.1:20128", "region": "cn", "proxyKeyRef": "env:FR_PROXY_KEY",
	})
	_ = okData(t, resp, body)
	resp, body = e.do(t, "POST", "/api/instances/cn-main/probe", "Admin", nil)
	data := okData(t, resp, body)
	if data["writeBlocked"] != false || data["proxyStatus"] != "online" {
		t.Fatalf("expected dual online probe, got %v", data)
	}

	resp, body = e.do(t, "POST", "/api/combos", "Admin", map[string]any{
		"name": "workbuddy", "strategy": "context-relay",
		"targets": []string{"modelscope/qwen3-32b", "zhipu/glm-4.6-flash", "ollama/qwen3:14b"}, "confirm": true,
	})
	data = okData(t, resp, body)
	combo, _ := data["combo"].(map[string]any)
	snap, _ := data["snapshot"].(map[string]any)
	if combo["version"] != float64(2) || snap["snapshotId"] == "" {
		t.Fatalf("expected v2 combo with snapshot, got %v", data)
	}
	resp, body = e.do(t, "GET", "/api/combos", "Viewer", nil)
	if len(okData(t, resp, body)["snapshots"].([]any)) < 2 {
		t.Fatal("snapshots should be visible for rollback")
	}
	resp, body = e.do(t, "POST", "/api/combos/workbuddy/rollback", "Admin", map[string]any{
		"snapshotId": snap["snapshotId"],
	})
	_ = okData(t, resp, body)
}

func TestPR04GatewayProtocolsAndAttribution(t *testing.T) {
	e := newTestEnv(t, "sandbox")

	// ① 429_first:1 -> pre-first-byte failover with actual responding model header
	req, _ := http.NewRequest("POST", e.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"workbuddy","stream":true,"messages":[{"role":"user","content":"继续任务"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-FreeRoute-Client", "workbuddy")
	req.Header.Set("X-Sandbox-Scenario", "429_first:1")
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := mustReadBody(t, resp)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-OmniRoute-Model") != "modelscope/qwen3-32b" ||
		resp.Header.Get("X-FreeRoute-Switches") != "1" || !strings.Contains(string(body), "data:") {
		t.Fatalf("expected SSE failover with actual model attribution, status=%d headers=%v body=%s", resp.StatusCode, resp.Header, body)
	}

	// ② midstream -> 502 stream_error, never fake seamless success
	req2, _ := http.NewRequest("POST", e.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"workbuddy","messages":[{"role":"user","content":"继续"}]}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Sandbox-Scenario", "midstream")
	resp2, _ := e.client.Do(req2)
	_ = mustReadBody(t, resp2)
	if resp2.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 on midstream failure, got %d", resp2.StatusCode)
	}

	// ③ Responses and Anthropic Messages shims (OpenAI/Anthropic wire format, no control-plane envelope)
	resp3, body3 := e.do(t, "POST", "/v1/responses", "Admin", map[string]any{"model": "workbuddy", "input": "你好"})
	if resp3.StatusCode != http.StatusOK || body3["object"] != "response" || body3["model"] == "workbuddy" {
		t.Fatalf("unexpected responses shim: status=%d body=%v", resp3.StatusCode, body3)
	}
	resp4, body4 := e.do(t, "POST", "/v1/messages", "Admin", map[string]any{
		"model": "workbuddy", "max_tokens": 100, "messages": []map[string]string{{"role": "user", "content": "你好"}},
	})
	if resp4.StatusCode != http.StatusOK || body4["type"] != "message" {
		t.Fatalf("unexpected messages shim: status=%d body=%v", resp4.StatusCode, body4)
	}

	// PR-08: attribution view counts each request once
	resp5, body5 := e.do(t, "GET", "/api/usage", "Viewer", nil)
	usage := okData(t, resp5, body5)
	if usage["totalRequests"] != float64(4) {
		t.Fatalf("expected 4 traced requests, got %v", usage["totalRequests"])
	}
	resp6, body6 := e.do(t, "GET", "/api/traces", "Viewer", nil)
	traces := okData(t, resp6, body6)
	if len(traces["switchEvents"].([]any)) < 1 {
		t.Fatal("expected at least one switch event")
	}
}

func TestEmptyContentProbeIsNormalized(t *testing.T) {
	e := newTestEnv(t, "sandbox")
	req, _ := http.NewRequest("POST", e.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"workbuddy","messages":[{"role":"user","content":""}]}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = mustReadBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected empty-content connectivity probe accepted, got %d", resp.StatusCode)
	}
	// WorkBuddy probe variant that omits role entirely.
	reqNoRole, _ := http.NewRequest("POST", e.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"workbuddy","messages":[{"content":"hi"}]}`))
	reqNoRole.Header.Set("Content-Type", "application/json")
	respNoRole, err := e.client.Do(reqNoRole)
	if err != nil {
		t.Fatal(err)
	}
	_ = mustReadBody(t, respNoRole)
	if respNoRole.StatusCode != http.StatusOK {
		t.Fatalf("expected missing-role probe accepted, got %d", respNoRole.StatusCode)
	}
	// Responses/Messages shims must accept structured content parts and empty content.
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/v1/responses", `{"model":"workbuddy","input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}]}`},
		{"/v1/responses", `{"model":"workbuddy","input":[{"role":"user","content":""}]}`},
		{"/v1/messages", `{"model":"workbuddy","max_tokens":50,"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}]}`},
		{"/v1/messages", `{"model":"workbuddy","max_tokens":50,"messages":[{"content":""}]}`},
	} {
		reqV, _ := http.NewRequest("POST", e.server.URL+tc.path, strings.NewReader(tc.body))
		reqV.Header.Set("Content-Type", "application/json")
		respV, err := e.client.Do(reqV)
		if err != nil {
			t.Fatal(err)
		}
		_ = mustReadBody(t, respV)
		if respV.StatusCode != http.StatusOK {
			t.Fatalf("%s should accept %s, got %d", tc.path, tc.body, respV.StatusCode)
		}
	}
	resp2, body2 := e.do(t, "GET", "/api/traces", "Viewer", nil)
	traces := okData(t, resp2, body2)
	for _, item := range traces["traces"].([]any) {
		m := item.(map[string]any)
		if m["sessionKey"] == "hash:e3b0c44298fc1c14" {
			t.Fatalf("messages should be normalized before session hashing, got %v", m)
		}
	}
}

func TestPR0506070910API(t *testing.T) {
	e := newTestEnv(t, "sandbox")

	resp, body := e.do(t, "POST", "/api/onboarding/workbuddy-check", "Member", map[string]any{
		"gatewayBaseUrl": "http://127.0.0.1:20128/v1",
		"mainBaseUrl":    "http://127.0.0.1:20128/v1", "mainModelId": "workbuddy",
		"auxiliaryBaseUrl": "https://official.example/v1", "auxiliaryModelId": "official",
	})
	if okData(t, resp, body)["status"] != "待修复" {
		t.Fatalf("expected 待修复 self-check, got %v", body)
	}

	resp, body = e.do(t, "POST", "/api/snippets/generate", "Admin", map[string]any{
		"client": "dsh", "comboName": "workbuddy", "key": "olx_supersecret1234",
	})
	snip := okData(t, resp, body)["snippet"].(string)
	if !strings.Contains(snip, "thinkingFormat: deepseek") || strings.Contains(snip, "supersecret") {
		t.Fatalf("dsh snippet compat/masking failure: %s", snip)
	}

	resp, body = e.do(t, "POST", "/api/doctor/run", "Admin", map[string]any{"comboName": "workbuddy"})
	report := okData(t, resp, body)["report"].(map[string]any)
	if len(report["checks"].([]any)) != 5 {
		t.Fatalf("expected 5 doctor checks, got %v", report)
	}

	// billing scenario -> reconcile isolates -> restore (Admin)
	req, _ := http.NewRequest("POST", e.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"workbuddy","messages":[{"role":"user","content":"t"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Sandbox-Scenario", "billing:1")
	respB, _ := e.client.Do(req)
	_ = mustReadBody(t, respB)

	resp, body = e.do(t, "POST", "/api/reconcile", "Admin", map[string]any{"endpointId": "zhipu/glm-4.6-flash"})
	rec := okData(t, resp, body)
	if rec["isolated"] != true {
		t.Fatalf("expected billing isolation, got %v", rec)
	}
	resp, body = e.do(t, "POST", "/api/isolations/iso-test/restore", "Viewer", map[string]any{"endpointId": "zhipu/glm-4.6-flash"})
	errCode(t, resp, body, apix.PermissionDenied)
	resp, body = e.do(t, "POST", "/api/isolations/iso-test/restore", "Admin", map[string]any{"endpointId": "zhipu/glm-4.6-flash"})
	if ep := okData(t, resp, body); ep["status"] != "available" {
		t.Fatalf("expected restored available endpoint, got %v", ep)
	}

	resp, body = e.do(t, "GET", "/api/baseline", "Viewer", nil)
	entries := okData(t, resp, body)["entries"].([]any)
	if len(entries) == 0 {
		t.Fatal("expected baseline entries")
	}
	first := entries[0].(map[string]any)
	if first["verified"] != false || (first["tosStatus"] != "待验证" && !strings.Contains(first["tosStatus"].(string), "avoid")) {
		t.Fatalf("baseline must not claim unverified ToS, got %v", first)
	}
}

func TestOmniRouteModeAuthIsolation(t *testing.T) {
	e := newTestEnv(t, "omniroute")
	// Missing proxy key -> PROXY_AUTH_FAILED on /v1
	req, _ := http.NewRequest("GET", e.server.URL+"/v1/models", nil)
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = mustReadBody(t, resp)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without proxy key, got %d", resp.StatusCode)
	}
	// Missing admin token -> ADMIN_AUTH_REQUIRED on /api write
	req2, _ := http.NewRequest("POST", e.server.URL+"/api/doctor/run", strings.NewReader(`{}`))
	resp2, err := e.client.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	_ = mustReadBody(t, resp2)
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without admin token, got %d", resp2.StatusCode)
	}
}

func TestPR01InstanceDisableAPI(t *testing.T) {
	e := newTestEnv(t, "sandbox")

	// Viewer cannot disable.
	resp, body := e.do(t, "POST", "/api/instances/cn-main/disabled", "Viewer", map[string]any{"disabled": true})
	errCode(t, resp, body, apix.PermissionDenied)

	// Admin disables the instance.
	resp, body = e.do(t, "POST", "/api/instances/cn-main/disabled", "Admin", map[string]any{"disabled": true})
	data := okData(t, resp, body)
	if data["disabled"] != true {
		t.Fatalf("expected disabled=true, got %v", data)
	}

	// Re-enable.
	resp, body = e.do(t, "POST", "/api/instances/cn-main/disabled", "Admin", map[string]any{"disabled": false})
	data = okData(t, resp, body)
	if data["disabled"] != false {
		t.Fatalf("expected disabled=false after re-enable, got %v", data)
	}
}
