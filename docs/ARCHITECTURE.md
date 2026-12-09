# OmniRoute 智能流量调度平台 · 架构设计

> 状态：**v0.2，已确认**。实现进度见 [ROADMAP](ROADMAP.md)。

## 1. 定位与目标

OmniRoute 是一个面向运营商业务的智能流量调度平台 POC，用于对外演示。

**要证明的只有一件事：我们能接住客户提出的任何奇葩路由需求。**

为此，演示需要做到：

- 规则全部配置化：几十种奇葩规则由 6 种基本单元组合而成，新需求不写代码。
- 客户现场出题：客户当场提需求，约 1 分钟完成配置、验证和发布，发布后 1 秒内生效，监控大屏验证。
- 每个数字都是真的：2000 个实例是 2000 个真实监听端口，QPS 是真实跑出来的。
- 每个请求都可解释：任意请求都能展开完整决策链，看清它为什么去了那台机器。

非目标：生产级性能和高可用、真实数据库、多网关集群部署。

## 2. 设计原则

1. **一条命令跑起来，断网也能演。** `make run` 或 `docker compose up` 启动全部组件，不依赖任何外部服务。
2. **决策引擎独立。** 决策引擎是一个纯函数式的库：输入请求上下文，输出目标和策略。演示版内嵌在网关里，生产落地时可包装成 gRPC 服务挂到 Envoy ext_proc 等外部扩展点上。
3. **配置与代码分离。** 规则、数据集、灰度发布、剧本都是 JSON 数据，由控制面管理并热更新。
4. **零第三方依赖。** 后端只用 Go 标准库：表达式引擎、一致性哈希、哈希算法都自行实现，便于审计，也能在离线环境直接编译。
5. **可观测优先。** 每个模块都上报追踪和事件，前端所有画面都来自真实数据。
6. **号码脱敏在源头完成。** 号码明文不离开网关；VIP 名单只存加盐哈希。

## 3. 总体架构

```mermaid
flowchart LR
    subgraph Web["omniroute-console（Vue3）"]
        C1[控制台]
        C2[监控大屏]
        C3[业务仿真页]
    end

    LG[omniroute-loadgen<br/>流量发生器]
    GW[omniroute-gateway<br/>数据面网关<br/>内嵌决策引擎]
    CP[omniroute-control<br/>控制面 + 剧本编排]
    SIM[omniroute-sim<br/>2000 个应用实例<br/>+ 模拟数据库]
    OB[omniroute-observer<br/>观测汇聚]

    C3 -- 办理请求 --> GW
    LG -- 背景流量 --> GW
    GW -- 转发 / 镜像 --> SIM
    C1 -- 规则 / 剧本操作 --> CP
    CP -- 配置增量推送 --> GW
    CP -- 故障注入 --> SIM
    CP -- 流量控制 --> LG
    GW -- 追踪 / 事件 --> OB
    SIM -- 追踪 / 指标 --> OB
    CP -- 事件 --> OB
    OB -- 实时推送 --> C2
    OB -- 实时推送 --> C1
```

## 4. 模块与端口

所有模块编译成**一个可执行文件** `omniroute`，用子命令启动单个模块；`omniroute all` 在一个进程内启动全部模块，方便笔记本演示。

| 模块 | 子命令 | 端口 | 职责 |
|---|---|---|---|
| 数据面网关 | `gateway` | 8080 业务入口；8081 管理 | 请求流水线、负载均衡、弹性策略、追踪上报 |
| 控制面 | `control` | 9090（API + 前端静态页 + SSE 推送） | 规则、数据集、发布、剧本管理；冲突检测；配置推送 |
| 模拟集群 | `sim` | 20000–21999 应用实例；9200 管理 | 2000 个应用实例、模拟数据库、故障注入 |
| 流量发生器 | `loadgen` | 9300 管理 | 按角色产生背景流量 |
| 观测汇聚 | `observer` | 9400 | 收集追踪与事件、聚合指标、实时推送、回放 |
| 前端 | — | 由控制面在 9090 提供 | 控制台、监控大屏、业务仿真页 |

