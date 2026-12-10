#!/bin/sh
# Install ytplay:
#   curl -fsSL https://raw.githubusercontent.com/nguyenleson-cydas/ytplay/main/install.sh | sh
# Puts the latest release in ~/.local/bin and, with Homebrew, installs mpv and yt-dlp.
set -eu

bindir="$HOME/.local/bin"

os=$(uname -s)
case "$os" in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) echo "ytplay: $os is not supported, only macOS and Linux" >&2; exit 1 ;;
esac
arch=$(uname -m)
case "$arch" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) echo "ytplay: $arch is not supported, only amd64 and arm64" >&2; exit 1 ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/ytplay.tar.gz" "https://github.com/nguyenleson-cydas/ytplay/releases/latest/download/ytplay_${os}_${arch}.tar.gz"
tar -xzf "$tmp/ytplay.tar.gz" -C "$tmp"
mkdir -p "$bindir"
mv "$tmp/ytplay" "$bindir/ytplay"
chmod 755 "$bindir/ytplay"
echo "Installed ytplay in $bindir"

missing=""
for dep in mpv yt-dlp; do
	command -v "$dep" >/dev/null 2>&1 || missing="$missing $dep"
done
if [ -n "$missing" ]; then
	if command -v brew >/dev/null 2>&1; then
		echo "Installing$missing with Homebrew"
		brew install $missing
	else
		echo "ytplay also needs$missing: install them with your package manager." >&2
	fi
fi

case ":$PATH:" in
*":$bindir:"*) echo "Run: ytplay" ;;
*) echo "Add $bindir to your PATH, then run: ytplay" ;;
esac
