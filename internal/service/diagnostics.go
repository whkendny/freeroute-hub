package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/provider"
	"freeroute-hub/internal/router"
)

// --- PR-05: WorkBuddy main + auxiliary dual-pointing self-check ---

type WorkBuddyCheckInput struct {
	GatewayBaseURL     string `json:"gatewayBaseUrl"`
	MainBaseURL        string `json:"mainBaseUrl"`
	MainModelID        string `json:"mainModelId"`
	AuxiliaryBaseURL   string `json:"auxiliaryBaseUrl"`
	AuxiliaryModelID   string `json:"auxiliaryModelId"`
	AuxiliaryUsageSeen bool   `json:"auxiliaryUsageSeen"`
}

type CheckItem struct {
	Item   string `json:"item"`
	Result string `json:"result"` // pass | fail
	Hint   string `json:"hint,omitempty"`
}

type WorkBuddyCheckResult struct {
	Status string      `json:"status"` // 已接入 | 待修复
	Items  []CheckItem `json:"items"`
}

func (s *Service) WorkBuddySelfCheck(role domain.Role, in WorkBuddyCheckInput) WorkBuddyCheckResult {
	gw := strings.TrimRight(strings.TrimSpace(in.GatewayBaseURL), "/")
	if gw == "" {
		gw = "http://127.0.0.1:20128/v1"
	}
	gate := func(base, model string) bool {
		return strings.TrimRight(strings.TrimSpace(base), "/") == gw && strings.TrimSpace(model) != ""
	}
	mainOK := gate(in.MainBaseURL, in.MainModelID)
	auxOK := gate(in.AuxiliaryBaseURL, in.AuxiliaryModelID)
	items := []CheckItem{
		{Item: "主模型指向网关", Result: boolResult(mainOK), Hint: "填入 Base URL 与 combo 名称"},
		{Item: "辅助任务模型指向网关（NFR-11 / R-08）", Result: boolResult(auxOK), Hint: "底部「辅助任务模型」必须同步切到网关，否则摘要/记忆仍消耗官方额度"},
		{Item: "辅助请求出现在 X-OmniRoute-Model 归因用量", Result: boolResult(auxOK && in.AuxiliaryUsageSeen), Hint: "若设置已指向但用量缺失，请检查 WorkBuddy 版本是否支持辅助任务模型设置"},
	}
	status := "已接入"
	if !mainOK || !auxOK {
		status = "待修复"
	}
	s.audit(string(role), "client_onboarding_check", "workbuddy", status)
	return WorkBuddyCheckResult{Status: status, Items: items}
}

func boolResult(ok bool) string {
	if ok {
		return "pass"
	}
	return "fail"
}

// --- PR-06: First-run 5-minute doctor package with four mandatory P0 checks ---

type DoctorRunResult struct {
	Report domain.DoctorReport `json:"report"`
}

