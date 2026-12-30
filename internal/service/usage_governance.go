package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/provider"
	"freeroute-hub/internal/router"
)

// --- PR-09: Balance reconciliation & hard isolation ---

type ReconcileResult struct {
	Endpoint     domain.ModelEndpoint  `json:"endpoint"`
	Before       float64               `json:"before"`
	After        float64               `json:"after"`
	Delta        float64               `json:"delta"`
	BalanceKnown bool                  `json:"balanceKnown"`
	Isolated     bool                  `json:"isolated"`
	Message      string                `json:"message"`
	Record       *domain.BalanceRecord `json:"record,omitempty"`
	Alert        *Alert                `json:"alert,omitempty"`
}

func (s *Service) Reconcile(ctx context.Context, role domain.Role, endpointID string) (ReconcileResult, error) {
	ep, ok := s.Store.Endpoints()[endpointID]
	if !ok {
		return ReconcileResult{}, apix.NewError(apix.NotFound, "模型端点不存在", 404)
	}
	before := ep.Balance
	after, err := s.Adapter.Balance(ctx, ep)
	if err != nil {
		// PR-09: balance API unavailable -> candidate stays in "probing", never "available".
		if ep.Status == "discovered" || ep.Status == "probing" {
			ep.Status = "probing"
			ep.BalanceKnown = false
			ep.UpdatedAt = s.Now()
			s.Store.SaveEndpoint(ep)
		}
		return ReconcileResult{
			Endpoint: ep, Before: before, BalanceKnown: false,
			Message: "余额接口不可用：候选不放行入链（余额无法确认）",
		}, nil
	}
	delta := after - before
	res := ReconcileResult{
		Endpoint: ep, Before: before, After: after, Delta: delta, BalanceKnown: true,
		Message: "验活前后余额一致，0 扣费",
	}
	record := domain.BalanceRecord{
		ID: fmt.Sprintf("reconcile-%d", s.Now().UnixNano()), Provider: ep.Provider,
		Before: before, After: after, Delta: delta, CreatedAt: s.Now(),
	}
	if delta < -1e-9 {
		// R-04 hard red line: isolate immediately and alert; recovery is Admin-only.
		ep.Status = "isolated"
		ep.BalanceKnown = true
		ep.Balance = after
		ep.IsolatedReason = fmt.Sprintf("验活产生扣费 %.4f（EX-14 / R-04）", -delta)
		ep.UpdatedAt = s.Now()
		iso := domain.Isolation{
			ID: fmt.Sprintf("iso-%d", s.Now().UnixNano()), EndpointID: ep.ID,
			Reason: ep.IsolatedReason, Evidence: record.ID, CreatedAt: s.Now(), Active: true,
		}
		s.Store.SaveEndpoint(ep)
		s.Store.SaveIsolation(iso)
		record.Isolated = true
		record.Evidence = iso.ID
		res.Alert = s.alert("billing_detected", ep.ID, ep.IsolatedReason)
		s.audit("system", "endpoint_auto_isolated", ep.ID, ep.IsolatedReason)
		res.Isolated = true
		res.Message = ep.IsolatedReason
	} else {
		ep.Balance = after
		ep.BalanceKnown = true
		if ep.Status == "discovered" || ep.Status == "probing" {
			ep.Status = "available"
		}
		ep.UpdatedAt = s.Now()
		s.Store.SaveEndpoint(ep)
	}
	s.Store.SaveBalanceRecord(record)
	res.Endpoint = ep
	res.Record = &record
	return res, nil
}

