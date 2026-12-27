<h1 align="center">Syncshell TUI = <strong>Sync</strong>thing in your <strong>shell</strong></h1>

<p align="center">
  <a href="https://github.com/syncshell/syncshell-tui/actions/workflows/ci.yml">
    <img
      alt="CI"
      src="https://img.shields.io/github/actions/workflow/status/syncshell/syncshell-tui/ci.yml?branch=main&amp;style=flat-square&amp;logo=github&amp;logoColor=white&amp;label=CI&amp;labelColor=2e3440"
    ></a>
  <a href="https://github.com/syncshell/syncshell-tui/releases">
    <img
      alt="Latest version"
      src="https://img.shields.io/github/v/tag/syncshell/syncshell-tui?sort=semver&amp;style=flat-square&amp;label=version&amp;logo=git&amp;logoColor=white&amp;labelColor=2e3440&amp;color=5e81ac"
    ></a>
  <a href="COMPATIBILITY.md">
    <img
      alt="Linux, macOS, Windows, FreeBSD"
      src="https://img.shields.io/badge/Linux%20%7C%20macOS%20%7C%20Windows%20%7C%20FreeBSD-9ece6a?style=flat-square&amp;logo=gnometerminal&amp;logoColor=white&amp;label=terminal&amp;labelColor=2e3440"
    ></a>
  <a href="https://github.com/syncthing/syncthing/releases/tag/v2.1.3">
    <img
      alt="Tested with Syncthing ≥ v2.1.3"
      src="https://img.shields.io/badge/tested%20Syncthing-%E2%89%A5%20v2.1.3-26b6db?style=flat-square&amp;logo=syncthing&amp;logoColor=white&amp;labelColor=2e3440"
    ></a>
  <a href="LICENSE">
    <img
      alt="License"
      src="https://img.shields.io/github/license/syncshell/syncshell-tui?style=flat-square&amp;logo=opensourceinitiative&amp;logoColor=white&amp;labelColor=2e3440&amp;color=ebcb8b"
    ></a>
</p>

