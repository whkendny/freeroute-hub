package service

import (
	"fmt"
	"sort"
	"strings"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/store"
)

type SaveComboInput struct {
	Name             string   `json:"name"`
	Strategy         string   `json:"strategy"`
	Targets          []string `json:"targets"`
	SessionStrategy  string   `json:"sessionStrategy"`
	CompressionLevel string   `json:"compressionLevel"`
	ExpectedVersion  int      `json:"expectedVersion,omitempty"` // optimistic concurrency
	IdempotencyKey   string   `json:"idempotencyKey,omitempty"`  // PRD §13 idempotency
	MinContext       int      `json:"minContext,omitempty"`
	Confirm          bool     `json:"confirm"` // 二次确认
	InstanceID       string   `json:"instanceId,omitempty"`
}

type SaveComboResult struct {
	Combo      domain.Combo          `json:"combo"`
	Snapshot   domain.ConfigSnapshot `json:"snapshot"`
	Diff       []string              `json:"diff"`
	Idempotent bool                  `json:"idempotent"`
}

func (s *Service) SaveCombo(role domain.Role, in SaveComboInput) (SaveComboResult, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return SaveComboResult{}, err
	}
	if err := s.requireDualChannel(instanceOrDefault(s.Store, in.InstanceID)); err != nil {
		return SaveComboResult{}, err
	}
	if strings.TrimSpace(in.Name) == "" {
		return SaveComboResult{}, apix.NewError(apix.ConfigInvalid, "comboName 必填", 400)
	}
	if !in.Confirm {
		return SaveComboResult{}, apix.NewError(apix.ConfigInvalid, "保存并生效需要二次确认（confirm=true）", 400)
	}
	combos := s.Store.Combos()
	prev, exists := combos[in.Name]
	if exists && prev.Status == domain.ComboFrozen {
		return SaveComboResult{}, apix.NewError(apix.ComboFrozen, "评测锁定中，combo 已冻结不可编辑", 409)
	}
	if in.IdempotencyKey != "" {
		for _, snap := range s.Store.Snapshots(in.Name) {
			if snap.Reason == "idempotency:"+in.IdempotencyKey && exists {
				return SaveComboResult{Combo: prev, Snapshot: snap, Idempotent: true}, nil
			}
		}
	}
	if in.ExpectedVersion > 0 && exists && prev.Version != in.ExpectedVersion {
		return SaveComboResult{}, apix.NewError(apix.ComboConflict, "版本冲突：请载入最新配置后重试", 409)
	}
	c := domain.Combo{
		Name: in.Name, Strategy: in.Strategy, Targets: append([]string(nil), in.Targets...),
		SessionStrategy: in.SessionStrategy, CompressionLevel: in.CompressionLevel,
		Status: domain.ComboActive, Version: 1, UpdatedAt: s.Now(),
	}
	if exists {
		c.Version = prev.Version + 1
	}
	if c.SessionStrategy == "" {
		c.SessionStrategy = "lkgp"
	}
	if c.CompressionLevel == "" {
		c.CompressionLevel = "standard"
	}
	if errs := domain.ValidateCombo(c, s.Store.Endpoints(), domain.Requirement{
		NeedTools: true, MinContext: in.MinContext, Region: "cn",
	}); len(errs) > 0 {
		return SaveComboResult{}, apix.WrapError(apix.ConfigInvalid, "combo 校验失败", 400, fmt.Errorf("%s", strings.Join(errs, "; ")))
	}
	// R-09: snapshot before change (audit + rollback).
	reason := "combo_update"
	if in.IdempotencyKey != "" {
		reason = "idempotency:" + in.IdempotencyKey
	}
	snap := domain.ConfigSnapshot{
		ID:        fmt.Sprintf("snap-%d", s.Now().UnixNano()),
		ComboName: c.Name, Version: c.Version, Strategy: c.Strategy,
		Targets:   append([]string(nil), c.Targets...),
		CreatedBy: string(role), Reason: reason, CreatedAt: s.Now(),
	}
	diff := diffTargets(prev.Targets, c.Targets, exists)
	s.Store.SaveSnapshot(snap)
	s.Store.SaveCombo(c)
	s.audit(string(role), "combo_saved", c.Name, fmt.Sprintf("v%d -> v%d; %s", prev.Version, c.Version, strings.Join(diff, "; ")))
	return SaveComboResult{Combo: c, Snapshot: snap, Diff: diff}, nil
}

