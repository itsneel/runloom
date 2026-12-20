FROM node:26.14.0-alpine@sha256:454d0b047f8c94058fee4e5c4c05c6ff84eb61989321c334cbb6f343f295a9eb AS build
WORKDIR /app
ENV NG_CLI_ANALYTICS=false
RUN chown node:node /app
USER node
COPY --chown=node:node package.json package-lock.json ./
COPY --chown=node:node vendor ./vendor
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY --chown=node:node .prettierrc .prettierignore eslint.config.mjs ./
COPY --chown=node:node angular.json tsconfig.json tsconfig.app.json federation.config.mjs LICENSE ./
COPY --chown=node:node src ./src
COPY --chown=node:node public ./public
COPY --chown=node:node tests/boundaries.mjs ./tests/boundaries.mjs
RUN --network=none npm run build -- --configuration production

FROM nginx:1.31.0-alpine-slim@sha256:241b0d0fe06250e026e7a35a008d022c9a1d3bec19442d65cc33b84d0b5dd64d
LABEL org.opencontainers.image.licenses="MIT"
COPY --chmod=0444 nginx-main.conf /etc/nginx/nginx.conf
COPY --chmod=0444 nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist/browser /usr/share/nginx/html
COPY --from=build /app/dist/3rdpartylicenses.txt /usr/share/nginx/html/3rdpartylicenses.txt
USER 101:101
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=6 CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["nginx", "-g", "daemon off;"]