func (s *Service) RunDoctor(ctx context.Context, role domain.Role, instanceID, comboName string) (DoctorRunResult, error) {
	if err := s.requireRole(role, domain.RoleAdmin); err != nil {
		return DoctorRunResult{}, err
	}
	instID := instanceOrDefault(s.Store, instanceID)
	if err := s.requireDualChannel(instID); err != nil {
		return DoctorRunResult{}, err
	}
	combos := s.Store.Combos()
	if comboName == "" {
		if _, ok := combos["workbuddy"]; ok {
			comboName = "workbuddy"
		} else {
			for name := range combos {
				comboName = name
				break
			}
		}
	}
	if comboName == "" {
		return DoctorRunResult{}, apix.NewError(apix.ConfigInvalid, "尚无可用 combo，请先完成 PR-03", 400)
	}

	report := domain.DoctorReport{
		ID:         fmt.Sprintf("doctor-%d", s.Now().UnixNano()),
		InstanceID: instID, Checks: []domain.DoctorCheck{}, Timestamp: s.Now(),
	}

	started := time.Now()
	// 0. setup + doctor base environment / dual-channel probe
	probe, err := s.ProbeInstance(ctx, instID)
	base := domain.DoctorCheck{Name: "setup + doctor 基础环境", Status: "green", DurationMs: time.Since(started).Milliseconds()}
	if err != nil || probe.WriteBlocked {
		base.Status = "red"
		base.Message = "代理/管理双通道未就绪，写操作已阻断"
		base.FixCommand = "omniroute setup && omniroute doctor && 检查 FR_ADMIN_TOKEN"
	} else {
		base.Message = "配置、端口、Node 运行时与双鉴权通道正常"
	}
	report.Checks = append(report.Checks, base)

	msgs := []provider.Message{{Role: "user", Content: "请保持上一轮任务目标，继续输出 JSON 与工具调用"}}

	// ① 429 / low-headroom proactive switch before first byte
	t1 := time.Now()
	c1 := domain.DoctorCheck{Name: "① 低额度/429 主动切换"}
	if sb, ok := s.Adapter.(*provider.SandboxAdapter); ok {
		sb.ResetAttempts()
	}
	res1, err1 := s.Router.Execute(ctx, routerRequest(comboName, msgs, "429_first:1"))
	if err1 == nil && res1.Trace.Status == "success" && hasPreByteSwitch(res1.Switches, "429") {
		c1.Status = "green"
		c1.Message = "首字节前切至下一顺位，上下文交接已记录"
	} else {
		c1.Status = "red"
		c1.Message = "未能在首字节前完成 429 主动切换"
		c1.FixCommand = "omniroute combo create " + comboName + " --strategy context-relay --models \"...\""
	}
	c1.DurationMs = time.Since(t1).Milliseconds()
	report.Checks = append(report.Checks, c1)

	// ② Midstream interruption behavior (physical boundary NFR-05)
	t2 := time.Now()
	c2 := domain.DoctorCheck{Name: "② 首字节后中断行为", Status: "yellow"}
	if sb, ok := s.Adapter.(*provider.SandboxAdapter); ok {
		sb.ResetAttempts()
	}
	res2, _ := s.Router.Execute(ctx, routerRequest(comboName, msgs, "midstream"))
	if res2.Trace.Status == "stream_error" && hasMidstreamEvent(res2.Switches) {
		c2.Message = "stream_error 已如实记录（首字节后不可 failover），需按 P0 结论决定是否投入 EX-35"
		c2.FixCommand = "不要宣称无缝；保留客户端回传完整对话历史"
	} else {
		c2.Status = "red"
		c2.Message = "首字节后中断未被正确标记为 stream_error"
		c2.FixCommand = "检查 NFR-05 实现，禁止首字节后重试"
	}
	c2.DurationMs = time.Since(t2).Milliseconds()
	report.Checks = append(report.Checks, c2)

	// ③ Compression level long conversation: tool / JSON drift check.
	// We run TWO passes: one clean (should pass format) and one drift-prone
	// (sandbox marks invalid). The delta tells us whether the guardrail
	// would have caught the drift on a real switch (PR-06 Accept).
	t3 := time.Now()
	c3 := domain.DoctorCheck{Name: "③ 压缩档位长对话"}
	longMsgs := make([]provider.Message, 0, 18)
	for i := 0; i < 18; i++ {
		longMsgs = append(longMsgs, provider.Message{
			Role:    "user",
			Content: fmt.Sprintf("第 %d 轮长对话：请保持工具参数与 JSON 结构一致，包含字段 id/name/args", i+1),
		})
	}
	// Pass A: clean long conversation — must preserve format even after handoff truncation.
	if sb, ok := s.Adapter.(*provider.SandboxAdapter); ok {
		sb.ResetAttempts()
	}
	res3a, err3a := s.Router.Execute(ctx, routerRequest(comboName, longMsgs, ""))
	cleanOK := err3a == nil && res3a.Response.JSONValid && res3a.Response.ToolCallsValid
	// Pass B: drift scenario — sandbox intentionally breaks JSON/tool format.
	if sb, ok := s.Adapter.(*provider.SandboxAdapter); ok {
		sb.ResetAttempts()
	}
	res3b, _ := s.Router.Execute(ctx, routerRequest(comboName, longMsgs, "compression_drift"))
	driftDetected := !res3b.Response.JSONValid || !res3b.Response.ToolCallsValid
	switchSwitched := len(res3b.Switches) > 0
	switch {
	case cleanOK && driftDetected:
		c3.Status = "green"
		c3.Message = "长对话压缩后格式保持一致；漂移场景被如实标记（P1 启用出口护栏后可同请求内切下一模型）"
	case cleanOK && !driftDetected:
		c3.Status = "yellow"
		c3.Message = "长对话格式未漂移，但漂移检测场景未触发；请人工核对压缩档位配置"
	default:
		c3.Status = "yellow"
		c3.Message = fmt.Sprintf("检测到工具/JSON 格式漂移（switched=%v）；P0 记录基线，P1 启用 EX-36 出口护栏", switchSwitched)
		c3.FixCommand = "降低压缩档位或启用 EX-36 同请求内切下一模型"
	}
	c3.DurationMs = time.Since(t3).Milliseconds()
	report.Checks = append(report.Checks, c3)

	// ④ Dual-protocol compat switches + balance reconciliation (zero billing red line)
	t4 := time.Now()
	c4 := domain.DoctorCheck{Name: "④ 双协议 compat + 余额对账"}
	snippet, snippetErr := s.GenerateSnippet(role, SnippetInput{Client: "dsh", ComboName: comboName})
	compatOK := snippetErr == nil && strings.Contains(snippet.Snippet, "maxTokensField: max_tokens") &&
		strings.Contains(snippet.Snippet, "supportsDeveloperRole: false") &&
		strings.Contains(snippet.Snippet, "thinkingFormat: deepseek") &&
		strings.Contains(snippet.Snippet, "supportsMidConvoToolChanges: true")
	// Reconcile every eligible CN endpoint in deterministic order (PR-09 zero-billing red line).
	epMap := s.Store.Endpoints()
	epIDs := make([]string, 0, len(epMap))
	for id, ep := range epMap {
		if ep.Eligible() && ep.Region == "cn" {
			epIDs = append(epIDs, id)
		}
	}
	sort.Strings(epIDs)
	billingOK := true
	delta := 0.0
	anyKnown := false
	for _, id := range epIDs {
		rec, recErr := s.Reconcile(ctx, role, id)
		if recErr == nil && rec.BalanceKnown {
			anyKnown = true
			delta += rec.Delta
			if rec.Delta < 0 {
				billingOK = false
			}
		} else {
			billingOK = false
		}
	}
	if !anyKnown {
		billingOK = false
	}
	report.BillingDelta = delta
	if compatOK && billingOK {
		c4.Status = "green"
		c4.Message = "四项 compat 开关齐全；验活前后余额一致（0 扣费）"
	} else if !billingOK {
		c4.Status = "red"
		c4.Message = "检测到扣费或余额无法确认；相关 provider 已隔离，禁止入链（R-04）"
		c4.FixCommand = "检查隔离队列，确认上游免费层条款后由 Admin 恢复"
	} else {
		c4.Status = "yellow"
		c4.Message = "compat 开关需人工核对（omniroute launch deepseek）"
		c4.FixCommand = "omniroute launch deepseek --dry-run"
	}
	c4.DurationMs = time.Since(t4).Milliseconds()
	report.Checks = append(report.Checks, c4)

	for _, c := range report.Checks {
		if c.Status == "red" {
			report.Status = "block"
			break
		}
		if c.Status == "yellow" {
			report.Status = "warn"
		}
	}
	if report.Status == "" {
		report.Status = "pass"
	}
	s.Store.SaveDoctorReport(report)
	s.audit(string(role), "doctor_run", report.ID, report.Status)
	return DoctorRunResult{Report: report}, nil
}

