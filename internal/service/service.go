// Package service orchestrates P0 use cases (PR-01..PR-10) over domain, store and provider.
package service

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/config"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/provider"
	"freeroute-hub/internal/router"
	"freeroute-hub/internal/store"
)

type AuditEntry struct {
	Actor     string    `json:"actor"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	Detail    string    `json:"detail,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type Alert struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Message   string    `json:"message"`
	Target    string    `json:"target"`
	CreatedAt time.Time `json:"createdAt"`
}

type Service struct {
	Cfg             config.Config
	Store           store.Store
	Adapter         provider.Adapter
	Router          *router.Router
	mu              sync.Mutex
	audits          []AuditEntry
	alerts          []Alert
	now             func() time.Time
	sessionStickies map[string]sessionSticky        // PR-13 LKGP sticky sessions
	shareLinks      []ShareLink                     // PR-19 read-only share links
	taskSnapshots   []TaskSnapshot                  // PR-31 task state snapshots
	platformDists   map[string]PlatformDistribution // PR-32
}

func New(cfg config.Config, s store.Store, a provider.Adapter) *Service {
	svc := &Service{
		Cfg: cfg, Store: s, Adapter: a,
		Router:          router.New(cfg, s, a),
		now:             time.Now,
		sessionStickies: make(map[string]sessionSticky),
		platformDists:   make(map[string]PlatformDistribution),
	}
	// Wire LKGP session affinity hooks into the router (PR-13).
	svc.Router.SessionStickyFn = func(sessionKey string) string {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		sticky, ok := svc.sessionStickies[sessionKey]
		if !ok || svc.Now().After(sticky.ExpiresAt) {
			return ""
		}
		return sticky.ModelID
	}
	svc.Router.PinSessionFn = svc.PinSession
	return svc
}

func (s *Service) Now() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *Service) audit(actor, action, target, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audits = append(s.audits, AuditEntry{
		Actor: actor, Action: action, Target: target, Detail: detail, CreatedAt: s.Now(),
	})
}

func (s *Service) Audits() []AuditEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]AuditEntry(nil), s.audits...)
}

// ExportAuditCSV returns audit log as CSV content (PR-19).
func (s *Service) ExportAuditCSV() string {
	audits := s.Audits()
	var b strings.Builder
	b.WriteString("actor,action,target,detail,createdAt\n")
	for _, a := range audits {
		fmt.Fprintf(&b, "%s,%s,%s,%s,%s\n",
			csvEscape(a.Actor), csvEscape(a.Action), csvEscape(a.Target),
			csvEscape(a.Detail), a.CreatedAt.Format(time.RFC3339))
	}
	return b.String()
}

func csvEscape(v string) string {
	if strings.ContainsAny(v, ",\"\n") {
		return "\"" + strings.ReplaceAll(v, "\"", "\"\"") + "\""
	}
	return v
}

// --- PR-19: Read-only share link ---

type ShareLink struct {
	Token     string    `json:"token"`
	Scope     string    `json:"scope"` // overview | traces | usage
	CreatedBy string    `json:"createdBy"`
	ExpiresAt time.Time `json:"expiresAt"`
	Active    bool      `json:"active"`
}

func (s *Service) CreateShareLink(role domain.Role, scope string, ttlHours int) (ShareLink, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return ShareLink{}, err
	}
	if scope == "" {
		scope = "overview"
	}
	if ttlHours <= 0 {
		ttlHours = 72
	}
	token := fmt.Sprintf("share-%d", s.Now().UnixNano())
	link := ShareLink{
		Token: token, Scope: scope, CreatedBy: string(role),
		ExpiresAt: s.Now().Add(time.Duration(ttlHours) * time.Hour), Active: true,
	}
	s.mu.Lock()
	s.shareLinks = append(s.shareLinks, link)
	s.mu.Unlock()
	s.audit(string(role), "share_link_created", token, scope)
	return link, nil
}

