# 产品方案-FreeModelHub-AI产品方案

# FreeModelHub AI 产品方案（Detailed Blueprint v1.0）

> **产品定位**：以 `cheaper-inference/OmniRoute` 为网关基座，面向「多客户端免费模型统一接入」的**配置化 AI Enhanced 产品**。
> **依据与继承**：本方案继承《整体需求与方案总览.md》（总纲 v3.0）及全部 7 份配套文档；沿用 `FR-01~24`、`NFR-01~11`、`EX-01~42` 编号，**不推翻任何已确认决策**。
> **当前阶段**：**MVP 设计完成、待 P0 实测**（尚未生成或运行自研代码，不宣称编译/测试通过）。
> **编写时间**：2026-12-30

---

## 0. 文档地图与决策继承（Decision Log）

### 0.1 本次新增产品资料包

| 文件 | 定位 | 效力 |
| --- | --- | --- |
| `产品方案-FreeModelHub-AI产品方案.md`**（本文）** | 完整产品方案：范式、对象模型、IA、流程、规则、状态、权限、AI 边界、指标与 Eval | ✅ 产品设计基线 |
| `产品需求优先级与组合决策.md` | 机会组合、RICE/MoSCoW 分层、`PR-01~32` 需求池、取舍与不做清单 | ✅ 优先级基线 |
| `PRD-FreeModelHub.md` | 可实施 PRD：逐条需求规格、Screen Spec、验收标准、追溯矩阵 | ✅ 研发/测试验收基线 |
| `prototype/FreeModelHub-交互原型.html` | 单文件可交互原型（7 个核心界面、角色与状态演示） | ✅ 交互确认基线 |
| 总纲 v3.0 + 6 份历史/专题文档 | 技术选型、核实数据、边界与原理 | ✅ 引用依据，未改动 |

### 0.2 已确认决策（不得无理由推翻）

| ID | 决策 | 依据 | 状态 |
| --- | --- | --- | --- |
| D-01 | 网关基座 = OmniRoute，freellmapi 降为备选/原理参考 | R11 复核：Radar 免费实时目录、22 策略、`context-relay`、四协议、自带三端 | ✅ 已确认 |
| D-02 | 免费发现 = Radar 签名实时目录 + 自定义端点 + 可选验活脚本；**不自建 Ed25519 签名目录与 PydanticAI 主链路** | R3/R4/R11 | ✅ 已确认 |
| D-03 | 顺序切换 = 命名 combo + `context-relay`/`priority`/`fill-first`；「无缝」= **首字节前无感切换** | R8 + NFR-05 物理边界 | ✅ 已确认 |
| D-04 | 客户端 = 自带 Electron 桌面端 + Dashboard + macOS 菜单栏；薄多实例聚合层仅在多远端实例确有需求时投入 | R5/R6/R11 | ✅ 已确认 |
| D-05 | 多客户端 = 四协议 + MCP 129 工具 + A2A Server v0.3；办公平台补公网 HTTPS、能力收敛 combo、独立虚拟 Key | R13 | ✅ 已确认 |
| D-06 | Harness = `omniroute launch deepseek`（core 级）+ compat 配置；新增「评测锁定模式」 | R14 | ✅ 已确认 |
| D-07 | 低侵入原则：不 fork 上游主仓，差异用 combo / patch / 环境变量 / 外部薄层表达 | NFR-08 | ✅ 已确认 |
| D-08 | 一平台一 Key 一 combo：预算、429 影响面与能力声明按平台隔离 | 总纲 §4 | ✅ 已确认 |
| D-09 | 体验增强 `EX-27~42` 采用「10 项优化现成能力 / 6 项薄层扩展」，速赢 Top 6 先行 | 《使用体验优化与扩展清单.md》 | ✅ 已确认 |
| D-10 | 版本锁定 + 配置备份回滚（应对单点维护与 dsh developer preview） | 总纲 §10.1 | ✅ 已确认 |

> **证据口径说明**：下文 `[Fact]` 表示已通过 GitHub API / 官方仓库源码核实；`[Assumption]` 表示尚未实测的假设；`[Recommendation]` 表示产品建议；**不虚构基线、收益与用户访谈结论**。

---

## 1. 产品范式判断与战略定位

### 1.1 Product Paradigm Gate

| 维度 | Traditional | **AI-Enhanced（推荐）** | AI-Native |
| --- | --- | --- | --- |
| 核心对象 | 静态渠道与 Key 列表 | **SoR 持有的模型、额度池、轨迹、预算、combo** + AI 评分/摘要接力 | Goal/Task/Plan/Agent 一等对象 |
| 动态判断 | 人工配表 | **网关 16 因子实时评分 + 22 策略 + **`context-relay`** 摘要** | 自主 Agent 规划与委派 |
| 确定性保障 | 规则 | **强规则：配额、预算、权限、工具声明、评测锁定** | 规则收缩为护栏 |
| 适用场景 | 单一付费模型 | **多免费层动态降级 + 多客户端统一出口** | 开放式自主任务 |
| 成本/风险 | 低 / 能力不足 | **中低 / 可控** | 高 / 不可控 |

