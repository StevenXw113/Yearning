# HBase 数据源接入方案

状态：待评估，未实施。当前没有可配置的 HBase 数据源。见[待验证清单 PV-010](../PENDING_VALIDATION.md)。

适用范围：当前 Yearning 主程序、独立审核执行引擎及 Vue 前端。本文参考现有 PostgreSQL、MongoDB、Redis、Doris 的接入方式，提出 HBase 的实现边界、接口契约及验收要求。现行公共边界见[主程序引擎契约](../../src/lib/dbengine/design.md)，本文中的新增字段、规则和文件均为设计。

## 1. 推荐路线与交付范围

推荐以 **HBase 原生数据模型 + Thrift2 网关 + Go 生成客户端**接入。沿用 MongoDB / Redis 的命令审核与执行方式，通过现有数据源、权限、查询审批、工单审批和执行记录完成闭环。HBase 不进入 `database/sql` 路径，也不将 HBase Shell 或 Ruby 脚本作为用户命令执行。

| 阶段 | 交付能力 | 发布条件 |
| --- | --- | --- |
| P0：兼容性验证 | 固定目标 HBase、IDL、Thrift 编译器和 Go runtime 版本；验证网关、协议、认证、表描述与扫描接口 | 形成真实环境兼容性记录，先证明连接和身份链可用 |
| P1：只读接入 | 数据源新增/编辑/测试；namespace、表、列族目录；Get、受限 Scan；脱敏、审批、审计 | 查询与元数据验收通过，能力目录不开放变更 |
| P2：受控变更 | 单个明确 RowKey 的 Put、指定单元格删除；普通审核、DBA 特批、执行证据和结果展示 | unknown、断连、撤权、定时/批量入口验收通过后开放 |
| P3：结构管理 | 单独评估建表、增改列族、禁用/删除表等管理操作 | 每项都有命令契约、权限、风险分类及真实验收，逐项发布 |

首个可用版本建议交付 P1；首个变更版本完成 P2。首版不开放整行/整列族删除、扫描后批量改写、Increment、Append、任意 FilterString、ACL 管理、复制管理和自动恢复。P3 不属于 P1/P2 的验收范围。

### 路线比较

| 路线 | 与现有项目的关系 | 选择理由与限制 |
| --- | --- | --- |
| Thrift2 | 引擎内 Go 连接包 + 命令适配器 | 优先路线。固定版本 IDL 有数据、扫描、描述符及部分管理接口；需要部署网关，且客户端必须匹配 transport、protocol、认证模式 [H2] |
| HBase REST | 可以复用 Go HTTP 基础设施 | 环境仅提供 REST 时再评估。需要独立网关，row key、column、value 的 REST 表示采用 Base64；不是简单替换 Thrift URL [H1] |
| Go 原生客户端 | 可以直接连接 HBase | 需要 ZooKeeper/RegionServer 网络和客户端安全能力验证；不能根据“纯 Go”或版本声明推断 Kerberos 支持 [H6] |
| Phoenix | 接近 SQL 数据源 | 需要 Phoenix 表映射及服务栈。Query Server 是独立服务，应作为另一条 SQL 接入路线设计 [H5] |

本文以 HBase `rel/2.5.11` 的 Thrift2 IDL 作为接口研究基线，不声称它是最新版本或目标集群版本。Thrift2 的该版本已有 namespace、表描述及部分管理方法，禁用管理功能是本方案的范围选择 [H2]。

## 2. 现有代码如何复用

以下入口用于复用现有契约；HBase 原生操作全部在引擎实现，现有五源能力不代表 HBase 已获得同样能力。