func routerRequest(comboName string, msgs []provider.Message, scenario string) router.RouteRequest {
	return router.RouteRequest{
		RequestID: "doctor-" + scenario, ClientPlatform: "workbuddy",
		RequestedModel: comboName, Messages: msgs, Stream: true, Scenario: scenario,
	}
}

func hasPreByteSwitch(events []domain.SwitchEvent, trigger string) bool {
	for _, e := range events {
		if e.Trigger == trigger && e.FirstByteBefore {
			return true
		}
	}
	return false
}

func hasMidstreamEvent(events []domain.SwitchEvent) bool {
	for _, e := range events {
		if e.Trigger == "midstream" && !e.FirstByteBefore {
			return true
		}
	}
	return false
}

// --- PR-07: Client config snippet generator ---

type SnippetInput struct {
	Client             string `json:"client"`
	InstanceID         string `json:"instanceId,omitempty"`
	ComboName          string `json:"comboName"`
	Key                string `json:"key,omitempty"`
	RevealKey          bool   `json:"revealKey,omitempty"`
	MainBaseURL        string `json:"mainBaseUrl,omitempty"`
	MainModelID        string `json:"mainModelId,omitempty"`
	AuxiliaryBaseURL   string `json:"auxiliaryBaseUrl,omitempty"`
	AuxiliaryModelID   string `json:"auxiliaryModelId,omitempty"`
	AuxiliaryUsageSeen bool   `json:"auxiliaryUsageSeen,omitempty"`
}

