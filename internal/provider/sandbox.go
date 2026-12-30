package provider

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"freeroute-hub/internal/domain"
)

// SandboxAdapter is a deterministic in-process upstream for P0 rehearsal without real keys.
// It never silently claims success on midstream failures or billing (PR-04, PR-06, PR-09).
type SandboxAdapter struct {
	mu       sync.Mutex
	balances map[string]float64 // provider -> authoritative simulated balance
	attempts int
}

func NewSandboxAdapter() *SandboxAdapter {
	return &SandboxAdapter{balances: make(map[string]float64)}
}

func (a *SandboxAdapter) Name() string { return "sandbox" }

func (a *SandboxAdapter) SetBalance(provider string, v float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.balances[provider] = v
}

func (a *SandboxAdapter) Balance(_ context.Context, ep domain.ModelEndpoint) (float64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	v, ok := a.balances[ep.Provider]
	if !ok {
		return ep.Balance, nil
	}
	return v, nil
}

func (a *SandboxAdapter) Probe(_ context.Context, inst domain.Instance) (ProbeResult, error) {
	return ProbeResult{
		ProxyStatus: domain.StatusOnline,
		AdminStatus: domain.StatusOnline,
		Version:     "sandbox-1.0.0",
		LatencyMs:   12,
	}, nil
}

var sandboxCatalog = []ModelInfo{
	{ID: "zhipu/glm-4.6-flash", Provider: "zhipu", ModelID: "glm-4.6-flash", SupportsTools: true, ContextWindow: 131072, TTFTms: 620, SuccessRate: 0.98, TotalTokens: 20_000_000, RemainingTokens: 18_200_000, PoolID: "pool-zhipu-daily", TosFlag: "ok", Region: "cn"},
	{ID: "modelscope/qwen3-32b", Provider: "modelscope", ModelID: "qwen3-32b", SupportsTools: true, ContextWindow: 131072, TTFTms: 880, SuccessRate: 0.96, TotalTokens: 60_000_000, RemainingTokens: 44_600_000, PoolID: "pool-modelscope-monthly", TosFlag: "ok", Region: "cn"},
	{ID: "volcengine/doubao-seed", Provider: "volcengine", ModelID: "doubao-seed", SupportsTools: true, ContextWindow: 131072, TTFTms: 740, SuccessRate: 0.94, TotalTokens: 8_000_000, RemainingTokens: 3_100_000, PoolID: "pool-cn-shared-daily", TosFlag: "ok", Region: "cn"},
	{ID: "siliconflow/qwen3-8b", Provider: "siliconflow", ModelID: "qwen3-8b", SupportsTools: true, ContextWindow: 32768, TTFTms: 510, SuccessRate: 0.82, TotalTokens: 8_000_000, RemainingTokens: 3_100_000, PoolID: "pool-cn-shared-daily", TosFlag: "ok", Region: "cn"},
	{ID: "ollama/qwen3:14b", Provider: "ollama", ModelID: "qwen3:14b", SupportsTools: true, ContextWindow: 32768, TTFTms: 400, SuccessRate: 1.0, TotalTokens: 0, RemainingTokens: 0, PoolID: "pool-ollama-local", TosFlag: "ok", Region: "cn"},
	{ID: "overseas/gemini-flash", Provider: "overseas", ModelID: "gemini-flash", SupportsTools: true, ContextWindow: 1_048_576, TTFTms: 300, SuccessRate: 0.99, TotalTokens: 10_000_000, RemainingTokens: 9_000_000, PoolID: "pool-overseas", TosFlag: "ok", Region: "overseas"},
	{ID: "catalog/kiro-forbidden", Provider: "catalog", ModelID: "kiro-forbidden", SupportsTools: true, ContextWindow: 131072, TTFTms: 200, SuccessRate: 1.0, TotalTokens: 1_000_000, RemainingTokens: 1_000_000, PoolID: "pool-forbidden", TosFlag: "avoid", Region: "cn"},
}