func (s *Service) RestoreEndpoint(ctx context.Context, role domain.Role, endpointID string) (domain.ModelEndpoint, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return domain.ModelEndpoint{}, err
	}
	ep, ok := s.Store.Endpoints()[endpointID]
	if !ok {
		return domain.ModelEndpoint{}, apix.NewError(apix.NotFound, "模型端点不存在", 404)
	}
	if ep.Status != "isolated" {
		return ep, nil
	}
	// Restore requires passing balance reconciliation again (PR-09 / PRD §10.6).
	rec, err := s.Reconcile(ctx, role, endpointID)
	if err != nil || !rec.BalanceKnown || rec.Delta < 0 {
		return ep, apix.NewError(apix.ConfigInvalid, "恢复前余额对账未通过，禁止恢复", 409)
	}
	ep.Status = "available"
	ep.IsolatedReason = ""
	ep.UpdatedAt = s.Now()
	s.Store.SaveEndpoint(ep)
	for _, iso := range s.Store.Isolations() {
		if iso.EndpointID == endpointID && iso.Active {
			iso.Active = false
			iso.RestoredBy = string(role)
			iso.RestoredAt = s.Now()
			s.Store.SaveIsolation(iso)
		}
	}
	s.audit(string(role), "endpoint_restored", endpointID, "余额对账通过")
	return ep, nil
}

// --- PR-08: Actual responding model attribution & explainability ---

type AttributionRow struct {
	Model        string `json:"model"`
	Provider     string `json:"provider"`
	Requests     int    `json:"requests"`
	Success      int    `json:"success"`
	TokensIn     int64  `json:"tokensIn"`
	TokensOut    int64  `json:"tokensOut"`
	AvgLatencyMs int64  `json:"avgLatencyMs"`
}

type UsageView struct {
	AttributionSource string             `json:"attributionSource"`
	Rows              []AttributionRow   `json:"rows"`
	Pools             []domain.PoolUsage `json:"pools"`
	TotalRequests     int                `json:"totalRequests"`
	Note              string             `json:"note"`
}

func (s *Service) UsageView() UsageView {
	byKey := make(map[string]*AttributionRow)
	total := 0
	for _, tr := range s.Store.Traces() {
		total++
		model := tr.FinalModel
		if model == "" {
			model = "未应答"
		}
		provider := tr.FinalProvider
		if provider == "" {
			provider = "unknown"
		}
		key := provider + "/" + model
		row := byKey[key]
		if row == nil {
			row = &AttributionRow{Model: model, Provider: provider}
			byKey[key] = row
		}
		row.Requests++
		if tr.Status == "success" {
			row.Success++
		}
		row.TokensIn += tr.TokensIn
		row.TokensOut += tr.TokensOut
		row.AvgLatencyMs += tr.TotalLatencyMs
	}
	rows := make([]AttributionRow, 0, len(byKey))
	for _, row := range byKey {
		if row.Requests > 0 {
			row.AvgLatencyMs /= int64(row.Requests)
		}
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Requests > rows[j].Requests })
	return UsageView{
		AttributionSource: "X-OmniRoute-Model / X-OmniRoute-Provider",
		Rows:              rows, Pools: domain.DedupPools(s.Store.Pools()), TotalRequests: total,
		Note: "按实际应答模型归因，不按 model=auto；同一请求多跳只计 1 次；共享池按 FreeTierPool 去重（NFR-03/R-06）",
	}
}

type TraceView struct {
	Traces       []domain.RequestTrace `json:"traces"`
	SwitchEvents []domain.SwitchEvent  `json:"switchEvents"`
}

func (s *Service) TraceView(limit int) TraceView {
	traces := s.Store.Traces()
	events := s.Store.SwitchEvents()
	if limit > 0 {
		if len(traces) > limit {
			traces = traces[len(traces)-limit:]
		}
		if len(events) > limit {
			events = events[len(events)-limit:]
		}
	}
	return TraceView{Traces: traces, SwitchEvents: events}
}

// --- PR-12: Switch decision explanation card (EX-31) ---

type SwitchDecisionCard struct {
	RequestID       string             `json:"requestId"`
	SessionKey      string             `json:"sessionKey"`
	Trigger         string             `json:"trigger"`
	FromModel       string             `json:"fromModel"`
	ToModel         string             `json:"toModel"`
	Reason          string             `json:"reason"`
	FirstByteBefore bool               `json:"firstByteBefore"`
	HandoffChars    int                `json:"handoffChars"`
	TruncatedMsgs   int                `json:"truncatedMessages"`
	ScoreFactors    map[string]float64 `json:"scoreFactors"`
	LatencyMs       int64              `json:"latencyMs"`
	CreatedAt       time.Time          `json:"createdAt"`
}