| 层次 | 当前入口 | HBase 接入方式 |
| --- | --- | --- |
| 能力目录 | [engine/api/engines.go](../../engine/api/engines.go)、[fetch/engines.go](../../src/handler/fetch/engines.go) | 在公共目录声明能力和对象页签，按阶段发布；契约变更后从仓库根目录执行 `go generate ./tools/contracts` |
| 持久化及连接 | [CoreDataSource](../../src/model/modal.go)、[ConnectionConfig](../../engine/api/connection.go) | 复用 `connection` JSON、公共 TLS 字段、账号字段与密码加密存储；增加严格 HBase 分支 |
| 主程序适配 | [Engine / Policy](../../src/lib/dbengine/engine.go)、[registry](../../src/lib/dbengine/registry.go)、[remote](../../src/lib/dbengine/remote.go) | 新增 `hbaseEngine` 和 `FlavorHBase`；注册业务策略，通过 Source/Read 请求引擎完成探活、目录、补全和读取 |
| 引擎数据源适配 | [datasource](../../engine/internal/datasource)、[sourceconn](../../engine/internal/sourceconn) | 新建 HBase 适配器及 `engine/hbaseconn`；原生客户端、RPC 与关闭逻辑仅在引擎运行 |
| 审核与执行 | [引擎 registry](../../engine/internal/server/registry.go)、[check](../../engine/internal/server/check.go)、[exec](../../engine/internal/server/exec.go) | 注册 HBase check/exec 分支；不把数据库写入放到主程序 adapter |
| 数据源派发 | [DataSourceToAPI](../../src/lib/calls/convert.go) | 仍由服务端加载持久化配置、校验并解密；命令中不得覆盖地址、凭据或 TLS |
| 查询通道 | [personal/query.go](../../src/handler/personal/query.go)、[engine_read.go](../../src/handler/personal/engine_read.go) | 复用查询授权、审批有效期及留痕，通过 Read 请求引擎执行有界原生读取 |
| 对象面板 | [objects.go](../../src/lib/dbengine/objects.go)、[对象面板约定](object-workspace.md) | 沿用 `InspectObject`；列族、表属性走元数据，业务值预览走查询权限与审计 |
| 规则与高危审批 | [ruleset](../../engine/ruleset/ruleset.go)、[dba.Check](../../engine/dba/approval.go)、[RuleSnapshot](../../src/lib/dbengine/common.go) | 新增 HBase 规则命名空间、方言、快照及高危分类；执行前重新校验 |
| 工单生命周期 | [持久队列](../../src/scheduler)、[业务回调](../../src/handler/order/audit/scheduler.go) | 人工、定时、自动及批量执行共用认领、复检与 unknown 保护 |

需要特别处理三处现有边界：

1. `ConnectionConfig` 的反序列化会检查根和子对象字段、重复字段及连接分支。增加结构体之外，还须同步其字段白名单、互斥分支校验和每种已有引擎的校验，避免新增后绕过契约。
2. 当前 `api.QueryReply` 只携带预检结果，并不是业务数据结果容器。HBase 元数据走 Source，实际行数据走 Read 结果契约；`/v1/query` 如需支持 HBase，只承担预检，主程序不直接连接网关读取。
3. 当前引擎 registry 要求 check 和 exec handler 都存在。P1 必须注册明确拒绝变更的 exec handler，且提交与执行后端都拒绝写入；仅隐藏前端按钮不构成只读限制。

## 3. 数据模型与能力声明

### 3.1 平台映射

| 平台概念 | HBase 映射 | 展示与校验 |
| --- | --- | --- |
| `kind` / `db_type` | 建议 `hbase` / `5` | 当前目录已有 0–4；实施时复查编号，新增常量，不改变已有编号 |
| 库 / `data_base` | namespace | `default` 也显式选择；UI 标注“命名空间” |
| 表 / `table` | namespace 内的表名 | 用户填非限定表名；服务端由已授权 namespace 构造完整表标识，拒绝嵌入另一 namespace |
| 字段结构 | RowKey、列族描述符 | 列限定符来自数据，不当成固定 schema；首版不扫描业务数据来补字段 |
| 索引 | 首版不提供 | `indexes=false`，不虚构关系型索引或主键结构 |
| 表结构页签 | 建议 `families`、`properties` | 在公共目录声明 `object_tabs`，通过 `InspectObject` 读取详情；页面同步增加标签和渲染 |
| 查询值 | `row + family + qualifier + timestamp + value` | 使用单元格长表，避免稀疏列和多版本被覆盖成一个值 |

