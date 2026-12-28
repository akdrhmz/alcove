#!/usr/bin/env bash
set -euo pipefail

REPO="${ALCOVE_REPO:-akdrhmz/alcove}"
RELEASE_TAG="v0.1.67"
PORT="8080"
BUILD_LOCAL=0
USER_MODE=0
SKIP_RCLONE=0
SKIP_TRIVY=0
SKIP_DOCKER=0
SKIP_RESTIC=0
TRIVY_VERSION="${ALCOVE_TRIVY_VERSION:-0.77.0}"

usage() {
  cat <<'EOF'
Alcove Kurulum Betiği (Linux / Raspberry Pi)

Kullanım:
  curl -fsSL https://kadirhamza.com/install.sh | bash
  ./install.sh [seçenekler]

Seçenekler:
  --build       Yerel kaynak dizininden derleyerek kur (go gerektirir)
  --user        Root gerektirmeden systemd --user servisi olarak kur
  --port PORT   Dinleme portu (varsayılan: 8080)
  --no-docker   Docker/Compose otomatik kurulumunu atla
  --no-rclone   rclone otomatik kurulum adımını atla
  --no-trivy    Trivy güvenlik tarayıcısı kurulumunu atla
  --no-restic   Restic paket kurulumunu atla (sistem modu)
  -h, --help    Bu yardım mesajını göster
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --build) BUILD_LOCAL=1; shift ;;
    --user) USER_MODE=1; shift ;;
    --port)
      PORT="${2:-}"
      if [[ -z "$PORT" || ! "$PORT" =~ ^[1-9][0-9]*$ || "$PORT" -lt 1 || "$PORT" -gt 65535 ]]; then
        echo "Hata: Geçersiz port numarası: $PORT" >&2
        exit 1
      fi
      shift 2
      ;;
    --no-docker) SKIP_DOCKER=1; shift ;;
    --no-rclone) SKIP_RCLONE=1; shift ;;
    --no-trivy) SKIP_TRIVY=1; shift ;;
    --no-restic) SKIP_RESTIC=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *)
      echo "Bilinmeyen seçenek: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

log()  { printf '\033[1;34m[Alcove]\033[0m %s\n' "$*"; }
ok()   { printf '\033[1;32m[Tamam]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[Uyarı]\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31m[Hata]\033[0m %s\n' "$*" >&2; exit 1; }

if [[ "$(uname -s)" != "Linux" ]]; then
  die "Bu kurulum betiği yalnızca Linux (ve Raspberry Pi OS) içindir."
fi

if [[ ! "$TRIVY_VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  die "Geçersiz ALCOVE_TRIVY_VERSION değeri: ${TRIVY_VERSION} (beklenen biçim: X.Y.Z)"
fi

RAW_ARCH="$(uname -m)"
case "$RAW_ARCH" in
  x86_64|amd64)
    ARCH="amd64"
    RCLONE_ARCH="amd64"
    ;;
  aarch64|arm64)
    ARCH="arm64"
    RCLONE_ARCH="arm64"
    ;;
  armv7l|armv7|armhf)
    ARCH="arm"
    RCLONE_ARCH="arm-v7"
    ;;
  *)
    die "Desteklenmeyen işlemci mimarisi: $RAW_ARCH"
    ;;
esac

log "Algılanan mimari: linux/${ARCH} (${RAW_ARCH})"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

if [[ "$USER_MODE" -eq 1 ]]; then
  BIN_DIR="${HOME}/.local/bin"
  DATA_DIR="${HOME}/.local/share/alcove"
  FILES_ROOT="${HOME}"
  SERVICE_DIR="${HOME}/.config/systemd/user"
  SERVICE_FILE="${SERVICE_DIR}/alcove.service"
  SUDO=""
