#!/bin/sh
# Install webrpc-gen from the GitHub release binaries.
#
#   curl -fsSL https://webrpc.io/install.sh | sh
#
# Environment variables:
#   WEBRPC_VERSION      release tag to install, e.g. v0.51.0 (default: latest)
#   WEBRPC_INSTALL_DIR  directory to install into (default: /usr/local/bin if
#                       writable, else ~/.local/bin)
#
# The script downloads the binary for this OS and CPU, checks it against the
# release's checksums.txt, and installs it. It never runs sudo itself.

set -eu

REPO="webrpc/webrpc"
BIN="webrpc-gen"

say() {
	printf '%s\n' "$*" >&2
}

fail() {
	say "error: $*"
	exit 1
}

has() {
	command -v "$1" >/dev/null 2>&1
}

download() {
	# download URL FILE
	if has curl; then
		curl -fsSL --retry 3 -o "$2" "$1"
	elif has wget; then
		wget -q -O "$2" "$1"
	else
		fail "curl or wget is required"
	fi
}

detect_os() {
	case "$(uname -s)" in
	Linux) echo linux ;;
	Darwin) echo darwin ;;
	MINGW* | MSYS* | CYGWIN*)
		fail "on Windows, download webrpc-gen from https://github.com/$REPO/releases"
		;;
	*) fail "unsupported OS: $(uname -s). See https://github.com/$REPO/releases" ;;
	esac
}

detect_arch() {
	arch="$(uname -m)"
	# A shell running under Rosetta reports x86_64 on Apple Silicon.
	if [ "$arch" = "x86_64" ] && [ "$(uname -s)" = "Darwin" ] &&
		[ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = "1" ]; then
		arch="arm64"
	fi
	case "$arch" in
	x86_64 | amd64) echo amd64 ;;
	aarch64 | arm64) echo arm64 ;;
	*) fail "unsupported CPU architecture: $arch. See https://github.com/$REPO/releases" ;;
	esac
}

sha256() {
	if has sha256sum; then
		sha256sum "$1" | awk '{print $1}'
	elif has shasum; then
		shasum -a 256 "$1" | awk '{print $1}'
	else
		fail "sha256sum or shasum is required to verify the download"
	fi
}

pick_install_dir() {
	if [ -n "${WEBRPC_INSTALL_DIR:-}" ]; then
		echo "$WEBRPC_INSTALL_DIR"
	elif [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
		echo /usr/local/bin
	else
		echo "$HOME/.local/bin"
	fi
}

main() {
	os="$(detect_os)"
	arch="$(detect_arch)"
	asset="$BIN.$os-$arch"

	version="${WEBRPC_VERSION:-}"
	if [ -n "$version" ]; then
		case "$version" in v*) ;; *) version="v$version" ;; esac
		base="https://github.com/$REPO/releases/download/$version"
	else
		base="https://github.com/$REPO/releases/latest/download"
	fi

	tmp="$(mktemp -d)"
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' INT TERM

	say "Downloading $asset (${version:-latest})"
	download "$base/$asset" "$tmp/$asset" || fail "could not download $base/$asset"
	download "$base/checksums.txt" "$tmp/checksums.txt" || fail "could not download $base/checksums.txt"

	want="$(awk -v f="$asset" '$2 == f { print $1 }' "$tmp/checksums.txt")"
	[ -n "$want" ] || fail "no checksum for $asset in checksums.txt"
	got="$(sha256 "$tmp/$asset")"
	[ "$want" = "$got" ] || fail "checksum mismatch for $asset: expected $want, got $got"

	dir="$(pick_install_dir)"
	mkdir -p "$dir" 2>/dev/null || fail "cannot create $dir. Set WEBRPC_INSTALL_DIR to a writable directory"
	[ -w "$dir" ] || fail "$dir is not writable. Set WEBRPC_INSTALL_DIR, or run: curl -fsSL https://webrpc.io/install.sh | sudo sh"

	chmod +x "$tmp/$asset"
	mv -f "$tmp/$asset" "$dir/$BIN"

	say "Installed $("$dir/$BIN" -version 2>/dev/null || echo "$BIN") to $dir/$BIN"

	case ":$PATH:" in
	*":$dir:"*) ;;
	*) say "Add $dir to your PATH:  export PATH=\"$dir:\$PATH\"" ;;
	esac
}

main "$@"