func (s *Service) SwitchDecisionCards(limit int) []SwitchDecisionCard {
	events := s.Store.SwitchEvents()
	if limit > 0 && len(events) > limit {
		events = events[len(events)-limit:]
	}
	// Map traceID -> trace for handoff info.
	traceMap := make(map[string]domain.RequestTrace)
	for _, t := range s.Store.Traces() {
		traceMap[t.RequestID] = t
	}
	cards := make([]SwitchDecisionCard, 0, len(events))
	for _, e := range events {
		card := SwitchDecisionCard{
			RequestID: e.RequestID, Trigger: e.Trigger,
			FromModel: e.FromModel, ToModel: e.ToModel, Reason: e.Reason,
			FirstByteBefore: e.FirstByteBefore, ScoreFactors: e.ScoreFactors,
			LatencyMs: e.LatencyMs, CreatedAt: e.CreatedAt,
		}
		if tr, ok := traceMap[e.RequestID]; ok {
			card.SessionKey = tr.SessionKey
			// Find handoff info from the hop that triggered this switch.
			for _, h := range tr.Hops {
				if h.ModelID == e.FromModel {
					card.HandoffChars = h.HandoffChars
					card.TruncatedMsgs = h.TruncatedMessages
					break
				}
			}
		}
		cards = append(cards, card)
	}
	return cards
}

// --- PR-15: Model health score + auto-demotion (EX-34) ---

type ModelHealth struct {
	ModelID      string  `json:"modelId"`
	SuccessRate  float64 `json:"successRate"`
	AvgLatencyMs int64   `json:"avgLatencyMs"`
	Samples      int     `json:"samples"`
	HealthScore  float64 `json:"healthScore"` // 0-100
	Status       string  `json:"status"`      // available | degraded
	Note         string  `json:"note,omitempty"`
}

func (s *Service) ComputeModelHealth() []ModelHealth {
	type acc struct {
		samples int
		success int
		latency int64
	}
	stats := make(map[string]*acc)
	for _, t := range s.Store.Traces() {
		if t.FinalModel == "" {
			continue
		}
		a := stats[t.FinalModel]
		if a == nil {
			a = &acc{}
			stats[t.FinalModel] = a
		}
		a.samples++
		if t.Status == "success" {
			a.success++
		}
		a.latency += t.TotalLatencyMs
	}
	eps := s.Store.Endpoints()
	ids := make([]string, 0, len(eps))
	for id := range eps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]ModelHealth, 0, len(ids))
	for _, id := range ids {
		ep := eps[id]
		h := ModelHealth{ModelID: id, Status: ep.Status}
		if a := stats[id]; a != nil && a.samples > 0 {
			h.Samples = a.samples
			h.SuccessRate = float64(a.success) / float64(a.samples)
			h.AvgLatencyMs = a.latency / int64(a.samples)
			// Health score: 70% success rate + 30% latency penalty (lower latency = better).
			latencyScore := 1.0
			if h.AvgLatencyMs > 5000 {
				latencyScore = 0.5
			} else if h.AvgLatencyMs > 2000 {
				latencyScore = 0.8
			}
			h.HealthScore = h.SuccessRate*70 + latencyScore*30
			// Auto-demote: success rate < 50% or health score < 50.
			if h.SuccessRate < 0.5 || h.HealthScore < 50 {
				if ep.Status == "available" {
					ep.Status = "degraded"
					ep.UpdatedAt = s.Now()
					s.Store.SaveEndpoint(ep)
					s.audit("system", "model_auto_demoted", id,
						fmt.Sprintf("successRate=%.2f healthScore=%.1f", h.SuccessRate, h.HealthScore))
					s.alert("model_degraded", id,
						fmt.Sprintf("健康分 %.1f，自动降为 degraded", h.HealthScore))
				}
				h.Status = "degraded"
				h.Note = "已自动降权"
			}
		}
		out = append(out, h)
	}
	return out
}

// --- PR-18: One-platform one-key one-combo pairing (EX-39) ---

type PlatformPairing struct {
	Platform   string `json:"platform"`
	ComboName  string `json:"comboName"`
	VirtualKey string `json:"virtualKey"`
	BudgetRule string `json:"budgetRule"`
	LaunchTag  string `json:"launchTag"`
}

