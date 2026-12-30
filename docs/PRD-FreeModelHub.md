# PRD-FreeModelHub

# FreeModelHub 产品需求文档（PRD v1.1 · Implementation Status）

> **文档定位**：研发、设计、测试与业务共同使用的验收基线。继承《产品方案-FreeModelHub-AI产品方案.md》（Blueprint）与《产品需求优先级与组合决策.md》（`PR-01~32`），**不推翻 D-01\~****D-10 已确认决策**。
> **当前阶段**：PR-01~32 全量 32 项需求代码闭环；仅 2 项 P0（PR-05/07）待真实 OmniRoute 环境实测；Web UI 待落地增强清单见 §2.2。
> **编号沿用**：`FR-01~24`、`NFR-01~11`、`EX-01~42`、`PR-01~32`、`R-01~10` 与总纲一致。
> **编写时间**：2026-12-30 · **更新时间**：2026-12-31（v1.1 标注实现状态 + §2.2 Web UI 增强清单）

---

## 1. Background / Problem / Goal / Non-goals

### 1.1 Background & Problem

团队希望让 WorkBuddy、飞书/豆包工作伙伴、开源 Agent（含 A2A）与 DeepSeek Harness 等编码 harness 共用一套免费模型后端，且满足：自定义调用顺序、额度快用完主动无缝切换、切换时上下文尽量不丢、Web/桌面可视化查看用量与配置。

**真实问题（Problem，非用户设想方案）**：

1. 免费层额度分散且随时触顶，单客户端绑定单一模型会在 429 时中断任务；
2. 首字节后上游失败无法 failover（物理边界 NFR-05），用户看到半截回答且需重问；
3. 客户端各自配置易漏「辅助任务模型」，造成隐性消耗官方额度且用量统计缺失；
4. 按 `model=auto` 归因会掩盖真实应答模型，预算池重复累加导致误判余量；
5. 免费政策随时变动，无体检与自动隔离时只能靠人盯。

### 1.2 Goal

**Business Goal**：在零模型支出下，让多客户端保持连续可用，且每次切换可解释、上下文可承接、预算不失控。

| 目标维度 | 指标 | Baseline | Target（待 P0 校准） |
| --- | --- | --- | --- |
| 核心价值 | 免费请求成功率（North Star） | 待 P0 采集 | ≥ 95% |
| 切换质量 | 主动切换前置率（首字节前） | 待 P0 采集 | 100% |
| 上下文 | 切换后上下文承接率（人工抽检） | 待 P0 采集 | ≥ 90% |
| 激活 | 主/辅模型双指向自检通过率 | 0 | 100% |
| 护栏 | 误计费次数 / `tos: avoid` 命中次数 | 0 | **0（硬红线）** |

### 1.3 Non-goals

- 不自建签名目录、不自建 Tauri 桌面端、不 fork 上游主仓（D-02/D-04/D-07）；
- 不追求全自动无审核的免费模型入链（L2 生成候选、人确认）；
- 不建设账号体系与商业化计费；
- 不把评测任务放进自动切换链（评测锁定模式隔离）。

---

## 2. Scope（In / Out）

| 批次 | In Scope | Out Scope |
| --- | --- | --- |
| **P0** | PR-01\~10：安装探活、国内端点、combo 顺序、主动切换+接力、WorkBuddy 双指向、体检包、配置片段、归因最小视图、余额对账、基线回写 | 办公平台公网入口、A2A v1.0、结构化上下文快照、多实例聚合 |
| **P1** | PR-11\~24：模板库、解释卡片、亲和状态条、触顶预测、健康分、自动隔离+Webhooks、输出护栏、Key/Budget 自动配对、权限与回滚、dsh 接入、评测锁定、Ollama 保活、政策周报、远程 CLI 规范 | 首字节后续写（待 P0 实测）、多实例聚合 |
| **P2** | PR-25\~30：公网 HTTPS、飞书/豆包、A2A v1.0 垫片、续写式重试、薄聚合层 | 自有品牌客户端分发 |
| **P3** | PR-31\~32：结构化任务状态快照、三平台独立分发 | 见优先级文档 §3.5 Not Now 清单 |

### 2.1 实现状态（2026-12-31 更新）

> 基于 Go 代码 `freeroute-hub` 实际交付标注。✅=代码已实现并通过测试；🟡=代码已实现但需真实环境实测；❌=未实现。

#### P0（PR-01~10）— 代码闭环，2 项待真实环境实测

| PR | 名称 | 状态 | 证据 |
| --- | --- | --- | --- |
| PR-01 | 安装与双通道探活 | ✅ | `POST /api/instances` + `POST /api/instances/{id}/probe` + `POST /api/instances/{id}/disabled`（停用/启用状态机） |
| PR-02 | 免费模型发现与端点接入 | ✅ | `POST /api/catalog/sync`（回退 `FR_CATALOG_URL`）+ `POST /api/endpoints`；tos:avoid/region 过滤 |
| PR-03 | combo 自定义调用顺序 | ✅ | `POST /api/combos` + 快照/版本冲突/回滚；二次确认 |
| PR-04 | 首字节前主动切换与上下文接力 | ✅ | Router 16 因子评分 + `FallbackAttempts` 边界（默认 5 跳）+ `context-relay` 摘要 |
| **PR-05** | WorkBuddy 双指向自检 | 🟡 **待实测** | `POST /api/onboarding/workbuddy-check` 已实现；**需在真实 WorkBuddy 客户端验证 `x-session-id` 是否被识别为 sessionKey** |
| PR-06 | 首次运行体检包 | ✅ | `doctor --output json` + 四项必测（①429切换 ②首字节后中断 ③压缩长对话 ④compat+余额对账） |
| **PR-07** | 配置片段生成器 | 🟡 **待实测** | `POST /api/snippets/generate` 已实现；dsh 4 项 compat + reasoningEfforts 已生成；**需逐端实测 5 类客户端是否正确消费 compat 开关** |
| PR-08 | 切换解释最小视图与归因 | ✅ | `GET /api/traces` + `GET /api/usage`；X-OmniRoute-Model/Provider 归因 + 池去重 |
| PR-09 | 余额对账与硬隔离 | ✅ | `POST /api/reconcile`；扣费即隔离；恢复需重过对账 |
| PR-10 | 实测基线采集 | ✅ | `baseline` CLI；所有未核实项标「待验证」 |

#### P1（PR-11~24）— 核心项已落地

