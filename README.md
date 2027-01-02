<h1 align="center">Syncshell TUI</h1>

<p align="center">
  <a href="https://github.com/syncshell/syncshell-tui/actions/workflows/ci.yml">
    <img
      alt="CI"
      src="https://img.shields.io/github/actions/workflow/status/syncshell/syncshell-tui/ci.yml?branch=dev&amp;event=push&amp;style=flat-square&amp;logo=github&amp;logoColor=white&amp;label=CI&amp;labelColor=2e3440"
    ></a>
  <a href="https://app.codecov.io/gh/syncshell/syncshell-tui">
    <img
      alt="Test coverage"
      src="https://img.shields.io/codecov/c/github/syncshell/syncshell-tui/main?label=coverage&amp;style=flat-square&amp;logo=codecov&amp;logoColor=white&amp;labelColor=2e3440&amp;color=F01F7A"
    ></a>
  <a href="https://github.com/syncshell/syncshell-tui/releases">
    <img
      alt="Latest version"
      src="https://img.shields.io/github/v/tag/syncshell/syncshell-tui?sort=semver&amp;style=flat-square&amp;label=&amp;logo=git&amp;logoColor=white&amp;labelColor=2e3440&amp;color=5e81ac"
    ></a>
  <a href="COMPATIBILITY.md">
    <img
      alt="Linux, macOS, Windows"
      src="https://img.shields.io/badge/Linux%20%7C%20macOS%20%7C%20Windows-9ece6a?style=flat-square&amp;logo=gnometerminal&amp;logoColor=white&amp;label=OS&amp;labelColor=2e3440"
    ></a>
  <a href="https://github.com/syncthing/syncthing/releases/tag/v2.1.3">
    <img
      alt="Syncthing ≥ v2.1.3"
      src="https://img.shields.io/badge/Syncthing-%E2%89%A5%20v2.1.3-26b6db?style=flat-square&amp;logo=syncthing&amp;logoColor=white&amp;labelColor=2e3440"
    ></a>
  <a href="LICENSE">
    <img
      alt="License"
      src="https://img.shields.io/github/license/syncshell/syncshell-tui?label=license&amp;style=flat-square&amp;logo=opensourceinitiative&amp;logoColor=white&amp;labelColor=2e3440&amp;color=ebcb8b"
    ></a>
</p>

