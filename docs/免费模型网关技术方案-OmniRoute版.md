# 免费模型网关技术方案-OmniRoute版

# 免费大模型统一网关 + 多端控制台技术方案（OmniRoute 执行版 v2.0）

> **文档定位**：本文件为**执行版方案**，基座由 `freellmapi` 更新为 `cheaper-inference/OmniRoute`
> **版本关系**：
>
> - 《免费模型网关与多实例控制台方案.md》—— 保留为**原理基线与初版方案**（需求拆解、鉴权模型、归因口径、安全边界等原理继续适用）
> - 《需求全景与体验增强清单.md》—— 保留为**需求基线与扩展 backlog**（本文沿用 `FR-xx` / `NFR-xx` / `EX-xx` 编号）
> - 《选型复核与方案修订建议.md》—— 保留为**换基座的决策依据**
> **数据核实时间**：2026-12-30 23:12–23:18 (GMT+8)，来自 GitHub API、官方 README 与 Reporadar 实时查询
> **编写时间**：2026-12-30

---

## 0. 执行摘要

**目标不变**：把国内外厂商免费模型聚合为对 WorkBuddy 恒定可用的 OpenAI 兼容接口，支持自定义调用顺序、额度耗尽前主动无缝切换、上下文尽量不丢，提供三平台桌面客户端与 Web 查看入口。

