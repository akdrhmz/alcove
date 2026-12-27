#!/usr/bin/env bash
# Offline test of the real installer function; no sudo, network or host writes.
set -euo pipefail
cd "$(dirname "$0")/.."
source <(awk '/^download_release_binary\(\) \{$/{on=1} /^extract_zip_supported\(\)/{on=0} on' install.sh)
TMP_DIR=$(mktemp -d)
trap 'rm -rf "$TMP_DIR"' EXIT
TMP_BIN="$TMP_DIR/alcove"
REPO=fixture/alcove
RELEASE_TAG=$(sed -n 's/^RELEASE_TAG="\(v[0-9.]*\)"$/\1/p' install.sh)
[[ "$RELEASE_TAG" == "$(sed -n 's/^const Version = "\([0-9.]*\)"$/v\1/p' internal/config/config.go)" ]]
unset ALCOVE_EXPECTED_SHA256
printf '#!/bin/bash\nprintf "alcove %%s\\n" "%s"\n' "${RELEASE_TAG#v}" > "$TMP_DIR/fixture"
file_sha256() { sha256sum "$1" | awk '{print $1}'; }
hash=$(file_sha256 "$TMP_DIR/fixture")
log() { :; }
ok() { :; }
warn() { printf '%s\n' "$*" >&2; }
curl() {
  case "$*" in
    *"api.github.com/repos/${REPO}/releases/tags/${RELEASE_TAG}"*) printf '%s\n' "$metadata" ;;
    *example.invalid/checksums.txt*) printf '%s\n' "$sums" > "${@: -1}" ;;
    *"example.invalid/alcove-linux-$asset"*) cp "$TMP_DIR/fixture" "${@: -1}" ;;
    *) return 1 ;;
  esac
}
for asset in amd64 arm64 armv7; do
  ARCH=$asset
  if [[ $asset == armv7 ]]; then ARCH=arm; fi
  metadata='{"tag_name":"'"$RELEASE_TAG"'","assets":[{"name":"alcove-linux-arm64","browser_download_url":"https://example.invalid/alcove-linux-arm64"},{"name":"alcove-linux-amd64","browser_download_url":"https://example.invalid/alcove-linux-amd64"},{"name":"alcove-linux-armv7","browser_download_url":"https://example.invalid/alcove-linux-armv7"},{"name":"checksums.txt","browser_download_url":"https://example.invalid/checksums.txt"}]}'
  sums=$(printf '%064d  other-asset\n%s  alcove-linux-%s' 0 "$hash" "$asset")
  download_release_binary
  cmp "$TMP_BIN" "$TMP_DIR/fixture"
  [[ -x $TMP_BIN ]]
  rm "$TMP_BIN"
done

assert_rejected() {
  if download_release_binary 2>"$TMP_DIR/rejected" || [[ -e $TMP_BIN ]]; then
    printf 'Unexpected acceptance: %s\n' "$1" >&2; exit 1
  fi
  printf 'Rejected: %s\n' "$1"
}
sums=$(printf '%064d  alcove-linux-%s' 0 "$asset")
assert_rejected 'checksum mismatch'
sums="$hash  other-asset"
assert_rejected 'matching hash belongs to a different asset'
good_metadata=$metadata
sums="$hash  alcove-linux-$asset"
metadata=${metadata/"$RELEASE_TAG"/v9.9.9}
assert_rejected 'metadata tag mismatch'
metadata=$good_metadata
printf '#!/bin/bash\nprintf "alcove 9.9.9\\n"\n' > "$TMP_DIR/fixture"
sums="$(file_sha256 "$TMP_DIR/fixture")  alcove-linux-$asset"
assert_rejected 'hashed binary version mismatch'
metadata='{"tag_name":"'"$RELEASE_TAG"'","assets":[]}'
assert_rejected 'missing binary'
metadata='{'
assert_rejected 'malformed release JSON'
printf 'Installer offline release regression tests passed (amd64, arm64, armv7).\n'