**结论 **`[Recommendation]`：选择 **AI-Enhanced**。理由：

1. 业务事实（可用模型、余量、成本、调用日志、Key 与预算）由 OmniRoute 这一 **System of Record** 持有，不能被 Agent 记忆覆盖；
2. 真正需要"智能"的只有两处——**动态选路/主动切换**（网关已实现）与**切换时上下文摘要接力**（网关已实现），其余是典型的配置、权限、预算、可观测性能力；
3. 按「Never default to AI / Agent」原则，不再自建 PydanticAI 发现 Agent 主链路，也不把网关包装成对话式 Agent。

### 1.2 Strategy Gate（Why this / Why now / Who first / Wedge）

| 问题 | 回答 |
| --- | --- |
| Why this problem | 免费层额度分散、随时触顶，多客户端各自配置导致「断供即中断、切换即丢上下文、用量说不清」 |
| Why now | `[Fact]` OmniRoute Radar 提供免费实时目录（541 providers / 78 免费供应商 / 311 免费模型），自带四协议与 `context-relay`，使配置化方案首次具备可行性 |
| Who first | **小团队技术负责人 / 个人开发者**：手握 2~~5 把国内免费 Key，用 WorkBuddy + 1~~2 个编码 harness，能接受 CLI + Dashboard |
| Wedge | 「一份本地统一出口 + 自定义顺序 + 首字节前主动切换 + 解释清楚的用量」 |
| Differentiation | 不是又一个 Key 池，而是**把切换决策与上下文承接做成可解释、可控、可回滚的产品体验** |
| Expansion | 多实例聚合 → 办公平台接入 → A2A v1.0 联邦 → 团队治理与分发 |
| Moat | 不靠模型壁垒，靠**团队沉淀的已验证 combo 模板、验活基线、政策周报与配置快照** |

### 1.3 产品目标与指标链（Metric Tree）

**Business Goal**：让团队的 AI 客户端在零模型支出下保持连续可用，且每次切换可解释、上下文可承接、预算不失控。

| 层级 | 指标 | 定义 | Baseline | Target（待 P0 校准） |
| --- | --- | --- | --- | --- |
| **North Star** | **免费请求成功率**（Free-tier Task Success Rate） | 由免费池实际承接、且未因 429/断链失败的请求占比 | 待 P0 采集 | ≥ 95%（受国内可达性约束） |
| Input-1 | 主动切换前置率 | 在首字节前因余量预警完成切换的次数 / 总切换次数 | 待 P0 采集 | 100%（首字节后不计入无缝） |
| Input-2 | 上下文承接率 | 切换后下一轮未重复提问、未丢失任务目标的抽样比例 | 待 P0 采集 | 人工抽检 ≥ 90% |
| Input-3 | 配置激活率 | 完成 P0 体检并启用主/辅模型双指向的客户端数 / 接入客户端总数 | 0 | 100% |
| Guardrail-1 | 误计费事件数 | 验活或路由导致上游产生扣费的次数 | 0 | **0（硬红线）** |
| Guardrail-2 | 单点预算超额率 | 单平台/单人实际消耗超过 Budget Rule 的次数 | 待采集 | 0 |
| Guardrail-3 | 尾延迟 P95 | 含最多 5 跳 fallback 的请求 P95 耗时 | 待采集 | ≤ 客户端超时阈值（办公平台 60–120s） |
| Guardrail-4 | 合规命中率 | `tos: avoid` 供应商被路由命中的次数 | 0 | **0（硬红线）** |

> `[Assumption]` 上述目标值需在 P0 用真实任务采集基线后由团队确认；**当前不宣称已达任何指标**。

---

## 2. 用户、角色与 JTBD

| 角色 | 核心 Job（JTBD） | Trigger | 当前替代方案 | 期望结果 |
| --- | --- | --- | --- | --- |
| **团队技术负责人（管理员 Admin）** | configuring 一次，让全团队客户端稳定跑在免费额度上且不出事 | 接入新工具 / 某家免费额度缩水 / 有人被 429 打断 | 手工维护多把 Key + 多个客户端配置 | 顺序可控、预算可控、切换可解释、可一键回滚 |
| **日常使用者（Member）** | 专注干活，不关心背后换了哪个模型 | 任务执行中遇到额度耗尽 | 手动换模型重发，常丢上下文 | 无感续跑，回答承接上一轮 |
| **只读观察者（Viewer）** | 看今天还能用多少、谁吃光了额度、为什么切了 | 日报/排查/复盘 | 翻多个平台后台 | 一个只读视图看全貌，不改配置 |
| **评测负责人（Eval Owner）** | 跑分/回归结果可复现 | 修改 combo 或升级版本前后 | 手工锁定模型 | 评测锁定模式自动隔离，结果可比对 |
| **平台集成负责人（Integrator）** | 把飞书 aily / 豆包 / 开源 Agent / dsh 接进来 | 新增办公平台或 harness | 逐家研究协议与非流式限制 | 一键生成配置片段 + 能力收敛 combo + 自检 |

