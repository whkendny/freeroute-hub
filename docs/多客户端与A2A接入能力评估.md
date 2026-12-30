# 多客户端与A2A接入能力评估

# 多客户端（飞书 / 豆包工作伙伴 / Kimi / 开源 Agent / A2A）接入能力评估

> **文档定位**：《免费模型网关技术方案-OmniRoute版.md》的扩展评估，回答"同一套 API 能否接入除 WorkBuddy 之外的办公工作台与开源 Agent，缺口是什么"
> **数据核实时间**：2026-12-30 23:26–23:34 (GMT+8)，来自 OmniRoute 官方文档、飞书 aily 官方帮助中心、Kimi 开放平台、A2A 官方文档与 GitHub API
> **结论速览**：开源 Agent 与 MCP 原生支持；A2A 作为 Server 支持但有**协议版本代差**；飞书 aily / 豆包工作伙伴**部分支持且有硬约束**，需要补公网入口、能力声明映射、非流式兼容与会话透传等能力

---

## 一、逐类支持情况总表

| 客户端类型 | 是否支持 | 接入方式 / 关键约束 | 缺口与风险 |
| --- | --- | --- | --- |
| **WorkBuddy** | ✅ 已验证路径 | 自定义 OpenAI 兼容：`http://127.0.0.1:20128/v1` + 统一 Key + `model=auto:workbuddy` | 主模型与辅助任务模型需一并切换 |
| **飞书 aily 企业工作伙伴 / 智能伙伴** | ⚠️ 条件支持 | 企业后台「模型管理 → 接入模型 → 自定义模型」，要求 **OpenAI 兼容 API**，填模型名称、能力、上下文长度、请求地址、请求头、RPM/TPM；接入验证用**非流式请求** | 需公网 HTTPS；模型需同时支持**推理 + 函数调用且两者同时生效**；需企业管理员配置；模型不可用可降级平台内置 |
| **豆包工作伙伴（飞书体系内）** | ⚠️ 条件支持且卡点更多 | 个人设置 → 模型管理 → `+ 自定义模型`；**仅支持兼容 OpenAI Chat Completions 的主流国内模型，且需支持 Function Calling**；接口地址**从预置厂商列表选择**（豆包/DeepSeek/Kimi/GLM/千问/MiniMax/千帆） | 接口地址是否允许填任意 URL **未确认，必须实测**；每人最多 10 个自定义模型；需飞书 AI Plus 会员或旗舰版企业包；产物费与工具费仍扣飞书 AI 额度 |
| **Kimi 工作台 / Kimi Code** | ⚠️ 命名待澄清 | 未检索到名为"Kim 工作台"的独立产品文档；若指 Kimi 系工作台或 Kimi Code CLI，其 API 兼容 OpenAI Chat Completions / Responses / Anthropic Messages 三种格式 | 请确认具体产品；Kimi 侧更适合作为**上游免费/付费 provider** 或经自定义端点接入 OmniRoute，而非把 OmniRoute 接入 Kimi 工作台 |
| **开源 Agent（LangGraph / CrewAI / Pydantic AI / OpenCode / Claude Code / Dify / Coze 等）** | ✅ 原生支持 | `/v1` 同时兼容 OpenAI Chat Completions、OpenAI Responses、Anthropic Messages、Gemini 协议；Dashboard 目录含 **39 个 CLI/agent 集成**（28 编码工具 + 11 agents），`omniroute run` / `omniroute configure` / `setup-*` 一键配置 | 部分工具（Factory Droid、Cursor Agent CLI、Warp AI）只**部分支持**自定义 base URL |
| **MCP 生态** | ✅ 原生支持 | 内置 MCP Server **129 个工具**；支持远程/本地 MCP 联邦 | 需按平台权限配置 |
| **A2A（Agent2Agent）** | ⚠️ Server 端支持，有代差 | `POST /a2a` JSON-RPC 2.0 + `/api/a2a/*` REST；Agent Card 在 `/.well-known/agent.json`；支持 `message/send`、`message/stream`（SSE）、`tasks/get`、`tasks/cancel`；**默认关闭**，需在 Endpoints → A2A 开启 | 文档标注 **A2A Protocol v0.3**（最后更新 2026-06-28），而 A2A v1.0.0/v1.0.1 已于 2026-03/05 发布；Agent Card 路径与 v1.0 推荐的 `/.well-known/agent-card.json` 不一致；**未发现 A2A Client（主动委派其他 Agent）能力** |
| **其他办公 Agent（千问办公等）** | ✅ 通常支持 | 自定义模型入口填 Base URL / API Key / 模型名称即可 | 平台默认超时差异大（60–120s），需调高；字段名与是否拼 `/v1` 各平台不统一 |

> **命名澄清**："飞书的豆包工作台"与飞书 aily 官方文档中的「豆包工作伙伴」一致（同属 `aily.feishu.cn` 体系）；"Kim 工作台"未检索到对应官方产品，可能是 Kimi 工作台的笔误，需团队确认。

---

