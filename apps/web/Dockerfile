# syntax=docker/dockerfile:1.7
FROM node:22-alpine AS builder
WORKDIR /workspace
RUN corepack enable && corepack prepare pnpm@9.15.9 --activate
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json apps/web/package.json
RUN pnpm install --frozen-lockfile --filter @seonology/journey-web...
COPY apps/web ./apps/web
ARG VITE_API_BASE
ARG VITE_WS_BASE
ARG VITE_KEYCLOAK_URL
ARG VITE_KEYCLOAK_REALM
ARG VITE_KEYCLOAK_CLIENT_ID
ARG VITE_GOOGLE_OAUTH_CLIENT_ID
ARG VITE_GOOGLE_MAPS_API_KEY
ARG VITE_GOOGLE_MAPS_MAP_ID
RUN set -eu; \
    for name in VITE_API_BASE VITE_WS_BASE VITE_KEYCLOAK_URL VITE_KEYCLOAK_REALM VITE_KEYCLOAK_CLIENT_ID; do \
      if [ -z "$(printenv "$name")" ]; then unset "$name"; fi; \
    done; \
    pnpm --filter @seonology/journey-web build

FROM nginxinc/nginx-unprivileged:1.27-alpine
COPY apps/web/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=builder /workspace/apps/web/dist /usr/share/nginx/html
USER 101:101
EXPOSE 8080
