ARG NODE_IMAGE=node:22-alpine@sha256:1314fb30ec37592d5845e5a160d522c0e680972aa534549940b8d73bde88481a
FROM ${NODE_IMAGE} AS build
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1
RUN apk upgrade --no-cache && corepack enable
COPY package.json pnpm-lock.yaml ./
RUN --mount=type=cache,target=/pnpm/store \
    pnpm install --frozen-lockfile --ignore-scripts --store-dir=/pnpm/store --config.enable-global-virtual-store=false
COPY . .
ENV API_INTERNAL_URL=http://api:8080
ARG HTML_PREVIEW_PUBLIC_URL=http://html.localhost:8081
ENV HTML_PREVIEW_PUBLIC_URL=$HTML_PREVIEW_PUBLIC_URL
RUN --mount=type=cache,target=/app/.next/cache \
    mkdir -p public lesson-content && ./node_modules/.bin/next build --webpack

FROM ${NODE_IMAGE}
WORKDIR /app
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 PORT=3000 API_INTERNAL_URL=http://api:8080
RUN apk upgrade --no-cache && rm -rf /usr/local/lib/node_modules/npm /usr/local/bin/npm /usr/local/bin/npx
COPY --from=build --chown=node:node /app/.next/standalone ./
COPY --from=build --chown=node:node /app/.next/static ./.next/static
COPY --from=build --chown=node:node /app/public ./public
COPY --from=build --chown=node:node /app/lesson-content ./lesson-content
USER node
EXPOSE 3000
CMD ["node", "server.js"]