else
  BIN_DIR="/usr/local/bin"
  DATA_DIR="/var/lib/alcove"
  # In curl | bash, the caller is unprivileged and individual writes use sudo;
  # in sudo bash, use the original user instead of the privileged shell.
  TARGET_USER="${SUDO_USER:-$(id -un)}"
  if [[ "$TARGET_USER" != "root" ]]; then
    if command -v getent >/dev/null 2>&1; then
      FILES_ROOT="$(getent passwd "$TARGET_USER" | awk -F: 'NR == 1 {print $6}' || true)"
    else
      FILES_ROOT="$(awk -F: -v user="$TARGET_USER" '$1 == user {print $6; exit}' /etc/passwd)"
    fi
    [[ "$FILES_ROOT" == /* && "$FILES_ROOT" != / ]] || die "Kurulum kullanıcısının ev dizini bulunamadı: $TARGET_USER"
  else
    FILES_ROOT="/root"
  fi
  SERVICE_DIR="/etc/systemd/system"
  SERVICE_FILE="${SERVICE_DIR}/alcove.service"
  if [[ "$(id -u)" -eq 0 ]]; then
    SUDO=""
  elif command -v sudo >/dev/null 2>&1; then
    SUDO="sudo"
  else
    die "Sistem kurulumu için root veya sudo gerekiyor. Alternatif olarak --user kullanabilirsiniz."
  fi
fi

ALCOVE_BIN="${BIN_DIR}/alcove"
TMP_BIN="${TMP_DIR}/alcove"

build_from_source() {
  if [[ ! -f "go.mod" || ! -d "cmd/alcove" ]]; then
    die "--build için Alcove kaynak dizini içinde çalıştırmalısınız."
  fi
  if ! command -v go >/dev/null 2>&1; then
    die "--build için Go 1.26.12+ kurulu olmalı."
  fi
  local gover
  gover="$(go env GOVERSION 2>/dev/null || true)"
  local gomaj="${gover#go}"; gomaj="${gomaj%%[!0-9.]*}"
  if [[ -n "$gomaj" ]]; then
    local IFS=.
    local gmaj gmin gpatch
    read -r gmaj gmin gpatch _ <<<"$gomaj"
    gmaj="${gmaj:-0}"; gmin="${gmin:-0}"; gpatch="${gpatch:-0}"
    if [[ ! "$gmaj" =~ ^[0-9]+$ || ! "$gmin" =~ ^[0-9]+$ || ! "$gpatch" =~ ^[0-9]+$ ]] \
      || [[ "$gmaj" -lt 1 ]] \
      || { [[ "$gmaj" -eq 1 ]] && [[ "$gmin" -lt 26 ]]; } \
      || { [[ "$gmaj" -eq 1 ]] && [[ "$gmin" -eq 26 ]] && [[ "$gpatch" -lt 12 ]]; }; then
      die "--build için Go 1.26.12+ gerekli (bulunan: ${gover}). go.mod daha eski araç zinciriyle derlemeyi reddeder."
    fi
  fi
  log "Alcove kaynaktan derleniyor (linux/${ARCH}, ${gover:-go})..."
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_BIN" ./cmd/alcove
}

download_release_binary() {
  if ! command -v curl >/dev/null 2>&1; then
    warn "curl bulunamadı, GitHub Release indirilemiyor."
    return 1
  fi
  local api_url="https://api.github.com/repos/${REPO}/releases/tags/${RELEASE_TAG}"
  log "Sabit sürüm kontrol ediliyor: ${api_url}"
  local json
  if ! json="$(curl -fsSL -H "Accept: application/vnd.github+json" "$api_url" 2>/dev/null)"; then
    warn "GitHub Release bilgisi alınamadı."
    return 1
  fi

  local asset_url="" rec_sums_url="" release_assets
  local arch_pattern="$ARCH"
  [[ "$ARCH" != arm ]] || arch_pattern='armv7|arm-v7|arm'
  local asset_pattern="linux[-_](${arch_pattern})(\.tar\.gz|\.tgz|\.zip)?$"
  if command -v python3 >/dev/null 2>&1; then
    if ! release_assets="$(printf '%s' "$json" | python3 -c '
import json, re, sys
try:
    release = json.load(sys.stdin)
    if release.get("tag_name") != sys.argv[2]:
        sys.exit(1)
    assets = release.get("assets") or []
    urls = [(a["name"], a["browser_download_url"]) for a in assets]
    for pattern in (sys.argv[1], r"^(checksums\.txt|sha256sums\.txt|sha256sums)$"):
        print(next((url for name, url in urls if re.search(pattern, name, re.I) and url.startswith("https://")), ""))
except (ValueError, TypeError, AttributeError, KeyError):
    sys.exit(1)
' "$asset_pattern" "$RELEASE_TAG")"; then
      warn "GitHub Release verisi okunamadı."
      return 1
    fi
    { IFS= read -r asset_url; IFS= read -r rec_sums_url || true; } <<< "$release_assets"
  else
    local urls tag
    tag="$(printf '%s\n' "$json" | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"v[0-9]+\.[0-9]+\.[0-9]+"' | head -n1 | cut -d '"' -f4 || true)"
    [[ "$tag" == "$RELEASE_TAG" ]] || { warn "Release etiketi beklenen sürümle eşleşmedi."; return 1; }
    urls="$(printf '%s\n' "$json" | grep -oE '"browser_download_url"[[:space:]]*:[[:space:]]*"https://[^"]+"' | cut -d '"' -f4 || true)"
    asset_url="$(printf '%s\n' "$urls" | grep -Ei "$asset_pattern" | head -n1 || true)"
    rec_sums_url="$(printf '%s\n' "$urls" | grep -Ei '/(checksums\.txt|sha256sums\.txt|sha256sums)$' | head -n1 || true)"
  fi

  if [[ -z "$asset_url" ]]; then
    warn "linux/${ARCH} için hazır release ikilisi bulunamadı."
    return 1
  fi

  log "İndiriliyor: ${asset_url}"
  local dl_file="${TMP_DIR}/release_asset"
  if ! curl -fSL --progress-bar "$asset_url" -o "$dl_file"; then
    warn "Release dosyası indirilemedi."
    return 1
  fi

  # Verify the downloaded binary/archive before using it. The expected SHA-256
  # comes from ALCOVE_EXPECTED_SHA256 (pinned) or the release's checksum
  # asset; without a verifiable checksum the install is aborted.
  local rec_expected="${ALCOVE_EXPECTED_SHA256:-}"
  if [[ -z "$rec_expected" && -n "$rec_sums_url" ]] && curl -fsSL "$rec_sums_url" -o "${TMP_DIR}/release-sums.txt"; then
    rec_expected="$(awk -v f="$(basename "$asset_url")" '{name=$2; sub(/^\*/, "", name); if (name==f) {print $1; exit}}' "${TMP_DIR}/release-sums.txt" || true)"
  fi
  local rec_actual
  rec_actual="$(file_sha256 "$dl_file" || true)"
  if [[ -z "$rec_expected" || -z "$rec_actual" || "${rec_actual,,}" != "${rec_expected,,}" ]]; then
    warn "Release ikilisi SHA-256 ile doğrulanamadı (sağlama dosyası yok veya özet uyuşmadı); kurulum iptal edildi."
    return 1
  fi
  ok "Release ikilisi SHA-256 doğrulandı."

  case "$asset_url" in
    *.tar.gz|*.tgz)
      mkdir -p "${TMP_DIR}/extract"
      tar -xzf "$dl_file" -C "${TMP_DIR}/extract"
      local found
      found="$(find "${TMP_DIR}/extract" -type f \( -name 'alcove' -o -name 'alcove-linux-*' \) | head -n1 || true)"
      [[ -n "$found" ]] || { warn "Arşivde alcove ikilisi bulunamadı."; return 1; }
      cp "$found" "$TMP_BIN"
      ;;
    *.zip)
      mkdir -p "${TMP_DIR}/extract"
      if command -v unzip >/dev/null 2>&1; then
        unzip -qo "$dl_file" -d "${TMP_DIR}/extract"
      elif command -v python3 >/dev/null 2>&1; then
        python3 -m zipfile -e "$dl_file" "${TMP_DIR}/extract"
      else
        warn "Zip çıkarmak için unzip veya python3 gerekiyor."
        return 1
      fi
      local found
      found="$(find "${TMP_DIR}/extract" -type f \( -name 'alcove' -o -name 'alcove-linux-*' \) | head -n1 || true)"
      [[ -n "$found" ]] || { warn "Arşivde alcove ikilisi bulunamadı."; return 1; }
      cp "$found" "$TMP_BIN"
      ;;
    *)
      cp "$dl_file" "$TMP_BIN"
      ;;
  esac
  chmod 0755 "$TMP_BIN"
  local got_ver="" ver_rc=0
  got_ver="$("$TMP_BIN" --version 2>/dev/null)" || ver_rc=$?
  if [[ "$ver_rc" -ne 0 && -z "$got_ver" && -n "${BIN_DIR:-}" ]]; then
    # /tmp may be mounted noexec; verify from a staging path inside BIN_DIR.
    local stage_bin="${BIN_DIR}/.alcove.verify.$$"
    ${SUDO:-} mkdir -p "$BIN_DIR"
    if ${SUDO:-} install -m 0755 "$TMP_BIN" "$stage_bin"; then
      got_ver="$("$stage_bin" --version 2>/dev/null || true)"
      ${SUDO:-} rm -f "$stage_bin"
    fi
  fi
  if [[ "$got_ver" != "alcove ${RELEASE_TAG#v}" ]]; then
    warn "İkili sürümü ${RELEASE_TAG} ile eşleşmedi; kurulum iptal edildi."
    rm -f "$TMP_BIN"
    return 1
  fi
  return 0
}