func (s *Service) ListShareLinks() []ShareLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ShareLink(nil), s.shareLinks...)
}

func (s *Service) Alerts() []Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Alert(nil), s.alerts...)
}

func (s *Service) alert(typ, target, message string) *Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := Alert{
		ID: fmt.Sprintf("alert-%d", s.Now().UnixNano()), Type: typ,
		Target: target, Message: message, CreatedAt: s.Now(),
	}
	s.alerts = append(s.alerts, a)
	return &a
}

// --- PR-13: Session affinity (LKGP sticky) + fixed rerun ---

// sessionSticky tracks which model a session is currently locked to (LKGP).
// This is session-level state, never writes to the global combo.
type sessionSticky struct {
	ModelID    string
	LockedAt   time.Time
	ExpiresAt  time.Time
	FixedRerun bool // true after user clicks "fixed rerun"
}

// SessionStatusView returns the current sticky state for a session.
type SessionStatusView struct {
	SessionKey    string    `json:"sessionKey"`
	SessionSource string    `json:"sessionKeySource"`
	LockedModel   string    `json:"lockedModel,omitempty"`
	ExpiresAt     time.Time `json:"expiresAt,omitempty"`
	RemainingSec  int64     `json:"remainingSec,omitempty"`
	FixedRerun    bool      `json:"fixedRerun"`
}

func (s *Service) SessionStatus(sessionKey string) SessionStatusView {
	view := SessionStatusView{SessionKey: sessionKey}
	s.mu.Lock()
	defer s.mu.Unlock()
	sticky, ok := s.sessionStickies[sessionKey]
	if !ok || s.Now().After(sticky.ExpiresAt) {
		return view
	}
	view.LockedModel = sticky.ModelID
	view.ExpiresAt = sticky.ExpiresAt
	view.RemainingSec = int64(sticky.ExpiresAt.Sub(s.Now()).Seconds())
	view.FixedRerun = sticky.FixedRerun
	return view
}

// PinSession locks a session to a specific model for SessionTTL duration.
// This is the LKGP mechanism: once a session lands on a model, subsequent
// requests prefer that model until the TTL expires (PR-13).
func (s *Service) PinSession(sessionKey, modelID string) {
	if sessionKey == "" || modelID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	s.sessionStickies[sessionKey] = sessionSticky{
		ModelID: modelID, LockedAt: now, ExpiresAt: now.Add(s.Cfg.SessionTTL),
	}
}

