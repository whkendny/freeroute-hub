package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/provider"
	"freeroute-hub/internal/router"
	"freeroute-hub/internal/service"
)

func writeData(w http.ResponseWriter, status int, data any) { apix.WriteJSON(w, status, data) }

func writeOpenAIError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"message": message, "type": "freeroute_error", "code": code},
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, map[string]any{
		"status": "ok", "version": AppVersion, "mode": s.Cfg.Mode,
		"authMode": s.Cfg.AuthMode, "time": time.Now().UTC(),
	})
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	ids := make([]string, 0)
	for id := range s.Service.Store.Instances() {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	instances := make([]domain.Instance, 0, len(ids))
	for _, id := range ids {
		instances = append(instances, s.Service.Store.Instances()[id])
	}
	usage := s.Service.UsageView()
	activeIsolations := 0
	for _, iso := range s.Service.Store.Isolations() {
		if iso.Active {
			activeIsolations++
		}
	}
	writeData(w, http.StatusOK, map[string]any{
		"instances": instances, "usage": usage, "activeIsolations": activeIsolations,
		"reports": len(s.Service.Store.DoctorReports()), "mode": s.Cfg.Mode,
		"quickLinks": []string{"doctor", "combos", "connect", "timeline", "usage", "governance"},
	})
}

func (s *Server) handleListInstances(w http.ResponseWriter, r *http.Request) {
	m := s.Service.Store.Instances()
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]domain.Instance, 0, len(ids))
	for _, id := range ids {
		out = append(out, m[id])
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleCreateInstance(w http.ResponseWriter, r *http.Request) {
	var in service.CreateInstanceInput
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.CreateInstance(role(r), in)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusCreated, out)
}

func (s *Server) handleProbeInstance(w http.ResponseWriter, r *http.Request) {
	out, err := s.Service.ProbeInstance(r.Context(), r.PathValue("id"))
	if err != nil {
		// Partial success (proxy online / admin unauthorized) is reported with data + errorCode.
		if out.ErrorCode == apix.AdminAuthRequired {
			writeData(w, http.StatusOK, out)
			return
		}
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleSetInstanceDisabled(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Disabled bool `json:"disabled"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.SetInstanceDisabled(role(r), r.PathValue("id"), in.Disabled)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleSessionStatus(w http.ResponseWriter, r *http.Request) {
	sessionKey := r.PathValue("sessionKey")
	writeData(w, http.StatusOK, s.Service.SessionStatus(sessionKey))
}

func (s *Server) handleFixedRerun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SessionKey string `json:"sessionKey"`
		ModelID    string `json:"modelId"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.FixedRerun(role(r), in.SessionKey, in.ModelID)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleListComboTemplates(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.ListComboTemplates())
}

func (s *Server) handleApplyComboTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TemplateID string `json:"templateId"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.ApplyComboTemplate(role(r), in.TemplateID)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.ListWebhooks())
}

func (s *Server) handleRegisterWebhook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL    string   `json:"url"`
		Events []string `json:"events"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.RegisterWebhook(role(r), in.URL, in.Events)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	m := s.Service.Store.Endpoints()
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]domain.ModelEndpoint, 0, len(ids))
	for _, id := range ids {
		out = append(out, m[id])
	}
	writeData(w, http.StatusOK, map[string]any{
		"endpoints": out, "pools": domain.DedupPools(s.Service.Store.Pools()),
		"isolations": s.Service.Store.Isolations(), "alerts": s.Service.Alerts(),
	})
}

