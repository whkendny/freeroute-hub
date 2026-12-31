package domain

import (
	"fmt"
	"sort"
	"strings"
)

// ValidStrategies are the verified OmniRoute strategies used by P0 templates.
var ValidStrategies = map[string]bool{
	"context-relay":     true,
	"priority":          true,
	"fill-first":        true,
	"headroom":          true,
	"expiry-first":      true,
	"context-optimized": true,
	"cache-optimized":   true,
	"auto":              true,
}

// Requirement captures client capability constraints (PR-03, PRD §6.1).
type Requirement struct {
	NeedTools  bool
	MinContext int // e.g. 98304 for dsh (PR-11/PR-20), 0 for WorkBuddy
	Region     string
}

// ValidateCombo applies R-01/R-03/R-04/R-05 deterministically. It returns every failing target
// rather than stopping at the first so the UI can list all errors (PR-03 Accept).
func ValidateCombo(c Combo, endpoints map[string]ModelEndpoint, req Requirement) []string {
	var errs []string
	if strings.TrimSpace(c.Name) == "" {
		errs = append(errs, "comboName 不能为空")
	}
	if !ValidStrategies[c.Strategy] {
		errs = append(errs, fmt.Sprintf("不支持的策略 %q", c.Strategy))
	}
	if len(c.Targets) == 0 {
		errs = append(errs, "targets 至少需要 1 个模型")
	}
	seen := make(map[string]bool)
	for i, id := range c.Targets {
		ep, ok := endpoints[id]
		if !ok {
			errs = append(errs, fmt.Sprintf("第 %d 位 target %q 不在可用目录中", i+1, id))
			continue
		}
		if seen[id] {
			errs = append(errs, fmt.Sprintf("第 %d 位 target %q 重复", i+1, id))
		}
		seen[id] = true
		if ep.TosFlag == "avoid" {
			errs = append(errs, fmt.Sprintf("第 %d 位 target %q 命中 tos: avoid（R-04）", i+1, id))
		}
		if ep.Status == "isolated" {
			errs = append(errs, fmt.Sprintf("第 %d 位 target %q 已隔离，不可入链（R-04）", i+1, id))
		}
		if ep.Status == "probing" || ep.Status == "discovered" {
			errs = append(errs, fmt.Sprintf("第 %d 位 target %q 未完成验活/余额对账", i+1, id))
		}
		if req.NeedTools && !ep.SupportsTools {
			errs = append(errs, fmt.Sprintf("第 %d 位 target %q 不支持工具调用，不可用于 WorkBuddy/dsh 链（PR-03/R-03）", i+1, id))
		}
		if req.MinContext > 0 && ep.ContextWindow < req.MinContext {
			errs = append(errs, fmt.Sprintf("第 %d 位 target %q 上下文 %d < 要求 %d（PR-20）", i+1, id, ep.ContextWindow, req.MinContext))
		}
		if req.Region == "cn" && ep.Region == "overseas" {
			errs = append(errs, fmt.Sprintf("第 %d 位 target %q 为海外端点，国内实例默认排除（R-05）", i+1, id))
		}
	}
	return errs
}

// OrderedCandidates returns eligible targets in the exact user-defined order (PR-03).
func OrderedCandidates(c Combo, endpoints map[string]ModelEndpoint) []ModelEndpoint {
	out := make([]ModelEndpoint, 0, len(c.Targets))
	for _, id := range c.Targets {
		ep, ok := endpoints[id]
		if !ok || !ep.Eligible() || ep.TosFlag == "avoid" {
			continue
		}
		out = append(out, ep)
	}
	return out
}

// ApplyHeadroom proactively downgrades an endpoint whose pool headroom is below threshold (R-03).
// If the first target is the only tool-capable candidate, it must not be skipped.
func ApplyHeadroom(candidates []ModelEndpoint, pools map[string]FreeTierPool, threshold float64, needTools bool) ([]ModelEndpoint, string) {
	if len(candidates) <= 1 {
		return candidates, ""
	}
	toolCapable := 0
	for _, c := range candidates {
		if !needTools || c.SupportsTools {
			toolCapable++
		}
	}
	reordered := make([]ModelEndpoint, len(candidates))
	copy(reordered, candidates)
	first := reordered[0]
	pool, ok := pools[first.PoolID]
	headroom := first.Headroom()
	if ok {
		headroom = pool.Headroom()
	}
	if headroom >= threshold {
		return reordered, ""
	}
	if needTools && toolCapable <= 1 {
		return reordered, ""
	}
	// Deterministic stable partition: sufficient-headroom candidates first, preserving relative order.
	high := make([]ModelEndpoint, 0, len(reordered))
	low := make([]ModelEndpoint, 0, len(reordered))
	for _, ep := range reordered {
		if endpointHeadroom(ep, pools) >= threshold {
			high = append(high, ep)
		} else {
			low = append(low, ep)
		}
	}
	reordered = append(high, low...)
	if reordered[0].ID == first.ID {
		return candidates, ""
	}
	reason := fmt.Sprintf("proactive_headroom: %s 余量 %.1f%% 低于阈值 %.1f%%，评分降权", first.ID, headroom*100, threshold*100)
	return reordered, reason
}

func endpointHeadroom(ep ModelEndpoint, pools map[string]FreeTierPool) float64 {
	if p, ok := pools[ep.PoolID]; ok {
		return p.Headroom()
	}
	return ep.Headroom()
}

// PoolDedupUsage aggregates token usage by FreeTierPool, never summing endpoints in the same pool (R-06).
type PoolUsage struct {
	PoolID          string   `json:"poolId"`
	Name            string   `json:"name"`
	Window          string   `json:"quotaWindow"`
	TotalTokens     int64    `json:"totalTokens"`
	UsedTokens      int64    `json:"usedTokens"`
	RemainingTokens int64    `json:"remainingTokens"`
	SharedBy        []string `json:"sharedBy"`
}

func DedupPools(pools map[string]FreeTierPool) []PoolUsage {
	ids := make([]string, 0, len(pools))
	for id := range pools {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]PoolUsage, 0, len(ids))
	for _, id := range ids {
		p := pools[id]
		out = append(out, PoolUsage{
			PoolID:          p.ID,
			Name:            p.Name,
			Window:          p.Window,
			TotalTokens:     p.Total,
			UsedTokens:      p.Used,
			RemainingTokens: p.Remaining(),
			SharedBy:        append([]string(nil), p.SharedBy...),
		})
	}
	return out
}
