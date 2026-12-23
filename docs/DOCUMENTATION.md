# 文档维护规范

## 维护入口

- [总导航](README.md)按任务组织；架构、审批、执行和数据源专题放在[引擎索引](engine-refactor/README.md)。新增文档要有入口，同一操作只维护一份完整步骤。
- 根目录中英文 README 同步项目简介与部署入口。部署指南使用已有平台库，示例参数以配置模板、容器清单和 CLI 为准。标明命令的起始目录、适用环境及操作影响，不记录真实凭据。
- [待验证清单](PENDING_VALIDATION.md)只记录未完成事项、证据、缺口与关闭条件。设计草案标明状态。验收后将稳定行为写回指南，移除已关闭条目和临时报告。

## 修改时核对

- 能力以[引擎目录](../engine/api/engines.go)和[调用契约](../src/lib/dbengine/design.md)为准，同步用户指南、前端契约和助手限制。能力展示不授予权限，DBA 特批不能绕过普通错误。
- 区分审核与真实执行、排队与派发、失败与未写入、恢复候选与已回滚。分别记录离线检查、实机执行和故障演练结果。
- 运维变更要核对各部署入口、[探针与指标](OBSERVABILITY.md)和配置传递路径。区分主程序选主和引擎共享预算。
- 提交前核对相对链接、标题锚点、图片和代码围栏。删除或合并文档时同步更新引用。

## 生成规则清单

以下命令在 `engine/` 目录执行，更新后核对生成差异。

POSIX shell：

```sh
UPDATE_SELF_RULES_MANIFEST=1 go test ./internal/archguard -run TestSelfRule -count=1
go test ./internal/archguard -run TestSelfRule -count=1
```

PowerShell（恢复原环境值，避免后续核对误变成自动更新）：

```powershell
$previousManifestSetting = $env:UPDATE_SELF_RULES_MANIFEST
try {
    $env:UPDATE_SELF_RULES_MANIFEST = '1'
    go test ./internal/archguard -run TestSelfRule -count=1
} finally {
    $env:UPDATE_SELF_RULES_MANIFEST = $previousManifestSetting
}
go test ./internal/archguard -run TestSelfRule -count=1
```
