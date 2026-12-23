# 待验证事项

## PV-009 · 主程序单主多备切换

- **现有证据**：模拟锁与请求测试覆盖默认互斥、备用等待、晋升前复核、初始化失败、失锁退出及排空超时；队列测试覆盖中断认领、执行证据和 OSC 停止轮询。这些测试未连接真实 MySQL，也未运行真实 Kubernetes 切换。
- **验证环境**：仅使用隔离 MySQL、测试引擎和可销毁的测试数据。在根目录设置 `YEARNING_TEST_META_DSN` 后运行 `go test ./src/service -run '^TestAcquireInstanceLock$' -count=1 -v`；为可创建独立测试库的账号设置 `YEARNING_OSC_TEST_DSN` 后运行 `go test ./src/handler/order/audit -run '^TestPersistentExecutionQueueLive$' -count=1 -v`。确认用例实际执行，不能把 SKIP 算作通过。
- **演练及关闭条件**：按 [Kubernetes 指南](DEPLOY_K8S.md)启动两个同版本主程序。分别演练正常退出、主进程异常退出、持锁会话断开及长任务排空超时。记录旧主停止、备机接管及唯一就绪端点恢复时间。核对只有主实例执行迁移和定时任务，没有并发派发、重复统计或审计丢失；未派发的认领可恢复，未知写入不重放，远程 OSC 只按日志对账。

## PV-010 · HBase 目标生产环境验收

- **现有边界**：已在隔离环境部署双 RegionServer、单 Master、ZooKeeper 和临时 KDC，使用 mTLS、Kerberos 与 HBase RPC `privacy` 验证生产配置路径。多容器共享一台主机和测试存储，不能证明企业 KDC、跨机 HDFS、HA 和容量满足生产要求。
- **关闭条件**：由环境负责人按[接入指南](engine-refactor/hbase-datasource-design.md#安全网关与生产接入)核验目标网络、独立服务身份与最小 ACL、生产强审、证书轮换和票据续期。在等价隔离环境演练 Master 切换、RegionServer 下线、超时对账和备份恢复；真实生产仅做经批准的探活及只读验证，不运行破坏性测试夹具。

## PV-011 · 企业平台登录与容器部署

[Compose](DEPLOY_DOCKER.md) 和 [Kubernetes](DEPLOY_K8S.md) 的三组件部署尚未实机联调。使用已有隔离平台库，分别核对首次初始化、就绪、页面和 WebSocket。按[平台 SSO 指南](SSO_HTTP.md)登记实际入口，验证私有 IP 的 HTTP 回调、账号权限、会话续期、主动退出及平台登出通知。
