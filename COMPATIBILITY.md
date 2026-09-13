# Compatibility

Syncshell TUI talks directly to the selected Syncthing REST and Event APIs.
The initial release target is Syncthing 2.1.x on Linux, tested against two
disposable Syncthing 2.1.3 peers.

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
- the conflict copy must still be the same regular file; and
- restoring never replaces an existing original path.

Restoring a filename works in a headless session after verification. Opening
a directory additionally requires `xdg-open` and a graphical session. Other
platforms report these host actions as unavailable while retaining all REST
workflows.

Self-upgrade is shown only when the selected daemon reports an available
upgrade. Package-managed Syncthing builds commonly disable self-upgrade.
Restart and shutdown call only the selected daemon's API; they never install,
enable, or control an operating-system service.

The `gui.theme` setting changes Syncthing's browser interface. Syncshell TUI
uses terminal palette roles and does not reuse the browser theme.

## Terminal presentation

The minimum supported terminal size is 60 columns by 16 rows. Wide terminals
show persistent master/detail panes; compact terminals show one pane at a time.
Mouse clicks are supported for main and form tabs, the Overview selector,
visible resource rows, detail disclosures, and form controls. Every mouse
route has a keyboard equivalent.

`-icons unicode` is the portable default. `-icons nerd` requires a configured
Nerd Font, while `-icons ascii` avoids non-ASCII glyphs. Syncshell does not try
to detect the active terminal font.

`-theme auto` is the default and emits semantic ANSI roles, allowing the
terminal to own appearance. Omarchy is detected through `/etc/os-release` and
its current state directory only to label the active choice and discover its
fixed palettes. Shipped themes come from `/usr/share/omarchy/themes`; user
themes come from `~/.config/omarchy/themes`. A theme must provide
`colors.toml`. `-theme terminal` remains available on every operating system.

Named Omarchy themes use exact RGB values and paint the TUI background. They
work best in a true-color terminal and degrade through the terminal's color
profile when fewer colors are available. Fixed themes do not change when the
desktop theme changes. Auto mode follows live terminal palette changes and
accepts `SIGUSR2` as a redraw hint, matching OpenCode's Omarchy integration.

Bubble Tea normally detects and downsamples the terminal color profile.
`-color auto` honors `NO_COLOR`; `-color always` is the per-application
override, and `-color never` locks styling to monochrome. This follows the
`NO_COLOR` convention that command-line and application configuration may
override the environment default.

Status and notification colors use the terminal's native ANSI roles. Success,
warning, danger, and cyan/teal therefore follow the terminal theme rather than
hard-coded RGB values. Text and symbols remain present when colors are muted or
unavailable.

Support-bundle saving depends on `/rest/debug/support`. A tested Arch Linux
Syncthing 2.1.3 package closed that endpoint without a response; Syncshell TUI
reports the daemon failure and does not substitute another collection path.
