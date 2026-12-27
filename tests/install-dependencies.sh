#!/usr/bin/env bash
# Offline coverage of the actual installer function; no privileged commands.
set -euo pipefail
cd "$(dirname "$0")/.."
source <(awk '/^install_restic\(\) \{$/{on=1} on{print} on && /^\}$/{exit}' install.sh)
help=$(bash install.sh --no-restic --help)
[[ "$help" == *--no-restic* ]]

log() { :; }
ok() { :; }
warn() { warning=$*; }
detect_pkg_manager() { printf '%s\n' "$manager"; }
command() { [[ $* == '-v restic' && $present == 1 ]]; }
mock_sudo() {
  calls+="$*;"
  if [[ ${*: -1} == restic ]]; then
    [[ $install_fails == 0 ]] || return 1
    present=1
  fi
}
SUDO=mock_sudo

reset_case() {
  manager=$1
  USER_MODE=0 present=0 install_fails=0 calls= warning=
}

assert_install() {
  reset_case "$1"
  install_restic
  [[ $calls == "$2" && $present == 1 && -z $warning ]]
}
assert_install apt 'apt-get update -qq;apt-get install -y restic;'
assert_install dnf 'dnf install -y restic;'
assert_install pacman 'pacman -S --noconfirm --needed restic;'
assert_install zypper 'zypper --non-interactive install restic;'
assert_install apk 'apk add --no-cache restic;'

reset_case apt
present=1
install_restic
[[ -z $calls && -z $warning ]]

reset_case apt
USER_MODE=1
install_restic
[[ -z $calls && $present == 0 ]]

reset_case apt
install_fails=1
install_restic
[[ $present == 0 && $warning == *ALCOVE_RESTIC_BIN* ]]

reset_case ''
install_restic
[[ -z $calls && $warning == *ALCOVE_RESTIC_BIN* ]]

if bash install.sh --port 08080 --help >/dev/null 2>&1; then
  printf 'Expected --port 08080 to be rejected\n' >&2
  exit 1
fi
diff -u scripts/alcove-disk-helper <(awk "/<<'HELPER'/{on=1;next} /^HELPER\$/{on=0} on" install.sh)
printf '%s\n' 'Installer offline dependency tests passed.'