// FixedRerun pins the current model and marks the session as "fixed rerun".
// This does NOT modify the global combo — it only boosts stickiness for this session (PR-13 Accept).
func (s *Service) FixedRerun(role domain.Role, sessionKey, modelID string) (SessionStatusView, error) {
	if err := s.requireRole(role, domain.RoleMember); err != nil {
		return SessionStatusView{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	s.sessionStickies[sessionKey] = sessionSticky{
		ModelID: modelID, LockedAt: now, ExpiresAt: now.Add(s.Cfg.SessionTTL), FixedRerun: true,
	}
	s.audit(string(role), "session_fixed_rerun", sessionKey, "pinned to "+modelID)
	return SessionStatusView{
		SessionKey: sessionKey, LockedModel: modelID, ExpiresAt: now.Add(s.Cfg.SessionTTL),
		RemainingSec: int64(s.Cfg.SessionTTL.Seconds()), FixedRerun: true,
	}, nil
}

func (s *Service) requireRole(role domain.Role, need domain.Role) error {
	if role == need {
		return nil
	}
	if role == domain.RoleAdmin {
		return nil
	}
	return apix.NewError(apix.PermissionDenied, fmt.Sprintf("需要 %s 角色，当前为 %s", need, role), 403)
}

func (s *Service) requireDualChannel(instanceID string) error {
	inst, ok := s.Store.Instances()[instanceID]
	if !ok {
		return apix.NewError(apix.InstanceNotFound, "实例不存在", 404)
	}
	if inst.Disabled {
		return apix.NewError(apix.InstanceUnreachable, "实例已停用", 503)
	}
	if !inst.DualChannelOnline() {
		return apix.NewError(apix.AdminAuthRequired, "实例未达到双通道在线，管理写操作已阻断", 403)
	}
	return nil
}

// --- PR-01: Instance CRUD & dual-channel probe ---

type CreateInstanceInput struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	BaseURL         string `json:"baseUrl"`
	Region          string `json:"region"`
	ProxyKeyRef     string `json:"proxyKeyRef"`
	AdminSessionRef string `json:"adminSessionRef"`
}

func (s *Service) CreateInstance(role domain.Role, in CreateInstanceInput) (domain.Instance, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return domain.Instance{}, err
	}
	if strings.TrimSpace(in.ID) == "" || strings.TrimSpace(in.Name) == "" {
		return domain.Instance{}, apix.NewError(apix.ConfigInvalid, "id 与 name 必填", 400)
	}
	u, err := url.Parse(in.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return domain.Instance{}, apix.NewError(apix.ConfigInvalid, "baseUrl 必须是合法的 http(s) 地址", 400)
	}
	if in.Region != "cn" && in.Region != "overseas" {
		return domain.Instance{}, apix.NewError(apix.ConfigInvalid, "region 必须是 cn 或 overseas", 400)
	}
	if strings.TrimSpace(in.ProxyKeyRef) == "" {
		return domain.Instance{}, apix.NewError(apix.CredentialRequired, "缺少代理凭据 proxyKeyRef", 400)
	}
	if _, exists := s.Store.Instances()[in.ID]; exists {
		return domain.Instance{}, apix.NewError(apix.ConfigInvalid, "实例 ID 已存在", 409)
	}
	now := s.Now()
	inst := domain.Instance{
		ID: in.ID, Name: in.Name, BaseURL: strings.TrimRight(in.BaseURL, "/"), Region: in.Region,
		ProxyKeyRef: in.ProxyKeyRef, AdminSessionRef: in.AdminSessionRef,
		ProxyStatus: domain.StatusUnknown, AdminStatus: domain.StatusUnknown,
		UpdatedAt: now,
	}
	s.Store.SaveInstance(inst)
	s.audit(string(role), "instance_created", inst.ID, "")
	return inst, nil
}

type ProbeResultView struct {
	Instance      domain.Instance `json:"instance"`
	ProxyStatus   string          `json:"proxyStatus"`
	AdminStatus   string          `json:"adminStatus"`
	WriteBlocked  bool            `json:"writeBlocked"`
	ErrorCode     string          `json:"errorCode,omitempty"`
	ProxyDetail   string          `json:"proxyDetail,omitempty"`
	AdminDetail   string          `json:"adminDetail,omitempty"`
	VersionLocked bool            `json:"versionLocked"`
}

// ProbeInstance checks proxy and admin channels independently (PR-01).
func (s *Service) ProbeInstance(ctx context.Context, id string) (ProbeResultView, error) {
	insts := s.Store.Instances()
	inst, ok := insts[id]
	if !ok {
		return ProbeResultView{}, apix.NewError(apix.InstanceNotFound, "实例不存在", 404)
	}
	ctx, cancel := context.WithTimeout(ctx, s.Cfg.ProbeTimeout)
	defer cancel()
	res, err := s.Adapter.Probe(ctx, inst)
	if err != nil {
		return ProbeResultView{}, apix.WrapError(apix.InstanceUnreachable, "实例探活失败", 503, err)
	}
	inst.ProxyStatus = res.ProxyStatus
	inst.AdminStatus = res.AdminStatus
	inst.LastProbeAt = s.Now()
	inst.UpdatedAt = s.Now()
	versionLocked := false
	if res.Version != "" && inst.Version == "" {
		inst.Version = res.Version
		versionLocked = true
	}
	s.Store.SaveInstance(inst)

	view := ProbeResultView{
		Instance: inst, ProxyStatus: res.ProxyStatus, AdminStatus: res.AdminStatus,
		WriteBlocked: !inst.DualChannelOnline(), VersionLocked: versionLocked,
		ProxyDetail: res.ProxyDetail, AdminDetail: res.AdminDetail,
	}
	if res.ProxyStatus == domain.StatusUnreachable {
		view.ErrorCode = apix.InstanceUnreachable
		return view, apix.NewError(apix.InstanceUnreachable, "代理接口超时或不可达", 503)
	}
	if res.AdminStatus == domain.StatusUnauthorized || res.AdminStatus == domain.StatusUnreachable {
		view.ErrorCode = apix.AdminAuthRequired
	}
	return view, nil
}

