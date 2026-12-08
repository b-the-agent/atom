#!/bin/sh
# Installs the atom CLI. It updates itself from the same server afterwards.
#   curl -fsSL https://atom.raygen.dev/cli/install.sh | sh
set -eu

url="${ATOM_URL:-https://atom.raygen.dev}"
dir="${ATOM_INSTALL_DIR:-$HOME/.local/bin}"

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) echo "atom: unsupported OS $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  arm64 | aarch64) arch=arm64 ;;
  x86_64 | amd64) arch=x64 ;;
  *) echo "atom: unsupported CPU $(uname -m)" >&2; exit 1 ;;
esac

mkdir -p "$dir"
tmp="$(mktemp "$dir/.atom.XXXXXX")"
trap 'rm -f "$tmp"' EXIT
curl -fsSL "$url/cli/atom-$os-$arch.gz" | gunzip >"$tmp"
chmod 755 "$tmp"
mv -f "$tmp" "$dir/atom"
trap - EXIT

echo "Installed $("$dir/atom" --version) to $dir/atom"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "Add $dir to your PATH to run atom." ;;
esac
echo "Run 'atom login' to sign in."