// PairPlatform creates a combo + virtual key + budget rule for a platform (PR-18).
// This is the orchestration step that "收敛能力" into a ready-to-launch bundle.
func (s *Service) PairPlatform(role domain.Role, platform, comboName string, targets []string) (PlatformPairing, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return PlatformPairing{}, err
	}
	// Save combo (confirmed).
	if _, err := s.SaveCombo(role, SaveComboInput{
		Name: comboName, Strategy: "context-relay", Targets: targets,
		Confirm: true, InstanceID: "cn-main",
	}); err != nil {
		return PlatformPairing{}, err
	}
	// Generate virtual key: platform-combo-id.
	virtualKey := fmt.Sprintf("fk-%s-%s", platform, comboName)
	// Budget rule: 50% of available pool headroom.
	budgetRule := "50% pool headroom, resets daily"
	s.audit(string(role), "platform_paired", platform,
		fmt.Sprintf("combo=%s key=%s budget=%s", comboName, virtualKey, budgetRule))
	return PlatformPairing{
		Platform: platform, ComboName: comboName,
		VirtualKey: virtualKey, BudgetRule: budgetRule,
		LaunchTag: "omniroute launch " + platform,
	}, nil
}

// --- PR-28: A2A v1.0 shim ---

type A2AAgentCard struct {
	ProtocolVersion string          `json:"protocolVersion"` // "1.0"
	Name            string          `json:"name"`
	Description     string          `json:"description"`
	URL             string          `json:"url"`
	Endpoints       A2AEndpoints    `json:"endpoints"`
	Capabilities    A2ACapabilities `json:"capabilities"`
}

type A2AEndpoints struct {
	Tasks string `json:"tasks"` // /a2a/v1/tasks
}

type A2ACapabilities struct {
	Streaming    bool `json:"streaming"`
	MultipleTurn bool `json:"multipleTurn"`
}

type A2ATaskRequest struct {
	TaskID    string             `json:"taskId"`
	Messages  []provider.Message `json:"messages"`
	SessionID string             `json:"sessionId,omitempty"`
}

type A2ATaskResult struct {
	TaskID    string `json:"taskId"`
	Status    string `json:"status"` // completed | failed | routing
	Content   string `json:"content"`
	ModelUsed string `json:"modelUsed"`
	Switches  int    `json:"switches"`
}

func (s *Service) A2AAgentCard(publicURL string) A2AAgentCard {
	if publicURL == "" {
		publicURL = "http://127.0.0.1:20128"
	}
	return A2AAgentCard{
		ProtocolVersion: "1.0",
		Name:            "FreeRoute Hub",
		Description:     "免费模型路由网关 — 多平台四协议兼容",
		URL:             publicURL,
		Endpoints:       A2AEndpoints{Tasks: publicURL + "/a2a/v1/tasks"},
		Capabilities:    A2ACapabilities{Streaming: true, MultipleTurn: true},
	}
}

func (s *Service) ExecuteA2ATask(ctx context.Context, req A2ATaskRequest) (A2ATaskResult, error) {
	if req.TaskID == "" {
		req.TaskID = "a2a-" + fmt.Sprint(s.Now().UnixNano())
	}
	res, err := s.Router.Execute(ctx, router.RouteRequest{
		RequestID:      req.TaskID,
		ClientPlatform: "a2a",
		RequestedModel: "auto",
		Messages:       req.Messages,
		SessionHeader:  req.SessionID,
	})
	if err != nil {
		return A2ATaskResult{TaskID: req.TaskID, Status: "failed"}, err
	}
	return A2ATaskResult{
		TaskID: req.TaskID, Status: "completed",
		Content: res.Response.Content, ModelUsed: res.Trace.FinalModel,
		Switches: len(res.Switches),
	}, nil
}

// --- PR-29: Post-first-byte retry strategy ---

type RetryStrategy struct {
	Enabled       bool   `json:"enabled"`
	MaxRetryBytes int    `json:"maxRetryBytes"` // retry if first-byte interrupt before this many bytes
	Strategy      string `json:"strategy"`      // resume | restart
}