type RollbackComboInput struct {
	Name       string `json:"name"`
	SnapshotID string `json:"snapshotId"`
	InstanceID string `json:"instanceId,omitempty"`
}

func (s *Service) RollbackCombo(role domain.Role, in RollbackComboInput) (SaveComboResult, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return SaveComboResult{}, err
	}
	if err := s.requireDualChannel(instanceOrDefault(s.Store, in.InstanceID)); err != nil {
		return SaveComboResult{}, err
	}
	prev, ok := s.Store.Combos()[in.Name]
	if !ok {
		return SaveComboResult{}, apix.NewError(apix.ConfigInvalid, "combo 不存在", 404)
	}
	if prev.Status == domain.ComboFrozen {
		return SaveComboResult{}, apix.NewError(apix.ComboFrozen, "评测锁定中不可回滚", 409)
	}
	var target *domain.ConfigSnapshot
	for _, snap := range s.Store.Snapshots(in.Name) {
		if snap.ID == in.SnapshotID {
			cp := snap
			target = &cp
			break
		}
	}
	if target == nil {
		return SaveComboResult{}, apix.NewError(apix.NotFound, "快照不存在", 404)
	}
	c := domain.Combo{
		Name: in.Name, Strategy: target.Strategy, Targets: append([]string(nil), target.Targets...),
		SessionStrategy: prev.SessionStrategy, CompressionLevel: prev.CompressionLevel,
		Status: domain.ComboActive, Version: prev.Version + 1, UpdatedAt: s.Now(),
	}
	if errs := domain.ValidateCombo(c, s.Store.Endpoints(), domain.Requirement{NeedTools: true, Region: "cn"}); len(errs) > 0 {
		return SaveComboResult{}, apix.WrapError(apix.ConfigInvalid, "回滚目标校验失败", 400, fmt.Errorf("%s", strings.Join(errs, "; ")))
	}
	snap := domain.ConfigSnapshot{
		ID: fmt.Sprintf("snap-%d", s.Now().UnixNano()), ComboName: c.Name, Version: c.Version,
		Strategy: c.Strategy, Targets: append([]string(nil), c.Targets...),
		CreatedBy: string(role), Reason: "rollback_to:" + in.SnapshotID, CreatedAt: s.Now(),
	}
	s.Store.SaveSnapshot(snap)
	s.Store.SaveCombo(c)
	s.audit(string(role), "combo_rolled_back", c.Name, "to "+in.SnapshotID)
	return SaveComboResult{Combo: c, Snapshot: snap}, nil
}

func (s *Service) SetComboFreeze(role domain.Role, name string, frozen bool, instanceID string) (domain.Combo, error) {
	if err := s.requireRole(role, domain.RoleEvalOwner); err != nil {
		return domain.Combo{}, err
	}
	if err := s.requireDualChannel(instanceOrDefault(s.Store, instanceID)); err != nil {
		return domain.Combo{}, err
	}
	c, ok := s.Store.Combos()[name]
	if !ok {
		return domain.Combo{}, apix.NewError(apix.ConfigInvalid, "combo 不存在", 404)
	}
	if frozen {
		if len(c.Targets) != 1 {
			return domain.Combo{}, apix.NewError(apix.ConfigInvalid, "评测锁定模式要求单模型 combo（禁 failover）", 400)
		}
		c.Status = domain.ComboFrozen
	} else {
		c.Status = domain.ComboActive
	}
	c.UpdatedAt = s.Now()
	s.Store.SaveCombo(c)
	s.audit(string(role), "combo_freeze_changed", name, fmt.Sprintf("frozen=%v", frozen))
	return c, nil
}

func diffTargets(old, new []string, existed bool) []string {
	if !existed {
		return []string{"新建 combo: " + strings.Join(new, " -> ")}
	}
	var diff []string
	oldSet := make(map[string]bool)
	for _, t := range old {
		oldSet[t] = true
	}
	newSet := make(map[string]bool)
	for _, t := range new {
		newSet[t] = true
		if !oldSet[t] {
			diff = append(diff, "+ "+t)
		}
	}
	for _, t := range old {
		if !newSet[t] {
			diff = append(diff, "- "+t)
		}
	}
	for i := 0; i < len(old) && i < len(new); i++ {
		if old[i] != new[i] {
			diff = append(diff, fmt.Sprintf("pos%d: %s -> %s", i+1, old[i], new[i]))
		}
	}
	if len(diff) == 0 {
		diff = append(diff, "顺序与内容无变化")
	}
	return diff
}

