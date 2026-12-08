#!/usr/bin/env bash
# Keep the root website independent of chart publications to the same Pages site.
set -euo pipefail
action=${1:?Expected save or restore}
site=${2:?Expected Pages directory}
branch=pages-website
case "$action" in
  save)
    for required in index.html install.sh; do test -s "$site/$required"; done
    test ! -e "$site/charts"
    # A separate index keeps the workflow checkout and its tracked files intact.
    temp=$(mktemp -d)
    trap 'rm -rf "$temp"' EXIT
    git_dir=$(git rev-parse --absolute-git-dir)
    tree=$(cd "$site" && GIT_INDEX_FILE="$temp/index" git --git-dir="$git_dir" --work-tree=. add -f -- . &&
      GIT_INDEX_FILE="$temp/index" git --git-dir="$git_dir" write-tree)
    args=("$tree")
    if git ls-remote --exit-code origin "refs/heads/$branch" > /dev/null; then
      git fetch --quiet origin "refs/heads/$branch"
      args+=(-p "$(git rev-parse FETCH_HEAD)")
    else
      code=$?
      [[ $code == 2 ]] || exit "$code"
    fi
    snapshot=$(git -c user.name=github-actions -c user.email=github-actions@users.noreply.github.com \
      commit-tree "${args[@]}" -m "Website from $(git rev-parse HEAD)")
    git push origin "$snapshot:refs/heads/$branch"
    ;;
  restore)
    if ! git fetch --quiet origin "refs/heads/$branch"; then
      echo 'Run Publish website once to initialize the Pages website snapshot.' >&2
      exit 1
    fi
    mkdir -p "$site"
    git archive FETCH_HEAD | tar -x -C "$site"
    test -s "$site/index.html" && test -s "$site/install.sh"
    ;;
  *) exit 2 ;;
esac