浏览器只需要访问 `http://localhost:9090`。

## 5. 请求处理流水线（网关）

```mermaid
flowchart LR
    A[接收请求] --> B[提取<br/>构建请求上下文]
    B --> C[匹配<br/>按优先级求值规则]
    C --> D[目标解析<br/>确定候选实例集合]
    D --> E[负载均衡<br/>选出一个实例]
    E --> F[弹性策略<br/>超时 / 重试 / 对冲]
    F --> G[转发 / 镜像]
    G --> H[追踪上报]
```

### 5.1 请求上下文

提取阶段把请求整理成统一的上下文，供规则表达式使用：

| 字段 | 说明 | 来源示例 |
|---|---|---|
| `req.method` / `req.path` / `req.host` | 基本信息 | 请求行 |
| `req.header` / `req.query` / `req.cookie` | 原始键值 | 请求 |
| `req.body` | 按需解析的 JSON（仅在规则引用时解析） | 请求体 |
| `msisdn` | 归一化后的号码 | header / JWT / 请求体 |
| `city` / `province` | 归属地 | 号段表查询 |
| `channel` | 渠道：营业厅、APP、客服、代理商 | header |
| `client.version` | 客户端版本 | User-Agent / header |
| `tenant` | 租户 / 集团客户编码 | JWT / header |
| `persona` | 演示用身份标记 | 仿真页 / 流量发生器 |
| `now` | 当前时间（剧本可加速或冻结） | 时钟 |
| `ds.<名称>` | 数据集引用 | 控制面下发 |

### 5.2 决策引擎接口

```go
// pkg/decision
type Engine interface {
    Decide(ctx *RequestContext) *Decision
}

type Decision struct {
    MatchedRules []RuleHit   // 命中的所有规则（含修饰型）
    Target       TargetSpec  // 目标池 / 标签选择器 / 指定实例
    LB           string      // 负载均衡算法
    Policy       Policy      // 超时、重试、对冲、熔断参数
    Lane         string      // 泳道标签
    Mirror       *MirrorSpec // 镜像
    Fault        *FaultSpec  // 故障注入
    Trace        []Step      // 决策过程的每一步，用于解释
}
```

## 6. 规则模型（核心）

一条规则由 6 种基本单元组合而成：**提取器、数据集、条件、动作、目标选择器、弹性策略**。

### 6.1 规则示例

```json
{
  "id": "vip-guarantee",
  "name": "VIP 号码保障",
  "kind": "route",
  "priority": 900,
  "enabled": true,
  "match": "msisdn in ds.vip_numbers",
  "action": {
    "target": { "pool": "vip" },
    "lb": "p2c_ewma",
    "lane": "vip",
    "skip": ["ratelimit", "fault", "canary", "mirror"]
  },
  "policy": { "timeout_ms": 3000, "retry": { "max": 2, "on_5xx": true, "budget": 0.5 } },
  "fallback": { "pool": "default" }
}
```

号码从哪里取、如何归一化，由全局的字段定义（`configs/fields.json`）统一描述，规则里直接引用字段名：

```json
{ "name": "msisdn", "from": ["header:X-MSISDN", "jwt:phone", "query:msisdn", "body:order.msisdn"],
  "normalize": "msisdn_cn", "sensitive": true }
```

条件表达式示例：

| 需求 | 条件 |
|---|---|
| VIP 号码 | `msisdn in ds.vip_numbers` |
| 苏州营业厅渠道 | `city == '苏州' && channel == 'hall'` |
| 5.0 以下老客户端 | `client_version != '' && ver(client_version) < ver('5.0.0')` |
| 疑似爬虫 | `ua.matches('(?i)(python-requests\|scrapy\|bot)')` |
| 5% 号码灰度 | `bucket(msisdn, 'r20261208') < 5` |
| 大额订单 | `body.order.amount >= 1000000` |
| 内网来源 | `in_cidr(req.ip, '10.0.0.0/8')` |
| 夜间批处理时段 | `now.hour >= 1 && now.hour < 5` |

