<h1 align="center">Syncshell TUI</h1>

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

Syncshell TUI is a TUI for [Syncthing](https://github.com/syncthing/syncthing).
It shows folders and devices live, tells the state of every file, resolves sync
conflicts, answers notifications and edits the configuration without a browser.
It is one small Go binary talking to Syncthing on your computer or on a remote
machine. It belongs to the [Syncshell](https://github.com/syncshell/syncshell)
family, but works standalone.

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
      <a href="assets/compare.png">
        <img src="assets/compare.png" width="100%"
          alt="The current file and its conflict copy side by side">
      </a>
    </td>
  </tr>
</table>

## What you get

- **Every file and its state:** browse and search all folders, see what is
  missing, newer or failed
- **Conflicts:** compare both versions side by side or open them, and keep one
- **Everything configurable:** all web UI settings (sharing, ignores,
  versioning, encryption)
- **Live status:** state, connected devices, upload/download rates and uptime
- **Careful:** asks before removing or overwriting anything
- **At home in your terminal:** your colors and themes, Nerd Font icons, mouse
  and vim keys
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

**Arch and Omarchy**: with mise, which Omarchy brings along. The AUR packages
`syncshell-tui` and `syncshell-tui-bin` are in preparation.

```bash
mise use -g github:syncshell/syncshell-tui
```

**Debian and Ubuntu**:

```bash
sudo mkdir -p /etc/apt/keyrings
curl -fsSL https://syncshell.github.io/packages/syncshell.asc |
  sudo tee /etc/apt/keyrings/syncshell.asc > /dev/null
echo "deb [signed-by=/etc/apt/keyrings/syncshell.asc] https://syncshell.github.io/packages/deb stable main" |
  sudo tee /etc/apt/sources.list.d/syncshell.list
sudo apt update && sudo apt install syncshell-tui
```

**Fedora**:

```bash
curl -fsSL https://syncshell.github.io/packages/rpm/syncshell.repo |
  sudo tee /etc/yum.repos.d/syncshell.repo
sudo dnf install syncshell-tui
```

**macOS and Linux** with Homebrew, built from source:

```bash
brew install syncshell/tap/syncshell-tui
```

**Windows** with Scoop:

```powershell
scoop bucket add syncshell https://github.com/syncshell/scoop-bucket
scoop install syncshell-tui
```

**Anywhere** with mise or Go 1.26 and newer:

```bash
mise use -g github:syncshell/syncshell-tui
go install github.com/syncshell/syncshell-tui/cmd/syncshell-tui@latest
```

Or take a file from the
[releases](https://github.com/syncshell/syncshell-tui/releases).

The TUI needs a terminal of at least 44 columns by 16 rows. All systems have the
same features, except that resolving conflicts and opening their folder work on
Linux only; see [COMPATIBILITY.md](COMPATIBILITY.md).

## Keybindings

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

## File tree

The **Files** view shows every file with its state: what is on this device, as a
full, partly filled or empty dot, and in green, yellow or red whether that is
the latest version. A directory shows the worst of what is in it, so the way
down leads to the file. The details compare the version on this device with the
latest one, and say who can send it.

The states are as of Syncthing's last scan. If Syncthing runs on another
computer, the tree shows what it knows of the files, and cannot open them.

## Options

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

As of 27 December 2026, checked in the code of each program:
[syncthingtui](https://github.com/Evidlo/syncthingtui) 1.0.3,
[stui](https://github.com/corcoran/stui) 0.16.3 and
[synctui](https://github.com/hertelukas/synctui) at `579b43d`. Something is
wrong or has changed? Please open an issue.

|                              | Syncshell  | syncthingtui | stui    | synctui    |
| ---------------------------- | ---------- | ------------ | ------- | ---------- |
| Language                     | Go         | Go           | Rust    | Rust       |
| Framework                    | Bubble Tea | Bubble Tea   | Ratatui | Ratatui    |
| License                      | MIT        | GPL-3.0      | MIT     | Apache/MIT |
| **Every day**                |            |              |         |            |
| Folders and devices, live    | ✅         | ✅           | 🟡 1    | 🟡 2       |
| Pause, resume and rescan     | ✅         | ✅           | 🟡 1    | ❌         |
| Out of sync files            | ✅         | ❌           | ✅      | ❌         |
| Failed files with the reason | ✅         | ❌           | ❌      | ❌         |
| Mouse                        | ✅         | ❌           | ❌      | ❌         |
| **Files**                    |            |              |         |            |
| Browse and search all files  | ✅         | ❌           | ✅      | ❌         |
| Preview files and images     | ❌         | ❌           | ✅      | ❌         |
| Choose the sort order        | ❌         | ❌           | ✅      | ❌         |
| Restore old versions         | ✅         | ❌           | ✅      | ❌         |
| Resolve sync conflicts       | ✅         | ❌           | ❌      | ❌         |
| **Set up**                   |            |              |         |            |
| Finds Syncthing by itself    | ✅         | ✅           | ❌      | ❌         |
| Add folders and devices      | ✅         | ✅           | ❌      | 🟡 3       |
| All settings of both         | ✅         | 🟡           | 🟡      | 🟡         |
| Syncthing's own settings     | ✅         | ✅           | ❌      | ❌         |
| Encrypted folders            | ✅         | ❌           | ❌      | ❌         |
| Device ID as a QR code       | ✅         | ✅           | ❌      | ✅         |
| **Performance**              |            |              |         |            |
| Start, 3 folders             |            |              |         |            |
| Start, 100 folders           |            |              |         |            |
| Start, 1 million files       |            |              |         |            |
| Memory                       |            |              |         |            |
| CPU while nothing happens    |            |              |         |            |
| CPU of Syncthing meanwhile   |            |              |         |            |
| Requests per minute          |            |              |         |            |
| Program size                 |            |              |         |            |

- 1: folders only, no devices.
- 2: every folder starts as "Up to Date" until something changes.
- 3: folders, and devices that ask to connect.
- **Performance:** a clean measurement of all four follows.

## Safe with your data

- Removing, overriding, reverting and restoring versions ask first, and name
  exactly what will change.
- Saving a form sends only the fields that you changed. It never overwrites what
  somebody else changed in the meantime.
- Restoring a conflict file never replaces an existing file. Keeping one version
  of a conflict asks first and moves the others to the trash of this computer.
- Removing a folder removes it from Syncthing. Your files stay.

[verification/](verification/README.md) describes the rules behind this and how
they are tested, also with real Syncthings.

## Roadmap and prior releases

| Release | Date       | What changed                                       |
| ------- | ---------- | -------------------------------------------------- |
| 0.1.6   | next       | the same keys and headers in all tabs              |
|         |            | answer notifications in their details              |
|         |            | QR code and what the state means in **Folders**    |
|         |            | the panes start half and half, in every tab        |
|         |            | total size and uptime in the header                |
|         |            | list and details side by side down to 60 columns   |
| 0.1.5   | 2026-12-28 | few actions beside a conflict, also with many      |
|         |            | copies; a list asks which one                      |
| 0.1.4   | 2026-12-28 | find sync conflicts in seconds, also with many     |
|         |            | files; they took minutes or never came             |
|         |            | keep one version of a sync conflict, the other one |
|         |            | goes to the trash                                  |
|         |            | versions that are no text open in their program    |
|         |            | enter stays in the TUI, ctrl+enter leaves it       |
|         |            | the logo in two colors                             |
|         |            | rates in the header that do not move the rest      |
|         |            | plain symbols that fit the fonts of older systems  |
|         |            | no garbled screen after a resize during the start  |
| 0.1.3   | 2026-12-27 | tab for the views, a footer in two rows            |
|         |            | panes that can be resized, unfolded details        |
|         |            | open and compare both versions of a conflict       |
|         |            | uptime and live rates, the device ID as a QR code  |
|         |            | much less work for Syncthing with many files       |
| 0.1.2   | 2026-12-27 | a file tree with the state of every file           |
|         |            | say in the corner how syncing stands               |
|         |            | use Nerd Font icons where they are available       |
|         |            | tell the version after go install                  |
| 0.1.1   | 2026-12-27 | install with apt, dnf, Homebrew, Scoop and mise    |
|         |            | use the words of Syncthing's Web UI                |
|         |            | show on every tab what is paused                   |
|         |            | save only changed fields, many bug fixes           |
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
