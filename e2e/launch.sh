#!/usr/bin/env bash
# The desktop only ships tracked test code. No local Go, Docker or cluster fallback.
set -euo pipefail
host=itsneel@192.168.1.2
guard='test "$(hostname)" = itsneel-apple-macbookpro114 && grep -qx ID=omarchy /etc/os-release || exit 1'
target=$1
test_id=${TEST_ID:-}
[[ -z "$test_id" || "$test_id" =~ ^(API|UI)-[A-Z]{3}(-[0-9]{2,})?$ ]] || { echo "Invalid TEST_ID. Use a suite or case ID from make e2e-list." >&2; exit 2; }
module=${E2E_MODULE:-all}
browser=${E2E_BROWSER:-chromium}
[[ "$target" =~ ^e2e(-[a-z]+)?$ && "$module" =~ ^[a-z][a-z0-9-]*$ && "$browser" =~ ^(chromium|firefox|webkit)$ ]] || exit 2
report="$HOME/.local/state/runloom-e2e/latest/index.html"
if [[ "$(hostname)" == itsneel-apple-macbookpro114 ]] && grep -qx ID=omarchy /etc/os-release; then
  if [[ "$target" == e2e-report ]]; then echo "$report"; exit; fi
  cd e2e
  exec bash run.sh "$target" "$module" "$browser"
fi
if [[ "$target" == e2e-report ]]; then
  mkdir -p e2e/.results
  ssh -o BatchMode=yes "$host" "$guard; cat ~/.local/state/runloom-e2e/latest/index.html" >e2e/.results/index.html
  echo "$PWD/e2e/.results/index.html"
  exit
fi
remote=$(ssh -o BatchMode=yes "$host" "$guard; mktemp -d /tmp/runloom-e2e.XXXXXXXX")
[[ "$remote" =~ ^/tmp/runloom-e2e\.[a-zA-Z0-9]{8}$ ]] || exit 1
trap 'ssh -o BatchMode=yes "$host" "$guard; rm -r -- $remote" </dev/null' EXIT
git ls-files -z -- e2e | COPYFILE_DISABLE=1 tar --no-xattrs -czf - --null -T - |
  ssh -o BatchMode=yes "$host" "$guard; cd $remote && tar xzf - && cd e2e && TEST_ID=$test_id bash run.sh $target $module $browser"