### 6.2 两类规则与求值顺序

- **修饰型（modifier）**：打标签、镜像、故障注入、泳道、限流等。所有命中的修饰型规则**叠加生效**。
- **路由型（route）**：决定目标。按优先级从高到低求值，**命中第一条即停止**。都不命中时走默认路由。

优先级分段管理：

| 区间 | 用途 |
|---|---|
| 1000–1999 | 系统级（维护窗口、全局熔断） |
| 800–999 | 安全与保障（VIP、蜜罐、合规围栏） |
| 100–799 | 业务规则 |
| 0–99 | 默认与兜底 |

### 6.3 六种基本单元

| 单元 | 内容 |
|---|---|
| 提取器 | 来源：`header`、`query`、`cookie`、`jwt`、`body`（JSONPath）、`path` 段；归一化：`msisdn_cn`、`lower`、`trim`；派生：号段查归属地、携转库查询 |
| 数据集 | 名单（集合）、映射表（键→值）、号段表（前缀→属性）。单独版本化、热更新；VIP 名单只存加盐哈希 |
| 条件 | CEL 风格表达式（自研解释器，见 `pkg/expr`），发布时编译并检查节点数上限；正则使用 RE2（线性时间） |
| 动作 | `target`、`split`（按权重或哈希分桶）、`mirror`、`fault`、`lane`、`tag`、`skip`、`reject`、`tarpit`（蜜罐） |
| 目标选择器 | 指定实例（`instance`）、池（`pool`）、标签表达式（`selector`）、动态计算（从上下文或映射表算出实例） |
| 弹性策略 | 超时、重试（次数 + 预算 + 排除上次实例）、对冲（超过 P95 后并发第二个请求）、熔断参数 |

### 6.4 规则治理

- **试跑**：输入一个模拟请求，返回完整决策过程，不影响真实流量。
- **回放验证（冲突检测）**：新规则生效前，用最近 1 万条真实请求的上下文重放，报告：去向改变的请求数、被完全遮蔽（再也匹配不到）的规则、受影响的池子。
- **版本与回滚**：每次发布产生一个配置版本，可一键回滚到任意版本。
- **有效期**：临时规则必须设 TTL，到期自动失效。
- **模板库**：常见奇葩规则做成模板，现场出题时选模板改参数即可。

## 7. 目标解析与负载均衡

### 7.1 实例池

| 池 | 实例数 | 用途 |
|---|---|---|
| default | 1800 | 默认池，分布在 az1 / az2 / az3 |
| newsys | 100 | 割接新系统 |
| vip | 40 | VIP 保障池 |
| legacy | 30 | 老客户端兼容池 |
| canary | 20 | 灰度版本 |
| honeypot | 10 | 蜜罐（假数据） |
| **合计** | **2000** | |

每个实例带标签：`pool`、`zone`、`version`、`machine`。目标选择器既可以按池，也可以按任意标签表达式选。

### 7.2 负载均衡算法

| 算法 | 场景 |
|---|---|
| `p2c_ewma`（默认） | 随机选两个实例，挑 EWMA 延迟 × 在途请求数更低的，自动绕开变慢的节点 |
| `maglev` | 一致性哈希，按号码、会话等键保持亲和 |
| `bounded_hash` | 带负载上限的一致性哈希，避免热点 |
| `round_robin` / `random` | 对照组，用于剧本中展示差距 |

### 7.3 健康管理

以**被动熔断**为主：按实例统计连续错误和超时比例，超过阈值即摘除一段时间，之后半开试探恢复。模拟集群的健康状态不提供给网关（网关只能从真实请求结果判断），保证"灰故障自愈"是真实发生的。

## 8. 灰度发布

```json
{
  "id": "order-v2",
  "name": "订单服务 v2 灰度",
  "baseline_pool": "default",
  "canary_pool": "canary",
  "canary_version": "v2",
  "strategy": {
    "type": "weight",
    "weight": 5,
    "bucket_key": "msisdn",
    "salt": "r20261208",
    "exclude": "msisdn in ds.vip_numbers"
  },
  "auto_rollback": {
    "enabled": true,
    "error_rate_ratio": 3,
    "min_error_rate": 0.03,
    "p99_ratio": 2,
    "min_samples": 60,
    "window_s": 20
  },
  "status": "running"
}
```