// --- PR-01: Instance enable/disable (state machine: 双通道在线 -> 停用) ---

type SetInstanceDisabledInput struct {
	Disabled bool `json:"disabled"`
}

func (s *Service) SetInstanceDisabled(role domain.Role, id string, disabled bool) (domain.Instance, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return domain.Instance{}, err
	}
	inst, ok := s.Store.Instances()[id]
	if !ok {
		return domain.Instance{}, apix.NewError(apix.InstanceNotFound, "实例不存在", 404)
	}
	inst.Disabled = disabled
	inst.UpdatedAt = s.Now()
	s.Store.SaveInstance(inst)
	s.audit(string(role), "instance_disabled_changed", id, fmt.Sprintf("disabled=%v", disabled))
	return inst, nil
}

// --- PR-02: Catalog discovery & custom endpoints ---

type SyncCatalogResult struct {
	Added            int                    `json:"added"`
	Updated          int                    `json:"updated"`
	FilteredTosAvoid []string               `json:"filteredTosAvoid"`
	FilteredRegion   []string               `json:"filteredRegion"`
	PendingBalance   []string               `json:"pendingBalance"`
	Endpoints        []domain.ModelEndpoint `json:"endpoints"`
}

func (s *Service) SyncCatalog(ctx context.Context, role domain.Role, instanceID, baseURL, key string) (SyncCatalogResult, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return SyncCatalogResult{}, err
	}
	if instanceID != "" {
		if err := s.requireDualChannel(instanceID); err != nil {
			return SyncCatalogResult{}, err
		}
	}
	// Fall back to configured CatalogURL / ProxyKey when request did not supply them (PR-02 Radar sync).
	if baseURL == "" {
		baseURL = s.Cfg.CatalogURL
	}
	if baseURL == "" {
		baseURL = s.Cfg.BaseURL // sandbox mode tolerates empty catalog URL
	}
	if key == "" {
		key = s.Cfg.ProxyKey
	}
	if baseURL == "" {
		return SyncCatalogResult{}, apix.NewError(apix.ConfigInvalid, "baseUrl 与 FR_CATALOG_URL 均为空，无法同步目录", 400)
	}
	models, err := s.Adapter.DiscoverModels(ctx, baseURL, key)
	if err != nil {
		return SyncCatalogResult{}, apix.WrapError(apix.InstanceUnreachable, "目录或端点扫描失败", 503, err)
	}
	return s.ingestModels(ctx, role, models, "catalog", "cn")
}

type AddEndpointInput struct {
	BaseURL  string `json:"baseUrl"`
	Key      string `json:"key"`
	Provider string `json:"provider"`
	Region   string `json:"region"`
}

