# HBase 查询、变更工单与安全网关

**网关默认关闭。** 测试可用隔离 Thrift2；管理操作必须使用 mTLS，生产模式还必须使用 Kerberos 和分布式集群。参见[引擎边界](engine-ownership-implementation.md)和[安全网关与生产接入](#安全网关与生产接入)。

## 能力与约束

| 项目 | 当前行为 |
| --- | --- |
| 数据源 | `db_type=5`、`kind=hbase`、`language=json`。一个源绑定一个 namespace，不允许系统 namespace `hbase`；表名不带 namespace。 |
| 元数据 | 非管理源连接测试确认探测表出现在当前 namespace 的可见目录中，不读取业务数据。结构页仅在网关允许获取表描述符时显示 RowKey、列族、最大版本数及 TTL。没有固定 qualifier 目录，不扫描业务行推断结构。 |
| 查询 | 只接受单对象 JSON 的 Get 或有界 Scan。引擎校验命名空间、投影和行范围后直接读取最新单版本，表和列族权限由 HBase 校验。无 SQL、Shell、任意过滤器、自动补全或 AI 助手。 |
| 变更 | `execute=true`、`change_types=[0,1]` 表示引擎具备能力，不等于数据源有权限。默认只读；DML、增量 DDL 和管理操作各自使用独立变更源。`recovery=none`，不支持自动任务或回滚。 |

选择一个固定 namespace 是为了避免要求全局目录权限；**探测表不是表白名单**，实际可见范围还取决于网关身份和集群 ACL。Scan 使用一次性 `getScannerResults`，不在主程序和引擎之间传递 scanner ID，也不跨请求保留连接。达到上限不代表已经读完，更不是一致性快照。

## 原生测试查询源配置与授权

1. 使用仅含合成数据的独立集群和只读 Thrift2 网关。此模式仅支持 TCP buffered / binary / simple，不支持 framed、compact、HTTP、SASL、Kerberos、TLS 或用户身份透传。该连接没有客户端认证和链路加密。仅让测试引擎访问指定网关，并在网络侧限制出站目标。环境标签不能证明网络已隔离。
2. 先关闭测试入口，同步升级主程序、全部引擎副本和前端。旧引擎不能识别新增规则，不得混用。在每个测试引擎进程设置 `ENGINE_HBASE_TEST_ENABLED=true` 并重启。能力目录、配置校验和本地 namespace 展示不依赖此开关；关闭时真正的网关操作失败，不回退到其他驱动。
3. 在数据源管理选择 HBase，填入网关主机和实际端口、namespace、探测表及负责人。示例端口并非自动探测结果。`environment_tag=test`、`is_query=1`、`is_production=false`；若全局生产标签包含 `test` 也会拒绝。不能填写公共地址、账号口令、证书或认证库。配置复用 `CoreDataSource.connection`，无需新表。
4. 先测试连接，保存后按环境和角色确定权限。`test` 默认可查询，生产只读源仅系统管理员可查询。连接测试成功不保证有数据读取或描述符权限。生产开启查询审批时须先获批；普通查询仍走现有授权、审批复核、审计和导出控制。

### 只读账号与结构权限

在 Apache HBase 2.5.11 启用 `AccessController` 时，表级 `READ` 足以列出已授权表并读取数据。单独请求表描述符需要 `CREATE` 或 `ADMIN`（见 [AccessController.preGetTableDescriptors](https://github.com/apache/hbase/blob/rel/2.5.11/hbase-server/src/main/java/org/apache/hadoop/hbase/security/access/AccessController.java#L2107-L2126)）。因此探活和查询不依赖描述符，结构查看失败不会阻止 Get / Scan。不要为浏览结构扩大网关权限，也不要用 Thrift2 `-ro` 替代 HBase ACL。

`connection` 示例：

```json
{
  "kind": "hbase",
  "hbase": {
    "address": "127.0.0.1",
    "port": 9090,
    "namespace": "demo",
    "probe_table": "events",
    "transport": "buffered",
    "protocol": "binary",
    "auth_mode": "simple"
  }
}
```

## 审核规则

在**审核规则 → HBase**按用途复制策略并在数据源中绑定。只读源未指定自定义策略时使用 HBase 类型默认，初始限制为最多扫描 100 行，不授予变更权限。变更源必须显式绑定专用规则集。已绑定规则集不存在、方言不匹配或配置无效时拒绝派发，不自动回退。

[规则清单](../../engine/ruleset/hbase.go)通过 `GET /api/manage/rule-catalog` 提供六组共 30 项的参数范围、级别与依赖。管理端只存 `dialect=hbase`、`scope=data_source` 的 Definition，不接受运行时字段或双份配置。保存、导入、恢复历史、绑定和派发都要重新校验。[引擎运行时参数](../../engine/api/hbase_rules.go)只用于内部调用。

每条规则必须给出 `id`、`enabled` 和 `level`。启用有参规则须提供对应 `params`；关闭规则可保留参数，不参与执行。至少启用一条规则。拒绝重复键、未知字段或 ID、显式 null、越界值、非法名单、非默认 settings 及缺失依赖。配置阈值不会授予操作权限。缺省或关闭的变更授权表示拒绝该操作。

以下六项查询检查支持 `error`（拦截）、`warn`（警告）、`observe`（观察），默认拦截。授权、名单、脱敏及变更阈值的级别固定为 `error`，脱敏本身只遮蔽输出。平台单版本、固定 namespace、有界扫描、显式投影等底线不可降级。

| 规则 ID | 适用范围 | 判定与动作 |
| --- | --- | --- |
| `HBaseAllowedTables` | 查询、变更 | 只能访问列表中的表；表名不带 namespace。 |
| `HBaseAllowedFamilies` | 查询、变更 | 每个投影列或变更目标的列族都要匹配，任一不匹配则整条拒绝。 |
| `HBaseMaxColumns` | Get、Scan | 限制投影列数，范围 1–16。 |
| `HBaseForbidScan` | Scan | 开启后只允许单行 Get。 |
| `HBaseRequireLimit` | Scan | 开启后必须显式填写 `limit`。 |
| `HBaseMaxScanRows` | Scan | 范围 1–100。按命令申请行数判断，缺省算 100，超过上限拒绝；通过后再套用平台限行。 |
| `HBaseMinPrefixBytes` | Scan | 范围 1–4096。启用后按解码后的字节数检查前缀，拒绝 `start_row` / `stop_row` 区间模式。 |
| `HBaseMaxScanCells` | Scan | `max_cells` 为 1–1000。用申请行数 × 投影数计算，早于平台限行，非实际返回量。 |
| `HBaseMaxPutValueBytes` | put | `max_bytes` 为 1–65536，按解码后的值长度检查。 |
| `HBaseMaxFamilyVersions` | create_table、add_family、modify_family | `max_versions` 为 1–10。 |
| `HBaseMaxFamilyTTLSeconds` | 同上 | `max_ttl_seconds` 为 60–31536000 秒。 |
| `HBaseForceMask` | 结果及导出 | 强制遮蔽 RowKey、qualifier 和 value；与数据源脱敏取并集。 |

名单用英文逗号分隔，区分大小写，最多 100 个合法且不重复的名称，无空格或通配符。它们限制数据读取和变更，不过滤探活、目录或结构；要限制元数据可见范围，使用独立网关身份和 HBase ACL。

**可导入示例**：只接受以下独立 Definition，不接受外层包装。仅允许 `events` 表的 `cf` 列族，保留 Get；未写 limit 时提示，按默认 100 行触发行数拦截；区间扫描触发最短前缀检查。结果强制脱敏。

```json
{
  "dialect": "hbase",
  "scope": "data_source",
  "settings": {},
  "rules": [
    {"id":"HBaseAllowedTables","enabled":true,"level":"error","params":{"tables":"events"}},
    {"id":"HBaseAllowedFamilies","enabled":true,"level":"error","params":{"families":"cf"}},
    {"id":"HBaseMaxColumns","enabled":true,"level":"error","params":{"max_columns":4}},
    {"id":"HBaseRequireLimit","enabled":true,"level":"warn"},
    {"id":"HBaseMaxScanRows","enabled":true,"level":"error","params":{"max_rows":10}},
    {"id":"HBaseMinPrefixBytes","enabled":true,"level":"error","params":{"min_bytes":3}},
    {"id":"HBaseForceMask","enabled":true,"level":"error"}
  ]
}
```

授予操作时，将相应的 `HBaseAllow…` 规则设为 `enabled:true`，并启用所需名单。表级操作依赖 `tables`、`families`，ACL 另需 `principals`；命名空间操作依赖 `namespaces`，集群操作依赖 `clusters`。名单键放在相应 `HBaseAllowed…` 规则的 `params` 内。

主程序对同一 WebSocket 上的每条命令重新读取授权、审批和规则。引擎的预检和实际读取[共用审核逻辑](../../engine/internal/hbase/audit.go)，先检查命令与范围，再按表、列族、列数、扫描条件的顺序检查，遇到首个拦截项即拒绝，保留此前已命中的警告和观察。`/check` 返回 `Finding`（规则 ID、版本、动作和原因）；拦截发生在连接前，命中信息带规则 ID，平台记录到 `core_query_records.audit`。未获授权或审批时不进入引擎。结果脱敏不改写审计中的命令原文。撤权影响后续命令，不会收回已经发送的结果。

## 查询示例

选择 `demo`。空编辑器中的 **Get JSON** 和 **Scan JSON** 只插入模板，不自动执行。只读账号无法查看表结构时，请向业务方确认列族和 qualifier。

读取 `demo:events` 的 `abc` 行、`cf:q` 单元格：

```json
{
  "op": "get",
  "table": "events",
  "row": {"encoding": "utf8", "value": "abc"},
  "columns": [{"family": "cf", "qualifier": {"encoding": "utf8", "value": "q"}}],
  "max_versions": 1
}
```

按前缀读取最多 10 行，`616263` 是 `abc` 的十六进制表示：

```json
{
  "op": "scan",
  "table": "events",
  "prefix": {"encoding": "hex", "value": "616263"},
  "columns": [{"family": "cf", "qualifier": {"encoding": "base64", "value": "cQ=="}}],
  "limit": 10
}
```

也可把 `prefix` **替换**为 `"start_row":{"encoding":"utf8","value":"abc"},"stop_row":{"encoding":"utf8","value":"abd"}`。按字节序左闭右开，起点必须小于终点。前缀末尾的 `ff` 进位后截短，全 `ff` 因无有限上界而拒绝。Get 不能带 `limit` 或扫描范围。

- 编码只能是 `utf8`、规范带填充的标准 `base64` 或 `hex`，解码后 1–4096 字节。拒绝未知字段、重复键、显式 null、非 UTF-8、多对象和重复投影。`max_versions` 省略或等于 1。
- 每个单元格一条结果：`row_key`、`qualifier`、`value` 用 Base64，`family` 为文本，`timestamp` 为十进制字符串，`value_encoding` 为 `base64`。行数上限按 RowKey 计算，不是前端显示的单元格数。空 Get 返回空结果。
- 启用 `HBaseForceMask` 或非空 `insulate_word_list` 时遮蔽 RowKey、qualifier 和 value，`value_encoding=masked`。**结果脱敏不改写输入命令**；查询记录会保留原始 JSON，不要把真实敏感行键或凭据放入测试命令。

## DML 与增量 DDL 工单

**先配置独立变更集群，不得扩大原查询账号权限。** 每个数据源的 `connection.hbase.access` 创建后不可切换；缺省或空字符串为查询源。以下步骤以原生测试网关为例，安全网关见下文。各类变更源要求 `is_query=0`、非零审批流 `flow_id`、非零专用规则集 `rule_id`。查询、DML、DDL 不能共用一个源。使用简单认证时网关本身就是共享身份，必须限制网络可达范围，不能将端口暴露给用户。

1. 在所有同版本测试引擎设置 `ENGINE_HBASE_TEST_ENABLED=true`。按需另设 `ENGINE_HBASE_DML_GATEWAY=127.0.0.1:19191` 或 `ENGINE_HBASE_DDL_GATEWAY=127.0.0.1:19192`（示例端点）。各用途只接受一个与配置完全一致的 `host:port`，两个地址必须不同；缺省关闭。不要使用不同别名指向同一个网关。先在独立 namespace 准备一张可见的探测表。
2. 写入身份只授目标范围的 WRITE 和必要的目录可见性，不依赖 READ 或描述符权限。结构身份只在独立测试 namespace 内授予建表及列族管理所需权限。验证环境分别使用 namespace 级 `W` 和 `CA`，不是生产授权模板。不绑定超级用户。变更网关不能启用 `-ro`。
3. 新建 HBase 专用规则集，必须同时填写 `HBaseAllowedTables`、`HBaseAllowedFamilies`，并按下表开启必要开关。建议 DML、DDL 各用一套。数据源管理中选择对应的 DML 或 DDL 用途、审批流和规则集，测试并保存。给普通组单独授予对应源的 DML 或 DDL 权限。变更源不能用于 Get / Scan。

| `access` | 操作 | 默认关闭的规则 | 语义 |
| --- | --- | --- | --- |
| `dml` | `put` | `HBaseAllowPut` | 单行、单列、显式版本。相同坐标和时间戳可能覆盖已有值，不是仅插入。 |
| `dml` | `delete_version` | `HBaseAllowDeleteVersion` | 仅向指定行、列族、限定符和时间戳写入删除标记。成功不证明该值曾存在，影响数未知。 |
| `ddl` | `create_table` | `HBaseAllowCreateTable` | 仅建不存在的表和一个初始列族，不指定切分键。 |
| `ddl` | `add_family` | `HBaseAllowAddFamily` | 已有表增加一个不存在的列族，审批绑定当前可见列族名、版本数和 TTL。 |

每笔工单只接受一个 JSON 对象，最大 128 KiB。工单表名、namespace 各不超过 50 字符。DML 行键和限定符沿用查询编码，非空、解码后各不超过 4096 字节；值非空且最多 64 KiB。`timestamp` 是正整数 Unix 毫秒，不得晚于引擎当前时间。已有 TTL、版本保留和删除标记可能影响写入后的可见性。DDL 必填 `max_versions`（1–10）和 `ttl_seconds`（60–31536000），TTL 到期会影响数据保留。下列命令分别提单；执行前把示例时间戳改为测试数据的实际版本。

```json
{"op":"create_table","table":"events","family":"cf","max_versions":3,"ttl_seconds":86400}
```

```json
{"op":"add_family","table":"events","family":"extra","max_versions":2,"ttl_seconds":7200}
```

```json
{"op":"put","table":"events","row":{"encoding":"utf8","value":"r"},"family":"cf","qualifier":{"encoding":"utf8","value":"q"},"timestamp":1700000000000,"value":{"encoding":"utf8","value":"sample"}}
```

```json
{"op":"delete_version","table":"events","row":{"encoding":"utf8","value":"r"},"family":"cf","qualifier":{"encoding":"hex","value":"71"},"timestamp":1700000000000}
```

### 审批、复核与异常处理

- 申请页检测和提交复用 `/check` 的变更审核。批量按子工单审核、审批和执行，跨工单没有原子性。禁止 SQL 事务、备份、gh-ost、示例 SQL 和自动任务。工单会保存 JSON 原文，查询脱敏不覆盖工单；测试时只允许合成数据，不在工单中填写凭据。
- **生产变更由末级审批人确认**，申请人不能自批。审批时核对工单内容、申请人、时间安排、用途、数据源、规则和目标证据。有效期从审批通过起最多 24 小时，定时执行不能延长有效期。配置或证据不匹配须重新提单。所有变更都核对实际集群 ID；DML 复核 ACL 过滤后的表可见性，不读取单元格；DDL 检查建表或新增列族的前置条件。这不是表级锁，不能阻止外部并发变更。
- 人工、批量和定时均走持久队列。派发前复核权限与规则、保存带规则快照的 `unknown` 保护记录；引擎校验授权摘要及现场证据后只提交一次操作。派发后未得到确认、响应丢失或结果落库失败均不可自动重放；只在所有尝试都有 `not_started` 证据时才允许重试。遇到 `unknown` 先由独立验收身份核对结构、版本、相邻列和审计，不要直接重提。
- DML 不接受整行、整列族或全版本删除。管理操作仅限独立管理源上的白名单命令，不提供管理 Shell。停用时先撤权、排查排队及在途工单，再移除相应网关配置并重启引擎。

## 安全网关与生产接入

安全模式使用[独立 Java 网关](../../engine/hbase-gateway/README.md)，不能把原生 Thrift2 端口改成 TLS 后直接连接。每个实例固定集群 ID、角色、namespace 和 HBase 身份。Engine → 网关为 TLS 1.3 双向认证，网关 → HBase 为 Kerberos + RPC `privacy`，不支持从浏览器上传 keytab 或绕过证书验证。安全网关与原生测试网关均默认关闭。

1. 在所有 Engine 副本上将 `ENGINE_HBASE_GATEWAYS` 指向受保护的 JSON 文件。以实际 `host:port` 为键，`ca`、`cert`、`key` 为 **Engine 本地** PEM 文件路径。生产示例（占位 ID 须替换）：

```json
{
  "admin-gw.example.com:9443": {
    "cluster":"cluster-id", "namespace":"demo", "access":"admin", "auth":"kerberos",
    "ca":"/run/secrets/server-ca.pem", "cert":"/run/secrets/engine-admin.pem",
    "key":"/run/secrets/engine-admin.key", "min_servers":2
  }
}
```

2. 生产设置 `ENGINE_HBASE_PRODUCTION_ENABLED=true`，关闭测试开关，配置强制生产审核标签 `production`。在数据源表单选择 **Production · mTLS + Kerberos**，填写集群 ID 和专用网关。保存为 `environment_tag=production`、`is_production=true`、`transport=mtls`、`auth_mode=kerberos`。禁止用环境标签单独放开明文源。测试模式选择 **Test · mTLS**，配置 `ENGINE_HBASE_TEST_ENABLED=true`、`auth=simple`、`auth_mode=simple`。用途和生产属性不可原地切换。
3. 查询、DML、增量 DDL 的 `access` 分别为 `""`、`dml`、`ddl`，使用 `protocol=binary` 和可见探测表。独立管理源使用 `access=admin`、`protocol=admin-v1`、空 `probe_table`，探活只检查受信网关和集群，不要求 namespace 已存在。示例：

```json
{"kind":"hbase","hbase":{"address":"admin-gw.example.com","port":9443,"namespace":"demo","access":"admin","cluster_id":"cluster-id","probe_table":"","transport":"mtls","protocol":"admin-v1","auth_mode":"kerberos"}}
```

4. 每次连接都核对 CA、证书 SAN、角色、认证方式、namespace、集群 ID 和在线 RegionServer 数。`min_servers` 至少 1，生产必须为分布式且至少 2；不足即拒绝，包括查询和执行。该检查不是 HDFS 冗余、跨主机容灾或主备切换的证明。平台到 Engine 的认证和传输保护仍需按部署要求独立配置。

## 管理工单

管理源按环境和角色检查 **DDL** 权限，`is_query=0`，独立绑定审批流和专用 HBase 规则集。按环境隔离管理源，生产操作须经审批。除平台规则外，网关还必须在 `HB_OPERATIONS` 中允许相应命令。命令只能为单个严格 JSON 对象（最多 8 KiB），必须填写 `confirm` 并核对目标。每一行是独立工单，示例不是按序执行的脚本。

| 操作 | 开关（均默认关闭） | 范围及影响 |
| --- | --- | --- |
| `drop_table` / `truncate_table` | `HBaseAllowDropTable` / `HBaseAllowTruncateTable` | 表及全部现有列族必须获准；仅接受在线可用表。先禁用再删除或保留分区截断，**数据不可由平台回滚**。 |
| `drop_family` / `modify_family` | `HBaseAllowDropFamily` / `HBaseAllowModifyFamily` | 表、目标列族均须获准。禁止删除最后一个列族。修改从完整原描述符复制，仅覆盖最大版本数及 TTL，沿用建表参数范围且不能低于最小版本数。缩短保留期可能丢失数据。 |
| `grant` / `revoke` | `HBaseAllowGrant` / `HBaseAllowRevoke` | 表、全部列族和 `HBaseAllowedPrincipals` 用户均须获准。只变动单一直接表级 `READ` 或 `WRITE`，不授予管理权限；不处理组、继承权限、全局 ACL 或网关自身账号。 |
| `create_namespace` / `modify_namespace` / `drop_namespace` | `HBaseAllowCreateNamespace` / `HBaseAllowModifyNamespace` / `HBaseAllowDropNamespace` | 仅数据源固定且列入 `HBaseAllowedNamespaces` 的 namespace，不含 `default` 或 `hbase`。只写 `yearning.description`（1–256 字节），保留其他属性。删除要求空目录。 |
| `set_balancer` / `set_normalizer` | `HBaseAllowSetBalancer` / `HBaseAllowSetNormalizer` | 必须在 `HBaseAllowedClusters` 中精确指定集群 ID。显式设置全局负载均衡或 Region 规范化开关，影响整个集群，不限当前 namespace；拒绝无状态变化的操作。 |

```jsonl
{"op":"drop_table","table":"events","confirm":"demo:events"}
{"op":"truncate_table","table":"events","confirm":"demo:events"}
{"op":"drop_family","table":"events","family":"extra","confirm":"demo:events:extra"}
{"op":"modify_family","table":"events","family":"cf","max_versions":3,"ttl_seconds":86400,"confirm":"demo:events:cf"}
{"op":"grant","table":"events","principal":"reader","action":"READ","confirm":"demo:events:reader:READ"}
{"op":"revoke","table":"events","principal":"reader","action":"READ","confirm":"demo:events:reader:READ"}
{"op":"create_namespace","description":"events","confirm":"namespace:demo"}
{"op":"modify_namespace","description":"archived events","confirm":"namespace:demo"}
{"op":"drop_namespace","confirm":"namespace:demo"}
{"op":"set_balancer","enabled":true,"confirm":"cluster:cluster-id"}
{"op":"set_normalizer","enabled":false,"confirm":"cluster:cluster-id"}
```

审批证据绑定命令、集群、网关身份和当前对象：表使用完整描述符及 Region 身份，ACL 再绑定直接权限，namespace 绑定配置，集群开关绑定原状态。非表目标在工单中标记为 `@namespace` 或 `@cluster`。执行时网关在同一 mTLS 连接收到匹配指纹才重新取证、执行并核对结果。成功影响数为一个对象，不是已删除的数据行数。外部并发没有分布式锁保障；操作前落实独立备份和恢复方案。中途失败或断连按 `unknown` 人工核对，包括表是否处于禁用状态；不能盲目重试或自动启用可能已被替换的表。


## 运行边界

[主程序策略](../../src/lib/dbengine/hbase.go)校验数据源并通过公共门面转发。`/source` 处理目录和探活，`/check` 的 `mode=query` 只做静态预检。实际查询使用 `/read`，由[引擎适配器](../../engine/internal/datasource/hbase.go)调用[查询实现](../../engine/internal/hbase/read.go)。不经过 SQL 专用 `/query`。引擎基于 Apache HBase `rel/2.5.11` 的[精简 IDL](../../engine/internal/hbasethrift/README.md)生成客户端，Thrift 编译器和 Go runtime 均为 `0.22.0`。

| 范围 | 上限与失败行为 |
| --- | --- |
| 查询输入 | 单命令 64 KiB，显式 1–16 个列族与 qualifier 组合；Scan 默认 100 行，允许 1–100，受平台更小限额约束。 |
| 连接 | 接入现有资源组及 socket 预算。每次网关操作独占一条连接，含拨号最多 10 秒（管理源 60 秒，管理帧每帧最多 32 KiB），继承更短的上游期限；取消或结束即关闭。 |
| 传输 | 单次连接累计读取最多 8 MiB，Thrift `MaxMessageSize` 设为 1 MiB，解析列表最多 1000 项；表目录最多 500 项。 |
| 返回 | 最多 1000 个单元格、单值 64 KiB、结果 JSON 4 MiB。拒绝过期标记、部分结果、越界行、非递增行键、投影外的列或重复版本。失败不返回已有部分结果。 |

这些是客户端约束，不保证网关内部实际扫描量、服务器内存或客户端断开后远端立即停止。需在网关一侧另设配额、超时并检查 scanner 回收。停用时撤销普通组授权、关闭所有副本的开关并重启，核实无在途连接，保留审计记录。

## 验证与后续发布条件

从 `engine/` 运行离线验证：

```sh
go test ./api ./internal/hbase ./internal/server -run 'HBase|AdminScope|GatewayFrames|GatewayMTLS|StrictScan|RenderFailsClosed|ScanResultBudgets' -count=1 -v
```

本地 TCP 回环可以验证序列化、路由、返回值、取消和拒绝路径，不能证明真实网关的身份、ACL 或兼容性。实机测试必须使用隔离夹具：`demo:events` 存在 `abc` 行的 `cf:q`，且允许网关在 namespace 下列出该表、读取该列。以下命令仅测试读取，不创建夹具：

```sh
ENGINE_HBASE_TEST_ENABLED=true YEARNING_HBASE_TEST_ADDR=127.0.0.1:9090 \
  go test ./internal/server -run '^TestHBaseLive$' -count=1 -v
```

未提供地址时跳过，不算实机通过。测试使用临时 HTTP 引擎的 `/source` 和 `/read`，不经过主程序账号与审批流程。需要进一步验证时，在同一命令前增加以下环境变量：

- `YEARNING_HBASE_TEST_FIXTURE=true`：要求 `demo:events` 的 `cf` 至少保留两个版本。`abc` 行 `cf:q` 先后写入 `version-one`、`pv010-live`，另写 `cf:other`。`abc:2` 和 `abd` 的 `cf:q` 分别写 `prefix-second`、`exclusive-boundary`，不创建 `no-such-key` 行。验证投影、单版本、前缀、左右边界、平台和命令行数上限及空结果。
- `YEARNING_HBASE_TEST_ACL=true`：额外准备 `demo:restricted`，同样有 `abc` 行的 `cf:q`。启用 HBase ACL，网关身份仅有 `demo:events` 表级 `READ`。验证不可见表不能探活、Get 或 Scan，表描述符不可访问，拒绝后已授权表仍能读取。

`YEARNING_HBASE_TEST_FIXTURE=true` 还会连续执行 12 次限行扫描，核对每次返回后的 socket 预算。对专用测试 JVM，可在测试前后分别运行 `jcmd <pid> GC.class_histogram -all` 和 `jcmd <pid> GC.class_histogram`，对比全部对象与存活对象。网关检查 `ClientSimpleScanner`、`ScannerCallable`，RegionServer 检查 `RegionScannerImpl`、`RSRpcServices$RegionScannerHolder` 是否回落到基线。该操作可能引起 GC 停顿，只用于独占测试环境。它能发现滞留对象，不能证明断开瞬间远端已停止。

### 平台复验

单独启动启用 HBase 的同版本测试引擎，使用上述夹具和**一次性空 MySQL 库** `yearning_hbase_ft`，账号 `pv010` 仅获该库权限。测试会创建元数据表，拒绝非空库，不删除原有业务数据。将以下值通过进程环境注入，不要写入仓库：

- `YEARNING_HBASE_TEST_ADDR`、`YEARNING_HBASE_TEST_ENGINE`、`YEARNING_HBASE_TEST_META`：分别为 Thrift2、引擎 HTTP、MySQL 的 `127.0.0.1:端口`，远程服务使用临时隧道。
- `YEARNING_HBASE_TEST_META_PASSWORD`：临时数据库口令；`YEARNING_HBASE_TEST_TOKEN`：与测试引擎一致的访问令牌。

在仓库根目录单独运行 `go test ./src/handler/personal -run '^TestHBasePlatformLive$' -count=1 -v`。用例使用实际处理器和普通用户 JWT，验证同一 WebSocket 的待审、审批通过但未授权、显式授权、在线撤权、到期、重审、脱敏、导出标记、规则热更新及审计落库。两次成功 Get 应只有两条网关连接，两次策略拒绝不应打开连接。前端 `pnpm test` 另行验证导出按钮与工作簿单元格。结束后销毁专用元数据库并关闭测试隧道。

### 变更实机验证

使用独立可销毁集群和 `pv010change` namespace、`probe` 探测表。复用上文一次性空元数据库和隔离引擎参数，在引擎和测试进程设置两个变更网关为各自的回环地址，测试进程另设 `YEARNING_HBASE_TEST_CHANGE=pv010change`。从根目录单独运行：

```sh
go test ./src/handler/order/audit -run '^TestHBaseChangesLive$' -count=1 -v
```

测试创建唯一的 `ft_` 表，通过真实变更审核、审批绑定、执行准入与记录落库路径验证撤权、定时执行身份、批次顺序及七笔成功变更。它不等待真实定时器触发。使用夹具管理身份对测试输出的表独立执行 `describe` 和 `get 'pv010change:表名','row',{COLUMN=>'cf',VERSIONS=>5}`：应看到 `cf` 为 3 版本 / 86400 秒，`extra` 为 2 版本 / 7200 秒，`cf:q` 保留 `newer`、`older`，不含 `victim`，`cf:other` 保留 `neighbor`。结束后销毁变更集群和元数据库。响应丢失与集群切换由回环测试 `TestHBaseLostReceiptAndTargetDrift` 验证。

### 分布式管理验收

仅在**独立可销毁**的 HBase 2.5.11 集群中开启。要求至少两台在线 RegionServer、ACL 可用、初始 `pv010change` 不存在、两个集群开关均开启，四个回环网关分别绑定 read、dml、ddl、admin，管理网关仅在该夹具中允许全部测试命令。Engine 按上述安全模式配置四个端点。复用 `TestHBaseChangesLive` 及空 MySQL 夹具；测试进程的 `ENGINE_HBASE_DML_GATEWAY`、`ENGINE_HBASE_DDL_GATEWAY`、`YEARNING_HBASE_TEST_READ`、`YEARNING_HBASE_TEST_ADMIN` 指向对应回环端点，另设 `YEARNING_HBASE_DISPOSABLE_CLUSTER` 为该测试集群 ID。设置 `YEARNING_HBASE_DISPOSABLE_KERBEROS=true` 可在临时 KDC 下走生产策略，必须关闭 Engine 测试开关。**禁止指向真实生产集群**。

该模式由工单新建 namespace 和唯一表，验证读写、ACL、列族修改与删除、截断前后 Get、删表、删空 namespace 及集群开关切换、恢复。使用额外管理连接确认测试 namespace 不存在，两个开关均恢复。中断时先核对工单与现场，不自动恢复未知结果。生产环境验收范围见[待验证清单](../PENDING_VALIDATION.md)。