**用户旅程主链路**：首次接入（EX-27/29）→ 日常运行（EX-31/32/33/34）→ 异常自愈（EX-37/38）→ 多端扩展（EX-39/40）→ 团队治理（EX-41/42）。

---

## 3. 产品模型（Domain Model）

### 3.1 对象字典（Entity / Value Object）

> 区分 **业务事实对象**（由 OmniRoute SoR 持有，权威）与 **产品体验对象**（由薄层/Dashboard 组织，不覆盖事实）。

| 对象 | 类型 | 唯一标识 | 归属 / SoR | 关键属性 | 生命周期 |
| --- | --- | --- | --- | --- | --- |
| **实例 Instance** | 业务事实 | `instanceId` | 运维配置；OmniRoute 实例 | `baseUrl`、`region`（国内/海外）、`proxyKeyRef`、`adminSessionRef`、`proxyStatus`、`adminStatus`、`version` | 创建 → 探活 → 在线/降级/离线 → 移除 |
| **虚拟凭据 VirtualKey** | 业务事实 | `keyId` | OmniRoute `keys` | `platformBinding`、`scope`（read/write/admin）、`budgetRuleId`、`status`、`lastSuccessAt` | 签发 → 启用 → 限流/失效 → 轮换 |
| **模型端点 ModelEndpoint** | 业务事实 | `provider/modelId` | Radar 目录 + 自定义端点 | `supportsTools`、`contextWindow`、`ttft`、`successRate`、`tosFlag`、`source`（catalog/custom）、`capabilities` | 发现 → 验活 → 入链 → 降权/退役 |
| **免费额度池 FreeTierPool** | 业务事实 | `poolId` | `/dashboard/free-tiers` | `totalTokens`、`usedTokens`、`remainingTokens`、`quotaWindow`、`sharedBy[]`（池去重） | 按日/月重置 |
| **组合链 Combo** | 业务事实 + 产品配置 | `comboName` | OmniRoute `combos`；模板由产品沉淀 | `strategy`、`targets[]`（有序）、`sessionStrategy`、`compressionLevel`、`thresholdProfile` | 草稿 → 校验 → 生效 → 快照 → 回滚 |
| **调用轨迹 RequestTrace** | 业务事实 | `requestId` | OmniRoute `logs`/`audit` | `sessionKey`、`clientPlatform`、`finalModel`、`finalProvider`、`hops[]`、`totalLatency`、`compressionSaved` | 产生 → 聚合 → 脱敏归档 |
| **切换事件 SwitchEvent** | 体验对象 | `switchId`（由 `requestId+hop` 派生） | 由 RequestTrace 派生 | `triggerReason`、`fromModel`、`toModel`、`handoffChars`、`truncatedCount`、`firstByteBefore` | 派生 → 解释卡片 → 回归样本 |
| **上下文交接 ContextHandoff** | 业务事实 | `handoffId` | `context-relay` | `summaryChars`、`injectedChars`、`truncatedMessages`、`sessionKey` | 切换时生成 → 注入 → 审计 |
| **能力声明 CapabilityProfile** | 产品配置 | `profileId` | 平台要求 × 模型能力映射 | `needFunctionCalling`、`needReasoning`、`needNonStream`、`minContext`、`maxTimeout` | 平台接入时创建 → 校验 → 绑定 combo |
| **预算规则 BudgetRule** | 业务事实 | `ruleId` | OmniRoute `budget rules` | `keyGroupId`、`perPersonCap`、`sharedPool`、`overrideBy[]` | 创建 → 生效 → 超额拦截/告警 |
| **告警规则 AlertRule** | 产品配置 | `alertRuleId` | Webhooks + 薄层 | `condition`、`action`（auto\_isolate / notify）、`cooldown`、`channel` | 启用 → 触发 → 静默/恢复 |
| **配置快照 ConfigSnapshot** | 产品治理对象 | `snapshotId` | `backup` + 版本库 | `comboSet`、`patchFiles`、`envKeys`（脱敏）、`createdBy`、`reason` | 变更前生成 → 保留 → 一键回滚 |
| **体检报告 DoctorReport** | 产品体验对象 | `reportId` | 体检脚本 / `doctor` | `checks[]`（红/黄/绿）、`baseline`、`timestamp` | 运行 → 对比 → 归档 |
| **评测运行 EvalRun** | 业务事实 | `evalRunId` | OmniRoute `eval` + 锁定模式 | `lockedModel`、`dataset`、`result`、`baselineRunId` | 创建 → 锁定执行 → 归档对比 |

### 3.2 对象关系（Relationship）

