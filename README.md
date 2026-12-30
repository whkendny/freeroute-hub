# README-FreeRouteHub

# FreeRoute Hub

![Status](assets/IMqTaM9vUTr9QUrm4mmIdt.svg)

> **让免费模型额度「用不完」：自动发现免费额度、按自定义顺序无缝接力、上下文尽量不丢，用一个 OpenAI 兼容接口同时喂给 WorkBuddy、飞书/豆包工作伙伴、开源 Agent、A2A 与 DeepSeek Harness。**

**仓库名**：`freeroute-hub` ｜ **产品展示名**：FreeRoute Hub ｜ **基座**：[cheaper-inference/OmniRoute](https://github.com/cheaper-inference/OmniRoute)（MIT）

> 本文件是 `freeroute-hub` 仓库根 `README.md` 的草稿。当前处于**产品设计与规格冻结、待 P0 实测**阶段，尚未生成或运行自研代码，不宣称编译或测试通过；上方徽章为静态说明徽章，不代表 CI 状态。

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
| WorkBuddy | ✅ 已验证路径 | 主模型与底部「辅助任务模型」都要指向网关，否则摘要/记忆筛选仍消耗官方积分 |
| 开源 Agent | ✅ | 四协议直连，MCP Server 129 工具，39 个 CLI/agent 集成 |
| DeepSeek Harness (`dsh`) | ✅ core 级 | `omniroute launch deepseek` 一键拉起；需 Node ≥ 24.9.0、上下文 ≥ 98,304；compat 开关必测 |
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

- 免费层无 SLA，头部模型日额度耗尽后整体能力会降级；各上游免费层 ToS 仍需逐家核对，项目内 `tos: avoid` 渠道不得纳入路由链。
- 「无缝」仅指首字节前无感切换；长任务仍依赖客户端回传完整对话历史，`context-relay` 摘要是兜底而非完整记忆。
- 无合规跨境网络时，稳定可跑的主要是国内可直连厂商 + 本地 Ollama 兜底；海外实例需独立分区部署。
- **待实测回写**：`context-relay` 首字节后中断表现、WorkBuddy 是否透传稳定 `x-session-id`、豆包是否允许自定义公网 URL、OmniRoute 是否识别 `x-deepseek-harness-session-id` 为 sessionKey。

## 许可证

MIT（与基座 OmniRoute 一致）。本仓库为方案与薄层配置集合，上游网关的协议与条款以各自 LICENSE 为准。