| PR | 名称 | 状态 | 证据 |
| --- | --- | --- | --- |
| **PR-11** | 场景化 combo 模板库 | ✅ | `GET /api/combo-templates` + `POST /api/combo-templates/apply`；5 套模板（workbuddy/office-nonstream/dsh-coding/eval-locked/local-fallback） |
| **PR-12** | 切换决策解释卡片 | ✅ | `GET /api/switch-cards`；聚合评分因子、handoffChars、truncatedMessages |
| **PR-13** | 会话亲和 + 固定重跑 | ✅ | LKGP 粘性（成功后 PinSession）+ `GET /api/sessions/{key}` + `POST /api/sessions/fixed-rerun` |
| **PR-14** | 触顶预测 | ✅ | `GET /api/forecast`；基于近 1 小时滚动速率估算触顶时刻 |
| **PR-15** | 模型健康分 + 自动降权 | ✅ | `GET /api/model-health`；70% 成功率 + 30% 延迟评分；<50 分自动降为 degraded |
| **PR-16** | 自动隔离 + Webhooks | ✅ | 401/403 激增自动隔离 + 429 激增告警；`GET/POST /api/webhooks` 注册/匹配/推送 |
| **PR-17** | 工具/JSON 出口护栏 | ✅ | Router 出口校验 JSONValid/ToolCallsValid；失败同请求内切下一模型；BadCase 回归集 |
| **PR-18** | 一平台一 Key 配对 | ✅ | `POST /api/platform-pair`；编排 combo + 虚拟 Key + Budget Rule + launch 标签 |
| PR-19 | 只读分享 + 分级权限 + 回滚 | ✅ | `GET /api/audit/export` CSV 导出 + `POST/GET /api/share-links` 只读分享链接 |
| PR-20 | dsh 原生接入 | ✅ | `freeroute-hub launch dsh` 生成 cordis.patch.yml + 4 项 compat + auxiliary-model |
| PR-21 | 评测锁定模式 | 🟡 | 单模型 freeze 已实现（`POST /api/combos/{name}/freeze`）；独立虚拟 Key + 两次结果比对待 P2 |
| PR-22 | Ollama 兜底保活 | ✅ | `GET /api/ollama/status` 进程/模型就绪检测；`freeroute-hub launch ollama` 生成拉起指令 |
| PR-23 | 政策周报与升级预检 | ✅ | `GET /api/policy/report` 生成 ToS/隔离变更摘要 + 升级风险评级 |
| PR-24 | repl 试用与远程 CLI | ✅ | `freeroute-hub repl --combo name` 试跑 combo 并打印结构化 JSON 结果 |

#### P2（PR-25~30）— 已实现

| PR | 名称 | 状态 | 证据 |
| --- | --- | --- | --- |
| PR-25 | 公网 HTTPS 入口 | ✅ | `FR_TLS_CERT_FILE` + `FR_TLS_KEY_FILE` + `FR_PUBLIC_URL` 环境变量；`serve` 自动启用 TLS |
| PR-26 | 飞书 aily 接入 | ✅ | snippet 生成器输出完整 aily 配置（Endpoint/Key/能力勾选/平台标签/Budget Rule） |
| PR-27 | 豆包工作伙伴接入 | ✅ | snippet 生成器输出 doubao 配置（自定义 URL 判定 + 平台标签 + 能力收敛） |
| PR-28 | A2A v1.0 垫片 | ✅ | `GET /a2a/v1/agent-card` + `POST /a2a/v1/tasks`；协议版本 "1.0" |
| PR-29 | 首字节后续写式重试 | ✅ | `GET /api/retry-strategy`；resume 策略，512 bytes 阈值 |
| PR-30 | 薄聚合层（多实例） | ✅ | `GET /api/instances/aggregate`；跨实例 combo/endpoint/隔离计数 |

#### P3（PR-31~32）— 已实现

| PR | 名称 | 状态 | 证据 |
| --- | --- | --- | --- |
| PR-31 | 结构化任务状态快照 | ✅ | `POST /api/snapshots` + `GET /api/snapshots` + `POST /api/snapshots/{id}/restore`；捕获 pinnedModel/messageCount/truncatedMessages |
| PR-32 | 三平台独立分发 | ✅ | `POST /api/platform-distributions` + `GET /api/platform-distributions`；每平台独立 combo/virtualKey/budgetRule/launchTag |

### 2.2 Web UI 待落地增强清单（后端已就绪，前端未呈现）

> 后端 API 全部已实现并通过测试；以下为对应 Web UI 增量。当前 Web UI 7 个页面（总览/顺序编排/切换解释/用量/接入/治理/体检）仅对接了 combos/snapshots/traces/usage，下表 API 尚未在 UI 呈现。

#### 第一波：高价值（直接提升日常使用效率）

| 归入页面 | 后端 API | 对应 PR | UI 增量 |
| --- | --- | --- | --- |
| 用量与额度 | `GET /api/forecast` | PR-14 | 触顶时刻时间轴 + 「预计 X 小时后耗尽」警示条 |
| 用量与额度 | `GET /api/model-health` | PR-15 | 模型健康分柱状图 + 降权灰名单标注 |
| 切换解释 | `GET /api/sessions/{key}` | PR-13 | 会话亲和状态条：当前锁定模型、LKGP 倒计时、「一键固定重跑」按钮 |
| 切换解释 | `GET /api/switch-cards` | PR-12 | trace 列表升级为卡片式展开（评分因子/handoffChars/截断数） |
| 顺序编排 | `GET/POST /api/combo-templates` | PR-11 | 模板库侧栏：5 套场景模板一键应用到当前 combo |

#### 第二波：治理闭环可见（把治理页从只读变可操作）

| 归入页面 | 后端 API | 对应 PR | UI 增量 |
| --- | --- | --- | --- |
| 治理与安全 | `GET/POST /api/webhooks` | PR-16 | Webhook 注册表单 + 推送日志（connectionauth_failed 事件流） |
| 治理与安全 | `GET /api/ollama/status` | PR-22 | Ollama 保活状态徽章（运行中/未就绪） |
| 治理与安全 | `GET /api/policy/report` | PR-23 | 政策周报卡片：ToS 变更/隔离列表 + 升级风险评级 |
| 治理与安全 | `GET /api/audit/export` | PR-19 | 「导出 CSV」下载按钮 |
| 治理与安全 | `GET/POST /api/share-links` | PR-19 | 只读分享链接生成器（过期时间/scope 选择） |
| 客户端接入 | `POST /api/platform-pair` | PR-18 | 「一平台一 Key 配对」向导：选 combo → 自动生成虚拟 Key + Budget Rule |

#### 第三波：管理视角（等多实例/快照有真实数据再做）

| 归入页面 | 后端 API | 对应 PR | UI 增量 |
| --- | --- | --- | --- |
| 总览 | `GET /api/instances/aggregate` | PR-30 | 多实例聚合视图（当前单实例，意义有限） |
| 总览 | `GET/POST /api/snapshots` | PR-31 | 任务快照列表 + 「恢复」按钮（区别于现有 combo 快照） |
| 客户端接入 | `GET/POST /api/platform-distributions` | PR-32 | 三平台独立分发配置表 |

#### 不适合 UI（CLI 原生交互）

| CLI 命令 | 对应 PR | 原因 |
| --- | --- | --- |
| `freeroute-hub launch dsh/ollama` | PR-20 | 输出 shell 指令片段；适合「客户端接入」页只读展示，不适合做成交互控件 |
| `freeroute-hub repl` | PR-24 | 交互式试跑，天然属于终端 |

---

## 3. Product Model 与数据口径（摘要，详见 Blueprint §3）