type SnippetResult struct {
	Client      string                `json:"client"`
	Constraints []string              `json:"constraints"`
	Snippet     string                `json:"snippet"`
	Masked      bool                  `json:"masked"`
	SelfCheck   *WorkBuddyCheckResult `json:"selfCheck,omitempty"`
}

var clientConstraints = map[string][]string{
	"workbuddy": {
		"OpenAI 兼容 /v1 · 统一 Key",
		"主模型 + 辅助任务模型均须指向网关（R-08）",
		"稳定流式 Tool Calling 与 JSON 输出",
	},
	"dsh": {
		"omniroute launch deepseek（core 级）",
		"Node >= 24.9.0 · 上下文 >= 98,304",
		"四项 compat 开关 + auxiliary-model 改道",
	},
	"feishu": {
		"公网 HTTPS /v1/chat/completions（P2）",
		"接入验证使用非流式请求",
		"能力收敛 combo：推理 + 函数调用同时生效；禁止全量 auto",
	},
	"doubao": {
		"仅 OpenAI Chat Completions + Function Calling",
		"自定义公网 URL 是否允许待 P2 实测",
		"每人最多 10 个自定义模型；需 AI Plus/旗舰版",
	},
	"agent": {
		"四协议任选：/v1/chat/completions · /v1/responses · /v1/messages · /v1beta/models",
		"MCP Server 129 工具",
		"按 launch:<tool>:<sessionId> 打标隔离预算",
	},
}