| 关系 | 基数 | 说明 |
| --- | --- | --- |
| Instance 1:N VirtualKey | 1:N | 每实例按平台签发多把独立 Key |
| VirtualKey N:1 CapabilityProfile | N:1 | 一把 Key 绑定一个能力收敛 combo 与平台声明 |
| Combo 1:N ModelEndpoint | 1:N（有序） | `targets[]` 即用户自定义调用顺序 |
| Combo N:1 Strategy | N:1 | `context-relay` / `priority` / `fill-first` 等 22 策略 |
| ModelEndpoint N:1 FreeTierPool | N:1 | 多模型共享同一免费池，预算必须**池去重** |
| RequestTrace 1:N SwitchEvent | 1:N | 每次失败跳/主动切换生成一个事件 |
| SwitchEvent 1:0..1 ContextHandoff | 1:0..1 | 仅 `context-relay` 触发时生成 |
| VirtualKey 1:0..1 BudgetRule | 1:0..1 | 按人/按组设上限 |
| Combo N:1 ConfigSnapshot | N:1 | 每次变更生成快照，支持回滚 |
| Instance 1:N DoctorReport / EvalRun | 1:N | 体检与评测按实例归档 |

### 3.3 核心对象状态表

| 对象 | 状态枚举 | 关键转换 | 回退 |
| --- | --- | --- | --- |
| Instance | `未配置` → `离线` → `代理在线/管理未登录` → `双通道在线` → `降级` / `停用` | 探活成功双通道才允许写操作 | 停用 → 重新探活 |
| Combo | `草稿` → `校验中` → `已生效` → `已冻结` → `已回滚` | 校验通过（能力/顺序/去重）才生效 | 从 ConfigSnapshot 一键回滚 |
| ModelEndpoint | `发现` → `验活中` → `可用` → `降权` → `隔离` → `退役` | 429/401/扣费/健康分低触发降权或隔离 | 人工"一键恢复"重回验活 |
| VirtualKey | `未绑定` → `启用` → `受限` → `失效` → `轮换中` | BudgetRule 超额→受限；401/403→失效 | 轮换后重新绑定 |

---

## 4. 信息架构（IA）与功能架构

### 4.1 导航设计（按任务频率，不按技术模块）

```
FreeModelHub
├── ① 总览 Overview                 [默认页：实例状态、今日余量、健康分、速赢入口]
├── ② 顺序编排 Combos               [自定义顺序、策略、模板库、快照回滚]
├── ③ 切换解释 Timeline             [每次切换的原因、评分因子、上下文承接、一键固定]
├── ④ 用量与额度 Usage & Tiers      [按实际应答模型归因、池去重余量、触顶预测、预算分摊]
├── ⑤ 客户端接入 Connect            [WorkBuddy/飞书/豆包/dsh/开源Agent 配置片段与自检]
├── ⑥ 治理与安全 Governance         [虚拟Key、Budget Rules、分级权限、审计、政策周报]
└── ⑦ 诊断体检 Doctor               [EX-27 体检包、日志、Webhook 状态、升级预检]
```

**设计原则**：不出现"Agent 管理""MCP 配置""RAG 设置"等技术菜单；技术能力藏在对应任务背后（如 MCP 129 工具在「客户端接入」的开源 Agent 页签）。

### 4.2 功能架构与需求映射

| 模块 | 功能 | 对应需求 | 类型 |
| --- | --- | --- | --- |
| 总览 | 多实例双状态卡片、今日池去重余量、模型健康分、速赢引导 | FR-08/09/15、EX-34、EX-27 | 现成启用 + 薄层 |
| 顺序编排 | combo 排序/策略/模板库/校验/快照回滚、评测锁定模式 | FR-19、EX-28、EX-39 | 现成启用 + 模板 |
| 切换解释 | 切换原因卡片、LKGP 亲和状态条、一键固定重跑、交接审计 | FR-20/21、EX-31/32/11 | 薄层扩展 |
| 用量与额度 | 实际应答模型归因、池去重余量、触顶预测、按平台/人分摊 | FR-09/10、EX-33、NFR-03 | Dashboard + 薄层 |
| 客户端接入 | 五端配置片段生成、主/辅模型自检、能力收敛 combo、compat 开关 | FR-02/24、NFR-11、EX-29/39/40 | 薄层扩展 |
| 治理与安全 | 虚拟 Key、Budget Rules、read/write/admin、审计、政策周报、自动隔离 | NFR-06/07、EX-37/41/42 | 现成启用 + 脚本 |
| 诊断体检 | setup/doctor 体检包、P0 四项必测、Webhook 状态、升级预检 | EX-27、EX-42 | 脚本 |

---

## 5. 核心流程（User Flow 与 AI Flow 分离）

### 5.1 User Flow A：首次接入（管理员，约 5 分钟）

