#!/bin/sh
set -eu

RELEASE=${DEPLOYCTL_RELEASE_URL:-https://github.com/deploykitdev/deploykit/releases/latest/download}
DIR=${DEPLOYCTL_DIR:-/usr/local/bin}

fail() {
  echo "deployctl: $*" >&2
  exit 1
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1"
  else
    fail "can't check the download: sha256sum or shasum is needed"
  fi | cut -d ' ' -f 1
}

as_owner() {
  if [ -w "$DIR" ] || { [ ! -e "$DIR" ] && mkdir -p "$DIR" 2>/dev/null; }; then
    "$@"
  elif command -v sudo >/dev/null 2>&1; then
    echo "deployctl: sudo is needed to write to $DIR"
    sudo "$@"
  else
    fail "can't write to $DIR; set DEPLOYCTL_DIR to a folder you can write to"
  fi
}

main() {
  case "$(uname -s)" in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) fail "there's no build for $(uname -s), only macOS and Linux" ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) fail "there's no build for $(uname -m), only x86-64 and ARM64" ;;
  esac
  name=deployctl-$os-$arch

  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL --retry 3 -o "$tmp/SHA256SUMS" "$RELEASE/SHA256SUMS" || fail "couldn't download the checksums"
  curl -fL --retry 3 --progress-bar -o "$tmp/deployctl" "$RELEASE/$name" || fail "couldn't download $name"

  want=$(awk -v name="$name" '$2 == name { print $1 }' "$tmp/SHA256SUMS")
  [ -n "$want" ] || fail "the release has no checksum for $name"
  got=$(sha256 "$tmp/deployctl")
  [ "$got" = "$want" ] || fail "the download doesn't match its checksum, so nothing was installed"

  [ -d "$DIR" ] || as_owner mkdir -p "$DIR"
  as_owner install -m 755 "$tmp/deployctl" "$DIR/deployctl"

  echo "deployctl $("$DIR/deployctl" version) is installed in $DIR"
  case ":$PATH:" in
    *":$DIR:"*) ;;
    *) echo "deployctl: $DIR isn't in your PATH, so add it to run deployctl by name" ;;
  esac
}

main "$@"