HBase 的列限定符、RowKey 和值按字节处理；版本可见性受 timestamp、时间范围、列族保留策略等影响。时间范围下界包含、上界不包含 [H2][H4]。平台的“负责人”公共字段 `principal` 继续表示负责人，不能拿它存 Kerberos principal。

P1 建议目录：`language=json`、`resource=table`、`query=true`、`check=true`、`execute=false`、`change_types=[]`、`indexes=false`、`recovery=none`、`affect_unit=row`。P2 验收后再改成 `execute=true`、`change_types=[1]`。`check=true` 在 P1 仅表示支持读命令预检，不表示变更可用。

`Policy` 使用 `Query=FlavorHBase`、`SupportsDDL=false`、`OnlineSchemaChange=false`、`GlobalRowLimit=false`。P1 重试策略为 `RetryUnsupported`；P2 使用 `RetryByEvidence`。DDL 发布时同步 `Policy.SupportsDDL` 与目录的 `change_types`，不能只改其中一处。`TableIndexes` 返回明确不支持，调用方依据能力隐藏入口。

### 3.2 元数据边界

按 namespace → table 两层加载，表详情展示列族及其 TTL、版本保留、压缩等描述符属性。默认隐藏 `hbase` 系统 namespace，排除库设置映射到 namespace 展示过滤；排除列表不是授权机制，后端与 HBase ACL 仍独立校验。

表枚举和描述符读取应使用目标版本对应的 Thrift2 方法；不可在方法缺失或权限不足时退回业务全表 Scan。元数据展示初始上限为 500 项，超额明确提示截断；接口本身若不支持服务端分页，该展示上限不能当作 RPC 响应内存上限。连接测试依次区分 TCP/HTTP 可达、协议握手、身份验证、指定探测表描述读取。成功仅证明被测试权限；列目录成功不等于具备数据读取或写入权限。没有全局列目录权限时，可配置明确的 namespace/table 目录范围，仍须逐个验证，不自动授予全局管理权限。

## 4. 连接契约与部署

### 4.1 最小连接配置

下面仅为隔离开发环境的拟议配置，不是生产模板；端口由实际网关配置填写，不预设某个默认端口一定为 Thrift2：

```json
{
  "db_type": 5,
  "connection": {
    "kind": "hbase",
    "hbase": {
      "address": "hbase-thrift.example.internal",
      "port": 9090,
      "transport": "buffered",
      "protocol": "binary",
      "auth_mode": "simple",
      "probe_namespace": "yearning_demo",
      "probe_table": "connection_checks"
    }
  }
}
```

`buffered` / `binary` 只是 P0 优先验证的组合；服务端模式必须相符。首版实现只接受经过验证的组合，不做协议、认证方式或 Thrift1/Thrift2 的自动降级。认证 `simple` 的含义是无可靠客户端身份认证，仅允许隔离开发验证；用户名字段不因此成为数据库认证证据。该模式不接受非空密码，也不伪装成“账号密码登录”。

地址只允许明确主机及独立端口，不允许内嵌凭据；不回退公共 `ip/port`。`probe_namespace` / `probe_table` 必须成对配置。测试连接读取表描述，不创建探测表，不执行业务写入。数据源地址搜索需同步扩展 `SourceAddressFilter` 的 `connection.hbase.address` 分支。

### 4.2 生产安全门槛

生产发布前必须在 P0 选定并跑通一条身份链：

| 场景 | 要验证的内容 | 平台实现要求 |
| --- | --- | --- |
| socket Thrift2 + SASL/Kerberos | Go 客户端 SASL 能力、票据续期、服务 principal、服务端 QOP、运行模式 | 单独增加 Kerberos 配置和受控 `credential_ref`；keytab 不放普通 connection JSON，不复用负责人字段 |
| Thrift2 HTTP + 受保护 HTTPS 入口 | 目标版本 HTTP 模式、SPNEGO 或网关入口认证、TLS 与后端身份映射 | 单独设计 HTTP endpoint/path 与认证分支，复用 CA/客户端证书字段前证明链路确实支持；代理必须屏蔽直接绕过入口的访问 |

