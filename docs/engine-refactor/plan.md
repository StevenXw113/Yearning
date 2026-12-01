# 实施与验证清单

> 状态：历史设计 / 阶段记录。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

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


## 2026-11-29 单一契约与公共引擎接入实施清单（本轮，TDD）

本轮遵循「先失败测试、再最小实现、最后重构」；每项 2–5 分钟，按文件区域并行。

1. [ ] engine/api：删除 `ConnectionVersion` / `RulesVersion` / `ConnectionConfig.Version` / `MongoRules.Version` / `RedisRules.Version` / `EngineDescriptor` 两个版本字段；`engineDescriptors` 位置参数字面量同步改命名字段。先补「未知/重复字段仍拒绝、版本字段视为未知字段」的边界测试。
2. [ ] engine/api：`CheckRequest.RuleSet *AuditRole`、`ExecRequest.RuleSet *AuditRole`；删 `Rule` / `Rules` 与 []byte Definition 通道。先改契约测试再改结构。
3. [ ] engine/internal/server：`check_mongo.go` / `exec_mongo.go` 始终走 `MongoDefinitionFromAPI(RuleSet)`，删 `ruleset.Decode` 分支；保留 DBA 强制与校验；同步 `maxAffectRows` / `recheckMongoRules` 引用。断言 DBA 硬底线仍被强制、Definition 非法仍拒绝。
4. [ ] engine/ruleset：删 `SchemaVersion` 常量、`Definition.SchemaVersion`、`Manifest.SchemaVersion`；`LegacyID` → `AuditRoleField`；同步 `mongo.go` 与全部相关测试。
5. [ ] engine mongocheck / redischeck / server 测试：删除 Config 的 Version 字段与版本校验，用例改为校验字段、级别、限额和未知键。
6. [ ] src/engine、src/lib/factory、src/handler/manage/roles：删 Version 字段、`UnmarshalLegacyRuleSet`、`ruleset_dialect` 旧平铺推断、history/export 版本信封；导入导出按结构判断（`definition` 或 `audit_role`）；保留 Definition 持久化与 Definition→AuditRole 转换。
7. [ ] src/handler/*：所有 Check/Exec 请求只设 `RuleSet: engine.AuditRoleToAPI(rule)`，删 `ruleSetJSON`；`list_filter.go` 去掉 `$.version = 1` 条件。
8. [ ] front/src：删 connection/rules 的 version、schema_version、export_version、connection_version、rules_version 与 `withRuleVersions`；`custom.vue` 结构化导入校验；`MongoDB v2` / `legacy/mixed` 文案改单一契约表述；保留 Redis 契约键标签与工单展开按钮。
9. [ ] 文档：`README*`、`docs/USER_GUIDE.md`、`src/lib/dbengine/design.md`、`docs/engine-refactor/*` 去掉 `version=1` / `版本1` / v2 数据源表述（已完成）。
10. [ ] 第二阶段：公共引擎接入收敛——删 `normalizeKind("")` 空 kind→mysql、`exec.go` 的 `h.kind != "mysql"` 结果分支、MySQL 旧字段回退；前端五种引擎统一按目录渲染。先补注册表/分派回归测试再改实现。
11. [ ] 验证：两个 Go module 全量测试、前端测试/类型检查/构建、`go build ./...`；重建前端 embed、重启本地服务、浏览器复核；写 review.md 与 final_report.md。
12. [ ] 收尾：确认工作区无版本/兼容残留，向用户报告并给出分支处理选项。

分工：engine/ 由 engine-refactor、src/ 由 src-refactor、front/src 由 front-refactor；文档与最终验证由 lead 承担。第一阶段完成并全绿后再派发第 10 项。
