# Yearning 前端

[文档导航](../docs/README.md) / [完整开发指南](../docs/DEVELOPMENT.md) / [UI 设计约定](../docs/UI_DESIGN.md)。

## 技术与依赖

Vue 3、TypeScript、Vite、Pinia、ant-design-vue 和 monaco-editor。具体版本由 [package.json](package.json) 与 [pnpm-lock.yaml](pnpm-lock.yaml) 维护；使用 `packageManager` 声明的 pnpm 版本，Node 要求以安装依赖的 engines 为准。构建镜像使用的 Node 版本见 [frontend.Dockerfile](../docker/frontend.Dockerfile)。

## 常用命令

以下命令在 `front/` 目录执行：

```sh
pnpm install --frozen-lockfile
pnpm dev
pnpm test
pnpm build
```

`pnpm build` 先执行 `vue-tsc --noEmit`，再构建 release 产物至 `front/dist/`。只做类型检查可运行 `pnpm exec vue-tsc --noEmit`，该检查也会报告未使用的局部声明和参数。回调必须保留的未使用位置参数用 `_` 前缀标明。资源紧张时可使用 `pnpm test --maxWorkers=2` 限制测试并发。

## 联调与发布

[vite.config.ts](vite.config.ts) 的资源前缀为 `/front/`，开发请求代理到 `http://127.0.0.1:8000`，`/api` 启用 WebSocket 代理。联调前启动主应用与审核引擎，并配置真实测试数据源。

- 二进制部署：独立 Echo Web 从 `front/dist` 提供静态资源，无需重编译主程序，步骤见[开发指南](../docs/DEVELOPMENT.md)。
- Docker 部署：前端由 Echo v5.5.0 通过 HTTPS 单独托管，见[部署指南](../docs/DEPLOY_DOCKER.md)。
- 主应用、引擎和前端的连接、规则与工单契约保持一致，契约修改应一起验证和发布。

## 生成类型与运行时能力

[生成文件](src/types/contracts.generated.ts)来自 Go 的 `EngineDescriptor` 和工单状态常量，不能手改。业务代码从 `@/apis/engines` 和 `@/types` 导入。变更 Go 契约后，从**仓库根目录**执行：

```sh
go generate ./tools/contracts
go test ./tools/contracts ./src/archguard
```

页面从 `GET /api/v2/fetch/engines` 读取同版能力目录，按 `object_tabs`、`explain` 和 `online_schema_change` 等字段展示功能。该接口不是远端实例探活，也不替代服务端权限检查。类型变更后回到 `front/` 执行测试和构建。

## 主要代码入口

| 路径 | 用途 |
| --- | --- |
| [src/router.ts](src/router.ts) | 页面路由 |
| [src/views/](src/views/) | 页面与功能入口 |
| [src/components/](src/components/) | 共享组件 |
| [src/lib/dba.ts](src/lib/dba.ts) | DBA 特批状态与普通阻断记录判定 |
| [src/lang/](src/lang/) | 中英文文案 |
| [数据库图标来源与授权](src/assets/database/README.md) | 图标来源及随附许可证 |
| [src/types/](src/types/) | 前端类型及工单状态 |

高危项展示 DBA 特批；命名、注释、索引等普通规则保留审核级别。普通 error 不能因工单已特批而隐藏，具体策略见[DBA 特批说明](../docs/engine-refactor/dba-approval.md)。
