#!/usr/bin/env bash
# Deploy the exact Pages archive finalized by this job's upload step.
set -euo pipefail

[[ ${PAGES_ARTIFACT_ID:-} =~ ^[1-9][0-9]*$ ]] || { echo "Missing or invalid Pages artifact ID." >&2; exit 1; }
endpoint="repos/$GITHUB_REPOSITORY/pages/deployments"

# Keep the OIDC token in shell memory and stdin, out of command arguments and workflow logs.
request=$(
  curl --fail --silent --show-error --max-time 30 --retry 2 \
    -H "Authorization: Bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" "$ACTIONS_ID_TOKEN_REQUEST_URL" |
    jq -ce --argjson id "$PAGES_ARTIFACT_ID" --arg sha "$GITHUB_SHA" \
      'select(.value | type == "string" and length > 0) | {artifact_id: $id, pages_build_version: $sha, oidc_token: .value}'
)
deployment=$(gh api --method POST "$endpoint" --input - <<< "$request")
unset request
id=$(jq -er '(.id // (.status_url | split("/") | last)) | tostring | select(test("^[a-zA-Z0-9_-]+$"))' <<< "$deployment")
page_url=$(jq -er '.page_url | select(type == "string" and test("^https://[^[:space:]]+$"))' <<< "$deployment")
echo "Created Pages deployment $id for artifact $PAGES_ARTIFACT_ID."

cancel() { gh api --method POST "$endpoint/$id/cancel" --silent || true; }
trap 'cancel; exit 1' INT TERM
deadline=$((SECONDS + 600))
while (( SECONDS < deadline )); do
  if status=$(gh api "$endpoint/$id" --jq '.status'); then
    case "$status" in
      succeed) echo "page_url=$page_url" >> "$GITHUB_OUTPUT"; exit 0 ;;
      deployment_failed|deployment_perms_error|deployment_content_failed|deployment_cancelled|deployment_lost)
        echo "Pages deployment $id ended with status $status." >&2
        exit 1 ;;
    esac
  fi
  sleep 5
done
echo "Timed out waiting for Pages deployment $id." >&2
cancel
exit 1