## 二、OmniRoute 的 A2A 实现细节（官方文档核实）

来源：`docs/frameworks/A2A-SERVER.md`（version 3.8.40，lastUpdated 2026-06-28）

| 项 | 实现 |
| --- | --- |
| 协议版本 | **Agent-to-Agent Protocol v0.3** |
| 两种入口 | JSON-RPC 2.0 `POST /a2a`（规范入口）；REST `/api/a2a/*`（状态、任务列表、取消） |
| 发现 | `GET /.well-known/agent.json` 返回 Agent Card，版本自动同步 `package.json` |
| 认证 | `Authorization: Bearer YOUR_OMNIROUTE_API_KEY`；未配置 Key 时绕过认证 |
| 开关 | **默认关闭**，由 Endpoints → A2A 控制；关闭时 `/a2a` 返回 503 + JSON-RPC `-32000` |
| 方法 | `message/send`（同步）、`message/stream`（SSE）、`tasks/get`、`tasks/cancel`；任务由 `A2ATaskManager` 管理，默认 TTL 5 分钟 |
| 技能与元数据 | `skill: "smart-routing"`，`metadata.combo` 可显式指定 combo；返回 `routing_explanation`、`resilience_trace`、`policy_verdict`、`cost_envelope` |

**A2A 协议现状（2026-12 核实）**：A2A 由 Google 捐赠给 Linux Foundation，现为 Agentic AI Foundation（AAIF）成长期项目，Apache-2.0；v1.0.0 于 2026-03-12 发布、v1.0.1 于 2026-05-28 发布；150+ 组织支持，LangGraph / CrewAI / Pydantic AI / Agno / LiteLLM 等已内置 A2A 集成。v1.0 支持 JSON-RPC 2.0、gRPC、HTTP+JSON/REST 三种绑定，Agent Card 推荐路径为 `/.well-known/agent-card.json`，并引入 Signed Agent Cards 与 `supportedInterfaces`。

> **判断**：OmniRoute 的 A2A 是"网关包装成一个可被 A2A 调用的智能路由 Agent"，**能接入绝大多数 A2A v0.3 客户端**；但与 v1.0 严格客户端互通存在适配风险，且缺少 Agent 间主动委派（Client）能力。

---

## 三、不支持 / 受限的能力缺口清单

