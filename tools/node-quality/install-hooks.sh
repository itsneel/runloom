#!/bin/sh
set -eu

# Keep custom hook directories and user-written hooks intact.
if git config --get core.hooksPath >/dev/null; then
  echo "Custom hooksPath detected. Chain tools/node-quality/hooks/pre-commit and pre-push from your hooks." >&2
  exit 1
fi
hooks=$(git rev-parse --git-path hooks)
mkdir -p "$hooks"
for name in pre-commit pre-push; do
  hook="$hooks/$name"
  if test -L "$hook" || { test -e "$hook" && ! cmp -s "tools/node-quality/hooks/$name" "$hook"; }; then
    if test "$name" = pre-commit && test ! -L "$hook" && cmp -s e2e/catalog/pre-commit "$hook"; then
      continue
    fi
    echo "Keeping custom $hook. See CONTRIBUTING.md to chain the Node quality checks." >&2
    exit 1
  fi
done
for name in pre-commit pre-push; do
  install -m 755 "tools/node-quality/hooks/$name" "$hooks/$name"
done