- 作用方式：路由规则确定目标池之后，如果目标池是某个进行中灰度的基线池，就按策略决定是否改投灰度池。路由规则可以用 `skip: ["canary"]` 豁免灰度。
- 策略：`weight` 按比例（确定性分桶 `MurmurHash3(key + salt) % 100`，同一号码在同一批次里始终落在同一版本，换盐即换一批用户）；`feature` 按条件表达式。
- 状态：`running` 进行中、`paused` 暂停、`rolled_back` 已回滚、`promoted` 已全量。
- 自动回滚：控制面每 2 秒对比灰度池与基线池同一时间窗口的错误率和 P99，并要求最小样本量，避免小流量下误判。触发后比例归零、记录原因、发出事件。

泳道：命中灰度的请求带上 `x-lane` 头，模拟集群内的下游调用按泳道优先选同版本实例，没有灰度版本时回退基线但继续透传泳道标。

## 9. 模拟集群

- **应用实例**：一个进程监听 2000 个端口（20000–21999），每个实例有独立的延迟分布、错误率、在途请求计数。
- **业务接口**（所有实例相同）：

| 接口 | 类型 | 说明 |
|---|---|---|
| `GET /api/package/list` | 读 | 查询套餐 |
| `POST /api/order/submit` | 写 | 办理套餐 |
| `GET /api/bill/query` | 读 | 查询账单 |
| `GET /api/user/profile` | 读 | 用户信息 |

- **模拟数据库**：进程内的主库、从库 ×2、影子库四个节点，各自有延迟和健康状态。读请求走从库，写请求走主库，带压测标记的请求走影子库。每次访问产生一个数据库层追踪段。
- **扩缩容**：`POST /api/scale`，如 `{"pool":"default","delta":500}`。扩容时监听新端口，缩容时优雅下线序号最大的实例；拓扑版本递增，控制面同步后推送给网关。
- **故障注入**（由控制面调用 `:9200`）：对单个实例、按标签选中的一批实例或数据库节点，注入延迟、错误率、宕机（拒绝连接）、恢复。
- **响应头**：`X-OmniRoute-Instance`、`X-OmniRoute-DB`，供业务仿真页显示"本次由哪台实例处理、数据来自哪个库"。

## 10. 流量发生器

按角色配置背景流量：

| 角色 | 特征 |
|---|---|
| 普通用户 | 随机号码，读多写少 |
| VIP 号码 | 来自 VIP 名单 |
| 老客户端 | 低版本 User-Agent |
| 爬虫 | 异常 UA、高频、无 Cookie |
| 大客户 | 带租户编码 |
| 压测流量 | 带压测标记，应进影子库 |

总速率和各角色占比可在运行时调整（默认 500 QPS，可调到笔记本能承受的上限）。

## 11. 观测

### 11.1 数据格式

```jsonc
// 追踪段
{ "trace_id": "...", "span_id": "...", "parent_id": "...",
  "layer": "gateway | app | db", "component": "omniroute-gateway",
  "instance": "default-az1-0412", "start_ms": 0, "duration_ms": 12,
  "status": "ok | error | timeout",
  "attrs": { "rule": "vip-guarantee", "msisdn_masked": "138****1234", "persona": "vip" },
  "steps": [ /* 决策过程，仅网关段 */ ] }

// 事件
{ "ts": 0, "type": "rule_published | rollback | fault_injected | circuit_open | scenario_step | release_changed",
  "payload": { } }
```

### 11.2 处理方式