A terminal interface for [Syncthing](https://github.com/syncthing/syncthing).
See the state of every file, resolve sync conflicts and change any setting
without a browser. Syncthing can run on your computer or on a remote one. The
TUI is part of [Syncshell](https://github.com/syncshell/syncshell), but works on
its own.

![Folders with their state on the left, details of the selected folder on the right](assets/overview.png)

<table>
  <tr>
    <td width="50%" valign="top">
      <h4>File tree</h4>
      <a href="assets/files.png">
        <img src="assets/files.png" width="100%"
          alt="Files with their sync state, and both versions of the chosen one">
      </a>
    </td>
    <td width="50%" valign="top">
      <h4>Conflict review (beta)</h4>
      <a href="assets/conflicts.png">
        <img src="assets/conflicts.png" width="100%"
          alt="A file and its conflict copy, and what to do with them">
      </a>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h4>Devices</h4>
      <a href="assets/devices.png">
        <img src="assets/devices.png" width="100%"
          alt="Devices with their state, and why the chosen one is not connected">
      </a>
    </td>
    <td width="50%" valign="top">
      <h4>Notifications</h4>
      <a href="assets/notifications.png">
        <img src="assets/notifications.png" width="100%"
          alt="Notifications, and a new device that can be added or ignored">
      </a>
    </td>
  </tr>
</table>

## Demo video

The file tree, a sync conflict, devices, notifications and themes.

https://github.com/user-attachments/assets/c16470c5-ad0b-4efa-83a6-2efde9675d4b

## What you get

- **Every file and its state:** browse and search all folders, and see which
  files are missing, outdated or failed
- **Conflicts:** see both versions with their paths, open them and keep one
- **Everything configurable:** all web UI settings (sharing, ignores,
  versioning, encryption)
- **Live status:** state, connected devices, upload/download rates and uptime
- **Asks first:** before it removes or overwrites anything
- **Fits your terminal:** uses its colors, or a theme you pick, with Nerd Font
  icons, mouse and vim keys
- **Easy to start:** finds your Syncthing, works over SSH, and shows your device
  ID as a QR code

See also [how it compares with other TUIs](#compared-with-other-tuis).

## Quick start

```bash
syncshell-tui
```

The TUI finds your local Syncthing on its own. If you have never started
Syncthing, the TUI offers to do it for you.

| Key             | Action                                                                     |
| --------------- | -------------------------------------------------------------------------- |
| `1-3`           | switch tabs: **Overview**, **Notifications** and **Sync Conflicts**        |
| `Tab`           | switch views: **Files**, **Folders** and **Devices**, or leave the details |
| `h`/`j`/`k`/`l` | select items, jump to details and back, or fold the file tree              |
| `Enter`         | go to the details, or open the selected entry there                        |
| `o`             | open a folder in your file manager or a file in its app (`Ctrl-Enter`)     |
| `a`             | actions for the selection: edit, share, ignores, versions or remove        |
| `/`             | filter folders and devices, or search across all files                     |
| `Ctrl+<-/->`    | resize the left and right panes                                            |
| `?`             | full key list, including `p` (pause/resume) and `Ctrl-P` (global menu)     |
| `q`             | quit (asks before discarding unsaved changes)                              |

## Install

With [mise](https://mise.jdx.dev) (included with Omarchy, works on Arch, Linux
and macOS; AUR packages `syncshell-tui` and `syncshell-tui-bin` are in
preparation):

```bash
mise use -g github:syncshell/syncshell-tui
```

<details>
<summary><strong>Debian and Ubuntu (apt)</strong></summary>

```bash
sudo mkdir -p /etc/apt/keyrings
curl -fsSL https://syncshell.github.io/packages/syncshell.asc |
  sudo tee /etc/apt/keyrings/syncshell.asc > /dev/null
printf '%s %s\n' \
  "deb [signed-by=/etc/apt/keyrings/syncshell.asc]" \
  "https://syncshell.github.io/packages/deb stable main" |
  sudo tee /etc/apt/sources.list.d/syncshell.list
sudo apt update && sudo apt install syncshell-tui
```

</details>

<details>
<summary><strong>Fedora (dnf)</strong></summary>

```bash
curl -fsSL https://syncshell.github.io/packages/rpm/syncshell.repo |
  sudo tee /etc/yum.repos.d/syncshell.repo
sudo dnf install syncshell-tui
```

</details>

<details>
<summary><strong>macOS and Linux (Homebrew, built from source)</strong></summary>

```bash
brew install syncshell/tap/syncshell-tui
```

</details>

<details>
<summary><strong>Windows (winget or Scoop)</strong></summary>

```powershell
winget install Syncshell.SyncshellTUI
```

```powershell
scoop bucket add syncshell https://github.com/syncshell/scoop-bucket
scoop install syncshell-tui
```

</details>

<details>
<summary><strong>From source (Go 1.26 and newer)</strong></summary>

```bash
go install github.com/syncshell/syncshell-tui/cmd/syncshell-tui@latest
```

</details>

You can also download it from the
[releases](https://github.com/syncshell/syncshell-tui/releases), which include
files for FreeBSD.

Your terminal needs at least 44 columns and 16 rows. Resolving conflicts and
opening their folder only work on Linux for now. Everything else works on all
systems, see [COMPATIBILITY.md](COMPATIBILITY.md).

## Features

### File tree

The **Files** view shows the sync state of every file. The dot is filled if the
file is on this device, and its color tells you if it is up to date. If
something is wrong with a file, you also see it on the folders above it. Select
a file to see your version next to the latest one, and which devices have it.

The view is as recent as Syncthing's last scan. If you connect to a remote
Syncthing, you can browse the files but not open them.

### Conflict resolution (beta)

The **Conflicts** tab lists the sync conflicts in all your folders. You see both
versions with path, size and date, can open them, and keep the one you want. The
others go to the trash.

This is in beta and only works on Linux for now.

### Safe with your data

- Before you remove, override, revert or restore something, the TUI tells you
  what will change and asks you to confirm
- When you save a form, it only sends the fields you changed, so it never
  overwrites edits made elsewhere
- Restoring a conflict file never overwrites an existing file
- When you keep one version of a conflict, the others go to the trash, and the
  TUI asks you first
- Removing a folder only removes it from Syncthing, your files stay

See [verification/](verification/README.md) for how we test this, also with real
Syncthing instances.

## Usage

### Keybindings

Press `?` in the TUI to see all keys. They are also on the
[website](https://syncshell.io/docs/tui/reference/#keybindings). The mouse
works, too.

### Options

You can connect to a remote Syncthing, or change the theme, icons and colors.
All options are on the
[website](https://syncshell.io/docs/tui/reference/#options).

## Compared with other TUIs

As of 28 December 2026, checked in the code of each program:
[syncthingtui](https://github.com/Evidlo/syncthingtui) 1.0.3,
[stui](https://github.com/corcoran/stui) 0.16.3 and
[synctui](https://github.com/hertelukas/synctui) at `579b43d`. If something is
wrong or outdated, please open an issue.

The table is on the [website](https://syncshell.io/docs/tui/comparison/).

## Roadmap and prior releases

Planned improvements:

- **Large folders:** faster start, less memory and less load on Syncthing
- **Older terminals:** few colors, and fonts without Nerd Font icons
- **Keys:** make them work the same in `tmux`, over SSH, on macOS and on Windows
- **Clipboard:** select text and copy it over SSH (OSC 52)
- **Syncshell server:** control your Syncshell server (alpha)

See [CHANGELOG.md](CHANGELOG.md) for all releases.

## Development

```bash
make build                 # builds bin/syncshell-tui
go test ./...              # while working
scripts/verify.sh          # before a push, needs Java
scripts/verify.sh --long   # before a release, needs bwrap and syncthing
```

The end-to-end tests start temporary Syncthing instances without network access.
They never touch your own.

## Security and license

The TUI runs with your permissions and only talks to Syncthing. The API key
gives full access to Syncthing's settings. That's why the TUI only reads it from
Syncthing's own configuration or from a private file, never from the command
line.

Syncshell TUI is [MIT licensed](LICENSE).