**核心变化**：经复核，[cheaper-inference/OmniRoute](https://github.com/cheaper-inference/OmniRoute)（97,950★ / MIT / 2026-12-30 更新）在全部核心维度上不弱于 `freellmapi`，且在三处明显胜出，故作为执行基座：

1. **免费目录不收费**：Radar 签名实时免费层目录只需一个 GitHub Star，覆盖 541 providers / 78 家免费供应商 / 311 个免费模型（约 11.8B 免费 tokens/月，按目录口径），省掉 `$19/年` 或 `$49` 买断。
2. **自定义顺序 + 上下文接力原生具备**：22 种路由策略，其中 `priority` / `fill-first` 锁定顺序，`context-relay` 专门做"保持顺序并在切换账户时传递对话摘要"；Last-Known-Good 粘性 + 13 引擎 token 压缩进一步放大免费额度。
3. **三端交付基本现成**：自带 Electron 桌面端（Windows .exe / macOS .dmg Intel+ARM / Linux .AppImage+.deb）、内置 Dashboard（含 `/dashboard/free-tiers`）、macOS Tauri 菜单栏应用、Remote mode CLI、Redis 多实例、内置 MCP Server 129 个工具。

**结果**：原方案中"自建 Tauri 2 + React 三端控制台"与"PydanticAI 发现 Agent + 自托管签名目录"两大开发块大幅收缩，团队只需做配置编排 + 少量薄聚合与验活，**P0 可在一天内跑通闭环**。

---

## 1. 需求基线与验收口径（沿用 FR / NFR 编号）

| 编号 | 需求 | OmniRoute 落地方式 | 验收口径 |
| --- | --- | --- | --- |
| FR-01 / FR-04 | 免费模型发现 | Radar 签名实时免费层目录 + 自定义 OpenAI/Anthropic 端点接入 | 新免费优惠每周进入目录；付费模型不进 `auto` 路由 |
| FR-02 | WorkBuddy 自定义接口 | 单一 `/v1`（默认 `127.0.0.1:20128`），OpenAI/Claude/Gemini/Responses 四协议兼容，`model=auto:workbuddy` | WorkBuddy 一次配置，后续换模型不改客户端 |
| FR-03 / FR-05 | 额度用完主动切换 | 配额追踪 + 16 因子实时评分 + 4 层 fallback；`headroom` / `expiry-first` / `auto/offline` | 制造 429/低额度时，在首字节前切到下一顺位 |
| FR-19 | 自定义调用顺序 | `omniroute combo create` 自定义目标列表 + 22 种策略，命名 combo 直接作为 model ID | 调整顺序即时生效，可为不同工具建不同 combo |
| FR-20 | 无缝切下一个 | Last-Known-Good 粘性 + 三层韧性 + 13 引擎 token 压缩 | 连续多轮 Agent 任务不中断、无 429 暴露给 WorkBuddy |
| FR-21 | 上下文不丢 | `context-relay`** 策略** + 持久化记忆 + 自适应上下文预算 | 切换后不重问已答问题，工具调用格式不崩 |
| FR-08\~15 | 可视化 + 三端 + Web | 自带 Electron 桌面端 + Dashboard + macOS 菜单栏 + Remote mode；可选薄聚合层 | Win/macOS/Linux 安装包可用，Web 可看实时额度 |
| FR-16\~18 | 国内外厂商覆盖 | 541 providers / 78 免费；国内直连以实际目录验活为准 + 自定义端点补齐 | 输出实际可用厂商清单与 ToS 结论 |
| NFR-01 | WorkBuddy 零改造 | 只配 Base URL、OmniRoute Key、combo 名称 | 同左 |

> 其余 NFR（归因口径、安全、合规、低侵入、License、故障隔离）与《需求全景与体验增强清单》一致，继续适用；具体差异见第 8、9 节。

---

## 2. 总体架构

```mermaid
flowchart LR
  subgraph DISC["发现层"]
    RADAR["OmniRoute Radar<br/>签名实时免费层目录<br/>免费 / 仅需 Star"]
    CUSTOM["自定义端点<br/>国内厂商 / 本地 Ollama"]
    PROBE["可选补充：验活脚本<br/>SSE / Tool Calling / TTFT / 余额对账"]
  end

  subgraph GATEWAY["网关层（OmniRoute，国内 / 海外双实例）"]
    G1["22 种路由策略<br/>context-relay · priority · fill-first"]
    G2["配额追踪 + 16 因子评分<br/>4 层 fallback + 熔断"]
    G3["13 引擎 token 压缩<br/>+ 持久化记忆"]
    G4["内置 MCP 129 工具 / A2A"]
    G1 --> G2 --> G3
  end

  subgraph CLIENT["交付层（自带 + 薄扩展）"]
    D1["Electron 桌面端<br/>Win / macOS / Linux"]
    D2["Dashboard<br/>/dashboard/free-tiers"]
    D3["macOS Tauri 菜单栏<br/>OmniRouteTray"]
    D4["薄多实例聚合层（可选）<br/>仅做跨实例总览与告警"]
  end

  WB["WorkBuddy<br/>model=auto:workbuddy<br/>主模型 + 辅助任务模型"]
  UP["免费上游池<br/>国内直连 + 海外免费层 + Ollama"]

  RADAR --> G1
  CUSTOM --> G1
  PROBE -.-> CUSTOM
  G1 -->|"OpenAI /v1 恒定出口"| WB
  G1 <--> UP
  G2 --> D1
  G2 --> D2
  G2 --> D3
  D2 -.->|"多远端实例"| D4
```

**核心原则不变**：WorkBuddy 固定绑一个 Base URL、一把 OmniRoute Key、一个 `auto:workbuddy`；网关内部换谁应答完全透明。

---

## 3. 基座核实数据

| 项目 | 数据（2026-12-30 23:12–23:18 GMT+8） |
| --- | --- |
| 仓库 | [cheaper-inference/OmniRoute](https://github.com/cheaper-inference/OmniRoute) |
| Star / Fork / Open Issues | 97,950 / 15,745 / 569 |
| License / 语言 | **MIT** / TypeScript |
| 创建 / 最近提交 | 2026-02-13 / 2026-12-30 |
| 发布与生态 | 最新 v3.8.56（2026-12-24）；npm 30 天 250,000+ 下载；Docker 两镜像 2,708,000+ 拉取；Release 下载 782,000+ |
| 官方目录口径 | 541 providers、140+ 有免费优惠、78 家免费可用、311 个免费模型 |
| 第三方监测（Reporadar） | 星数 "Organic, confidence high"、无风险 flag；但 "Caution"（99% 人工提交来自一人），27 个近期 Issue 89% 有回复、首次响应中位 18 天 |

> 完整横向对比见《选型复核与方案修订建议.md》第二节。

---

## 4. 免费模型发现与厂商覆盖

### 4.1 三层发现机制

1. **Radar 签名实时目录（主）**：`OmniRoute Radar` 在版本发布之间持续更新签名免费层目录，每周新增免费优惠与促销；同步为 opt-in，关闭时使用随版本发布的目录。免费开放，仅要求给仓库一个 Star。
2. **自定义端点补齐（国内优先）**：接入任意 OpenAI 兼容或 Anthropic 兼容端点，覆盖国内厂商与本地 Ollama / vLLM / SGLang / Jan / KoboldCpp / GPT4All / TabbyAPI 等本地运行时。
3. **可选补充验活（原 PydanticAI 方案收缩版）**：仅对"自定义端点 + 国内厂商"做最小验活——流式 SSE、Tool Calling 合法性、TTFT、最小请求前后余额对账，把结论写进本地 `combo` 名单。**不再需要自建 Ed25519 签名目录与托管服务**。

### 4.2 能力边界（不变）

- 物理网络与 ToS 仍是硬天花板；无合规跨境网络时，海外免费层不可直连，必须国内/海外双实例分区。
- 目录明确标记 `tos: avoid`（含 Kiro），默认排除自动路由；部分免费层仅限评估用途（如 NVIDIA NIM）或有区域限制（Gemini 免费层不面向 EEA/UK/CH），逐家核对后再入链。
- 国内原生支持清单需以实际目录为准；README 中可确认 Z.ai / ZCode、Kimi、GLM、DeepSeek、Qwen 等模型与生态条目，但**不默认所有国内厂商均可直连**。

---

## 5. 自定义调用顺序、主动切换与上下文接力

### 5.1 三种控制粒度

| 粒度 | 用法 | 适用场景 |
| --- | --- | --- |
| **开箱即用** | `auto`、`auto/coding`、`auto/fast`、`auto/cheap`、`auto/offline`、`auto/smart` | 零配置起步；`auto/offline` 偏向高配额/余量 |
| **命名 combo（推荐）** | `omniroute combo create workbuddy --strategy context-relay --models "provider-a/model-1,provider-b/model-2"` | **自定义免费模型调用顺序**，model ID 直接填 `workbuddy` |
| **细分策略** | Dashboard / combos API 支持全部 22 种策略（CLI 支持其中 15 种） | 按任务类型调优 |

**已核实的关键策略**：

| 策略 | 行为 |
| --- | --- |
| `priority` | 按目标列表顺序逐个打通，前一个用完再走下一个 |
| `fill-first` | 把当前目标的额度用满再切下一个 |
| `context-relay` | **保持顺序，并在切换账户时传递对话摘要**（FR-21 核心） |
| `headroom` | 选择 5 小时与周窗口内余量最大的目标 |
| `expiry-first` | 优先消耗即将过期、每小时剩余最多的额度 |
| `context-optimized` | 优先尝试已知上下文窗口最大的模型 |
| `cache-optimized` | 优先选可能持有 prompt 前缀缓存的账户 |
| `auto` | 16 因子 Auto-Combo 实时评分排序 |
| `fusion` | 并行查询多个模型并由裁判合成答案 |

> 其余策略（含 `weighted`、`round-robin`、`p2c`、`least-used`、`cost-optimized`、`auto/subscription`、`auto/thrifty`、`auto/chaos` 等）见官方 `docs/routing/AUTO-COMBO.md`。

### 5.2 上下文连续性与额度放大

- **交接**：`context-relay` 保序 + 切换时传对话摘要；Last-Known-Good（LKGP）在默认 `auto` 下粘住最近成功的供应商；另有持久化记忆与输出风格/自适应上下文预算。
- **额度放大**：13 引擎 token 压缩（RTK + Caveman 等），预设 Lite \~15% / Standard \~30% / Aggressive \~50% / Ultra \~75% / Stacked 78–95%，**同等免费额度下可完成更多轮 Agent 任务**。
- **物理边界待实测**：`context-relay` 在"首字节后上游失败"时的具体行为尚未从源码核实，P0 需实测并决定是否需要配合客户端重试策略（不要沿用 freellmapi 的断言）。

### 5.3 推荐 combo 模板

| 实例 | combo 名称 | 策略 | 目标顺序（示意，以实测为准） |
| --- | --- | --- | --- |
| 国内 | `workbuddy` | `context-relay` | 智谱 GLM → 魔搭 Qwen3/DeepSeek → 硅基流动/火山引擎（custom）→ 本地 Ollama |
| 海外（有合规网络时） | `workbuddy-intl` | `context-relay` | Google Gemini → Groq → Cerebras → OpenRouter `:free` |
| 速度优先 | `workbuddy-fast` | `fill-first` | 按 TTFT 排序的国内免费模型链 |

**具体主动切换阈值参数**：OmniRoute 通过 combo 策略与配额追踪实现，具体可调阈值需以 v3.8.56 的 `docs/reference/ENVIRONMENT.md` 与 `FEATURE_FLAGS.md` 为准，P0 核实后补入本节。

---

## 6. 三端交付与控制台

### 6.1 直接使用自带交付物

| 形态 | 交付方式 |
| --- | --- |
| **桌面客户端** | Releases 自带 Electron 应用：Windows `.exe`、macOS `.dmg`（Intel / Apple Silicon）、Linux `.AppImage` 与 `.deb`（x64 / arm64）；系统托盘 `omniroute serve --tray` |
| **macOS 菜单栏** | 社区 Tauri v2 应用 `OmniRouteTray`：`brew install --cask zoispag/tap/omniroute-tray`，监管服务常驻、一键重启、配额条与健康状态 |
| **Web 查看** | 内置 Dashboard（默认 `http://localhost:20128`）、`/dashboard/free-tiers` 实时免费额度页、67 种 UI 语言含中文；VPS 部署后浏览器访问 |
| **远程运维** | Remote mode CLI（scoped access token），本地 CLI 直接操作远端 OmniRoute；Redis 可选支持缓存、亲和性与多实例 |
| **告警与治理** | Webhook（含 `connection/auth_failed` 命名失败账号）、Budget Rules 每人消费上限、虚拟 Key 与共享池、资源紧张时优先拒绝后台请求 |

### 6.2 仅保留的少量自建部分（可选）

**薄多实例聚合层**：只有当团队需要在**一个界面同时查看多个远端 OmniRoute 实例**时才做。数据来自各实例 Dashboard/API，聚合总览与告警转发，不写凭据、不做路由，复杂度远低于原 Tauri 2 + React 全量控制台。安全约束同原方案 §7.1：区分「代理 Key」与「管理凭据」，Web 端只存内存态、不写 localStorage。

---

## 7. WorkBuddy 接入步骤

1. **安装与启动**（任选其一）：
   ```bash
   # npm（Node.js >=22.22.2 <23 或 >=24 <27）
   npm install -g --ignore-scripts --include=optional omniroute
   omniroute setup && omniroute doctor && omniroute serve

   # Docker
   docker run -d -p 20128:20128 -v omniroute-data:/app/data cheaperinference/omniroute:latest
   ```

   或直接安装对应平台的桌面客户端。
2. **连接免费 provider 并签发 Key**：打开 `http://localhost:20128` → Providers 连接已持有的免费账户与国内自定义端点 → API Keys 创建 OmniRoute Key。
3. **创建顺序链**：
   ```bash
   omniroute combo create workbuddy --strategy context-relay \
     --models "provider-a/model-1,provider-b/model-2,provider-c/model-3"
   ```
4. **配置 WorkBuddy**：设置 → 模型 → 添加模型 → 供应商选「自定义（OpenAI 兼容）」，Base URL 填 `http://127.0.0.1:20128/v1`，API Key 填 OmniRoute Key，模型 ID 填 `workbuddy`；**底部「辅助任务模型」一并切到该自定义模型**，否则摘要/记忆筛选仍消耗官方积分且不出现在用量统计中。
5. **快速自检**：
   ```bash
   curl http://127.0.0.1:20128/v1/chat/completions \
     -H "Authorization: Bearer YOUR_OMNIROUTE_KEY" \
     -H "Content-Type: application/json" \
     -d '{"model":"workbuddy","messages":[{"role":"user","content":"你好"}]}'
   ```

---

## 8. 安全、合规与风险缓解

| 项 | 要求 / 缓解 |
| --- | --- |
| 监听与鉴权 | 默认本地 `127.0.0.1`；公网部署用 hardened Compose / TLS / 隧道指南并启用虚拟 Key 与 master key 鉴权，不裸奔 |
| Radar 隐私 | 同步 opt-in；开启后 feed 服务可见 IP、首次发 GitHub token 验 Star、每次同步发用户 ID 与登录名；**不接收 prompt/响应/流量/凭据**。隐私敏感则关闭同步，只用随版本目录 |
| 单点维护 | 99% 人工提交来自一人，Reporadar "Caution"；**锁定版本 + 定期备份 **`~/.omniroute/`** 配置与数据库 + 保留可回退的上一版本** |
| 星数异常 | 两次增长波峰 + 19 颗被清除的星，整体判定自然增长；以功能压测而非星数决策 |
| ToS 合规 | 尊重 `tos: avoid` 默认排除；逐家核对免费层条款（评估用途、区域限制），不做密钥转售或规模化绕过限额 |
| 密钥与日志 | 用虚拟子 Key 隔离项目；导出配置/日志/截图打码；原方案 §8 的安全边界继续适用 |
| 工程复杂度 | README 约 23 万字符、22 策略 + 13 压缩引擎；先用 `omniroute setup` + `auto` 起步，再逐步启用命名 combo |

---

## 9. 实施路线图与验收

| 阶段 | 范围 | 验收标准 |
| --- | --- | --- |
| **P0（1 天）** | 安装 OmniRoute；连接 2\~3 家国内可直连免费 provider + Ollama；建 `workbuddy` combo；WorkBuddy 主模型与辅助模型接入；跑真实多步 Agent 任务 | 连续任务不出现 429 中断；流式 Tool Calling 与 JSON 输出正常；Dashboard 能看到实际应答模型 |
| **P1（2\~****3 天）** | 补齐国内自定义端点；按 5.3 模板编排顺序；启用 token 压缩；实测 `context-relay` 在首字节前后的切换行为；配置 Webhook 告警与 Budget Rules | 制造额度耗尽时正确切到下一顺位且上下文承接；告警能触发 |
| **P2（按需）** | 国内/海外双实例分区；可选薄多实例聚合层；可选验活脚本补齐国内厂商准入 | 全局视图可用；新增候选模型经过 SSE/Tool Calling/余额对账再入链 |
| **P3（按需）** | 三平台安装包分发策略、自动更新与配置备份回滚机制 | 团队可复现部署与恢复 |

**P0 关键实测清单**：

1. 给某 provider 设低额度或并发制造 429，观察是否切到下一顺位、是否传递对话摘要；
2. 首字节后人为中断上游，记录 `context-relay` 的实际表现，决定是否需要客户端重试；
3. 用不同压缩档位跑同一批长对话，核对工具调用参数与 JSON 格式是否漂移；
4. 记录实际可用厂商、ToS 结论与每日可用额度，回写团队文档。

---

## 10. 与原方案的差异摘要

| 模块 | 原方案（freellmapi） | 本方案（OmniRoute） |
| --- | --- | --- |
| 免费目录 | 自托管 Ed25519 签名目录 + PydanticAI 发现 Agent 替换 \$19/年目录 | Radar 实时目录免费；发现 Agent 降级为可选验活脚本 |
| 上下文交接 | 手工开 `FREELLMAPI_CONTEXT_HANDOFF=on_model_switch`，摘要 12 条/6,000 字符 | `context-relay` 策略 + 持久记忆 + 13 引擎压缩 |
| 顺序控制 | dnd-kit 拖拽 Fallback Chain + `PUT /api/fallback/routing` | `combo create` + 22 种策略 + Dashboard |
| 三端客户端 | 自建 Tauri 2 + React 统一前端 | 自带 Electron 桌面端 + Dashboard + macOS Tauri 菜单栏；薄聚合层可选 |
| 主要开发量 | 网关改造 + 发现 Agent + 三端控制台 | 配置编排 + 验活 + 可选薄聚合层 |

---

## 11. 参考来源

- [cheaper-inference/OmniRoute](https://github.com/cheaper-inference/OmniRoute)：`README.md`（v3.8.56 段落、22 种路由策略表、Radar 说明、安装与分发、压缩引擎、Webhook/Budget Rules）、[Reporadar 评估页](https://reporadar.ai/cheaper-inference/OmniRoute)
- 前序三份文档：《免费模型网关与多实例控制台技术方案》《需求全景与体验增强清单》《选型复核与方案修订建议》

> 所有 Star、Fork、Issue、最近提交与功能描述均来自上述实时检索；未核实的具体阈值参数已在文中标注"待 P0 核实"，不作臆测。
