#!/bin/sh
# Install griklabs on macOS or Linux, into ~/.local/bin:
#
#   install.sh             the latest release
#   install.sh <version>   that version, e.g. v0.1.0-rc.1
#
# Nothing runs until the last line, so a cut-off download runs nothing.

die() {
  echo "griklabs install: $*" >&2
  exit 1
}

fetch() {
  curl --proto '=https' --tlsv1.2 -fsSL -o "$2" "$1"
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1"
  else
    shasum -a 256 "$1"
  fi | cut -d ' ' -f 1
}

main() {
  set -eu
  version="${1:-latest}"
  [ -n "${HOME:-}" ] || die "HOME is not set"
  bin="$HOME/.local/bin"

  os="$(uname -s)"
  arch="$(uname -m)"
  case "$os" in
    Darwin)
      os=darwin
      # An Intel shell on Apple silicon (Rosetta) reports x86_64.
      if [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
        arch=arm64
      fi
      ;;
    Linux) os=linux ;;
    *) die "unsupported system: $os (macOS and Linux only)" ;;
  esac
  case "$arch" in
    x86_64 | amd64) arch=amd64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) die "unsupported CPU: $arch (x86-64 and ARM64 only)" ;;
  esac

  # "latest" is never a pre-release on GitHub.
  releases=https://github.com/griklabs/griklabs-cli/releases
  case "$version" in
    latest) url="$releases/latest/download" ;;
    *[!0-9A-Za-z.-]*) die "invalid version: $version" ;;
    v[0-9]*) url="$releases/download/$version" ;;
    *) die "invalid version: $version (expected one like v1.2.3)" ;;
  esac

  tmp="$(mktemp -d)"
  staged=
  trap 'rm -rf "$tmp"; [ -z "$staged" ] || rm -f "$staged"' EXIT
  trap 'exit 1' HUP INT TERM

  archive="griklabs_${os}_${arch}.tar.gz"
  echo "Downloading $archive ($version)"
  fetch "$url/checksums.txt" "$tmp/checksums.txt" ||
    die "cannot download $url/checksums.txt (does that release exist?)"
  fetch "$url/$archive" "$tmp/$archive" || die "cannot download $url/$archive"

  want="$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")"
  got="$(sha256 "$tmp/$archive")"
  [ -n "$want" ] || die "no checksum for $archive; nothing installed"
  [ "$got" = "$want" ] || die "checksum mismatch for $archive; nothing installed"

  tar -xzf "$tmp/$archive" -C "$tmp" griklabs
  installed="$("$tmp/griklabs" version)" ||
    die "the downloaded program does not run here; nothing installed"

  # Copy next to the target, then rename, so an old version is replaced whole.
  mkdir -p "$bin"
  [ ! -d "$bin/griklabs" ] || die "$bin/griklabs is a directory; nothing installed"
  staged="$bin/.griklabs.$$"
  cp "$tmp/griklabs" "$staged"
  chmod 755 "$staged"
  mv -f "$staged" "$bin/griklabs"
  echo "Installed griklabs $installed to $bin/griklabs"

  case ":${PATH:-}:" in
    *":$bin:"*) ;;
    *) echo "$bin is not on your PATH. Add it to run griklabs by name." ;;
  esac
}

# The braces stop a cut inside this line from running main without its arguments.
{ main "$@"; }