Thrift SASL 与 framed transport 不兼容；HTTP HTTPS 与普通 socket 的安全配置不能混为一谈。网关持有 keytab 连接 HBase，并不能证明访问网关的 Yearning 客户端已被认证 [H3]。因此，不承诺给普通 Thrift socket 配公共证书字段就能启用服务端 TLS；未实现的 TLS/认证组合必须拒绝。

P0 产物必须写清客户端→网关、网关→HBase 两段认证和加密、实际 HBase 服务身份及其 ACL。平台用户先经过 Yearning 权限校验；若数据库侧使用共享服务身份，HBase 看到的就是该身份，不能宣称完成逐用户透传。Thrift2 的 visibility labels 与代理用户是不同能力，不接受用户命令自行指定任意 `doAs`、授权标签或连接身份 [H2][H3]。

安全模式没有验证通过时，P1 仅能作为隔离环境功能交付，生产接入仍为阻塞项。已有密码保留、TLS 字段省略保留与显式清空、列表隐藏密钥及连接错误脱敏行为在新增分支中继续执行。

### 4.3 引擎连接包

新增 `engine/hbaseconn`：统一构造客户端、设置 context/网络 deadline、限制消息大小、关闭连接和 scanner。生成代码隔离在 `engine/internal/hbasethrift`，保留 IDL 版本、来源、生成工具版本与许可证；业务包只使用窄接口，不依赖整套生成类型。

初版每个请求独占客户端，结束关闭，避免并发复用非线程安全连接。P2 不启用客户端、代理或上层的写入自动重试。连接测试、元数据和查询在引擎共用配置解析；引擎部署位置必须能访问网关，主程序只需访问引擎。探活和真实操作分别验证。

## 5. 命令与查询契约

### 5.1 统一 JSON，不执行 Shell

工单继续将命令原文保存在既有 `sql` 字段，`data_base` 保存 namespace。新增 `engine/hbasecommand`，供提交保底、审核、查询和执行共同解析，生成不可变的类型化命令。限制为一个 JSON 对象；拒绝未知字段、重复字段、尾随内容和操作不允许的字段。

P1 Get 示例，namespace 来自当前授权选择：

```json
{
  "op": "get",
  "table": "events",
  "row": {"encoding": "utf8", "value": "event:1001"},
  "columns": [{"family": "cf", "qualifier": {"encoding": "utf8", "value": "status"}}],
  "max_versions": 1
}
```

P1 Scan 示例：

```json
{
  "op": "scan",
  "table": "events",
  "prefix": {"encoding": "utf8", "value": "event:"},
  "columns": [{"family": "cf", "qualifier": {"encoding": "utf8", "value": "status"}}],
  "limit": 100,
  "max_versions": 1
}
```

Scan 必须给出非空 prefix，或合法的 startRow/stopRow 有界范围，两种方式互斥；后端按字节顺序比较范围。首版仅正向、最新可见版本、显式列投影，不开放全表扫描、自由过滤器或跨 namespace。prefix 转换成服务端范围，不支持通配符；全为 `0xff` 的 prefix 无有限上界，首版拒绝该情形。prefix/范围可减少误操作，但不保证底层扫描量很小。

RowKey、qualifier 和 value 使用统一 `{encoding,value}` 字节包装，支持严格 UTF-8、Base64、hex；Base64/hex 先校验再解码，不进行 Unicode 归一化。family 使用目标 HBase 接受的列族名并读取描述符验证。用户表名不拼接 shell，不套用 SQL 标识符正则。

timestamp 输入和输出使用十进制字符串，在后端解析为合法 int64，避免 JavaScript 精度丢失。P1 固定 `max_versions=1`；历史版本、时间范围查询需要另行发布，届时明确 `[min,max)` 语义和列族保留的限制。