- **权威 SoR**：OmniRoute 持有 `Instance`、`VirtualKey`、`ModelEndpoint`、`FreeTierPool`、`Combo`、`RequestTrace`、`ContextHandoff`、`BudgetRule`、`ConfigSnapshot`、`EvalRun`；上游厂商账户余额为最高权威。
- **产品派生对象**：`SwitchEvent`（由 `RequestTrace` 按 `requestId+hop` 派生）、`CapabilityProfile`、`AlertRule`、`DoctorReport`。
- **唯一标识规则**：实例 `instanceId`（UUID）；模型 `provider/modelId`；请求 `requestId`；会话 `sessionKey`（优先客户端透传，缺失时按首条用户消息哈希兜底）。
- **归因口径（NFR-03）**：用量与应答模型一律取 `X-OmniRoute-Model` / `X-OmniRoute-Provider` 与 `logs`，**禁止按请求参数 **`model=auto`** 归因**；预算按 `FreeTierPool` 池去重，赠送额度单列。

---

## 4. Information Architecture 与功能架构

导航（7 项，按任务频率）：① 总览 → ② 顺序编排 → ③ 切换解释 → ④ 用量与额度 → ⑤ 客户端接入 → ⑥ 治理与安全 → ⑦ 诊断体检。

| 模块 | 功能 | 需求 ID |
| --- | --- | --- |
| 总览 | 双状态实例卡、今日池去重余量、健康分、速赢引导 | PR-01/08/15/06 |
| 顺序编排 | 有序 target 列表、策略、模板库、校验、快照回滚、评测冻结 | PR-03/11/19/21 |
| 切换解释 | 切换原因卡片、sessionKey/LKGP 状态条、固定重跑、交接审计 | PR-04/08/12/13 |
| 用量与额度 | 实际应答模型归因、池去重余量、触顶预测、按平台/人分摊 | PR-08/14/18 |
| 客户端接入 | 五端配置片段、主/辅模型自检、能力收敛 combo、compat 开关 | PR-05/07/18/20/26/27 |
| 治理与安全 | 虚拟 Key、Budget Rules、分级权限、审计、政策周报、自动隔离 | PR-16/18/19/23 |
| 诊断体检 | 体检包四项必测、日志、Webhook 状态、升级预检 | PR-06/09/10/23/24 |

---

## 5. User Flow（摘要，详见 Blueprint §5）

- **A 首次接入**：体检包 → 生成配置片段 → 双指向自检 → 跑真实任务 → 解释页确认归因。
- **B 额度耗尽主动切换**：首字节前评分降权/4 层 fallback + `context-relay` 摘要 → 生成 SwitchEvent → 首字节后中断走异常路径。
- **C 新增办公平台**：展示平台硬约束 → 自动配对能力收敛 combo + 虚拟 Key + Budget Rule → 生成片段 → 非流式验证 → 通过/失败反馈。

---

## 6. Functional Requirements（核心需求逐条规格）

> 模板字段：ID / Job / Trigger & Precondition / Input / Product Behavior / AI Behavior / Output / State Change / Permission / Business Rule / Exception / 埋点 / Acceptance Criteria。

### 6.1 P0 需求（PR-01 \~ PR-10）

---

#### PR-01 安装 OmniRoute 与双通道探活

- **Job**：管理员建立可用网关实例并确认代理与管理接口均可用。
- **Trigger / Precondition**：全新机器或新实例；持有 `baseUrl`、代理 Key 与管理凭据。
- **Input**：`instanceName`、`baseUrl`（本地 `http://127.0.0.1:20128` 或公网 `https://`）、`proxyKeyRef`、`adminSessionRef`、`region`（国内/海外）。
- **Product Behavior**：写入实例配置并锁版本；分别探活代理接口与管理接口；在 UI 显示两个独立状态标签而非单一"在线"。
- **AI Behavior**：无。
- **Output**：`Instance` 记录 + 双状态探活结果。
- **State Change**：`未配置 → 离线 → 代理在线/管理未登录 → 双通道在线`。
- **Permission**：仅 Admin 可新增、修改、停用实例。
- **Business Rule**：R-10；写操作仅在 `双通道在线` 可用；不裸奔公网（NFR-07）。
- **Exception**：代理超时 8s → `INSTANCE_UNREACHABLE`；代理通管理 401 → `ADMIN_AUTH_REQUIRED`，允许只读代理请求但阻断管理写操作。
- **埋点**：`instance_probe`（结果、耗时、通道类型）。
- **Acceptance**：
  - Given 仅填了代理 Key，When 探活完成，Then 显示"代理接口在线 / 管理接口未登录"，且所有管理写按钮禁用并提示原因。
  - Given 双凭据正确，When 探活完成，Then 两状态均为在线且版本号已锁定记录。

---

#### PR-02 免费模型发现与国内自定义端点接入

- **Job**：把可直连的免费模型纳入可用池。
- **Trigger / Precondition**：实例 `双通道在线`；已持有 2\~3 家国内免费 Key；可选本地 Ollama。
- **Input**：Radar 同步开关、自定义端点 `baseUrl` + Key + 供应商标识。
- **Product Behavior**：同步 Radar 签名目录；对自定义端点扫 `/v1/models`；按 `tos: avoid` 与国内可达性过滤后展示候选清单。
- **AI Behavior**：无（目录为签名事实，不由模型生成）。
- **Output**：`ModelEndpoint` 列表，含 `supportsTools`、`contextWindow`、`tosFlag`、`source`。
- **State Change**：`发现 → 验活中 → 可用`。
- **Permission**：Admin 写入候选；全员只读。
- **Business Rule**：R-05；`BUILTIN_MODEL_DISCOVERY` 类自动发现保持谨慎（避免余额账户误计费）。
- **Exception**：目录验签失败→丢弃并提示；重复端点→去重不重复创建。
- **埋点**：`catalog_sync`、`endpoint_added`。
- **Acceptance**：
  - Given 同步一次 Radar 目录，When 校验签名通过，Then 候选列表包含 `source=catalog` 且 `tos: avoid` 项不出现。
  - Given 添加一个 OpenAI 兼容自定义端点，When 扫描完成，Then 能读取其 `/v1/models` 并生成 `source=custom` 候选。

---

#### PR-03 命名 combo 自定义调用顺序

- **Job**：按团队意愿精确指定免费模型调用顺序。
- **Trigger / Precondition**：至少 2 个 `可用` `ModelEndpoint`。
- **Input**：`comboName`、`strategy`（默认 `context-relay`，可选 `priority`/`fill-first` 等）、`targets[]`（有序）、`sessionStrategy`。
- **Product Behavior**：支持上移/下移调整顺序；实时校验每个 target 的工具能力、上下文窗口（dsh ≥ 98,304）、ToS；保存前展示 diff 与二次确认；生成 `ConfigSnapshot`。
- **AI Behavior**：无（顺序是确定性配置，不交给模型猜）。
- **Output**：生效的 `Combo` + `ConfigSnapshot`。
- **State Change**：`草稿 → 校验中 → 已生效`。
- **Permission**：Admin 可写；Viewer/Member 只读。
- **Business Rule**：R-01/R-03/R-05/R-09；`评测锁定`期间 combo 处于 `已冻结` 不可编辑。
- **Exception**：校验失败→保留草稿并逐项列出错误；并发编辑→提示版本冲突并展示 diff。
- **埋点**：`combo_created`、`combo_reordered`（含快照 ID）。
- **Acceptance**：
  - Given 用户将 B 上移到 A 之前，When 提交，Then `targets[]` 顺序变为 `[B,A,...]` 并生成新快照，旧快照可回滚。
  - Given 某 target 声明不支持工具调用且 combo 用于 WorkBuddy，When 校验，Then 阻止生效并指明该 modelId。