func (s *Server) handleSyncCatalog(w http.ResponseWriter, r *http.Request) {
	var in struct {
		InstanceID string `json:"instanceId"`
		BaseURL    string `json:"baseUrl"`
		Key        string `json:"key"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.SyncCatalog(r.Context(), role(r), in.InstanceID, in.BaseURL, in.Key)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleAddEndpoint(w http.ResponseWriter, r *http.Request) {
	var in service.AddEndpointInput
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.AddCustomEndpoint(r.Context(), role(r), "", in)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleListCombos(w http.ResponseWriter, r *http.Request) {
	m := s.Service.Store.Combos()
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]domain.Combo, 0, len(names))
	for _, name := range names {
		out = append(out, m[name])
	}
	writeData(w, http.StatusOK, map[string]any{
		"combos": out, "snapshots": s.Service.Store.Snapshots(""),
	})
}

func (s *Server) handleSaveCombo(w http.ResponseWriter, r *http.Request) {
	var in service.SaveComboInput
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.SaveCombo(role(r), in)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleRollbackCombo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SnapshotID string `json:"snapshotId"`
		InstanceID string `json:"instanceId,omitempty"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.RollbackCombo(role(r), service.RollbackComboInput{
		Name: r.PathValue("name"), SnapshotID: in.SnapshotID, InstanceID: in.InstanceID,
	})
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleFreezeCombo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Frozen     bool   `json:"frozen"`
		InstanceID string `json:"instanceId,omitempty"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.SetComboFreeze(role(r), r.PathValue("name"), in.Frozen, in.InstanceID)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleTraces(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.TraceView(100))
}

func (s *Server) handleSwitchDecisionCards(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.SwitchDecisionCards(50))
}

func (s *Server) handleForecast(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.ForecastPools())
}

func (s *Server) handleModelHealth(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.ComputeModelHealth())
}

func (s *Server) handlePairPlatform(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Platform  string   `json:"platform"`
		ComboName string   `json:"comboName"`
		Targets   []string `json:"targets"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.PairPlatform(role(r), in.Platform, in.ComboName, in.Targets)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.UsageView())
}

func (s *Server) handleExportAuditCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=audit.csv")
	w.Write([]byte(s.Service.ExportAuditCSV()))
}

func (s *Server) handleCreateShareLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Scope    string `json:"scope"`
		TTLHours int    `json:"ttlHours"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.CreateShareLink(role(r), in.Scope, in.TTLHours)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleListShareLinks(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.ListShareLinks())
}

func (s *Server) handleOllamaStatus(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.CheckOllama())
}

func (s *Server) handlePolicyReport(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.GeneratePolicyReport())
}

// --- PR-28: A2A v1.0 shim ---

func (s *Server) handleA2AAgentCard(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.A2AAgentCard(s.Cfg.PublicURL))
}

func (s *Server) handleA2ATasks(w http.ResponseWriter, r *http.Request) {
	var in service.A2ATaskRequest
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.ExecuteA2ATask(r.Context(), in)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

// --- PR-29: Post-first-byte retry strategy ---

func (s *Server) handleRetryStrategy(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.GetRetryStrategy())
}

// --- PR-30: Multi-instance aggregation ---

func (s *Server) handleInstanceAggregate(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.AggregateInstances())
}

// --- PR-31: Task state snapshots ---

func (s *Server) handleSaveSnapshot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SessionKey string `json:"sessionKey"`
		ComboName  string `json:"comboName"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.SaveSnapshot(role(r), in.SessionKey, in.ComboName)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.ListSnapshots())
}

func (s *Server) handleRestoreSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	out, err := s.Service.RestoreSnapshot(role(r), id)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

// --- PR-32: Platform distribution ---

func (s *Server) handleConfigPlatformDist(w http.ResponseWriter, r *http.Request) {
	var in service.PlatformDistribution
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.ConfigurePlatformDistribution(role(r), in)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleListPlatformDist(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.ListPlatformDistributions())
}

func (s *Server) handleWorkBuddyCheck(w http.ResponseWriter, r *http.Request) {
	var in service.WorkBuddyCheckInput
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, s.Service.WorkBuddySelfCheck(role(r), in))
}

func (s *Server) handleSnippet(w http.ResponseWriter, r *http.Request) {
	var in service.SnippetInput
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.GenerateSnippet(role(r), in)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleDoctorRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		InstanceID string `json:"instanceId"`
		ComboName  string `json:"comboName"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.RunDoctor(r.Context(), role(r), in.InstanceID, in.ComboName)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleDoctorReports(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.Store.DoctorReports())
}

func (s *Server) handleReconcile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		EndpointID string `json:"endpointId"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	out, err := s.Service.Reconcile(r.Context(), role(r), in.EndpointID)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleIsolations(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, map[string]any{
		"isolations": s.Service.Store.Isolations(), "balances": s.Service.Store.BalanceRecords(),
		"alerts": s.Service.Alerts(),
	})
}

func (s *Server) handleRestoreIsolation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		EndpointID string `json:"endpointId"`
	}
	if err := apix.DecodeJSON(r, &in); err != nil {
		apix.WriteError(w, err)
		return
	}
	id := r.PathValue("id")
	if in.EndpointID == "" {
		for _, iso := range s.Service.Store.Isolations() {
			if iso.ID == id {
				in.EndpointID = iso.EndpointID
				break
			}
		}
	}
	out, err := s.Service.RestoreEndpoint(r.Context(), role(r), in.EndpointID)
	if err != nil {
		apix.WriteError(w, err)
		return
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleBaseline(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.BuildBaseline())
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.Audits())
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.Service.Alerts())
}

