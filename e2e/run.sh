#!/usr/bin/env bash
set -euo pipefail
umask 077
test "$(hostname)" = itsneel-apple-macbookpro114 && grep -qx ID=omarchy /etc/os-release || exit 1
export PATH="$HOME/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.5.linux-amd64/bin:$HOME/Work/personal/runloom/bin/tooling/path:$PATH"
export E2E_STATE="$HOME/.local/state/runloom-e2e" GOWORK=off GOTOOLCHAIN=local
mkdir -p "$E2E_STATE"
exec 9>"$E2E_STATE/lock"
flock -n 9 || { echo "Another Runloom test run is active"; exit 1; }
kube=(kubectl --context kind-runloom-local -n runloom)
kind get clusters | grep -qx runloom-local
test "$(kind get kubeconfig --name runloom-local | awk '/server:/{print $2}')" = "$("${kube[@]}" config view --minify -o jsonpath='{.clusters[0].cluster.server}')"
helm get values runloom --kube-context kind-runloom-local -n runloom -o json | jq -e '.development.enabled == true' >/dev/null
export E2E_IMAGES
E2E_IMAGES=$("${kube[@]}" get pods -o json | jq -c '[.items[]|select(.status.phase=="Running")|.status.containerStatuses[]?|{image,imageID}]|unique')
[[ "$E2E_IMAGES" != '[]' ]]
if [[ -n "${EXPECTED_IMAGE:-}" ]]; then
  jq -e --arg digest "$EXPECTED_IMAGE" 'any(.[]; .imageID == $digest)' <<<"$E2E_IMAGES" >/dev/null || { echo "Expected image ID not deployed"; exit 1; }
fi
npm ci --ignore-scripts --no-audit --no-fund --prefer-offline
npm run check
log=$(mktemp)
"${kube[@]}" port-forward --address 127.0.0.1 service/runloom-ui 4200:80 >"$log" 2>&1 &
pf=$!
trap 'kill "$pf" 2>/dev/null || true; wait "$pf" 2>/dev/null || true; rm -- "$log"' EXIT
for i in {1..100}; do
  if grep -q '^Forwarding from 127.0.0.1:4200 ' "$log"; then break; fi
  if ! kill -0 "$pf" 2>/dev/null; then echo 'Cannot forward Studio on localhost:4200. Check the service and port availability.'; exit 1; fi
  sleep .1
done
grep -q '^Forwarding from 127.0.0.1:4200 ' "$log"
node run.mjs "$@"