| 优先级 | 缺口 | 具体表现 | 需补齐的能力 |
| --- | --- | --- | --- |
| **P0** | **公网可达与 HTTPS 入口** | 飞书/豆包是云端服务，无法访问本机 `127.0.0.1:20128`；内网地址混合内容也会被浏览器拦截 | 将 OmniRoute 部署到 VPS / 内网穿透，配置合法证书、反向代理鉴权、IP 白名单；为不同平台签发独立虚拟 Key（OmniRoute 已有 tunnels / VPS hardened Compose 文档与虚拟 Key 能力，需补齐运维配置与审计） |
| **P0** | **接入验证的非流式兼容** | 飞书 aily 接入自定义模型时**使用非流式请求验证**，成功才允许保存 | 实测 `POST /v1/chat/completions` 在 `stream:false` + `model=auto:workbuddy` 下返回完整 OpenAI 结构（含 `usage`、`finish_reason`），并确认 combo 路由不依赖流式 |
| **P0** | **模型能力声明与准入映射** | 飞书需勾选文生文 / 函数调用 / 推理 / 图片理解、填上下文长度与 RPM/TPM；企业工作伙伴要求**推理 + 函数调用同时生效**，否则工具不触发、流程中断 | 为办公平台单独建"能力收敛版 combo"，保证链内每个模型都同时具备 Function Calling 与 Reasoning；在 Dashboard 维护能力矩阵并映射为各平台字段；不要直接把 `auto` 全量池暴露给飞书 |
| **P0** | **豆包工作伙伴接口地址限制** | 官方文档写"接口地址从预置厂商列表中选择"，未说明可填任意 URL | **先实测能否填公网 OmniRoute 地址**；若不行，改走飞书 aily 企业后台「自定义模型 → 模型请求地址」自由填写路径，或评估中间件方案（注意平台 ToS） |
| **P1** | **会话标识与上下文透传** | 办公平台是否透传稳定 `x-session-id` 或完整历史未知；`context-relay` 依赖请求上下文，单轮截断会退化 | 在适配层做首条用户消息哈希兜底生成 sessionKey；核对各平台"读取对话轮数"设置并调大；对切换后首轮做上下文承接校验 |
| **P1** | **A2A v1.0 适配** | v0.3 文档、`/.well-known/agent.json` 与 v1.0 规范 `/.well-known/agent-card.json`、`supportedInterfaces` 有代差 | 增加 Agent Card 双路径与 `supportedInterfaces` 适配层；实测与 LangGraph / Pydantic AI 的 A2A v1.0 客户端互通；必要时引入 [agentgateway/agentgateway](https://github.com/agentgateway/agentgateway)（7,145★ / Rust / Apache-2.0 / AAIF 托管，原生 MCP + A2A + LLM 网关与策略治理）做 A2A 联邦 |
| **P1** | **A2A Client 能力** | OmniRoute 目前是 A2A Server，网关不会主动发现并委派给其他 A2A Agent | 若需要"网关编排多个 A2A Agent"，叠加 agentgateway 或在自研编排层实现 A2A Client（Agent Card 发现 + 任务委派 + 结果回传） |
| **P1** | **多租户用量归因与预算隔离** | 多个办公平台/成员共用一把 Key 时，无法区分谁吃光了免费额度 | 按「平台 × 用户」签发独立虚拟 Key，启用 Budget Rules（每人消费上限、共享池与个人覆盖）、per-key 成本与 token 上限；统一在 Dashboard 归因 |
| **P2** | **平台超时与失败语义对齐** | 办公 Agent 默认超时常见 60–120s，多步工具循环易被掐断；部分平台自定义模型不可用时自动降级平台内置 | 统一调高超时至 120s+；明确是否开启"不可用时切换到智能选择"开关，避免静默绕过免费链路产生平台积分消耗 |
| **P2** | **计费口径对齐** | 飞书自定义模型仅免模型费，产物费、工具费仍扣飞书 AI 额度，且需 AI Plus 会员或旗舰版企业包；每人最多 10 个自定义模型 | 在团队文档写清两套计费（平台积分 vs 外部免费通道）；把所需自定义模型数量控制在 10 个以内 |

---

## 四、扩展后的推荐架构

```mermaid
flowchart TB
  subgraph CLIENTS["多客户端层"]
    C1["WorkBuddy"]
    C2["飞书 aily / 豆包工作伙伴"]
    C3["Kimi 系 / 千问办公等"]
    C4["开源 Agent<br/>LangGraph · CrewAI · Pydantic AI · OpenCode"]
    C5["A2A v1.0 客户端"]
  end

  subgraph EDGE["统一入口与适配层（新增能力）"]
    E1["公网 HTTPS + 反代鉴权<br/>+ IP 白名单"]
    E2["按平台/用户签发虚拟 Key<br/>+ Budget Rules"]
    E3["能力收敛 combo 映射<br/>+ 非流式兼容 + sessionKey 兜底"]
    E4["Agent Card v1.0 适配层<br/>（可选 agentgateway 联邦）"]
  end

  GW["OmniRoute 网关<br/>/v1 四协议 · MCP 129 工具 · A2A Server<br/>22 策略 · context-relay · 13 引擎压缩"]
  UP["免费上游池 + 国内自定义端点 + Ollama"]

  C1 --> E1
  C2 --> E1
  C3 --> E1
  C4 --> E1
  C5 --> E4
  E1 --> E2 --> E3 --> GW
  E4 --> GW
  GW <--> UP
```

**核心原则**：不同平台**不要共用一把 Key 和一条 combo**。为 WorkBuddy、飞书 aily、豆包工作伙伴分别签发虚拟 Key 并绑定能力收敛后的 combo，既隔离预算，也避免某平台触发 429 拖垮其他平台。

---

## 五、落地验证清单（建议顺序）

1. **先把 OmniRoute 放到公网 HTTPS 入口**，签发两把测试虚拟 Key，配预算上限。
2. **飞书 aily 企业后台**填 `https://<域名>/v1/chat/completions`、模型名 `workbuddy-office`、勾选文生文 + 函数调用 + 推理、填上下文长度与 RPM/TPM，确认非流式"测试连接"通过。
3. **豆包工作伙伴**实测接口地址能否填自定义 URL；若不能，记录限制并改走 aily 企业后台路径。
4. **为办公平台建能力收敛 combo**：链内只放"推理 + Function Calling 可同时生效"的模型，跑一轮带插件/工具的工作流验证不中断。
5. **开源 Agent 抽查**：选 Pydantic AI 或 LangGraph，分别用 OpenAI `/v1` 与 Anthropic Messages 协议各跑一次工具调用。
6. **A2A 互通**：开启 Endpoints → A2A，核对 `/.well-known/agent.json` 与 v1.0 Agent Card 差异，用 A2A v1.0 客户端实测 `message/send` 与 `message/stream`；如有代差，引入 agentgateway 做协议适配。
7. **计费与归因核对**：确认各平台产物费/工具费口径，检查 Dashboard 按虚拟 Key 的用量明细是否与预期一致。

---

## 六、参考来源（2026-12-30 23:26–23:34 GMT+8）

- OmniRoute 官方 `README.md`、`docs/frameworks/A2A-SERVER.md`
- 飞书 aily 官方帮助中心：《接入自定义模型》《接入 DeepSeek 模型》《豆包工作伙伴-模型管理》《模型管理》
- Kimi 开放平台：《API 概述》《模型 API：Kimi 的功能、设置与应用场景》
- A2A 官方 FAQ、社区中心、Linux Foundation 2026-04-09 公告
- [agentgateway/agentgateway](https://github.com/agentgateway/agentgateway) GitHub 仓库与官方网站
