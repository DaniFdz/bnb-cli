#!/bin/sh
set -eu

repo="DaniFdz/bnb-cli"
bin="bnb"
dir="${BNB_INSTALL_DIR:-$HOME/.local/bin}"
token="${GH_TOKEN:-${GITHUB_TOKEN:-}}"

# Works unauthenticated once the repo is public; the token keeps it working
# while the release assets are still private.
fetch() {
  if [ -n "$token" ]; then
    curl -fsSL -H "Authorization: Bearer $token" "$@"
  else
    curl -fsSL "$@"
  fi
}

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  linux|darwin) ;;
  *) echo "unsupported os: $os" >&2; exit 1 ;;
esac

arch=$(uname -m)
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "unsupported arch: $arch" >&2; exit 1 ;;
esac

tag=$(fetch "https://api.github.com/repos/$repo/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
[ -n "$tag" ] || { echo "could not find the latest release of $repo" >&2; exit 1; }
version=${tag#v}
asset="${bin}_${version}_${os}_${arch}.tar.gz"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

base="https://github.com/$repo/releases/download/$tag"
fetch "$base/$asset" -o "$tmp/$asset"
fetch "$base/checksums.txt" -o "$tmp/checksums.txt"

if command -v sha256sum >/dev/null 2>&1; then
  checksum_cmd="sha256sum"
else
  checksum_cmd="shasum -a 256"
fi
(cd "$tmp" && grep " $asset\$" checksums.txt | $checksum_cmd -c - >/dev/null)

tar -xzf "$tmp/$asset" -C "$tmp" "$bin"
mkdir -p "$dir"
install -m 0755 "$tmp/$bin" "$dir/$bin"

echo "installed $bin $version to $dir/$bin"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "add $dir to your PATH" ;;
esac