```
进入「诊断体检」→ 一键运行 EX-27 体检包
  ├─ 调用 omniroute setup / doctor（配置、数据库、端口、Node、依赖）
  ├─ 验活国内可直连免费 provider + Ollama（SSE / Tool Calling / TTFT / 余额对账）
  └─ 输出红黄绿清单 + 修复命令
→ 在「客户端接入」选 WorkBuddy → 生成 EX-29 片段与 combo 模板
  ├─ 校验：主模型与辅助任务模型均指向网关
  └─ 复制 Base URL + Key + combo 名 → 粘贴到 WorkBuddy
→ 跑 1 个真实多步 Agent 任务 → 在「切换解释」确认归因与承接
```

### 5.2 User Flow B：额度耗尽主动切换（日常使用者，无感）

```
用户发消息 → 网关按 combo 评分选 A（首字节前）
  ├─ 若 A 余量低于主动切换阈值 → 评分降权 → 直接选 B（用户无感）
  ├─ 若 A 首字节前 429/5xx → 4 层 fallback 下一顺位 + context-relay 注入摘要
  └─ 若 A 首字节后中断 → [物理边界] 不可 failover → 发 stream_error
       → 薄层 EX-35（待 P0 实测决定）缓存已输出文本并提示续写
→ 「切换解释」生成 SwitchEvent：原因、评分因子、注入字符数、截断数
```

### 5.3 User Flow C：新增办公平台（集成负责人）

```
选平台（飞书 aily / 豆包）→ 系统展示该平台硬约束清单
  ├─ 飞书：非流式验证 + 推理与函数调用同时生效 + 上下文/RPM/TPM 填写
  └─ 豆包：URL 是否可自定义（待实测）+ 每人 10 个模型上限
→ EX-39 自动配对创建：能力收敛 combo + 独立虚拟 Key + Budget Rule + 平台标签
→ EX-29 生成配置片段 → 平台侧发起非流式接入验证 → 显示通过/失败与原因
```

### 5.4 AI Flow（网关动态决策 + 薄层验活，与 User Flow 分离）

```
Sense：Radar 签名目录 + 自定义端点 + 实时余量/健康/429/TTFT/预算
Understand：按能力声明过滤（tools/context/非流式/ToS）
Decide：16 因子评分 + 22 策略 + LKGP 会话亲和 + 主动切换阈值
Act：选中目标 → 注入 context-relay 摘要/压缩 → 发起上游请求
Observe：记录 X-OmniRoute-Model/Provider、每跳耗时、Token、扣费对账
Learn：[闭环节制] 健康分滚动降权 + 政策周报人工确认 → 更新 combo 模板
```

> **闭环诚实口径**：网关的评分降权是**规则/统计驱动**，不是宣称"自主学习"；目录与政策变动须经人工复核再写模板。

---

## 6. Human–AI–Workflow–Rules 责任边界与自动化等级

| 任务 | Rules/Code（确定性） | Workflow（稳定流程） | AI/评分（动态判断） | Human（治理） | 自动化等级 |
| --- | --- | --- | --- | --- | --- |
| 免费模型发现 | Radar 验签、ToS 黑名单、余额对账防扣费 | 定时同步与验活脚本 | — | 审核新入链候选 | **L2**（生成候选、人确认） |
| 顺序与主动切换 | 配额上限、预算硬阈值、工具能力硬约束、首字节前切换 | combo 策略与 4 层 fallback | 16 因子实时评分、余量预测 | 编排顺序、调阈值 | **L4**（自动执行、异常人工） |
| 上下文接力 | 摘要长度/条数上限、敏感信息脱敏 | `context-relay` 注入、压缩档位 | 摘要生成 | 抽样评估承接率 | **L3** |
| 故障自愈 | 401/403/扣费/429 硬隔离规则 | Webhook → 自动降权/移出 → 通知 | 健康分劣化判定 | 一键恢复、规则审批 | **L3**（自动隔离、恢复人确认） |
| 办公平台接入 | 能力声明校验、非流式格式校验 | 自动配对 Key/combo/Budget | — | 平台侧 URL 与条款确认 | **L1**（建议 + 人工执行） |
| 评测锁定 | 禁 failover、单模型、独立 Key | 评测套件执行与结果归档 | — | 定义数据集与通过线 | **L0/L1** |
| 配置变更 | 变更校验、快照、权限检查 | 二次确认 → 下发 → 回滚 | — | Admin 审批 | **L2** |

---

## 7. Context Map（每步上下文的来源与权威性）