func (s *Service) GenerateSnippet(role domain.Role, in SnippetInput) (SnippetResult, error) {
	if in.RevealKey && role != domain.RoleAdmin {
		return SnippetResult{}, apix.NewError(apix.PermissionDenied, "仅 Admin 可导出明文 Key", 403)
	}
	constraints, ok := clientConstraints[in.Client]
	if !ok {
		return SnippetResult{}, apix.NewError(apix.ConfigInvalid, "不支持的客户端类型", 400)
	}
	if strings.TrimSpace(in.ComboName) == "" || in.ComboName == "auto" {
		return SnippetResult{}, apix.NewError(apix.ConfigInvalid, "必须先选择命名 combo，禁止全量 auto（R-07）", 400)
	}
	combo, ok := s.Store.Combos()[in.ComboName]
	if !ok {
		return SnippetResult{}, apix.NewError(apix.ConfigInvalid, "combo 不存在", 404)
	}
	key := maskKey(in.Key)
	if in.RevealKey && in.Key != "" {
		key = in.Key
	}
	base := ""
	if inst, ok := s.Store.Instances()[instanceOrDefault(s.Store, in.InstanceID)]; ok {
		base = inst.BaseURL + "/v1"
	}
	if base == "" {
		base = "http://127.0.0.1:20128/v1"
	}
	res := SnippetResult{Client: in.Client, Constraints: append([]string(nil), constraints...), Masked: !in.RevealKey}
	switch in.Client {
	case "workbuddy":
		check := s.WorkBuddySelfCheck(role, WorkBuddyCheckInput{
			GatewayBaseURL: base, MainBaseURL: in.MainBaseURL, MainModelID: in.MainModelID,
			AuxiliaryBaseURL: in.AuxiliaryBaseURL, AuxiliaryModelID: in.AuxiliaryModelID,
			AuxiliaryUsageSeen: in.AuxiliaryUsageSeen,
		})
		res.SelfCheck = &check
		res.Snippet = fmt.Sprintf("# WorkBuddy -> 设置 -> 模型 -> 添加自定义模型\nBase URL : %s\nAPI Key  : %s\n模型 ID  : %s\n辅助任务模型 : %s   <- 必须同步切换（自检：%s）",
			base, key, combo.Name, combo.Name, check.Status)
	case "dsh":
		res.Snippet = fmt.Sprintf("# $DSH_HOME/cordis.patch.yml（部署级 insert）\nproviders:\n  omniroute:\n    baseURL: %s\n    apiKey: %s\n    api: openai-completions\ncompat:\n  maxTokensField: max_tokens\n  supportsDeveloperRole: false\n  thinkingFormat: deepseek\n  supportsMidConvoToolChanges: true\nreasoningEfforts: [low, medium, high]\nauxiliary-model: %s  # 必须改道到网关",
			base, keyOrEnv(key), combo.Name)
	case "feishu":
		res.Snippet = fmt.Sprintf("# 飞书 aily 企业工作伙伴（PR-26）\n# 1. 企业后台 -> 智能伙伴 -> 模型配置\nEndpoint : %s/v1/chat/completions\nAPI Key  : %s\n模型 ID  : %s\n# 2. 能力勾选 : 推理 + 函数调用（同时生效）\n# 3. 验证 : stream = false（非流式输出）\n# 4. 平台标签 : launch:feishu-aily:<sessionId>\n# 5. Budget Rule : aily-%s 的每日配额",
			base, key, combo.Name, combo.Name)
	case "doubao":
		res.Snippet = fmt.Sprintf("# 豆包工作伙伴（PR-27）\n# 前置结论 : 自定义公网 URL 是否允许？\n# 可行 -> %s/v1/chat/completions + 独立虚拟 Key\n# 不可行 -> 走飞书 aily 企业后台自由地址路径\n# 平台标签 : launch:doubao:<sessionId>\n# 能力收敛 : 推理 + 函数调用（同时勾选）",
			base)
	case "agent":
		res.Snippet = fmt.Sprintf("OPENAI_BASE_URL=%s\nOPENAI_API_KEY=%s\nOPENAI_MODEL=%s\n# Anthropic / Gemini CLI 可换对应协议端点", base, key, combo.Name)
	}
	s.audit(string(role), "config_snippet_generated", in.Client, fmt.Sprintf("combo=%s masked=%v", combo.Name, res.Masked))
	return res, nil
}

func maskKey(key string) string {
	k := strings.TrimSpace(key)
	if k == "" {
		return "olx_•••• (未配置密钥，导出时脱敏)"
	}
	if len(k) <= 8 {
		return "olx_••••"
	}
	return k[:5] + "••••" + k[len(k)-4:]
}

func keyOrEnv(key string) string {
	if strings.HasPrefix(key, "olx_••••") {
		return "${OLX_DSH_KEY}"
	}
	return key
}
