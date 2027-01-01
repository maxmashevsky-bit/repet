# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
ARG GO_IMAGE=golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa
ARG NODE_IMAGE=node:22-alpine@sha256:1314fb30ec37592d5845e5a160d522c0e680972aa534549940b8d73bde88481a
ARG POSTGRES_IMAGE=postgres:16.16-alpine@sha256:f2f98726820d0342055351c6e9d36e705f5bfffb3dd53ff556325114b08afb6d
ARG CADDY_IMAGE=caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
ARG ALPINE_IMAGE=alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf

FROM ${ALPINE_IMAGE} AS alpine-runtime
# Official image layers can lag fixes already available in the Alpine repository.
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates

FROM ${GO_IMAGE} AS go-source
WORKDIR /src
COPY services/core/go.mod services/core/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY services/core/ ./

FROM go-source AS go-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /out/ ./cmd/api ./cmd/backup-tool

FROM go-source AS pdf-extractor-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /out/pdf-extractor ./cmd/pdf-extractor

FROM go-source AS telegram-bot-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /out/telegram-bot ./cmd/telegram-bot

FROM alpine-runtime AS telegram-bot
COPY --from=telegram-bot-build /out/telegram-bot /usr/local/bin/telegram-bot
USER 10001:10001
CMD ["/usr/local/bin/telegram-bot"]

FROM go-source AS learning-telegram-bot-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /out/learning-telegram-bot ./cmd/learning-telegram-bot

FROM alpine-runtime AS learning-telegram-bot
COPY --from=learning-telegram-bot-build /out/learning-telegram-bot /usr/local/bin/learning-telegram-bot
USER 10001:10001
CMD ["/usr/local/bin/learning-telegram-bot"]

FROM go-source AS learning-vk-bot-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /out/learning-vk-bot ./cmd/learning-vk-bot

FROM alpine-runtime AS learning-vk-bot
COPY --from=learning-vk-bot-build /out/learning-vk-bot /usr/local/bin/learning-vk-bot
USER 10001:10001
CMD ["/usr/local/bin/learning-vk-bot"]

FROM ${GO_IMAGE} AS gosu-build
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY deploy/postgres/gosu/go.mod deploy/postgres/gosu/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -o /out/gosu github.com/tianon/gosu && \
    cp "$(go list -m -f '{{.Dir}}' github.com/tianon/gosu)/LICENSE" /out/gosu.LICENSE

FROM ${POSTGRES_IMAGE} AS postgres
RUN apk upgrade --no-cache
COPY --from=gosu-build /out/gosu /usr/local/bin/gosu
COPY --from=gosu-build /out/gosu.LICENSE /usr/share/licenses/gosu/LICENSE

FROM ${GO_IMAGE} AS proxy-build
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY deploy/proxy/go.mod deploy/proxy/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY deploy/proxy/main.go ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -buildvcs=false -trimpath -o /out/caddy . && \
    cp "$(go env GOMODCACHE)"/github.com/caddyserver/caddy/v2@v2.11.9/LICENSE /out/caddy.LICENSE

FROM ${CADDY_IMAGE} AS proxy
RUN apk upgrade --no-cache
COPY --from=proxy-build /out/caddy /usr/bin/caddy
COPY --from=proxy-build /out/caddy.LICENSE /usr/share/licenses/caddy/LICENSE

FROM alpine-runtime AS api
RUN apk add --no-cache tzdata && \
    addgroup -g 10001 repet && adduser -D -u 10001 -G repet repet && \
    mkdir -p /private/objects && chown -R repet:repet /private && chmod 700 /private/objects
WORKDIR /app
COPY --from=go-build /out/api ./api
COPY --from=go-build /out/backup-tool ./backup-tool
COPY services/core/migrations/ ./migrations/
USER 10001:10001
EXPOSE 8080 8081
CMD ["/app/api"]

FROM alpine-runtime AS pdf-extractor
RUN apk add --no-cache poppler-utils font-dejavu && \
    addgroup -g 10001 worker && adduser -D -u 10001 -G worker worker
COPY --from=pdf-extractor-build /out/pdf-extractor /usr/local/bin/pdf-extractor
USER 10001:10001
EXPOSE 8092
CMD ["/usr/local/bin/pdf-extractor"]

FROM ${NODE_IMAGE} AS web-build
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1
RUN apk upgrade --no-cache && corepack enable
COPY apps/web/package.json apps/web/pnpm-lock.yaml ./
RUN --mount=type=cache,target=/pnpm/store \
    pnpm install --frozen-lockfile --ignore-scripts --store-dir=/pnpm/store --config.enable-global-virtual-store=false
COPY apps/web/ ./
ARG HTML_PREVIEW_PUBLIC_URL=http://html.localhost:8081
ENV API_INTERNAL_URL=http://api:8080 HTML_PREVIEW_PUBLIC_URL=$HTML_PREVIEW_PUBLIC_URL
RUN --mount=type=cache,target=/app/.next/cache \
    mkdir -p public && ./node_modules/.bin/next build --webpack

FROM ${NODE_IMAGE} AS web
WORKDIR /app
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 PORT=3000
RUN apk upgrade --no-cache && rm -rf /usr/local/lib/node_modules/npm /usr/local/bin/npm /usr/local/bin/npx
COPY --from=web-build --chown=node:node /app/.next/standalone ./
COPY --from=web-build --chown=node:node /app/.next/static ./.next/static
COPY --from=web-build --chown=node:node /app/public ./public
USER node
EXPOSE 3000
CMD ["node", "server.js"]
