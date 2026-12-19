# Yearning Docker 部署速查

[Compose 文件](docker-compose.yml)从源码构建 `frontend`、`yearning` 和 `engine`，另使用 MySQL 镜像保存平台数据。默认是单主程序、单引擎。浏览器访问前端 Nginx，主程序连接平台 MySQL 和独立引擎，只有引擎连接业务数据源。

## 首次安装

从仓库根目录执行（Bash）。仅在没有既有配置和平台数据时创建 `.env` 并初始化空库。填写 `MYSQL_*` 账号口令、随机 `SECRET_KEY` 和独立 `RPC_TOKEN`，妥善备份。

```bash
cd docker
cp -n .env.example .env && chmod 600 .env
vi .env
docker compose build
docker compose run --rm yearning /opt/Yearning install
docker compose up -d
docker compose ps
```

默认入口 `http://127.0.0.1:8000`。检查 `/readyz` 和 `/health`，登录后立即修改初始密码。需要在线 DDL 时先配置持久控制库和密钥。详见[部署、备份与升级](../docs/DEPLOY_DOCKER.md)。

## 日常命令

以下命令在 `docker/` 中按需执行，不是升级脚本。

```bash
docker compose logs --tail=100 yearning engine frontend
curl -fsS http://127.0.0.1:8000/readyz
curl -fsS http://127.0.0.1:8000/health
```

仅替换兼容的前端静态资源时，可在此目录执行 `docker compose build frontend`，再执行 `docker compose up -d --no-deps frontend`。接口或契约变更须三组件配套发布。升级不重复执行 `install` 或例行运行 `migrate`。固定容器名与环境映射不支持直接用 `--scale` 配置主备或引擎共享预算。