func (s *Service) GetRetryStrategy() RetryStrategy {
	return RetryStrategy{
		Enabled:       true,
		MaxRetryBytes: 512,
		Strategy:      "resume",
	}
}

// --- PR-30: Multi-instance aggregation ---

type InstanceAggregate struct {
	InstanceID    string `json:"instanceId"`
	Mode          string `json:"mode"`
	Online        bool   `json:"online"`
	ComboCount    int    `json:"comboCount"`
	EndpointCount int    `json:"endpointCount"`
	TotalUsage    int    `json:"totalUsage"`
	IsolatedCount int    `json:"isolatedCount"`
}

func (s *Service) AggregateInstances() []InstanceAggregate {
	var out []InstanceAggregate
	// In current single-instance mode, return the local instance view.
	insts := s.Store.Instances()
	for id, inst := range insts {
		eps := s.Store.Endpoints()
		isolated := 0
		for _, ep := range eps {
			if ep.Status == "isolated" {
				isolated++
			}
		}
		online := !inst.Disabled && inst.ProxyStatus == "online" && inst.AdminStatus == "online"
		out = append(out, InstanceAggregate{
			InstanceID:    id,
			Mode:          s.Cfg.Mode,
			Online:        online,
			ComboCount:    len(s.Store.Combos()),
			EndpointCount: len(eps),
			TotalUsage:    0, // usage count tracked in service layer, not store
			IsolatedCount: isolated,
		})
	}
	return out
}

// --- PR-31: Structured task state snapshot ---

type TaskSnapshot struct {
	ID                string    `json:"id"`
	SessionKey        string    `json:"sessionKey"`
	ComboName         string    `json:"comboName"`
	PinnedModel       string    `json:"pinnedModel,omitempty"`
	MessageCount      int       `json:"messageCount"`
	TruncatedMessages int       `json:"truncatedMessages"`
	HandoffChars      int       `json:"handoffChars"`
	Status            string    `json:"status"` // active | interrupted | recovered
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func (s *Service) SaveSnapshot(role domain.Role, sessionKey, comboName string) (TaskSnapshot, error) {
	if err := s.requireRole(role, domain.RoleMember); err != nil {
		return TaskSnapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := TaskSnapshot{
		ID:         fmt.Sprintf("snap-%d", s.Now().UnixNano()),
		SessionKey: sessionKey,
		ComboName:  comboName,
		Status:     "active",
		CreatedAt:  s.Now(),
		UpdatedAt:  s.Now(),
	}
	// Capture pinned model if session sticky exists
	if st, ok := s.sessionStickies[sessionKey]; ok {
		snap.PinnedModel = st.ModelID
	}
	s.taskSnapshots = append(s.taskSnapshots, snap)
	s.audit(string(role), "snapshot_saved", snap.ID, sessionKey)
	return snap, nil
}

func (s *Service) ListSnapshots() []TaskSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]TaskSnapshot(nil), s.taskSnapshots...)
	// Reverse: newest first
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func (s *Service) RestoreSnapshot(role domain.Role, snapID string) (TaskSnapshot, error) {
	if err := s.requireRole(role, domain.RoleMember); err != nil {
		return TaskSnapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.taskSnapshots {
		if s.taskSnapshots[i].ID == snapID {
			s.taskSnapshots[i].Status = "recovered"
			s.taskSnapshots[i].UpdatedAt = s.Now()
			s.audit(string(role), "snapshot_restored", snapID, s.taskSnapshots[i].SessionKey)
			return s.taskSnapshots[i], nil
		}
	}
	return TaskSnapshot{}, apix.NewError(apix.NotFound, "快照不存在", 404)
}

// --- PR-32: Three-platform independent distribution ---

type PlatformDistribution struct {
	Platform     string `json:"platform"` // workbuddy | feishu-aily | doubao
	ComboName    string `json:"comboName"`
	VirtualKey   string `json:"virtualKey"`
	BudgetRuleID string `json:"budgetRuleId"`
	LaunchTag    string `json:"launchTag"`
	Independent  bool   `json:"independent"` // not sharing global combo
}

func (s *Service) ConfigurePlatformDistribution(role domain.Role, dist PlatformDistribution) (PlatformDistribution, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return PlatformDistribution{}, err
	}
	if dist.Platform == "" || dist.ComboName == "" {
		return PlatformDistribution{}, apix.NewError(apix.ConfigInvalid, "platform 和 comboName 必填", 400)
	}
	if dist.VirtualKey == "" {
		dist.VirtualKey = fmt.Sprintf("olx_%d", s.Now().UnixNano())
	}
	if dist.BudgetRuleID == "" {
		dist.BudgetRuleID = "budget-" + dist.Platform
	}
	if dist.LaunchTag == "" {
		dist.LaunchTag = fmt.Sprintf("launch:%s:<sessionId>", dist.Platform)
	}
	dist.Independent = true
	s.mu.Lock()
	s.platformDists[dist.Platform] = dist
	s.mu.Unlock()
	s.audit(string(role), "platform_distribution_configured", dist.Platform, dist.ComboName)
	return dist, nil
}

