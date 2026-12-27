# Güvenlik

## Bildirim

Güvenlik açığı ya da şüpheli davranış: depoda **özel güvenlik raporu** (Security → Report a vulnerability) açın. Açığı herkese açık issue olarak değil. Rapor: etkilenen sürüm (`alcove -version`), yeniden üretim adımları, etki, varsa öneri.

## Güvenli varsayılanlar

- **Dinleme**: kurulum `127.0.0.1:<port>` bağlar. Dışa/ağa açmak için TLS sonlandıran ters vekil kullanın; `ALCOVE_LISTEN` ile geniş dinleme bilinçli bir tercihtir.
- **İlk kurulum**: yönetici hesabı yalnız konsola yazılan tek kullanımlık `setup_token` ile oluşturulur. Ağdan ilk açılışta sahiplenme yoktur.
- **Oturum çerezi**: host-only (`ALCOVE_COOKIE_DOMAIN` yalnız bilinçli ayarlanırsa); forward-auth için ayrı, oturuma bağlı `alcove_sso` çerezi (12 saat). Rol değişimi/oturum iptallerinde hem çerez hem canlı PTY/VNC soketleri kapatılır.
- **Parolalar**: PBKDF2; kullanıcı yokken de sabit maliyetli sahte hash (zamanlama sızıntısı yok). Giriş, onay parolası ve sistem parolası denemeleri IP başına sınırlıdır.
- **Dosya erişimi**: kullanıcı yalnız atanmış klasörlere erişir; yönetici hariç tuttuğu alt ağaç, taşıma/kopyalama/zip/paylaşım/çıkarma/silme dahil tüm yollarda görünmez. Sistem dizinleri (`/etc`, `/usr`, `/boot` …) sunucu tarafında 403'tür.
- **Paylaşımlar**: kısa link isteğe bağlı parola/süre/indirme sınırı; bulut klasör listeleri önbellekli ve istek başına tek rekursif listeleme. Alt dosya istekleri sembolik bağlantı kaçışına karşı çözümlenmiş yolun paylaşım içinde kalmasını doğrular.
- **İndirmeler**: Alcove/rclone/Trivy ikilileri SHA-256 doğrulanmadan kurulmaz; uyuşmazlıkta kurulum iptal edilir.
- **Trivy**: yalnız `ALCOVE_TRIVY_BIN`, PATH veya kök sahipli sistem yollarından çalıştırılır. Dosya köküne (`ALCOVE_FILES_ROOT`) üye yazabildiği için oradaki ikililer reddedilir.
- **Konteyner imajı**: taban imajlar digest'li, apk paketleri sürüm çakışan, süreç `USER 10001` (kök değil). Compose yalnız `127.0.0.1:8080` bağlar, `no-new-privileges` açar.
- **SSH terminali**: `StrictHostKeyChecking=yes`; anahtarlar `DATA_DIR/ssh_known_hosts` dosyasında tutulur. Bilinmeyen anahtar reddedilir; ilk bağlantıda anahtarı bu dosyaya elle ekleyin (`ssh-keyscan`).
- **Disk yardımcısı**: `openat2` (`RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS`) ile hedef açılır; doğrulama-mount arasında sembolik bağlantı yarışı yoktur. sudoers kuralı yalnız bu yardımcı içindir.
- **Katalog**: Alcove Apps kataloğu sabit bir git commit'ine pinlidir ve `index.json` SHA-256'sı ikiliye gömülüdür. Community şablonu şifreleri her kurulumda `crypto/rand` ile üretilir.
- **Bulut**: rclone kimlik bilgileri komut satırına (argv) yazılmaz; yapılandırma dosyası 0600 doğrudan yazılır, parolalar `rclone obscure` ile stdin'den geçirilir. OAuth istemci bilgileri ortam değişkeniyle verilir.
- **SSRF**: katalog/şablon ve imaj güncelleme istekleri yalnız genel unicast adreslere çıkar; IANA özel amaçlı aralıkların tamamı reddedilir, yönlendirmeler aynı kapıdan doğrulanır.

## Ağa açarken kontrol listesi

1. Ters vekilde TLS; `X-Forwarded-Proto: https`, `X-Forwarded-For`/`-User` başlıklarını iletin.
2. `ALCOVE_TRUSTED_PROXIES` değerini vekil adresleriyle sınırlayın.
3. Yalnız gerekiyorsa `ALCOVE_FORWARD_AUTH` açın (SSO oturumu; `alcove_sso`).
4. Yönetici hesapları için güçlü parola + kurtarma kodlarını çevrimdışı saklayın.
5. `--user` kurulumunda sistem genişletme/disk bağlama yoktur; gerekiyorsa sistem moduna geçin.
6. Düzenli yedek: `docs/BACKUP.md`.

## Sınırlar

- Alcove aynı ana makinenin kullanıcılarını izole etmez; servis hesabına eşdeğer erişimi olan yerel kullanıcı dosya köküne erişebilir. Bu nedenle sunucu hesabı ve dosya izinleri ayrıca sıkı tutulmalıdır.
- Konteyner içindeki bir süreç, Docker soketine erişimi olan her yerde olduğu gibi ana makinede kök yetkisi elde edebilir. Docker soke­tini yalnız yönetici hesabı ve güvenilir uygulamalarla paylaşın.
- Yedekler ve bulut kimlik bilgileri Alcove dışındaki sistemlerdir; bunların güvenliği ilgili araca (Backrest/restic/rclone) aittir.

## Güvenlik değişikliği akışı

- Duyarlı dosyalar (`auth.go`, `forward_auth.go`, `security_center.go`, `files/zip.go`, `internal/cloud/*`) değiştiğinde `make test` (race) ve ilgili testler koşulmalıdır.
- Sır değerleri loglara ve hata mesajlarına yazılmaz; testlerde sabit gerçek parola kullanılmaz.
- Güvenlik özeti ve son tarama sonuçları sürüm notlarında duyurulur; açık bildirimi için yukarıdaki adımı izleyin.
