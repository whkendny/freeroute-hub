# Harness生态接入与兼容方案

# Harness 生态接入与兼容方案（DeepSeek Harness 及同类编码 Agent）

> **文档定位**：与《免费模型网关技术方案-OmniRoute版.md》《多客户端与A2A接入能力评估.md》配套，新增 `FR-23`「Harness 生态兼容」。
> **数据核实时间**：2026-12-30 23:29–23:40 (GMT+8)，来源为 GitHub API、两仓库官方 README / 文档原文。
> **前序文档口径不变**；本文只补充 harness 类客户端的接入设计。

---

## 0. 一句话结论

**支持，且是原生一等支持**——`cheaper-inference/OmniRoute` 的 CLI 清单已把 `deepseek-ai/deepseek-harness`（`dsh`）列为 `core` 级工具，四协议与 dsh 的自定义 provider 协议完全对齐，可通过 `omniroute launch deepseek` 一键拉起并注入临时配置、短生命周期 token 与定制模型列表。真正要补的是**持久配置下发、网关兼容开关实测、辅助模型改道与"评测锁定模式"**。

---

## 1. 核实过的项目数据

| 仓库 | Star / Fork | 语言 / License | 最近更新 | 关键事实 |
| --- | ---: | --- | --- | --- |
| [deepseek-ai/deepseek-harness](https://github.com/deepseek-ai/deepseek-harness) | 302,867 / 38,183 | TypeScript / **MIT** | 2026-12-29 | `Open_issues=0`（反馈走 Discussions）；基于 Cordis 的"一切皆插件"架构；**developer preview，官方声明必有破坏兼容变更** |
| [cheaper-inference/OmniRoute](https://github.com/cheaper-inference/OmniRoute) | 97,950 / 15,745 | TypeScript / **MIT** | 2026-12-30 | `deepseek` 为 `core` 级 launch 工具；四协议 `/v1` 统一出口；39 个 CLI/agent 集成 |

> 注：DeepSeek Harness 是**编码 Agent harness（插件宿主）**，不是评测跑分框架；若团队另需 `lm-evaluation-harness` 类评测工具，见第 6 节。

---

## 2. 协议对齐：四对四完全匹配

`dsh` 的 **Custom model API** 支持四种 `api` 协议，配置写入 `$DSH_HOME/profiles/<profile>/cordis.patch.yml`（`dsh web` 默认 `<profile>=web`）：

| dsh `api` 值 | dsh 使用的协议 | OmniRoute 端点 | 模型发现请求 |
| --- | --- | --- | --- |
| `openai-completions` | OpenAI Chat Completions | `POST /v1/chat/completions` | `GET {baseURL}/models` + Bearer |
| `openai-responses` | OpenAI Responses | `POST /v1/responses` | `GET {baseURL}/models` + Bearer |
| `anthropic-messages` | Anthropic Messages | `POST /v1/messages` | `GET /v1/models` + `x-api-key` |
| `google-generative-ai` | Gemini API | `POST /v1beta/models/{...}` | `GET {baseURL}/models` + `x-goog-api-key` |

**一个 provider 只能绑定一种协议**：一个 OmniRoute 网关同时提供四协议，因此在 dsh 中需要建四个自定义 provider（同一 `baseURL`、不同 `api`、不同 Provider ID），分别指向同一个 `auto:<combo>`。Provider ID 创建后不可改名（请求、会话、模型默认值、凭据引用均依赖它），重命名只能新建再删除。

---

## 3. OmniRoute 对 dsh 的原生支持细节

来自 `docs/guides/LAUNCH.md` 与 `config/cli-tools-manifest.json`（v3.8.54）：

```bash
omniroute launch deepseek          # 别名 dsh / deepseek-harness
omniroute launch --list            # 查看可启动工具
omniroute launch deepseek --dry-run
```

| 维度 | 已实现行为 |
| --- | --- |
| 配置注入 | `dsh web --patch` + 临时 YAML patch，密钥走环境变量；**不改动用户自己的 dsh 配置** |
| 模型列表 | `inject`，为该次启动定制（协议、工具调用、上下文窗口、收藏模型） |
| 凭据隔离 | 签发短生命周期 `olx_` launch session token，请求打标 `launch:deepseek:<sessionId>`；退出即撤销 |
| 网关生命周期 | 本地无网关时自动 `127.0.0.1` 拉起，按租约保活，最后一次启动退出后自动停止 |
| 用量可见性 | 退出时打印本次会话用量与成本 |
| 硬性要求 | **必须指定模型**；Node \>= 24.9.0；**最小上下文 98,304**；仅启动 `web` profile，拒绝 `--patch` / `--profile` |

`core` 级列表还包含：`claude`（Claude Code）、`codex`、`opencode`、`hermes`（Hermes Agent）、`openclaw`、`omp`（Oh My Pi）、`pi`、`qwen`（Qwen Code）、`aider`、`cline`、`crush`；`supported` 级包含 `continue`、`copilot`、`gemini`、`goose`、`kilo`、`kimi`、`pool`。**"等 harness" 基本已被覆盖**，无需逐家写适配器。

---

## 4. 方案修订：在架构中新增 Harness 接入层

沿用 OmniRoute 版方案的四层架构，在「多客户端」层补一个 **Harness 接入子层**：

```text
[Harness 层]  dsh / Claude Code / Codex / OpenCode / Hermes / OpenClaw ...
      │  ① 优先 omniroute launch <tool>（临时 patch + olx_ token + 标签）
      │  ② 持久化场景用 $DSH_HOME/cordis.patch.yml 下发部署级 provider
      ▼
[OmniRoute 网关]  /v1/chat/completions · /v1/messages · /v1/responses · /v1beta
      ├─ 四协议统一出口 + combo 顺序链 + 主动切换 + context-relay
      ├─ 会话亲和键：x-deepseek-harness-session-id（需 P0 验证映射）
      ├─ 归因头：X-OmniRoute-Model / Provider / Tokens-In/Out / Fallback-Attempts
      └─ 策略隔离：launch:deepseek:<id> 标签 → 专用 combo + 独立虚拟 Key
      ▼
[免费上游池]  国内直连厂商 + 自定义端点 + 本地 Ollama 兜底
```

### 4.1 推荐的 dsh 持久配置（部署级下发，不改 dsh 源码）

写入 `$DSH_HOME/cordis.patch.yml`，对所有 profile 生效，用户不可误删，只需填自己的网关 Key：

```yaml
- insert:
    - id: llm-pi-ai-free-gateway
      name: '@deepseek-ai/dsh-llm-pi-ai/provider'
      config:
        provider: free-gateway
        displayName: Free Model Gateway
        apiKeyEnv: TEAM_GATEWAY_API_KEY
        api: openai-completions
        baseURL: http://127.0.0.1:20128/v1
        compat:
          maxTokensField: max_tokens
        models:
          - id: auto:workbuddy
          - id: auto:harness-coding
```

要选择其他协议（如给 Claude Code 风格的 thinking 块），另建一个 provider 行，`api: anthropic-messages`，`baseURL` 不变（OmniRoute 的 `/v1/messages` 在同一端口）。注意 `cordis.patch.yml` 的 config override 是**整条替换**，编辑已有 provider 时必须保留其他字段。

### 4.2 必须实测的网关兼容开关

dsh 的 pi-ai 适配器会根据 URL 猜测请求形状，非 OpenAI 官方地址常被误判。文档明确给出两个最常见坑：

| 开关 | 适用协议 | 解决的问题 |
| --- | --- | --- |
| `compat.maxTokensField: max_tokens` | `openai-completions` | dsh 默认发 `max_completion_tokens`，只认 `max_tokens` 的网关会拒收 |
| `compat.supportsDeveloperRole: false` | `openai-responses` | 声明 reasoning 的模型会把 system 提示发成 `role: "developer"`，很多网关直接拒绝 |
| `compat.thinkingFormat: deepseek` | `openai-completions` | DeepSeek V4 类默认思考模型，让 `off` 发 `thinking:{type:disabled}`、其他档发 `enabled` |
| `compat.supportsMidConvoSystemMessages: true`<br>`compat.supportsMidConvoToolChanges: true` | `anthropic-messages` | 插件动态增删工具时避免 thinking `signature` 失效 |

另需在模型项上声明 `reasoningEfforts`（如 `off:` / `high: high` / `max: max`），否则手工添加的模型不会显示 Effort 菜单；`off` 只能给确实能关思考的模型，否则触发 `UNSUPPORTED_REASONING_EFFORT`。**每个 compat 开关都必须给明确值**，留空会被拒绝而非忽略。

### 4.3 辅助模型必须改道

dsh 的会话标题、Timeline 报告、翻译默认走 `auxiliary-model`（默认 `automatic` → DeepSeek Flash 官方账户），Auto review 默认走主模型。按前序方案「WorkBuddy 辅助任务模型也要切」的同样逻辑，需在 `cordis.patch.yml` 把 `auxiliary-model` 的 `config.model` / `config.candidates` 指向网关 combo，否则会继续消耗 DeepSeek 官方额度并将对话历史上传到 DeepSeek。

### 4.4 上下文与会话亲和（关键增量）

dsh 在每次授权模型请求中发送以下头（详见 `docs/deepseek-llm-api-wire-extensions.md`）：

| Header | 含义 | 用途 |
| --- | --- | --- |
| `x-deepseek-harness-session-id` | 会话 ID 原文 | **作为会话亲和键**，尽量锁同一模型，避免每轮切换 |
| `x-deepseek-harness-user-id` | 稳定匿名 UUID | 多用户预算隔离维度 |
| `x-deepseek-harness-session-type: subagent` | 子 Agent 标记 | 与 `x-deepseek-harness-subagent-parent-session-id` 一起还原父子会话链 |
| `x-deepseek-harness-compact: 1` | 压缩请求 | 识别上下文压缩，避免把压缩请求路由到弱模型 |

> **待核实（P0 必测）**：OmniRoute 是否把这些头映射为自身的 `sessionKey` / 粘性会话键，官方文档尚未确认；若不识别，需加一层轻量请求头改写（把 `x-deepseek-harness-session-id` 映射到 OmniRoute 认可的 session 头），或依赖 OmniRoute 的 `launch:deepseek:<sessionId>` 标签做会话级归因。

隐私项：`dsh_session_log` 等扩展字段默认只发往 `deepseek.com` 及子域；`DSH_SESSION_LOG_ALLOW_CUSTOM_ENDPOINTS` 可放行自定义主机名，**建议保持默认关闭**，不向免费网关上传插件清单与会话事件。

---

## 5. 与"自动切换"的冲突及解法：新增评测锁定模式

这是引入 harness 后最大的设计约束，必须写进方案：

| 场景 | 诉求 | 路由策略 |
| --- | --- | --- |
| **日常编码 / Agent 对话** | 不断供、额度优先 | `auto:harness-coding` combo，主动切换 + `context-relay` + 13 引擎压缩 |
| **跑分 / 回归 / 算子对比** | **固定模型、结果可复现** | **锁定模式**：单一 `<provider>/<model>`、禁用 failover、记录 `X-OmniRoute-Model` 作为结果归属 |

- 免费模型池一天内会因额度降级而换模型，跑分结果不可比；**不能用 **`auto`** 做基线评测**。
- 在 dsh 侧用独立 profile 或固定 `model` 参数切到锁定 combo；在 OmniRoute 侧按 `launch:deepseek:<id>` 标签或专用虚拟 Key 区分两类流量，并关闭该 Key 的自动切换。
- 每次请求落库 `X-OmniRoute-Model`、`X-OmniRoute-Provider`、`X-OmniRoute-Fallback-Attempts`、`X-OmniRoute-Tokens-In/Out`，用于事后核验"这一轮到底是谁回答的"。
- 注意 `X-OmniRoute-Decision` 在流式首字节前可能来不及下发（1s / 部分慢上游 15s keepalive 后才发头）；非流式要设 `OMNIROUTE_NONSTREAM_KEEPALIVE_MS` 才能早期拿到路由头，复盘以日志与 `X-OmniRoute-*` 成本遥测头为准。

---

## 6. 若"harness"还指评测框架

如团队实际还要跑 `EleutherAI/lm-evaluation-harness`、`openai/simple-evals`、`SWE-bench` 等评测框架，接入路径同样成立：这类工具普遍只需 `OPENAI_API_BASE` / `OPENAI_API_KEY` + 固定 `model` 名，指向 `/v1/chat/completions` 即可，**但必须走第 5 节的锁定模式**。OmniRoute 自带 `/api/evals/*` 评测框架（内置 `golden-set`、`coding-proficiency`、`reasoning-logic`、`multilingual`、`safety-guardrails`、`instruction-following`、`codex-comparison` 七套套件，Dashboard → Usage → Evals），可先用它做网关路由回归，再上外部评测集。

---

## 7. 能力缺口与补齐清单

| 优先级 | 缺口 | 补齐动作 |
| --- | --- | --- |
| **P0** | `compat` 开关与四协议实际可用性 | 按第 4.2 节逐项实测，尤其 `maxTokensField` 与 `supportsDeveloperRole`；确认失败码与 dsh 重试策略匹配 |
| **P0** | 最小上下文 98,304 门槛 | 核对 combo 内每个免费模型 `contextWindow >= 98304`，否则 `launch deepseek` 过滤后无可用模型 |
| **P0** | 会话亲和头映射 | 测 `x-deepseek-harness-session-id` 是否被 OmniRoute 识别；不识别则加头改写层 |
| **P0** | 辅助模型改道 | 把 `auxiliary-model` 指向网关 combo，关掉官方会话日志上传 |
| **P1** | 持久配置分发 | 用 `$DSH_HOME/cordis.patch.yml` 部署级 provider 统一下发团队配置，`TEAM_GATEWAY_API_KEY` 由密钥管理注入 |
| **P1** | 评测锁定模式 | 为跑分流量建独立虚拟 Key + 单模型 combo + 禁 failover + 结果归因落库 |
| **P1** | 多 harness 差异化 combo | 按 `launch:<tool>:<sessionId>` 标签为 dsh / Claude Code / Codex / OpenCode 分别编排顺序链与预算 |
| **P2** | dsh 版本漂移 | developer preview 有破坏性变更，锁定 `npx @deepseek-ai/dsh` 版本；所有定制只放 patch 文件，不改源码 |

---

## 8. P0 验证清单（半天内可完成）

1. `omniroute launch --list` 确认 `deepseek` 在 core 列表；`omniroute launch deepseek --dry-run` 检查注入内容。
2. `omniroute launch deepseek` 启动，选 `auto:harness-coding`，完成一轮带工具调用的真实编码任务。
3. 制造一次额度耗尽或 429，观察 `X-OmniRoute-Fallback-Attempts` 与 `X-OmniRoute-Model`，确认上下文与工具调用状态未丢。
4. 分别用 `openai-completions` 与 `anthropic-messages` 两个 provider 各发一次带 reasoning 与 tools 的请求，校验 `compat` 开关是否够用。
5. 切到锁定模式跑一组固定 prompt 两次，对比 `X-OmniRoute-Model` 是否一致、输出是否稳定。

---

## 9. 数据来源

- `https://api.github.com/repos/deepseek-ai/deepseek-harness`、`https://api.github.com/repos/cheaper-inference/OmniRoute`（2026-12-30 23:29–23:40 GMT+8）
- `deepseek-ai/deepseek-harness@master`：README.md、README.zh.md、`docs/user/guide/providers.md`、`docs/deepseek-llm-api-wire-extensions.md`
- `cheaper-inference/OmniRoute@main`：README.md、`docs/guides/LAUNCH.md`、`docs/guides/CLI-LAUNCH-CONTRACTS.md`、`docs/reference/API_REFERENCE.md`、`docs/reference/OPENAI_COMPATIBILITY.md`、`docs/frameworks/EVALS.md`、`config/cli-tools-manifest.json`
