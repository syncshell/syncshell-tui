#!/usr/bin/env bash
# next-version.sh patch|minor|major: the version after the newest tag, such as
# 0.1.2 after v0.1.1.
set -euo pipefail
last=$(git tag --list 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -1)
IFS=. read -r major minor patch <<< "${last#v}"
case ${1:-} in
  patch) patch=$((patch + 1)) ;;
  minor) minor=$((minor + 1)) patch=0 ;;
  major) major=$((major + 1)) minor=0 patch=0 ;;
  *) echo "usage: next-version.sh patch|minor|major" >&2; exit 2 ;;
esac
echo "$major.$minor.$patch"
