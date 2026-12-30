#!/usr/bin/env bash
# next-version.sh minor|patch: the version after the newest release tag; prints the tag of HEAD when that is the newest, and nothing when a newer release has HEAD.
set -euo pipefail

step="${1:-minor}"
latest="$(git tag --list 'v*' --sort=-version:refname | { grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' || true; } | sed -n 1p)"
if [ -n "$latest" ] && git merge-base --is-ancestor HEAD "$latest"; then
    if [ "$(git rev-parse "$latest^{commit}")" = "$(git rev-parse HEAD)" ]; then
        echo "$latest"
    else
        echo "HEAD is already in $latest" >&2
    fi
    exit 0
fi

IFS=. read -r major minor patch <<<"${latest#v}"
case "$step" in
    minor) echo "v${major:-0}.$((${minor:-0} + 1)).0" ;;
    patch) echo "v${major:-0}.${minor:-0}.$((${patch:-0} + 1))" ;;
    *) echo "unknown step: $step (minor or patch)" >&2; exit 2 ;;
esac
