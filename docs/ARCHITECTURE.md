# OmniRoute 智能流量调度平台 · 架构设计

> 状态：**待确认（v0.1）**。架构确认后按 [ROADMAP](ROADMAP.md) 分阶段实现。

## 1. 定位与目标

OmniRoute 是一个面向运营商业务的智能流量调度平台 POC，用于售前对外演示。

**要证明的只有一件事：我们能接住客户提出的任何奇葩路由需求。**

为此，演示需要做到：

- 规则全部配置化：几十种奇葩规则由 6 种基本单元组合而成，新需求不写代码。
- 客户现场出题：客户当场提需求，几十秒内配置生效，监控大屏验证。
- 每个数字都是真的：2000 个实例是 2000 个真实监听端口，QPS 是真实跑出来的。
- 每个请求都可解释：任意请求都能展开完整决策链，看清它为什么去了那台机器。

非目标：生产级性能和高可用、真实数据库、多网关集群部署。

## 2. 设计原则

1. **一条命令跑起来，断网也能演。** `make run` 或 `docker compose up` 启动全部组件，不依赖任何外部服务。
2. **决策引擎独立。** 决策引擎是一个纯函数式的库：输入请求上下文，输出目标和策略。演示版内嵌在网关里，生产落地时可包装成 gRPC 服务挂到 Envoy ext_proc 等外部扩展点上。
3. **配置与代码分离。** 规则、数据集、灰度发布、剧本都是 YAML / JSON 数据，由控制面管理并热更新。
4. **可观测优先。** 每个模块都上报追踪和事件，前端所有画面都来自真实数据。
5. **号码脱敏在源头完成。** 号码明文不离开网关；VIP 名单只存加盐哈希。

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
| 控制面 | `control` | 9090（API + 前端静态页 + WebSocket） | 规则、数据集、发布、剧本管理；冲突检测；配置推送 |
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

```yaml
id: vip-guarantee
name: VIP 号码保障
kind: route                    # route：路由型；modifier：修饰型
priority: 900
enabled: true
extract:
  msisdn:
    from: [header:X-MSISDN, jwt:phone, body:$.order.msisdn]
    normalize: msisdn_cn
match: 'msisdn in ds.vip_numbers'
action:
  target: { pool: vip }
  lb: p2c_ewma
  lane: vip
  skip: [canary, ratelimit]
policy:
  timeout: 3s
  retry: { max: 2, budget: 0.2, exclude_same_host: true }
fallback: { pool: default }
owner: 演示管理员
ttl: null
```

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
| 条件 | CEL 表达式（cel-go），规则发布时编译并做开销上限检查；正则只允许 RE2 |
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

```yaml
id: release-order-v2
service: order
baseline: { version: v1 }
canary:   { version: v2, pool: canary }
strategy:
  type: weight                 # weight / feature
  weight: 5                    # 百分比
  bucket_key: msisdn           # 确定性分桶：MurmurHash3(key + salt) % 100
  salt: r20261208
  exclude: ['msisdn in ds.vip_numbers']   # 灰度排除名单
auto_rollback:
  compare_with: baseline       # 与同时段基线对比，而不是绝对阈值
  error_rate_ratio: 2.0
  p99_ratio: 1.5
  min_samples: 200
  window: 30s
```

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
- observer 按秒聚合指标（按池、按实例、按规则的 QPS、错误率、P50 / P99），通过 WebSocket 推送给前端。
- 背景流量抽样保存完整追踪（默认 1%），业务仿真页发出的"主角请求"全量保存。
- 最近 10 分钟保存在内存环形缓冲区；事件和抽样追踪写入 SQLite，支持演示后回放。
- 可选导出 OTLP 到 Jaeger，供技术评审查看同一份数据。

## 12. 控制面

### 12.1 主要 API

| 方法 | 路径 | 说明 |
|---|---|---|
| GET/POST/PUT/DELETE | `/api/rules` | 规则管理 |
| POST | `/api/rules/dry-run` | 试跑 |
| POST | `/api/rules/replay-check` | 回放验证 |
| GET/PUT | `/api/datasets/{name}` | 数据集 |
| GET/PUT | `/api/releases/{id}` | 灰度发布 |
| GET/POST | `/api/config/versions` | 配置版本、回滚 |
| POST | `/api/faults` | 故障注入（转发到模拟集群） |
| PUT | `/api/loadgen` | 调整流量 |
| GET | `/api/scenarios` | 剧本列表 |
| POST | `/api/scenarios/{id}/next` | 执行剧本下一步 |
| GET | `/api/templates` | 规则模板库 |
| WS | `/ws/config` | 网关订阅配置增量 |