### 5.2 预算与分页

以下为建议初始预算，实施时固化默认值、范围及零值语义。有效值取平台硬上限、规则集和请求值中更严格的一项；零值表示采用默认值，不能关闭限制。

| 项目 | 建议默认值 | 初始硬上限 |
| --- | --- | --- |
| 单页行数 | 100 | 1,000 |
| 返回单元格数 | 1,000 | 10,000 |
| 解码后接受的单值大小 | 64 KiB | 1 MiB |
| 完整响应接受大小 | 4 MiB | 16 MiB，包含 Base64 膨胀及序列化开销 |
| 请求执行时间 | 10 秒 | 30 秒 |
| 单用户、单数据源并发 | 2 | 初版固定 2，满额立即拒绝 |
| 客户端续页 token 有效期 | 60 秒 | 60 秒 |

有界 Scan 使用请求内 scanner：创建后按小批读取，在成功、超预算、取消、异常时均关闭；清理使用独立短 context。底层连接异常导致关闭失败时丢弃连接并记录 scanner 清理失败，不宣称服务端资源立即消失。[H2][H7]

跨 HTTP/WebSocket 请求不把 Thrift scanner ID 发给前端。续页 token 采用服务端认证加密，绑定用户、source_id、配置指纹、namespace/table、列投影、查询参数哈希、最后完整返回的 RowKey、截止时间。下一页重新打开 scanner；固定 2.5.11 IDL 没有 `includeStartRow/includeStopRow`，采用包含式 startRow，仅跳过与上页末键字节完全相等的完整一行，并额外预留该行的读取预算。`TScan.limit` 与每批读取数同步设限。不能用字符串加一推算下一个 RowKey。[H2]

关闭行拆分相关的 batch 设置，不将部分行当作完整行分页；若实际返回部分行则合并并受字节预算约束，无法完成时明确报错。预算在下一行之前耗尽时，只以最后完整已返回行生成 token；单行本身超预算时明确报错，避免生成永远停在同一位置的 token。并发变更、TTL 及 region 变化下不保证跨页快照一致性。

接收消息上限、context、服务端 scanner 参数和结果预算分别生效。结果检查可能发生在 Thrift 解码之后，不能据此声称有 16 MiB 内存硬上限；少量结果也不代表少量底层扫描。`more` 需靠有界额外读取确认，未确认时返回“已达到预算，可能还有数据”，不写成已知完整结果。

### 5.3 返回、脱敏与审计

查询返回单元格长表，至少包含 `row_key`、`family`、`qualifier`、`timestamp`、`value`、`value_encoding`。以 Base64 为无损原始表示，可另给可读预览。行数和单元格数分别展示，不把版本数当行数。脱敏以实际 family/qualifier 的来源为依据，覆盖原始值、预览、导出和复制；没有可靠来源匹配时采用保守遮蔽。

RowKey 本身也可能含敏感信息，不能默认豁免。脱敏在数据发送到浏览器前完成；不得在显示遮蔽值的同时返回可恢复原值的 Base64/hex。对象页禁止旁路获取值。每次查询和续页重验授权、只读访问模式及查询审批有效期；长连接不能保留已经撤销的权限。

日志只记录操作者、数据源 ID、namespace/table、操作、预算、耗时、截断和错误分类；应用日志不输出凭据或完整值。命令原文及敏感 RowKey 的审计留存沿用受权限保护的工单/查询记录，不混入普通运行日志。指标标签不使用 RowKey、完整命令或任意表名，避免高基数。

## 6. P2 变更、规则与执行结果

### 6.1 允许的写入

P2 只接收一个 RowKey 的一组 Put，或一个 RowKey 上明确指定 family/qualifier 的 `delete_cells`。操作类型在解析时区分，工单查询命令不能提交到变更入口。每单最大 100 个单元格、解码后 1 MiB 命令载荷；禁止跨表、扫描选择、持久化参数覆盖和 `SKIP_WAL` 等客户端 durability 覆盖。