extract_zip_supported() {
  command -v unzip >/dev/null 2>&1 || command -v python3 >/dev/null 2>&1
}

extract_zip() {
  local zip="$1" dir="$2"
  if command -v unzip >/dev/null 2>&1; then
    unzip -qo "$zip" -d "$dir"
  elif command -v python3 >/dev/null 2>&1; then
    python3 -m zipfile -e "$zip" "$dir"
  else
    return 1
  fi
}

install_rclone() {
  local rc_dest_dir="$BIN_DIR"
  if [[ "$USER_MODE" -eq 1 ]]; then
    rc_dest_dir="${DATA_DIR}/bin"
  fi
  if [[ -x "${rc_dest_dir}/rclone" ]]; then
    ok "rclone zaten kurulu (${rc_dest_dir}/rclone)"
    return 0
  fi
  if command -v rclone >/dev/null 2>&1; then
    ok "rclone zaten kurulu ($(rclone version 2>/dev/null | head -n1 || echo 'mevcut'))"
    return 0
  fi

  log "rclone kurulu değil; otomatik kurulum deneniyor..."

  # 1) Pinned official release, verified against rclone's SHA256SUMS (whose own
  #    digest is embedded here). No credential, no unverified mirror.
  if command -v curl >/dev/null 2>&1; then
    local rc_ver="v1.76.1"
    local rc_sums_sha="b696a9be533b6e60112674b04b6e913c82dcd92842bc46e7e215c0cf7b1cb791"
    local rc_name="rclone-${rc_ver}-linux-${RCLONE_ARCH}.zip"
    local rc_url="https://downloads.rclone.org/${rc_ver}/${rc_name}"
    local rc_sums="${TMP_DIR}/rclone-sums.txt"
    local rc_zip="${TMP_DIR}/rclone.zip"
    local rc_dir="${TMP_DIR}/rclone-ext"
    mkdir -p "$rc_dir"
    if extract_zip_supported; then
      if curl -fsSL "https://downloads.rclone.org/${rc_ver}/SHA256SUMS" -o "$rc_sums" \
        && [[ "$(file_sha256 "$rc_sums" || true)" == "$rc_sums_sha" ]] \
        && curl -fsSL "$rc_url" -o "$rc_zip"; then
        local rc_exp rc_got
        rc_exp="$(awk -v f="$rc_name" '$2==f {print $1; exit}' "$rc_sums" || true)"
        rc_got="$(file_sha256 "$rc_zip" || true)"
        if [[ -z "$rc_exp" || "${rc_got,,}" != "${rc_exp,,}" ]]; then
          warn "rclone arşivi SHA-256 sağlamasıyla eşleşmedi; kurulum atlandı."
          return 0
        fi
        extract_zip "$rc_zip" "$rc_dir" || true
        local rc_bin
        rc_bin="$(find "$rc_dir" -type f -name rclone | head -n1 || true)"
        if [[ -n "$rc_bin" ]]; then
          $SUDO mkdir -p "$rc_dest_dir"
          $SUDO install -m 0755 "$rc_bin" "${rc_dest_dir}/rclone"
          ok "rclone ${rc_ver} resmi statik arşivden kuruldu ve SHA-256 doğrulandı (${rc_dest_dir}/rclone)."
          return 0
        fi
      else
        warn "rclone arşivi veya sağlama listesi indirilemedi/doğrulanamadı; sürüm kaynağı denenecek."
      fi
    else
      warn "Arşiv açmak için unzip/python3 bulunamadı; doğrulanmış statik rclone kurulumu atlandı."
    fi
  fi

  # 2) Distro package fallback (older version; noted in the log).
  if [[ "$USER_MODE" -eq 0 ]]; then
    if command -v apt-get >/dev/null 2>&1; then
      if $SUDO apt-get update -qq >/dev/null 2>&1 && $SUDO apt-get install -y -qq rclone >/dev/null 2>&1; then
        warn "rclone dağıtım paketinden kuruldu (sürüm eski olabilir; arayüzden güncelleyebilirsiniz)."
        return 0
      fi
    elif command -v dnf >/dev/null 2>&1; then
      if $SUDO dnf install -y -q rclone >/dev/null 2>&1; then
        warn "rclone dağıtım paketinden kuruldu (sürüm eski olabilir)."
        return 0
      fi
    elif command -v pacman >/dev/null 2>&1; then
      if $SUDO pacman -Sy --noconfirm --needed rclone >/dev/null 2>&1; then
        warn "rclone dağıtım paketinden kuruldu."
        return 0
      fi
    elif command -v apk >/dev/null 2>&1; then
      if $SUDO apk add --no-cache rclone >/dev/null 2>&1; then
        warn "rclone dağıtım paketinden kuruldu."
        return 0
      fi
    fi
  fi

  warn "rclone otomatik kurulamadı. Sorun değil — Alcove arayüzünde Dosyalar > Bulut Ekle penceresinden tek tıkla kurabilirsiniz."
  return 0
}