### 12.2 配置推送

网关启动时拉取全量配置，之后通过 WebSocket 接收增量。规则表和实例表分开推送；实例变化不重建规则索引。

## 13. 剧本编排

每个剧本是一个 YAML 文件，由若干步骤组成，讲解者点"下一步"逐步执行：

```yaml
id: s1-vip-guarantee
title: VIP 号码保障
steps:
  - say: 当前所有流量正常，默认池 1800 台实例健康
    focus: [topology, kpi]
  - say: 给默认池注入 50% 错误，并开启全局限流
    actions:
      - fault: { selector: 'pool == "default"', error_rate: 0.5 }
      - rule:  { enable: global-ratelimit }
    focus: [topology, timeline]
  - say: 普通用户办理，请求失败或被限流
    actions:
      - persona: normal
      - submit: order
  - say: 切换为 VIP 号码办理，全程保持 VIP 路径，办理成功
    actions:
      - persona: vip
      - submit: order
    focus: [request-trace]
  - say: 恢复现场
    actions: [ { reset: all } ]
```

9 个剧本：VIP 号码保障、灰度自动回滚、灰故障自愈、按地市割接、爬虫进蜜罐、扩缩容不抖动、规则冲突拦截、请求决策链、客户现场出题。

## 14. 前端（omniroute-console）

一个 Vue3 单页应用，三个入口：

| 路由 | 页面 | 主要内容 |
|---|---|---|
| `/console` | 控制台 | 规则列表与编辑（表单 + CEL）、模板库、试跑、回放验证、灰度操作、数据集、配置版本、剧本控制 |
| `/screen` | 监控大屏 | 剧本进度、KPI、2000 实例热力图、规则流量分布、灰度对比曲线、实时决策链、事件时间线 |
| `/stage` | 分屏主舞台 | 左：业务仿真页（身份切换、办理）；右：四层链路视图（浏览器 → 负载均衡 → 应用服务器池 → 数据库）与单请求慢动作 |

技术：Vue3 + Vite + TypeScript，图表用 ECharts，链路动画用 Canvas。构建产物嵌入 Go 可执行文件（`embed`），由控制面提供。

## 15. 技术选型

| 用途 | 选型 |
|---|---|
| 语言 | Go 1.24 |
| HTTP | 标准库 `net/http`（含 1.22 路由模式）、`httputil.ReverseProxy` |
| 规则表达式 | `github.com/google/cel-go` |
| 配置 | `gopkg.in/yaml.v3` |
| 存储 | `modernc.org/sqlite`（纯 Go，免 cgo，便于跨平台编译） |
| WebSocket | `github.com/coder/websocket` |
| 哈希 | MurmurHash3（分桶）、Maglev（自实现） |
| 前端 | Vue3、Vite、TypeScript、ECharts |
| 部署 | 单一可执行文件；`docker compose` 可选 |

## 16. 目录结构

```
omniroute/
├── cmd/omniroute/        # 唯一入口，子命令：all / gateway / control / sim / loadgen / observer
├── pkg/
│   ├── decision/         # 决策引擎（独立、可复用）
│   ├── rules/            # 规则模型、CEL 编译、冲突检测、回放
│   ├── extract/          # 提取器与归一化
│   ├── dataset/          # 数据集
│   ├── lb/               # 负载均衡算法
│   ├── resilience/       # 熔断、重试预算、对冲
│   ├── release/          # 灰度发布与自动回滚
│   ├── trace/            # 追踪与事件模型、上报客户端
│   └── config/           # 配置模型与推送协议
├── internal/
│   ├── gateway/          # 数据面网关
│   ├── control/          # 控制面与剧本编排
│   ├── sim/              # 模拟集群与模拟数据库
│   ├── loadgen/          # 流量发生器
│   └── observer/         # 观测汇聚
├── configs/              # 初始规则、数据集、发布、实例拓扑
├── scenarios/            # 9 个剧本
├── templates/            # 规则模板库
├── web/                  # Vue3 前端
├── deploy/               # docker-compose
└── docs/                 # 文档
```

## 17. 安全与脱敏

- 号码在网关提取后立即生成脱敏形式（`138****1234`），只有脱敏形式进入追踪和日志。
- VIP 名单在控制面存储为加盐哈希；网关按哈希比对。
- 控制面 API 演示环境默认只监听本机。

## 18. 待确认事项

1. 模块划分、端口规划、单一可执行文件的方式是否认可。
2. 规则模型的两类规则（路由型 / 修饰型）与求值顺序是否认可。
3. 实例池的划分（2000 台的分配）是否合适。
4. 9 个剧本是否需要调整。
