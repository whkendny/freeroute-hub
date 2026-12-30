// Package httpapi exposes the control-plane API (总纲 §8) and OpenAI-compatible /v1 endpoints.
package httpapi

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/config"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/service"
)

const AppVersion = "0.1.0-p0"

type Server struct {
	Cfg     config.Config
	Service *service.Service
	Handler http.Handler
}

func New(cfg config.Config, svc *service.Service) *Server {
	s := &Server{Cfg: cfg, Service: svc}
	mux := http.NewServeMux()
	s.register(mux)
	s.Handler = apix.RecoverMiddleware(s.authMiddleware(mux))
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Handler.ServeHTTP(w, r)
}

func roleFromRequest(r *http.Request, cfg config.Config) domain.Role {
	if cfg.AuthMode == "strict" {
		if cfg.AdminToken != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get(cfg.AdminTokenHeader)), []byte(cfg.AdminToken)) == 1 {
			return domain.RoleAdmin
		}
		return domain.RoleViewer
	}
	role, ok := domain.ParseRole(r.Header.Get("X-FreeRoute-Role"))
	if !ok {
		return domain.RoleViewer
	}
	return role
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			if s.Cfg.Mode == "omniroute" && s.Cfg.ProxyKey != "" {
				auth := r.Header.Get("Authorization")
				if auth != "Bearer "+s.Cfg.ProxyKey {
					writeOpenAIError(w, http.StatusUnauthorized, apix.ProxyAuthFailed, "代理 Key 无效或缺失")
					return
				}
			}
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet {
			if s.Cfg.Mode == "omniroute" {
				if s.Cfg.AdminToken == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(s.Cfg.AdminTokenHeader)), []byte(s.Cfg.AdminToken)) != 1 {
					apix.WriteError(w, apix.NewError(apix.AdminAuthRequired, "管理凭据缺失或无效，写操作已阻断", 401))
					return
				}
			}
			role := roleFromRequest(r, s.Cfg)
			if !role.CanWrite() && !role.CanFreeze() && !memberAllowedPost(r.URL.Path, role) {
				apix.WriteError(w, apix.NewError(apix.PermissionDenied, "需要 Admin 或 Eval Owner 角色", 403))
				return
			}
			if role == domain.RoleEvalOwner && !strings.HasSuffix(r.URL.Path, "/freeze") {
				apix.WriteError(w, apix.NewError(apix.PermissionDenied, "Eval Owner 仅可执行冻结/解冻操作", 403))
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), roleKey{}, roleFromRequest(r, s.Cfg))))
	})
}

// memberAllowedPost implements PRD §9: Member may run onboarding self-check and generate masked snippets.
func memberAllowedPost(path string, role domain.Role) bool {
	if role != domain.RoleMember {
		return false
	}
	return path == "/api/onboarding/workbuddy-check" || path == "/api/snippets/generate"
}

type roleKey struct{}

func role(r *http.Request) domain.Role {
	v, _ := r.Context().Value(roleKey{}).(domain.Role)
	if v == "" {
		return domain.RoleViewer
	}
	return v
}

