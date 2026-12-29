<h1 align="center">Syncshell TUI</h1>

<p align="center">
  <a href="https://github.com/syncshell/syncshell-tui/actions/workflows/ci.yml">
    <img
      alt="CI"
      src="https://img.shields.io/github/actions/workflow/status/syncshell/syncshell-tui/ci.yml?branch=dev&amp;event=push&amp;style=flat-square&amp;logo=github&amp;logoColor=white&amp;label=CI&amp;labelColor=2e3440"
    ></a>
  <a href="https://github.com/syncshell/syncshell-tui/releases">
    <img
      alt="Latest version"
      src="https://img.shields.io/github/v/tag/syncshell/syncshell-tui?sort=semver&amp;style=flat-square&amp;label=version&amp;logo=git&amp;logoColor=white&amp;labelColor=2e3440&amp;color=5e81ac"
    ></a>
  <a href="COMPATIBILITY.md">
    <img
      alt="Linux, macOS, Windows, FreeBSD"
      src="https://img.shields.io/badge/Linux%20%7C%20macOS%20%7C%20Windows%20%7C%20FreeBSD-9ece6a?style=flat-square&amp;logo=gnometerminal&amp;logoColor=white&amp;label=OS&amp;labelColor=2e3440"
    ></a>
  <a href="https://github.com/syncthing/syncthing/releases/tag/v2.1.3">
    <img
      alt="Syncthing ≥ v2.1.3"
      src="https://img.shields.io/badge/Syncthing-%E2%89%A5%20v2.1.3-26b6db?style=flat-square&amp;logo=syncthing&amp;logoColor=white&amp;labelColor=2e3440"
    ></a>
  <a href="LICENSE">
    <img
      alt="License"
      src="https://img.shields.io/github/license/syncshell/syncshell-tui?style=flat-square&amp;logo=opensourceinitiative&amp;logoColor=white&amp;labelColor=2e3440&amp;color=ebcb8b"
    ></a>
</p>

