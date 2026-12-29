#!/usr/bin/env bash
set -euo pipefail
chart=$(cd "$(dirname "$0")/../../charts/runloom" && pwd)
consumer=(--set consumerIngress.enabled=true --set consumerIngress.host=consumer.example.net)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
helm template test "$chart" > "$work/default"
! grep -q '^  name: test-runloom-consumer$' "$work/default" || exit 1
for allow in true false; do
  helm template test "$chart" "${consumer[@]}" --set consumerIngress.allowOnStudioHost="$allow" \
    -s templates/consumer-ingress.yaml > "$work/ingress"
  paths=$(awk '$1 == "-" && $2 == "path:" {print $3}' "$work/ingress" | sort)
  if [[ "$paths" != $'/api/v1/runs\n/api/v1/workflows' ]]; then
    echo "Unexpected consumer ingress paths: $paths" >&2
    exit 1
  fi
  [[ $(grep -c 'pathType: Prefix' "$work/ingress") == 2 ]] || exit 1
done
helm template test "$chart" "${consumer[@]}" -s templates/configmap.yaml > "$work/dual"
! grep -Fq 'location = /api/v1/runs { return 404; }' "$work/dual" || exit 1
helm template test "$chart" "${consumer[@]}" --set consumerIngress.allowOnStudioHost=false -s templates/configmap.yaml > "$work/cutover"
for resource in workflows runs; do
  grep -Fq "location = /api/v1/$resource { return 404; }" "$work/cutover"
  grep -Fq "location ^~ /api/v1/$resource/ { return 404; }" "$work/cutover"
done
if helm template test "$chart" "${consumer[@]}" --set ingress.host=consumer.example.net >/dev/null 2>&1; then exit 1; fi

settings() {
  helm template test "$chart" -s templates/docs.yaml "$@" |
    sed -n 's/^  consumer-api.json: //p' |
    node -p 'JSON.parse(JSON.parse(require("node:fs").readFileSync(0, "utf8"))).baseUrl'
}
[[ $(settings) == /api/v1 ]]
[[ $(settings "${consumer[@]}") == https://consumer.example.net/api/v1 ]]
[[ $(settings "${consumer[@]}" --set consumerIngress.allowOnStudioHost=false) == https://consumer.example.net/api/v1 ]]
[[ $(settings "${consumer[@]}" --set consumerIngress.scheme=http) == http://consumer.example.net/api/v1 ]]

# The exchange is opt-in and must never open the rest of the OAuth or docs paths.
! grep -qE 'RUNLOOM_CONSUMER_TOKEN_URL|RUNLOOM_CONSUMER_HOST|/api/v1/oauth/token' "$work/default" || exit 1
helm template test "$chart" "${consumer[@]}" --set consumer.tokenEndpoint.enabled=true \
  --set consumerIngress.allowOnStudioHost=false > "$work/with-token"
[[ $(grep -c 'RUNLOOM_CONSUMER_HOST: consumer.example.net' "$work/with-token") == 1 ]]
grep -A1 -F -- '- path: /api/v1/oauth/token' "$work/with-token" | grep -Fq 'pathType: Exact'
grep -Fq 'location = /api/v1/oauth/token { return 404; }' "$work/with-token"
[[ $(grep -c 'RUNLOOM_CONSUMER_TOKEN_URL:' "$work/with-token") == 1 ]]
grep -Fq 'http://test-runloom-keycloak:8080/auth/realms/runloom/protocol/openid-connect/token' "$work/with-token"

hosted=(-f "$chart/values-production.yaml" --set consumer.tokenEndpoint.enabled=true)
helm template test "$chart" "${hosted[@]}" > "$work/external"
grep -Fq 'RUNLOOM_CONSUMER_TOKEN_URL: https://accounts.example.com/auth/realms/runloom/protocol/openid-connect/token' "$work/external"
if helm template test "$chart" "${hosted[@]}" --set auth.issuer=http://id.example.net/realms/test > /dev/null 2>&1; then
  echo "External token exchange must use HTTPS" >&2
  exit 1
fi

# Only the Studio ingress has direct routes to the MCP listener.
studio=(-f "$chart/values-ingress-local.yaml" --set consumer.tokenEndpoint.enabled=true)
helm template test "$chart" "${consumer[@]}" "${studio[@]}" \
  -s templates/ingress.yaml > "$work/studio"
for path in /api/v1/mcp /api/v1/studio/mcp; do
  route=$(grep -A5 -F -- "- path: $path" "$work/studio")
  grep -Fq 'pathType: Prefix' <<<"$route"
  grep -Fq 'name: test-runloom-api' <<<"$route"
  grep -Fq 'port: {name: studio-mcp}' <<<"$route"
done
grep -A5 -Fx '          - path: /' "$work/studio" | grep -Fq 'name: test-runloom-ui'
helm template test "$chart" "${consumer[@]}" "${studio[@]}" \
  -s templates/configmap.yaml > "$work/mcp"
grep -Fq 'RUNLOOM_MCP_STUDIO_HOST: studio.runloom.dev' "$work/mcp"
! grep -q ':8084' "$work/mcp" || exit 1
! grep -Eq 'RUNLOOM_MCP_STUDIO_HOST|port: 8084|:8084;' "$work/default" || exit 1
helm template test "$chart" "${consumer[@]}" "${studio[@]}" \
  -s templates/consumer-ingress.yaml > "$work/public"
! grep -Eq 'mcp|8084|studio' "$work/public" || exit 1

# A public ingress must reach only the dedicated listener, even with host rewrites.
[[ $(grep -Fc 'port: {name: consumer}' "$work/public") == 3 ]] || exit 1
helm template test "$chart" "${consumer[@]}" > "$work/separate"
grep -Fq 'name: consumer, port: 8085, targetPort: 8085' "$work/separate"
! grep -q 'port: 8085' "$work/default" || exit 1
# Applying the hosted profile after local values resets both development opt-ins.
printf 'global:\n  developerMode: true\ndebugger:\n  liveHTTP: true\n' > "$work/dev.yaml"
helm template test "$chart" -f "$work/dev.yaml" -f "$chart/values-production.yaml" > "$work/hosted"
helm template test "$chart" -f "$chart/values-production.yaml" -f "$work/dev.yaml" > "$work/override"
for key in RUNLOOM_DEVELOPER_MODE RUNLOOM_DEBUG_LIVE_HTTP; do
  [[ $(grep -Fc "$key: \"false\"" "$work/default") == 2 ]] || exit 1
  [[ $(grep -Fc "$key: \"false\"" "$work/hosted") == 2 ]] || exit 1
  [[ $(grep -Fc "$key: \"true\"" "$work/override") == 2 ]] || exit 1
done