func (s *Server) register(mux *http.ServeMux) {
	// Static UI (embedded or filesystem fallback)
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /assets/{name}", s.handleAsset)

	// Control plane: unified {ok, data} / {ok, error} envelope
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/overview", s.handleOverview)
	mux.HandleFunc("GET /api/instances", s.handleListInstances)
	mux.HandleFunc("POST /api/instances", s.handleCreateInstance)
	mux.HandleFunc("POST /api/instances/{id}/probe", s.handleProbeInstance)
	mux.HandleFunc("POST /api/instances/{id}/disabled", s.handleSetInstanceDisabled)
	mux.HandleFunc("GET /api/sessions/{sessionKey}", s.handleSessionStatus)
	mux.HandleFunc("POST /api/sessions/fixed-rerun", s.handleFixedRerun)
	mux.HandleFunc("GET /api/combo-templates", s.handleListComboTemplates)
	mux.HandleFunc("POST /api/combo-templates/apply", s.handleApplyComboTemplate)
	mux.HandleFunc("GET /api/webhooks", s.handleListWebhooks)
	mux.HandleFunc("POST /api/webhooks", s.handleRegisterWebhook)
	mux.HandleFunc("GET /api/catalog", s.handleCatalog)
	mux.HandleFunc("POST /api/catalog/sync", s.handleSyncCatalog)
	mux.HandleFunc("POST /api/endpoints", s.handleAddEndpoint)
	mux.HandleFunc("GET /api/combos", s.handleListCombos)
	mux.HandleFunc("POST /api/combos", s.handleSaveCombo)
	mux.HandleFunc("POST /api/combos/{name}/rollback", s.handleRollbackCombo)
	mux.HandleFunc("POST /api/combos/{name}/freeze", s.handleFreezeCombo)
	mux.HandleFunc("GET /api/traces", s.handleTraces)
	mux.HandleFunc("GET /api/switch-cards", s.handleSwitchDecisionCards)
	mux.HandleFunc("GET /api/forecast", s.handleForecast)
	mux.HandleFunc("GET /api/model-health", s.handleModelHealth)
	mux.HandleFunc("POST /api/platform-pair", s.handlePairPlatform)
	mux.HandleFunc("GET /api/audit/export", s.handleExportAuditCSV)
	mux.HandleFunc("POST /api/share-links", s.handleCreateShareLink)
	mux.HandleFunc("GET /api/share-links", s.handleListShareLinks)
	mux.HandleFunc("GET /api/ollama/status", s.handleOllamaStatus)
	mux.HandleFunc("GET /api/policy/report", s.handlePolicyReport)
	mux.HandleFunc("GET /a2a/v1/agent-card", s.handleA2AAgentCard)
	mux.HandleFunc("POST /a2a/v1/tasks", s.handleA2ATasks)
	mux.HandleFunc("GET /api/retry-strategy", s.handleRetryStrategy)
	mux.HandleFunc("GET /api/instances/aggregate", s.handleInstanceAggregate)
	mux.HandleFunc("POST /api/snapshots", s.handleSaveSnapshot)
	mux.HandleFunc("GET /api/snapshots", s.handleListSnapshots)
	mux.HandleFunc("POST /api/snapshots/{id}/restore", s.handleRestoreSnapshot)
	mux.HandleFunc("POST /api/platform-distributions", s.handleConfigPlatformDist)
	mux.HandleFunc("GET /api/platform-distributions", s.handleListPlatformDist)
	mux.HandleFunc("GET /api/usage", s.handleUsage)
	mux.HandleFunc("POST /api/onboarding/workbuddy-check", s.handleWorkBuddyCheck)
	mux.HandleFunc("POST /api/snippets/generate", s.handleSnippet)
	mux.HandleFunc("POST /api/doctor/run", s.handleDoctorRun)
	mux.HandleFunc("GET /api/doctor/reports", s.handleDoctorReports)
	mux.HandleFunc("POST /api/reconcile", s.handleReconcile)
	mux.HandleFunc("GET /api/isolations", s.handleIsolations)
	mux.HandleFunc("POST /api/isolations/{id}/restore", s.handleRestoreIsolation)
	mux.HandleFunc("GET /api/baseline", s.handleBaseline)
	mux.HandleFunc("GET /api/audit", s.handleAudit)
	mux.HandleFunc("GET /api/alerts", s.handleAlerts)

	// OpenAI-compatible /v1 unified gateway (four-protocol subset for P0)
	mux.HandleFunc("GET /v1/models", s.handleV1Models)
	mux.HandleFunc("POST /v1/chat/completions", s.handleV1Chat)
	mux.HandleFunc("POST /v1/responses", s.handleV1Responses)
	mux.HandleFunc("POST /v1/messages", s.handleV1Messages)
}