func instanceOrDefault(s store.Store, id string) string {
	instances := s.Instances()
	if id != "" {
		return id
	}
	keys := make([]string, 0, len(instances))
	for key := range instances {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		inst := instances[key]
		if inst.Region == "cn" && inst.DualChannelOnline() {
			return key
		}
	}
	for _, key := range keys {
		if instances[key].Region == "cn" {
			return key
		}
	}
	if len(keys) > 0 {
		return keys[0]
	}
	return ""
}

// --- PR-11: Scene-based combo templates ---

type ComboTemplate struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Platform     string   `json:"platform"` // workbuddy | office | dsh | eval | local
	Strategy     string   `json:"strategy"`
	RequireTools bool     `json:"requireTools"`
	Targets      []string `json:"targets"`
	Compat       []string `json:"compat"`
	Notes        string   `json:"notes"`
}

func (s *Service) ListComboTemplates() []ComboTemplate {
	all := s.Store.Endpoints()
	var tools []string
	for _, ep := range all {
		if ep.SupportsTools {
			tools = append(tools, ep.ID)
		}
	}
	if len(tools) == 0 {
		tools = []string{"zhipu/glm-4.6-flash", "modelscope/qwen3-coder:30b", "minimax/minimax-m2.5"}
	}
	templates := []ComboTemplate{
		{
			ID: "workbuddy", Name: "WorkBuddy 助手", Platform: "workbuddy",
			Description: "WorkBuddy 官方模板：优先国内免费工具模型",
			Strategy:    "context-relay", RequireTools: true,
			Targets: tools,
			Compat:  []string{"tools-format:openai", "context-format:openai", "http-format:openai"},
			Notes:   "x-session-id 透传；LKGP 粘性 30 分钟",
		},
		{
			ID: "office-nonstream", Name: "Office 非流式生成", Platform: "office",
			Description: "飞书文档/PPT 生成：非流式输出，长上下文不切格式",
			Strategy:    "context-summarize", RequireTools: false,
			Targets: tools,
			Compat:  []string{"tools-format:none", "context-format:openai", "http-format:nonstream"},
			Notes:   "非流式模式，避免 chunk 截断；优先大上下文窗口模型",
		},
		{
			ID: "dsh-coding", Name: "dsh 编码", Platform: "dsh",
			Description: "DeepSeek Harness：编码辅助，4 项 compat 全对齐",
			Strategy:    "context-relay", RequireTools: true,
			Targets: tools,
			Compat: []string{
				"tools-format:dsh", "context-format:dsh", "http-format:dsh",
				"max-context:400k", "auxiliary-model:" + tools[0],
			},
			Notes: "omniroute launch deepseek 一键拉起；x-deepseek-harness-session-id 映射",
		},
		{
			ID: "eval-locked", Name: "评测锁定", Platform: "eval",
			Description: "Benchmark 对比：锁定单模型，独立虚拟 Key",
			Strategy:    "context-relay", RequireTools: false,
			Targets: []string{tools[0]},
			Compat:  []string{"tools-format:none", "context-format:openai", "http-format:openai"},
			Notes:   "PR-21：独立虚拟 Key + Budget Rule 锁定；两次调用结果比对",
		},
		{
			ID: "local-fallback", Name: "本地兜底", Platform: "local",
			Description: "Ollama 本地保活：云端点全部隔离时切本地模型",
			Strategy:    "context-relay", RequireTools: true,
			Targets: append(append([]string(nil), tools...), "ollama/qwen3:14b"),
			Compat:  []string{"tools-format:openai", "context-format:openai", "http-format:openai"},
			Notes:   "PR-22：Ollama 进程检测 + 一键拉起；云端全部隔离时自动兜底",
		},
	}
	return templates
}

func (s *Service) ApplyComboTemplate(role domain.Role, templateID string) (domain.Combo, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return domain.Combo{}, err
	}
	templates := s.ListComboTemplates()
	var tmpl *ComboTemplate
	for i := range templates {
		if templates[i].ID == templateID {
			tmpl = &templates[i]
			break
		}
	}
	if tmpl == nil {
		return domain.Combo{}, apix.NewError(apix.NotFound, "模板不存在: "+templateID, 404)
	}
	result, err := s.SaveCombo(role, SaveComboInput{
		Name:       tmpl.Name,
		Strategy:   tmpl.Strategy,
		Targets:    tmpl.Targets,
		Confirm:    true,
		InstanceID: "cn-main",
	})
	if err != nil {
		return domain.Combo{}, err
	}
	return result.Combo, nil
}
