#!/usr/bin/env bash
# winget.sh VERSION DIRECTORY: writes the manifests of a release for winget,
# as microsoft/winget-pkgs wants them.
set -euo pipefail
version=${1:?usage: winget.sh VERSION DIRECTORY}
directory=${2:?usage: winget.sh VERSION DIRECTORY}
id=Syncshell.SyncshellTUI schema=1.28.0
repository=https://github.com/syncshell/syncshell-tui
release=$repository/releases/download/v$version
mkdir -p "$directory"
checksums=$(curl -fsSL "$release/checksums.txt")

# manifest KIND FILE: adds what all three have in common.
manifest() {
  cat > "$directory/$2" <<YAML
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.$1.$schema.schema.json

PackageIdentifier: $id
PackageVersion: $version
$(cat)
ManifestType: $1
ManifestVersion: $schema
YAML
}

installer() {
  local file=syncshell-tui_${version}_windows_$2.zip sum
  sum=$(awk -v file="$file" '$2 == file { print toupper($1) }' <<< "$checksums")
  [ -n "$sum" ] || { echo "no checksum for $file" >&2; return 1; }
  printf -- '- Architecture: %s\n  InstallerUrl: %s\n  InstallerSha256: %s\n' "$1" "$release/$file" "$sum"
}
installers=$(installer x64 amd64; installer arm64 arm64)

manifest version "$id.yaml" <<< "DefaultLocale: en-US"
manifest installer "$id.installer.yaml" <<YAML
InstallerType: zip
NestedInstallerType: portable
NestedInstallerFiles:
- RelativeFilePath: syncshell-tui.exe
  PortableCommandAlias: syncshell-tui
Installers:
$installers
YAML
manifest defaultLocale "$id.locale.en-US.yaml" <<YAML
PackageLocale: en-US
Publisher: Syncshell
PublisherUrl: https://github.com/syncshell
PublisherSupportUrl: $repository/issues
PackageName: Syncshell TUI
PackageUrl: $repository
License: MIT
LicenseUrl: $repository/blob/v$version/LICENSE
ShortDescription: Keyboard-first terminal interface for Syncthing
Moniker: syncshell-tui
Tags:
- file-sync
- syncthing
- terminal
- tui
ReleaseNotesUrl: $repository/releases/tag/v$version
YAML
