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

Support-bundle saving depends on `/rest/debug/support`. A tested Arch Linux
Syncthing 2.1.3 package closed that endpoint without a response; Syncshell TUI
reports the daemon failure and does not substitute another collection path.
