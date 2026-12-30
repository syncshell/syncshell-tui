#!/usr/bin/env bash
# publish-linux.sh VERSION [PROGRAM]: puts the .deb and .rpm files of dist/ into
# the signed apt and dnf repository of all Syncshell programs on GitHub Pages.
# Needs PACKAGES_KEY to push and GPG_KEY_PATH to sign, and apt-ftparchive,
# createrepo_c, rpm and rpmsign.
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?usage: publish-linux.sh VERSION [PROGRAM]} program=${2:-syncshell-tui}
[ -n "${PACKAGES_KEY:-}" ] && [ -n "${GPG_KEY_PATH:-}" ] || { echo "apt, dnf: skipped, no key"; exit 0; }
dist=$PWD/dist
url=https://syncshell.github.io/packages
work=$(mktemp -d); trap 'gpgconf --homedir "$work/gpg" --kill all; rm -rf "$work"' EXIT
printf '%s\n' "$PACKAGES_KEY" > "$work/key"; chmod 600 "$work/key"
export GIT_SSH_COMMAND="ssh -i $work/key -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -F /dev/null"
export GNUPGHOME=$work/gpg; mkdir -m 700 "$GNUPGHOME"
gpg --batch --quiet --import "$GPG_KEY_PATH"
signer=$(gpg --batch --list-secret-keys --with-colons | awk -F: '$1 == "fpr" { print $10; exit }')
gpg --batch --armor --export > "$work/public.asc"
rpmkeys --dbpath "$work/rpm" --import "$work/public.asc"

git clone -q "${PACKAGES_REPOSITORY:-git@github.com:syncshell/packages.git}" "$work/site"
cd "$work/site"
mkdir -p deb/pool rpm
before=$(git rev-parse HEAD)
shopt -s nullglob
files=("$dist/${program}_${version}"_*.deb "$dist/${program}_${version}"_*.rpm)
[ ${#files[@]} -gt 0 ] || { echo "apt, dnf: no package of $program $version in dist/" >&2; exit 1; }
for file in "${files[@]}"; do
  case $file in *.deb) cp "$file" deb/pool/; continue ;; esac
  cp "$file" rpm/
  # GoReleaser has signed ours: they stay the files of the release.
  signed='%{RSAHEADER:pgpsig}%{DSAHEADER:pgpsig}'
  copy=rpm/${file##*/}
  [ "$(rpm -qp --nosignature --qf "$signed" "$copy")" != "(none)(none)" ] ||
    rpmsign --define "_gpg_name $signer" --define "__gpg $(command -v gpg)" --addsign "$copy" > /dev/null
  rpmkeys --dbpath "$work/rpm" --checksig "$copy" | grep -q 'signatures OK$' ||
    { echo "dnf: ${file##*/} is not signed with our key" >&2; exit 1; }
done
# apt-ftparchive finds the architecture in the name, and Debian calls it armhf.
for file in deb/pool/*_armv7.deb; do mv "$file" "${file%_armv7.deb}_armhf.deb"; done
# The last three versions of each program stay, so that a mirror or a downgrade
# still works.
for name in $(find deb/pool -name '*.deb' -printf '%f\n' | cut -d_ -f1 | sort -u); do
  for old in $(find deb/pool -name "${name}_*.deb" -printf '%f\n' | cut -d_ -f2 | sort -Vu | head -n -3); do
    rm -f deb/pool/"${name}_${old}"_*.deb rpm/"${name}_${old}"_*.rpm
  done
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
git -c user.name=IlyaZar -c user.email=36898027+ilyaZar@users.noreply.github.com commit -q -m "$program $version"
# Not over what another program has published in the meantime.
git push -q --force-with-lease="main:$before" origin next:main
echo "apt, dnf: $program $version"
