# Compatibility

Syncshell TUI talks directly to the selected Syncthing REST and Event APIs.
The initial release target is Syncthing 2.1.x, tested on Linux against
disposable Syncthing 2.1.3, 2.1.7 and 2.2.0 peers.

## Platforms

Release builds cover Linux (amd64, arm64, armv7), macOS (amd64, arm64),
Windows (amd64, arm64), and FreeBSD (amd64, arm64). Every platform keeps the
full REST and event workflow set. Platform differences:

| Feature                       | Linux | macOS | Windows | FreeBSD |
| ----------------------------- | ----- | ----- | ------- | ------- |
| Automatic config discovery    | yes   | yes   | yes     | yes     |
| Resolve local conflicts       | yes   | no    | no      | no      |
| Omarchy theme following       | yes   | no    | no      | no      |
| `SIGUSR2` is caught           | yes   | yes   | no      | yes     |

Discovery reads `STCONFDIR` and `STHOMEDIR` first, then Syncthing's default
directory: `~/.local/state/syncthing` (or `$XDG_STATE_HOME/syncthing`),
`~/Library/Application Support/Syncthing` on macOS, and
`%LOCALAPPDATA%\Syncthing` on Windows. Windows protects the API-key file with
its access control lists rather than file mode bits.

## Connection modes

- Unambiguous local native installations can be discovered automatically.
- `-config` selects a local `config.xml` explicitly.
- `-endpoint` supports HTTP, HTTPS, reverse-proxy path prefixes, and Unix
  sockets. It requires a private `-api-key-file`.
- HTTPS uses normal certificate validation unless `-tls-certificate` pins a
  certificate. `-insecure-tls` is an explicit target-local opt-out.
- `-expected-device-id` prevents a valid credential from silently selecting
  the wrong daemon.

Changing the GUI address, API key, authentication mode, user, password, or TLS
mode is a deliberate connection transition. After the daemon accepts the save,
the TUI freezes the last known state and requires a restart. For an explicit
remote target, update the protected API-key file before reconnecting. It never
retries with the old credential or silently selects another endpoint.

## Host capabilities

API workflows work with local and remote daemons. Local conflict-file actions
are currently implemented on Linux and require stronger verification:

- the selected configuration must match the path reported by the daemon;
- a TCP listener must belong to a same-user Syncthing process in the same
  mount, PID, and network namespaces, or the Unix socket must be same-user;
- the indexed folder path must still match its current configuration;
- every version must still be the same regular file;
- restoring never replaces an existing original path; and
- keeping one version swaps its name with the current file in one step and
  moves the others to the trash of the user, as freedesktop.org specifies it.

Resolving works in a headless session after verification. Opening
a directory additionally requires `xdg-open` and a graphical session. Other
platforms report these host actions as unavailable while retaining all REST
workflows.

Syncshell does not check for or install Syncthing updates; the package manager
or the Syncthing web GUI keeps that role.
Restart and shutdown call only the selected daemon's API. The only
operating-system service the TUI touches is the first start where Syncthing
never ran, after the user presses `s`: `systemctl --user start
syncthing.service`, or a detached `syncthing serve --no-browser` without that
unit. It never enables a start at login and installs nothing.

The `gui.theme` setting changes Syncthing's browser interface. Syncshell TUI
uses terminal palette roles and does not reuse the browser theme.

## Terminal presentation

The minimum supported terminal size is 44 columns by 16 rows. The list and its
details are side by side, and below 82 columns one above the other if the window
has 26 rows. Without that, one of them shows at a time below 60 columns.
Mouse clicks are supported for main and form tabs, the Overview selector,
visible resource rows, detail disclosures, and form controls. Every mouse
route has a keyboard equivalent.

`-icons auto`, the default, uses Nerd Font icons in Ghostty, WezTerm and kitty
0.36 or newer, which bring them along, and where fontconfig or macOS knows an
installed Nerd Font 3. Over SSH only the terminal's own answer counts, inside tmux
only an installed font. Everything else gets Unicode symbols that common fonts
have. No program can see whether an icon came out as a box; `Ctrl-P` -> `Icons`
switches at once, and `-icons nerd`, `unicode` or `ascii` decides for good.
Frames and separators use line-drawing characters in every profile.

Every theme goes through one calculation. It starts from a background, a text
color and hues, and gives each role a color with a contrast of at least 4.5:1 on
what is behind it, measured as the terminal will show it:

- `-theme auto`, the default, asks the terminal (OSC 4, 10 and 11). Most
  terminals answer, on Windows from Windows Terminal 1.22. Text keeps the
  terminal's own color. Omarchy's current state is read only to label the
  choice.
- `-theme dark` and `-theme light` follow a terminal that is so already. On any
  other, and on one that does not answer, the TUI paints its own background.
- Named themes come from `/usr/share/omarchy/themes`, `~/.config/omarchy/themes`
  and `~/.config/syncshell/themes`. The last location makes the same
  `colors.toml` format portable to other distributions. The TUI then paints the
  background and the text itself, and does not follow the desktop.

With only 16 colors the TUI chooses among the terminal's own by their measured
contrast, shows the selection in reverse and leaves out bold on colored text,
which many terminals would turn into another color. A painted background needs
more colors, so the TUI follows the terminal there. Without an answer it uses
the terminal's text color and its plain colors, and guesses no black or white.

Changes arrive through mode 2031 (Ghostty, kitty, Contour, VTE 0.82, tmux 3.6
and others) or when the window gets the focus; in tmux this needs
`set -g focus-events on`. `SIGUSR2`, Omarchy's redraw hint, is caught and needs
no answer.

Bubble Tea normally detects and downsamples the terminal color profile.
`-color auto` honors `NO_COLOR`; `-color always` is the per-application
override, and `-color never` locks styling to monochrome. This follows the
`NO_COLOR` convention that command-line and application configuration may
override the environment default.

Success, warning, danger and info keep the hue that the terminal or theme gives
to green, yellow, red and cyan. Text and symbols remain present when colors are
muted or unavailable, and without colors the active tab is shown in reverse
video.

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

## Omarchy

Start the TUI through Omarchy's launcher, so that Hyprland applies its rules for
terminal programs. Another app ID can tile differently:

```sh
omarchy launch or focus tui --app-id=org.omarchy.syncshell-tui syncshell-tui
```
