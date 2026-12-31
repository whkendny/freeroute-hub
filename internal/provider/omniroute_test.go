package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"freeroute-hub/internal/domain"
)

func TestSandboxBuildHandoffBounds(t *testing.T) {
	msgs := make([]Message, 20)
	for i := range msgs {
		msgs[i] = Message{Role: "user", Content: "这是一条较长的对话内容用于验证条数与字符截断上限"}
	}
	summary, chars, truncated := BuildHandoff(msgs)
	if summary == "" || chars > maxHandoffChars || truncated <= 0 {
		t.Fatalf("expected bounded summary with truncation, got chars=%d truncated=%d", chars, truncated)
	}
}

func TestSandboxScenarioFirstByteAndBilling(t *testing.T) {
	a := NewSandboxAdapter()
	ep := domain.ModelEndpoint{ID: "zhipu/glm", Provider: "zhipu", ModelID: "glm", Balance: 100, TTFTms: 100}

	resp, err := a.Complete(context.Background(), ep, CompletionRequest{AttemptIndex: 1, Scenario: "429_first:1"})
	if err != nil || resp.ErrorCode != "429" || resp.FirstByteSent {
		t.Fatalf("expected pre-first-byte 429, got %+v err=%v", resp, err)
	}
	resp2, _ := a.Complete(context.Background(), ep, CompletionRequest{AttemptIndex: 2, Scenario: "429_first:1"})
	if resp2.ErrorCode != "" || !resp2.FirstByteSent {
		t.Fatalf("expected second attempt success, got %+v", resp2)
	}
	mid, _ := a.Complete(context.Background(), ep, CompletionRequest{AttemptIndex: 1, Scenario: "midstream"})
	if mid.ErrorCode != "midstream" || !mid.FirstByteSent {
		t.Fatalf("expected midstream after first byte, got %+v", mid)
	}
	bill, _ := a.Complete(context.Background(), ep, CompletionRequest{AttemptIndex: 1, Scenario: "billing:1"})
	if bill.ErrorCode != "" {
		t.Fatalf("billing scenario should succeed to allow reconciliation, got %+v", bill)
	}
	bal, err := a.Balance(context.Background(), ep)
	if err != nil || bal < 99.98 {
		t.Fatalf("expected simulated billing delta -0.01, got bal=%v err=%v", bal, err)
	}
}

