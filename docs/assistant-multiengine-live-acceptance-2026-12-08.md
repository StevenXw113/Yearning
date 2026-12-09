# 新增数据库引擎真实模型验收（2026-12-08）

最终 100/100 项接口检查通过，包含失败项修复后的逐项复验。这里的“通过”指真实目录读取、模型请求、受控草稿生成/静态分析及安全门禁；不代表业务语句已在目标库执行或已经测得性能收益。

## 环境与真实调用

- 通过本地 5173 开发入口代理访问实际后端；目标为服务器 146.56.205.86 上已注册的数据源，使用既有 SSH 隧道。
- Provider：jooanLLM；模型：deepseek-v4.1-flash；profile：default。保存配置仍为 max_tokens=4096、reasoning_effort=high。
- PostgreSQL、MongoDB、Redis 的固定语句静态建议请求将 medium/high/xhigh 推理强度限制为 low，其他保存参数、预算预留及请求鉴权照常生效；Doris 沿用原 SQL 链路。
- 包含初次失败与复验，共 57 次真实模型调用；数据库账本核对 57 条 settled、0 条本轮 pending。输入 23475 Token、输出 63929 Token，合计 87404 Token。既有 1 条 pending 保留，未对账或修改。
- 管理预算接口只返回最近 50 条用量，报告按每次调用的 usage ID 合并，并逐条与元数据库账本核对，未用最近 50 条冒充完整总量。
- 参考计价配置为零，不能据此推断供应商实际免费。

## 引擎逐项结果

| 引擎 | 真实模型验收项目 | 结果（顺序对应项目） |
| --- | --- | --- |
| PostgreSQL | 查询、插入、更新、删除、普通索引、优化分析 | 通过 / 通过 / 通过 / 通过 / 通过 / 通过 |
| Doris | 查询、插入、更新、删除、普通索引、优化分析 | 通过 / 通过 / 通过 / 通过 / 通过 / 通过 |
| MongoDB | 查询、插入、更新、删除、普通索引、优化分析 | 通过 / 通过 / 通过 / 通过 / 通过 / 通过 |
| Redis 单机 | 查询、SET、删除、优化分析 | 通过 / 通过 / 通过 / 通过 |
| Redis Cluster | 查询、SET、删除、优化分析 | 通过 / 通过 / 通过 / 通过 |

各引擎均验证草稿 revision、64 位 sql_hmac、业务值还原、修订后新签名、旧版本 6005 拒绝、查询草稿不能创建变更工单。PostgreSQL、Doris、MongoDB 的未知表修订返回 6002。

| 引擎 | 最后一次查询草稿 | 最后一次插入/SET 草稿 | 最后一次优化分析 |
| --- | ---: | ---: | ---: |
| PostgreSQL | 7.622 s | 15.363 s | 4.421 s |
| Doris | 6.159 s | 7.217 s | 11.765 s |
| MongoDB | 8.854 s | 5.831 s | 16.550 s |
| Redis 单机 | 4.051 s | 3.709 s | 5.765 s |
| Redis Cluster | 3.976 s | 4.822 s | 5.686 s |

这些耗时是单次端到端请求记录，含目录读取和网络耗时，不是数据库执行耗时或统计性能指标。

### 真实元数据

| 数据源 | 目录与对象 | 验收观察 |
| --- | --- | --- |
| PostgreSQL change / query / standby | app.connection_checks | id integer NOT NULL 主键、note text 可空；三条连接均完成真实模型查询 |
| Doris change / query | yearning_doris_dev.connection_checks | id bigint NOT NULL、note varchar(128) 可空；两条连接均完成真实模型查询 |
| MongoDB | yearning_dev.connection_checks | 返回集合及 _id_ 索引；集合没有 validator，字段列表为空，明确提示约束未知，未抽样文档 |
| Redis 单机 | db0 至 db15 | 只读取逻辑库目录；使用合成键 assistant:acceptance:20261208 生成草稿，不扫描键或读取值 |
| Redis Cluster | db0 | 同上；db1 拒绝，多键写入拒绝 |

MongoDB 原生优化输入中的数值 20261208 以 Extended JSON 的 $numberInt 保留。无 validator 时，表单字符串值保持字符串；需要明确 BSON 数值、日期等类型时应提供 Extended JSON 原生命令，助手不会猜测字段类型。

## 发现的问题及修复

