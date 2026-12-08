#!/usr/bin/env bash
set -euo pipefail
script=$(cd "$(dirname "$0")/.." && pwd)/pages-website-snapshot.sh
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
git init -q --bare "$fixture/remote.git"
git init -q "$fixture/work"
cd "$fixture/work"
git remote add origin "$fixture/remote.git"
git -c user.name=test -c user.email=test@example.invalid commit --allow-empty -qm initial
if bash "$script" restore output; then exit 1; fi
mkdir website
echo page > website/index.html
echo installer > website/install.sh
echo asset > website/old.js
bash "$script" save website
bash "$script" restore first
diff -r website first
rm website/old.js
echo newer > website/new.js
bash "$script" save website
bash "$script" restore second
diff -r website second