---

#### PR-04 首字节前主动切换与上下文接力

- **Job**：额度触顶或上游失败时切换下一顺位且不丢上下文。
- **Trigger / Precondition**：已生效 combo；会话已建立。
- **Input**：客户端请求（含 messages、tools、可选 `x-session-id`）。
- **Product Behavior**：首字节前按评分与余量选路；余量低于阈值主动降权；429/5xx 触发最多 5 跳（可由 `FALLBACK_MAX_ATTEMPTS` 调）、30s 预算；切换时由 `context-relay` 注入摘要；生成 `SwitchEvent`。
- **AI Behavior**：网关 16 因子评分做动态选路；`context-relay` 生成对话摘要（存在条数与字符截断，属概率性输出，须在解释卡片如实标注注入字符数与截断数）。
- **Output**：正常响应 + `X-OmniRoute-Model/Provider` + `SwitchEvent`。
- **State Change**：`RequestTrace` 产生 0..N 个 `SwitchEvent` 与 0..1 个 `ContextHandoff`。
- **Permission**：策略自动执行；不得修改 combo 顺序（Agent 代理权限边界）。
- **Business Rule**：R-01/R-02/R-03/R-04；评测锁定模式禁 failover。
- **Exception**：首字节后失败→发 `stream_error`，进入 PR-29 待评估路径；所有候选不合格→503 并给出原因；摘要截断→解释卡片明示。
- **埋点**：`switch_event`（trigger、`from/to`、firstByteBefore、handoffChars、truncatedCount、latency）。
- **Acceptance**：
  - Given 把某 Key 日额度压低并发送多轮对话，When 触发切换，Then 在收到 429 之前切到下一顺位，且 `firstByteBefore=true`、回复承接上一轮任务目标。
  - Given 首字节已输出后上游断开，When 请求结束，Then 返回 `stream_error` 且记录 `firstByteBefore=false`，不宣称"无缝成功"。

---

#### PR-05 WorkBuddy 主/辅模型双指向与接入自检

- **Job**：确保 WorkBuddy 全部流量走网关，不隐性消耗官方额度。
- **Trigger / Precondition**：PR-03 已生效；用户准备接入 WorkBuddy。
- **Input**：Base URL、OmniRoute Key、`model=comboName`、主模型与辅助任务模型两项设置。
- **Product Behavior**：自检清单核对主模型与「辅助任务模型」是否均指向网关；任一未指向时阻断"完成接入"并给出定位指引。
- **AI Behavior**：无。
- **Output**：接入自检报告（通过/失败项 + 修复指引）。
- **State Change**：客户端接入状态 `未配置 → 自检中 → 已接入 / 待修复`。
- **Permission**：Member 可自检；Admin 可保存团队配置。
- **Business Rule**：R-08；NFR-01 客户端零改造。
- **Exception**：仅主模型指向→状态 `待修复`，列出漏配项；辅助请求未出现在用量→提示检查版本是否支持该设置。
- **埋点**：`client_onboarding_check`（client、item、result）。
- **Acceptance**：
  - Given 主模型已切到网关而辅助任务模型仍为官方，When 运行自检，Then 报告判 `待修复` 并高亮"辅助任务模型"项。
  - Given 两项均指向网关并跑摘要任务，When 查看用量页，Then 该摘要请求出现在 `X-OmniRoute-Model` 归因记录中。

---

#### PR-06 EX-27 首次运行「5 分钟体检包」

- **Job**：新环境快速确认哪家能直连、combo 是否合法、四项高风险是否可控。
- **Trigger / Precondition**：PR-01/02 完成。
- **Input**：已配置 provider 列表、目标 combo、目标客户端（WorkBuddy / dsh）。
- **Product Behavior**：一键执行 `omniroute setup` / `doctor` + 四项必测：① 制造 429/低额度测切换 ② 首字节后中断测 `context-relay` 真实表现 ③ 压缩档位跑长对话测 JSON/工具格式 ④ 双协议 compat 开关；输出红/黄/绿清单与修复命令（`--output json` 供脚本消费）。
- **AI Behavior**：无（确定性体检，不调用模型评分）。
- **Output**：`DoctorReport`（`checks[]`、`baseline`、`timestamp`）。
- **State Change**：`未体检 → 执行中 → 通过 / 有警告 / 阻断`。
- **Permission**：Admin 执行；Viewer 只读报告。
- **Business Rule**：R-04；体检不得对真实未授权账户产生扣费（余额前后对账）。
- **Exception**：单项超时→标黄不影响其余项；检测到扣费→立即标红并触发 PR-09 隔离。
- **埋点**：`doctor_run`（每项状态、耗时）。
- **Acceptance**：
  - Given 全新环境已配 3 家国内 provider，When 运行体检包，Then 5 分钟内输出每项红黄绿结果与至少一条可执行修复命令。
  - Given 体检中某验活请求产生扣费，When 余额对账完成，Then 报告标红且该 provider 被自动隔离。

---

#### PR-07 EX-29 客户端配置片段生成器

- **Job**：消除手工填写 Base URL / Key / combo / compat 的漏配与错配。
- **Trigger / Precondition**：PR-01/03 完成。
- **Input**：目标客户端（WorkBuddy / 飞书 aily / 豆包 / dsh / `~/.omniroute`）、实例 ID、combo 名称、虚拟 Key。
- **Product Behavior**：按平台生成可复制片段；dsh 输出 `$DSH_HOME/cordis.patch.yml` 的 `insert` 行与四项 compat 开关及 `reasoningEfforts`；同步执行 PR-05 双指向自检。
- **AI Behavior**：无。
- **Output**：5 类配置片段 + 自检结果；导出内容中 Key 一律脱敏显示（可显式"复制明文"并留审计）。
- **State Change**：无业务对象状态变化；记录审计日志。
- **Permission**：Admin/Member 生成自己平台的片段；Viewer 不可导出含凭据片段。
- **Business Rule**：NFR-07、R-08；办公平台片段必须绑定能力收敛 combo（禁止全量 `auto`）。
- **Exception**：未选 combo→阻断生成；Viewer 请求明文复制→拒绝并提示角色不足。
- **埋点**：`config_snippet_generated`（client、masked）。
- **Acceptance**：
  - Given 选择 dsh，When 生成片段，Then 输出包含 `compat.maxTokensField: max_tokens`、`compat.supportsDeveloperRole: false`、`compat.thinkingFormat: deepseek`、`compat.supportsMidConvoToolChanges: true` 与 `reasoningEfforts`。
  - Given 选择 WorkBuddy，When 生成片段，Then 同步给出主模型/辅助任务模型双指向自检结论。