- 各模块批量上报到 observer（HTTP `POST /v1/ingest`）。
- 追踪 ID 由业务仿真页 / 流量发生器生成（W3C `traceparent`），各层透传。
- observer 按秒聚合指标（按池、按实例、按规则的 QPS、错误率、P50 / P99），通过 SSE 推送给前端。
- 背景流量抽样保存完整追踪（默认 1%），业务仿真页发出的"主角请求"全量保存，并单独推送给前端。
- 被动熔断事件每 5 秒汇总一次，避免大面积故障时刷屏。
- 最近 10 分钟的秒级指标和最近 5000 条完整链路保存在内存中；事件追加写入 `data/events.jsonl`，支持演示后回放。
- 可选导出 OTLP 到 Jaeger，供技术评审查看同一份数据。

## 12. 控制面

### 12.1 主要 API

| 方法 | 路径 | 说明 |
|---|---|---|
| GET/POST/PUT/DELETE | `/api/rules`、`/api/rules/{id}` | 规则管理 |
| POST | `/api/rules/{id}/enable`、`disable` | 启用、停用规则 |
| POST | `/api/validate` | 校验条件表达式 |
| POST | `/api/dry-run` | 试跑：用模拟请求走一遍决策，可带未保存的规则 |
| POST | `/api/replay-check` | 回放验证：用最近 5000 条真实请求重放候选规则 |
| GET | `/api/templates` | 规则模板库 |
| POST | `/api/templates/{id}/render` | 用参数渲染模板，得到一条规则 |
| GET/PUT | `/api/datasets/{name}` | 数据集 |
| POST | `/api/datasets/{name}/items` | 增删名单条目（加盐哈希名单由控制面负责哈希） |
| GET/POST | `/api/releases` | 灰度发布列表、新建 |
| POST | `/api/releases/{id}/weight` | 调整灰度比例 |
| POST | `/api/releases/{id}/pause`、`resume`、`rollback`、`promote` | 暂停、恢复、回滚、全量 |
| GET | `/api/versions` | 配置版本历史 |
| POST | `/api/versions/{v}/rollback` | 回滚到某个版本 |
| GET | `/api/topology` | 当前实例拓扑 |
| GET | `/api/scenarios` | 剧本列表（阶段三） |
| POST | `/api/scenarios/{id}/next` | 执行剧本下一步（阶段三） |
| — | `/obs/*`、`/gw/*`、`/gwadmin/*`、`/sim/*`、`/loadgen/*` | 转发到观测、网关、网关管理、模拟集群、流量发生器 |
| GET (SSE) | `/api/config/stream` | 网关订阅配置推送 |

### 12.2 配置推送

网关通过 SSE 订阅控制面：连接时收到全量配置和拓扑，之后每次变化再推送。配置和实例表分开推送；实例变化不重建规则索引，并沿用实例的实时统计。

## 13. 剧本编排

每个剧本是一个 JSON 文件，由若干步骤组成，讲解者点"下一步"逐步执行：

```json
{
  "id": "s1-vip-guarantee",
  "title": "VIP 号码保障",
  "steps": [
    { "say": "当前所有流量正常，默认池 1800 台实例健康", "focus": ["topology", "kpi"] },
    { "say": "给默认池注入 50% 错误，并开启全局限流",
      "actions": [
        { "fault": { "selector": "pool == 'default'", "error_rate": 0.5 } },
        { "rule": { "enable": "global-ratelimit" } }
      ],
      "focus": ["topology", "timeline"] },
    { "say": "普通用户办理，请求失败或被限流", "actions": [ { "persona": "normal" }, { "submit": "order" } ] },
    { "say": "切换为 VIP 号码办理，全程保持 VIP 路径，办理成功",
      "actions": [ { "persona": "vip" }, { "submit": "order" } ], "focus": ["request-trace"] },
    { "say": "恢复现场", "actions": [ { "reset": "all" } ] }
  ]
}
```

9 个剧本：VIP 号码保障、灰度自动回滚、灰故障自愈、按地市割接、爬虫进蜜罐、扩缩容不抖动、规则冲突拦截、请求决策链、客户现场出题。

## 14. 前端（omniroute-console）

一个 Vue3 单页应用，三个入口：

