# 内嵌 gh-ost 与品牌功能验收（2026-12-07）

本次验证的是 Go 进程内嵌 gh-ost 实现。后端、引擎、前端、真实 MySQL 迁移、品牌 API 和浏览器检查的最终结果均通过。验收中发现的初始化与图片校验问题已修复。

## 验收环境与范围

| 用途 | 环境 | 实际覆盖 |
| --- | --- | --- |
| 平台元数据库 | `192.168.1.121:3306/yearning-dev`，MySQL 8.0.41 | 工单、审批、执行记录、品牌持久化 |
| 真实迁移目标 | `127.0.0.1:13308`，MySQL 8.0.29，ROW binlog | 普通连接、列变更、数据保留、批量、并发、中止 |
| TLS 真实迁移目标 | `127.0.0.1:13309`，MySQL 8.0.29 | 双向 TLS 成功迁移、错误 CA 与缺少客户端证书拒绝 |
| 本地应用 | 前端 `5173`，后端 `8000` | API、WebSocket、品牌页面与登录页 |

以上迁移目标均为真实 MySQL 实例。用户指定的 `192.168.1.121` 账号缺少复制权限，因此没有将该实例作为 gh-ost 成功迁移目标；该实例验证的是平台元数据和品牌配置的真实读写。

## 自动化结果

| 检查 | 最终结果 |
| --- | --- |
| 后端 `go test ./src/... -count=1 -timeout=5m` | 通过 |
| 引擎（`engine/`）`go test ./... -count=1 -timeout=5m` | 通过 |
| 前端 Vitest 全量 | 23 个文件，174 项通过 |
| 前端 `vue-tsc --noEmit` | 通过 |
| Windows amd64 / Linux amd64，CGO 关闭构建 | 通过 |
| OSC 与品牌 Race 检测，包含普通及 TLS 真实迁移 | 通过，无数据竞争报告 |
| 平台 API 迁移验收 | 21 项通过 |
| 品牌 API 输入、保存、公开读取及持久化 | 34 项通过 |
| 普通用户权限及其夹具清理 | 5 项通过 |
| 最终服务状态与测试数据清理核对 | 10 项通过 |

Race 检测命令：

```powershell
go test -race ./src/handler/order/audit ./src/handler/manage/settings -run 'TestOSC|TestBrand' -count=1 -v -timeout=5m
```

真实迁移测试通过 `YEARNING_NATIVE_MYSQL_DSN`、`YEARNING_OSC_TLS_MYSQL_DSN`、`YEARNING_OSC_TLS_DIR` 注入环境；凭据及证书不写入本报告。`TestOSCGhostLive` 和 `TestOSCGhostLiveTLS` 均通过。Race 执行中 audit 包耗时 14.142 秒，settings 包耗时 1.398 秒。

前端全量命令（在 `front/`）：

```powershell
node node_modules/vitest/vitest.mjs run
node node_modules/vue-tsc/bin/vue-tsc.js --noEmit
```

## 真实迁移结果

- 通过平台提交、审批并执行 gh-ost 工单；确认实际新增列、原数据保留、执行记录落库、WebSocket 从执行中转为成功。
- 混合 gh-ost / native 批量工单保持各自执行方式；非法选择整批拒绝；gh-ost 完成后可继续执行后续子单。
- 同一工单并发派发时仅一次获准执行。
- 对 10 万行临时表在迁移过程中请求中止，工单转为失败，原表仍保留 10 万行；不确定结果保留 `unknown` 防重试状态。
- Go 真实数据库夹具还覆盖字面量拒绝、错误密码、权限不足、未知结果禁止重试与跳过、双向 TLS 验证以及并发派发。
- 临时迁移账号具备所需复制与 performance_schema 读取权限；保留默认外键和元数据锁检查。端口映射通过 `--skip-port-validation` 显式处理。

## 品牌结果

- 名称、描述、PNG/JPEG Logo、PNG/ICO Favicon 可保存、公开读取并写入真实元数据库；重置图片可保存。
- 空名称、长度越界、控制字符、SVG、远程 URL、错误 MIME、截断 PNG、伪造 ICO、超限图片均拒绝，缓存保持原值。
- 品牌保存仅更新品牌字段，其他设置前后相等。
- 未登录请求与已登录普通用户均不能修改品牌；普通用户拒绝后数据库与公开缓存保持原值。
- 浏览器验证草稿预览不会提前应用；保存后标题、Logo、Favicon 立即生效，刷新与登录页可读回。
- 实际上传 JPEG Logo 与 ICO Favicon 后图片加载正常；浏览器图标 MIME 正确。
- 1280px 桌面下表单保持紧凑；375px 窄屏下控件未溢出，无横向滚动。
- 验收结束后恢复原品牌，刷新登录页确认标题与品牌名恢复为 `Yearning`。

## 验收中修复的问题

1. **内嵌 gh-ost 初始化不完整**：补齐 ALTER 选项、HTTP 节流计时与超时、hooks 状态间隔、并发计数及退避上限。修复此前真实迁移中由零间隔 ticker 导致的 worker panic；增加初始化断言并以普通/TLS 真实迁移和 Race 检测验证。
2. **损坏图片可绕过校验**：PNG/JPEG 由只读头部改为完整解码；ICO 校验实际 PNG 或 DIB 载荷、尺寸、位深、压缩及像素/掩码长度。补充有效与无效图片、保存失败和缓存不变等测试。
3. **既有前端测试夹具失效**：更新 Pinia、路由和组件 mock、SQL 修订列位置、固定特批规则与紧凑页面断言；新增品牌配置与页面测试，最终前端全量通过。

## 清理与交付状态

本次平台验收创建的数据源、审批流程、规则、工单及关联记录、目标数据库和数据库临时账户均已清理；品牌权限临时账户和早期迁移凭据目录已删除。最终检查无执行中工单，前后端 HTTP 检查均为 200，未发现独立 gh-ost 进程。

本地部署已使用修复后的后端，入口保持 `http://127.0.0.1:5173/front/`。本报告的范围不包含生产大表负载测试或进程崩溃恢复验收。

各项 API 检查名称及结果、真实迁移测试结果保存在[脱敏证据](embedded-ghost-brand-validation-2026-12-07.json)。其中仅保留检查名称和结果，不包含凭据、token、证书、SQL 明细或图片数据。
