#!/usr/bin/env bash
set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/next-version.sh"
repo="$(mktemp -d)"
trap 'rm -rf "$repo"' EXIT
cd "$repo"
git init -q
git config user.name test
git config user.email test@example.com

fail=0

assert_next() {
    local desc="$1" expected="$2" actual
    shift 2
    actual="$(bash "$script" "$@" 2>/dev/null)" || actual="error"
    if [ "$expected" != "$actual" ]; then
        echo "FAIL: $desc (expected '$expected', got '$actual')"
        fail=1
    else
        echo "PASS: $desc"
    fi
}

commit() { git commit -q --allow-empty -m "$1"; }

commit one
assert_next "the first release" "v0.1.0" minor
git tag v1.9.3
assert_next "a commit that has its tag, to finish its release" "v1.9.3" minor
commit two
assert_next "minor" "v1.10.0" minor
assert_next "patch" "v1.9.4" patch
git tag v2.0.0-rc1
git tag nightly
assert_next "a pre-release and other tags do not count" "v1.10.0" minor
git tag v1.10.0
commit three
assert_next "versions are numbers, not text" "v1.11.0" minor
assert_next "an unknown step" "error" major
git tag v1.11.0
git checkout -q HEAD~1
assert_next "a commit with a tag, older than the last release" "" minor

exit "$fail"
