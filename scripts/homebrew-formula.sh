#!/bin/sh
# Prints the Homebrew formula for a release: homebrew-formula.sh v1.2.3 dist/checksums.txt
set -eu

tag="$1"
checksums="$2"
base="https://github.com/neoighodaro/lid/releases/download/$tag"

sum() {
  hash=$(grep " lid-$tag-$1.tar.gz\$" "$checksums" | cut -d' ' -f1)
  [ -n "$hash" ] || { echo "no checksum for $1 in $checksums" >&2; exit 1; }
  echo "$hash"
}

cat <<FORMULA
class Lid < Formula
  desc "Run coding agents in a sandbox set up for your project"
  homepage "https://github.com/neoighodaro/lid"
  version "${tag#v}"

  on_macos do
    on_arm do
      url "$base/lid-$tag-darwin-arm64.tar.gz"
      sha256 "$(sum darwin-arm64)"
    end
    on_intel do
      url "$base/lid-$tag-darwin-amd64.tar.gz"
      sha256 "$(sum darwin-amd64)"
    end
  end

  on_linux do
    on_arm do
      url "$base/lid-$tag-linux-arm64.tar.gz"
      sha256 "$(sum linux-arm64)"
    end
    on_intel do
      url "$base/lid-$tag-linux-amd64.tar.gz"
      sha256 "$(sum linux-amd64)"
    end
  end

  def install
    bin.install "lid"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/lid --version")
  end
end
FORMULA