| 上下文类型 | 来源 | 权威性 | 时效 | 权限 | 注入/获取方式 |
| --- | --- | --- | --- | --- | --- |
| System Instruction / 平台能力声明 | 产品配置 + 平台后台规则 | 高（人工维护） | 平台变更时更新 | Admin 可改 | 请求前校验 |
| 模型目录与免费额度 | Radar 签名目录 / `/dashboard/free-tiers` | **高（SoR）** | 实时/每次同步 | 全员只读 | 网关同步 |
| 账户余额与扣费对账 | 上游厂商 API | **最高（SoR）** | 验活前后 | Admin | 验活脚本 |
| 会话历史与任务状态 | 客户端回传（WorkBuddy/dsh） | **最高（主保障）** | 每轮 | 按用户 | 请求 body |
| 对话交接摘要 | `context-relay` | 中（兜底，有 12 条/字符截断） | 切换时 | 按会话 | 网关注入 |
| 长期记忆 | OmniRoute memory | 中（不得覆盖 SoR） | 持续 | 按用户 | 按需注入 |
| 健康分与 429 统计 | `health`/`telemetry`/`logs` | 高（统计事实） | 5 分钟内 | 全员只读 | 评分/解释卡片 |
| 工具执行结果 | MCP 129 工具 / `audit` | 高（SoR） | 实时 | 按 Role | Tool Result |
| 配置快照与审计 | `backup`/`audit` | 高（治理事实） | 变更前 | Admin 写、Viewer 读 | 回滚入口 |

> **冲突裁决**：Memory / 摘要与 SoR（额度、余额、权限、能力声明）冲突时，**一律以 SoR 为准**；不展示伪精确置信度，解释卡片只展示可解释依据（触发原因、余量百分比、评分因子、注入字符数）。

---

## 8. 四模型一致性校验（Object / State / Rule&Permission / Experience）

| 关键动作 | Object | State 约束 | Rule & Permission | Experience |
| --- | --- | --- | --- | --- |
| 调整 combo 顺序 | Combo | 仅 `草稿/已生效` 可编辑，`已冻结`（评测）不可改 | Admin；所有 target 须通过能力校验与 ToS 过滤 | 「顺序编排」上移/下移 → 校验 → 预览 diff → 二次确认 → 快照 → 生效 |
| 一键固定模型重跑 | RequestTrace + Combo | 仅已完成请求；锁定模式期间不可用 | Member 可对自己会话；不写全局 combo | 「切换解释」点击"固定本轮模型重跑"，临时提高粘性 |
| 自动隔离异常模型 | ModelEndpoint | `可用/降权` → `隔离` | 命中 401/扣费/429 硬规则自动执行；**恢复需 Admin** | 解释卡片显示原因 + Webhook 通知 + 一键恢复入口 |
| 签发平台虚拟 Key | VirtualKey + BudgetRule | 实例须 `双通道在线` | Admin；按平台能力收敛绑定 | 「客户端接入」自动配对，禁止无 combo 裸 Key |
| 执行评测锁定 | EvalRun + Combo | combo 须切 `已冻结` | Eval Owner；禁 failover | 顶部显示"评测锁定中"，禁止自动切换 |

---

## 9. 业务规则矩阵（Rule Matrix）

| 编号 | 条件 | 规则 | 系统行为 | 例外 |
| --- | --- | --- | --- | --- |
| R-01 | 请求到达且首字节未输出 | 允许按 combo 顺序与评分切换 | 无感选下一顺位并注入 `context-relay` 摘要 | 评测锁定模式禁切 |
| R-02 | 已输出首字节后上游失败 | **不可 failover**（物理边界） | 发 `stream_error`；薄层按 EX-35 决定是否续写重试 | 不重试已提交的工具副作用 |
| R-03 | 模型余量低于主动切换阈值 | 评分降权，优先选下一顺位 | 在 429 之前完成切换 | 首位唯一满足工具能力时不得跳过 |
| R-04 | 验活/路由产生扣费 | 硬红线 | 立即隔离并告警，禁止再次入链 | 人工核实后按流程恢复 |
| R-05 | `tos: avoid` 或国内不可直连海外层 | 默认排除 | 不出现在国内 combo 候选 | 有合规跨境网络时海外实例单独启用 |
| R-06 | 多模型共享同一免费池 | 预算按池去重 | 用量与余量不重复累加 | 注册赠送额度单独列示 |
| R-07 | 办公平台接入 | 必须能力收敛 combo + 独立虚拟 Key + Budget Rule | 不放开全量 `auto` | 无 |
| R-08 | 客户端为 WorkBuddy / dsh | 主模型与辅助任务模型必须双指向网关 | 自检不通过时阻断"完成接入" | 评测/临时调试允许单指向，需显式标记 |
| R-09 | combo 变更 | 必须先生成 ConfigSnapshot | 校验通过才可生效，失败可一键回滚 | 紧急隔离可不等待二次确认但留审计 |
| R-10 | 任何写操作 | 按 `read/write/admin` 分级校验 | Viewer 拒绝写入并说明原因 | 无 |

---

## 10. 状态机（State Machine）

### 10.1 Combo 状态机

