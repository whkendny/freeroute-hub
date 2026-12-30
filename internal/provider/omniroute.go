package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"freeroute-hub/internal/domain"
)

// OmniRouteAdapter talks to a real OmniRoute instance over its HTTP API.
// Attribution always reads X-OmniRoute-Model / X-OmniRoute-Provider (NFR-03).
type OmniRouteAdapter struct {
	Client           *http.Client
	BaseURL          string
	ProxyKey         string
	AdminToken       string
	AdminTokenHeader string
	AdminProbePath   string
}

func NewOmniRouteAdapter(baseURL, proxyKey, adminToken, adminHeader, adminProbePath string, timeout time.Duration) *OmniRouteAdapter {
	if adminProbePath == "" {
		adminProbePath = "/api/health"
	}
	if adminHeader == "" {
		adminHeader = "X-OmniRoute-Admin-Token"
	}
	return &OmniRouteAdapter{
		Client:           &http.Client{Timeout: timeout},
		BaseURL:          strings.TrimRight(baseURL, "/"),
		ProxyKey:         proxyKey,
		AdminToken:       adminToken,
		AdminTokenHeader: adminHeader,
		AdminProbePath:   adminProbePath,
	}
}

func (a *OmniRouteAdapter) Name() string { return "omniroute" }

func (a *OmniRouteAdapter) Probe(ctx context.Context, inst domain.Instance) (ProbeResult, error) {
	base := strings.TrimRight(inst.BaseURL, "/")
	if base == "" {
		base = a.BaseURL
	}
	start := time.Now()
	res := ProbeResult{ProxyStatus: domain.StatusUnreachable, AdminStatus: domain.StatusUnknown}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/models", nil)
	if err != nil {
		return res, err
	}
	if a.ProxyKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.ProxyKey)
	}
	resp, err := a.Client.Do(req)
	if err != nil {
		res.ProxyDetail = "代理接口连接失败"
		return res, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
		res.ProxyStatus = domain.StatusOnline
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		res.ProxyStatus = domain.StatusUnauthorized
		res.ProxyDetail = "代理 Key 无效或权限不足"
	default:
		res.ProxyStatus = domain.StatusOffline
		res.ProxyDetail = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	if strings.TrimSpace(a.AdminToken) == "" {
		res.AdminStatus = domain.StatusUnauthorized
		res.AdminDetail = "缺少 FR_ADMIN_TOKEN，管理写操作将被阻断"
		res.LatencyMs = time.Since(start).Milliseconds()
		return res, nil
	}
	adminReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+a.AdminProbePath, nil)
	if err != nil {
		return res, err
	}
	adminReq.Header.Set(a.AdminTokenHeader, a.AdminToken)
	adminResp, err := a.Client.Do(adminReq)
	if err != nil {
		res.AdminStatus = domain.StatusUnreachable
		res.AdminDetail = "管理接口连接失败"
		res.LatencyMs = time.Since(start).Milliseconds()
		return res, nil
	}
	body, _ := io.ReadAll(io.LimitReader(adminResp.Body, 64<<10))
	_ = adminResp.Body.Close()
	switch {
	case adminResp.StatusCode == http.StatusOK:
		res.AdminStatus = domain.StatusOnline
		var h struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(body, &h) == nil {
			res.Version = h.Version
		}
	case adminResp.StatusCode == http.StatusUnauthorized || adminResp.StatusCode == http.StatusForbidden:
		res.AdminStatus = domain.StatusUnauthorized
		res.AdminDetail = "管理凭据无效或已过期"
	default:
		res.AdminStatus = domain.StatusOffline
		res.AdminDetail = fmt.Sprintf("HTTP %d", adminResp.StatusCode)
	}
	res.LatencyMs = time.Since(start).Milliseconds()
	return res, nil
}

