// Package router implements deterministic P0 routing: ordered combo, proactive headroom
// downgrade, pre-first-byte failover, bounded context-relay handoff and actual-model attribution.
package router

import (
	"context"
	"fmt"
	"time"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/config"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/provider"
	"freeroute-hub/internal/store"
)

type Router struct {
	Cfg     config.Config
	Store   store.Store
	Adapter provider.Adapter
	Now     func() time.Time
	// SessionStickyFn is injected by Service to enable LKGP session affinity (PR-13).
	// It returns the currently pinned model for a sessionKey, or "" if none.
	SessionStickyFn func(sessionKey string) string
	// PinSessionFn pins a session to a model after a successful response (PR-13).
	PinSessionFn func(sessionKey, modelID string)
}

func New(cfg config.Config, s store.Store, a provider.Adapter) *Router {
	return &Router{Cfg: cfg, Store: s, Adapter: a, Now: time.Now}
}

type RouteRequest struct {
	RequestID      string
	ClientPlatform string // workbuddy | dsh | agent | ...
	RequestedModel string // named combo (e.g. workbuddy) or locked model id
	Messages       []provider.Message
	Stream         bool
	SessionHeader  string
	Scenario       string
	Headers        map[string]string
	// StreamSink forwards upstream deltas to the client as they arrive.
	StreamSink func(delta string)
}

type RouteResult struct {
	Trace    domain.RequestTrace
	Switches []domain.SwitchEvent
	Response provider.CompletionResponse
}

