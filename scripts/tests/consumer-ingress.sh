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
  [[ $(grep -c 'pathType: Prefix' "$work/ingress") == 2 ]]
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
