package domain

import (
	"strings"
	"testing"
	"time"
)

func testEndpoints() map[string]ModelEndpoint {
	return map[string]ModelEndpoint{
		"zhipu/glm":       {ID: "zhipu/glm", Provider: "zhipu", ModelID: "glm", SupportsTools: true, ContextWindow: 131072, Status: "available", TosFlag: "ok", Region: "cn", PoolID: "p1", TotalTokens: 100, RemainingTokens: 100},
		"modelscope/qwen": {ID: "modelscope/qwen", Provider: "modelscope", ModelID: "qwen", SupportsTools: true, ContextWindow: 131072, Status: "available", TosFlag: "ok", Region: "cn", PoolID: "p2", TotalTokens: 100, RemainingTokens: 90},
		"local/no-tools":  {ID: "local/no-tools", Provider: "local", ModelID: "no-tools", SupportsTools: false, ContextWindow: 32768, Status: "available", TosFlag: "ok", Region: "cn", PoolID: "p3", TotalTokens: 0, RemainingTokens: 0},
		"avoid/kiro":      {ID: "avoid/kiro", Provider: "avoid", ModelID: "kiro", SupportsTools: true, ContextWindow: 131072, Status: "available", TosFlag: "avoid", Region: "cn", PoolID: "p4"},
		"isolated/bad":    {ID: "isolated/bad", Provider: "isolated", ModelID: "bad", SupportsTools: true, ContextWindow: 131072, Status: "isolated", TosFlag: "ok", Region: "cn", PoolID: "p5", IsolatedReason: "billing"},
		"probing/new":     {ID: "probing/new", Provider: "probing", ModelID: "new", SupportsTools: true, ContextWindow: 131072, Status: "probing", TosFlag: "ok", Region: "cn", PoolID: "p6"},
		"overseas/gemini": {ID: "overseas/gemini", Provider: "overseas", ModelID: "gemini", SupportsTools: true, ContextWindow: 1_048_576, Status: "available", TosFlag: "ok", Region: "overseas", PoolID: "p7"},
	}
}

func TestValidateComboRules(t *testing.T) {
	eps := testEndpoints()
	c := Combo{Name: "workbuddy", Strategy: "context-relay", Targets: []string{"local/no-tools", "avoid/kiro", "isolated/bad", "probing/new", "overseas/gemini", "zhipu/glm", "zhipu/glm"}}
	errs := ValidateCombo(c, eps, Requirement{NeedTools: true, Region: "cn"})
	want := []string{"不支持工具调用", "tos: avoid", "已隔离", "未完成验活", "海外端点", "重复"}
	for _, w := range want {
		found := false
		for _, e := range errs {
			if contains(e, w) {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected error containing %q, got %v", w, errs)
		}
	}
	good := Combo{Name: "workbuddy", Strategy: "context-relay", Targets: []string{"zhipu/glm", "modelscope/qwen"}}
	if got := ValidateCombo(good, eps, Requirement{NeedTools: true, MinContext: 98304, Region: "cn"}); len(got) != 0 {
		t.Fatalf("expected valid combo, got %v", got)
	}
}

func TestValidateComboMinContextForDsh(t *testing.T) {
	eps := testEndpoints()
	c := Combo{Name: "dsh", Strategy: "priority", Targets: []string{"local/no-tools"}}
	errs := ValidateCombo(c, eps, Requirement{NeedTools: true, MinContext: 98304, Region: "cn"})
	if len(errs) < 2 {
		t.Fatalf("expected tools + context failures, got %v", errs)
	}
}

func TestApplyHeadroomProactiveAndSoleCapableException(t *testing.T) {
	eps := testEndpoints()
	pools := map[string]FreeTierPool{
		"p1": {ID: "p1", Total: 100, Used: 95}, // 5% headroom -> proactive downgrade
		"p2": {ID: "p2", Total: 100, Used: 10}, // 90%
	}
	cands := []ModelEndpoint{eps["zhipu/glm"], eps["modelscope/qwen"]}
	ordered, reason := ApplyHeadroom(cands, pools, 0.20, true)
	if ordered[0].ID != "modelscope/qwen" || reason == "" {
		t.Fatalf("expected proactive reorder to modelscope/qwen, got %v reason=%q", ordered, reason)
	}
	// Sole tool-capable candidate must not be skipped (R-03 exception).
	only := []ModelEndpoint{eps["zhipu/glm"], eps["local/no-tools"]}
	ordered2, reason2 := ApplyHeadroom(only, pools, 0.20, true)
	if ordered2[0].ID != "zhipu/glm" || reason2 != "" {
		t.Fatalf("sole tool-capable target must not be skipped, got %v %q", ordered2, reason2)
	}
}

func TestDedupPoolsAndSessionKey(t *testing.T) {
	pools := map[string]FreeTierPool{
		"shared": {ID: "shared", Name: "shared", Window: "daily", Total: 100, Used: 30, SharedBy: []string{"a/m1", "b/m2"}, UpdatedAt: time.Now()},
	}
	got := DedupPools(pools)
	if len(got) != 1 || got[0].RemainingTokens != 70 {
		t.Fatalf("expected deduped single pool with 70 remaining, got %+v", got)
	}
	k1, src1 := DeriveSessionKey("user-42", "hello")
	k2, src2 := DeriveSessionKey("", "hello")
	if k1 != "user-42" || src1 != "header" || k2 == "" || src2 != "message-hash" {
		t.Fatalf("unexpected session key derivation: %q/%s %q/%s", k1, src1, k2, src2)
	}
	k3, _ := DeriveSessionKey("", "hello")
	if k2 != k3 {
		t.Fatal("message-hash session key must be deterministic")
	}
}

func TestParseRole(t *testing.T) {
	for input, want := range map[string]Role{"admin": RoleAdmin, "viewer": RoleViewer, "Eval Owner": RoleEvalOwner, "member": RoleMember} {
		got, ok := ParseRole(input)
		if !ok || got != want {
			t.Fatalf("ParseRole(%q) = %q,%v; want %q", input, got, ok, want)
		}
	}
	if _, ok := ParseRole("superuser"); ok {
		t.Fatal("unknown role must be rejected")
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