func (s *Service) ListPlatformDistributions() []PlatformDistribution {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PlatformDistribution
	for _, d := range s.platformDists {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Platform < out[j].Platform })
	return out
}

// --- PR-22: Ollama fallback health check (EX-38) ---

type OllamaStatus struct {
	Running     bool   `json:"running"`
	Ready       bool   `json:"ready"`
	ModelLoaded string `json:"modelLoaded,omitempty"`
	Message     string `json:"message,omitempty"`
}

func (s *Service) CheckOllama() OllamaStatus {
	// In sandbox mode, we simulate Ollama availability based on whether the
	// ollama/qwen3:14b endpoint exists and is eligible.
	ep, ok := s.Store.Endpoints()["ollama/qwen3:14b"]
	if !ok {
		return OllamaStatus{Running: false, Ready: false, Message: "Ollama 端点未配置"}
	}
	if ep.Eligible() {
		return OllamaStatus{Running: true, Ready: true, ModelLoaded: ep.ModelID,
			Message: "Ollama 运行中，兜底模型已加载"}
	}
	return OllamaStatus{Running: true, Ready: false, Message: "Ollama 进程存在但模型未就绪，建议 ollama pull qwen3:14b"}
}

// --- PR-23: Policy weekly report (EX-42) ---

type PolicyChange struct {
	Type    string `json:"type"` // added | retired | tos_changed | pricing_changed
	ModelID string `json:"modelId"`
	Detail  string `json:"detail"`
}

type PolicyWeeklyReport struct {
	GeneratedAt time.Time      `json:"generatedAt"`
	Changes     []PolicyChange `json:"changes"`
	UpgradeRisk string         `json:"upgradeRisk"` // ok | needs_adjustment | blocked
	Note        string         `json:"note,omitempty"`
}

func (s *Service) GeneratePolicyReport() PolicyWeeklyReport {
	// Compare current catalog endpoints against a snapshot.
	// In sandbox mode, we derive changes from existing endpoints' status.
	eps := s.Store.Endpoints()
	var changes []PolicyChange
	for id, ep := range eps {
		if ep.TosFlag == "avoid" {
			changes = append(changes, PolicyChange{
				Type: "tos_changed", ModelID: id,
				Detail: "ToS 标为 avoid，已禁止入链（R-04）",
			})
		}
		if ep.Status == "isolated" {
			changes = append(changes, PolicyChange{
				Type: "retired", ModelID: id,
				Detail: "端点已隔离：" + ep.IsolatedReason,
			})
		}
	}
	if len(changes) == 0 {
		changes = append(changes, PolicyChange{Type: "none", Detail: "本周无政策变更"})
	}
	return PolicyWeeklyReport{
		GeneratedAt: s.Now(), Changes: changes,
		UpgradeRisk: "ok",
		Note:        "基于当前目录快照；P2 将接入 Radar pricing 自动对比",
	}
}

// --- PR-14: Quota exhaustion prediction (EX-33) ---

