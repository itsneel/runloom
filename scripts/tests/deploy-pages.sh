#!/usr/bin/env bash
# Exercise the Pages protocol using local commands in place of both network clients.
set -euo pipefail
script="$(cd "$(dirname "$0")/.." && pwd)/deploy-pages.sh"
fixture=$(mktemp -d)
trap 'rm -r "$fixture"' EXIT
export PATH="$fixture:$PATH" GITHUB_OUTPUT="$fixture/output" GITHUB_REPOSITORY=example/runloom
export GITHUB_SHA=abc123 ACTIONS_ID_TOKEN_REQUEST_URL=https://example.invalid/oidc
export ACTIONS_ID_TOKEN_REQUEST_TOKEN=fixture PAGES_ARTIFACT_ID=16277132056
cat > "$fixture/curl" <<'EOF'
#!/bin/sh
echo '{"value":"synthetic-oidc-token"}'
EOF
cat > "$fixture/gh" <<'EOF'
#!/bin/bash
set -eu
case "$*" in
  'api --method POST repos/example/runloom/pages/deployments --input -')
    jq -e '. == {artifact_id:16277132056,pages_build_version:"abc123",oidc_token:"synthetic-oidc-token"}' >/dev/null
    echo '{"id":"deploy123","page_url":"https://example.invalid/charts/"}' ;;
  'api repos/example/runloom/pages/deployments/deploy123 --jq .status')
    echo "$STATUS" ;;
  *) exit 1 ;;
esac
EOF
chmod +x "$fixture/curl" "$fixture/gh"
STATUS=succeed bash "$script"
[[ $(cat "$GITHUB_OUTPUT") == "page_url=https://example.invalid/charts/" ]]
: > "$GITHUB_OUTPUT"
if STATUS=deployment_content_failed bash "$script"; then exit 1; fi
[[ ! -s "$GITHUB_OUTPUT" ]]
if PAGES_ARTIFACT_ID='' bash "$script"; then exit 1; fi
echo "Verified exact upload ID, deployment result, and invalid ID handling."