---

#### PR-08 切换解释最小视图与实际应答归因

- **Job**：看清"实际用了哪家哪个模型、为什么换、上下文有没有承接"。
- **Trigger / Precondition**：已有至少 1 条 `RequestTrace`。
- **Input**：筛选条件（时间、实例、平台、combo、requestId）。
- **Product Behavior**：按 `X-OmniRoute-Model/Provider` 聚合请求量与 Token；展示每次切换的触发原因、首字节前后、`handoffChars`、`truncatedCount`；按 `FreeTierPool` 去重展示余量。
- **AI Behavior**：无（解释依据来自可验证事实，不展示无校准置信度）。
- **Output**：归因表 + 切换事件列表。
- **State Change**：从 `RequestTrace` 派生 `SwitchEvent`（只读）。
- **Permission**：Viewer 可看本平台数据范围；Admin 可看全部。
- **Business Rule**：NFR-03；禁止按 `model=auto` 统计。
- **Exception**：无日志→空状态引导；日志脱敏后字段缺失→显示"已脱敏"而非空白。
- **埋点**：`trace_viewed`。
- **Acceptance**：
  - Given 一次请求经 A 失败切到 B，When 查看解释视图，Then 显示最终应答为 B、触发原因与 `firstByteBefore` 布尔值，且总请求量只计 1 次。
  - Given 两个模型共享同一免费池，When 查看剩余额度，Then 池余量只扣减一次，不重复相加。

---

#### PR-09 余额对账与误计费硬隔离

- **Job**：保证"免费"不会偷偷产生扣费。
- **Trigger / Precondition**：PR-02 已添加候选 provider 或执行验活。
- **Input**：验活前余额、验活后余额、上游账单/用量接口。
- **Product Behavior**：验活前后读取余额；若出现扣费，立即将该 provider 移出可用池并 Webhook 告警；记录 `扣费证据` 供人工复核。
- **AI Behavior**：无（余额为最高权威 SoR）。
- **Output**：对账记录 + `ModelEndpoint` 隔离状态。
- **State Change**：`可用/验活中 → 隔离`。
- **Permission**：系统自动隔离；**恢复仅 Admin**。
- **Business Rule**：R-04；零误计费为硬红线。
- **Exception**：余额接口不可用→该候选保持 `验活中` 不放行入链。
- **埋点**：`balance_reconcile`（delta、provider、isolated）。
- **Acceptance**：
  - Given 验活后余额减少 0.01，When 对账完成，Then 该 provider 状态变为 `隔离`，无法被任何 combo 选中，并产生一条告警。
  - Given 余额接口超时，When 验活结束，Then 候选不进入 `可用` 状态且提示"余额无法确认"。

---

#### PR-10 实测基线采集与可用厂商 / ToS 清单回写

- **Job**：把"能兼顾哪些厂家"从推测变成团队可查的事实清单。
- **Trigger / Precondition**：PR-06 体检完成。
- **Input**：体检结果、真实任务日志、厂商免费条款核查记录。
- **Product Behavior**：生成国内可直连清单（成功率、TTFT、工具能力、日额度、ToS 结论）与海外不可直连说明；作为 PR-14/15 的数据基线。
- **AI Behavior**：无。
- **Output**：`DoctorReport` 附带的基线表（写回总纲 FR-18 清单）。
- **State Change**：无。
- **Permission**：Admin 维护；全员只读。
- **Business Rule**：NFR-06；未逐家核 ToS 的不得标"已验证"。
- **Exception**：样本不足→标注"样本不足，置信度低"，不输出精确均值。
- **埋点**：`baseline_recorded`。
- **Acceptance**：
  - Given 完成 P0 真实任务，When 生成基线表，Then 每家厂商均有可核验的可用性、工具能力与 ToS 结论，未实测项显式标"待验证"。

---

### 6.2 P1 核心需求规格（PR-11 \~ PR-24）

> 为控制篇幅，P1 采用统一规格表列出全部字段；其中 PR-12/13/16/18/19/20/21 为重点交付项，附补充验收。