type PoolForecast struct {
	PoolID          string    `json:"poolId"`
	PoolName        string    `json:"poolName"`
	RemainingTokens int64     `json:"remainingTokens"`
	TotalTokens     int64     `json:"totalTokens"`
	Window          string    `json:"quotaWindow"`
	RatePerHour     float64   `json:"ratePerHour"` // tokens/hour consumed from traces
	EstimatedTopAt  time.Time `json:"estimatedTopAt,omitempty"`
	Warning         string    `json:"warning,omitempty"`
}

func (s *Service) ForecastPools() []PoolForecast {
	pools := s.Store.Pools()
	traces := s.Store.Traces()
	// Aggregate token consumption per pool over the last hour.
	type consumption struct {
		tokens   int64
		earliest time.Time
		latest   time.Time
	}
	consByPool := make(map[string]*consumption)
	oneHourAgo := s.Now().Add(-1 * time.Hour)
	for _, t := range traces {
		if t.CreatedAt.Before(oneHourAgo) {
			continue
		}
		// Attribute tokens to the pool of the final responding model's endpoint.
		ep, ok := s.Store.Endpoints()[t.FinalModel]
		if !ok {
			continue
		}
		c, ok := consByPool[ep.PoolID]
		if !ok {
			c = &consumption{earliest: t.CreatedAt}
			consByPool[ep.PoolID] = c
		}
		c.tokens += t.TokensIn + t.TokensOut
		c.latest = t.CreatedAt
	}
	forecasts := make([]PoolForecast, 0, len(pools))
	for _, p := range pools {
		remaining := p.Remaining()
		f := PoolForecast{
			PoolID: p.ID, PoolName: p.Name,
			RemainingTokens: remaining, TotalTokens: p.Total,
			Window: p.Window,
		}
		c, ok := consByPool[p.ID]
		if !ok || c.tokens == 0 {
			f.Warning = "近 1 小时无消耗数据"
			forecasts = append(forecasts, f)
			continue
		}
		elapsed := c.latest.Sub(c.earliest).Hours()
		if elapsed <= 0 {
			elapsed = 1.0 / 60 // assume 1 minute
		}
		f.RatePerHour = float64(c.tokens) / elapsed
		if f.RatePerHour > 0 {
			hoursLeft := float64(remaining) / f.RatePerHour
			f.EstimatedTopAt = s.Now().Add(time.Duration(hoursLeft * float64(time.Hour)))
			if hoursLeft < 24 {
				f.Warning = fmt.Sprintf("预计 %.1f 小时后触顶", hoursLeft)
			} else if hoursLeft < 72 {
				f.Warning = fmt.Sprintf("预计 %.1f 天后触顶", hoursLeft/24)
			}
		}
		forecasts = append(forecasts, f)
	}
	return forecasts
}

// --- PR-10: Baseline from real traces + ToS conclusions (no fabricated "verified") ---

type BaselineReport struct {
	MinSamples int                    `json:"minSamples"`
	Entries    []domain.BaselineEntry `json:"entries"`
	Note       string                 `json:"note"`
}

func (s *Service) BuildBaseline() BaselineReport {
	type acc struct {
		samples int
		success int
		latency int64
	}
	stats := make(map[string]*acc)
	for _, tr := range s.Store.Traces() {
		if tr.FinalModel == "" {
			continue
		}
		a := stats[tr.FinalModel]
		if a == nil {
			a = &acc{}
			stats[tr.FinalModel] = a
		}
		a.samples++
		if tr.Status == "success" {
			a.success++
		}
		a.latency += tr.TotalLatencyMs
	}
	eps := s.Store.Endpoints()
	ids := make([]string, 0, len(eps))
	for id := range eps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	entries := make([]domain.BaselineEntry, 0, len(ids))
	for _, id := range ids {
		ep := eps[id]
		e := domain.BaselineEntry{
			Provider: ep.Provider, ModelID: ep.ModelID,
			SupportsTools: ep.SupportsTools, ContextWindow: ep.ContextWindow,
			ToSStatus: "待验证", Verified: ep.VerifiedToS,
		}
		if ep.TosFlag == "avoid" {
			e.ToSStatus = "tos: avoid（禁止入链）"
			e.Note = "按 R-04 排除"
		} else if ep.VerifiedToS {
			e.ToSStatus = "已验证"
		}
		if a := stats[id]; a != nil && a.samples > 0 {
			e.Samples = a.samples
			e.SuccessRate = float64(a.success) / float64(a.samples)
			e.AvgTTFTMs = int(a.latency / int64(a.samples))
		}
		if e.Samples < s.Cfg.BaselineMin || !ep.VerifiedToS {
			e.Note = appendNote(e.Note, "样本不足，置信度低 / ToS 待实测")
		}
		entries = append(entries, e)
	}
	return BaselineReport{
		MinSamples: s.Cfg.BaselineMin, Entries: entries,
		Note: "所有条目来自实测轨迹与目录事实；未逐家核对 ToS 的端点一律标注「待验证」（PR-10/NFR-06）",
	}
}

