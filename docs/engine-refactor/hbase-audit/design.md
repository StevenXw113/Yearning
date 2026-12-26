# 数据源审核策略与新类型接入

## 产品模型

| 层次 | 来源 | 职责 |
| --- | --- | --- |
| 引擎能力 | [EngineDescriptor](../../../engine/api/engines.go) | 类型、默认端口、查询、变更、对象能力、是否要求专用变更策略。能力不代表用户授权。 |
| 规则目录 | [ManifestFor](../../../engine/ruleset/registry.go) | 稳定 ID、效果、适用操作、级别、参数范围、依赖、设置；不含当前配置或 Go 字段映射。 |
| 审核策略 | [Definition](../../../engine/ruleset/ruleset.go) | 每个类型一份系统默认及任意独立副本。只持久化该类型的选择，不继承、不合并。 |
| 绑定和执行 | [解析](../../../src/lib/factory/toolbox.go) / [编译](../../../src/lib/dbengine/definition.go) | 数据源选择策略；保存绑定、提交、查询与执行重新校验。引擎负责语义判定，平台权限、审批和硬上限独立生效。 |

系统策略由 `core_rules.default_key` 唯一标识，值为当前引擎 `kind`；自定义为 NULL。启动只补缺项。`rule_id=0` 查本类型默认，正值只能查同类型自定义；无效绑定拒绝，不回退。HBase 变更必须显式绑定，系统策略不得启用 `effect=permission` 项。

规则页按公共目录生成 MySQL、PostgreSQL、MongoDB、Redis、Doris、HBase 六个页签，共享[同一编辑器](../../../front/src/views/manager/rules/ManifestEditor.vue)。普通开关、授权、白名单、设置、阈值和强制脱敏语义不同。SQL 删除表和库的反向检查缺省时保持限制。MongoDB 删除与改名为不同开关，严重级别互不覆盖。

## 无版本接口

管理员组统一前缀 `/api/manage`，不设置旧路径、别名、重定向或多格式解析。普通业务与 WebSocket 使用 `/api`，助手为 `/api/ai-assistant`。引擎业务路径为 `/engines`、`/check`、`/exec`、`/query`、`/source`、`/read`、`/osc`、`/merge-alter-tables`。外部厂商协议不属于平台路由。

| 方法与资源 | 契约 |
| --- | --- |
| GET `/rule-catalog` | 完整的类型目录和清单；缺失清单按错误处理 |
| GET `/rule-sets` | 默认、自定义、版本、引用数与来源 |
| POST / PUT `/rule-sets` | `desc,dialect,scope,definition`；更新还须 `id,version`。作用域固定 `data_source` |
| DELETE `/rule-sets` | `id,version`；事务内锁行并确认没有引用 |
| GET `/rule-sets/history?rule_id=…` | 最近 50 条历史与 `can_rollback`，创建记录无法回滚 |
| POST `/rule-sets/rollback` | 历史 `id` 与当前策略 `version`；校验变更前快照，恢复也递增版本 |
| GET `/rule-sets/export?rule_id=…` | 取响应 `payload` 中的独立 Definition |
| POST `/rule-sets/import?desc=…&target_dialect=…` | 原始 Definition，不先转换 JSON；校验后另建自定义策略 |
| GET / PUT / DELETE `/text-rules` | 独立文本正则，不替代引擎语义检查 |

变更与历史写入同一事务。版本号用于并发控制和执行证据，而非接口路径。派发前在第一条执行保护记录保存策略 ID、读取到的版本和按实际下发参数投影的 Definition，包含事务与规则内行数覆写；停用项的编辑信息保留在策略历史。未知结果不自动重试。

## 新增数据源检查单

1. 在 `engine/api` 添加唯一编号、稳定 kind、默认端口和能力。运行 `go generate ./tools/contracts` 更新类型；主程序和引擎都必须注册实现，不支持的能力显式拒绝。
2. 在 `engine/ruleset` 注册规则清单、参数绑定、默认值和级别命名空间。提供实际判定实现，约束危险操作的缺省行为。现有控件支持布尔、整数、字符串与名单；新控件或新连接协议需扩展对应组件，不是动态加载驱动。
3. 通过 `ManifestFor → DecodeStrict → Compile` 和 `FromRole` 往返测试，核对目录与实际执行规则、绑定隔离、默认初始化、版本冲突和执行快照。主机、引擎和前端同步发布。
4. 参考 [HBase 接入边界](../hbase-datasource-design.md) 和 [主机适配器](../../../src/lib/dbengine/design.md)。新增类型不需要另开审核管理路由、策略表或专用审核页。

## HBase 判定细节

先区分无效命令与策略拒绝。结构、用途、确认目标错误仍报命令或范围错误；合法命令未授权则返回相应 `HBaseAllow…`，名单未命中返回相应 `HBaseAllowed…`。例如删表未授权为 `HBaseAllowDropTable`，表不在名单为 `HBaseAllowedTables`。

保留现有查询检查顺序，首个拦截即停。预检 `Findings` 保留此前的观察、警告和本次拦截；顶层错误仍以拦截 ID 开头，实际读取与预检的拒绝原因一致。新增提示不回显行键、列限定符、值或名单内容。

在引擎 API 内集中定义操作与授权、所需名单的关系，并复用查询级别白名单。保留现有强类型配置和各命令解析器。前端用契约测试核对规则 ID、范围和可调级别，避免把页面分组当成权限依据。

以下 ID 位于 `definition.rules`。未配置或 `enabled:false` 表示不追加限制，启用时必须填写范围内的值；等于阈值通过。

| 规则 ID | 非零范围 | 命中条件 | 级别 |
| --- | --- | --- | --- |
| `HBaseMaxScanCells` | 1–1000 | Scan 申请行数 × 投影列数超过阈值；省略 limit 按 100 行计算，先于平台限行 | 默认拦截，可警告或观察 |
| `HBaseMaxPutValueBytes` | 1–65536 | put 解码后的单元格值超过阈值 | 固定拦截 |
| `HBaseMaxFamilyVersions` | 1–10 | 建表、新增或修改列族的版本数超过阈值 | 固定拦截 |
| `HBaseMaxFamilyTTLSeconds` | 60–31536000 | 同上三类操作的 TTL 秒数超过阈值 | 固定拦截 |

扫描阈值衡量申请量，不等于实际返回量。例如申请 20 行、6 列即按 120 个单元格审核，即使数据稀疏也按 120 计算。仅配置阈值不会授予操作权限，平台实际结果硬上限不变。

| 类型 | 关闭或缺省 | 开启 |
| --- | --- | --- |
| 查询限制 | 无该额外限制 | 命中按级别处理 |
| 操作授权 | 拒绝此操作 | 仍须通过名单、数据源用途、审批等检查 |
| 白名单 | 查询不增加限制；依赖它的授权不得启用 | 严格匹配目标 |
| 强制脱敏 | 不解除数据源脱敏 | 与数据源脱敏取并集 |
| 变更阈值 | 保留平台硬限制 | 只能收紧，不授予操作权限 |

HBase 不接受其他方言、全局作用域、未知字段、重复键、重复 ID、非法参数或不能兑现的通用设置。先在原始 JSON 上严格解析，再校验依赖和有效策略；仅配置级别不能算有效规则集。前端导入不能用解析再序列化后的内容代替原文。