Put 是单元格写入，不保证是“新增一行”；同一列的版本、timestamp 和可见值会受既有数据及列族策略影响 [H2][H4]。首版不提供任意历史 timestamp 写入或单元格 TTL 覆盖。服务端生成的写入时间可能使重放产生额外版本，因此即使业务值相同也不自动重放。

`delete_cells` 强制显式删除语义：`exact_version` 需指定 timestamp，只删除该版本，映射到 `DELETE_COLUMN=0`；`through_timestamp` 需指定截止 timestamp，删除该时间及之前版本，映射到 `DELETE_COLUMNS=1`。一个命令内所有目标列共用外层 `TDelete.timestamp`，不承诺逐单元格独立删除时间。IDL 默认 `deleteType` 为 `DELETE_COLUMNS`，实现必须显式赋值；不提供“删除最新一条”或省略列信息的删除。删除标记及保留策略不等于物理立即擦除，也不能靠 Put 前镜像保证恢复所有版本 [H2][H4]。

### 6.2 规则组织

新增平台侧与引擎 API 的类型化 `HBaseRules`，分别按当前约定序列化到 `hbase` 命名空间，增加 `DialectHBase`、规则映射、管理界面、导入导出白名单和 `RuleSnapshot`。首版采用 Redis 风格的类型化配置，`SupportsRuleDefinition=false`；无需为了新增引擎同时改造整个规则框架。

| 拟议规则/保护 | 处理方式 |
| --- | --- |
| `HBaseNamespaceAllowlist` / `HBaseTableAllowlist` | 对解析后的目标做允许范围检查；限制存在时元数据与执行一致生效 |
| `HBaseRequireScanBounds` | prefix 或范围必填，不能降级关闭 |
| `HBaseRequireProjection` | 显式选择列，拒绝默认读取所有列族 |
| `HBaseMaxReadRows` / `HBaseMaxReadCells` / `HBaseMaxResultBytes` | 执行时预算，并结合平台硬上限 |
| `HBaseQueryTimeoutMS` | 统一查询 context 与网络 deadline |
| `HBaseMaxWriteCells` / `HBaseMaxWriteBytes` | 在连接前按解码后实际内容检查 |
| `HBaseRowKeyPrefix` | 可选业务键范围约束，按解码后的 bytes 比较 |
| `HBaseRequireExplicitDeleteVersion` | 删除版本/截止时间及列信息必填，不能降级关闭 |
| `HBaseWriteRisk` / `HBaseDeleteRisk` | 写入覆盖与版本风险提示、删除风险提示；普通告警级别与特批独立 |

未知操作、只读模式、认证不支持、越权、硬预算和未实现功能属于硬拒绝，不能被 `observe` 或 DBA 特批绕过。允许配置级别的业务提示继续采用现有 error / warn / observe，三种级别不改变执行能力。

所有 P2 写入建议绑定审批内容与目标数据源配置摘要，内容修订、规则或连接变化后重新审核。不能直接把现有 PostgreSQL 专用对象审阅哈希当 HBase 对象证据。`dba.Check` 新增 HBase 解析分支，同时更新引擎 `hasDBAPolicy` 的 kind 白名单，确保进入已有特批保护。P2 Put 和删除均要求特批，执行前复检普通规则与特批，未满足时在连接目标执行数据源前拒绝。普通规则复检应调用 HBase 自身校验，不沿用只针对 SQL 方言的分支。

### 6.3 状态、影响数与恢复

继续使用 `not_started/succeeded/failed/partial/unknown`。P2 仅单 RowKey，未派发可证明为 `not_started`；收到成功响应为 `succeeded`；超时、丢失响应或传输异常发生在可能派发之后则为 `unknown`，不得根据错误文本推断未写入。若后续扩展多 RowKey，必须再定义逐项执行证据和 partial 聚合，不能直接使用整批成功/失败布尔值。