func appendNote(base, extra string) string {
	if base == "" {
		return extra
	}
	return base + "；" + extra
}

// --- PR-16: Webhooks + surge detection (EX-37) ---

func (s *Service) RegisterWebhook(role domain.Role, url string, events []string) (domain.WebhookConfig, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return domain.WebhookConfig{}, err
	}
	if url == "" {
		return domain.WebhookConfig{}, apix.NewError(apix.ConfigInvalid, "webhook URL 不能为空", 400)
	}
	if len(events) == 0 {
		events = []string{"isolation", "connectionauth_failed", "quota_critical"}
	}
	w := domain.WebhookConfig{
		ID: fmt.Sprintf("wh-%d", s.Now().UnixNano()), URL: url,
		Events: events, Active: true, CreatedAt: s.Now(),
	}
	s.Store.SaveWebhook(w)
	s.audit(string(role), "webhook_registered", w.ID, url)
	return w, nil
}

func (s *Service) ListWebhooks() []domain.WebhookConfig {
	return s.Store.Webhooks()
}

// publishWebhook delivers a webhook event to registered endpoints matching the event type.
// P0/P1 sandbox: records an alert; production would POST the payload to wh.URL.
func (s *Service) publishWebhook(event, target, message string, detail any) {
	for _, wh := range s.Store.Webhooks() {
		if !wh.Active {
			continue
		}
		matched := false
		for _, e := range wh.Events {
			if e == event || e == "*" {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		s.alert("webhook:"+event, target, message)
	}
}

// DetectSurge checks recent traces for 401/403 or 429 surges per endpoint (PR-16).
// 401/403 surge -> auto-isolate (account revoked). 429 surge -> alert only.
func (s *Service) DetectSurge(endpointID string, threshold int) {
	if threshold <= 0 {
		threshold = 3
	}
	now := s.Now()
	var count429, count401 int
	for _, t := range s.Store.Traces() {
		if now.Sub(t.CreatedAt) > 5*time.Minute {
			continue
		}
		for _, h := range t.Hops {
			if h.ModelID != endpointID {
				continue
			}
			switch h.StatusCode {
			case 429:
				count429++
			case 401, 403:
				count401++
			}
		}
	}
	if count401 >= 1 {
		if ep, ok := s.Store.Endpoints()[endpointID]; ok && ep.Status != "isolated" {
			ep.Status = "isolated"
			ep.IsolatedReason = fmt.Sprintf("connectionauth_failed: 401/403 激增 %d 次", count401)
			ep.UpdatedAt = now
			s.Store.SaveEndpoint(ep)
			iso := domain.Isolation{
				ID:         fmt.Sprintf("iso-%d", now.UnixNano()),
				EndpointID: endpointID,
				Reason:     ep.IsolatedReason,
				Evidence:   fmt.Sprintf("401/403 激增: %d 次", count401),
				CreatedAt:  now, Active: true,
			}
			s.Store.SaveIsolation(iso)
			s.alert("connectionauth_failed", endpointID, ep.IsolatedReason)
			s.publishWebhook("connectionauth_failed", endpointID, ep.IsolatedReason, iso)
		}
	}
	if count429 >= threshold {
		s.alert("quota_critical", endpointID, fmt.Sprintf("429 激增 %d 次（5 分钟内），可能触发免费额度上限", count429))
		s.publishWebhook("quota_critical", endpointID, fmt.Sprintf("429 surge: %d", count429), nil)
	}
}
