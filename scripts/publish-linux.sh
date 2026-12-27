#!/usr/bin/env bash
# publish-linux.sh VERSION: puts the .deb and .rpm files of dist/ into the signed
# apt and dnf repository on GitHub Pages. Needs PACKAGES_KEY to push and
# GPG_KEY_PATH to sign, and apt-ftparchive and createrepo_c.
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?usage: publish-linux.sh VERSION}
[ -n "${PACKAGES_KEY:-}" ] && [ -n "${GPG_KEY_PATH:-}" ] || { echo "apt, dnf: skipped, no key"; exit 0; }
dist=$PWD/dist
url=https://syncshell.github.io/packages
work=$(mktemp -d); trap 'gpgconf --homedir "$work/gpg" --kill all; rm -rf "$work"' EXIT
printf '%s\n' "$PACKAGES_KEY" > "$work/key"; chmod 600 "$work/key"
export GIT_SSH_COMMAND="ssh -i $work/key -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -F /dev/null"
export GNUPGHOME=$work/gpg; mkdir -m 700 "$GNUPGHOME"
gpg --batch --quiet --import "$GPG_KEY_PATH"

git clone -q "${PACKAGES_REPOSITORY:-git@github.com:syncshell/packages.git}" "$work/site"
cd "$work/site"
mkdir -p deb/pool rpm
cp "$dist"/*.deb deb/pool/
cp "$dist"/*.rpm rpm/
# The last three versions stay, so that a mirror or a downgrade still works.
for old in $(find deb/pool -name '*.deb' -printf '%f\n' | sed -E 's/^[^_]*_([^_]*)_.*/\1/' | sort -Vu | head -n -3); do
  rm -f deb/pool/syncshell-tui_"$old"_*.deb rpm/syncshell-tui_"$old"_*.rpm
done

cd deb
for arch in amd64 arm64 armhf; do
  mkdir -p "dists/stable/main/binary-$arch"
  apt-ftparchive --arch "$arch" packages pool > "dists/stable/main/binary-$arch/Packages"
  gzip -9nkf "dists/stable/main/binary-$arch/Packages"
done
rm -f dists/stable/{Release,InRelease,Release.gpg}
apt-ftparchive -o APT::FTPArchive::Release::Origin=Syncshell -o APT::FTPArchive::Release::Label=Syncshell \
  -o APT::FTPArchive::Release::Suite=stable -o APT::FTPArchive::Release::Codename=stable \
  -o APT::FTPArchive::Release::Components=main -o APT::FTPArchive::Release::Architectures="amd64 arm64 armhf" \
  release dists/stable > "$work/Release"
mv "$work/Release" dists/stable/Release
gpg --batch --yes --clearsign -o dists/stable/InRelease dists/stable/Release
gpg --batch --yes --armor --detach-sign -o dists/stable/Release.gpg dists/stable/Release
cd ../rpm
createrepo_c -q .
gpg --batch --yes --armor --detach-sign repodata/repomd.xml
cat > syncshell.repo <<REPO
[syncshell]
name=Syncshell
baseurl=$url/rpm
enabled=1
gpgcheck=1
repo_gpgcheck=1
gpgkey=$url/syncshell.asc
REPO
cd ..
gpg --batch --armor --export > syncshell.asc
touch .nojekyll

# One commit only: old packages would stay in the history for ever.
git checkout -q --orphan next
git add -A
git -c user.name=IlyaZar -c user.email=36898027+ilyaZar@users.noreply.github.com commit -q -m "syncshell-tui $version"
git push -q --force origin next:main
echo "apt, dnf: $version"