func (r *Router) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Execute runs one request through the ordered candidate chain.
// R-01: allowed to switch only before first byte. R-02: midstream failure -> stream_error, never "seamless".
func (r *Router) Execute(ctx context.Context, req RouteRequest) (RouteResult, error) {
	combos := r.Store.Combos()
	combo, ok := combos[req.RequestedModel]
	if !ok {
		return RouteResult{}, apix.NewError(apix.ConfigInvalid, fmt.Sprintf("combo %q 不存在", req.RequestedModel), 400)
	}
	endpoints := r.Store.Endpoints()
	pools := r.Store.Pools()
	now := r.now()
	requireTools := req.ClientPlatform == "workbuddy" || req.ClientPlatform == "dsh" || req.ClientPlatform == ""
	minContext := 0
	if req.ClientPlatform == "dsh" {
		minContext = 98304 // PR-20 hard requirement
	}
	if errs := domain.ValidateCombo(combo, endpoints, domain.Requirement{
		NeedTools: requireTools, MinContext: minContext, Region: "cn",
	}); len(errs) > 0 {
		return RouteResult{}, apix.WrapError(apix.ConfigInvalid, "combo 校验失败", 400, fmt.Errorf("%v", errs))
	}
	candidates := domain.OrderedCandidates(combo, endpoints)
	if len(candidates) == 0 {
		return RouteResult{}, apix.NewError(apix.UpstreamExhausted, "没有可用的候选模型", 503)
	}
	if combo.Status == domain.ComboFrozen && len(candidates) > 1 {
		candidates = candidates[:1] // PR-21: locked mode forbids failover
	}

	firstUserMsg := ""
	for _, m := range req.Messages {
		if m.Role == "user" {
			firstUserMsg = m.Content
			break
		}
	}
	sessionKey, sessionSource := domain.DeriveSessionKey(req.SessionHeader, firstUserMsg)
	requestID := req.RequestID
	if requestID == "" {
		requestID = fmt.Sprintf("req-%d", now.UnixNano())
	}
	trace := domain.RequestTrace{
		RequestID:         requestID,
		SessionKey:        sessionKey,
		SessionKeySource:  sessionSource,
		ClientPlatform:    req.ClientPlatform,
		RequestedModel:    req.RequestedModel,
		AttributionSource: "X-OmniRoute-Model",
		CreatedAt:         now,
	}
	result := RouteResult{Trace: trace}

	// R-03 proactive headroom downgrade before any upstream call (first-byte-before by construction).
	ordered, headroomReason := domain.ApplyHeadroom(candidates, pools, r.Cfg.Headroom, requireTools)
	if headroomReason != "" {
		from := candidates[0]
		to := ordered[0]
		result.Switches = append(result.Switches, domain.SwitchEvent{
			ID:              trace.RequestID + "+0",
			RequestID:       trace.RequestID,
			Trigger:         "proactive_headroom",
			FromModel:       from.ID,
			ToModel:         to.ID,
			FirstByteBefore: true,
			Reason:          headroomReason,
			ScoreFactors: map[string]float64{
				"headroom":  endpointHeadroom(from, pools),
				"threshold": r.Cfg.Headroom,
			},
			CreatedAt: now,
		})
		candidates = ordered
	}

	// PR-13 LKGP: if this session is already pinned to a model, prefer it first.
	// This is session-level affinity — it does NOT modify the global combo.
	if r.SessionStickyFn != nil {
		pinned := r.SessionStickyFn(trace.SessionKey)
		if pinned != "" {
			idx := -1
			for i, c := range candidates {
				if c.ID == pinned {
					idx = i
					break
				}
			}
			if idx > 0 {
				// Move pinned model to front, preserving relative order of the rest.
				pinnedEp := candidates[idx]
				rest := make([]domain.ModelEndpoint, 0, len(candidates)-1)
				rest = append(rest, candidates[:idx]...)
				rest = append(rest, candidates[idx+1:]...)
				candidates = append([]domain.ModelEndpoint{pinnedEp}, rest...)
				result.Switches = append(result.Switches, domain.SwitchEvent{
					ID:              trace.RequestID + "+sticky",
					RequestID:       trace.RequestID,
					Trigger:         "session_sticky",
					FromModel:       rest[0].ID,
					ToModel:         pinnedEp.ID,
					FirstByteBefore: true,
					Reason:          fmt.Sprintf("会话亲和（LKGP）：优先使用上次成功的模型 %s", pinnedEp.ID),
					CreatedAt:       now,
				})
			}
		}
	}

	deadline := now.Add(r.Cfg.FallbackBudget)
	started := now
	maxAttempts := r.Cfg.FallbackAttempts
	if maxAttempts <= 0 || maxAttempts > len(candidates) {
		maxAttempts = len(candidates)
	}
	for i, ep := range candidates {
		if i >= maxAttempts {
			break
		}
		if r.now().After(deadline) && i > 0 {
			break
		}
		hop := domain.Hop{Index: i + 1, ModelID: ep.ID, Provider: ep.Provider}
		call := provider.CompletionRequest{
			Model:          ep.ID,
			Messages:       req.Messages,
			Stream:         req.Stream,
			SessionKey:     sessionKey,
			ClientPlatform: req.ClientPlatform,
			AttemptIndex:   i + 1,
			Scenario:       req.Scenario,
			Headers:        req.Headers,
			StreamSink:     req.StreamSink,
		}
		if i > 0 && combo.Strategy == "context-relay" {
			summary, chars, trunc := provider.BuildHandoff(req.Messages)
			call.HandoffSummary = summary
			call.HandoffChars = chars
			call.TruncatedMessages = trunc
			hop.HandoffChars = chars
			hop.TruncatedMessages = trunc
		}

		resp, err := r.Adapter.Complete(ctx, ep, call)
		if err != nil {
			resp = provider.CompletionResponse{ErrorCode: "5xx", StatusCode: 503}
		}
		hop.StatusCode = resp.StatusCode
		hop.LatencyMs = resp.LatencyMs
		hop.Error = resp.ErrorCode

		if resp.ErrorCode != "" {
			if resp.FirstByteSent {
				// R-02: first byte already visible -> cannot failover; record honestly.
				hop.FirstByteBefore = false
				trace.Hops = append(trace.Hops, hop)
				trace.Status = "stream_error"
				trace.ErrorCode = "MIDSTREAM_ERROR"
				trace.TotalLatencyMs = time.Since(started).Milliseconds()
				result.Trace = trace
				result.Switches = append(result.Switches, domain.SwitchEvent{
					ID:              trace.RequestID + fmt.Sprintf("+%d", i+1),
					RequestID:       trace.RequestID,
					Trigger:         "midstream",
					FromModel:       ep.ID,
					ToModel:         "—",
					FirstByteBefore: false,
					Reason:          "首字节已输出后上游中断；按 NFR-05 不可 failover，发送 stream_error",
					LatencyMs:       resp.LatencyMs,
					CreatedAt:       now,
				})
				r.persist(result)
				return result, apix.NewError(apix.UpstreamExhausted, "上游在首字节后中断，无法自动切换", 502)
			}
			// Pre-first-byte 429/5xx: safe to try the next ordered target.
			hop.FirstByteBefore = true
			trace.Hops = append(trace.Hops, hop)
			if i+1 < len(candidates) {
				next := candidates[i+1].ID
				result.Switches = append(result.Switches, domain.SwitchEvent{
					ID:              trace.RequestID + fmt.Sprintf("+%d", i+1),
					RequestID:       trace.RequestID,
					Trigger:         resp.ErrorCode,
					FromModel:       ep.ID,
					ToModel:         next,
					FirstByteBefore: true,
					Reason:          fmt.Sprintf("上游 %s（首字节前），按 combo 顺序切换", resp.ErrorCode),
					ScoreFactors:    map[string]float64{"headroom": endpointHeadroom(ep, pools)},
					LatencyMs:       resp.LatencyMs,
					CreatedAt:       now,
				})
			}
			continue
		}

		hop.FirstByteBefore = true
		trace.Hops = append(trace.Hops, hop)

		// PR-17: exit-side format guardrail — validate tool_calls / JSON before committing.
		// If invalid and another candidate remains, switch pre-first-byte (we haven't streamed yet).
		formatInvalid := !resp.JSONValid || !resp.ToolCallsValid
		if formatInvalid && i+1 < len(candidates) {
			next := candidates[i+1].ID
			result.Switches = append(result.Switches, domain.SwitchEvent{
				ID:              trace.RequestID + fmt.Sprintf("+%d", i+1),
				RequestID:       trace.RequestID,
				Trigger:         "format_drift",
				FromModel:       ep.ID,
				ToModel:         next,
				FirstByteBefore: true,
				Reason:          fmt.Sprintf("出口校验失败：JSONValid=%v ToolCallsValid=%v，同请求内切下一模型（EX-36）", resp.JSONValid, resp.ToolCallsValid),
				ScoreFactors:    map[string]float64{"jsonValid": boolToFloat(resp.JSONValid), "toolCallsValid": boolToFloat(resp.ToolCallsValid)},
				LatencyMs:       resp.LatencyMs,
				CreatedAt:       now,
			})
			// Record as a bad case in the regression set.
			r.Store.SaveBadCase(domain.BadCase{
				ID:        fmt.Sprintf("bad-%s-%d", trace.RequestID, i+1),
				ModelID:   ep.ID,
				RequestID: trace.RequestID,
				Reason:    "format_drift",
				Detail:    fmt.Sprintf("JSONValid=%v ToolCallsValid=%v", resp.JSONValid, resp.ToolCallsValid),
				CreatedAt: now,
			})
			continue
		}

		trace.FinalModel = resp.Model // NFR-03: actual responding model, never req.RequestedModel
		trace.FinalProvider = resp.Provider
		trace.Status = "success"
		trace.TokensIn = resp.TokensIn
		trace.TokensOut = resp.TokensOut
		trace.TotalLatencyMs = time.Since(started).Milliseconds()
		result.Trace = trace
		result.Response = resp
		r.deductPool(pools, ep.PoolID, resp.TokensIn+resp.TokensOut)
		r.persist(result)
		// PR-13 LKGP: pin this session to the successful model for subsequent requests.
		if r.PinSessionFn != nil {
			r.PinSessionFn(trace.SessionKey, resp.Model)
		}
		return result, nil
	}

	trace.Status = "failed"
	trace.ErrorCode = "UPSTREAM_EXHAUSTED"
	trace.TotalLatencyMs = time.Since(started).Milliseconds()
	result.Trace = trace
	r.persist(result)
	return result, apix.NewError(apix.UpstreamExhausted, "所有候选模型均不可用，请检查额度与顺序链", 503)
}

func (r *Router) deductPool(pools map[string]domain.FreeTierPool, poolID string, tokens int64) {
	if poolID == "" || tokens <= 0 {
		return
	}
	p, ok := pools[poolID]
	if !ok || p.Total <= 0 { // unlimited local pool (Ollama)
		return
	}
	p.Used += tokens
	p.UpdatedAt = r.now()
	r.Store.SavePool(p)
}

func (r *Router) persist(res RouteResult) {
	r.Store.SaveTrace(res.Trace)
	for _, ev := range res.Switches {
		r.Store.SaveSwitchEvent(ev)
	}
}

func endpointHeadroom(ep domain.ModelEndpoint, pools map[string]domain.FreeTierPool) float64 {
	if p, ok := pools[ep.PoolID]; ok {
		return p.Headroom()
	}
	return ep.Headroom()
}

func boolToFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