// --- OpenAI-compatible /v1 gateway ---

type chatBody struct {
	Model    string             `json:"model"`
	Messages []provider.Message `json:"messages"`
	Stream   bool               `json:"stream"`
}

func parseChatBody(w http.ResponseWriter, r *http.Request) (chatBody, bool) {
	var body chatBody
	if err := apix.DecodeJSON(r, &body); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, apix.ConfigInvalid, "请求 JSON 格式无效")
		return body, false
	}
	if strings.TrimSpace(body.Model) == "" || len(body.Messages) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, apix.ConfigInvalid, "model 与 messages 必填")
		return body, false
	}
	return body, true
}

func (s *Server) handleV1Models(w http.ResponseWriter, r *http.Request) {
	var data []map[string]any
	for name, c := range s.Service.Store.Combos() {
		data = append(data, map[string]any{"id": name, "object": "model", "owned_by": "freeroute-hub", "strategy": c.Strategy})
	}
	for id, ep := range s.Service.Store.Endpoints() {
		if ep.Eligible() {
			data = append(data, map[string]any{"id": id, "object": "model", "owned_by": ep.Provider})
		}
	}
	sort.Slice(data, func(i, j int) bool { return fmt.Sprint(data[i]["id"]) < fmt.Sprint(data[j]["id"]) })
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
}

// normalizeMessages adapts quirky client payloads for upstream compatibility:
//   - missing/unknown roles (WorkBuddy's "测试连接" omits role, which upstreams
//     reject with "[400] Input required") are normalized to "user";
//   - pure empty-content connectivity probes get a minimal "ping" content.
//
// Without this, every candidate returns 400/5xx and the gateway answers 502
// UPSTREAM_EXHAUSTED.
func normalizeMessages(msgs []provider.Message) {
	if len(msgs) == 0 {
		return
	}
	allEmpty := true
	for i := range msgs {
		role := strings.ToLower(strings.TrimSpace(msgs[i].Role))
		switch role {
		case "system", "assistant", "tool", "developer":
		case "human":
			role = "user"
		default:
			role = "user"
		}
		msgs[i].Role = role
		if strings.TrimSpace(msgs[i].Content) != "" {
			allEmpty = false
		}
	}
	if allEmpty {
		for i := range msgs {
			msgs[i].Content = "ping"
		}
	}
}