func (s *Service) AddCustomEndpoint(ctx context.Context, role domain.Role, instanceID string, in AddEndpointInput) (SyncCatalogResult, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return SyncCatalogResult{}, err
	}
	if instanceID != "" {
		if err := s.requireDualChannel(instanceID); err != nil {
			return SyncCatalogResult{}, err
		}
	}
	u, err := url.Parse(in.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return SyncCatalogResult{}, apix.NewError(apix.ConfigInvalid, "baseUrl 必须是合法的 http(s) 地址", 400)
	}
	models, err := s.Adapter.DiscoverModels(ctx, in.BaseURL, in.Key)
	if err != nil {
		return SyncCatalogResult{}, apix.WrapError(apix.InstanceUnreachable, "自定义端点 /v1/models 扫描失败", 503, err)
	}
	if strings.TrimSpace(in.Provider) != "" {
		for i := range models {
			models[i].Provider = in.Provider
			models[i].ID = in.Provider + "/" + models[i].ModelID
		}
	}
	region := in.Region
	if region == "" {
		region = "cn"
	}
	return s.ingestModels(ctx, role, models, "custom", region)
}

func (s *Service) ingestModels(ctx context.Context, role domain.Role, models []provider.ModelInfo, source, allowedRegion string) (SyncCatalogResult, error) {
	now := s.Now()
	existing := s.Store.Endpoints()
	// R-04: tos: avoid endpoints are never candidates, including previously cached ones.
	for id, ep := range existing {
		if ep.TosFlag == "avoid" {
			s.Store.DeleteEndpoint(id)
		}
	}
	res := SyncCatalogResult{}
	for _, m := range models {
		if err := domain.ValidateEndpointID(m.ID); err != nil {
			continue
		}
		if m.TosFlag == "avoid" {
			res.FilteredTosAvoid = append(res.FilteredTosAvoid, m.ID)
			continue
		}
		if allowedRegion == "cn" && m.Region == "overseas" {
			res.FilteredRegion = append(res.FilteredRegion, m.ID)
			continue
		}
		if prev, ok := existing[m.ID]; ok {
			prev.SupportsTools = m.SupportsTools
			prev.ContextWindow = m.ContextWindow
			prev.TTFTms = m.TTFTms
			prev.PoolID = m.PoolID
			prev.Source = source
			prev.UpdatedAt = now
			s.Store.SaveEndpoint(prev)
			res.Updated++
			continue
		}
		// PR-09: candidate must pass balance reconciliation before entering "available".
		ep := domain.ModelEndpoint{
			ID: m.ID, Provider: m.Provider, ModelID: m.ModelID, Source: source,
			SupportsTools: m.SupportsTools, ContextWindow: m.ContextWindow, TTFTms: m.TTFTms,
			SuccessRate: m.SuccessRate, TotalTokens: m.TotalTokens, RemainingTokens: m.RemainingTokens,
			PoolID: m.PoolID, TosFlag: m.TosFlag, Region: m.Region,
			Status: "probing", UpdatedAt: now,
		}
		s.Store.SaveEndpoint(ep)
		if ep.PoolID != "" && ep.TotalTokens > 0 {
			if pool, ok := s.Store.Pools()[ep.PoolID]; !ok {
				s.Store.SavePool(domain.FreeTierPool{
					ID: ep.PoolID, Name: ep.PoolID, Window: "daily",
					Total: ep.TotalTokens, Used: ep.TotalTokens - ep.RemainingTokens,
					SharedBy: []string{ep.ID}, UpdatedAt: now,
				})
			} else {
				found := false
				for _, s := range pool.SharedBy {
					if s == ep.ID {
						found = true
						break
					}
				}
				if !found {
					pool.SharedBy = append(pool.SharedBy, ep.ID)
					s.Store.SavePool(pool)
				}
			}
		}
		res.Added++
		reconciled, err := s.Reconcile(ctx, role, ep.ID)
		if err != nil || !reconciled.BalanceKnown {
			res.PendingBalance = append(res.PendingBalance, ep.ID)
		}
	}
	var ids []string
	for id := range s.Store.Endpoints() {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		res.Endpoints = append(res.Endpoints, s.Store.Endpoints()[id])
	}
	return res, nil
}
