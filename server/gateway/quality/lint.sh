#!/bin/sh
# Use the same binary in standalone builds, hooks and GitHub Actions.
set -eu
version=2.16.0
if command -v golangci-lint >/dev/null && [ "$(golangci-lint version --short)" = "$version" ]; then
  exec golangci-lint "$@"
fi

case "$(uname -s)-$(uname -m)" in
  Linux-x86_64) platform=linux-amd64; sha=9bb2f6f4a1d527a30f4dbf185efcb6435e86578f3bef62eb0a476467ca15e758 ;;
  Linux-aarch64) platform=linux-arm64; sha=528fd13315d32c624407cbd1f8e0193cbb469c3911ff5c998fbc5a40091e1066 ;;
  Darwin-x86_64) platform=darwin-amd64; sha=7710ab59de86192b35ec8426689c2f872a76ee4bd9bb32d1b5250a46bcdbe073 ;;
  Darwin-arm64) platform=darwin-arm64; sha=8f3104e0d219eab74e020263cc3b7a19f5b8868bbf4778ccce2eaaa86bfe5bcf ;;
  *) echo "Install golangci-lint v$version on PATH for this platform." >&2; exit 1 ;;
esac

name=golangci-lint-$version-$platform
cache=${XDG_CACHE_HOME:-$HOME/.cache}/runloom/$name
if [ ! -x "$cache/golangci-lint" ]; then
  mkdir -p "$cache"
  tmp=$(mktemp -d "$cache/download.XXXXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL --retry 2 "https://github.com/golangci/golangci-lint/releases/download/v$version/$name.tar.gz" -o "$tmp/archive"
  if command -v sha256sum >/dev/null; then
    echo "$sha  $tmp/archive" | sha256sum -c - >&2
  else
    echo "$sha  $tmp/archive" | shasum -a 256 -c - >&2
  fi
  tar -xzf "$tmp/archive" -C "$tmp" "$name/golangci-lint"
  mv "$tmp/$name/golangci-lint" "$cache/golangci-lint"
  rm -rf "$tmp"
  trap - EXIT
fi
exec "$cache/golangci-lint" "$@"
