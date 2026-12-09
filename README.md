# OmniRoute 智能流量调度平台

OmniRoute 是一个面向运营商业务的智能流量调度平台 POC：支持任意规则路由、灰度发布和各类奇葩路由（如 VIP 号码保障、爬虫送入蜜罐、按地市割接），后端模拟 2000 个应用实例，配有控制台、监控大屏和分屏演示主舞台。

**核心理念：几十种奇葩路由规则由 6 种基本单元（提取器、数据集、条件、动作、目标选择器、弹性策略）组合而成，新需求只改配置，不写代码。**

- 后端只用 Go 标准库，零第三方依赖
- 单一可执行文件，一条命令启动全部组件
- 2000 个实例是 2000 个真实监听端口，所有指标都来自真实请求

![演示主舞台](docs/images/stage.jpg)

## 快速开始

需要 Go 1.22 或更高版本。前端已经预先构建并嵌入在仓库里，不需要安装 Node.js。

```bash
make run
```

浏览器打开 http://127.0.0.1:9090 ，有三个入口：

| 页面 | 地址 | 用途 |
|---|---|---|
| 演示主舞台 | `/stage` | 左边办理业务，右边看这一个请求穿过网关、应用服务器和数据库；底部按剧本推进讲解 |
| 监控大屏 | `/screen` | 2000 个实例的实时热力图、规则命中、灰度对比、实时决策链和事件时间线，适合投到会议室大屏 |
| 控制台 | `/console` | 管理规则、灰度、数据集和版本，注入故障、扩缩容，现场出题 |

建议演示时用两个浏览器窗口：主舞台放在讲解者面前，监控大屏投到大屏幕。在主舞台底部选择剧本，按「下一步」或空格键推进，大屏会同步显示剧本进度并聚焦相关面板。

## 9 个演示剧本

| 剧本 | 讲什么 |
|---|---|
| VIP 号码保障 | 故障和限流同时发生时，VIP 号码依然畅通 |
| 灰度自动回滚 | 灰度新版本出问题，几秒内自动回滚，无需人工介入 |
| 灰故障自愈 | 实例没挂但变慢，传统健康检查发现不了，流量自动绕开 |
| 按地市割接 | 一次操作把一个地市切到新系统，有问题一键切回 |
| 爬虫进蜜罐 | 识别爬虫后不直接封禁，静默送到假数据池，消耗对方成本 |
| 扩缩容不抖动 | 500 台实例同时上下线，路由不重建，延迟平稳 |
| 规则冲突拦截 | 发布前用真实流量回放，提前发现新规则会截走哪些请求（剧本自动执行回放，结论显示在主舞台和大屏） |
| 请求决策链 | 任何一个请求，都能说清楚它为什么去了那台机器 |
| 客户现场出题 | 客户当场提需求，选模板、填参数、验证、发布，约 1 分钟上线；发布后 1 秒内生效 |

![监控大屏](docs/images/screen.jpg)

![现场出题](docs/images/console-live.jpg)

## 用命令行体验

注意 `curl` 默认的 User-Agent 会被爬虫规则识别并送进蜜罐，所以这里显式指定：

```bash
# 普通用户
curl -A Mozilla -i http://127.0.0.1:8080/api/package/list -H 'X-MSISDN: 13810010001'

# VIP 号码（+86 格式也能识别），走 VIP 保障池
curl -A Mozilla -i -X POST http://127.0.0.1:8080/api/order/submit -H 'X-MSISDN: +86 139-0000-0003' -d '{}'

# 苏州号码，已割接到新系统
curl -A Mozilla -i http://127.0.0.1:8080/api/user/profile -H 'X-MSISDN: 13910020007'

# 爬虫，被静默送进蜜罐
curl -i http://127.0.0.1:8080/api/package/list
```

响应头里的 `X-OmniRoute-Rule`、`X-OmniRoute-Pool`、`X-OmniRoute-Instance`、`X-OmniRoute-DB` 显示了这次请求命中的规则和去向；`X-OmniRoute-Trace` 可以用来查询完整链路：

```bash
curl http://127.0.0.1:9090/obs/api/traces/<trace_id>
```

## 常用接口

| 接口 | 说明 |
|---|---|
| `GET /api/rules` | 规则列表 |
| `POST /api/rules/{id}/enable`、`/disable` | 启用 / 停用规则（立即推送到网关） |
| `POST /api/dry-run` | 试跑：用模拟请求走一遍决策，可带上未保存的规则 |
| `POST /api/datasets/{name}/items` | 增删名单条目，如 `{"add":["南京"]}` |
| `POST /api/replay-check` | 回放验证：新规则会让多少真实流量改变去向 |
| `GET /api/templates`、`POST /api/templates/{id}/render` | 规则模板库 |
| `POST /api/releases/{id}/weight` | 调整灰度比例，如 `{"weight":10}` |
| `GET /api/versions`、`POST /api/versions/{v}/rollback` | 配置版本与回滚 |
| `POST /sim/api/faults` | 故障注入，如 `{"selector":"pool == 'default' && zone == 'az1'","error_rate":1}` |
| `POST /sim/api/faults/reset` | 恢复全部故障 |
| `POST /sim/api/scale` | 扩缩容，如 `{"pool":"default","delta":500}` |
| `PUT /loadgen/api/loadgen` | 调整背景流量，如 `{"qps":800}` |
| `GET /obs/api/summary?window=10` | 最近 10 秒的汇总指标 |
| `GET /obs/api/stream` | 实时指标与事件流（SSE） |

以上地址都以 `http://127.0.0.1:9090` 为前缀。

## 文档

- [架构设计](docs/ARCHITECTURE.md)
- [实施路线](docs/ROADMAP.md)

## 开发

```bash
make test    # 运行全部测试
make build   # 编译到 bin/omniroute（包含已嵌入的前端）
make web     # 修改前端后重新构建并嵌入（需要 Node.js 18+）
```

前端开发时可以运行 `cd web && npm install && npm run dev`，Vite 开发服务器（5173 端口）会把接口请求转发到 9090。