file_sha256() {
  local f="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$f" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$f" | awk '{print $1}'
  elif command -v python3 >/dev/null 2>&1; then
    python3 - "$f" <<'PY'
import hashlib, sys
h = hashlib.sha256()
with open(sys.argv[1], "rb") as f:
    for chunk in iter(lambda: f.read(1024 * 1024), b""):
        h.update(chunk)
print(h.hexdigest())
PY
  else
    return 1
  fi
}

install_trivy() {
  local files_root_norm="${FILES_ROOT%/}"
  local bin_dir_norm="${BIN_DIR%/}"
  local existing_trivy=""
  existing_trivy="$(command -v trivy 2>/dev/null || true)"
  if [[ -n "$existing_trivy" && "$existing_trivy" != "${files_root_norm}"/* ]]; then
    ok "trivy zaten kurulu ($("$existing_trivy" --version 2>/dev/null | awk 'NR==1{print $2}' || echo 'mevcut'))"
    return 0
  fi
  # Kullanıcı modunda BIN_DIR ev dizininde kalır (FILES_ROOT altında); Alcove
  # oradaki ikilileri çalıştırmaz. Trivy dosya kökü dışına, gerekirse sudo ile
  # sistem konumuna (/usr/local/bin) kurulur.
  local trivy_dir="$BIN_DIR"
  local trivy_sudo="$SUDO"
  if [[ "$bin_dir_norm" == "$files_root_norm" || "$bin_dir_norm" == "${files_root_norm}/"* ]]; then
    if [[ "$(id -u)" -eq 0 ]]; then
      trivy_dir="/usr/local/bin"
      trivy_sudo=""
    elif command -v sudo >/dev/null 2>&1; then
      trivy_dir="/usr/local/bin"
      trivy_sudo="sudo"
    else
      warn "Trivy ${BIN_DIR} içine kurulmaz (dosya kökü altındaki ikililer çalıştırılmaz) ve sudo bulunamadı; Güvenlik Merkezi için Trivy'yi /usr/local/bin/trivy konumuna kurun veya ALCOVE_TRIVY_BIN ile yol verin."
      return 0
    fi
  fi
  if [[ -x "${trivy_dir}/trivy" ]]; then
    ok "trivy zaten kurulu (${trivy_dir}/trivy)"
    return 0
  fi

  if [[ ! "$TRIVY_VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    warn "Geçersiz ALCOVE_TRIVY_VERSION değeri (${TRIVY_VERSION}); Trivy kurulumu atlandı."
    return 0
  fi

  if ! command -v curl >/dev/null 2>&1; then
    warn "curl bulunamadı; Trivy güvenlik tarayıcısı kurulamadı. Sonra: ALCOVE_TRIVY_BIN ile yol verin."
    return 0
  fi

  local trivy_asset
  case "$ARCH" in
    amd64) trivy_asset="Linux-64bit" ;;
    arm64) trivy_asset="Linux-ARM64" ;;
    arm)   trivy_asset="Linux-ARM" ;;
    *)     warn "Trivy bu mimari için indirilemedi (${ARCH})."; return 0 ;;
  esac

  local ver="$TRIVY_VERSION"
  local base="https://github.com/aquasecurity/trivy/releases/download/v${ver}"
  local tgz="${TMP_DIR}/trivy.tar.gz"
  local sums="${TMP_DIR}/trivy-checksums.txt"
  local file="trivy_${ver}_${trivy_asset}.tar.gz"

  log "Trivy ${ver} indiriliyor (${trivy_asset})..."
  if ! curl -fSL --retry 2 "${base}/${file}" -o "$tgz"; then
    warn "Trivy indirilemedi; Güvenlik Merkezi taraması Trivy kurulana kadar kapalı kalır."
    return 0
  fi
  if ! curl -fsSL --retry 2 "${base}/trivy_${ver}_checksums.txt" -o "$sums"; then
    warn "Trivy sağlama dosyası indirilemedi; kurulum atlandı."
    return 0
  fi
  # For the pinned default release the checksums file itself is verified
  # against a hash embedded in this script (an independent trust anchor).
  if [[ "$ver" == "0.77.0" ]]; then
    local trivy_sums_sha="8bae635124385ea8e63dfbf5308ea30df8de6326a01be38368360b67de65977a"
    local trivy_sums_got
    trivy_sums_got="$(file_sha256 "$sums" || true)"
    if [[ "${trivy_sums_got,,}" != "$trivy_sums_sha" ]]; then
      warn "Trivy sağlama dosyası beklenen özetle eşleşmiyor; kurulum atlandı."
      return 0
    fi
  fi

  local expected actual
  expected="$(awk -v f="$file" '$2==f {print $1; exit}' "$sums")"
  actual="$(file_sha256 "$tgz" || true)"
  if [[ -z "$expected" || -z "$actual" ]]; then
    warn "Trivy sağlama değeri doğrulanamadı; kurulum atlandı."
    return 0
  fi
  if [[ "${actual,,}" != "${expected,,}" ]]; then
    warn "Trivy checksum uyuşmadı; kurulum atlandı."
    return 0
  fi

  mkdir -p "${TMP_DIR}/trivy-ext"
  if ! tar -xzf "$tgz" -C "${TMP_DIR}/trivy-ext" trivy; then
    warn "Trivy arşivi açılamadı; kurulum atlandı."
    return 0
  fi
  $trivy_sudo mkdir -p "$trivy_dir"
  if ! $trivy_sudo install -m 0755 "${TMP_DIR}/trivy-ext/trivy" "${trivy_dir}/trivy"; then
    warn "Trivy ikilisi kopyalanamadı; kurulum atlandı."
    return 0
  fi
  ok "Trivy ${ver} kuruldu (${trivy_dir}/trivy)."
}

if [[ "$BUILD_LOCAL" -eq 1 ]]; then
  build_from_source
else
  if ! download_release_binary; then
    if [[ -f "go.mod" && -d "cmd/alcove" ]] && command -v go >/dev/null 2>&1; then
      log "Yerel kaynak dizininden derlemeye geçiliyor..."
      build_from_source
    else
      die "Hazır release indirilemedi. Kaynak dizinindeyseniz --build seçeneği ile kurabilirsiniz."
    fi
  fi
fi

$SUDO mkdir -p "$BIN_DIR" "$DATA_DIR" "$SERVICE_DIR"
STAGING_BIN="${BIN_DIR}/.alcove.new.$$"
$SUDO install -m 0755 "$TMP_BIN" "$STAGING_BIN"
$SUDO mv -f "$STAGING_BIN" "$ALCOVE_BIN"
ok "İkili kuruldu: ${ALCOVE_BIN}"

detect_pkg_manager() {
  if command -v apt-get >/dev/null 2>&1; then echo apt
  elif command -v dnf >/dev/null 2>&1; then echo dnf
  elif command -v pacman >/dev/null 2>&1; then echo pacman
  elif command -v zypper >/dev/null 2>&1; then echo zypper
  elif command -v apk >/dev/null 2>&1; then echo apk
  else echo ""; fi
}

install_restic() {
  if command -v restic >/dev/null 2>&1; then
    ok "Restic zaten kurulu."
    return 0
  fi
  if [[ "$USER_MODE" -eq 1 ]]; then
    log "Kullanıcı modunda Restic otomatik kurulmaz. Geri yükleme için restic kurun veya ALCOVE_RESTIC_BIN ile yolunu belirtin."
    return 0
  fi

  log "Yedek geri yükleme için dağıtımın Restic paketi deneniyor..."
  case "$(detect_pkg_manager)" in
    apt)
      $SUDO apt-get update -qq || true
      $SUDO apt-get install -y restic || true ;;
    dnf)    $SUDO dnf install -y restic || true ;;
    pacman) $SUDO pacman -S --noconfirm --needed restic || true ;;
    zypper) $SUDO zypper --non-interactive install restic || true ;;
    apk)    $SUDO apk add --no-cache restic || true ;;
  esac

  if command -v restic >/dev/null 2>&1; then
    ok "Restic dağıtım paketinden kuruldu."
  else
    warn "Restic otomatik kurulamadı; Alcove kurulumu devam ediyor. Geri yükleme için restic kurun veya ALCOVE_RESTIC_BIN ile yolunu belirtin."
  fi
}

have_docker_compose() {
  docker compose version >/dev/null 2>&1
}

# install_docker installs Docker Engine + Compose v2 with the host package
# manager (docker.io / moby-engine / docker) and adds the installing user to
# the docker group. --no-docker skips this block.
install_docker() {
  local pm
  pm="$(detect_pkg_manager)"
  if command -v docker >/dev/null 2>&1 && have_docker_compose; then
    ok "Docker ve Compose zaten kurulu."
  elif [[ -z "$pm" ]]; then
    warn "Paket yöneticisi tanınamadı; Docker elle kurulmalı (https://docs.docker.com/engine/install/)."
    return 0
  else
    log "Docker kuruluyor (paket yöneticisi: ${pm})..."
    local rc=0
    case "$pm" in
      apt)
        $SUDO apt-get update -y >/dev/null 2>&1 || true
        $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y docker.io || rc=1
        if [[ "$rc" -eq 0 ]] && ! have_docker_compose; then
          $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y docker-compose-v2 >/dev/null 2>&1 \
            || $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y docker-compose-plugin >/dev/null 2>&1 \
            || $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y docker-compose >/dev/null 2>&1 || true
        fi
        ;;
      dnf)
        $SUDO dnf install -y moby-engine docker-compose || rc=1
        ;;
      pacman)
        $SUDO pacman -Sy --noconfirm docker docker-compose || rc=1
        ;;
      zypper)
        $SUDO zypper --non-interactive install docker docker-compose || rc=1
        ;;
      apk)
        $SUDO apk add --no-cache docker docker-cli-compose || rc=1
        $SUDO rc-update add docker default >/dev/null 2>&1 || true
        ;;
      *)
        rc=1 ;;
    esac
    if [[ "$rc" -ne 0 ]]; then
      warn "Docker kurulamadı; Alcove çalışır ama konteyner özellikleri kapalı kalır. Elle kurulum: https://docs.docker.com/engine/install/"
    else
      ok "Docker kuruldu."
    fi
  fi
  if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
    $SUDO systemctl enable --now docker >/dev/null 2>&1 || warn "docker.service başlatılamadı; elle kontrol edin: systemctl status docker"
  fi
  if have_docker_compose; then
    ok "Docker Compose v2 hazır."
  else
    warn "Docker Compose v2 eklentisi bulunamadı ('docker compose'); Alcove konteyner yönetimi bunu gerektirir."
  fi
  # Add the service account to the docker group so it can reach the socket.
  local target="${TARGET_USER:-${SUDO_USER:-root}}"
  if [[ -n "$target" && "$target" != "root" ]] && getent passwd "$target" >/dev/null 2>&1; then
    if getent group docker >/dev/null 2>&1; then
      if id -nG "$target" | tr ' ' '\n' | grep -qx docker; then
        ok "${target} zaten docker grubunda."
      else
        $SUDO usermod -aG docker "$target" && ok "${target} docker grubuna eklendi (etkili olması için oturumu yeniden açın)."
      fi
    else
      $SUDO groupadd docker 2>/dev/null || true
      $SUDO usermod -aG docker "$target" 2>/dev/null && ok "${target} docker grubuna eklendi." || warn "docker grubu oluşturulamadı."
    fi
  fi
}

# check_docker_user_mode warns about missing socket access in --user mode
# (Docker cannot be installed without root).
check_docker_user_mode() {
  if ! command -v docker >/dev/null 2>&1; then
    warn "Docker bulunamadı; konteyner özellikleri kapalı. Kurmak için: sudo ./install.sh (Docker'ı kurar) veya https://docs.docker.com/engine/install/"
    return 0
  fi
  if [[ -S /var/run/docker.sock ]]; then
    if docker info >/dev/null 2>&1; then
      ok "Docker soketine erişim var."
    else
      warn "Docker soketine erişim yok: kullanıcı docker grubunda değil ya da servis kapalı. Çözüm: sudo usermod -aG docker ${USER}, sonra oturumu kapatıp açın."
    fi
  else
    warn "Docker soketi (/var/run/docker.sock) yok; Docker servisi çalışmıyor olabilir."
  fi
}

install_disk_helper() {
  # Disk bölümü bağlama yardımcısı ve dar sudo kuralı (bkz. docs/DISK-ATAMA.md).
  # Helper ince bir sarmalayıcıdır; asıl mantık alcove ikilisindedir
  # (scripts/alcove-disk-helper ile aynı içerik).
  if [[ "$USER_MODE" -eq 1 ]]; then
    return 0
  fi
  local helper="/usr/local/sbin/alcove-disk-helper"
  $SUDO mkdir -p /usr/local/sbin /etc/default /etc/sudoers.d
  $SUDO tee "$helper" >/dev/null <<'HELPER'
#!/bin/sh
# Alcove disk bölümü bağlama yardımcısı — yalnız root çalışır.
# Mantık Alcove ikilisinin içindedir (openat2 tabanlı; doğrulama ile mount
# arasındaki sembolik bağlantı yarışı yoktur).
# Kullanım:
#   alcove-disk-helper mount <aygıt> <hedef-klasör>
#   alcove-disk-helper unmount <hedef-klasör>
# Kurulum ve sudoers kuralı: docs/DISK-ATAMA.md
set -eu
[ "$(id -u)" -eq 0 ] || { echo "alcove-disk-helper: root olarak çalıştırılmalı" >&2; exit 1; }
exec env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin /usr/local/bin/alcove disk-helper "$@"
HELPER
  $SUDO chmod 0755 "$helper"
  $SUDO tee /etc/default/alcove-disk >/dev/null <<EOF
ALCOVE_DISK_BASE=${FILES_ROOT}
ALCOVE_DISK_OWNER=${TARGET_USER}
EOF
  $SUDO chmod 0644 /etc/default/alcove-disk
  if [[ "$TARGET_USER" == "root" || -z "$TARGET_USER" ]]; then
    ok "Disk bölümü bağlama yardımcısı kuruldu (root)."
    return 0
  fi
  if [[ ! "$TARGET_USER" =~ ^[a-z_][a-z0-9._-]*$ ]] || ! id -u "$TARGET_USER" >/dev/null 2>&1; then
    warn "Disk bölümü bağlama kuralı yazılamadı: geçersiz kullanıcı ${TARGET_USER}"
    return 0
  fi
  local sudoers_tmp="${TMP_DIR}/sudoers-alcove-disk"
  cat > "$sudoers_tmp" <<EOF
Defaults!${helper} env_reset
${TARGET_USER} ALL=(root) NOPASSWD: ${helper}
EOF
  local visudo_bin=""
  if command -v visudo >/dev/null 2>&1; then
    visudo_bin="$(command -v visudo)"
  elif [[ -x /usr/sbin/visudo ]]; then
    visudo_bin="/usr/sbin/visudo"
  elif [[ -x /sbin/visudo ]]; then
    visudo_bin="/sbin/visudo"
  fi
  if [[ -n "$visudo_bin" ]] && ! "$visudo_bin" -cf "$sudoers_tmp" >/dev/null 2>&1; then
    warn "sudoers kuralı doğrulanamadı; disk bölümü bağlama kapalı kalacak."
    return 0
  fi
  $SUDO install -o root -g root -m 0440 "$sudoers_tmp" /etc/sudoers.d/alcove-disk
  ok "Disk bölümü bağlama yardımcısı ve sudo kuralı kuruldu (${TARGET_USER})."
}

if [[ "$SKIP_RCLONE" -eq 0 ]]; then
  install_rclone
fi
if [[ "$SKIP_TRIVY" -eq 0 ]]; then
  install_trivy
fi
install_disk_helper

if [[ "$USER_MODE" -eq 1 ]]; then
  check_docker_user_mode
elif [[ "$SKIP_DOCKER" -eq 0 ]]; then
  install_docker
fi
if [[ "$SKIP_RESTIC" -eq 0 ]]; then
  install_restic
fi

if [[ "$USER_MODE" -eq 1 ]]; then
  cat > "$SERVICE_FILE" <<EOF
[Unit]
Description=Alcove (Ev Sunucusu Masaüstü)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=${ALCOVE_BIN}
# Loopback only: reach the admin console through a TLS-terminating reverse
# proxy (or an SSH tunnel). Opt in to wider binds with ALCOVE_LISTEN.
Environment=PATH=${BIN_DIR}:/usr/local/bin:/usr/bin:/bin
Environment=ALCOVE_LISTEN=127.0.0.1:${PORT}
Environment=ALCOVE_DATA_DIR=${DATA_DIR}
Environment=ALCOVE_FILES_ROOT=${FILES_ROOT}
EnvironmentFile=-%h/.config/alcove/env
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
EOF
else
  # Run the system service as the installing user (not root) when possible,
  # and make sure the data directory is owned by that user.
  SERVICE_USER_LINE=""
  if [[ -n "${TARGET_USER:-}" && "${TARGET_USER}" != "root" ]]; then
    $SUDO chown -R "${TARGET_USER}:" "${DATA_DIR}"
    SERVICE_USER_LINE="User=${TARGET_USER}"
  fi
  $SUDO tee "$SERVICE_FILE" >/dev/null <<EOF
[Unit]
Description=Alcove (Ev Sunucusu Masaüstü)
After=network-online.target docker.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=${ALCOVE_BIN}
${SERVICE_USER_LINE}
# Loopback only: reach the admin console through a TLS-terminating reverse
# proxy (or an SSH tunnel). Opt in to wider binds with ALCOVE_LISTEN.
Environment=ALCOVE_LISTEN=127.0.0.1:${PORT}
Environment=ALCOVE_DATA_DIR=${DATA_DIR}
Environment=ALCOVE_FILES_ROOT=${FILES_ROOT}
EnvironmentFile=-/etc/default/alcove
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
fi

if command -v systemctl >/dev/null 2>&1; then
  if [[ "$USER_MODE" -eq 1 ]]; then
    if systemctl --user daemon-reload && systemctl --user enable alcove.service && systemctl --user restart alcove.service; then
      ok "alcove.service (kullanıcı modu) başlatıldı."
    else
      warn "systemctl --user başlatılamadı. Manuel çalıştırmak için: ${ALCOVE_BIN}"
    fi
  else
    if $SUDO systemctl daemon-reload && $SUDO systemctl enable alcove.service && $SUDO systemctl restart alcove.service; then
      ok "alcove.service etkinleştirildi ve başlatıldı."
    else
      warn "systemd servisi başlatılamadı. Manuel çalıştırmak için: ${ALCOVE_BIN}"
    fi
  fi
else
  warn "systemctl bulunamadı; servis oluşturulmadı. Çalıştırmak için: ${ALCOVE_BIN}"
fi

echo
ok "Alcove kurulumu tamamlandı!"
echo "   Yerel Erişim:  http://127.0.0.1:${PORT} (yalnız 127.0.0.1 dinlenir; dışarıdan erişim için TLS'li ters vekil kullanın)"
echo "   Veri Dizini:   ${DATA_DIR}"
if command -v systemctl >/dev/null 2>&1 && [[ -f "${SERVICE_FILE}" ]]; then
  echo "   Servis Dosyası:${SERVICE_FILE}"
else
  echo "   Servis:        systemd yok; elle çalıştırın: ${ALCOVE_BIN}"
fi
