// Package domain holds the authoritative entities, state machines and deterministic business rules.
// It has no dependency on HTTP, storage or provider adapters.
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type Role string

const (
	RoleViewer    Role = "Viewer"
	RoleMember    Role = "Member"
	RoleAdmin     Role = "Admin"
	RoleEvalOwner Role = "Eval Owner"
)

func ParseRole(s string) (Role, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "viewer":
		return RoleViewer, true
	case "member":
		return RoleMember, true
	case "admin":
		return RoleAdmin, true
	case "eval owner", "eval_owner", "evalowner":
		return RoleEvalOwner, true
	default:
		return "", false
	}
}

// CanWrite reports R-10 role capability for configuration writes.
func (r Role) CanWrite() bool { return r == RoleAdmin }

// CanFreeze reports Eval Owner capability (PRD §9).
func (r Role) CanFreeze() bool { return r == RoleAdmin || r == RoleEvalOwner }

const (
	StatusUnknown      = "unknown"
	StatusOnline       = "online"
	StatusUnauthorized = "unauthorized"
	StatusUnreachable  = "unreachable"
	StatusOffline      = "offline"
)

// Instance is a configured OmniRoute instance with two independent auth channels (PR-01, NFR-02).
type Instance struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	BaseURL         string    `json:"baseUrl"`
	Region          string    `json:"region"` // cn | overseas
	ProxyKeyRef     string    `json:"proxyKeyRef"`
	AdminSessionRef string    `json:"adminSessionRef"`
	ProxyStatus     string    `json:"proxyStatus"`
	AdminStatus     string    `json:"adminStatus"`
	Version         string    `json:"version"`
	Disabled        bool      `json:"disabled"`
	LastProbeAt     time.Time `json:"lastProbeAt,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// DualChannelOnline is the precondition for all management writes (PR-01, R-10).
func (i Instance) DualChannelOnline() bool {
	return i.ProxyStatus == StatusOnline && i.AdminStatus == StatusOnline
}

// State returns the instance state-machine label (PRD §8).
func (i Instance) State() string {
	switch {
	case i.Disabled:
		return "停用"
	case i.DualChannelOnline():
		return "双通道在线"
	case i.ProxyStatus == StatusOnline:
		return "代理在线/管理未登录"
	case i.ProxyStatus == StatusUnreachable:
		return "离线"
	default:
		return "代理在线/管理未登录"
	}
}

type ModelEndpoint struct {
	ID              string    `json:"id"` // provider/modelID
	Provider        string    `json:"provider"`
	ModelID         string    `json:"modelId"`
	Source          string    `json:"source"` // catalog | custom
	SupportsTools   bool      `json:"supportsTools"`
	ContextWindow   int       `json:"contextWindow"`
	TTFTms          int       `json:"ttftMs"`
	SuccessRate     float64   `json:"successRate"`
	TotalTokens     int64     `json:"totalTokens"`
	RemainingTokens int64     `json:"remainingTokens"`
	PoolID          string    `json:"poolId"`
	TosFlag         string    `json:"tosFlag"` // ok | avoid
	Region          string    `json:"region"`
	Status          string    `json:"status"` // discovered | probing | available | degraded | isolated
	BalanceKnown    bool      `json:"balanceKnown"`
	Balance         float64   `json:"balance"`
	VerifiedToS     bool      `json:"verifiedToS"`
	IsolatedReason  string    `json:"isolatedReason,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

func (e ModelEndpoint) Eligible() bool {
	return e.Status == "available" || e.Status == "degraded"
}

func (e ModelEndpoint) Headroom() float64 {
	if e.TotalTokens <= 0 {
		return 1
	}
	if e.RemainingTokens <= 0 {
		return 0
	}
	return float64(e.RemainingTokens) / float64(e.TotalTokens)
}