func captureDebugBody(r *http.Request) {
	if os.Getenv("FR_DEBUG_REQUEST_BODY") == "" {
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	r.Body = io.NopCloser(bytes.NewReader(raw))
	log.Printf("[v1] %s %s raw body: %s", r.Method, r.URL.Path, raw)
}

func (s *Server) handleV1Chat(w http.ResponseWriter, r *http.Request) {
	captureDebugBody(r)
	body, ok := parseChatBody(w, r)
	if !ok {
		return
	}
	normalizeMessages(body.Messages)

	// True streaming pass-through: flush each upstream delta as it arrives
	// instead of buffering the whole answer before the first SSE byte.
	var sink func(string)
	streamStarted := false
	var flusher http.Flusher
	if body.Stream {
		flusher, _ = w.(http.Flusher)
		sink = func(delta string) {
			if !streamStarted {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Cache-Control", "no-cache")
				w.WriteHeader(http.StatusOK)
				streamStarted = true
			}
			chunk := map[string]any{
				"object": "chat.completion.chunk",
				"choices": []any{map[string]any{
					"index": 0, "delta": map[string]string{"content": delta},
				}},
			}
			b, _ := json.Marshal(chunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
	req := router.RouteRequest{
		ClientPlatform: r.Header.Get("X-FreeRoute-Client"),
		RequestedModel: body.Model, Messages: body.Messages, Stream: body.Stream,
		SessionHeader: firstNonEmpty(r.Header.Get("x-session-id"), r.Header.Get("x-deepseek-harness-session-id")),
		Scenario:      r.Header.Get("X-Sandbox-Scenario"),
		StreamSink:    sink,
	}
	if req.ClientPlatform == "" {
		req.ClientPlatform = "workbuddy"
	}
	res, err := s.Service.Router.Execute(r.Context(), req)
	if streamStarted {
		// SSE headers already committed; report failure/success in-band.
		if err != nil {
			eb, _ := json.Marshal(map[string]any{"error": map[string]any{"message": err.Error()}})
			_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", eb)
		} else {
			finish := map[string]any{
				"id": res.Trace.RequestID, "object": "chat.completion.chunk", "model": res.Trace.FinalModel,
				"choices": []any{map[string]any{
					"index": 0, "delta": map[string]string{}, "finish_reason": "stop",
				}},
			}
			b, _ := json.Marshal(finish)
			_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
		}
		if flusher != nil {
			flusher.Flush()
		}
		return
	}
	setTraceHeaders(w, res)
	if err != nil {
		code := apix.UpstreamExhausted
		if ae := apix.AsAppError(err); ae != nil {
			code = ae.Code
		}
		status := http.StatusBadGateway
		if code == apix.ConfigInvalid {
			status = http.StatusBadRequest
		}
		writeOpenAIError(w, status, code, err.Error())
		return
	}
	id := res.Trace.RequestID
	if body.Stream {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		chunk := map[string]any{
			"id": id, "object": "chat.completion.chunk", "model": res.Trace.FinalModel,
			"choices": []any{map[string]any{
				"index": 0, "delta": map[string]string{"role": "assistant", "content": res.Response.Content},
				"finish_reason": "stop",
			}},
		}
		b, _ := json.Marshal(chunk)
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": id, "object": "chat.completion", "created": time.Now().Unix(),
		"model": res.Trace.FinalModel,
		"choices": []any{map[string]any{
			"index":         0,
			"message":       map[string]any{"role": "assistant", "content": res.Response.Content},
			"finish_reason": "stop",
		}},
		"usage": map[string]any{
			"prompt_tokens": res.Response.TokensIn, "completion_tokens": res.Response.TokensOut,
			"total_tokens": res.Response.TokensIn + res.Response.TokensOut,
		},
	})
}

func (s *Server) handleV1Responses(w http.ResponseWriter, r *http.Request) {
	captureDebugBody(r)
	var body struct {
		Model        string `json:"model"`
		Input        any    `json:"input"`
		Instructions string `json:"instructions"`
		Stream       bool   `json:"stream"`
	}
	if err := apix.DecodeJSON(r, &body); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, apix.ConfigInvalid, "请求 JSON 格式无效")
		return
	}
	msgs, ok := normalizeInput(body.Input)
	if !ok {
		writeOpenAIError(w, http.StatusBadRequest, apix.ConfigInvalid, "input 必须是字符串或消息数组")
		return
	}
	// Prepend OpenAI Responses API instructions as a system message.
	if body.Instructions != "" {
		msgs = append([]provider.Message{{Role: "system", Content: body.Instructions}}, msgs...)
	}
	normalizeMessages(msgs)

	var sink func(string)
	streamStarted := false
	var flusher http.Flusher
	emitSSE := func(payload map[string]any) {
		if !streamStarted {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.WriteHeader(http.StatusOK)
			streamStarted = true
		}
		b, _ := json.Marshal(payload)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}
	rid := "resp_" // filled after execute
	if body.Stream {
		flusher, _ = w.(http.Flusher)
		sink = func(delta string) {
			emitSSE(map[string]any{"type": "response.output_text.delta", "delta": delta})
		}
		// Emit the opening event before any deltas arrive.
		emitSSE(map[string]any{"type": "response.created", "response": map[string]any{
			"object": "response", "model": body.Model, "status": "in_progress",
		}})
	}

	res, err := s.Service.Router.Execute(r.Context(), router.RouteRequest{
		ClientPlatform: "agent", RequestedModel: body.Model, Messages: msgs,
		Stream:        body.Stream,
		StreamSink:    sink,
		SessionHeader: firstNonEmpty(r.Header.Get("x-session-id"), r.Header.Get("x-deepseek-harness-session-id")),
		Scenario:      r.Header.Get("X-Sandbox-Scenario"),
	})
	setTraceHeaders(w, res)
	rid = "resp_" + res.Trace.RequestID
	if err != nil {
		if streamStarted {
			emitSSE(map[string]any{"type": "error", "error": map[string]any{"message": err.Error()}})
			return
		}
		writeOpenAIError(w, http.StatusBadGateway, apix.UpstreamExhausted, err.Error())
		return
	}
	if streamStarted {
		// Emit the full Responses-API event sequence so clients can parse it.
		msgItem := map[string]any{
			"type": "message", "id": rid, "role": "assistant",
			"content": []any{map[string]any{"type": "output_text", "text": res.Response.Content}},
		}
		emitSSE(map[string]any{"type": "response.output_item.added", "output_index": 0, "item": msgItem})
		emitSSE(map[string]any{"type": "response.content_part.added", "output_index": 0, "content_index": 0, "part": map[string]any{"type": "output_text", "text": ""}})
		emitSSE(map[string]any{"type": "response.output_text.done", "output_index": 0, "content_index": 0, "text": res.Response.Content})
		emitSSE(map[string]any{"type": "response.content_part.done", "output_index": 0, "content_index": 0, "part": map[string]any{"type": "output_text", "text": res.Response.Content}})
		emitSSE(map[string]any{"type": "response.output_item.done", "output_index": 0, "item": msgItem})
		emitSSE(map[string]any{"type": "response.completed", "response": map[string]any{
			"id": rid, "object": "response", "model": res.Trace.FinalModel,
			"status": "completed", "output": []any{msgItem},
		}})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "resp_" + res.Trace.RequestID, "object": "response", "model": res.Trace.FinalModel,
		"output": []any{map[string]any{
			"type": "message", "role": "assistant",
			"content": []any{map[string]any{"type": "output_text", "text": res.Response.Content}},
		}},
	})
}