A terminal interface for [Syncthing](https://github.com/syncthing/syncthing).
See the state of every file, resolve sync conflicts and change any setting
without a browser. Syncthing can run on your computer or on a remote one. Part
of [Syncshell](https://github.com/syncshell/syncshell), but works without it.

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

- **Every file and its state:** browse and search all folders, see what is
  missing, newer or failed
- **Conflicts:** see both versions with their paths, open them and keep one
- **Everything configurable:** all web UI settings (sharing, ignores,
  versioning, encryption)
- **Live status:** state, connected devices, upload/download rates and uptime
- **Careful:** asks before removing or overwriting anything
- **Your terminal:** its colors and themes, Nerd Font icons, mouse and vim keys
- **Easy to start:** finds Syncthing by itself, works over SSH, shows your
  device ID as a QR code

How it compares with other TUIs is [below](#compared-with-other-tuis).

## Quick start

```bash
syncshell-tui
```

A local Syncthing is found automatically. If none has ever run, the TUI offers
to start it.

| Key             | Action                                                                     |
| --------------- | -------------------------------------------------------------------------- |
| `1-3`           | switch tabs: **Overview**, **Notifications** and **Sync Conflicts**        |
| `Tab`           | switch views: **Files**, **Folders** and **Devices**, or leave the details |
| `h`/`j`/`k`/`l` | select items, jump to details and back, or fold the file tree              |
| `Enter`         | go to the details; there open the other view, fold headings or choose      |
| `o`             | open a folder in your file manager or a file in its program (`Ctrl-Enter`) |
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
<summary><strong>Windows (Scoop)</strong></summary>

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

Or take a file from the
[releases](https://github.com/syncshell/syncshell-tui/releases).

The TUI needs a terminal of at least 44 columns by 16 rows. All systems have the
same features, except that resolving conflicts and opening their folder work on
Linux only; see [COMPATIBILITY.md](COMPATIBILITY.md).

## Features

### File tree

The **Files** view shows every file with its state: what is on this device, as a
full, partly filled or empty dot, and in green, yellow or red whether that is
the latest version. A directory shows the worst of what is in it, so the way
down leads to the file. The details compare the version on this device with the
latest one, and say who can send it.

The states are as of Syncthing's last scan. If Syncthing runs on another
computer, the tree shows what it knows of the files, and cannot open them.

### Conflict resolution (beta)

The **Conflicts** tab finds the sync conflicts in your folders. See both
versions with path, size and date, open them in their program, and keep the one
you want. The others go to the trash.

This is in beta and works only on Linux for now.

### Safe with your data

- Removing, overriding, reverting and restoring versions ask first and name what
  will change
- Saving a form sends only changed fields and never overwrites edits made
  elsewhere
- Restoring a conflict file never overwrites an existing file
- Keeping one version of a conflict asks first and moves the others to the trash
- Removing a folder removes it from Syncthing; your files stay

[verification/](verification/README.md) describes the rules behind this and how
they are tested, also with real Syncthings.

## Usage

### Keybindings

Press `?` for this list. The mouse works, too.

| Key          | Action                                             |
| ------------ | -------------------------------------------------- |
| `1` `2` `3`  | Overview, Notifications, Conflicts                 |
| `Tab`        | next view: Files, Folders, Devices; `Shift-Tab`    |
|              | goes back, and `]` `[` do the same; from the       |
|              | details all of them lead back to the list          |
| `h` `l`      | to the list and to its details, also with the      |
|              | arrow keys; in the file tree fold and unfold       |
| `Ctrl-Left`  | make the list narrower, `Ctrl-Right` wider; also   |
|              | `<` `>`, as macOS uses these keys itself           |
| `j` `k`      | move up and down, also with the arrow keys         |
| `Enter`      | from a list to its details; there do what is       |
|              | selected, such as open the other view of a folder  |
| `Ctrl-Enter` | open a folder in the file manager, or a file in    |
|              | its program; `o` does the same in every terminal   |
| `/`          | filter the list; in the file tree search all files |
| `a`          | actions for the selection                          |
| `p`          | pause or resume; on this device all folders        |
| `s`          | rescan the selected folder or directory            |
| `r`          | refresh                                            |
| `Ctrl-P`     | global actions                                     |
| `Ctrl-S`     | save a form                                        |
| `Esc`        | go back                                            |
| `q`          | quit                                               |

### Options

| Option                             | Use                                    |
| ---------------------------------- | -------------------------------------- |
| `-config FILE`                     | choose one of several local Syncthings |
| `-endpoint URL -api-key-file FILE` | connect to a remote one                |
| `-expected-device-id ID`           | refuse to connect to any other device  |
| `-tls-certificate FILE`            | trust exactly this certificate         |
| `-theme NAME`                      | `auto`, `dark`, `light`, theme `nord`  |
| `-icons NAME`                      | `auto`, `nerd`, `unicode` or `ascii`   |
| `-color MODE`                      | `auto`, `always` or `never`            |
| `-intro=false`                     | start without the logo                 |
| `-read-only`                       | look, but change nothing               |
| `-default-config`                  | print a settings file to start from    |

By default the TUI uses the colors of your terminal and follows them when they
change, for example with an Omarchy theme. `Ctrl-P` switches the theme while it
runs. Your own themes go to `~/.config/syncshell/themes/<name>/colors.toml`.

The icons come from [Nerd Fonts](https://www.nerdfonts.com) where your terminal
or an installed font has them, otherwise they are plain Unicode. If you see
boxes, press `Ctrl-P` and choose **Icons**.

For a remote Syncthing, keep the API key in a file that only you can read:

```bash
chmod 600 ~/.config/syncthing-api-key
syncshell-tui -endpoint https://host.example:8384 \
  -api-key-file ~/.config/syncthing-api-key
```

## Compared with other TUIs

As of 28 December 2026, checked in the code of each program:
[syncthingtui](https://github.com/Evidlo/syncthingtui) 1.0.3,
[stui](https://github.com/corcoran/stui) 0.16.3 and
[synctui](https://github.com/hertelukas/synctui) at `579b43d`. If
something is wrong or outdated, please open an issue.

|                                      | Syncshell  | syncthingtui | stui    | synctui    |
| ------------------------------------ | ---------- | ------------ | ------- | ---------- |
| Language                             | Go         | Go           | Rust    | Rust       |
| Framework                            | Bubble Tea | Bubble Tea   | Ratatui | Ratatui    |
| License                              | MIT        | GPL-3.0      | MIT     | Apache/MIT |
| **Every day**                        |            |              |         |            |
| Folders and devices, live            | ✅         | ✅           | 🟡 1    | 🟡 2       |
| Pause, resume and rescan             | ✅         | ✅           | 🟡 1    | ❌         |
| Out of sync files                    | ✅         | ❌           | ✅      | ❌         |
| Failed files with the reason         | ✅         | ❌           | ❌      | ❌         |
| Mouse                                | ✅         | ❌           | ❌      | ❌         |
| **Files and conflicts**              |            |              |         |            |
| Browse and search all files          | ✅         | ❌           | ✅      | ❌         |
| Resolve sync conflicts (beta)        | ✅         | ❌           | ❌      | ❌         |
| Restore old versions                 | ✅         | ❌           | ✅      | ❌         |
| Preview files and images             | ❌         | ❌           | ✅      | ❌         |
| Choose the sort order                | ❌         | ❌           | ✅      | ❌         |
| **Set up and configuration**         |            |              |         |            |
| Finds Syncthing by itself            | ✅         | ✅           | ❌      | ❌         |
| Add folders and devices              | ✅         | ✅           | ❌      | 🟡 3       |
| All folder and device settings       | ✅         | 🟡           | 🟡      | 🟡         |
| Syncthing's own settings             | ✅         | ✅           | ❌      | ❌         |
| Encrypted folders                    | ✅         | ❌           | ❌      | ❌         |
| Device ID as a QR code               | ✅         | ✅           | ❌      | ✅         |
| **Safety and verification**          |            |              |         |            |
| Saves only changed fields            | ✅         | ❌           | ❌      | —          |
| Confirms destructive actions         | ✅         | 🟡 4         | ✅      | —          |
| Verifies TLS certificates            | ✅         | ❌           | ✅      | ✅         |
| Formal state-machine models (TLA+)   | ✅         | ❌           | ❌      | ❌         |
| End-to-end tests with real Syncthing | ✅         | ❌           | ❌      | ❌         |

- 1: folders only, no devices.
- 2: every folder starts as "Up to Date" until something changes.
- 3: folders, and devices that ask to connect.
- 4: confirms restart and shutdown, but removes folders and devices without
  asking.

## Roadmap and prior releases

Planned improvements:

- **Large folders:** faster start, less memory and less load on Syncthing
- **Older terminals:** few colors, and fonts without Nerd Font icons
- **Keys:** the same ones in `tmux`, over SSH, on macOS and on Windows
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

The end-to-end tests use throwaway Syncthings without a network. Your own is out
of reach.

## Security and license

The TUI runs with your permissions and sends nothing to anyone but Syncthing.
The API key allows changing Syncthing's whole configuration, so the TUI reads it
only from Syncthing's own configuration or from a private file, never from the
command line.

Syncshell TUI is [MIT licensed](LICENSE).
