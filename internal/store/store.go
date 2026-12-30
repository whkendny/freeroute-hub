// Package store defines the persistence boundary. MemoryStore is the P0 implementation;
// the Store interface allows swapping in SQLite/Postgres without changing services.
package store

import (
	"sort"
	"sync"

	"freeroute-hub/internal/domain"
)

type Store interface {
	Instances() map[string]domain.Instance
	SaveInstance(domain.Instance)

	Endpoints() map[string]domain.ModelEndpoint
	SaveEndpoint(domain.ModelEndpoint)
	DeleteEndpoint(id string)

	Pools() map[string]domain.FreeTierPool
	SavePool(domain.FreeTierPool)

	Combos() map[string]domain.Combo
	SaveCombo(domain.Combo)
	Snapshots(comboName string) []domain.ConfigSnapshot
	SaveSnapshot(domain.ConfigSnapshot)

	Traces() []domain.RequestTrace
	SaveTrace(domain.RequestTrace)
	SwitchEvents() []domain.SwitchEvent
	SaveSwitchEvent(domain.SwitchEvent)

	BalanceRecords() []domain.BalanceRecord
	SaveBalanceRecord(domain.BalanceRecord)
	Isolations() []domain.Isolation
	SaveIsolation(domain.Isolation)

	DoctorReports() []domain.DoctorReport
	SaveDoctorReport(domain.DoctorReport)

	BadCases() []domain.BadCase
	SaveBadCase(domain.BadCase)

	Webhooks() []domain.WebhookConfig
	SaveWebhook(domain.WebhookConfig)
}

// MemoryStore is a concurrency-safe in-memory implementation for P0.
type MemoryStore struct {
	mu sync.RWMutex

	instances  map[string]domain.Instance
	endpoints  map[string]domain.ModelEndpoint
	pools      map[string]domain.FreeTierPool
	combos     map[string]domain.Combo
	snapshots  []domain.ConfigSnapshot
	traces     []domain.RequestTrace
	switchEvts []domain.SwitchEvent
	balances   []domain.BalanceRecord
	isolations []domain.Isolation
	reports    []domain.DoctorReport
	badCases   []domain.BadCase
	webhooks   []domain.WebhookConfig
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		instances: make(map[string]domain.Instance),
		endpoints: make(map[string]domain.ModelEndpoint),
		pools:     make(map[string]domain.FreeTierPool),
		combos:    make(map[string]domain.Combo),
	}
}

func (s *MemoryStore) Instances() map[string]domain.Instance {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]domain.Instance, len(s.instances))
	for k, v := range s.instances {
		out[k] = v
	}
	return out
}

func (s *MemoryStore) SaveInstance(v domain.Instance) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.instances[v.ID] = v
}

func (s *MemoryStore) Endpoints() map[string]domain.ModelEndpoint {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]domain.ModelEndpoint, len(s.endpoints))
	for k, v := range s.endpoints {
		out[k] = v
	}
	return out
}

func (s *MemoryStore) SaveEndpoint(v domain.ModelEndpoint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endpoints[v.ID] = v
}

func (s *MemoryStore) DeleteEndpoint(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.endpoints, id)
}

func (s *MemoryStore) Pools() map[string]domain.FreeTierPool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]domain.FreeTierPool, len(s.pools))
	for k, v := range s.pools {
		out[k] = v
	}
	return out
}

func (s *MemoryStore) SavePool(v domain.FreeTierPool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pools[v.ID] = v
}

func (s *MemoryStore) Combos() map[string]domain.Combo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]domain.Combo, len(s.combos))
	for k, v := range s.combos {
		out[k] = v
	}
	return out
}

func (s *MemoryStore) SaveCombo(v domain.Combo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.combos[v.Name] = v
}

func (s *MemoryStore) Snapshots(comboName string) []domain.ConfigSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []domain.ConfigSnapshot
	for _, snap := range s.snapshots {
		if comboName == "" || snap.ComboName == comboName {
			out = append(out, snap)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out
}

func (s *MemoryStore) SaveSnapshot(v domain.ConfigSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshots = append(s.snapshots, v)
}

func (s *MemoryStore) Traces() []domain.RequestTrace {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]domain.RequestTrace(nil), s.traces...)
}

func (s *MemoryStore) SaveTrace(v domain.RequestTrace) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.traces = append(s.traces, v)
}

func (s *MemoryStore) SwitchEvents() []domain.SwitchEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]domain.SwitchEvent(nil), s.switchEvts...)
}

func (s *MemoryStore) SaveSwitchEvent(v domain.SwitchEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.switchEvts = append(s.switchEvts, v)
}

func (s *MemoryStore) BalanceRecords() []domain.BalanceRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]domain.BalanceRecord(nil), s.balances...)
}

func (s *MemoryStore) SaveBalanceRecord(v domain.BalanceRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.balances = append(s.balances, v)
}

func (s *MemoryStore) Isolations() []domain.Isolation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]domain.Isolation(nil), s.isolations...)
}

func (s *MemoryStore) SaveIsolation(v domain.Isolation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.isolations = append(s.isolations, v)
}

func (s *MemoryStore) DoctorReports() []domain.DoctorReport {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]domain.DoctorReport(nil), s.reports...)
}

func (s *MemoryStore) SaveDoctorReport(v domain.DoctorReport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reports = append(s.reports, v)
}

func (s *MemoryStore) BadCases() []domain.BadCase {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]domain.BadCase(nil), s.badCases...)
}

func (s *MemoryStore) SaveBadCase(v domain.BadCase) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.badCases = append(s.badCases, v)
}

func (s *MemoryStore) Webhooks() []domain.WebhookConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]domain.WebhookConfig(nil), s.webhooks...)
}

func (s *MemoryStore) SaveWebhook(v domain.WebhookConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.webhooks = append(s.webhooks, v)
}
