#!/bin/sh
# Check what GoReleaser left in dist/: the six archives, their checksums, and
# the version printed by the binary for this machine.
#
#   scripts/check-dist.sh [expected-tag]
set -eu
cd "$(dirname "$0")/../dist"

die() { echo "check-dist: $*" >&2; exit 1; }

want="v$(jq -er .version metadata.json)"
[ -z "${1:-}" ] || [ "$want" = "$1" ] || die "built $want, expected $1"

for f in darwin_amd64.tar.gz darwin_arm64.tar.gz linux_amd64.tar.gz linux_arm64.tar.gz \
  windows_amd64.zip windows_arm64.zip; do
  [ -f "griklabs_$f" ] || die "missing griklabs_$f"
  grep -q "  griklabs_$f\$" checksums.txt || die "no checksum for griklabs_$f"
done
[ "$(wc -l <checksums.txt)" -eq 6 ] || die "checksums.txt does not have exactly 6 entries"
shasum -a 256 -c checksums.txt

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
tar -xzf "griklabs_$(go env GOHOSTOS)_$(go env GOHOSTARCH).tar.gz" -C "$tmp"
got="$("$tmp/griklabs" version)"
[ "$got" = "$want" ] || die "binary prints $got, expected $want"
echo "check-dist: ok ($want)"
