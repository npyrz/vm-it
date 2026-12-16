#!/bin/sh
# Installs vmit on a spare Linux or macOS machine, or updates it.
#
#   curl -fsSL https://raw.githubusercontent.com/npyrz/vm-it/main/scripts/install.sh | sh
#
# Anything after `sh -s --` goes to `vmit install`, for example --lan.
# Set VMIT_VERSION=v0.1.0 to pick a version.
set -eu

main() {
  repo=https://github.com/npyrz/vm-it/releases
  case "$(uname -s)" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) stop "this script is for Linux and macOS. For Windows, see the guide." ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    armv6* | armv7* | armv8l) arch=arm ;;
    i?86) arch=386 ;;
    *) stop "there's no build for $(uname -m) yet" ;;
  esac
  # A 64-bit kernel can run a 32-bit system, as on older Raspberry Pi images.
  if [ "$os" = linux ] && [ "$(getconf LONG_BIT 2>/dev/null || echo 64)" = 32 ]; then
    case "$arch" in arm64) arch=arm ;; amd64) arch=386 ;; esac
  fi

  file=vmit-$os-$arch
  if [ -n "${VMIT_VERSION:-}" ]; then from=$repo/download/$VMIT_VERSION; else from=$repo/latest/download; fi
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  echo "Downloading $file"
  get "$from/$file" "$tmp/vmit"
  get "$from/SHA256SUMS" "$tmp/sums"

  want=$(tr -d '*' <"$tmp/sums" | awk -v f="$file" '$2 == f { print $1 }')
  if command -v sha256sum >/dev/null; then got=$(sha256sum "$tmp/vmit"); else got=$(shasum -a 256 "$tmp/vmit"); fi
  [ -n "$want" ] && [ "${got%% *}" = "$want" ] || stop "the download doesn't match its checksum, so it wasn't installed. Try again."
  chmod +x "$tmp/vmit"

  sudo=sudo
  [ "$(id -u)" = 0 ] && sudo=
  [ -z "$sudo" ] || echo "Setting it up to start at boot needs your password."
  # When this script comes through a pipe, questions need the real keyboard.
  if [ ! -t 0 ] && (: </dev/tty) 2>/dev/null; then
    $sudo "$tmp/vmit" install "$@" </dev/tty
  else
    $sudo "$tmp/vmit" install "$@"
  fi
}

get() {
  if command -v curl >/dev/null; then
    curl -fsSL "$1" -o "$2" || stop "couldn't download $1"
  elif command -v wget >/dev/null; then
    wget -qO "$2" "$1" || stop "couldn't download $1"
  else
    stop "this needs curl or wget"
  fi
}

stop() {
  echo "vmit: $1" >&2
  exit 1
}

main "$@"
