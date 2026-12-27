# Sorun Giderme

## Servis başlamıyor

```bash
systemctl status alcove            # --user: systemctl --user status alcove
journalctl -u alcove -n 80 --no-pager
```

- `adres zaten kullanılıyor (EADDRINUSE)`: portu kullanan süreci bulun (`ss -ltnp | grep 8080`) veya `--port`/`ALCOVE_LISTEN` ile değiştirin.
- `veri dizini açılamadı` / kilit hatası: aynı `ALCOVE_DATA_DIR` için ikinci bir kopya çalışıyor olabilir. Süreci kapatın; kilit dosyasını elle silmeyin.
- `state.json okunamadı`: JSON bozulmuş; en son yedeği (`BACKUP.md`) geri yükleyin.

## Tarayıcıda 502 / 403 / 401 (ters vekil arkasında)

- **502**: Alcove dinlemiyor ya da vekil yanlış adrese gidiyor. Servis 127.0.0.1:8080'de mi? `curl -fsS http://127.0.0.1:8080/healthz`.
- **403** (vekilin kendi 403'ü değil): forward-auth vekili çerez/başlık iletmiyor. Vekilde `X-Forwarded-User`, `X-Forwarded-Email`, `X-Forwarded-Proto` başlıklarını iletin ve Alcove'da güvenilir vekil adresini yapılandırın. Oturum çerezi host-only'dir; alt alan adları arasında paylaşılmaz (forward-auth için ayrı `alcove_sso` çerezi kullanılır).
- **401 döngüsü**: tarayıcı saat farkı ya da ters vekilde HTTPS sonlandırma eksikliği. `X-Forwarded-Proto: https` gönderildiğinden emin olun; çerez `Secure` işaretlenir.

## İlk kurulum ekranı "setup anahtarı gerekli" diyor

Anahtar yalnız konsola yazılır (güvenlik gereği dosyaya yazılmaz): `journalctl -u alcove | grep -i setup` ya da kurulum çıktısı. Kaybolduysa servisi durdurup `alcove auth reset --user admin --password-stdin` çalıştırın; tüm oturumlar kapanır.

## Docker özellikleri kapalı

- `command -v docker` boşsa Docker kurulu değil: sistem modunda `sudo ./install.sh` (Docker kurulumunu yapar) veya dağıtım belgeleri.
- `docker info` izin hatası veriyorsa kullanıcı `docker` grubunda değildir: `sudo usermod -aG docker $USER`, sonra **oturumu kapatıp açın** (veya `newgrp docker`). Servisi yeniden başlatmak grubu yenilemez.
- `docker compose version` hata veriyorsa Compose v2 eksik: Debian/Ubuntu `docker-compose-v2`, Fedora `docker-compose`, Arch `docker-compose`.
- `bind source path does not exist` hatası `data` dizinini gösteriyorsa Compose'u çalıştıran dizinde `mkdir -p data` yapın. Daha önce oluşturulmuş bir dizinde `ALCOVE_UID` ve `ALCOVE_GID` ile eşleşen kullanıcının yazma izni olmalı.
- `--user` modunda Docker **kurulmaz**, yalnız söket erişimi kontrol edilir.

## Sistem güncellemesi veya yeniden başlatma doğru parolayla reddediliyor

Alcove, parolayı yalnız sudo doğrulamasına verir ve yönetim komutunu ayrı çalıştırır. Bu akış normal sudo yetki önbelleğine ihtiyaç duyar. Özel sudoers politikası bunu kapatıyorsa (örneğin `timestamp_timeout=0`), güncellemeyi ve yeniden başlatmayı sunucuda doğrudan yapın; Alcove için sudo politikanızı gevşetmeniz gerekmez.

## Disk bölümü bağlama çalışmıyor

- Yardımcı yalnız sistem modunda kurulur (`/usr/local/sbin/alcove-disk-helper`, dar sudoers kuralı). `--user` modunda yoktur.
- Hata "hedef dosya kökünün dışında": hedef, `ALCOVE_FILES_ROOT` altında olmalı.
- Hedef kullanıcıya ait değilse (`chown kullanıcı:kullanıcı <hedef>`) reddedilir; sembolik bağlantılı hedefler kabul edilmez.
- Ayrıntı: `docs/DISK-ATAMA.md`.

## rclone / Trivy indirilemiyor

- Kurulum doğrulanamayan indirmeyi **iptal eder** (özet uyuşmazsa ikili kurulmaz). Ağ/proxy engeli varsa çıktıdaki hatayı kontrol edin; elle kurulumda `ALCOVE_RCLONE_BIN` / `ALCOVE_TRIVY_BIN` ile yolu belirtin.
- Trivy "bulunamadı" diyorsa ikili `ALCOVE_FILES_ROOT` içinde olabilir; güvenlik gereği oradaki ikililer reddedilir. `/usr/local/bin` gibi kök sahipli bir yere kurun ya da `ALCOVE_TRIVY_BIN` verin.
- rclone yapılandırması için “atomik olarak değiştirilemedi” hatası alıyorsanız, konteynerde `rclone.conf` dosyasını tek başına bağlamak yerine, yazılabilir veri dizinini bağlayın. Alcove hata durumunda eski dosyanın üstüne yazmaz.

## `--build` derlenmiyor

`go.mod` Go 1.26.12 ister; eski araç zinciriyle derleme reddedilir (`GOTOOLCHAIN=go1.26.12` ya da güncel Go kurun). `make check-go` sürümü doğrular.

## Yedek/geri yükleme

- Yedek kaynakları (Backrest/Restic) Bakım Merkezi → Kaynaklar'dan eklenir; parolalar 0600 dosyada tutulur ve tekrar gösterilmez.
- Geri yükleme sonrası ayar dosyası ile `state.json` tutarsızsa Alcove yazımı geri alır ve hata döndürür; durum değişmez.
- Ayrıntı: `docs/BACKUP.md`.

## İzleme

```bash
curl -fsS http://127.0.0.1:8080/healthz
journalctl -u alcove -f
curl -fsS http://127.0.0.1:8080/api/health   # oturum açmış tarayıcıda
```
