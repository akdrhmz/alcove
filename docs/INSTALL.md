# Kurulum

Alcove tek bir Go ikilisidir. `install.sh` aynı sürüm etiketindeki ikiliyi indirir, SHA-256 özetini ve ikili sürümünü kontrol eder, systemd servisini yazar ve gerekliyse Docker'ı kurar. rclone ve Trivy kurulumu da doğrulamaya bağlıdır.

## Hızlı kurulum (sistem modu)

```bash
curl -fsSL https://kadirhamza.com/install.sh | bash
```

Betiği önce incelemek için `curl -fsSL https://kadirhamza.com/install.sh -o install.sh` ile indirip `less install.sh` ile açabilirsiniz. Docker kurulumunu atlamak için `bash install.sh --no-docker` kullanın.

Kurulum sonunda adres **yalnız `127.0.0.1`** üzerinde dinlenir: `http://127.0.0.1:8080`. Başka cihazdan erişim için TLS'li ters vekil (Nginx Proxy Manager, Caddy, Angie) kullanın; portu doğrudan dış ağa bağlamayın.

İlk yönetici hesabı: kurulum çıktısında (konsolda) yazdırılan **tek kullanımlık setup anahtarı** ile tarayıcıdaki kurulum ekranından oluşturulur. Çıktıyı kapattıysanız servis günlüğüne `sudo journalctl -u alcove` (kullanıcı modu: `journalctl --user -u alcove`) ile bakın. `alcove auth reset` yalnız önceden kurulmuş bir yönetici hesabını kurtarır.

## Seçenekler

| Bayrak | Etki |
|---|---|
| `--build` | Kaynak dizininden derler; Go 1.26.12+ gerekir (`go.mod` daha eski araca izin vermez). |
| `--user` | Root'suz kurulum: ikili `~/.local/bin`, veri `~/.local/share/alcove`, servis `systemd --user`. Docker kurulmaz, yalnız soket erişimi kontrol edilir. |
| `--port PORT` | Dinleme portu (varsayılan 8080). |
| `--no-docker` | Docker/Compose kurulumunu atlar. |
| `--no-rclone` | rclone kurulumunu atlar. |
| `--no-trivy` | Trivy güvenlik tarayıcısı kurulumunu atlar. |

## Docker kurulumu (otomatik)

Sistem modunda Docker yoksa `install.sh` dağıtımın paket yöneticisini algılar ve Docker Engine + Compose v2 kurar:

| Dağıtım | Paket yöneticisi | Kurulan paketler |
|---|---|---|
| Debian / Ubuntu / Raspberry Pi OS | `apt-get` | `docker.io`, `docker-compose-v2` (yoksa `docker-compose-plugin`) |
| Fedora / RHEL türevi | `dnf` | `moby-engine`, `docker-compose` |
| Arch | `pacman` | `docker`, `docker-compose` |
| openSUSE | `zypper` | `docker`, `docker-compose` |
| Alpine | `apk` | `docker`, `docker-cli-compose` |

Ardından `docker.service` etkinleştirilir ve kurulumu yapan kullanıcı (`SUDO_USER`) `docker` grubuna eklenir. Grup üyeliği yalnız **yeni oturumda** etkili olur: çıkış→giriş yapın veya `newgrp docker`. Kurulum başarısız olursa Alcove yine kurulur; konteyner özellikleri kapalı kalır ve çıktıda elle kurulum bağlantısı verilir.

## rclone ve Trivy

- **rclone**: `v1.76.1` resmî arşivi indirilir; `SHA256SUMS` dosyasının özeti ikiliye sabitlidir, arşiv özeti bu dosyayla karşılaştırılır. Uyuşmazlıkta kurulum yapılmaz.
- **Trivy**: `0.77.0` GitHub Releases'ten indirilir; sağlama dosyasının SHA-256'sı sabitlidir. Trivy ikilisi dosya kökünden (`ALCOVE_FILES_ROOT`) çalıştırılmaz; farklı bir yere kurduysanız `ALCOVE_TRIVY_BIN` ile belirtin.

## Dosya konumları

| | Sistem modu | `--user` |
|---|---|---|
| İkili | `/usr/local/bin/alcove` | `~/.local/bin/alcove` |
| Veri | `/var/lib/alcove` | `~/.local/share/alcove` |
| Servis | `/etc/systemd/system/alcove.service` | `~/.config/systemd/user/alcove.service` |
| Disk yardımcısı | `/usr/local/sbin/alcove-disk-helper` + sudoers | yok |

`ALCOVE_DATA_DIR`, `ALCOVE_LISTEN`, `ALCOVE_FILES_ROOT` ortam değişkenleriyle değiştirilebilir (tam liste README'de).

## Docker Compose ile kurulum

Depodaki `docker-compose.yml` imajı derler ve yalnız `127.0.0.1:8080` portunu açar; konteyner kök olmayan kullanıcıyla çalışır. `ALCOVE_UID`, `ALCOVE_GID`, `DOCKER_GID` değerlerini ana makineye göre verin (`stat -c %g /var/run/docker.sock`).

## Etkinleştirme ve doğrulama

```bash
systemctl status alcove            # --user modu: systemctl --user status alcove
curl -fsS http://127.0.0.1:8080/healthz
journalctl -u alcove -n 50 --no-pager
```

Ters vekil arkasında mı kullanıyorsunuz: [TROUBLESHOOTING.md](TROUBLESHOOTING.md) ve [SECURITY.md](SECURITY.md).
