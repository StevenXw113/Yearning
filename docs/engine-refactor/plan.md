# 实施与验证清单

1. [x] engine/api/engines.go、engine/internal/server/registry.go：注册与描述目录；先测未知类型、重复注册、可选查询和测试适配器调度，再替换三个入口 switch。
2. [x] src/lib/calls/convert.go、src/lib/dbengine：复用描述目录，保持 MySQL kind/DBType 与空类型兼容。
3. [x] engine/mongoconn、src/model/mongo.go、engine/internal/server/exec_mongo.go：连接共享，认证、URI、TLS、取消和配置错误离线测试。
4. [x] engine/mongodb/exec.go：批量错误、数量、快照预算与人工恢复候选测试先行；不安全场景在写入前拒绝或明确无恢复。
5. [x] engine/api、src/engine、mongocheck/redischeck、front 规则页：非 MySQL 规则命名空间、字段覆盖和 JSON 契约测试。
6. [x] MongoDB 执行前复检与查询审核失败关闭；结果状态贯穿明细和重试入口；验证后进入 Redis。
7. [x] Redis 共享解析/连接、目标库、执行、快照及查询预算；相应单元和故障测试。
8. [x] 两个 Go module 测试、前端测试和构建；对照方案审查，记录 review.md 和 final_report.md 的已完成项、证据及限制。

修改采用直接替换非 MySQL 旧契约的方式，MySQL 兼容单独测试。工作区原有 bin/ 不参与修改。

## 2026-11-29 审查修复与真实 Redis 验证

9. [x] engine/mongodb/exec.go：用 canonical Extended JSON 保留恢复 BSON 类型，先失败回归后修复，复跑真实 MongoDB。
10. [x] src/handler/fetch/fetch.go：读取恢复计划及 SQL；验证认证处理器、plan-only、旧 MySQL 及混合顺序。
11. [x] engine/internal/rediscmd：WATCH 内校验只读源；先复现 stream COPY，再修复；真实 hash 字段过期补充拦截。
12. [x] src/engine 与 front/src/mixins/juno.ts：保留检测估算字段，明确预计键数，保持执行未知及 MySQL旧计数。
13. [x] loopback 临时 Redis7.4：真实五类型、默认快照预算、TTL、候选RESTORE、DB选择、规则与完整引擎调用；两个Go模块、前端测试/构建通过。
14. [x] 完成本轮独立复核、停止自有临时Redis并核对数据及临时文件清理；结果见 redis-live-fixes-2026-11-29.md。