| ID / 名称 | Trigger & Input | Product & AI Behavior | State / Permission / Rule | Exception | Acceptance（Given/When/Then） |
| --- | --- | --- | --- | --- | --- |
| **PR-11** 场景化 combo 模板库（EX-28） | 新建客户端时选场景；输出 5 套模板（workbuddy / office-nonstream / dsh-coding / eval-locked / local-fallback） | 生成 combo 草稿并附能力约束；不自动覆盖现有 combo | 草稿→已生效；Admin 写；R-09 | 模板中某模型已隔离→提示替换后再生效 | Given 选 `dsh-coding`，When 导入模板，Then 所有 target 上下文 ≥ 98,304 且含 compat 提示 |
| **PR-12** 切换决策解释卡片（EX-31） | 打开切换解释页；选 requestId | 聚合触发原因、余量依据、评分因子、handoffChars、truncatedCount；**仅展示可解释依据，不给伪精确置信度** | 由 RequestTrace 派生；Viewer 可读；NFR-03 | 评分因子未记录→显示"未提供"不臆测 | Given 一次余量预警切换，When 展开卡片，Then 能读到触发原因与注入字符数，且与日志一致 |
| **PR-13** 会话亲和状态条 + 一键固定重跑（EX-32/07/23） | 会话进行中；点击"固定本轮模型重跑" | 显示 sessionKey、LKGP 锁定模型、倒计时、剩余额度；点击后临时提高粘性并重发本轮，**不写全局 combo** | 会话级；Member 限本会话；R-01 | 评测锁定中→操作禁用；sessionKey 缺失→显示哈希兜底标识 | Given 会话锁在 A，When 点击固定重跑，Then 本轮重发命中 A 且全局 combo 未变更 |
| **PR-14** 触顶预测与降级提醒（EX-33） | P0 基线已存在；打开用量页 | 按池去重余量与滚动速率预测触顶时刻，触顶前提醒升压缩档或切顺位；样本不足时只显示趋势不给时刻 | 只读；全员；依赖 PR-10 基线 | 样本不足→显示"数据不足，暂不预测" | Given 有 3 日消耗基线，When 预测，Then 给出触顶时间区间与建议动作，标注基于历史速率 |
| **PR-15** 模型健康分与自动降权（EX-34） | 滚动统计成功率/TTFT/工具合法率/JSON 合规率 | 计算"可用等级"并标灰/降权；与 22 策略评分联动；**不展示伪精确置信度** | 只读视图 + 系统降权；Admin 可调阈值 | 样本 \< N（待 P0 定）→标"样本不足"不降权 | Given 某模型 1 小时内 429 与失败率骤升，When 统计更新，Then 该模型标灰并在评分中降权 |
| **PR-16** 免费层突变自动隔离 + Webhooks（EX-37/17/25） | 401/403/429 激增/扣费/健康分劣化 | 先自动降权或移出当前 combo，再推送 Webhook（含 `connectionauth_failed` 点名账号）；提供一键恢复 | `可用/降权→隔离`；系统自动隔离，**恢复仅 Admin**；R-04 | 恢复需重新通过 PR-09 对账与验活 | Given 某 Key 连续 401，When 规则命中，Then 该模型被移出 combo、推送通知，且后续请求不失败 |
| **PR-17** 工具调用 / JSON 输出护栏（EX-36/09/10） | 响应含 `tool_calls` 或 `response_format=json_object` | 出口做 schema 校验与轻量补全；非法即在同请求内切下一模型；Bad Case 进回归集 | 请求级；系统执行；R-02 | 已产生工具副作用不得重放 | Given 模型返回非法 JSON，When 校验失败，Then 同请求切下一顺位并成功返回合法 JSON，且记录 1 条 Bad Case |
| **PR-18** 一平台一 Key 一 combo 自动配对（EX-39/02、D-08） | 新增平台（飞书/豆包/dsh/评测） | 一次创建能力收敛 combo + 独立虚拟 Key + Budget Rule + `launch:<tool>:<sessionId>` 标签；评测流量自动套锁定模式 | 新建资源；Admin 写；R-07/R-08 | 平台能力要求未确认→阻断创建并列出待办 | Given 新增飞书 aily，When 配对完成，Then 生成独立 Key、受限 combo 与预算规则，且不包含全量 `auto` |
| **PR-19** 只读分享 + 分级权限 + 快照回滚（EX-41/19/26） | 团队加入；Admin 变更配置 | 启用 `read/write/admin` 分级、`audit` 与 `backup`；Viewer 只读分享；变更二次确认并可一键回滚 | 权限矩阵见 §10；R-10/R-09 | Viewer 写请求→拒绝并说明所需角色 | Given Viewer 打开顺序编排，When 尝试调整顺序，Then 按钮不可用且提示需 Admin；Given Admin 回滚，Then combo 恢复至所选快照 |
| **PR-20** dsh 原生接入与 compat 配置（FR-23） | 用 `omniroute launch deepseek` 或部署级 patch | 注入四项 compat 开关、声明 `reasoningEfforts`、改道 `auxiliary-model`、保持 `dsh_session_log` 默认关闭；验证 `x-deepseek-harness-session-id` 是否被识别为 sessionKey | 部署级 patch；Admin；NFR-11 | Node \< 24.9.0 或上下文 \< 98,304→阻断并提示 | Given 环境满足门槛，When 启动 dsh 并执行带工具编码任务，Then 任务完成且辅助模型请求出现在网关用量中 |
| **PR-21** 评测锁定模式（D-06） | 进入评测；Eval Owner 冻结 combo | 单模型、禁 failover、独立虚拟 Key；以 `X-OmniRoute-Model` 归因；两次结果可比对 | `已生效→已冻结`；Eval Owner；R-01 例外 | 冻结态请求自动切换→拒绝并记录 | Given combo 已冻结，When 上游 429，Then 不切换并返回明确失败，不污染评测结果 |
| **PR-22** Ollama 兜底保活（EX-38） | 服务/桌面启动 | 检测 Ollama 进程与兜底模型是否在位，缺失提示一键启动/拉取；托盘显示状态 | 只读检测 + 一键操作；Admin/Member | 本地无 Ollama→提示安装，不阻断其他链 | Given Ollama 未启动，When 打开总览，Then 兜底状态为"未就绪"并提供一键拉起 |
| **PR-23** 政策周报与升级预检（EX-42、D-10） | 每周定时 / 升级前 | 对比 Radar 目录与 `pricing` 快照输出新增/退役/免费转付费/`tos: avoid` 摘要；升级前用 `simulate`/`eval` 跑兼容矩阵，给"可升/需调整/阻塞" | 只读报告；Admin 决策 | 目录同步失败→沿用上期快照并注明日期 | Given 计划升级，When 运行预检，Then 输出兼容矩阵结论与需调整的 compat 项清单 |
| **PR-24** repl 试用与远程 CLI 规范（EX-30） | 调参/远程运维 | 定义 `omniroute repl` 试 combo 与 `omniroute connect` 管理远端实例的操作规范；脚本统一 `--output json` | 命令规范；Admin | 远程上下文未切换→禁止对生产实例写操作 | Given 已 `connect` 到远端，When 执行只读查询，Then 返回结构化 JSON 且标注目标实例名 |

---

## 7. Business Rule Matrix（可测试规则）

| ID | 条件 | 规则 | 系统行为 | 例外 |
| --- | --- | --- | --- | --- |
| R-01 | 首字节未输出 | 允许按 combo 顺序与评分切换 | 无感选下一顺位 + 注入 `context-relay` 摘要 | 评测锁定禁切；白名单固定模式禁切 |
| R-02 | 首字节已输出后失败 | 不可 failover | 发 `stream_error` + 记录 `firstByteBefore=false` | 不重放已执行工具副作用 |
| R-03 | 余量低于主动切换阈值 | 评分降权、优先下一顺位 | 在 429 前完成切换 | 首位是唯一满足工具能力时不得跳过 |
| R-04 | 产生扣费 / 命中 `tos: avoid` | 硬红线 | 立即隔离、告警、禁止再入链 | 人工核实后 Admin 按流程恢复 |
| R-05 | 国内实例 + 海外不可直连 | 默认排除 | 不出现在国内 combo 候选 | 合规跨境网络下海外实例单独启用 |
| R-06 | 多模型共享免费池 | 池去重 | 余量与用量不重复累加 | 注册赠送额度单独列示 |
| R-07 | 办公平台接入 | 必须能力收敛 combo + 独立 Key + Budget Rule | 不放开全量 `auto` | 无 |
| R-08 | WorkBuddy / dsh | 主模型与辅助任务模型均须指向网关 | 自检不通过阻断"完成接入" | 临时调试显式标记例外 |
| R-09 | combo 变更 / 自动隔离 | 变更前生成 ConfigSnapshot；隔离自动留审计 | 可一键回滚 | 紧急隔离免二次确认但留审计 |
| R-10 | 所有写操作 | `read/write/admin` 分级校验 | 越权拒绝并说明所需角色 | 无 |

---

## 8. State Matrix

| 对象 | 当前状态 | 可执行动作 | 触发 | 下一状态 | 执行者 | 回退 |
| --- | --- | --- | --- | --- | --- | --- |
| Instance | 未配置 | 新增 | 填双凭据 | 离线 | Admin | 删除 |
| Instance | 离线 | 探活 | 代理通管理未通 | 代理在线/管理未登录 | 系统 | 重新探活 |
| Instance | 代理在线/管理未登录 | 补管理凭据 | 双通道通 | 双通道在线 | Admin | 清除凭据 |
| Instance | 双通道在线 | 停用 | 人工 | 停用 | Admin | 重新启用 |
| Combo | 草稿 | 校验 | 通过 | 已生效 | Admin | 修改草稿 |
| Combo | 草稿 | 校验 | 能力/ToS 失败 | 草稿（附错误） | 系统 | 修正重试 |
| Combo | 已生效 | 冻结 | 进入评测 | 已冻结 | Eval Owner | 解冻 |
| Combo | 已生效 | 回滚 | 选快照 | 已生效（旧版） | Admin | 回滚新快照 |
| Combo | 已冻结 | 编辑/切换 | 任意尝试 | 拒绝并记录 | 系统 | 解冻 |
| ModelEndpoint | 发现 | 验活 | 通过且余额无变化 | 可用 | 系统+Admin | 重新验活 |
| ModelEndpoint | 可用 | 自动隔离 | 401/扣费/429 规则 | 隔离 | 系统 | **Admin 一键恢复** |
| VirtualKey | 启用 | 限流 | Budget Rule 超额 | 受限 | 系统 | 调整规则 |
| VirtualKey | 启用 | 失效 | 连续 401/403 | 失效 | 系统 | 轮换 |