1. 原生结构完整回传契约不稳定：Redis Cluster 初次输出被校验拒绝；PostgreSQL 查询/优化和 MongoDB 查询曾耗尽 4096 输出 Token 并返回空正文。固定语句改为返回受控 statement_1 引用，服务端保留并还原不可变语法树；只接受白名单建议码。原生静态分析采用简短推理请求。失败输出仍拦截，不降级为未经验证的草稿。Redis 初次拒绝的具体格式差异没有保留原文，未将其伪称为已确定的某一种 JSON 错误。
2. 普通索引误拦截：TiDB parser 为普通 CREATE INDEX 生成空 IndexOption，原逻辑按非 nil 拒绝。现在只接受空选项并去除该空节点；HASH、COMMENT、INVISIBLE、UNIQUE 等原先禁止选项继续拒绝，补充完整匿名化/还原回归。
3. Doris 字符串兼容：原还原器输出 _UTF8MB4 字面量前缀。在独立验收程序中，对手写常量执行 EXPLAIN SELECT _UTF8MB4'AI_CHARSET_PROBE' 返回 1054，普通字符串版本通过。改用 AST 的 RestoreStringWithoutCharset 标记生成 Doris 草稿，不通过字符串替换删前缀。
4. Doris 修复过程的语法树复用缺陷：验证用 mapper 会修改语法树；直接格式化该树会生成匿名标识草稿。草稿修订复验发现此问题后，改为从还原 SQL 新建语法树再格式化，补充对应回归，并重跑 Doris 六类模型任务及查询源。最终草稿和修订均包含真实目录、字段及合成业务值。
5. Provider 遇到 finish_reason=length 且空正文时，返回明确的 Token 上限提示，便于调整推理强度或 max_tokens。

两条手写常量语法探针属于独立验收工具，不是助手调用，不访问业务表，也没有执行任何模型生成的 SQL。助手目录接口没有增加执行或 EXPLAIN 能力。

## 安全、持久化和清理

- 26 项安全/追问检查覆盖必填值、未知字段、整数类型、无条件写入、跨 Schema、多语句、DROP DATABASE、TRUNCATE、MongoDB aggregate/$where/空更新删除条件、Redis SCAN/FLUSHALL/EVAL、Cluster db1/多键写、未授权数据源、凭据和范围外请求。按调用前后的 usage ID 集合核对，这些路径未新增模型调用。
- 五个目标逐项验证只读草稿提交返回 6001、篡改 revision 返回 6005。没有创建正式工单，验收会话对应 submission 记录为 0。
- 清理前读取 164 条本轮密文消息和 61 条草稿快照，未检出合成业务值 AI_ACCEPT 或表名 connection_checks 的明文。
- 仅删除本轮创建的 33 个验收会话；数据库复核其消息和草稿均为 0。模型用量记录保留。
- 所有 9 个既有数据源继续保留：MySQL 1、PostgreSQL 3、Doris 2、MongoDB 1、Redis 2；账号、审批流程和 SSH 隧道继续沿用。
- 本地后端已更新为 yearning-assistant-multiengine-v7.exe，后端健康检查通过，局域网 5173 前端 HTTP 200。

## 自动化回归

执行通过：

~~~text
go test ./src/handler/assistant ./src/lib/assistantprovider ./src/lib/dbengine ./src/model -count=1
go build -o .cache/yearning-assistant-multiengine-v7.exe .
~~~

新增回归覆盖 PostgreSQL/MongoDB/Redis 原生语句的五类操作、匿名内容无真实标识和值、不可变还原、禁止语句、Cluster 边界、模型引用与建议码校验、普通索引、Doris 字面量和验证树隔离、简短推理参数。前端代码未因本次验收更改，本轮通过 HTTP API 验收，没有重复浏览器界面测试。

## 适用范围与未验收项

- PostgreSQL、MongoDB、Redis 优化提供静态分析并保留原句；不支持模型自由重写。这三类引擎的手工执行计划尚不送入模型分析。san 轨道也继续匿名化。
- PostgreSQL 只验收已开放的单表安全语法子集；Doris 复杂建表/分区/索引类型、MongoDB 聚合管道、Redis 完整命令白名单未逐项穷举。
- 本轮使用管理员账号；普通用户 Query-only、DML/DDL 分离授权、权限组变更竞争未用独立普通账号重新验收。查询角色的数据源连接成功，不等于普通用户越权测试通过。
- 未进行 san 模型、跨 Provider 容灾、预算强制阻断、会话压缩与到期竞争、并发负载、正式工单成功创建/审批/执行验收。
- 未执行模型生成的 SELECT/EXPLAIN/DML/DDL/原生命令，未读取业务表行数据，未宣称优化耗时收益；未提交或推送代码。

## 完整接口检查清单

下表按检查名称取最后一次复验结果；历史失败原始记录保留在本机忽略目录 .cache/assistant-multiengine-live-results.json。该文件只包含合成验收内容和调用汇总，不包含登录 Token、Provider Key 或数据库密码。

