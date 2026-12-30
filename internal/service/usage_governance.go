package service

import (
	"context"
	"fmt"
	"sort"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/domain"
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
