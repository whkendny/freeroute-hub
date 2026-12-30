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
