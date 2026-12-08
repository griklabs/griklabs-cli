#!/bin/sh
# Test install.sh against the files GoReleaser left in dist/. No network: a fake
# curl serves dist/, and a fake uname picks the platform.
#
#   goreleaser release --snapshot --clean && scripts/test-install.sh
# The fakes expand their own variables, and platforms are set in subshells:
# shellcheck disable=SC2016,SC2030,SC2031
set -eu
root="$(cd "$(dirname "$0")/.." && pwd)"
want="v$(jq -er .version "$root/dist/metadata.json")"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

fail() {
  echo "test-install: FAIL: $*" >&2
  cat "$tmp/out" >&2
  exit 1
}

mkdir "$tmp/fakes"
cat >"$tmp/fakes/curl" <<'FAKE'
#!/bin/sh
out=
while [ $# -gt 1 ]; do
  [ "$1" != -o ] || out="$2"
  shift
done
echo "$1" >>"$FAKE_DIR/urls"
cp "$FAKE_DIR/files/${1##*/}" "$out"
FAKE
cat >"$tmp/fakes/uname" <<'FAKE'
#!/bin/sh
echo "uname" >>"$FAKE_DIR/urls"
case "$1" in
  -s) echo "${FAKE_OS:-$("$REAL_UNAME" -s)}" ;;
  -m) echo "${FAKE_ARCH:-$("$REAL_UNAME" -m)}" ;;
esac
FAKE
# Keeps a fake Intel Mac Intel, whatever machine runs the test.
printf '#!/bin/sh\necho "${FAKE_ROSETTA:-0}"\n' >"$tmp/fakes/sysctl"
chmod +x "$tmp/fakes/"*
FAKE_DIR="$tmp"
REAL_UNAME="$(command -v uname)"
export FAKE_DIR REAL_UNAME
path="$tmp/fakes:$PATH"
bin="$tmp/home/.local/bin"

reset() {
  rm -rf "${tmp:?}/home" "$tmp/files" "$tmp/urls"
  mkdir "$tmp/home" "$tmp/files"
  cp "$root"/dist/*.tar.gz "$root/dist/checksums.txt" "$tmp/files/"
  : >"$tmp/urls"
  : >"$tmp/out"
}
# Piped, as users run it.
install() { HOME="$tmp/home" PATH="$path" sh -s -- "$@" <"$root/install.sh" >"$tmp/out" 2>&1; }
says() { grep -qF -- "$1" "$tmp/out" || fail "no '$1' in the output"; }
asked() { grep -q "$1" "$tmp/urls" || fail "did not download $1"; }
nothing() { [ -z "$(ls -A "$tmp/home")" ] || fail "$1: something was installed"; }

reset
install || fail "latest"
[ "$("$bin/griklabs" version)" = "$want" ] || fail "wrong version installed"
[ "$(ls -A "$bin")" = griklabs ] || fail "files left behind in $bin"
asked '/releases/latest/download/checksums.txt$'
says "not on your PATH"
echo "ok: success, latest release"

install v0.1.0-rc.1 || fail "reinstall by name"
asked '/releases/download/v0.1.0-rc.1/griklabs_'
PATH="$bin:$path" HOME="$tmp/home" sh "$root/install.sh" >"$tmp/out" 2>&1 || fail "on PATH"
! grep -q "not on your PATH" "$tmp/out" || fail "PATH note shown needlessly"
echo "ok: success, named version over an existing one"

reset
for f in "$tmp"/files/*.tar.gz; do echo tampered >>"$f"; done
! install || fail "tampered archive accepted"
says "checksum mismatch"
nothing "tampered archive"
# An installed version survives a bad download.
mkdir -p "$bin"
echo old >"$bin/griklabs"
! install || fail "tampered archive accepted over an existing version"
[ "$(cat "$bin/griklabs")" = old ] || fail "tampered archive replaced the old version"
echo "ok: tampered archive"

reset
: >"$tmp/files/checksums.txt"
! install || fail "archive without a checksum accepted"
says "no checksum"
nothing "missing checksum"
rm "$tmp/files/checksums.txt"
! install v9.9.9 || fail "missing release accepted"
says "does that release exist"
nothing "missing release"
echo "ok: missing checksum, missing release"

for v in 1.2.3 ../evil 'v1/../x' --help; do
  reset
  ! install "$v" || fail "version $v accepted"
  says "invalid version"
  nothing "version $v"
done
echo "ok: invalid versions"

reset
! (export FAKE_OS=FreeBSD; install) || fail "FreeBSD accepted"
says "unsupported system: FreeBSD"
! (export FAKE_ARCH=riscv64; install) || fail "riscv64 accepted"
says "unsupported CPU: riscv64"
nothing "unsupported platform"
echo "ok: unsupported platform"

# Which archive each platform gets. Most do not run here, so the exit code is moot.
while read -r os arch rosetta file; do
  reset
  (export FAKE_OS="$os" FAKE_ARCH="$arch" FAKE_ROSETTA="$rosetta"; install) || true
  asked "/griklabs_$file.tar.gz\$"
done <<'PLATFORMS'
Darwin arm64 0 darwin_arm64
Darwin x86_64 0 darwin_amd64
Darwin x86_64 1 darwin_arm64
Linux x86_64 0 linux_amd64
Linux aarch64 0 linux_arm64
PLATFORMS
echo "ok: platform detection"

# Cut at every byte. Dropping only the final newline leaves a whole script.
reset
size=$(($(wc -c <"$root/install.sh")))
n=0
while [ "$n" -lt $((size - 1)) ]; do
  head -c "$n" "$root/install.sh" | HOME="$tmp/home" PATH="$path" sh >"$tmp/out" 2>&1 || true
  [ ! -s "$tmp/urls" ] || fail "cut at byte $n, the script ran"
  n=$((n + 1))
done
nothing "truncated script"
echo "ok: truncated script"