| 当前状态 | 可执行动作 | 触发 | 下一状态 | 执行者 | 回退 |
| --- | --- | --- | --- | --- | --- |
| 草稿 | 保存、校验、删除 | 校验通过 | 已生效 | Admin | 删除 |
| 草稿 | 校验 | 能力/ToS/预算校验失败 | 草稿（附错误项） | 系统 | 修改后重试 |
| 已生效 | 调整顺序、改策略、冻结、回滚 | 变更提交 | 已生效（新快照） | Admin | 回滚上一快照 |
| 已生效 | 冻结 | 进入评测锁定 | 已冻结 | Eval Owner | 解冻恢复已生效 |
| 已生效 | 自动隔离命中模型 | 401/扣费/429 规则 | 已生效（移除该 target） | 系统 | Admin 一键恢复 |
| 已冻结 | 编辑、自动切换 | 任何尝试 | 拒绝并记录 | 系统 | 解冻 |

### 10.2 Instance 状态机

| 当前状态 | 可执行动作 | 触发 | 下一状态 | 回退 |
| --- | --- | --- | --- | --- |
| 未配置 | 新增实例 | 填 baseUrl + 双凭据 | 离线 | 删除 |
| 离线 | 探活 | 代理通、管理未登录 | 代理在线/管理未登录 | 重新探活 |
| 代理在线/管理未登录 | 补管理凭据 | 双通道通 | 双通道在线 | 清除管理凭据 |
| 双通道在线 | 写操作、体检、评测 | 健康劣化/离线 | 降级 / 离线 | 自动重连 |
| 任一状态 | 停用 | 人工 | 停用 | 重新启用 |

---

## 11. 权限矩阵（Permission Matrix，含 Agent 代理权限）

| Role | 实例/用量/解释 | combo 编辑 | 虚拟 Key / Budget | 模型隔离恢复 | 配置快照回滚 | 评测锁定 | Agent 代理权限 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| **Viewer（只读成员）** | 读（本平台数据范围） | ❌ | ❌ | ❌ | ❌ | ❌ | 仅可请求 `read` 类工具 |
| **Member（日常使用者）** | 读 + 本会话固定重跑 | ❌ | ❌ | ❌ | ❌ | ❌ | 仅 `read` + 本会话内重试 |
| **Admin（管理员）** | 全部读写 | ✅ | ✅ | ✅ | ✅ | ✅ | `read/write/admin`；写操作须二次确认并留审计 |
| **Eval Owner（评测负责人）** | 读 + 评测视图 | 仅冻结/解冻 | 仅评测专用 Key | ❌ | ❌ | ✅ | 仅 `eval` 工具组 |
| **网关自动策略（Agent/Workflow）** | 读运行态 | ❌（不得改顺序） | 只读预算 | **仅自动隔离，不含恢复** | ❌ | ❌ | 仅 GetUser 明确授予的 `read` + 隔离动作 |

> **关键约束**：**用户能做 ≠ Agent 默认可自动做**；任何跨实例写、Key 签发、combo 变更均需 Admin 确认与审计记录。

---

## 12. 异常与边界矩阵（Exception Matrix）

| 场景 | 状态 | 系统行为 | 可恢复路径 |
| --- | --- | --- | --- |
| 空数据（未连任何 provider） | Empty | 总览显示引导卡片，隐藏图表；禁止建 combo | 运行 EX-27 体检包 |
| 加载中 | Loading | 骨架屏 + 单实例 8s 超时独立报错 | 重试单实例，不影响其他实例 |
| 单实例离线 | Degraded | 该实例卡片标红，其他实例正常轮询 | 重新探活 / 停用 |
| 双鉴权不一致（代理通、管理 401） | Partial | 明确显示"代理在线 / 管理接口已登录"两状态 | 重新登录管理凭据 |
| 首字节后中断 | Error | 显示已输出内容与 `stream_error` 原因 | EX-35 续写重试（待实测）或手动重发 |
| 429 激增 / 401 / 疑似扣费 | Alert | 自动隔离并 Webhook 通知 | Admin 一键恢复 |
| 重复提交 combo 变更 | Duplicate | 按幂等键只生效一次 | 查看快照列表 |
| 并发编辑冲突 | Conflict | 提示版本冲突并展示 diff | 载入最新后重提交 |
| 权限不足 | Permission | 禁用按钮并说明所需角色 | 联系 Admin |
| 客户端超时（办公平台 60–120s） | Timeout | 缩短 `FALLBACK_MAX_ATTEMPTS`，保留已输出 | 调整 combo 顺序/健康分 |
| 评测期间请求自动切换 | Conflict | 冻结态拒绝切换 | 解冻后重试 |
| 上游政策缩水/退役 | Degraded | 政策周报标记待审，健康分降权 | 更新模板与快照 |
| 流式 Tool Calling 格式漂移 | Error | 护栏校验失败即同请求内切下一模型（EX-36） | 记录 Bad Case 进回归集 |

---

## 13. Trustworthy AI UX 与交互原则