| 路由 | 页面 | 主要内容 |
|---|---|---|
| `/stage` | 演示主舞台 | 左：业务仿真页（身份切换、办理）；右上：四层链路光流图（用户终端 → 网关 → 应用服务器池 → 数据库，光点按流量类型着色）；右下：单请求慢动作；底部：剧本控制条 |
| `/screen` | 监控大屏 | 剧本进度与讲解词、KPI、2000 实例热力图、规则命中、灰度对比、流量构成与事件标记、实时决策链、事件时间线 |
| `/console/*` | 控制台 | 路由规则、现场出题、灰度发布、数据集、故障与流量、配置版本、演示剧本 |

视觉：大屏和主舞台用深色（深海蓝底），控制台用浅色。颜色只承载信息，全站统一：青色为普通流量、琥珀金为 VIP、紫罗兰为灰度、珊瑚红为错误、薄荷绿为健康。

技术：Vue3 + Vite + TypeScript，图表用 ECharts，链路动画用 Canvas。构建产物嵌入 Go 可执行文件（`embed`），由控制面提供。前端只访问控制面一个地址，控制面把 `/obs/*`、`/gw/*`、`/sim/*`、`/loadgen/*` 转发给对应组件。

## 15. 技术选型

| 用途 | 选型 |
|---|---|
| 语言 | Go 1.22+，**后端零第三方依赖** |
| HTTP | 标准库 `net/http`（含 1.22 路由模式） |
| 规则表达式 | 自研 CEL 风格解释器（`pkg/expr`）：只求值无副作用、节点数上限、RE2 正则 |
| 配置与持久化 | JSON 文件（`configs/` 初始配置，`data/` 运行状态与版本历史） |
| 推送 | Server-Sent Events（控制面 → 网关、观测 → 前端） |
| 哈希 | MurmurHash3（分桶）、Maglev、带负载上限的一致性哈希、加盐 SHA-256（名单），均自行实现 |
| 前端 | Vue3、Vite、TypeScript、ECharts |
| 部署 | 单一可执行文件，`make run` 一条命令启动 |

## 16. 目录结构

```
omniroute/
├── cmd/omniroute/        # 唯一入口，子命令：all / gateway / control / sim / loadgen / observer
├── pkg/
│   ├── decision/         # 决策引擎（独立、可复用）
│   ├── extract/          # 提取器与归一化
│   ├── dataset/          # 数据集
│   ├── lb/               # 负载均衡算法
│   ├── resilience/       # 熔断、重试预算、对冲
│   ├── expr/             # 规则条件表达式引擎
│   ├── hashx/            # MurmurHash3、加盐哈希
│   ├── trace/            # 追踪与事件模型、上报客户端
│   └── config/           # 配置模型
├── internal/
│   ├── gateway/          # 数据面网关
│   ├── control/          # 控制面与剧本编排
│   ├── sim/              # 模拟集群与模拟数据库
│   ├── loadgen/          # 流量发生器
│   ├── observer/         # 观测汇聚
│   └── httpx/            # JSON、SSE 等公共工具
├── configs/              # 初始规则、数据集、发布、实例拓扑
├── scenarios/            # 9 个剧本（阶段三）
├── templates/            # 规则模板库（阶段三）
├── web/                  # Vue3 前端
├── deploy/               # docker-compose
└── docs/                 # 文档
```

## 17. 安全与脱敏

- 号码在网关提取后立即生成脱敏形式（`138****1234`），只有脱敏形式进入追踪和日志。
- VIP 名单在控制面存储为加盐哈希；网关按哈希比对。
- 控制面 API 演示环境默认只监听本机。

## 18. 已实现的关键数据（阶段一，开发环境实测）

| 指标 | 数值 |
|---|---|
| 2000 个实例启动耗时 | 约 0.1 秒 |
| 单条规则条件求值 | 约 0.5 微秒 |
| 一次完整决策（10 条规则 + 字段提取） | 约 4 微秒 |
| 默认背景流量下业务 P99 | 约 50 毫秒（不含蜜罐故意拖慢的流量） |

以上为开发环境数据，演示前需在演示用笔记本上重新实测。
