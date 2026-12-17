FROM node:26.13.0-alpine@sha256:8996bb5821d62a8fd9bb27c1cb07462f3fdce6e47d640c6a881ead0b064ce216 AS build
WORKDIR /app/docs-site
ENV NG_CLI_ANALYTICS=false
RUN chown node:node /app/docs-site
USER node
COPY --chown=node:node docs-site/package.json docs-site/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY --chown=node:node docs-site/angular.json docs-site/tsconfig.json docs-site/tsconfig.app.json docs-site/site.config.json docs-site/LICENSE ./
COPY --chown=node:node docs-site/src ./src
COPY --chown=node:node docs-site/public ./public
COPY --chown=node:node docs-site/content ./content
COPY --chown=node:node docs-site/scripts/build-content.mjs docs-site/scripts/markdown.mjs docs-site/scripts/sync-content.mjs ./scripts/
COPY --chown=node:node server/auth/internal/api/platform.openapi.json /app/server/auth/internal/api/
COPY --chown=node:node server/workflows/internal/api/consumer.openapi.json server/workflows/internal/api/studio.openapi.json /app/server/workflows/internal/api/
COPY --chown=node:node spec/workflow.schema.json /app/spec/
RUN --network=none npm run build -- --configuration production --source-map=false

FROM nginx:1.31.0-alpine-slim@sha256:241b0d0fe06250e026e7a35a008d022c9a1d3bec19442d65cc33b84d0b5dd64d
LABEL org.opencontainers.image.licenses="MIT"
COPY --chmod=0444 docs-site/nginx-main.conf /etc/nginx/nginx.conf
COPY --chmod=0444 docs-site/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/docs-site/dist/runloom-docs/browser /usr/share/nginx/html
USER 101:101
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["nginx", "-g", "daemon off;"]
