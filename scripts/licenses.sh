#!/bin/bash
# licenses.sh FILE: the licenses of all libraries that are built into the
# program, on any system. Their terms ask for them in every package.
set -euo pipefail
file=${1:?usage: licenses.sh FILE}
cd "$(dirname "$0")/.."
own=$(go list -m)
modules=$(for system in linux darwin windows freebsd; do
  GOOS=$system go list -deps -f '{{with .Module}}{{.Path}} {{.Version}} {{.Dir}}{{end}}' ./cmd/syncshell-tui
done | sort -u | grep -v "^$own ")
{
  # Not every system keeps the license of Go itself; its text is the same.
  echo "Syncshell TUI contains the libraries below, and the Go standard library with"
  echo "the license of golang.org/x/sys."
  while read -r path version directory; do
    found=$(find "$directory" -maxdepth 1 -type f -iregex '.*/\(licen[sc]e\|copying\|notice\)\(\..*\)?' | sort)
    [ -n "$found" ] || { echo "no license in $path" >&2; exit 1; }
    printf '\n%s\n%s %s\n\n' "$(printf '=%.0s' {1..72})" "$path" "$version"
    while read -r text; do cat "$text"; done <<< "$found"
  done <<< "$modules"
} > "$file"
