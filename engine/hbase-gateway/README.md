# Yearning HBase 安全网关

这是与 Engine 配套部署的独立 Java 进程，不是原生 `thrift2` 端口。一个实例固定一个集群、namespace、角色和 HBase 身份。Engine 使用 TLS 1.3 双向认证，网关使用 Hadoop UGI + keytab 登录 HBase，要求 RPC `privacy`，不透传 Yearning 用户。平台仍负责用户授权、审批、规则和执行审计。**仅允许相应 Engine 通过专网访问；持有受信客户端私钥等同于可直接调用该网关。** 不要复用通用客户端 CA 或在网关上接收用户上传的证书、密钥或命令行参数。

## 编译与运行

以 Apache HBase 2.5.11 二进制发行版、JDK 11 为例。使用发行版相同的客户端、Thrift 和 Hadoop 依赖。HBase 或依赖升级后须重新编译并做隔离验证。以下为 Linux 命令，在本目录运行：

```sh
mkdir -p /opt/yearning/gateway
javac -cp "$HBASE_HOME/lib/*" -d /opt/yearning/gateway Gateway.java AdminPlan.java
export HBASE_CLASSPATH="/opt/yearning/gateway:${HBASE_CLASSPATH:-}"
export HB_BIND=127.0.0.1 HB_PORT=9443 HB_ROLE=admin HB_NAMESPACE=demo
export HB_CLUSTER='<实际集群 ID>' HB_AUTH=kerberos
export HB_PRINCIPAL='yearning-admin@EXAMPLE.COM' HB_KEYTAB=/run/secrets/admin.keytab
export HB_KEYSTORE=/run/secrets/server.p12 HB_PASSWORD_FILE=/run/secrets/store-password
export HB_CLIENT_CA=/run/secrets/engine-admin-ca.pem
export HB_OPERATIONS=modify_family,drop_family
exec "$HBASE_HOME/bin/hbase" Gateway
```

- `HB_BIND` 仅绑定 Engine 可达的专用接口。PKCS#12 的密钥与库使用相同口令，口令从只读文件获取。服务端证书 SAN 须匹配数据源主机或 IP。`HB_CLIENT_CA` 是只为对应 Engine 角色签发客户端证书的专用 CA。按用途拆分信任，限制文件访问，证书或 keytab 更新后滚动重启。不要把这些文件打进镜像或写入元数据库。
- 配置 `krb5.conf`、正反向 DNS、时间同步、ZooKeeper JAAS、`core-site.xml` 和 `hbase-site.xml`。必须设置 `hadoop.security.authentication=kerberos`、`hbase.security.authentication=kerberos`、`hbase.security.authorization=true`、`hbase.rpc.protection=privacy`、`hbase.cluster.distributed=true`，配置目标 quorum 以及正确的 Master、RegionServer 服务 principal。开启服务端 ACL；校验 HBase 和 ZooKeeper 认证与审计，禁止 simple 回退。网关每次连接检查票据续期。仅在可销毁夹具中可使用 `HB_AUTH=simple` 和 `HB_ISOLATED_TEST=true`，Engine 生产模式不接受该组合。
- `HB_ROLE=read|dml|ddl|admin`。只读、单元格操作、建表及新增列族分别使用受限的 Thrift2 方法；`dml` 要求 `hbase.thrift.readonly=false`。所有角色都需要读取集群 ID 和在线 RegionServer 数。为每一角色按目标表或 namespace 最小授权，不使用超级用户。`admin` 只接受 [AdminPlan](AdminPlan.java) 中且已在 `HB_OPERATIONS` 显式启用的操作，英文逗号分隔。建议表管理、ACL、namespace 和集群开关各用不同端口、凭据和操作集，尤其不要给表管理身份全局权限。
- 每实例最多 8 个并发连接，读超时 15 秒。TLS 握手后网关先返回协议版本、真实集群 ID、角色、namespace、认证模式及在线节点数。管理命令经长度限定的 JSON 帧传输，网关先返回对象指纹；预检、审批或探活到此关闭连接。仅在同一连接收到匹配指纹的提交帧时才串行复核并执行操作。锁只覆盖本实例，不能排除外部变更。禁止在代理或任务层重放请求。生产发布前验证证书轮换、身份隔离、超时、告警和独立恢复方案。

Engine 白名单示例与工单参数见[接入指南](../../docs/engine-refactor/hbase-datasource-design.md#安全网关与生产接入)。

## 隔离验证

仅在无外网、临时文件系统的独立测试 JVM 运行登录测试，使用发行版自带 Kerby 和临时 keytab，不能指向现有 keytab。不要打包测试类到线上目录。

```sh
build=$(mktemp -d)
javac -cp "$HBASE_HOME/lib/*" -d "$build" Gateway.java AdminPlan.java test/LoginTest.java
HB_NAMESPACE=fixture HB_ROLE=admin HB_AUTH=kerberos HB_CLUSTER=test \
  HB_PRINCIPAL=fixture@EXAMPLE.COM HB_KEYTAB="$build/fixture.keytab" \
  HBASE_CLASSPATH="$build" "$HBASE_HOME/bin/hbase" LoginTest
```

此测试仅验证登录。完整分布式工单验收必须另起隔离集群，见[变更实机验证](../../docs/engine-refactor/hbase-datasource-design.md#变更实机验证)。
