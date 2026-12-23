# HBase Thrift2 隔离绑定

`readonly.thrift` 是从 [Apache HBase rel/2.5.11 原始 IDL](https://raw.githubusercontent.com/apache/hbase/rel/2.5.11/hbase-thrift/src/main/resources/org/apache/hadoop/hbase/thrift2/hbase.thrift) 提取的只读子集，遵循 [Apache License 2.0](LICENSE)，见 [NOTICE](NOTICE)。上游文件 SHA-256：`60ad7c38cac0e5b42f073ce96076b4cdf3b27deb292d38a3c0b96846594404d2`。

保留 `getTableNamesByNamespace`、`getTableDescriptor`、`get`、`getScannerResults` 的方法名、参数和字段编号及线类型。修改了本地服务名和部分类型名，省略无关字段、默认值与其他操作；不使用 multiplexed protocol。生产代码只用客户端，生成的 processor 用于回环测试。只读接口不引入写入、管理或持久 scanner 接口。独立的 [changes.thrift](../hbasechange/changes.thrift) 引用上述相同版本的类型，保留 `getClusterId`、`tableExists`、`put`、`deleteSingle`、`createTable`、`addColumnFamily`。`TVersion` 对应上游 `TColumn`，要求显式限定符和时间戳，`deleteType` 必须传 `DELETE_COLUMN=0`，禁止依赖上游默认值。

在 `engine/` 下用 Apache Thrift 0.22.0 重新生成（Go runtime 版本见 [go.mod](../../go.mod)）：

```sh
thrift --gen go:skip_remote,package_prefix=engine/internal/ -out internal internal/hbasethrift/readonly.thrift
thrift --gen go:skip_remote,package_prefix=engine/internal/ -out internal internal/hbasechange/changes.thrift
gofmt -w internal/hbasethrift internal/hbasechange
go test ./internal/hbase ./internal/server -run 'HBase|StrictScan|RenderFailsClosed|ScanResultBudgets'
```

不要手改生成的 Go 文件。升级时对照原始 IDL，特别检查 `TScan.limit`、`TResult.partial`、列族版本和 TTL；用完整上游 IDL 生成的服务端复验二进制收发，再按[隔离实机验收](../../../docs/engine-refactor/hbase-datasource-design.md)检查实际网关。