1. **可解释**：每次切换展示「触发原因 + 余量依据 + 评分因子 + 注入摘要字符数 + 截断条数」，不展示无校准的置信度百分比。
2. **可控**：Admin 可随时调整顺序、冻结组合、锁定模型、隔离/恢复；Member 可固定本轮模型重跑。
3. **可恢复**：所有配置变更有快照与一键回滚；所有写操作有二次确认与审计。
4. **证据可见**：用量归因标注来源 `X-OmniRoute-Model/Provider`；额度标注池去重口径。
5. **渐进披露**：默认只显示"今天还能不能稳定用 + 切换了什么"，详细评分与轨迹按需展开。
6. **不暴露系统复杂度**：不把 `context-relay`、LKGP、RTK 压缩、MCP 工具当用户菜单，仅在解释详情中以通俗文案说明。

---

## 14. MVP 范围与 Go / No-Go 条件

### 14.1 MVP In Scope（P0，1 天跑通闭环）

- 安装 OmniRoute + 连 2\~3 家国内可直连免费 provider + Ollama；
- 建 `workbuddy` combo（`context-relay` 或 `priority`），主/辅模型双指向；
- EX-27 体检包（固化 P0 四项必测：429 切换、首字节中断、压缩长对话、双协议 compat）；
- EX-29 WorkBuddy + dsh 配置片段生成器（含双指向自检）；
- 「切换解释」与「总览」两个最小界面（可先由 Dashboard + 薄层脚本实现）；
- 记录实测可用厂商、ToS 与基线数据。

### 14.2 MVP Out of Scope（明确不做）

- 不自建签名目录、不跑 PydanticAI 发现 Agent 主链路；
- 不自建 Tauri 桌面客户端、不 fork 上游主仓；
- 不做 A2A v1.0 适配与办公平台公网入口（P2）；
- 不做结构化任务状态快照 EX-08（仅在实测确有上下文丢失时投入）；
- 不做多实例全局聚合与故障演练 EX-20（P3）；
- 不做账号体系与商业化计费（内部使用场景）。

### 14.3 Go / No-Go 条件（用实测数据说话）

| 条件 | 通过线（待 P0 校准为正式阈值） | 不通过时的动作 |
| --- | --- | --- |
| 连续真实多步 Agent 任务无 429 中断 | 通过 10 个真实任务 | 调整顺序/阈值/压缩档位，不扩功能 |
| 流式 Tool Calling 与 JSON 输出 | 无格式漂移导致 Agent 循环失败 | 启用 EX-36 护栏并纳入回归集 |
| 首字节前主动切换且承接上下文 | 切换后不重问已答问题 | 记录 `context-relay` 真实表现，决定是否投入 EX-35 |
| 余额对账零误计费 | 0 次扣费 | 立即阻断该 provider，回退配置 |

---

## 15. Eval 与产品指标（Offline / Online）

| 层次 | 内容 | 方法与阈值 |
| --- | --- | --- |
| **Offline Eval** | 验活测试集（SSE / Tool Calling / TTFT / 余额对账 / JSON 合规 / 长上下文） | 每个候选入链前必过；复用 OmniRoute 内置 `eval` 七套套件 |
| **Regression Set** | 每次改 combo、调压缩、升级版本前的固定回归任务集 | 对比上一快照的切换成功率、格式漂移率 |
| **Trace Analysis** | `Eval → Bad Case → Trace → Failure Taxonomy → Root Cause → Optimize → Regression Eval` | 禁止"只改 Prompt 或换模型" |
| **Online Metrics** | 免费请求成功率、主动切换前置率、上下文承接率、Human Takeover Rate、Cost per Successful Task（目标为 0 元模型费）、P95 延迟 | 按「平台 × 实例 × 模型」分维度，不只看均值 |
| **Product Metrics** | Activation（完成体检并双指向）、Adoption（真实任务走网关占比）、Retention（7 日仍在使用）、Alert 响应时长 | 上线后按周复盘 |

> `[Assumption]` 当前无真实运行数据，所有阈值以 P0 采集结果为 Baseline 后锁定。

---

## 16. 风险、开放问题与下一步

| 风险 | 等级 | 缓解 |
| --- | --- | --- |
| 上游单点维护（bus factor=1）+ dsh developer preview | 高 | 锁版本、ConfigSnapshot、备份回滚（D-10） |
| 免费层无 SLA、晚高峰智力降级 | 高 | 顺序链 + 压缩 + Ollama 兜底 + 触顶预测 EX-33 |
| 首字节后不可 failover | 高 | 主动切换前移；P0 实测决定 EX-35 |
| 国内可达性与 ToS | 高 | 国内实例独立、海外不直连、池去重与逐家验活 |
| 办公平台硬约束与 A2A v0.3 代差 | 中 | 能力收敛 combo、P2 垫片评估 |

**待团队拍板的 8 个开放问题**（沿用总纲 §10.2）：使用范围、跨境网络条件、WorkBuddy `x-session-id` 透传、上下文增强深度、「Kim 工作台」所指、A2A 目标版本、三平台签名资质、日志留存策略。

**下一步**：以《产品需求优先级与组合决策.md》锁定 Now/Next/Later，以《PRD-FreeModelHub.md》进入研发评审，用《prototype/FreeModelHub-交互原型.html》与团队确认交互。
