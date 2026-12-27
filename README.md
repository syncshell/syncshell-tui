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
- a terminal at least 60 columns by 16 rows that supports an alternate screen

## Run

For an unambiguous local Syncthing installation, configuration and credentials
are discovered automatically:

```sh
go run ./cmd/syncshell-tui
```

Where Syncthing has never run, with no configuration in the default places and
no `-config` or `-endpoint`, the TUI offers to start it: press `s`. It starts
Syncthing's user unit with `systemctl --user` when there is one, otherwise
`syncthing serve --no-browser` in the background, and connects once a
configuration appears. It never enables a start at login. When Syncthing
cannot be reached at start, the TUI retries every 2 seconds; `r` retries at
once.

Select a local configuration explicitly when more than one exists:

```sh
go run ./cmd/syncshell-tui -config /path/to/config.xml
```

Choose portable Unicode icons, Nerd Font icons, or ASCII symbols explicitly:

```sh
go run ./cmd/syncshell-tui -icons nerd
```

The default is `unicode`. Font detection is intentionally not guessed.

The default theme `auto` follows your terminal, light or dark. The TUI asks it
for its background, text and palette, keeps its hues, and makes a color lighter
or darker only where it could not be read otherwise. It asks again when the
terminal reports a change and when its window gets the focus, so it follows
Omarchy and a day and night switch while it runs.

`-theme dark` and `-theme light` ask for one of the two: the TUI paints its own
background if your terminal is not like that, or does not say. Or choose a fixed
theme:

```sh
go run ./cmd/syncshell-tui -theme nord
```

`Ctrl-P` -> `TUI theme` switches between these and every discovered
`colors.toml` theme for the current run. Themes may live in Omarchy's stock or
user directories, or in `~/.config/syncshell/themes/<name>/colors.toml` on any
distribution. `SIGUSR2`, the redraw hint Omarchy sends to terminal apps, does
no harm and needs no answer; following the desktop needs no hook.

Color output follows the standard `NO_COLOR` convention in `-color auto`
mode. An explicit application choice overrides that environment default:

```sh
go run ./cmd/syncshell-tui -color always
```

The complete policy is `-color auto|always|never`. Choosing a theme from inside
the TUI also counts as an explicit color choice unless `-color never` locked
color off.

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

On Omarchy, launch a dedicated tiled terminal through the canonical TUI
launcher so Hyprland applies its terminal rules:

```sh
omarchy launch or focus tui --app-id=org.omarchy.syncshell-tui \
  "$(pwd)/bin/syncshell-tui" -icons nerd -color always
```

Using an arbitrary terminal app-id bypasses Omarchy's `TUI.*` and
`org.omarchy.*` window matching and can produce inconsistent tiling behavior.

Checks, explained in [verification/README.md](verification/README.md):

```sh
go test ./...              # while working
scripts/verify.sh          # before a push: adds race and models, needs Java
scripts/verify.sh --long   # before a release: adds random use and end-to-end
```

The end-to-end phases drive the TUI by keyboard against two disposable Syncthing
instances. They need `bwrap` and `syncthing` 2.x, and run without a network, so
your own Syncthing and your files stay out of reach. A single phase also runs
with `go run -tags e2e ./tests/e2e -phase tests/e2e/phases/1-overview.toml`.

## Workflows

Overview uses a Folders/Devices selector, a compact resource list, and details
for the selected item. Press `h`/`l` or left/right to switch resource types,
then `j`/`k` or up/down to move through the list. Press `/` before typing to
filter locally and `a` for contextual actions. Folder and device editors use
typed, tabbed forms while retaining the daemon's complete resource documents
as private baselines, so unknown fields are not discarded. Sharing and ignore
patterns live in the same forms. Secret values are masked as `[unchanged]`.
Press `Ctrl-S` to save or `Esc` to close; discarding a changed draft requires
an explicit confirmation.

Settings uses the same tabs as Syncshell Web: General, GUI, Connections,
Ignored Devices, and Ignored Folders. Advanced Configuration exposes typed
sections for the full daemon configuration. Full-config saves re-read the
daemon state first and refuse to overwrite a concurrent external change.

The conflict tab discovers indexed Syncthing conflict names. Press `/` to
filter, `s` to scan the selected directory, or `S` to scan every folder. Local
open/restore actions appear only after host verification. Restoring a conflict
copy never replaces an existing original.

The Notifications tab does not treat viewing as acknowledgement. Select a card
and press `Enter` to acknowledge it or apply its specific action. Other cards
remain pending. Its parenthesized count uses the terminal's native success,
warning, or danger color for the highest displayed severity.

Press `Ctrl-P` for settings/defaults, bulk pause/resume and rescans, ignored
offers, recent changes, listener/discovery diagnostics, logs, restart, and
shutdown. Syncthing updates stay with your package manager or the Syncthing web
GUI.

## Terminal tab status

The TUI reports its state through the Program Status Protocol (OSC 7501), so
a terminal that supports it, such as Rex, can show it on the tab. Terminals
without support ignore the sequence.

| State     | When                                                            |
| --------- | --------------------------------------------------------------- |
| `working` | connecting, starting or restarting Syncthing, syncing, scanning |
| `blocked` | Syncthing not running yet, an offer waits, or a reconnect is    |
|           | needed (`kind=question`)                                        |
| `error`   | Syncthing unreachable, not installed or not started, or a       |
|           | folder has errors                                               |
| `idle`    | up to date, paused, out of sync, or Syncthing shut down         |

Messages carry counts, never names from other devices. Conflicts are not
reported. The TUI keeps one root record, sends it only when it changes, and
clears it when you quit. Inside tmux the sequence does not reach the outer
terminal; tmux forwards only sequences wrapped for its passthrough.

## Keyboard

- `1`, `2`, `3`: switch tabs
- `Tab`, `Shift-Tab`: switch main workspaces forward or backward
- `h`, `l` or left/right: move through horizontal choices
- `j`, `k` or up/down: move through vertical choices
- `Enter`: open details, toggle a checkbox/share, or edit the selected field
- `Esc`: return one level
- `/`: filter the current list
- `p`: pause or resume the selected folder or remote device; on this device all
  folders. The header shows on every tab what is paused
- `s`: rescan the selected folder
- `r`: refresh
- `a`: actions for the selected folder, device, conflict, or notice
- `Ctrl-P`: global commands
- `Ctrl-S`: save the open form
- `e`: edit an encryption password on a selected sharing row
- `?`: contextual help
- `c`: connection details on the start screen after a failed connection
- `q` or `Ctrl-C`: quit, after confirming any unsaved form changes; not while
  a form saves or versions are restored

Mouse clicks cover main and form tabs, the Overview selector, resource rows,
detail disclosures, and typed form controls. Every mouse route has a keyboard
equivalent.

Icons are font glyphs rather than embedded multicolor images. Syncshell colors
them by semantic role: folders and time use yellow, healthy/local/LAN states
use green, internet and information use cyan, relays and uploads use magenta,
offline devices use muted text, and errors use red. Those roles follow the
active terminal or fixed Omarchy palette. The Overview selector's `[` and `]`
also use its yellow role.

## License

Syncshell TUI is licensed under MPL-2.0.

See [COMPATIBILITY.md](COMPATIBILITY.md) for tested daemon versions,
connection modes, and local-action requirements. [PARITY.md](PARITY.md) maps
the implementation plan to its automated and live evidence.
