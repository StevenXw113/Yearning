# 助手知识库与数据源覆盖

更新日期：2026-12-08。指南和代码随同一版本发布，来源版本使用后端 Version。

## 平台知识

内容在 `src/handler/assistant/knowledge_articles.go`，匹配与角色过滤在 `knowledge.go`。错误码优先，其次具体关键词和组合词。英文词使用边界匹配，中文标签允许 SQL 前后空格。管理员指南只向超级管理员返回步骤和站内引用；普通用户仅得到联系管理员的提示。

| 领域 | 覆盖内容 | 主要依据 |
| --- | --- | --- |
| 查询 | 申请、导出、过期、脱敏、隐藏结果 | front/src/views/apply、src/handler/personal、src/lib/dbengine |
| 工单 | 提交、批量、示例 SQL、DBA 修订、审批、失败、未知结果、恢复候选、高危特批、审计 | src/handler/personal、src/handler/order、engine/dba |
| 迁移 | Go 内嵌 gh-ost 的 MySQL 单表 ALTER、进度及重试限制 | internal/third_party/gh-ost、src/lib |
| 管理 | 用户、权限组、流程、五类数据源、规则、自动任务、公告、通知、品牌 | front/src/views/manager、src/handler/manager |
| 个人 | 资料、密码、主题、MFA | front/src/views/home |
| AI | Provider、双轨、预算、计价、对账、会话、生成、优化、工单、安全、404 | src/handler/assistant、src/lib/assistantprovider |
| 报错 | 6001–6007、1012、2010，2001/2008/5555 的保守排查 | 对应处理器；没有确定映射时不编造原因 |

未覆盖但明确属于 Yearning 的问题要求补充页面与脱敏错误，不假装已经找到答案。业务问题仍限于数据库任务。知识库不使用通用模型补写未经确认的平台功能。

## 数据源能力

| 引擎 | 元数据 | 生成与分析 |
| --- | --- | --- |
| MySQL | 授权目录、字段、索引 | 既有受控 AST：查询、插入、带条件更新/删除、普通索引；保守优化改写 |
| Doris | 引擎自己的目录、字段、索引 | MySQL 兼容的受控 SQL 子集；不是任意 Doris 扩展语法 |
| PostgreSQL | information_schema、pg_catalog；含 identity/generated 标记 | 原生 PostgreSQL AST；单表查询、显式列插入、带条件更新/删除、普通索引；优化保留原句并给建议 |
| MongoDB | listCollections 的 JSON Schema validator、listIndexes | find/count/distinct、insert/update/delete、createIndexes；无 validator 时只采用明确输入，不推测字段和类型 |
| Redis | 可见逻辑库；不扫描键、不读取键值 | GET/SET/DEL 表单及现有命令白名单；可填写新键；优化保留命令并给建议 |

PostgreSQL 暂不接受多表、别名、CTE、子查询、窗口、任意函数、类型转换或任意 DDL。MongoDB 不接受聚合、跨集合、脚本、账号管理或删除库/集合。Redis 禁用无明确目标键的实例命令、脚本、事务、代理写入及集群多键写入；其他命令仍受既有解析器约束。长键超过工单现有 50 字符目标字段限制时不能提单，需要人工通过平台原有入口处理。

PostgreSQL 使用 `github.com/wasilibs/go-pgquery` 的原生解析/反解析能力，无需目标库做语法探测。新增三类原生链路仅把匿名结构交给模型，模型只返回固定 statement_1 引用与白名单建议码；服务端再由已校验的不可变语法树生成草稿。优化提供受控原因码和待验证项，不允许模型自由改写后直接拼回文本。为保持此边界，这三类引擎在 san 轨道也继续匿名化。

所有引擎都先鉴权，再读受控元数据。不会自动执行 SELECT、EXPLAIN 或变更命令，也不抽样业务行。MongoDB 现有通用字段探测含文档抽样，助手明确使用独立 catalog 读取路径，禁止复用抽样接口。

只读数据源未绑定审批流程时仍可生成查询草稿；变更草稿需要有效审批流程。已登记的真实数据源继续保留。

编辑与提交草稿时按实际引擎再次校验操作权限、语法、元数据摘要及流程摘要；引擎变化使草稿失效。读操作不能创建变更工单。提交继续使用现有人工审批、特批与人工执行流程，没有独立 AI 预审。

## 维护

修改页面路由、错误码、权限、字段配额、Provider 行为或数据源能力时，同时维护文章与本表。指南描述必须有当前源码依据，避免把规划中的功能写成已上线。

本次执行 Go 应用构建、前端类型检查与生产打包；未新增或运行测试，也未对五类数据源逐项完成真实模型验收。构建通过不等于数据库与模型兼容性验收通过。


2026-12-08 已完成新增引擎真实模型验收及故障修复：100 项最终接口检查通过，57 次真实模型调用；范围、限制及用量见 [逐项验收报告](assistant-multiengine-live-acceptance-2026-12-08.md)。原生静态建议请求降低推理强度，Provider 保存配置保持不变。