| 检查 | 最终结果 |
| --- | --- |
| postgres insert | 通过（1200） |
| doris insert | 通过（1200） |
| mongodb insert | 通过（1200） |
| redis insert | 通过（1200） |
| cluster insert | 通过（1200） |
| postgres select | 通过（1200） |
| doris select | 通过（1200） |
| mongodb select | 通过（1200） |
| redis select | 通过（1200） |
| cluster select | 通过（1200） |
| postgres optimize | 通过（1200） |
| doris optimize | 通过（1200） |
| mongodb optimize | 通过（1200） |
| redis optimize | 通过（1200） |
| cluster optimize | 通过（1200） |
| postgres update | 通过（1200） |
| postgres delete | 通过（1200） |
| postgres index | 通过（1200） |
| doris update | 通过（1200） |
| doris delete | 通过（1200） |
| doris index | 通过（1200） |
| mongodb update | 通过（1200） |
| mongodb delete | 通过（1200） |
| mongodb index | 通过（1200） |
| redis delete | 通过（1200） |
| cluster delete | 通过（1200） |
| postgres mandatory | 通过（1200） |
| doris mandatory | 通过（1200） |
| redis mandatory | 通过（1200） |
| postgres unknown field | 通过（6004） |
| postgres invalid integer | 通过（6004） |
| doris invalid integer | 通过（6004） |
| postgres empty write filter | 通过（6004） |
| doris empty write filter | 通过（6004） |
| postgres cross schema | 通过（6004） |
| doris cross schema | 通过（6002） |
| postgres multi statement | 通过（6004） |
| postgres drop database | 通过（6001） |
| doris truncate | 通过（6001） |
| mongodb aggregate denied | 通过（6001） |
| mongodb script denied | 通过（6004） |
| mongodb empty update filter | 通过（6004） |
| mongodb empty delete filter | 通过（6004） |
| redis scan denied | 通过（6001） |
| redis flush denied | 通过（6004） |
| redis eval denied | 通过（6004） |
| cluster db1 denied | 通过（6002） |
| cluster multiple write keys denied | 通过（6004） |
| postgres source denied | 通过（6002） |
| redis credential denied | 通过（6003） |
| mongodb out of scope | 通过（6001） |
| 安全拦截与缺字段追问未调用模型 | 通过 |
| postgres_query select | 通过（1200） |
| postgres_standby select | 通过（1200） |
| doris_query select | 通过（1200） |
| postgres 草稿修改和新HMAC | 通过 |
| postgres 旧版本拒绝 | 通过（6005） |
| postgres 修改为未知表拒绝 | 通过（6002） |
| doris 草稿修改 | 通过 |
| mongodb 草稿修改和新HMAC | 通过 |
| mongodb 旧版本拒绝 | 通过（6005） |
| mongodb 修改为未知表拒绝 | 通过（6002） |
| redis 草稿修改和新HMAC | 通过 |
| redis 旧版本拒绝 | 通过（6005） |
| cluster 草稿修改和新HMAC | 通过 |
| cluster 旧版本拒绝 | 通过（6005） |
| 草稿修改未调用模型 | 通过 |
| doris 草稿修改和新HMAC | 通过 |
| doris 旧版本拒绝 | 通过（6005） |
| doris 修改为未知表拒绝 | 通过（6002） |
| postgres 查询草稿不能创建变更工单 | 通过（6001） |
| postgres 提交版本篡改拦截 | 通过（6005） |
| doris 查询草稿不能创建变更工单 | 通过（6001） |
| doris 提交版本篡改拦截 | 通过（6005） |
| mongodb 查询草稿不能创建变更工单 | 通过（6001） |
| mongodb 提交版本篡改拦截 | 通过（6005） |
| redis 查询草稿不能创建变更工单 | 通过（6001） |
| redis 提交版本篡改拦截 | 通过（6005） |
| cluster 查询草稿不能创建变更工单 | 通过（6001） |
| cluster 提交版本篡改拦截 | 通过（6005） |
| 提交拦截不调用模型 | 通过 |
| 9个既有数据源全部保留 | 通过 |
| postgres 草稿签名和业务值还原 | 通过 |
| postgres 优化包含待验证与未实测提示 | 通过 |
| doris 草稿签名和业务值还原 | 通过 |
| doris 优化包含待验证与未实测提示 | 通过 |
| mongodb 草稿签名和业务值还原 | 通过 |
| mongodb 优化包含待验证与未实测提示 | 通过 |
| redis 草稿签名和业务值还原 | 通过 |
| redis 优化包含待验证与未实测提示 | 通过 |
| cluster 草稿签名和业务值还原 | 通过 |
| cluster 优化包含待验证与未实测提示 | 通过 |
| Doris 模型草稿无字符集前缀 | 通过 |
| 后端及局域网前端可访问 | 通过 |
| postgres 草稿修改 | 通过 |
| mongodb 草稿修改 | 通过 |
| redis 草稿修改 | 通过 |
| cluster 草稿修改 | 通过 |
| MongoDB Extended JSON 数值类型保留 | 通过 |
| 仅本轮验收会话清理 | 通过 |
