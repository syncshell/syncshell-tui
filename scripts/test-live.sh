#!/bin/sh

set -eu

if [ -z "${SYNCSHELL_TUI_TEST_CONFIG:-}" ]; then
  echo "SYNCSHELL_TUI_TEST_CONFIG must name a disposable fixture config.xml" >&2
  exit 2
fi

go test -count=1 -run TestDisposableDaemonWorkflows ./internal/syncthing
go test -count=1 -run TestDisposableDaemonHostVerification ./internal/localfiles
