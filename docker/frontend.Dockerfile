# React 4.0 frontend; build context is the repository root.
FROM node:24-alpine AS build
ARG NPM_REGISTRY=https://registry.npmmirror.com
WORKDIR /src
COPY front/package.json front/package-lock.json ./
RUN npm ci --registry="$NPM_REGISTRY"
COPY front/ ./
RUN npm run build

FROM nginx:1.27-alpine AS run
COPY docker/nginx/frontend.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/dist /usr/share/nginx/html
EXPOSE 80
CMD ["nginx", "-g", "daemon off;"]
