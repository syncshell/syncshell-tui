# Syncshell TUI

Syncshell TUI is a keyboard-first terminal control surface for an existing
Syncthing daemon. It connects directly to Syncthing's REST and Event APIs; no
Syncshell plugin process or additional daemon is required.

The three-tab interface covers live folder/device state, sync conflicts, and
actionable notifications. Context and global action pickers provide folder,
device, sharing, versioning, settings, diagnostics, and daemon-management
workflows without requiring a browser handoff.

## Requirements

- Go 1.25 or newer for source builds
- a running Syncthing instance with REST API access
- a terminal that supports an alternate screen

## Run

For an unambiguous local Syncthing installation, configuration and credentials
are discovered automatically:

```sh
go run ./cmd/syncshell-tui
```

Select a local configuration explicitly when more than one exists:

```sh
go run ./cmd/syncshell-tui -config /path/to/config.xml
```

Remote endpoints require an API key in a private regular file:

```sh
chmod 600 /path/to/syncthing-api-key
go run ./cmd/syncshell-tui \
  -endpoint https://host.example/syncthing \
  -api-key-file /path/to/syncthing-api-key \
  -expected-device-id DEVICE-ID
```

TLS verification remains enabled by default. Use `-tls-certificate` to pin a
certificate. `-insecure-tls` is an explicit per-invocation opt-out and should
only be used for a target whose identity is verified another way.

## Build

```sh
make verify
make build
./bin/syncshell-tui
```

Release builds use the pinned Charm v2 dependencies in `go.mod`. GoReleaser
produces checksummed Linux AMD64 and ARM64 archives from version tags.

The real-daemon checks reuse the two-peer disposable Web UI fixture. After it
creates its marked runtime, run:

```sh
SYNCSHELL_TUI_TEST_CONFIG=/tmp/fixture/primary/home/config.xml \
  scripts/test-live.sh
```

The script rejects configurations without the fixture marker before any live
mutation or local-file test.

## Workflows

The Overview tab displays compact folder/device lists and exact details for the
selected item. Press `a` for contextual actions. Folder and device editors use
the daemon's complete JSON resource documents so advanced and newly introduced
fields are not discarded. Secret values are masked as `[unchanged]`. Press
`Ctrl-S` to save or `Esc` to close; discarding a changed draft requires an
explicit confirmation.

The conflict tab discovers indexed Syncthing conflict names. Press `/` to
filter, `s` to scan the selected directory, or `S` to scan every folder. Local
open/restore actions appear only after host verification. Restoring a conflict
copy never replaces an existing original.

The Notifications tab does not treat viewing as acknowledgement. Select a card
and press `Enter` to acknowledge it or apply its specific action. Other cards
remain pending.

Press `g` for settings/defaults, bulk pause/resume and scans, ignored offers,
recent changes, listener/discovery diagnostics, logs and log levels, usage
report preview, support-bundle export, restart, shutdown, and supported
self-upgrades.

## Keyboard

- `1`, `2`, `3`: switch tabs
- `Tab`: switch folder/device focus
- `j`, `k` or arrows: move selection
- `p`: pause or resume the selected folder or remote device
- `s`: scan the selected folder
- `r`: refresh
- `a`: actions for the selected folder, device, conflict, or notice
- `g`: global actions
- `?`: contextual help
- `q` or `Ctrl-C`: quit

## License

Syncshell TUI is licensed under MPL-2.0.

See [COMPATIBILITY.md](COMPATIBILITY.md) for tested daemon versions,
connection modes, and local-action requirements. [PARITY.md](PARITY.md) maps
the implementation plan to its automated and live evidence.