---

## 9. Permission Matrix（含 Agent 代理权限）

| Role | 总览/解释/用量 | combo 编辑 | Key / Budget | 模型隔离恢复 | 快照回滚 | 评测锁定 | Agent 代理权限 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Viewer | 读（本平台范围） | ❌ | ❌ | ❌ | ❌ | ❌ | 仅 `read` 工具 |
| Member | 读 + 本会话固定重跑 | ❌ | ❌ | ❌ | ❌ | ❌ | `read` + 本会话重试 |
| Admin | 全部读写 | ✅ | ✅ | ✅ | ✅ | ✅ | `read/write/admin`，写操作二次确认 + 审计 |
| Eval Owner | 读 + 评测视图 | 仅冻结/解冻 | 仅评测专用 Key | ❌ | ❌ | ✅ | 仅 `eval` 工具组 |
| 网关自动策略 | 读运行态 | ❌ | 只读预算 | **仅自动隔离，不含恢复** | ❌ | ❌ | 仅被授予的 `read` + 隔离动作 |

---

## 10. Screen Spec（7 个关键界面）

> 状态覆盖：默认 / 空 / 加载 / 错误 / 部分成功 / 成功 / 进行中 / 撤销或回滚 / 不可用（权限或冻结）。

### 10.1 ① 总览 Overview

| 字段 | 规格 |
| --- | --- |
| 目标与场景 | 回答"今天还能不能稳定用、哪家快见底"；默认落地页 |
| 信息层级 | ① 实例双状态卡（代理在线 / 管理已登录）② 今日池去重余量与触顶预测 ③ 模型健康分与兜底状态 ④ 速赢入口 |
| 主/次操作 | 主：运行体检包；次：切换实例、进入顺序编排 |
| 输入与校验 | 实例筛选器（全部/国内/海外/单实例） |
| 反馈状态 | 空：引导连 provider；加载：骨架屏；部分成功：单实例 8s 超时标红其余正常；错误：双通道不一致显示两状态 |
| 可恢复性 | 单实例"重新探活"、"停用" |
| AI 协作 | 无生成式内容；健康分仅展示可解释依据 |
| 权限与状态 | Viewer 可读；写入口按角色隐藏 |

### 10.2 ② 顺序编排 Combos

| 字段 | 规格 |
| --- | --- |
| 目标与场景 | 自定义免费模型调用顺序与策略（FR-19） |
| 信息层级 | combo 选择器 → 策略下拉 → 有序 target 列表（上移/下移/移除）→ 校验结果 → 快照历史 |
| 主/次操作 | 主：保存并生效（二次确认）；次：导入模板、冻结、一键回滚 |
| 输入与校验 | 实时校验工具能力、上下文窗口、ToS、池去重；失败逐项标红 |
| 反馈状态 | 默认：当前生效顺序；进行中：下发中；成功：新快照 ID；冲突：版本 diff；不可用：Admin 外角色 / 冻结态 |
| 可恢复性 | 一键回滚到任一 ConfigSnapshot；撤销未保存草稿 |
| AI 协作 | 无（顺序确定性）；策略评分说明可展开 |
| 权限与状态 | 仅 Admin 可写；Eval Owner 仅冻结/解冻 |

### 10.3 ③ 切换解释 Timeline

| 字段 | 规格 |
| --- | --- |
| 目标与场景 | 回答"为什么换、上下文有没有承接"（EX-31/32） |
| 信息层级 | 顶部会话亲和状态条（sessionKey / LKGP 锁定 / 倒计时）→ 请求时间线 → 单跳详情 |
| 主/次操作 | 主：固定本轮模型重跑；次：展开详情、切换原因筛选 |
| 输入与校验 | requestId / 时间范围 / 触发原因筛选 |
| 反馈状态 | 空：引导跑真实任务；加载：骨架屏；部分成功：首字节后中断单独标红；错误：日志脱敏字段显示"已脱敏" |
| 可恢复性 | 固定重跑（临时粘性，不改全局 combo）；手动重发 |
| AI 协作 | 展示摘要注入字符数与截断数；**不展示伪精确置信度** |
| 权限与状态 | Member 可对自己会话固定重跑；冻结态禁用 |

### 10.4 ④ 用量与额度 Usage & Tiers

| 字段 | 规格 |
| --- | --- |
| 目标与场景 | 看实际用了哪些免费模型、池去重余量、谁消耗最多（FR-09/10） |
| 信息层级 | ① 今日池去重余量条 ② 实际应答模型堆叠图 ③ 按平台/人分摊表 ④ 触顶预测 |
| 主/次操作 | 主：按平台/模型/时间筛选；次：导出脱敏 CSV |
| 输入与校验 | 筛选器；归因口径固定为 `X-OmniRoute-Model/Provider`，UI 注明口径 |
| 反馈状态 | 空：未接入任务；加载：骨架屏；错误：单实例日志失败不影响其他；样本不足：隐藏预测时刻 |
| 可恢复性 | 重新拉取 |
| AI 协作 | 触顶预测标注"基于历史速率"，非承诺值 |
| 权限与状态 | Viewer 读本平台；Admin 读全部 |

### 10.5 ⑤ 客户端接入 Connect

| 字段 | 规格 |
| --- | --- |
| 目标与场景 | 一键生成 5 类客户端配置并自检（EX-29/39） |
| 信息层级 | 客户端卡片（WorkBuddy / 飞书 aily / 豆包 / dsh / 开源 Agent）→ 平台硬约束清单 → 配置片段 → 自检结果 |
| 主/次操作 | 主：生成并复制片段；次：运行接入自检、下载 patch |
| 输入与校验 | 实例、combo、虚拟 Key；校验主/辅模型双指向、能力声明、dsh 门槛 |
| 反馈状态 | 成功：片段 + 自检通过；待修复：高亮漏配项；不可用：Viewer 禁止导出明文 Key |
| 可恢复性 | 按修复指引重跑自检 |
| AI 协作 | 无 |
| 权限与状态 | Admin/Member 可生成；Viewer 仅只读脱敏片段 |

### 10.6 ⑥ 治理与安全 Governance