`affect_unit=row`。Put/delete 的常规成功应答不提供类似 SQL 的实际受影响行数，因此默认 `affected_known=false`；提交 1 个 RowKey、若干单元格仅作为请求范围展示，不冒充实际改变数量。无真实变更、已不存在单元格和版本覆盖等情形不能从“请求成功”得出影响了 1 行。

P2 采用现有 `RetryByEvidence`：仅当所有持久化执行证据均证明 `not_started` 才能重派；unknown 先人工核对。执行前先提交 unknown 保护记录，人工、定时、自动任务、批量入口统一遵守。主程序到引擎 Exec、网关客户端和中间代理都不得自动重放写入。

`recovery=none`，不生成 SQL 回滚，也不提供自动恢复。多版本不构成数据库备份或事务恢复保证；删除标记、TTL、最大版本数、并发写入和 compaction 均影响能否恢复 [H4]。如后续提供前镜像候选，应另外评估容量、密文存储、审批、来源绑定及并发前置条件，再发布 `manual_review`。

## 7. 改动清单

| 模块 | 计划变更 |
| --- | --- |
| `engine/api/engines.go`、`connection.go`、`rules.go`、`api.go` | 能力、连接分支、严格解码、规则类型与命名空间；生成客户端不泄漏到公共线缆契约 |
| `engine/hbaseconn/`、`internal/hbasethrift/`（新增） | 配置、连接、RPC/资源生命周期、固定版本生成物 |
| `engine/hbasecommand/`、`hbase/`、`internal/hbasecheck/`（新增） | 共享命令语义、只读数据访问/受控执行、规则校验 |
| `engine/internal/server/registry.go` 及 HBase handler（新增） | 静态/实时预检、拒绝未开放能力、受控 Exec、错误与状态映射 |
| `engine/internal/datasource/`、`internal/sourceconn/` 的 HBase 适配（新增） | Source/Read 分派、原生连接、目录、预算、脱敏和结果转换 |
| `engine/dba/`、`engine/ruleset/`、`src/engine/`、`manage/roles/` | 方言、特批、双侧规则契约、默认值、导入导出和规则配置页数据 |
| `src/model/hbase.go`、`src/lib/dbengine/hbase.go`（拟新增） | 类型常量、持久化配置校验、远程门面与业务策略；对象页签取公共能力目录，不创建原生连接 |
| `src/lib/dbengine/engine.go`、`common.go`、`src/lib/calls/` | Flavor、策略、规则快照、地址筛选、请求构造和凭据净化 |
| `src/handler/personal/query.go`、`engine_read.go` 及必要的 HBase 入口（新增） | 查询/续页请求、准入、取消、授权与审计；实际读取及脱敏归引擎 |
| `front/src/apis/db.ts`、`engines.ts`、`views/manager/db/connection.ts`、`dbModal.vue` | 连接联合类型、专属配置、测试反馈；禁止按现有 SQL 表单直接发送公共 ip/port |
| `front/src/views/query/`、`components/editor/`、`components/objectInspector/` | JSON 模板、namespace/列族名称、单元格长表、编码/时间戳、续页和页签 |
| `front/src/views/apply/`、`views/manager/rules/`、`assets/database/` | 按目录开放入口、HBase 规则、图标与许可；P1 不显示变更入口 |
| `docker/`、`scripts/`、`docs/` | 隔离测试环境、HBase/网关版本与安全配置记录、用户及部署说明 |

`connection` 和规则采用已有 JSON 持久化，核心表暂不需要为 HBase 单独建列；安全凭据引用、审批证据若需要新增存储，应在 P0/P2 设计中明确迁移。新增认证数据不能无审查塞进普通 JSON。主程序、引擎、前端协调升级，旧版本读到 HBase 配置应拒绝而不是按默认 MySQL 执行。

## 8. 验收与上线

以下是实施阶段的验收要求，不能作为已通过记录。实际进展、证据与剩余缺口只在[待验证清单 PV-010](../PENDING_VALIDATION.md)维护。

