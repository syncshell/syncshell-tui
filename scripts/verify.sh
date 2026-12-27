#!/bin/bash
# verify.sh [--long]: every check of this repository, and one table that says
# what each one covers and how it went. --long adds ten minutes of random use
# and the end-to-end phases with a real Syncthing.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
long=false; [ "${1:-}" = --long ] && long=true
out=$(mktemp -d "${TMPDIR:-${XDG_CACHE_HOME:-$HOME/.cache}}/verify.XXXXXX") || exit 1
trap 'rm -rf "$out"' EXIT
names=()

# check NAME COVERS COMMAND...: runs in the background; output is the reason.
check() {
  local name=$1 covers=$2; shift 2
  names+=("$name"); echo "$covers" > "$out/$name.covers"
  { SECONDS=0; if "$@" > "$out/$name" 2>&1; then echo ok; else echo FAILED; fi > "$out/$name.result"; echo "$SECONDS" > "$out/$name.time"; } &
}

formatting() { local files; files=$(gofmt -l cmd internal tests verification); echo "$files"; [ -z "$files" ]; }
vet() { go vet ./... && go vet -tags e2e ./tests/e2e && go vet -tags models ./verification; }
# Tests that the lines below run on their own would hide which one failed.
tests() { go test -count=1 -timeout 90s -skip 'TestRandomUse|TestFeatureMap|TestModelsDescribeTheCode' ./... &&
  go test -count=1 -timeout 90s -tags e2e ./tests/e2e; }
random_use() { go test -count=1 -timeout "$1" -run TestRandomUse ./internal/tui "${@:2}"; }
feature_map() { go test -count=1 -timeout 90s -v -run TestFeatureMap ./verification; }
models() {
  command -v java > /dev/null || { echo "needs Java 11 or later"; return 1; }
  go test -count=1 -timeout 90s -tags models -run 'TestModels' ./verification
}

# phase FILE runs one phase and prints what went wrong. It has no network, home
# or session bus, so neither the user's own Syncthing nor another device is in
# reach.
phase() {
  local dir; dir=$out/e2e/$(basename "$1" .toml); mkdir -p "$dir"
  bwrap --ro-bind / / --dev /dev --proc /proc --tmpfs /run --tmpfs /tmp --bind "$dir" /mnt --tmpfs "$HOME" \
    --ro-bind "$out/e2e/e2e" /tmp/e2e --ro-bind "$out/e2e/tui" /tmp/tui --ro-bind tests /tmp/tests \
    --unshare-net --unshare-pid --die-with-parent --setenv XDG_CACHE_HOME /mnt --chdir /tmp \
    /tmp/e2e -built /tmp/tui -phase "/tmp/$1" > "$dir/log" 2>&1 && grep -q ': pass' "$dir"/syncshell-tui-e2e/runs/*/report.md && return
  echo "$1"; cat "$dir"/syncshell-tui-e2e/runs/*/report.md 2> /dev/null | grep -A1 -E ': (fail|invalid)' || cat "$dir/log"
  return 1
}

end_to_end() {
  local tool
  for tool in bwrap syncthing; do command -v $tool > /dev/null || { echo "needs $tool"; return 1; }; done
  mkdir -p "$out/e2e"
  go build -tags e2e -o "$out/e2e/e2e" ./tests/e2e && go build -o "$out/e2e/tui" ./cmd/syncshell-tui || return 1
  export -f phase; export out
  printf '%s\n' tests/e2e/phases/*.toml | xargs -P 4 -I{} bash -c 'phase "$1"' _ {}
}

check formatting "style" formatting
check vet "suspicious code" vet
check tests "single functions and views" tests
check race "the same, two things at once" go test -timeout 90s -race -skip TestFeatureMap ./...
check random-cases "R1-R10, what random use once found" random_use 90s
check feature-map "every menu entry, key, click, request" feature_map
check models "R1-R9 for every order of events" models
wait
if $long; then
  check random-use "R1-R10, ten minutes of random use" random_use 15m -use 10m
  wait
  check end-to-end "the results in a real Syncthing" end_to_end
  wait
fi

failed=0
for name in "${names[@]}"; do
  [ "$(cat "$out/$name.result")" = ok ] && continue
  failed=1; printf '== %s\n' "$name"; grep -vE '^(ok|PASS|FAIL|=== )|no test files|gap: ' "$out/$name" | head -40
done
printf '\n%-14s %-40s %-7s %s\n' check covers result seconds
for name in "${names[@]}"; do
  printf '%-14s %-40s %-7s %s\n' "$name" "$(cat "$out/$name.covers")" "$(cat "$out/$name.result")" "$(cat "$out/$name.time")"
done
$long || echo "not run: random use and end-to-end phases (--long)"
sed -n 's/.*gap: \([AB]\) */gap in class \1: /p' "$out/feature-map"
exit $failed