| 字段 | 规格 |
| --- | --- |
| 目标与场景 | 虚拟 Key、Budget Rules、权限、审计、政策周报、自动隔离（EX-37/41/42） |
| 信息层级 | ① Key 与预算规则表 ② 隔离/恢复队列 ③ 变更审计与快照 ④ 政策周报 |
| 主/次操作 | 主：自动配对新建平台、一键恢复；次：编辑预算、导出审计 |
| 输入与校验 | 平台、人员上限、共享池、告警渠道；校验能力收敛 combo 已绑定 |
| 反馈状态 | 空：未建规则（显示"当前无上限，建议创建"）；进行中：隔离下发中；不可用：非 Admin |
| 可恢复性 | 一键恢复需重过余额对账；快照回滚 |
| AI 协作 | 自动隔离按硬规则执行，说明触发证据 |
| 权限与状态 | Admin 写；Viewer 只读 |

### 10.7 ⑦ 诊断体检 Doctor

| 字段 | 规格 |
| --- | --- |
| 目标与场景 | 运行体检包、查看日志与 Webhook 状态、升级预检（EX-27/42） |
| 信息层级 | 一键体检按钮 → 红黄绿检查项 → 修复命令 → 升级兼容矩阵 |
| 主/次操作 | 主：运行体检；次：导出 JSON 报告、执行升级预检 |
| 输入与校验 | 目标实例与客户端；校验不触发未授权扣费 |
| 反馈状态 | 空：未体检；进行中：逐项进度；部分成功：单项超时标黄；错误：扣费标红并自动隔离 |
| 可恢复性 | 单项重试、按修复命令处理后复检 |
| AI 协作 | 无 |
| 权限与状态 | Admin 执行；Viewer 只读报告 |

---

## 11. AI Behavior Spec（确定性与概率性分离）

| 维度 | 规格 |
| --- | --- |
| **确定性（Rules/Code）** | 顺序、配额上限、Budget Rules、权限、`tos: avoid`、能力声明校验、首字节前切换可行性、扣费隔离、评测禁 failover、配置快照与回滚 |
| **概率性（模型/评分）** | 16 因子实时评分、余量预测、`context-relay` 对话摘要、验活脚本对候选的辅助判断 |
| **Input 不足** | 样本不足 → 显示"数据不足"，不输出精确预测；`sessionKey` 缺失 → 首条用户消息哈希兜底并在解释页标注 |
| **事实冲突** | Memory/摘要与 SoR（余额、额度、能力声明、权限）冲突 → 一律以 SoR 为准 |
| **Tool Calling 前后校验** | 前：校验模型 `supportsTools` 与目标工具 Schema；后：PR-17 出口 schema 校验，非法则同请求切下一模型 |
| **确认门槛 / HITL** | 新候选入链、combo 变更、虚拟 Key 签发、隔离恢复、升级执行 → 需 Admin 确认；自动隔离免二次确认但留审计 |
| **Stop Condition / Max Turns / Timeout / Retry** | fallback 最多 5 跳、30s 预算；单实例探活 8s；首字节后不重试；不重放已执行工具副作用 |
| **输出依据与可编辑/撤销** | 解释卡片显示触发原因、余量依据、注入字符数、截断数；combo 与会话固定均可撤销/回滚 |

---

## 12. Context / Data / SoR

详见 Blueprint §7。核心约束：SoR 为 OmniRoute 与上游厂商账户；解释与归因数据取自 `X-OmniRoute-Model/Provider`、`logs`、`audit`、`/dashboard/free-tiers`；摘要与 Memory 仅为兜底，不得覆盖权威事实；日志与配置导出一律脱敏（NFR-07）。

---

## 13. Exception / Edge Cases / Fallback

详见 Blueprint §12。补充两条 PRD 级要求：

1. **部分成功必须显式呈现**：批处理/体检/多实例轮询中若部分失败，UI 不得只显示"成功"或"失败"二元状态；
2. **幂等**：同一 `requestId` 或同一 combo 变更幂等键重复提交，只产生一次有效生效与一条快照。

---

## 14. Eval / Product Metrics / Observability

| 层次 | 内容 | 验收/阈值 |
| --- | --- | --- |
| Offline Eval | 验活集（SSE / Tool Calling / TTFT / 余额对账 / JSON / 长上下文）+ OmniRoute 内置 `eval` 七套套件 | 入链前必过 |
| Regression Set | 每次改 combo、调压缩、升级版本的固定回归任务集 | 对比上一快照的切换成功率与格式漂移率 |
| Trace Analysis | `Eval → Bad Case → Trace → Failure Taxonomy → Root Cause → Optimize → Regression Eval` | 禁止只改 Prompt/换模型 |
| Online Product Metrics | 免费请求成功率、主动切换前置率、上下文承接率、Activation（体检+双指向）、Adoption、Human Takeover Rate、P95、零误计费 | 按「平台 × 实例 × 模型」分维度，不只看均值 |
| Observability | `doctor_run`、`switch_event`、`balance_reconcile`、`combo_reordered`、`client_onboarding_check`、Webhooks、审计日志 | 关键动作 100% 留痕 |

---

## 15. Acceptance Criteria 汇总与追溯矩阵

| Goal | Requirement | Function / Screen | Rule / State / Permission | Acceptance（可复现测试） |
| --- | --- | --- | --- | --- |
| 连续可用 | PR-01/02/03/04 | 总览 / 顺序编排 | R-01/03/05、Combo 状态机、Admin | 制造低额度 → 首字节前切下一顺位且承接对话（PR-04） |
| 配置不漏 | PR-05/06/07 | 客户端接入 / 诊断体检 | R-08、Instance 状态机、Admin/Member | 仅主模型指向 → 自检判"待修复"并高亮（PR-05） |
| 说得清 | PR-08/12/13 | 切换解释 / 用量与额度 | NFR-03、Viewer 只读 | 切换后仅计 1 次请求，显示触发原因与 handoffChars（PR-08/12） |
| 不失控 | PR-09/16/18/19 | 治理与安全 | R-04/07/09/10、Endpoint 状态机、角色权限 | 验活扣费 → 立即隔离且 Viewer 写被拒（PR-09/19） |
| 生态兼容 | PR-20/21/26/27/28 | 客户端接入 | D-06、Combo 冻结态 | dsh 完成带工具编码任务；评测冻结时 429 不切换（PR-20/21） |
| 可长期维护 | PR-10/22/23/24 | 总览 / 诊断体检 | D-10、审计与快照 | 升级预检输出"可升/需调整/阻塞"；基线表无未核实项（PR-10/23） |

---

## 16. MVP、Risks & Open Questions

- **MVP**：PR-01\~10（详见 Blueprint §14，含 Go/No-Go 条件）。
- **核心风险**：上游单点维护 + dsh 预览版破坏性变更、免费层无 SLA 与晚高峰降级、首字节后不可 failover、国内可达性与 ToS、办公平台硬约束与 A2A v0.3 代差。
- **8 个待拍板问题**（沿用总纲 §10.2）：使用范围、跨境网络条件、WorkBuddy `x-session-id` 透传、上下文增强深度、「Kim 工作台」所指、A2A 目标版本、三平台签名资质、日志留存策略。
- **进入研发评审的门槛**：上述 1/2/3/8 项至少给出初步口径，否则 P0 的公网与会话亲和相关验收需以条件分支形式实现。
