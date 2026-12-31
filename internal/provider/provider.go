// Package provider abstracts upstream gateways. P0 ships two adapters:
// OmniRouteAdapter (real OmniRoute HTTP API) and SandboxAdapter (deterministic local rehearsal).
package provider

import (
	"context"

	"freeroute-hub/internal/domain"
)

type ModelInfo struct {
	ID              string  `json:"id"`
	Provider        string  `json:"provider"`
	ModelID         string  `json:"modelId"`
	SupportsTools   bool    `json:"supportsTools"`
	ContextWindow   int     `json:"contextWindow"`
	TTFTms          int     `json:"ttftMs"`
	SuccessRate     float64 `json:"successRate"`
	TotalTokens     int64   `json:"totalTokens"`
	RemainingTokens int64   `json:"remainingTokens"`
	PoolID          string  `json:"poolId"`
	TosFlag         string  `json:"tosFlag"`
	Region          string  `json:"region"`
}

type ProbeResult struct {
	ProxyStatus string `json:"proxyStatus"`
	AdminStatus string `json:"adminStatus"`
	Version     string `json:"version"`
	LatencyMs   int64  `json:"latencyMs"`
	ProxyDetail string `json:"proxyDetail,omitempty"`
	AdminDetail string `json:"adminDetail,omitempty"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type CompletionRequest struct {
	Model             string
	Messages          []Message
	Stream            bool
	SessionKey        string
	ClientPlatform    string
	AttemptIndex      int    // 1-based hop index for deterministic scenario replay
	Scenario          string // sandbox-only scenario selector for P0 four mandatory tests
	HandoffSummary    string
	HandoffChars      int
	TruncatedMessages int
	Headers           map[string]string
	// StreamSink, when set, receives each SSE content delta as it arrives so the
	// gateway can forward tokens immediately (true streaming pass-through).
	StreamSink func(delta string)
}

type CompletionResponse struct {
	Model             string // actual responding model (X-OmniRoute-Model)
	Provider          string // X-OmniRoute-Provider
	StatusCode        int
	FirstByteSent     bool // true if any visible byte/emitted content reached the client before failure
	Content           string
	ToolCallsValid    bool
	JSONValid         bool
	TokensIn          int64
	TokensOut         int64
	LatencyMs         int64
	ErrorCode         string // 429 | 5xx | midstream | 401 | ""
	HandoffChars      int
	TruncatedMessages int
}

type Adapter interface {
	Name() string
	Probe(ctx context.Context, inst domain.Instance) (ProbeResult, error)
	DiscoverModels(ctx context.Context, baseURL, key string) ([]ModelInfo, error)
	Balance(ctx context.Context, endpoint domain.ModelEndpoint) (float64, error)
	Complete(ctx context.Context, endpoint domain.ModelEndpoint, req CompletionRequest) (CompletionResponse, error)
}
