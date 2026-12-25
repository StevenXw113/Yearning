# Yearning 前端镜像：Vite 构建 + Echo HTTPS
# docker build -f docker/frontend.Dockerfile -t yearning-frontend:dev .   （上下文为仓库根目录）

# ---------- 阶段一：构建前端 ----------
FROM node:24-alpine AS build
ARG NPM_REGISTRY=https://registry.npmmirror.com
WORKDIR /src/front

# 先装依赖，命中层缓存；pnpm-workspace.yaml 带 allowBuilds 配置，缺了会报 ERR_PNPM_IGNORED_BUILDS
COPY front/package.json front/pnpm-lock.yaml front/pnpm-workspace.yaml front/.npmrc ./
RUN corepack enable \
 && pnpm install --frozen-lockfile --registry="$NPM_REGISTRY"

COPY front/ ./
COPY engine/api/postgres_catalog.json /src/engine/api/postgres_catalog.json
RUN pnpm build

FROM golang:1.27.4 AS web
WORKDIR /src/web
COPY web/go.mod web/go.sum ./
RUN go mod download
COPY web/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/yearning-web ./cmd/web

FROM gcr.io/distroless/static-debian12:nonroot AS run
WORKDIR /app
COPY --from=web /out/yearning-web /app/yearning-web
COPY web/web.toml.template /app/web.toml
COPY --from=build /src/front/dist /app/dist
USER 65532:65532
EXPOSE 8443
ENTRYPOINT ["/app/yearning-web"]
