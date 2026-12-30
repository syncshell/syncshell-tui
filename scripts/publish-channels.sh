#!/usr/bin/env bash
# publish-channels.sh VERSION [PROGRAM]: puts the release in dist/ on the package
# channels. For syncshell-gui it needs the files of that release for Windows and
# macOS, with SHA256SUMS and THIRD-PARTY-LICENSES.txt, beside its .deb and .rpm.
# Each channel needs its own key in the environment; without it, the channel is
# skipped. A channel that fails does not stop the others.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
version=${1:?usage: publish-channels.sh VERSION [PROGRAM]} program=${2:-syncshell-tui}
dist=$PWD/dist
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
failed=0

# channel NAME KEY REPOSITORY BRANCH FILL: clones the repository, lets FILL change
# it and pushes one commit. Call it alone: in "channel ... || ..." Bash would
# ignore set -e inside, and with it every failed step.
channel() {
  local name=$1 key=$2 repository=$3 branch=$4 fill=$5 clone=$work/$1
  [ -n "$key" ] || { echo "$name: skipped, no key"; return; }
  (
    set -e
    printf '%s\n' "$key" > "$work/$name.key"; chmod 600 "$work/$name.key"
    export GIT_SSH_COMMAND="ssh -i $work/$name.key -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -F /dev/null"
    git clone -q "$repository" "$clone"
    cd "$clone"
    git config user.name IlyaZar
    git config user.email 36898027+ilyaZar@users.noreply.github.com
    "$fill"
    git add -A
    if git diff --cached --quiet; then echo "$name: $program is already at $version"; exit 0; fi
    git commit -q -m "$program $version"
    git push -q origin "HEAD:$branch"
    echo "$name: $program $version"
  )
  local status=$?
  [ $status = 0 ] || { echo "$name: FAILED"; failed=1; }
}

homebrew() {
  mkdir -p Formula
  local source=syncshell-tui_$version.tar.gz sum
  sum=$(awk -v file="$source" '$2 == file { print $1 }' "$dist/checksums.txt")
  [ -n "$sum" ]
  cat > Formula/syncshell-tui.rb <<RUBY
class SyncshellTui < Formula
  desc "Keyboard-first terminal interface for Syncthing"
  homepage "https://github.com/syncshell/syncshell-tui"
  url "https://github.com/syncshell/syncshell-tui/releases/download/v$version/$source"
  sha256 "$sum"
  license "MIT"

  depends_on "go" => :build

  def install
    ENV["CGO_ENABLED"] = "0"
    system "go", "build", *std_go_args(ldflags: "-s -w -X main.version=#{version}"), "./cmd/syncshell-tui"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/syncshell-tui -version")
  end
end
RUBY
}

scoop() { mkdir -p bucket; cp "$dist/scoop/syncshell-tui.json" bucket/; }

aur() { cp "$dist/aur/$1.pkgbuild" PKGBUILD; cp "$dist/aur/$1.srcinfo" .SRCINFO; }
aur_source() { aur syncshell-tui; }
aur_binary() { aur syncshell-tui-bin; }

# sum FILE: from the checksums of the desktop app, which must name it.
sum() { awk -v file="$1" '$2 == file { print $1; found = 1 } END { exit !found }' "$dist/SHA256SUMS"; }

homebrew_gui() {
  mkdir -p Formula
  local from=https://github.com/syncshell/syncshell-gui/releases/download/v$version arm intel licenses
  arm=$(sum syncshell-gui-macos-arm64)
  intel=$(sum syncshell-gui-macos-x86_64)
  licenses=$(sha256sum < "$dist/THIRD-PARTY-LICENSES.txt" | cut -d' ' -f1)
  # No cask: Homebrew marks those as downloaded, and macOS stops them unsigned.
  cat > Formula/syncshell-gui.rb <<RUBY
class SyncshellGui < Formula
  desc "Small desktop app for Syncthing"
  homepage "https://github.com/syncshell/syncshell-gui"
  version "$version"
  license "MIT"

  depends_on :macos

  on_arm do
    url "$from/syncshell-gui-macos-arm64"
    sha256 "$arm"
  end
  on_intel do
    url "$from/syncshell-gui-macos-x86_64"
    sha256 "$intel"
  end

  resource "licenses" do
    url "$from/THIRD-PARTY-LICENSES.txt"
    sha256 "$licenses"
  end

  def install
    bin.install Dir["syncshell-gui-macos-*"].first => "syncshell-gui"
    doc.install resource("licenses")
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/syncshell-gui -version")
  end
end
RUBY
}

scoop_gui() {
  mkdir -p bucket
  local from=https://github.com/syncshell/syncshell-gui/releases/download/v$version exe licenses
  exe=$(sum syncshell-gui-windows-x86_64.exe)
  licenses=$(sha256sum < "$dist/THIRD-PARTY-LICENSES.txt" | cut -d' ' -f1)
  cat > bucket/syncshell-gui.json <<JSON
{
    "version": "$version",
    "description": "Small desktop app for Syncthing",
    "homepage": "https://github.com/syncshell/syncshell-gui",
    "license": "MIT",
    "architecture": {
        "64bit": {
            "url": [
                "$from/syncshell-gui-windows-x86_64.exe#/syncshell-gui.exe",
                "$from/THIRD-PARTY-LICENSES.txt"
            ],
            "hash": [
                "$exe",
                "$licenses"
            ]
        }
    },
    "bin": "syncshell-gui.exe",
    "shortcuts": [
        [
            "syncshell-gui.exe",
            "Syncshell"
        ]
    ]
}
JSON
}

if [ "$program" = syncshell-gui ]; then
  channel homebrew "${HOMEBREW_KEY:-}" "${HOMEBREW_REPOSITORY:-git@github.com:syncshell/homebrew-tap.git}" main homebrew_gui
  channel scoop "${SCOOP_KEY:-}" "${SCOOP_REPOSITORY:-git@github.com:syncshell/scoop-bucket.git}" main scoop_gui
  scripts/publish-linux.sh "$version" "$program" || failed=1
  exit $failed
fi
channel homebrew "${HOMEBREW_KEY:-}" "${HOMEBREW_REPOSITORY:-git@github.com:syncshell/homebrew-tap.git}" main homebrew
channel scoop "${SCOOP_KEY:-}" "${SCOOP_REPOSITORY:-git@github.com:syncshell/scoop-bucket.git}" main scoop
channel aur "${AUR_KEY:-}" "${AUR_REPOSITORY:-ssh://aur@aur.archlinux.org}/syncshell-tui.git" master aur_source
channel aur-bin "${AUR_KEY:-}" "${AUR_REPOSITORY:-ssh://aur@aur.archlinux.org}/syncshell-tui-bin.git" master aur_binary
scripts/publish-linux.sh "$version" || failed=1
exit $failed