// FreeTierPool is the SoR for quota; multiple endpoints can share one pool (R-06).
type FreeTierPool struct {
	ID        string    `json:"poolId"`
	Name      string    `json:"name"`
	Window    string    `json:"quotaWindow"`
	Total     int64     `json:"totalTokens"`
	Used      int64     `json:"usedTokens"`
	SharedBy  []string  `json:"sharedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (p FreeTierPool) Remaining() int64 {
	r := p.Total - p.Used
	if r < 0 {
		return 0
	}
	return r
}

func (p FreeTierPool) Headroom() float64 {
	if p.Total <= 0 {
		return 1
	}
	return float64(p.Remaining()) / float64(p.Total)
}

const (
	ComboDraft  = "draft"
	ComboActive = "active"
	ComboFrozen = "frozen"
)

type Combo struct {
	Name             string    `json:"name"`
	Strategy         string    `json:"strategy"`
	Targets          []string  `json:"targets"` // ordered; this IS the user-defined priority
	SessionStrategy  string    `json:"sessionStrategy"`
	CompressionLevel string    `json:"compressionLevel"`
	Status           string    `json:"status"`
	Version          int       `json:"version"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type ConfigSnapshot struct {
	ID        string    `json:"snapshotId"`
	ComboName string    `json:"comboName"`
	Version   int       `json:"version"`
	Strategy  string    `json:"strategy"`
	Targets   []string  `json:"targets"`
	CreatedBy string    `json:"createdBy"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"createdAt"`
}

type Hop struct {
	Index             int    `json:"index"`
	ModelID           string `json:"modelId"`
	Provider          string `json:"provider"`
	StatusCode        int    `json:"statusCode"`
	TriggerReason     string `json:"triggerReason,omitempty"`
	FirstByteBefore   bool   `json:"firstByteBefore"`
	HandoffChars      int    `json:"handoffChars,omitempty"`
	TruncatedMessages int    `json:"truncatedMessages,omitempty"`
	LatencyMs         int64  `json:"latencyMs"`
	Error             string `json:"error,omitempty"`
}

type RequestTrace struct {
	RequestID         string    `json:"requestId"`
	SessionKey        string    `json:"sessionKey"`
	SessionKeySource  string    `json:"sessionKeySource"` // header | message-hash
	ClientPlatform    string    `json:"clientPlatform"`
	RequestedModel    string    `json:"requestedModel"`
	FinalModel        string    `json:"finalModel"`
	FinalProvider     string    `json:"finalProvider"`
	AttributionSource string    `json:"attributionSource"` // always X-OmniRoute-Model
	Hops              []Hop     `json:"hops"`
	TokensIn          int64     `json:"tokensIn"`
	TokensOut         int64     `json:"tokensOut"`
	TotalLatencyMs    int64     `json:"totalLatencyMs"`
	Status            string    `json:"status"` // success | stream_error | failed
	ErrorCode         string    `json:"errorCode,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
}

type SwitchEvent struct {
	ID                string             `json:"switchId"` // requestId + hop
	RequestID         string             `json:"requestId"`
	Trigger           string             `json:"trigger"`
	FromModel         string             `json:"fromModel"`
	ToModel           string             `json:"toModel"`
	FirstByteBefore   bool               `json:"firstByteBefore"`
	Reason            string             `json:"reason"`
	ScoreFactors      map[string]float64 `json:"scoreFactors,omitempty"`
	HandoffChars      int                `json:"handoffChars"`
	TruncatedMessages int                `json:"truncatedMessages"`
	LatencyMs         int64              `json:"latencyMs"`
	CreatedAt         time.Time          `json:"createdAt"`
}

type BalanceRecord struct {
	ID        string    `json:"id"`
	Provider  string    `json:"provider"`
	Before    float64   `json:"before"`
	After     float64   `json:"after"`
	Delta     float64   `json:"delta"`
	Isolated  bool      `json:"isolated"`
	Evidence  string    `json:"evidence,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type Isolation struct {
	ID         string    `json:"id"`
	EndpointID string    `json:"endpointId"`
	Reason     string    `json:"reason"`
	Evidence   string    `json:"evidence,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	RestoredBy string    `json:"restoredBy,omitempty"`
	RestoredAt time.Time `json:"restoredAt,omitempty"`
	Active     bool      `json:"active"`
}

type DoctorCheck struct {
	Name       string `json:"name"`
	Status     string `json:"status"` // green | yellow | red
	Message    string `json:"message"`
	FixCommand string `json:"fixCommand,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

type DoctorReport struct {
	ID           string        `json:"reportId"`
	InstanceID   string        `json:"instanceId"`
	Status       string        `json:"status"` // pass | warn | block
	Checks       []DoctorCheck `json:"checks"`
	BillingDelta float64       `json:"billingDelta"`
	Timestamp    time.Time     `json:"timestamp"`
}

type BaselineEntry struct {
	Provider      string  `json:"provider"`
	ModelID       string  `json:"modelId"`
	Samples       int     `json:"samples"`
	SuccessRate   float64 `json:"successRate,omitempty"`
	AvgTTFTMs     int     `json:"avgTtftMs,omitempty"`
	SupportsTools bool    `json:"supportsTools"`
	ContextWindow int     `json:"contextWindow"`
	ToSStatus     string  `json:"tosStatus"`
	Verified      bool    `json:"verified"`
	Note          string  `json:"note,omitempty"`
}

// BadCase is a regression-set entry for PR-17 (EX-36 format guardrail).
type BadCase struct {
	ID        string    `json:"id"`
	ModelID   string    `json:"modelId"`
	RequestID string    `json:"requestId"`
	Reason    string    `json:"reason"` // format_drift | tool_schema | json_parse
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"createdAt"`
}

// WebhookConfig is a registered webhook endpoint for PR-16 (EX-37).
type WebhookConfig struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"` // isolation | connectionauth_failed | quota_critical
	Secret    string    `json:"secret,omitempty"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
}

// WebhookEvent is the payload sent to registered webhooks.
type WebhookEvent struct {
	Event     string    `json:"event"`
	Target    string    `json:"target"`
	Message   string    `json:"message"`
	Detail    any       `json:"detail,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// DeriveSessionKey implements PRD §3: prefer client-passed header, fallback to first-user-message hash.
func DeriveSessionKey(header, firstUserMessage string) (key, source string) {
	h := strings.TrimSpace(header)
	if h != "" {
		return h, "header"
	}
	sum := sha256.Sum256([]byte(firstUserMessage))
	return "hash:" + hex.EncodeToString(sum[:8]), "message-hash"
}

// ValidateEndpointID enforces provider/modelId naming (PRD §3).
// The modelId segment may itself contain slashes (e.g. OmniRoute's
// "cfp/zai-org/glm-5.2"), so only the first "/" separates provider from model.
func ValidateEndpointID(id string) error {
	provider, modelID, ok := strings.Cut(id, "/")
	if !ok || strings.TrimSpace(provider) == "" || strings.TrimSpace(modelID) == "" || strings.HasPrefix(modelID, "/") {
		return fmt.Errorf("endpoint id must be provider/modelId, got %q", id)
	}
	return nil
}