func TestOmniRouteAdapterDualChannelProbe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			if r.Header.Get("Authorization") != "Bearer olx_test" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"zhipu/glm-4","owned_by":"zhipu","contextWindow":131072}]}`))
		case "/api/health":
			if r.Header.Get("X-OmniRoute-Admin-Token") != "admin-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"version":"3.8.56"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	a := NewOmniRouteAdapter(srv.URL, "olx_test", "admin-secret", "X-OmniRoute-Admin-Token", "/api/health", 2*time.Second)
	inst := domain.Instance{ID: "i1", BaseURL: srv.URL}
	res, err := a.Probe(context.Background(), inst)
	if err != nil || res.ProxyStatus != domain.StatusOnline || res.AdminStatus != domain.StatusOnline || res.Version != "3.8.56" {
		t.Fatalf("expected dual online with locked version, got %+v err=%v", res, err)
	}
	models, err := a.DiscoverModels(context.Background(), srv.URL, "olx_test")
	if err != nil || len(models) != 1 || models[0].ID != "zhipu/glm-4" {
		t.Fatalf("expected 1 discovered model, got %+v err=%v", models, err)
	}

	adminMissing := NewOmniRouteAdapter(srv.URL, "olx_test", "", "X-OmniRoute-Admin-Token", "/api/health", 2*time.Second)
	partial, err := adminMissing.Probe(context.Background(), inst)
	if err != nil || partial.ProxyStatus != domain.StatusOnline || partial.AdminStatus != domain.StatusUnauthorized {
		t.Fatalf("expected proxy-only partial status, got %+v err=%v", partial, err)
	}
}

func TestOmniRouteAdapterAttributionAndSSEMidstream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Scenario") == "429" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.Header.Get("X-Scenario") == "midstream" {
			w.Header().Set("X-OmniRoute-Model", "modelscope/qwen3-32b")
			w.Header().Set("X-OmniRoute-Provider", "modelscope")
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"半截\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"error\":{\"message\":\"upstream interrupted\"}}\n\n"))
			return
		}
		w.Header().Set("X-OmniRoute-Model", "zhipu/glm-4.6-flash")
		w.Header().Set("X-OmniRoute-Provider", "zhipu")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": "ok"}}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	defer srv.Close()

	a := NewOmniRouteAdapter(srv.URL, "olx_test", "", "", "/api/health", 2*time.Second)
	ep := domain.ModelEndpoint{ID: "zhipu/glm-4.6-flash", Provider: "zhipu", ModelID: "glm-4.6-flash"}

	ok, err := a.Complete(context.Background(), ep, CompletionRequest{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil || ok.Model != "zhipu/glm-4.6-flash" || ok.Provider != "zhipu" || ok.TokensIn != 10 {
		t.Fatalf("expected actual model header attribution, got %+v err=%v", ok, err)
	}
	r429, _ := a.Complete(context.Background(), ep, CompletionRequest{Headers: map[string]string{"X-Scenario": "429"}})
	if r429.ErrorCode != "429" || r429.FirstByteSent {
		t.Fatalf("expected pre-first-byte 429, got %+v", r429)
	}
	mid, _ := a.Complete(context.Background(), ep, CompletionRequest{Stream: true, Headers: map[string]string{"X-Scenario": "midstream"}})
	if mid.ErrorCode != "midstream" || !mid.FirstByteSent || mid.Content != "半截" || mid.Model != "modelscope/qwen3-32b" {
		t.Fatalf("expected SSE midstream with first byte sent and actual model attribution, got %+v", mid)
	}
}

func TestOmniRouteAdapterMultiSegmentModelID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"data":[{"id":"cfp/zai-org/glm-5.2","owned_by":"cloudflare-playground"},{"id":"deepseek/deepseek-chat","owned_by":"deepseek"}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	a := NewOmniRouteAdapter(srv.URL, "olx_test", "", "", "", 2*time.Second)
	models, err := a.DiscoverModels(context.Background(), srv.URL, "olx_test")
	if err != nil || len(models) != 2 {
		t.Fatalf("expected 2 models, got %+v err=%v", models, err)
	}
	multi := models[0]
	if multi.ID != "cfp/zai-org/glm-5.2" || multi.Provider != "cfp" || multi.ModelID != "zai-org/glm-5.2" {
		t.Fatalf("expected provider split on first slash, got %+v", multi)
	}
	if err := domain.ValidateEndpointID(multi.ID); err != nil {
		t.Fatalf("multi-segment model id should be valid: %v", err)
	}
	for _, bad := range []string{"no-slash", "/model", "provider/", "provider//model"} {
		if err := domain.ValidateEndpointID(bad); err == nil {
			t.Fatalf("expected invalid endpoint id %q rejected", bad)
		}
	}
}

func TestOmniRouteAdapterMonitoringHealthAndNativeBalance(t *testing.T) {
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"cfp/zai-org/glm-5.2"}]}`))
		case "/api/monitoring/health":
			if r.Header.Get("Authorization") == "Bearer admin-key" {
				_, _ = w.Write([]byte(`{"status":"healthy","version":"3.8.56"}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"healthy","setupComplete":true}`))
		case "/api/balance":
			w.WriteHeader(http.StatusNotFound)
		case "/api/usage/quota":
			if r.Header.Get("Authorization") != "Bearer admin-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"providers":[{"provider":"cfp","quotaUsed":2,"quotaTotal":10}]}`))
		case "/api/free-tier/summary":
			if r.Header.Get("Authorization") != "Bearer admin-key" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte(`{"perModel":[{"provider":"kiro","modelId":"claude-sonnet-4.5","monthlyTokens":25000,"creditTokens":0}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	a := NewOmniRouteAdapter(srv.URL, "olx_test", "admin-key", "X-OmniRoute-Admin-Token", "", 2*time.Second)
	inst := domain.Instance{ID: "i1", BaseURL: srv.URL}
	res, err := a.Probe(context.Background(), inst)
	if err != nil || res.ProxyStatus != domain.StatusOnline || res.AdminStatus != domain.StatusOnline || res.Version != "3.8.56" {
		t.Fatalf("expected monitoring/health dual online with version, got %+v err=%v", res, err)
	}
	// provider-level remaining quota from /api/usage/quota
	bal, err := a.Balance(context.Background(), domain.ModelEndpoint{ID: "cfp/zai-org/glm-5.2", Provider: "cfp", ModelID: "zai-org/glm-5.2"})
	if err != nil || bal != 8 {
		t.Fatalf("expected remaining quota 8, got %v err=%v", bal, err)
	}
	// model-level free budget from /api/free-tier/summary
	bal, err = a.Balance(context.Background(), domain.ModelEndpoint{ID: "kiro/claude-sonnet-4.5", Provider: "kiro", ModelID: "claude-sonnet-4.5"})
	if err != nil || bal != 25000 {
		t.Fatalf("expected free-tier budget 25000, got %v err=%v", bal, err)
	}
	if hits["/api/free-tier/summary"] != 1 || hits["/api/usage/quota"] != 1 {
		t.Fatalf("expected quota endpoints fetched once (cached), got usage=%d summary=%d", hits["/api/usage/quota"], hits["/api/free-tier/summary"])
	}
	unknown := domain.ModelEndpoint{ID: "cu/glm-5.2-high", Provider: "cu", ModelID: "glm-5.2-high"}
	if _, err := a.Balance(context.Background(), unknown); err == nil {
		t.Fatalf("expected unverified provider rejected without opt-in")
	}
	a.AllowUnverifiedBalance = true
	if bal, err = a.Balance(context.Background(), unknown); err != nil || bal != 0 {
		t.Fatalf("expected opt-in free balance 0, got %v err=%v", bal, err)
	}
	// minimal monitoring/health payload (no version) means the admin credential lacks manage scope.
	weak := NewOmniRouteAdapter(srv.URL, "olx_test", "weak-key", "X-OmniRoute-Admin-Token", "", 2*time.Second)
	partial, err := weak.Probe(context.Background(), inst)
	if err != nil || partial.AdminStatus != domain.StatusUnauthorized {
		t.Fatalf("expected admin unauthorized for insufficient scope, got %+v err=%v", partial, err)
	}
}
