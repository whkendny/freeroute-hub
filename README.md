# README-FreeRouteHub

# FreeRoute Hub

![Status](assets/IMqTaM9vUTr9QUrm4mmIdt.svg)

> **让免费模型额度「用不完」：自动发现免费额度、按自定义顺序无缝接力、上下文尽量不丢，用一个 OpenAI 兼容接口同时喂给 WorkBuddy、飞书/豆包工作伙伴、开源 Agent、A2A 与 DeepSeek Harness。**

**仓库名**：`freeroute-hub` ｜ **产品展示名**：FreeRoute Hub ｜ **基座**：[cheaper-inference/OmniRoute](https://github.com/cheaper-inference/OmniRoute)（MIT）

> 当前状态：**已端到端打通**。Go 控制面（PR-01~10）通过单元/HTTP 集成测试与 `-race` 验证；真实 OmniRoute（Docker `latest-web`）+ **WorkBuddy v5.13.2** 与 **DeepSeek Harness v0.4.0-rc.2** 双客户端均经流式对话实测成功，见下方「实测验证」。上方徽章为静态说明徽章，不代表 CI 状态。

> ⚠️ **实验性质声明**：本项目为实验性质，依赖各平台免费模型额度。模型迭代速度快、免费额度随时可能调整或关闭，**效果不稳定**，不建议直接用于生产环境。如果需要稳定可靠的效果，建议使用付费 token（如 OpenAI / Anthropic / DeepSeek 官方 API）。

## 实测验证（双客户端端到端已打通）

### WorkBuddy（OpenAI 兼容 `/v1/responses`）

WorkBuddy 通过 OpenAI 兼容协议直连本网关，成功完成多轮对话与工具调用任务。

| 接入配置 | 运行状态 | 用量 |
| --- | --- | --- |
| ![WorkBuddy 模型配置](assets/screenshots/02-workbuddy-model-config.png) | ![Docker 容器运行](assets/screenshots/03-docker-containers-running.png) | ![OmniRoute 用量](assets/screenshots/04-omniroute-usage-dashboard.png) |
| Base URL `http://127.0.0.1:20329/v1`，模型 `workbuddy` | freeroute-hub / omniroute / redis 三容器健康 | 30 天累计 9.2M tokens，¥0.87 |

对话实测（WorkBuddy 处理 HR 知识库构建任务，推理 + 工具调用正常）：

![WorkBuddy 对话成功](assets/screenshots/01-workbuddy-chat-success.png)

### DeepSeek Harness（OpenAI 兼容 `/v1/chat/completions`）

DSH 经本网关路由，成功完成完整 agentic 任务（读文档 → 搭插件 → 安装启用 → UX 评审，用时 12 分 54 秒）。

| 模型配置 | 任务实测 |
| --- | --- |
| ![DSH 模型配置](assets/screenshots/05-dsh-model-config.png) | ![DSH 鼠标跟随插件任务](assets/screenshots/06-dsh-mouse-trail-task-success.png) |
| OmniRoute 提供商，模型列表含 `auto/best-coding` 等 | 成功创建 `@local/mouse-trail` 插件，`shell.overlay` 中 active |

> **实测踩坑记录**：
> 1. **cfp/* 6000 字符限制**：WorkBuddy/DSH 携带庞大 MCP 工具定义列表，Cloudflare Playground（`cfp/*`）对 prompt 有 6000 字符硬限制，直接 502。解法：combo 改用 `auto/*` 系列（经 OpenRouter 路由，无此限制）。
> 2. **auto/* 展开过宽**：`auto/best-free` 展开为 1056 个候选模型，大量 `cursor/*` 账号 404，试满 30 次后返回 503。解法：combo 收敛为已验证可用的具体模型 `kilocode/kilo-auto/free` → `kc/kilo-auto/free`。

---

## 为什么做

免费模型的问题从来不是「找不到」，而是三件事同时卡住真实使用：

| 痛点 | 现状 | FreeRoute Hub 的解法 |
| --- | --- | --- |
| 额度分散在各家，一会儿就触顶 | 每个平台单独注册、单独看余量、手动换 Key | Radar 免费实时目录 + 按序 combo，额度触顶前主动切换 |
| 切换时上下文断裂、工具调用格式飘 | 换模型后 Agent 重问已答问题、JSON 解析失败 | `context-relay` 上下文接力 + LKGP 粘性会话 + 压缩档位护栏 |
| 一个接口接不动这么多客户端 | WorkBuddy、飞书、编码 harness、A2A 各要一套配置 | 四协议统一出口 + 一平台一 Key 一 combo + 评测锁定模式 |

## 核心能力

| 能力 | 来源 | 说明 |
| --- | --- | --- |
| 免费模型发现 | 现成（OmniRoute Radar） | 签名实时目录免费开放，无需自建 Ed25519 签名目录 |
| 自定义调用顺序 | 现成 | 命名 combo + `priority` / `fill-first` / `headroom` / `expiry-first` 等策略，不再自建拖拽控制台 |
| 额度用完无缝切换 | 现成 + 调参 | **「无缝」= 首字节前无感切换**；首字节后上游失败无法 failover，属物理边界 |
| 上下文不丢 | 现成 + 实测 | `context-relay` 保序摘要 + 持久记忆 + 13 引擎压缩；客户端回传完整历史仍是主保障 |
| 多客户端统一接入 | 现成 + 薄层 | `/v1/chat/completions`、`/v1/responses`、`/v1/messages`、`/v1beta/models/{...}` 四协议 |
| 可见可控 | 轻薄层 | 切换解释卡片、亲和状态条、触顶预测、五端配置片段生成器、体检包 |
| 评测可复现 | 轻薄层 | 评测锁定模式：锁单模型、禁 failover、用 `X-OmniRoute-Model` 归因 |

## 30 秒架构

```mermaid
flowchart LR
  D[OmniRoute Radar<br/>免费模型目录] --> G[OmniRoute 网关<br/>顺序 combo · 主动切换<br/>context-relay · 压缩]
  G --> C[OpenAI / Anthropic / Gemini / Responses<br/>四协议统一出口]
  C --> W[WorkBuddy 主/辅模型]
  C --> F[飞书 aily · 豆包工作伙伴]
  C --> A[开源 Agent · MCP · A2A]
  C --> H[DeepSeek Harness 等编码 harness]
  F -.->|薄层| K[一平台一 Key 一 combo<br/>预算隔离 · 能力收敛]
  H -.->|薄层| L[评测锁定模式]
```

## 支持哪些客户端

| 客户端 | 支持度 | 关键约束 |
| --- | --- | --- |
| WorkBuddy | ✅ **实测通过** v5.13.2 | 经 `/v1/responses` 流式对话打通；主模型与底部「辅助任务模型」都要指向网关；工具负载需走 `auto/*` 而非 `cfp/*` |
| 开源 Agent | ✅ | 四协议直连，MCP Server 129 工具，39 个 CLI/agent 集成 |
| DeepSeek Harness (`dsh`) | ✅ **实测通过** v0.4.0-rc.2 | 经 `/v1/chat/completions` 完成完整 agentic 任务（搭插件 12m54s）；combo 收敛为 `kilocode/kilo-auto/free` |
| 飞书 aily 企业工作伙伴 | ⚠️ 条件支持 | 接入验证使用非流式请求；需推理 + 函数调用同时生效；要建能力收敛 combo |
| 豆包工作伙伴 | ⚠️ 待实测 | 接口地址能否填任意公网 URL 尚未确认；每人最多 10 个自定义模型 |
| A2A | ⚠️ 协议代差 | OmniRoute 为 A2A v0.3 Server 且默认关闭；与 v1.0 的 Agent Card 规范有差异，需垫片或叠加 agentgateway |

## 快速开始（P0 闭环）

1. 安装并启动 OmniRoute（以官方当前文档为准，命令参数以 `omniroute <group> --help` 为准）。
2. 运行 `omniroute setup` 完成引导，再用 `omniroute doctor` 做一键体检。
3. 建立场景化 combo（例如 `auto:workbuddy`），按「国内可直连优先 → 支持工具调用 → TTFT → 日额度」排定顺序。
4. WorkBuddy → 设置 → 模型 → 自定义（OpenAI 兼容）：Base URL 指向网关 `/v1`，模型 ID 填对应命名 combo；**同步切换底部「辅助任务模型」**。
5. 运行 P0 四项必测：制造 429 看是否提前切换、首字节中断看上下文承接、压缩档位看工具/JSON 格式漂移、双协议 compat 开关。

> 完整命令、环境变量与字段规格见 [《免费模型网关技术方案-OmniRoute版.md》](docs/免费模型网关技术方案-OmniRoute版.md) 与 [《PRD-FreeModelHub.md》](docs/PRD-FreeModelHub.md)。

---

## P0 可执行实现（Go 控制面）

本仓库已落地 Go 单二进制自研薄层（纯标准库、零外部依赖），承担配置/状态机/顺序路由/归因/体检/片段/对账/基线，不 fork 上游 OmniRoute。两种运行模式：

- `FR_MODE=sandbox`（默认）：内置确定性模拟上游，零 Key 跑通 PR-01~10 全部闭环与 P0 四项必测，适合本地验收与回归测试。
- `FR_MODE=omniroute`：接入真实 OmniRoute 实例（`/v1/models`、`/api/health`、`/v1/chat/completions`、余额接口），启动即校验 `FR_PROXY_KEY`、`FR_ADMIN_TOKEN`（NFR-07）。

```bash
make build          # 生成 bin/freeroute-hub
make test           # go test ./... -count=1（含 -race 验证）
make vet
make run            # 启动控制面 + /v1 四协议兼容网关 + 内嵌 Web UI
./bin/freeroute-hub doctor --output json   # EX-27 五项体检，含 P0 四项必测
./bin/freeroute-hub baseline               # PR-10 实测基线表
./bin/freeroute-hub snippet --client dsh --combo workbuddy
```

**接入真实 OmniRoute（已验证路径）**：

```bash
# 1. 以 omniroute 模式启动，指向本地 Docker OmniRoute 实例
FR_MODE=omniroute \
FR_BASE_URL=http://127.0.0.1:20128 \
FR_PROXY_KEY=<omniroute 代理 Key> \
FR_ADMIN_TOKEN=<omniroute manage scope Key> \
FR_ALLOW_UNVERIFIED_BALANCE=true \
FR_LISTEN_ADDR=127.0.0.1:20329 \
FR_AUTH_MODE=demo \
./bin/freeroute-hub serve

# 2. 初始化实例与目录（首次启动后执行）
curl -X POST -H "Authorization: Bearer $FR_PROXY_KEY" \
  http://127.0.0.1:20329/api/instances -d '{"id":"local-omni","baseUrl":"http://127.0.0.1:20128"}'
curl -X POST http://127.0.0.1:20329/api/instances/local-omni/probe
curl -X POST http://127.0.0.1:20329/api/catalog/sync

# 3. 建立 workbuddy combo（工具负载走 auto/*，规避 cfp/* 6000 字符限制）
curl -X POST -H "X-OmniRoute-Admin-Token: $FR_ADMIN_TOKEN" \
  -H "X-FreeRoute-Role: admin" -H "Content-Type: application/json" \
  http://127.0.0.1:20329/api/combos -d '{
    "name":"workbuddy","strategy":"priority","confirm":true,"instanceId":"local-omni",
    "targets":["auto/best-free","auto/best-coding","auto/best-fast"]
  }'
```

WorkBuddy 侧：设置 → 模型 → 自定义（OpenAI 兼容），Base URL 填 `http://127.0.0.1:20329/v1`，模型名称填 `workbuddy`。

**代码结构与扩展点**

| 目录 | 职责 | 扩展方式 |
| --- | --- | --- |
| `cmd/freeroute-hub` | CLI（`serve` / `doctor` / `baseline` / `snippet` / `probe`） | 新增子命令 |
| `internal/config` | 环境变量加载与启动即校验（缺凭据直接失败并指明键名） | 增加配置项与校验 |
| `internal/apix` | 统一 `{ok,data}` / `{ok,error.code,message}`、稳定错误码、500 不回堆栈 | 追加受控错误码 |
| `internal/domain` | 实体、状态机、R-01~R-10 业务规则、池去重、sessionKey 兜底 | 纯领域逻辑扩展 |
| `internal/store` | `Store` 接口 + 并发安全 `MemoryStore` | 替换为 SQLite/Postgres 实现（无需改 service） |
| `internal/provider` | `Adapter` 接口 + `OmniRouteAdapter` / `SandboxAdapter` | 新增厂商/网关适配器 |
| `internal/router` | 有序 combo、余量预警降权、首字节前 failover、context-relay 交接、实际应答归因 | 策略/评分扩展 |
| `internal/service` | PR-01~10 用例编排、权限、体检、片段、对账、基线、审计与告警 | 按 PR 编号新增服务 |
| `internal/httpapi` | 控制面 `/api/*` + `/v1/*` + `embed` Web UI（对齐 7 界面原型） | 新增路由与静态资源 |

**PR-01~10 实现映射**

| PR | 实现入口 | 关键验收 |
| --- | --- | --- |
| PR-01 | `POST /api/instances`、`POST /api/instances/{id}/probe` | 代理/管理双状态独立展示、8s 超时、版本锁定、未双通阻断写 |
| PR-02 | `POST /api/catalog/sync`、`POST /api/endpoints` | `tos: avoid` 与海外端点过滤、去重、余额对账后才入链 |
| PR-03 | `POST /api/combos`、`POST /api/combos/{name}/rollback`、`POST /api/combos/{name}/freeze` | 能力/上下文/ToS/隔离校验、ConfigSnapshot、幂等键、版本冲突、冻结禁改 |
| PR-04 | `POST /v1/chat/completions`（及 `/v1/responses`、`/v1/messages`） | 首字节前 429/5xx 切换、余量预警降权、交接摘要截断计数、`stream_error` 如实记录 |
| PR-05 | `POST /api/onboarding/workbuddy-check` | 主/辅模型双指向，缺辅助模型判「待修复」 |
| PR-06 | `POST /api/doctor/run`、`freeroute-hub doctor --output json` | 5 项红黄绿检查 + 修复命令 + 0 扣费红线 |
| PR-07 | `POST /api/snippets/generate` | dsh 四项 compat + `reasoningEfforts`、默认脱敏、Viewer 禁明文 |
| PR-08 | `GET /api/usage`、`GET /api/traces` | 按 `X-OmniRoute-Model` 归因、多跳只计 1 次、池去重 |
| PR-09 | `POST /api/reconcile`、`POST /api/isolations/{id}/restore` | 扣费即自动隔离+告警，恢复仅 Admin 且需重过对账 |
| PR-10 | `GET /api/baseline`、`freeroute-hub baseline` | 样本不足与未核 ToS 显式标注「待验证」 |

**已验证与未验证边界（诚实口径）**：
- ✅ **已实测**：`go test ./...`、`go test -race ./...`、`go vet ./...`；真实 OmniRoute（Docker `latest-web`）+ **WorkBuddy v5.13.2** 经 `/v1/responses` 流式对话打通 + **DeepSeek Harness v0.4.0-rc.2** 经 `/v1/chat/completions` 完成完整 agentic 任务（见上方截图）；网关 `/v1/chat/completions` 与 `/v1/responses` 双协议均验证通过；cfp/* 6000 字符 prompt 限制与 auto/* 展开过宽两个坑已定位并修复。
- ⚠️ **仍待实测**：国内厂商免费额度逐家可用性与 ToS、WorkBuddy `x-session-id` 透传、dsh `x-deepseek-harness-session-id` 映射、飞书/豆包接入、A2A v1.0 垫片。不因本地模拟通过而宣称真实环境通过。

## 文档导航与命名对齐

本仓库沿用此前已评审的产品资料；**历史文档中的 **`FreeModelHub`** 是原产品代号，保持不变以保证版本可追溯**，统一对应关系如下：

所有需求与方案文档统一存放在 `docs/` 目录，交互原型存放在 `prototype/` 目录。

| 产品资料（原文件名） | 现行定位 | 与 `freeroute-hub` 的关系 |
| --- | --- | --- |
| [整体需求与方案总览.md](docs/整体需求与方案总览.md) | 总纲 v3.0，唯一执行口径 | 需求编号、决策 Log `D-01~D-10` 与本仓库一致 |
| [产品方案-FreeModelHub-AI产品方案.md](docs/产品方案-FreeModelHub-AI产品方案.md) | Detailed Blueprint v1.0 | 产品名对齐为 **FreeRoute Hub** |
| [PRD-FreeModelHub.md](docs/PRD-FreeModelHub.md) | Implementation-ready PRD v1.0 | `PR-01~24` 逐条规格与验收标准 |
| [产品需求优先级与组合决策.md](docs/产品需求优先级与组合决策.md) | `PR-01~32` 需求池与 MoSCoW/RICE | P0/P1/P2/P3 排期依据 |
| [prototype/FreeModelHub-交互原型.html](prototype/FreeModelHub-交互原型.html) | 7 界面单文件交互原型 | 评审交互与状态用 |
| [免费模型网关技术方案-OmniRoute版.md](docs/免费模型网关技术方案-OmniRoute版.md) | 现行执行细则 | OmniRoute 基座与实测清单 |
| [需求全景与体验增强清单.md](docs/需求全景与体验增强清单.md) / [使用体验优化与扩展清单.md](docs/使用体验优化与扩展清单.md) | 需求基线与体验 backlog | `FR-xx` / `NFR-xx` / `EX-xx` 编号体系 |
| [选型复核与方案修订建议.md](docs/选型复核与方案修订建议.md) / [多客户端与A2A接入能力评估.md](docs/多客户端与A2A接入能力评估.md) / [Harness生态接入与兼容方案.md](docs/Harness生态接入与兼容方案.md) | 专题评估 | 换基座、多客户端、Harness 决策依据 |
| [免费模型网关与多实例控制台方案.md](docs/免费模型网关与多实例控制台方案.md) | 📌 历史基线 / 原理参考 | 鉴权、归因、安全边界仍适用；`$19/年目录`、自建 Tauri 控制台已非执行口径 |

## 合规边界与待实测项

- ⚠️ **实验性质**：本项目为实验性质，依赖各平台免费模型额度。模型迭代快、额度随时可能调整或关闭，**效果不稳定**，不建议直接用于生产。需要稳定效果时建议使用付费 token（OpenAI / Anthropic / DeepSeek 官方 API）。
- 免费层无 SLA，头部模型日额度耗尽后整体能力会降级；各上游免费层 ToS 仍需逐家核对，项目内 `tos: avoid` 渠道不得纳入路由链。
- 「无缝」仅指首字节前无感切换；长任务仍依赖客户端回传完整对话历史，`context-relay` 摘要是兜底而非完整记忆。
- 无合规跨境网络时，稳定可跑的主要是国内可直连厂商 + 本地 Ollama 兜底；海外实例需独立分区部署。
- **待实测回写**：`context-relay` 首字节后中断表现、WorkBuddy 是否透传稳定 `x-session-id`、豆包是否允许自定义公网 URL、OmniRoute 是否识别 `x-deepseek-harness-session-id` 为 sessionKey。

## 许可证

MIT（与基座 OmniRoute 一致）。本仓库为方案与薄层配置集合，上游网关的协议与条款以各自 LICENSE 为准。
