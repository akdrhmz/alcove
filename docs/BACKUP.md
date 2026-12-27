# Yedekleme ve Geri Dönüş (Backrest / Restic)

Alcove ayarlarını ve uygulama verilerini ayrı ayrı yedekleyin:

| Yol | İçerik |
|---|---|
| `ALCOVE_DATA_DIR` (`/var/lib/alcove` veya `~/.local/share/alcove`) | `state.json`, `users/*/settings.json`, `maintenance-sources.json`, `ssh_known_hosts`, `stacks/` (yönetilen compose dosyaları) |
| `ALCOVE_STACKS_DIR` (varsa ayrı) | Uygulama compose dosyaları |
| Uygulama verileri (volume'lar, `./data`, fotoğraf/müzik klasörleri) | Konteynerlerin gerçek verisi |

**Gerekenler:** Doğrudan Restic deposunu listelemek veya dosya geri yüklemek için `restic` gerekir. Backrest'in listesini görmek için yerel Restic gerekmez. Backrest yedeğinden dosya geri yüklemek için gerekir. Sistem kurulumu Restic'i kurmayı dener. Compose imajı Restic içerir. Kullanıcı modunda veya `--no-restic` ile kurduysanız, Restic'i ayrıca kurun. Ayrıntılar: [Kurulum](INSTALL.md#özelliklere-göre-bağımlılıklar).

## 1. İsteğe bağlı: Backrest'i konteyner olarak kur

Mevcut bir Restic deponuz varsa Backrest kurmadan 3. adıma geçin. Alcove içinde kısa Backrest rehberi **Ayarlar → Bakım Merkezi → Kaynaklar** bölümündedir.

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

Backrest olmadan **Kaynak ekle → Restic** seçin. Yedek deponun adresini ve parolasını girin. Restic varsayılan arama yolunda değilse Alcove servisine `ALCOVE_RESTIC_BIN=/tam/yol/restic` verin. Alcove konteynerdeyse depo ve hedef yoluna konteyner içinden erişebilmelidir. Backrest'i de konteynerde çalıştırıyorsanız Alcove'dan erişilen ağ adresini kullanın. `127.0.0.1` başka bir konteyneri göstermez.

## 4. Tutarlılık: veritabanları

Çalışan bir PostgreSQL/MySQL/SQLite verisi dosya kopyasıyla yedeklenirse bozuk olabilir. Seçenekler:

- Uygulamanın kendi dışa aktarması (`pg_dump`, `mysqldump`, `sqlite3 .backup`) → çıktıyı yedek kapsamına alın.
- Ya da yedek öncesi uygulamayı kısa süre durdurup (`docker compose stop <servis>`) sonra devam ettirin.

Alcove Bakım Merkezi, uygulama kartlarında veritabanı uyarısını gösterir; "yalnızca dosya kopyası" yeterli kanıt değildir.

## 5. Geri dönüş provası (zorunlu)

Yedek, geri yüklenemediği sürece yedek değildir:

```bash
# Restic deposunun adresini girin. Parolayı Restic isteyince girin.
read -r -p 'Restic deposu: ' repo
restic -r "$repo" ls latest
hedef=$(mktemp -d)
# /alcove-data, yukarıdaki Backrest örneğindeki snapshot yoludur.
restic -r "$repo" restore latest --target "$hedef" --verify --include /alcove-data
```

Snapshot'ta yol farklıysa `restic ls` çıktısındaki yolu kullanın. Örnek Backrest düzeninde dosyalar `$hedef/alcove-data` altında çıkar. `state.json`, kullanıcı ayarları ve bir stack dosyasını kontrol edin. Çalışan veri dizininin üzerine doğrudan geri yüklemeyin. Gerçek geri dönüşte servisi durdurun, mevcut veri dizininin bir kopyasını tutun ve doğruladığınız dosyaları doğru sahiplikle veri dizinine taşıyın.

Geri yükleme sonrası ayar dosyası yazılamazsa Alcove değişikliği geri alır ve API hatası döndürür; sessiz yarım durum bırakmaz.

## 6. Sıklık önerisi

- **Günlük**: Alcove veri dizini (`state.json`, ayarlar, stack dosyaları) — küçüktür.
- **Haftalık**: uygulama verileri (fotoğraf, belge, medya), tutarlı DB dökümleri ile.
- **Aylık**: repo bütünlük kontrolü (`restic check`) ve offsite kopya doğrulaması.
