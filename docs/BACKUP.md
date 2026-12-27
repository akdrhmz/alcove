# Yedekleme ve Geri Dönüş (Backrest / Restic)

Alcove verileri **iki yerde** durur ve ikisi de yedek kapsamında olmalıdır:

| Yol | İçerik |
|---|---|
| `ALCOVE_DATA_DIR` (`/var/lib/alcove` veya `~/.local/share/alcove`) | `state.json`, `users/*/settings.json`, `maintenance-sources.json`, `ssh_known_hosts`, `stacks/` (yönetilen compose dosyaları) |
| `ALCOVE_STACKS_DIR` (varsa ayrı) | Uygulama compose dosyaları |
| Uygulama verileri (volume'lar, `./data`, fotoğraf/müzik klasörleri) | Konteynerlerin gerçek verisi |

Bunu iki şey yapmaz: `data/state.json` içindeki oturum/parola alanları (Alcove parolaları salt-özet olarak saklar; kurtarma kodları da özetlenir) geri yüklenebilir, ama **uygulama veritabanı çalışırken kopyalamak** tutarsız yedek üretir (aşağıya bakın).

## 1. Backrest'i konteyner olarak kur

```bash
mkdir -p ~/backrest/{config,data,cache}
docker run -d --name backrest --restart unless-stopped \
  -p 127.0.0.1:9898:9898 \
  -v ~/backrest/config:/config \
  -v ~/backrest/data:/data \
  -v ~/backrest/cache:/cache \
  -v /var/lib/alcove:/alcove-data:ro \
  ghcr.io/garethgeorge/backrest:latest
```

Örnek `/alcove-data` bağlaması Alcove veri dizinini salt okunur görünür kılar. Backrest arayüzü: `http://127.0.0.1:9898` (ilk açılışta kullanıcı/parola belirlenir).

## 2. Depo (repository) ve görev

1. Backrest → **Repositories → Add**: yerel disk (`/data/backrest`), SFTP veya S3. Parolayı güvenli bir yerde saklayın — geri dönüşte gerekir.
2. **Plans → Add**: kaynak olarak `/alcove-data`, stack klasörleri ve uygulama veri klasörleri; zamanlanmış görev (ör. günlük 03:30, haftalık full prune).
3. Retro (saklama): günlük 7, haftalık 4, aylık 6 gibi bir politika seçin; repoyu ikinci bir hedefe kopyalayın (3-2-1 kuralı).

## 3. Alcove'a bağla

Yönetim → **Ayarlar → Bakım Merkezi → Kaynaklar → Kaynak ekle → Backrest**, adres ör. `http://127.0.0.1:9898`, Backrest kullanıcı/parolası. Ya da ortam değişkeni: `ALCOVE_BACKREST_URL=http://127.0.0.1:9898`.

Bakım Merkezi snapshot listesini, kapsam eşlemesini (hangi klasör yedekte yok), veritabanı uyarılarını ve son geri yükleme tarihini gösterir. Kaynak parolaları `data/maintenance-sources.json` içinde 0600 olarak tutulur, API yanıtlarında dönmez.

Restic CLI ile de kullanabilirsiniz: `ALCOVE_RESTIC_BIN` yolunu verin ve kaynak türü olarak **Restic** seçin (repo + parola).

## 4. Tutarlılık: veritabanları

Çalışan bir PostgreSQL/MySQL/SQLite verisi dosya kopyasıyla yedeklenirse bozuk olabilir. Seçenekler:

- Uygulamanın kendi dışa aktarması (`pg_dump`, `mysqldump`, `sqlite3 .backup`) → çıktıyı yedek kapsamına alın.
- Ya da yedek öncesi uygulamayı kısa süre durdurup (`docker compose stop <servis>`) sonra devam ettirin.

Alcove Bakım Merkezi, uygulama kartlarında veritabanı uyarısını gösterir; "yalnızca dosya kopyası" yeterli kanıt değildir.

## 5. Geri dönüş provası (zorunlu)

Yedek, geri yüklenemediği sürece yedek değildir:

```bash
# Ayrı bir hedefe geri yükleme + doğrulama
restic -r <repo> restore latest --target /tmp/restore-test --verify --include /alcove-data
```

Kontrol: `state.json`, `users/<kullanıcı>/settings.json` ve bir stack dosyası açılıyor mu? Sonra Alcove servisini durdurup gerçek geri yükleme:

```bash
systemctl stop alcove
# dizini değiştir (eski haliyle yedekli kalsın)
mv /var/lib/alcove /var/lib/alcove.eski
restic -r <repo> restore latest --target / --include /alcove-data
chown -R <servis-kullanıcısı>:<grubu> /var/lib/alcove   # sistem modunda User= satırındaki kullanıcı
systemctl start alcove
```

Geri yükleme sonrası ayar dosyası yazılamazsa Alcove değişikliği geri alır ve API hatası döndürür; sessiz yarım durum bırakmaz.

## 6. Sıklık önerisi

- **Günlük**: Alcove veri dizini (`state.json`, ayarlar, stack dosyaları) — küçüktür.
- **Haftalık**: uygulama verileri (fotoğraf, belge, medya), tutarlı DB dökümleri ile.
- **Aylık**: repo bütünlük kontrolü (`restic check`) ve offsite kopya doğrulaması.
