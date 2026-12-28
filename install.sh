#!/bin/sh
# Installs the latest lid release: curl -fsSL https://raw.githubusercontent.com/neoighodaro/lid/main/install.sh | sh
# LID_INSTALL_DIR picks where it goes (default ~/.local/bin); LID_VERSION pins a tag.
set -eu

repo="neoighodaro/lid"
dir="${LID_INSTALL_DIR:-$HOME/.local/bin}"

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *)
    echo "lid: no release for $(uname -s)" >&2
    echo "on Windows, run this in PowerShell instead: irm https://raw.githubusercontent.com/neoighodaro/lid/main/install.ps1 | iex" >&2
    exit 1
    ;;
esac
case "$(uname -m)" in
  arm64 | aarch64) arch=arm64 ;;
  x86_64 | amd64) arch=amd64 ;;
  *) echo "lid: no release for $(uname -m)" >&2; exit 1 ;;
esac

version="${LID_VERSION:-}"
if [ -z "$version" ]; then
  version=$(curl -fsSL "https://api.github.com/repos/$repo/releases/latest" |
    sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)
fi
[ -n "$version" ] || { echo "lid: cannot find the latest release" >&2; exit 1; }

asset="lid-$version-$os-$arch.tar.gz"
base="https://github.com/$repo/releases/download/$version"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

echo "downloading lid $version for $os/$arch"
curl -fsSL -o "$tmp/$asset" "$base/$asset"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"

want=$(grep " $asset\$" "$tmp/checksums.txt" | cut -d' ' -f1)
if command -v sha256sum >/dev/null 2>&1; then
  got=$(sha256sum "$tmp/$asset" | cut -d' ' -f1)
else
  got=$(shasum -a 256 "$tmp/$asset" | cut -d' ' -f1)
fi
[ -n "$want" ] && [ "$want" = "$got" ] || { echo "lid: checksum mismatch for $asset" >&2; exit 1; }

tar -xzf "$tmp/$asset" -C "$tmp" lid
mkdir -p "$dir"
mv -f "$tmp/lid" "$dir/lid"
chmod +x "$dir/lid"
echo "installed $("$dir/lid" --version) to $dir/lid"

case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "add $dir to your PATH, e.g. echo 'export PATH=\"$dir:\$PATH\"' >> ~/.zshrc" ;;
esac
