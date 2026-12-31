#!/bin/sh
# Installs reviewtour for this user. No admin rights, nothing outside the install folder.
#   REVIEWTOUR_VERSION  a version like v0.1.0 (default: the latest)
#   REVIEWTOUR_BIN      install folder (default: ~/.local/bin)
set -eu
repo=kunalArneja/reviewtour
bin=${REVIEWTOUR_BIN:-$HOME/.local/bin}
version=${REVIEWTOUR_VERSION:-}

fail() { echo "reviewtour: $1" >&2; exit 1; }

case $(uname -s) in Darwin) os=darwin;; Linux) os=linux;; *) fail "only macOS and Linux have a ready-made download. With Go: go install github.com/kunalarneja/reviewtour/cmd/reviewtour@latest";; esac
case $(uname -m) in arm64|aarch64) arch=arm64;; x86_64|amd64) arch=amd64;; *) fail "no download for $(uname -m)";; esac
file=reviewtour-$os-$arch.tar.gz
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

if [ -n "$version" ]; then url=https://github.com/$repo/releases/download/$version; else url=https://github.com/$repo/releases/latest/download; fi
if curl -fsSL "$url/$file" -o "$tmp/$file" 2>/dev/null && curl -fsSL "$url/checksums.txt" -o "$tmp/checksums.txt" 2>/dev/null; then :
elif command -v gh >/dev/null 2>&1 && gh release download $version -R $repo -p "$file" -p checksums.txt -D "$tmp" --clobber 2>/dev/null; then :
else fail "could not download $file from github.com/$repo"; fi

want=$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null 2>&1; then got=$(sha256sum "$tmp/$file"); else got=$(shasum -a 256 "$tmp/$file"); fi
[ -n "$want" ] && [ "$want" = "${got%% *}" ] || fail "the download is damaged; nothing was installed"

tar -xzf "$tmp/$file" -C "$tmp" reviewtour
mkdir -p "$bin"
mv "$tmp/reviewtour" "$bin/reviewtour"
chmod 755 "$bin/reviewtour"
echo "Installed $("$bin/reviewtour" version) in $bin"
case ":$PATH:" in
  *":$bin:"*) echo "Next: reviewtour doctor";;
  *) echo "Your terminal doesn't look in that folder yet. Run this, then open a new terminal:"
     case ${SHELL:-} in */zsh) rc=.zshrc;; */bash) rc=.bashrc;; *) rc=.profile;; esac
     echo "  echo 'export PATH=\"$bin:\$PATH\"' >> ~/$rc"
     echo "Then: reviewtour doctor";;
esac
