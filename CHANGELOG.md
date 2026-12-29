# Changelog

Notable changes to Syncshell TUI are documented here.

## 0.1.6 - 2026-12-29

- the same keys and headers in all tabs
- answer notifications in their details
- QR code and what the state means in **Folders**
- the panes start half and half, in every tab
- total size and uptime in the header
- list and details side by side down to 60 columns, one above the other in
  narrow windows
- conflicts show the paths of both versions and the same actions for every file;
  the comparison is gone, as it only worked for small texts
- a folder that waits for a device that is off no longer says "Failed Items"
- a device that is not connected says why
- optional settings file, `syncshell-tui -default-config` prints one
- `-read-only` to look without changing anything
- the theme and icons chosen with `Ctrl-P` stay for the next start
- windows show their keys only in the footer, no longer twice
- **About** shows the version of Syncshell TUI
- no crash on a paste into a form that still loads
- the logs of Syncthing 1.x open, too
- apt finds the TUI on 32-bit ARM

## 0.1.5 - 2026-12-28

- few actions beside a conflict, also with many copies; a list asks which one

## 0.1.4 - 2026-12-28

- find sync conflicts in seconds, also with many files; they took minutes or
  never came
- keep one version of a sync conflict, the other one goes to the trash
- versions that are not text open in their program
- `Enter` stays in the TUI, `Ctrl-Enter` leaves it
- logo in two colors
- rates in the header that do not move the rest
- plain symbols that fit the fonts of older systems
- no garbled screen after a resize during startup

## 0.1.3 - 2026-12-27

- `Tab` for the views, footer in two rows
- panes that can be resized, unfolded details
- open and compare both versions of a conflict
- uptime and live rates, device ID as a QR code
- much less work for Syncthing with many files

## 0.1.2 - 2026-12-27

- file tree with the state of every file
- show in the corner how syncing stands
- use Nerd Font icons where available
- report the version after `go install`

## 0.1.1 - 2026-12-27

- install with apt, dnf, Homebrew, Scoop and mise
- use the words of Syncthing's Web UI
- show on every tab what is paused
- save only changed fields, many bug fixes

## 0.1.0 - 2026-11-25

- first release