func (s *Server) handleV1Messages(w http.ResponseWriter, r *http.Request) {
	captureDebugBody(r)
	var body struct {
		Model     string           `json:"model"`
		MaxTokens int              `json:"max_tokens"`
		Messages  []map[string]any `json:"messages"`
	}
	if err := apix.DecodeJSON(r, &body); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, apix.ConfigInvalid, "请求 JSON 格式无效")
		return
	}
	if body.Model == "" || len(body.Messages) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, apix.ConfigInvalid, "model 与 messages 必填")
		return
	}
	msgs := make([]provider.Message, 0, len(body.Messages))
	for _, m := range body.Messages {
		role, _ := m["role"].(string)
		msgs = append(msgs, provider.Message{Role: role, Content: extractText(m["content"])})
	}
	normalizeMessages(msgs)
	res, err := s.Service.Router.Execute(r.Context(), router.RouteRequest{
		ClientPlatform: "agent", RequestedModel: body.Model, Messages: msgs,
		SessionHeader: firstNonEmpty(r.Header.Get("x-session-id"), r.Header.Get("x-deepseek-harness-session-id")),
		Scenario:      r.Header.Get("X-Sandbox-Scenario"),
	})
	setTraceHeaders(w, res)
	if err != nil {
		writeOpenAIError(w, http.StatusBadGateway, apix.UpstreamExhausted, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "msg_" + res.Trace.RequestID, "type": "message", "role": "assistant",
		"model":   res.Trace.FinalModel,
		"content": []any{map[string]any{"type": "text", "text": res.Response.Content}},
	})
}

func normalizeInput(input any) ([]provider.Message, bool) {
	switch v := input.(type) {
	case string:
		return []provider.Message{{Role: "user", Content: v}}, true
	case []any:
		out := make([]provider.Message, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, provider.Message{Role: "user", Content: s})
				continue
			}
			m, ok := item.(map[string]any)
			if !ok {
				return nil, false
			}
			role, _ := m["role"].(string)
			if role == "" {
				role = "user"
			}
			out = append(out, provider.Message{Role: role, Content: extractText(m["content"])})
		}
		return out, len(out) > 0
	default:
		return nil, false
	}
}

// extractText flattens Responses/Anthropic-style content parts into plain text:
// string, {"text": "..."} or [{"type":"input_text","text":"..."}, ...].
func extractText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		if s, ok := t["text"].(string); ok {
			return s
		}
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			if s := extractText(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func setTraceHeaders(w http.ResponseWriter, res router.RouteResult) {
	w.Header().Set("X-OmniRoute-Model", res.Trace.FinalModel)
	w.Header().Set("X-OmniRoute-Provider", res.Trace.FinalProvider)
	w.Header().Set("X-FreeRoute-Request-Id", res.Trace.RequestID)
	w.Header().Set("X-FreeRoute-Switches", fmt.Sprint(len(res.Switches)))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