func (a *SandboxAdapter) DiscoverModels(_ context.Context, _, _ string) ([]ModelInfo, error) {
	return append([]ModelInfo(nil), sandboxCatalog...), nil
}

func parseScenarioArg(scenario string) (name string, n int) {
	parts := strings.SplitN(scenario, ":", 2)
	name = parts[0]
	n = 1
	if len(parts) == 2 {
		if v, err := strconv.Atoi(parts[1]); err == nil && v >= 0 {
			n = v
		}
	}
	return name, n
}

const (
	maxHandoffMessages = 12
	maxHandoffChars    = 6000
)

// BuildHandoff produces a deterministic bounded summary with explicit truncation counts (PR-04).
func BuildHandoff(messages []Message) (summary string, chars, truncated int) {
	if len(messages) == 0 {
		return "", 0, 0
	}
	truncated = max(0, len(messages)-maxHandoffMessages)
	selected := messages
	if truncated > 0 {
		selected = messages[len(messages)-maxHandoffMessages:]
	}
	var parts []string
	for _, m := range selected {
		content := strings.TrimSpace(m.Content)
		if len(content) > 500 {
			content = content[:500]
			truncated++
		}
		if content != "" {
			parts = append(parts, fmt.Sprintf("%s: %s", m.Role, content))
		}
	}
	summary = strings.Join(parts, " | ")
	if len(summary) > maxHandoffChars {
		summary = summary[:maxHandoffChars]
		truncated++
	}
	return summary, len([]rune(summary)), truncated
}

func (a *SandboxAdapter) Complete(_ context.Context, ep domain.ModelEndpoint, req CompletionRequest) (CompletionResponse, error) {
	attempt := req.AttemptIndex
	if attempt <= 0 {
		attempt = 1
	}
	a.mu.Lock()
	a.attempts++
	delta := 0.0
	scenario, n := parseScenarioArg(req.Scenario)
	if scenario == "billing" {
		delta = 0.01
		if n > 0 {
			delta = float64(n) / 100
		}
		a.balances[ep.Provider] = a.balanceLocked(ep.Provider, ep.Balance) - delta
	}
	a.mu.Unlock()

	out := CompletionResponse{
		Model: ep.ID, Provider: ep.Provider, StatusCode: 200,
		TokensIn: 120, TokensOut: 80, LatencyMs: int64(ep.TTFTms),
		HandoffChars: req.HandoffChars, TruncatedMessages: req.TruncatedMessages,
		FirstByteSent: true, ToolCallsValid: true, JSONValid: true,
	}
	switch scenario {
	case "429_first":
		if attempt <= n {
			out.StatusCode = 429
			out.ErrorCode = "429"
			out.FirstByteSent = false
			return out, nil
		}
	case "5xx_first":
		if attempt <= n {
			out.StatusCode = 503
			out.ErrorCode = "5xx"
			out.FirstByteSent = false
			return out, nil
		}
	case "midstream":
		if attempt == 1 {
			out.StatusCode = 200
			out.Content = "已输出的部分回答…"
			out.FirstByteSent = true
			out.ErrorCode = "midstream"
			out.JSONValid = false
			return out, nil
		}
	case "compression_drift":
		out.JSONValid = false
		out.ToolCallsValid = false
		out.Content = "{未闭合的 JSON"
	case "billing":
		out.Content = "sandbox 应答（产生模拟扣费，用于 PR-09 对账验证）"
	default:
		out.Content = fmt.Sprintf("sandbox 应答：%s", ep.ID)
	}
	if req.HandoffSummary != "" {
		out.Content += "（已承接交接摘要）"
	}
	return out, nil
}

func (a *SandboxAdapter) balanceLocked(provider string, fallback float64) float64 {
	if v, ok := a.balances[provider]; ok {
		return v
	}
	return fallback
}

func (a *SandboxAdapter) ResetAttempts() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.attempts = 0
}