// DiscoverModels scans an OpenAI-compatible /v1/models endpoint (PR-02).
func (a *OmniRouteAdapter) DiscoverModels(ctx context.Context, baseURL, key string) ([]ModelInfo, error) {
	if baseURL == "" {
		baseURL = a.BaseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")
	if !strings.HasSuffix(baseURL, "/v1") {
		baseURL += "/v1"
	}
	if key == "" {
		key = a.ProxyKey
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := a.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models endpoint returned HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Data []struct {
			ID              string         `json:"id"`
			Provider        string         `json:"provider"`
			OwnedBy         string         `json:"owned_by"`
			SupportsTools   *bool          `json:"supportsTools"`
			ContextWindow   int            `json:"contextWindow"`
			TTFTMs          int            `json:"ttftMs"`
			TosFlag         string         `json:"tosFlag"`
			Region          string         `json:"region"`
			TotalTokens     int64          `json:"totalTokens"`
			RemainingTokens int64          `json:"remainingTokens"`
			PoolID          string         `json:"poolId"`
			Metadata        map[string]any `json:"metadata"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var out []ModelInfo
	for _, m := range payload.Data {
		if strings.TrimSpace(m.ID) == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		prov := m.Provider
		if prov == "" {
			prov = m.OwnedBy
		}
		if prov == "" {
			prov = "custom"
		}
		modelID := m.ID
		if idx := strings.LastIndex(m.ID, "/"); idx > 0 {
			prov = m.ID[:idx]
			modelID = m.ID[idx+1:]
		}
		tools := true
		if m.SupportsTools != nil {
			tools = *m.SupportsTools
		}
		tos := m.TosFlag
		if tos == "" {
			tos = "ok"
		}
		region := m.Region
		if region == "" {
			region = "cn"
		}
		ctxWin := m.ContextWindow
		if ctxWin <= 0 {
			ctxWin = 131072
		}
		out = append(out, ModelInfo{
			ID: prov + "/" + modelID, Provider: prov, ModelID: modelID,
			SupportsTools: tools, ContextWindow: ctxWin, TTFTms: m.TTFTMs,
			SuccessRate: 1, TotalTokens: m.TotalTokens, RemainingTokens: m.RemainingTokens,
			PoolID: m.PoolID, TosFlag: tos, Region: region,
		})
	}
	return out, nil
}

// Balance reads the authoritative upstream balance. Errors keep a candidate in "probing" (PR-09).
func (a *OmniRouteAdapter) Balance(ctx context.Context, ep domain.ModelEndpoint) (float64, error) {
	if strings.TrimSpace(a.AdminToken) == "" {
		return 0, fmt.Errorf("admin token required for balance reconciliation")
	}
	u := fmt.Sprintf("%s/api/balance?provider=%s", a.BaseURL, urlQueryEscape(ep.Provider))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set(a.AdminTokenHeader, a.AdminToken)
	resp, err := a.Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("balance endpoint returned HTTP %d", resp.StatusCode)
	}
	var body struct {
		Available *float64 `json:"available"`
		Balance   *float64 `json:"balance"`
		Data      *struct {
			Available *float64 `json:"available"`
			Balance   *float64 `json:"balance"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body); err != nil {
		return 0, err
	}
	switch {
	case body.Available != nil:
		return *body.Available, nil
	case body.Balance != nil:
		return *body.Balance, nil
	case body.Data != nil && body.Data.Available != nil:
		return *body.Data.Available, nil
	case body.Data != nil && body.Data.Balance != nil:
		return *body.Data.Balance, nil
	default:
		return 0, fmt.Errorf("balance field missing in response")
	}
}

func urlQueryEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "/", "%2F"), " ", "%20")
}

// Complete sends one pinned attempt to the gateway. The response's actual model headers drive attribution.
func (a *OmniRouteAdapter) Complete(ctx context.Context, ep domain.ModelEndpoint, req CompletionRequest) (CompletionResponse, error) {
	start := time.Now()
	payload := map[string]any{
		"model":    ep.ID,
		"messages": req.Messages,
		"stream":   req.Stream,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return CompletionResponse{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return CompletionResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if a.ProxyKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+a.ProxyKey)
	}
	if req.SessionKey != "" {
		httpReq.Header.Set("x-session-id", req.SessionKey)
	}
	if req.HandoffSummary != "" {
		httpReq.Header.Set("X-FreeRoute-Handoff-Summary", req.HandoffSummary)
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	resp, err := a.Client.Do(httpReq)
	if err != nil {
		return CompletionResponse{ErrorCode: "unreachable", LatencyMs: time.Since(start).Milliseconds()}, nil
	}
	defer resp.Body.Close()

	actualModel := resp.Header.Get("X-OmniRoute-Model")
	if actualModel == "" {
		actualModel = ep.ID
	}
	actualProvider := resp.Header.Get("X-OmniRoute-Provider")
	if actualProvider == "" {
		actualProvider = ep.Provider
	}
	out := CompletionResponse{
		Model: actualModel, Provider: actualProvider, StatusCode: resp.StatusCode,
		LatencyMs:    time.Since(start).Milliseconds(),
		HandoffChars: req.HandoffChars, TruncatedMessages: req.TruncatedMessages,
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		out.ErrorCode = "429"
		return out, nil
	}
	if resp.StatusCode >= 500 {
		out.ErrorCode = "5xx"
		return out, nil
	}
	if resp.StatusCode >= 400 {
		out.ErrorCode = fmt.Sprintf("http_%d", resp.StatusCode)
		return out, nil
	}
	if req.Stream {
		out.FirstByteSent, out.Content, out.ErrorCode = readSSE(resp.Body)
		if out.ErrorCode != "" {
			return out, nil
		}
	} else {
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			out.ErrorCode = "midstream"
			return out, nil
		}
		var chat struct {
			Choices []struct {
				Message struct {
					Content   string `json:"content"`
					ToolCalls []any  `json:"tool_calls"`
				} `json:"message"`
			} `json:"choices"`
			Usage struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(data, &chat); err != nil {
			out.ErrorCode = "invalid_response"
			return out, nil
		}
		if len(chat.Choices) > 0 {
			out.Content = chat.Choices[0].Message.Content
			out.ToolCallsValid = true
		}
		out.TokensIn = chat.Usage.PromptTokens
		out.TokensOut = chat.Usage.CompletionTokens
		out.FirstByteSent = true
	}
	out.ToolCallsValid = true
	out.JSONValid = true
	out.LatencyMs = time.Since(start).Milliseconds()
	return out, nil
}

func readSSE(r io.Reader) (firstByteBefore bool, content string, errCode string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "data:") {
			chunk := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if chunk == "[DONE]" {
				return firstByteBefore, content, ""
			}
			var evt struct {
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
				} `json:"choices"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal([]byte(chunk), &evt) == nil && evt.Error != nil {
				return firstByteBefore, content, "midstream"
			}
			if len(evt.Choices) > 0 && evt.Choices[0].Delta.Content != "" {
				content += evt.Choices[0].Delta.Content
				firstByteBefore = true
			}
		}
	}
	if err := sc.Err(); err != nil {
		return firstByteBefore, content, "midstream"
	}
	return firstByteBefore, content, ""
}