Syncshell TUI is a keyboard-first terminal interface for
[Syncthing](https://github.com/syncthing/syncthing). It shows folders and
devices live, resolves sync conflicts, answers notifications and edits the
configuration, without a browser. It is one small binary that talks to Syncthing
directly, on this computer or on a remote one. It belongs to
[Syncshell](https://github.com/syncshell/syncshell), but does not need it.

![Folders with their state on the left, details of the selected folder on the right](assets/overview.png)

<table>
  <tr>
    <td width="50%" valign="top">
      <h4>Devices</h4>
      <a href="assets/devices.png">
        <img src="assets/devices.png" width="100%"
          alt="This device and remote devices with their sync status">
      </a>
    </td>
    <td width="50%" valign="top">
      <h4>Conflict review (beta)</h4>
      <a href="assets/conflicts.png">
        <img src="assets/conflicts.png" width="100%"
          alt="A conflict copy beside the current file, with restore available">
      </a>
    </td>
  </tr>
</table>

## Quick start

```bash
syncshell-tui
```

A local Syncthing is found automatically. If none has ever run, the TUI offers
to start it.

- press `h` / `l` to switch between **Folders** and **Devices**, `j` / `k` to
  select
- press `a` for everything the selected folder or device can do: edit, share,
  ignore patterns, out of sync items, restore versions, remove
- press `p` to pause or resume it; the header shows on every tab what is paused
- press `Ctrl-P` for the rest: add folders and devices, settings, pause or
  rescan all, logs, restart
- press `2` for sync conflicts and `3` for notifications

## Install

Download the file for your system from the
[releases](https://github.com/syncshell/syncshell-tui/releases). Then, for
example:

```bash
sudo apt install ./syncshell-tui_*_linux_amd64.deb             # Debian, Ubuntu
sudo dnf install ./syncshell-tui_*_linux_amd64.rpm             # Fedora
sudo pacman -U ./syncshell-tui-bin_*_linux_amd64.pkg.tar.zst   # Arch, Omarchy
tar xf syncshell-tui_*.tar.gz                                  # any other
```

Or build it with Go 1.26 or newer:

```bash
go install github.com/syncshell/syncshell-tui/cmd/syncshell-tui@latest
```

Package managers will follow:

| System         | Channel                              | Status  |
| -------------- | ------------------------------------ | ------- |
| Arch, Omarchy  | AUR: `syncshell-tui`, `-bin`         | Planned |
| macOS, Linux   | Homebrew tap                         | Planned |
| Windows        | winget, Scoop                        | Planned |

The TUI needs a terminal of at least 60 columns by 16 rows. All systems have the
same features, except that restoring conflict files and opening their folder
work on Linux only; see [COMPATIBILITY.md](COMPATIBILITY.md).

## Keybindings

Press `?` for this list. The mouse works, too.

| Key         | Action                                              |
| ----------- | --------------------------------------------------- |
| `1` `2` `3` | switch tabs, also `Tab`                             |
| `h` `l`     | move sideways, also with the arrow keys             |
| `j` `k`     | move up and down, also with the arrow keys          |
| `Enter`     | open details, or choose                             |
| `/`         | filter the list                                     |
| `a`         | actions for the selection                           |
| `p`         | pause or resume; on this device all folders         |
| `s`         | rescan the selected folder                          |
| `r`         | refresh                                             |
| `Ctrl-P`    | global actions                                      |
| `Ctrl-S`    | save a form                                         |
| `Esc`       | go back                                             |
| `q`         | quit                                                |

## Options

| Option                             | Use                                             |
| ---------------------------------- | ----------------------------------------------- |
| `-config FILE`                     | choose one of several local Syncthings          |
| `-endpoint URL -api-key-file FILE` | connect to a remote one                         |
| `-expected-device-id ID`           | refuse to connect to any other device           |
| `-tls-certificate FILE`            | trust exactly this certificate                  |
| `-theme NAME`                      | `auto`, `dark`, `light`, or a theme like `nord` |
| `-icons NAME`                      | `unicode`, `nerd` or `ascii`                    |
| `-color MODE`                      | `auto`, `always` or `never`                     |
| `-intro=false`                     | start without the logo                          |

By default the TUI uses the colors of your terminal and follows them when they
change, for example with an Omarchy theme. `Ctrl-P` switches the theme while it
runs. Your own themes go to `~/.config/syncshell/themes/<name>/colors.toml`.

For a remote Syncthing, keep the API key in a file that only you can read:

```bash
chmod 600 ~/.config/syncthing-api-key
syncshell-tui -endpoint https://host.example:8384 \
  -api-key-file ~/.config/syncthing-api-key
```

## Safe with your data

- Removing, overriding, reverting and restoring versions ask first, and name
  exactly what will change.
- Saving a form sends only the fields that you changed. It never overwrites what
  somebody else changed in the meantime.
- Restoring a conflict file never replaces an existing file.
- Removing a folder removes it from Syncthing. Your files stay.

[verification/](verification/README.md) describes the rules behind this and how
they are tested, also with real Syncthings.

## Roadmap and prior releases

| Release | Date       | What changed                                       |
| ------- | ---------- | -------------------------------------------------- |
| Future  | TBD        | package managers for Arch, macOS and Windows       |
|         |            | wording aligned with the Web UI                    |
|         |            | visible pause state, faster start, many bug fixes  |
| 0.1.0   | 2026-11-25 | first release                                      |

## Development

```bash
make build                 # builds bin/syncshell-tui
go test ./...              # while working
scripts/verify.sh          # before a push, needs Java
scripts/verify.sh --long   # before a release, needs bwrap and syncthing
```

The end-to-end tests use throwaway Syncthings without a network. Your own is out
of reach.

## Security and license

The TUI runs with your permissions and sends nothing to anyone but Syncthing.
The API key allows changing Syncthing's whole configuration, so the TUI reads it
only from Syncthing's own configuration or from a private file, never from the
command line.

Syncshell TUI is [MIT licensed](LICENSE).
