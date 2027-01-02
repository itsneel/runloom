FROM node:26.15.1-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS build
WORKDIR /app
ENV NG_CLI_ANALYTICS=false
RUN chown node:node /app
USER node
COPY --chown=node:node package.json package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY --chown=node:node .prettierrc .prettierignore eslint.config.mjs ./
COPY --chown=node:node angular.json tsconfig.json tsconfig.app.json site.config.json LICENSE ./
COPY --chown=node:node src ./src
COPY --chown=node:node public ./public
COPY --chown=node:node content ./content
COPY --chown=node:node scripts/build-content.mjs scripts/markdown.mjs scripts/sync-content.mjs ./scripts/
# Public assets may have been prepared with a restrictive umask on the build host.
RUN --network=none npm run build -- --configuration production --source-map=false && \
    chmod -R a+rX /app/dist/runloom-docs/browser

FROM nginx:1.31.11-alpine-slim@sha256:16e1ee2677b0d3bd86f318c5d92e53e77fd84ee60a51313f712b805367059865
# The pinned Alpine base predates the BusyBox and zlib security fixes.
RUN apk upgrade --no-cache busybox busybox-binsh ssl_client zlib && \
    apk info -e 'busybox>=1.37.0-r35' 'busybox-binsh>=1.37.0-r35' 'ssl_client>=1.37.0-r35' 'zlib>=1.4-r0'
LABEL org.opencontainers.image.licenses="MIT"
COPY --chmod=0444 nginx-main.conf /etc/nginx/nginx.conf
COPY --chmod=0444 nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist/runloom-docs/browser /usr/share/nginx/html
USER 101:101
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["nginx", "-g", "daemon off;"]
