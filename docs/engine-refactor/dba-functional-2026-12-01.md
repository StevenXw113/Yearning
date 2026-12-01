# 跨引擎 DBA 特批真实数据源功能验收

> 状态：验收记录（仅适用于本次代码与环境）。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

2026-12-01，最终结果：**107 项全部通过，0 项失败**。

测试使用当前工作区代码构建独立应用及引擎，通过真实 HTTP 登录、提交、普通审批、DBA 特批、单工单执行、批量执行，并直接查询真实数据库验证结果。未使用模拟数据库。

## 覆盖范围

| 引擎/路径 | 真实验证结果 |
| --- | --- |
| MySQL | DROP TABLE、TRUNCATE TABLE 提交即 pending；普通审批后仍不可执行；DBA 批准后真实删除/清空；拒绝保留表；审批人、理由、时间与 workflow 流水完整 |
| PostgreSQL | 与 MySQL 相同的完整提交、特批、执行、拒绝闭环；使用隔离 schema |
| MongoDB | 真实连接成功；隔离集合 drop 提交为 pending；普通审批不可执行；特批后真实删除；拒绝后集合及文档保留 |
| Redis | 隔离前缀下 RENAME 未特批不能执行，特批后真实重命名并验证值；普通 SET 不要求特批，正常执行 |
| 跨引擎批量 | MySQL 与 PostgreSQL 子工单均标记 pending；未特批批量执行保持两表；逐项特批后真实删除两表 |
| Doris | 没有真实 Doris 服务；仅验证引擎在尝试连接前拒绝缺失/不完整 DBA 凭据，不宣称完成 Doris 真实执行测试 |

权限与存量兼容覆盖：非 DBA 账户不能特批，空理由不能特批；旧高危工单即使 requires_dba_approval=false，执行前仍识别并补 pending；存量 approved 记录缺失审批人、理由时不可执行。

普通规则覆盖：MySQL/PostgreSQL 表注释规则 error、warn、observe 保留原级别且没有 DBA 标识；含高危 TRUNCATE 与普通无 WHERE UPDATE 的组合，在携带完整 DBA 特批凭据时，普通 error 仍整体阻断且两行数据保留，warn/observe 按原级别允许执行。特批不会豁免普通审核阻断。

引擎边界覆盖：MySQL、PostgreSQL、Redis、Doris 对缺失 approval、仅 Approved=true、空审批人、Approved=false 等组合在连接前拒绝。

## 隔离与保留

| 对象 | 保留位置 |
| --- | --- |
| 测试应用 | 127.0.0.1:18005，PID 36028，`.tmpgotest/dba-functional/application-v3.exe` |
| 测试引擎 | 127.0.0.1:23311，PID 56904，`.tmpgotest/dba-functional/engine-v3.exe` |
| 独立元库 | MySQL 127.0.0.1:13308 / `yearning_dba_ft_4cc3c9b6e191`，由此前测试元库克隆 25 张表 |
| MySQL fixture 库 | `dba_ft_4cc3c9b6e191` |
| PostgreSQL fixture | 127.0.0.1:15434，schema `dba_ft_4cc3c9b6e191` |
| Redis fixture | 127.0.0.1:16380，db2，原授权测试前缀下独立 `dba:4cc3c9b6e191:` 子前缀 |
| MongoDB fixture | 原授权测试库 `yearning_ft_20261130_b8b83473` 下独立 `dba_` 集合；最终拒绝样本集合 `dba_e59d767805_reject` 保留 |
| 全量结果 | `.tmpgotest/dba-functional/results.json` |
| 首轮回归结果 | `.tmpgotest/dba-functional/results-first.json` |
| fixture、工单、批次索引 | `.tmpgotest/dba-functional/state.json` |
| 测试代码与启动脚本 | `.tmpgotest/dba-functional/main.go`、`start.ps1`、`restart.ps1` |

每轮使用新的随机表名、集合名和工单标题；未清理先前轮次的实例、工单、表或数据。DROP/TRUNCATE 仅针对当轮明确创建的隔离 fixture。原主应用、主引擎及其他测试服务保持运行。凭据与令牌仅保存在本地受限测试配置中，此报告不记录凭据。

## 测试发现与修复

首轮 89 项中 66 项通过、23 项失败，定位到主应用 DBA 更新条件中的 MySQL 保留字 `sql` 列未引用，导致 1064。业务实现修复为反引号引用后，相关批准、拒绝、旧工单补 pending 全部通过。

扩展 MongoDB 真实用例时，测试新建规则 fixture 缺少 MongoDB 必选特批基线，执行被规则合法性检查拒绝。测试 fixture 使用正式规则转换与强制基线函数修正后，批准后的真实集合删除通过。最终 107 项通过。

复测入口（PowerShell，工作目录 C:/hub/Yearning）：

```powershell
& ./.tmpgotest/dba-functional/application-v3.exe -mode test
```

该入口复用保留实例和配置，创建新一轮隔离 fixture，并保留所有证据。
