# Kurulum

Alcove tek bir Go ikilisidir. `install.sh` aynı sürüm etiketindeki ikiliyi indirir. SHA-256 özetini ve sürümünü doğrular, ardından systemd servisini oluşturur. Hazır ikiliyi kurmak için Go, Node.js veya test dosyaları gerekmez.

## Hızlı kurulum (sistem modu)

```bash
curl -fsSL https://kadirhamza.com/install.sh | bash
```

Betiği önce incelemek için `curl -fsSL https://kadirhamza.com/install.sh -o install.sh` ile indirin. Sistem modu root veya `sudo` ister. Debian/Ubuntu'da `curl` veya TLS sertifikaları eksikse `sudo apt-get update && sudo apt-get install curl ca-certificates` çalıştırın.

Kurulum sonunda adres **yalnız `127.0.0.1`** üzerinde dinlenir: `http://127.0.0.1:8080`. Başka cihazdan erişim için TLS'li ters vekil (Nginx Proxy Manager, Caddy, Angie) kullanın; portu doğrudan dış ağa bağlamayın.

İlk yönetici hesabı: ilk başlatmada yazdırılan **tek kullanımlık setup anahtarı** ile tarayıcıdaki kurulum ekranından oluşturulur. systemd altında anahtar servis günlüğüne yazılır; `sudo journalctl -u alcove` (kullanıcı modu: `journalctl --user -u alcove`) ile görüntüleyin. `alcove auth reset` yalnız önceden kurulmuş bir yönetici hesabını kurtarır.

## Seçenekler

| Bayrak | Etki |
|---|---|
| `--build` | Kaynak dizininden derler; Go 1.26.12+ gerekir (`go.mod` daha eski araca izin vermez). |
| `--user` | Root'suz kurulum: ikili `~/.local/bin`, veri `~/.local/share/alcove`, servis `systemd --user`. Docker ve Restic sistem paketleri kurulmaz. |
| `--port PORT` | Dinleme portu (varsayılan 8080). |
| `--no-docker` | Docker/Compose kurulumunu atlar. |
| `--no-rclone` | rclone kurulumunu atlar. |
| `--no-trivy` | Trivy güvenlik tarayıcısı kurulumunu atlar. |
| `--no-restic` | Restic paket kurulumunu atlar. Mevcut Restic'i kaldırmaz. |

## Özelliklere göre bağımlılıklar

- **Konteynerler ve mağaza:** Docker Engine ve Compose v2. `--no-docker` ile bu kurulum adımını atlayabilirsiniz.
- **Bulut dosyaları ve WebDAV:** rclone. Google Drive gibi OAuth sağlayıcılarını ayrıca bağlayın ve hesabınızla yetki verin.
- **Güvenlik taramaları:** Trivy. Trivy yoksa taramalar çalışmaz, Alcove çalışır.
- **Restic deposunu listeleme ve dosya geri yükleme:** Restic ve Alcove servisinden erişilebilen bir yedek deposu. Sistem modu Restic'i dağıtım deposundan kurmayı dener. `--user` modunda veya paket kurulamazsa Restic'i ayrıca kurun. Özel bir konumdaysa serviste `ALCOVE_RESTIC_BIN` ile mutlak yolunu belirtin. [Yedekleme rehberi](BACKUP.md).
- **Backrest ve VNC ayrı kurulur:** Backrest, isteğe bağlı bir yedekleme servisidir. VNC için bağlanacağınız cihazda çalışan bir VNC sunucusu gerekir. Alcove bu servisleri kurmaz. Yerel VNC sunucusu algılanmadığında Uzak Masaüstü ekranında VNC kurulum rehberi görünür. Xvfb ve x11vnc, Alcove'un zorunlu bağımlılığı değildir.

## Docker kurulumu (otomatik)

Sistem modunda Docker yoksa `install.sh` dağıtımın paket yöneticisini algılar ve Docker Engine + Compose v2 kurar:

| Dağıtım | Paket yöneticisi | Kurulan paketler |
|---|---|---|
| Debian / Ubuntu / Raspberry Pi OS | `apt-get` | `docker.io`; sırasıyla `docker-compose-v2`, `docker-compose-plugin` veya `docker-compose` |
| Fedora / RHEL türevi | `dnf` | `moby-engine`, `docker-compose` |
| Arch | `pacman` | `docker`, `docker-compose` |
| openSUSE | `zypper` | `docker`, `docker-compose` |
| Alpine | `apk` | `docker`, `docker-cli-compose` |

Ardından `docker.service` etkinleştirilir ve kurulumu yapan kullanıcı (`SUDO_USER`) `docker` grubuna eklenir. Grup üyeliği yalnız **yeni oturumda** etkili olur: çıkış→giriş yapın veya `newgrp docker`. Kurulum başarısız olursa Alcove yine kurulur; konteyner özellikleri kapalı kalır ve çıktıda elle kurulum bağlantısı verilir.

## rclone ve Trivy

- **rclone**: `v1.76.1` resmî arşivinin SHA-256 özeti doğrulanır (`--user` modunda `~/.local/share/alcove/bin/rclone` altına kurulur). Arşivi açmak için `unzip` veya `python3` gerekir. Uyuşmazlıkta arşiv kurulmaz.
- **Trivy**: `0.77.0` GitHub Releases'ten indirilir; sağlama dosyasının SHA-256'sı sabitlidir. Trivy ikilisi dosya kökünden (`ALCOVE_FILES_ROOT`) çalıştırılmaz; bu nedenle `--user` modunda (`ALCOVE_FILES_ROOT=$HOME`) `~/.local/bin/trivy` kurulmaz — Trivy'yi dosya kökü dışına (ör. `/usr/local/bin/trivy`) kurun veya `ALCOVE_TRIVY_BIN` ile belirtin.

## Dosya konumları

| | Sistem modu | `--user` |
|---|---|---|
| İkili | `/usr/local/bin/alcove` | `~/.local/bin/alcove` |
| Veri | `/var/lib/alcove` | `~/.local/share/alcove` |
| Servis | `/etc/systemd/system/alcove.service` | `~/.config/systemd/user/alcove.service` |
| Disk yardımcısı | `/usr/local/sbin/alcove-disk-helper` + sudoers | yok |

`ALCOVE_DATA_DIR`, `ALCOVE_LISTEN`, `ALCOVE_FILES_ROOT` ortam değişkenleriyle değiştirilebilir (tam liste README'de). Kalıcı özel ortam değişkenleri için sistem modunda `/etc/default/alcove`, `--user` modunda `~/.config/alcove/env` dosyası kullanılır.

## Docker Compose ile kurulum

Depodaki `docker-compose.yml` imajı derler ve yalnız `127.0.0.1:8080` portunu açar. Konteyner root olmayan kullanıcıyla çalışır. `ALCOVE_UID`, `ALCOVE_GID`, `DOCKER_GID` değerlerini ana makineye göre verin (`stat -c %g /var/run/docker.sock`). İmaj Restic içerir. Yerel yedek deponuz ve geri yükleme klasörünüz, konteyner içinden uygun izinlerle erişilebilir olmalıdır.

## Etkinleştirme ve doğrulama

```bash
systemctl status alcove            # --user modu: systemctl --user status alcove
curl --retry 8 --retry-connrefused --retry-delay 1 -fsS http://127.0.0.1:8080/healthz
restic version                     # yedek geri yükleme kullanacaksanız
journalctl -u alcove -n 50 --no-pager
```

Ters vekil arkasında mı kullanıyorsunuz: [TROUBLESHOOTING.md](TROUBLESHOOTING.md) ve [SECURITY.md](SECURITY.md).
