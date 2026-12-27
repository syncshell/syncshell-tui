#!/usr/bin/env bash
# publish-channels.sh VERSION: puts the release in dist/ on the package channels.
# Each channel needs its own key in the environment; without it, the channel is
# skipped. A channel that fails does not stop the others.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
version=${1:?usage: publish-channels.sh VERSION}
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
    if git diff --cached --quiet; then echo "$name: already at $version"; exit 0; fi
    git commit -q -m "syncshell-tui $version"
    git push -q origin "HEAD:$branch"
    echo "$name: $version"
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

channel homebrew "${HOMEBREW_KEY:-}" "${HOMEBREW_REPOSITORY:-git@github.com:syncshell/homebrew-tap.git}" main homebrew
channel scoop "${SCOOP_KEY:-}" "${SCOOP_REPOSITORY:-git@github.com:syncshell/scoop-bucket.git}" main scoop
channel aur "${AUR_KEY:-}" "${AUR_REPOSITORY:-ssh://aur@aur.archlinux.org}/syncshell-tui.git" master aur_source
channel aur-bin "${AUR_KEY:-}" "${AUR_REPOSITORY:-ssh://aur@aur.archlinux.org}/syncshell-tui-bin.git" master aur_binary
scripts/publish-linux.sh "$version" || failed=1
exit $failed
