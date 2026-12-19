# PV-010 · HBase Thrift2 只读接入

状态：**隔离测试环境的只读链路已实现，默认不连接网关。真实集群与权限验收未完成，不支持生产使用。** [待验证清单](../PENDING_VALIDATION.md) · [引擎边界](engine-ownership-implementation.md)

## 能力与约束

| 项目 | 当前行为 |
| --- | --- |
| 数据源 | `db_type=5`、`kind=hbase`、`language=json`。一个源绑定一个 namespace，不允许系统 namespace `hbase`；表名不带 namespace。 |
| 元数据 | 连接测试读取探测表描述符；树列出当前 namespace 的表，结构页只显示 RowKey 和列族，可附带最大版本数、TTL。没有固定 qualifier 目录，不扫描业务行推断结构。 |
| 查询 | 只接受单对象 JSON 的 Get 或有界 Scan。先静态校验，再用描述符核对表和列族，最后读取最新单版本。无 SQL、Shell、任意过滤器、自动补全或 AI 助手。 |
| 变更 | `execute=false`、`change_types=[]`、`recovery=none`，无 DDL/DML、重试、恢复或自动任务。主程序拒绝提单，引擎拒绝非查询审核和执行。 |

选择一个固定 namespace 是为了避免要求全局目录权限；**探测表不是表白名单**，实际可见范围还取决于网关身份和集群 ACL。Scan 使用一次性 `getScannerResults`，不在主程序和引擎之间传递 scanner ID，也不跨请求保留连接。达到上限不代表已经读完，更不是一致性快照。

## 配置与授权

1. 使用仅含合成数据的独立集群和只读 Thrift2 网关。仅支持 TCP buffered / binary / simple，不支持 framed、compact、HTTP、SASL、Kerberos、TLS 或用户身份透传。该连接没有客户端认证和链路加密。仅让测试引擎访问指定网关，并在网络侧限制出站目标。环境标签不能证明网络已隔离。
2. 同步升级主程序、引擎和前端。在每个测试引擎进程设置 `ENGINE_HBASE_TEST_ENABLED=true` 并重启。能力目录、配置校验和本地 namespace 展示不依赖此开关；关闭时真正的网关操作失败，不回退到其他驱动。
3. 在数据源管理选择 HBase，填入网关主机和实际端口、namespace、探测表及负责人。示例端口并非自动探测结果。`environment_tag=test`、`is_query=1`、`rule_id=0`、`is_production=false`；若全局生产标签包含 `test` 也会拒绝。不能填写公共地址、账号口令、证书或认证库。配置复用 `CoreDataSource.connection`，无需新表。
4. 先测试连接，保存后给需要的普通权限组**显式授予查询权限**。HBase 新源不默认授权给所有组。连接测试成功不代表具备列目录或读数据权限。开启查询审批时须先获批；普通查询仍走现有授权、审批复核、审计和导出控制。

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

## 查询示例

选择 `demo`。空编辑器中的 **Get JSON** 和 **Scan JSON** 只插入模板，不自动执行。右键表结构获取列族，具体 qualifier 需由业务方提供。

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
- 非空 `insulate_word_list` 一律遮蔽 RowKey、qualifier 和 value，`value_encoding=masked`。**结果脱敏不改写输入命令**；查询记录会保留原始 JSON，不要把真实敏感行键或凭据放入测试命令。

## 运行边界

[主程序策略](../../src/lib/dbengine/hbase.go)校验数据源并通过公共门面转发。`/v1/source` 处理目录和探活，`/v1/check` 的 `mode=query` 只做静态预检。实际查询使用 `/v1/read`，由[引擎适配器](../../engine/internal/datasource/hbase.go)调用[只读实现](../../engine/internal/hbase)。不经过 SQL 专用 `/v1/query`。引擎基于 Apache HBase `rel/2.5.11` 的[精简 IDL](../../engine/internal/hbasethrift/README.md)生成客户端，Thrift 编译器和 Go runtime 均为 `0.22.0`。

| 范围 | 上限与失败行为 |
| --- | --- |
| 输入 | 单命令 64 KiB，显式 1–16 个列族与 qualifier 组合；Scan 默认 100 行，允许 1–100，受平台更小限额约束。 |
| 连接 | 接入现有资源组及 socket 预算。每次网关操作独占一条连接，含拨号最多 10 秒，继承更短的上游期限；取消或结束即关闭。 |
| 传输 | 单次连接累计读取最多 8 MiB，Thrift `MaxMessageSize` 设为 1 MiB，解析列表最多 1000 项；表目录最多 500 项。 |
| 返回 | 最多 1000 个单元格、单值 64 KiB、结果 JSON 4 MiB。拒绝过期标记、部分结果、越界行、非递增行键、投影外的列或重复版本。失败不返回已有部分结果。 |

这些是客户端约束，不保证网关内部实际扫描量、服务器内存或客户端断开后远端立即停止。需在网关一侧另设配额、超时并检查 scanner 回收。停用时撤销普通组授权、关闭所有副本的开关并重启，核实无在途连接，保留审计记录。

## 验证与后续发布条件

从 `engine/` 运行离线验证：

```sh
go test ./api ./internal/hbase ./internal/server -run 'HBase|StrictScan|RenderFailsClosed|ScanResultBudgets' -count=1 -v
```

本地 TCP 回环可以验证序列化、路由、返回值、取消和拒绝路径，不能证明真实网关的身份、ACL 或兼容性。实机测试必须使用隔离夹具：`demo:events` 存在 `abc` 行的 `cf:q`，且允许网关列出 namespace 下的表、查看描述符及读取该列。以下命令仅测试读取，不创建夹具：

```sh
ENGINE_HBASE_TEST_ENABLED=true YEARNING_HBASE_TEST_ADDR=127.0.0.1:9090 \
  go test ./internal/server -run '^TestHBaseLive$' -count=1 -v
```

未提供地址时跳过，不算实机通过。验证记录与关闭条件见 [PV-010](../PENDING_VALIDATION.md)。

- **P0 / P1**：固定目标发行版、网关参数与身份链，实测允许和拒绝场景、断连、撤权、审批与审计。生产接入须另行实现并验证身份认证、传输加密和权限隔离，不得只放宽标签或打开测试开关。
- **P2（未开放）**：只读验收通过后再评估独立写入身份、单行 Put 和精确单元格删除。须绑定审批内容、版本语义和目标配置，执行前复核规则与 DBA 特批，派发前持久化 `unknown` 保护记录。响应丢失后不得自动重放，需覆盖批量、定时与撤权路径。
- **P3（独立评估）**：结构管理与集群管理不复用只读权限；逐项定义命令、授权与真实验收条件，不作为 P1 的隐含能力。