| 范围 | 必须证明的行为 |
| --- | --- |
| P0 兼容性 | 目标版本和版本锁定；正确/错误 Thrift 协议；两段身份与加密；证书错误/票据过期；主程序到引擎、引擎到网关分别可达 |
| 连接管理 | kind/分支互斥、重复/未知字段拒绝；无旧字段回退；保存与测试；凭据省略/清空；只读账号不具备写权限 |
| 元数据 | 多 namespace、default namespace、空表、多列族、受限目录权限；方法缺失与权限错误分别报告；不采样业务值 |
| 查询 | 非 UTF-8/零字节/边界 RowKey、Base64/hex 往返；范围边界；列投影；无匹配；大单行/多版本；非法扫描拒绝 |
| 查询治理 | 行/单元格/字节/时间/并发超额；取消和关闭 scanner；续页 token 篡改/过期/跨用户/配置变化；跨页非快照行为 |
| 授权与脱敏 | 连接后撤权、审批到期、越 namespace、业务值预览、复制/导出及二进制原值均不绕过遮蔽 |
| P2 写入 | Put 的覆盖与版本行为；精确版本删除/截止时间删除；审批修订失效、普通 error 不被特批豁免；禁用命令在连接前拒绝 |
| 执行证据 | 成功后断连/响应丢失为 unknown；已不存在单元格不误报已知影响数；unknown 不自动重试；各工单入口共享保护 |
| 回归 | MySQL、PostgreSQL、MongoDB、Redis、Doris 的目录、连接保存、查询及工单入口不被新增分支改变 |

先在专用 `yearning_demo` namespace 验证并保留脱敏证据：代码版本、HBase/网关版本、IDL 哈希、认证模式、ACL 范围、用例结果及未覆盖项。P1 发布后用独立只读账号运行；P2 使用另一条仅有业务范围写权限的数据源，验证通过再开放 `execute`。回退时先关闭能力入口和定时/自动派发，保留历史配置及执行记录；在途 unknown 工单先核实，不能用降级版本重新执行。

实施前需从环境确认：目标 HBase 版本与发行版、Thrift2 是否可开及实际入口、认证与加密要求、namespace/table/列族范围、RowKey/值编码，以及是否必须首期支持结构变更。这些条件决定 P0 结果，不影响先按本文完成适配器和命令契约设计。

## 9. 官方资料

外部接口事实以对应版本原始资料为准；在线文档可能随时间变化，实施时固化目标版本。

- [H1] [Apache HBase External APIs](https://hbase.apache.org/docs/external-apis)：REST 与 Thrift 接口说明。
- [H2] [Apache HBase 2.5.11 Thrift2 IDL](https://raw.githubusercontent.com/apache/hbase/rel/2.5.11/hbase-thrift/src/main/resources/org/apache/hadoop/hbase/thrift2/hbase.thrift)：binary 类型、读写、扫描、namespace/table 描述及部分管理方法。
- [H3] [Apache HBase Client Access Security](https://hbase.apache.org/docs/security/client-access)：网关与客户端身份、SASL、传输及授权边界。
- [H4] [Apache HBase Reference Guide](https://hbase.apache.org/book.html)：数据模型、版本、删除、TTL 与一致性语义。
- [H5] [Apache Phoenix Query Server](https://phoenix.apache.org/server.html)：Phoenix SQL 与薄客户端服务路线。
- [H6] [gohbase README](https://raw.githubusercontent.com/tsuna/gohbase/master/README.md) 与 [Region RPC 客户端源码](https://raw.githubusercontent.com/tsuna/gohbase/master/region/client.go)：原生 Go 路线及安全能力核查入口；master 未固定版本，不作为生产兼容承诺。
- [H7] [Apache HBase 2.5.11 Thrift2 handler](https://raw.githubusercontent.com/apache/hbase/rel/2.5.11/hbase-thrift/src/main/java/org/apache/hadoop/hbase/thrift2/ThriftHBaseServiceHandler.java)：scanner 生命周期及服务端实现。
