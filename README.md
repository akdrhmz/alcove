# Alcove

**Ev sunucunuz için tek ikili, sıfır bağımlılıklı cam masaüstü.** Docker / Podman konteynerleri, uygulama mağazası, dosyalar, bulut sürücüleri, terminal, uzak masaüstü ve yedekleme tek bir tarayıcı çalışma alanında toplanır.

[Kurulum](docs/INSTALL.md) · [Sorun giderme](docs/TROUBLESHOOTING.md) · [Güvenlik](docs/SECURITY.md) · [Yedekleme](docs/BACKUP.md) · [SSS](docs/FAQ.md) · [Katkı](CONTRIBUTING.md) · [Değişiklik günlüğü](CHANGELOG.md)

> **Sürüm:** `v0.1.56` (ön sürüm serisi) · **Lisans:** [AGPL-3.0-or-later](./LICENSE) · **Mimari:** Saf Go 1.26.12 standart kütüphanesi (`0` harici Go paketi, `0` npm bağımlılığı, derleme adımı yok) · **İkili boyutu:** ~15 MB (`CGO_ENABLED=0`, gömülü `xterm.js` + `noVNC` dahil)

---

## Neden Alcove?

- **Tek ikili, sıfır bağımlılık:** Kur, çalıştır, yedekle — tek dosya. Arka uç tamamen Go standart kütüphanesi; npm, bundler veya harici Go paketi yok.
- **Masaüstü hissi:** Uygulamalar, dosyalar, terminal ve uzak masaüstü; sürüklenip yapıştırılabilen, ikiye bölünebilen pencerelerle tek cam çalışma alanında açılır.
- **Topluluk katalogları tek rafta:** CasaOS, Umbrel ve Runtipi'nin herkese açık uygulama katalogları aynı mağazada aranır ve karşılaştırılır; kaynak adı her kartta ve seçicide görünür. 27 yerleşik şablonla birlikte kurulum öncesi tarif denetlenir.
- **Ters vekiliniz sizde kalır:** Nginx Proxy Manager, Caddy veya Traefik'in önüne geçmez; TLS ve alan adı sizin kontrolünüzdedir. İstenirse `forward-auth` kapısıyla SSO eklenir.
- **Açık lisans:** AGPL-3.0-or-later; testler ve güvenlik taramaları açık.

---

## Öne Çıkan Özellikler

### 1. Cam Masaüstü, Pencereler ve Tema Stüdyosu
- **Masaüstü:** Tam ekran duvar kağıdı, ortada `⌘K` arama, canlı CPU/RAM/Depolama/Ağ widget'ları, squircle uygulama simgeleri, durdurulmuş servisler şeridi ve yüzen cam Dock.
- **Düzenleme modu:** Widget'ları ve uygulama simgelerini sürükle-bırak ile sırala, tek tek gizle/geri getir, **simge boyutunu Küçük / Normal / Büyük** seç.
- **Pencere yönetimi:** Pencereyi sürükle, ekran kenarına bırakınca yapış (snap önizlemesi), 50/50 yan yana **Bölünmüş Görünüm**, tam ekran, Dock'tan simge durumuna küçültme (Terminal ve VNC arka planda canlı kalır), katmanlı `Esc` ile kapatma.
- **Dock:** Alt / Sol / Sağ konum, kompakt mod, tam ekranda otomatik gizleme (fare kenara gelince görünür) veya pencereyle bitişik ray.
- **Üst çubuk:** Uygulama menüsü, etkileşimli saat ve takvim, canlı CPU/RAM/sıcaklık, **İşlem ve İlerleme Merkezi**, bildirimler, hızlı kontrol merkezi, kilit ve çıkış.
- **Tema:** 16 hazır profil (*Midnight Aurora, Emerald Forest, Sunset Lounge, Orchid Mist, Desert Sky* vb.; 8 koyu / 8 açık), açık/koyu/sistem tema, 16 vurgu rengi (8+8 ızgara), 16 duvar kağıdı + kendi görselin, cam bulanıklığı/opaklığı/karartma ayarları; hazır profiller bu cam değerlerini de uygular. Arayüz yazı tipi Sistem / Mono (IBM Plex Mono) / Serif ile seçilebilir; açık temada üst çubuk ve rozetler tema değişkenlerini kullanır.
- **Sağ tık menüleri:** Masaüstü, simgeler, widget'lar, dosyalar ve kenar çubuğunda Alcove'un kendi menüsü açılır; tarayıcı menüsü hiçbir yerde çıkmaz, anlamsız yerlerde hiçbir menü açılmaz.

### 2. Dosyalar (dahili dosya yöneticisi)
- **Gezinti:** Dolphin tarzı sol **Hızlı Erişim**. *Yerler* bölümü sürükleyerek sıralanabilir, eklenip gizlenebilir ve sağ tıkla yönetilir. *Son Gidilenler*, *Bulut Depolama* ve kapasite çubuklu *Aygıtlar* bölümleri katlanabilir.
- **Bağlı diskler:** Doğrulanmış bağlama noktaları (`Sistem (/)`, `Windows`, `Yedek` …) doğrudan gezilir; diskler ve bulut arasında kopyala/taşı.
- **İşlemler:** Kes / Kopyala / Yapıştır, ad değiştirme, çoklu seçim, toplu silme, `.zip` indirme, `.zip` oluşturma ve paylaşma, zip-slip korumalı arşiv açma, sürükle-bırak yükleme (canlı % ve MB/s ilerlemesiyle). Yükleme çakışmasında **Üzerine Yaz / Atla / Yeniden Adlandır** seçenekleri sunulur; yerel ve bulut yüklemeleri aynı kararı destekler. Yerel silme öğeleri **Geri Dönüşüm Kutusu**’na taşır; kutudaki dosya/klasörler geri yüklenebilir veya onayla kalıcı silinebilir.
- **Önizleme paneli:** Açılıp kapanabilen sağ panelde resim, PDF, video, ses, metin/kod, `.docx/.odt` metni ve `.xlsx/.ods/.csv` tablosu görüntülenir. Satır içi editörde `Ctrl+S` ile kaydedilir.
- **Görünüm:** Gizli `.dot` öğeler (`Ctrl+H`), Ada/Tarihe/Boyuta göre sıralama, ızgara/liste görünümü, **44–96 px simge boyutu kaydırıcısı**. Klasör simgeleri Fluent Glass Twilight biçiminde ve seçili vurgu rengine göre boyanır. Dosya simgeleri Fluent stilinde.
- **Sistem koruması:** `Sistem (/)` salt okunur açılır. Yönetici parolasıyla 10 dakikalığına kilit açılır, oradan silme her seferinde parola ister. `/etc`, `/usr`, `/boot`, `/bin`, `/var`, `/home`, `/root` gibi çekirdek dizinler sunucu tarafında kalıcı olarak `403` ile korunur.

### 3. Paylaşım
- Dosya veya klasör için **10 karakterlik kısa link** (`/s/<token>`) veya özel takma ad. İsteğe bağlı parola, son kullanma tarihi ve indirme sınırı belirlenebilir.
- **Bulut kaynaklı paylaşım:** `rclone` uzak depolamalarındaki (OpenList, OneDrive, Drive vb.) dosya ve klasörler de aynı bağlantı türüyle paylaşılır. Klasörlerde tek tek indirme ve canlı `.zip` akışı `rclone cat` ile sunucu üzerinden yapılır; indirme limiti/parola/süre aynı kurallarla uygulanır. Bulut paylaşımları yalnız yönetici tarafından oluşturulur; Dosyalar bulut modunda Paylaş düğmeleri görünür.
- Yerel SVG **QR kod** üretimi (dış servis kullanılmaz). Telefondan Tailscale veya alan adıyla açmak için `public_url` ayarı.
- Klasör paylaşımında tek tek dosya indirme veya canlı `.zip` akışı. Paylaşım sayfası Alcove'un tema, vurgu rengi, cam ve duvar kağıdı ayarlarına uyar.

### 4. Bulut Depolama (`rclone` + OpenList)
- **Tek tık `rclone` kurulumu:** Root gerekmeden `<DATA_DIR>/bin/rclone` altına sabitlenmiş sürüm (v1.76.1) resmi statik arşivden indirilir; SHA-256 özeti doğrulanmadan kurulum yapılmaz.
- **Ekransız OAuth sihirbazı:** Google Drive, OneDrive, Dropbox, Yandex Disk ve pCloud, terminale girmeden doğrudan tarayıcıdan bağlanır (Raspberry Pi gibi ekransız sunucular için).
- **OpenList / AList:** MEGA, MediaFire, GitHub ve diğer bulutlar tek WebDAV bağlantısıyla eklenir. FUSE gerektirmez; dosyalar Dosyalar uygulamasında yerel diskler gibi gezilir, yüklenir ve kopyalanır.

### 5. Terminal ve Uzak Erişim
- **Gerçek terminal:** WebSocket üzerinden çalışan bir PTY kabuğu, gömülü `xterm.js` (truecolor). Ana makine kabuğu veya konteyner içi `docker exec` seçilebilir. Kayıtlı **SSH kısayolları**, yazı boyutu ve Ctrl+C düğmesi var. `ALCOVE_ENABLE_TERMINAL=false` ile tamamen kapatılabilir. Terminal ve VNC/Webtop bağlantıları **Ayrı Pencere**'de açılabilir; açılır pencere engellenirse aynı sekmede açma yolu/uyarısı gösterilir.
- **Uzak masaüstü:** Dahili Go WebSocket↔TCP **VNC köprüsü** + gömülü `noVNC`. Kurulu sistemin kendi masaüstü (`127.0.0.1:5900/5901`) otomatik algılanır; başka VNC sunucuları da eklenip düzenlenebilir. Webtop, KasmVNC ve Apache Guacamole (SSH/RDP/VNC) şablonları mağazada hazır. Ayrı pencerede açma engellenirse kullanıcıya bilgi verilir ve aynı sekmede açma/bağlantı yedek yolu kullanılır.

### 6. Widget'lar, Görevler ve Güvenlik
- **Güvenlik Merkezi (yönetici):** Alt bardaki kalkan düğmesi, masaüstü simgesi veya Hızlı Arama ile açılır. Tek tıkla sistem geneli tarama: ana makine paket açıkları (Trivy kök dosya sistemi, dpkg durumu), çalışan konteyner imajlarının işletim sistemi paketleri, `ss` ile açık portlar (tüm arayüzler / özel ağ / Tailscale / yalnız yerel), yapılandırma ve hesap denetimi. 0–100 risk puanı, önem dağılımı, tarama geçmişi trendi, filtrelenebilir CVE listesi, imaj kartları, port tablosu ve sistem/denetim sekmeleri; rapor `data/security/report.json` dosyasında kalıcıdır. `GET /api/security/report`, `POST /api/security/scan` yalnız yöneticiye açıktır; tarama yalnız okuma yapar. Ana makine taraması Debian/Ubuntu dpkg durumunu kullanır; imaj taraması yalnız işletim sistemi paketlerini kapsar (npm/pip kütüphaneleri kapsam dışıdır). İlk tarama Trivy veritabanını indirdiği için uzun sürebilir; port listesi güvenlik duvarı kurallarını tek başına kanıtlamaz. Açık kartları düzeltilebilir CVE'lerde **Güncelleme var** rozeti ve açılışta yapılacak paket/imaj güncellemesini (hedef sürüm ve ilgili konteyner), düzeltmesi olmayanlarda **Düzeltme yok** açıklamasını gösterir; açık detaylar arka plan yenilemesinde kapanmaz. Önem filtreleri mobilde Bilinmiyor dahil tek satırda kalır.
- **Bakım Merkezi (yönetici):** Ayarlar → Bakım Merkezi; **Yedek & Geri Dönüş** (Backrest/Restic snapshot ve kapsam eşlemesi, eksik veriler, DB uyarısı, parola ve boş ayrı hedefle `restic restore --verify`, son başarılı geri yükleme tarihi), **Güncellemeler** (katalog/registry digest, etkilenen servisler, yedek kontrolü, "Yalnız bildir", güncelleme sonrası sağlık), **Güvenlik** (OS güvenlik güncellemeleri/reboot, isteğe bağlı Trivy JSON raporları, yapılandırma ve hesap bulguları + düzeltme/doğrulama), **Git Compose** (GitHub/GitLab/Gitea bağlantısı, yerel/depo/uygulanan farkı, gizli değer maskeleme, güvenli uygulama ve geri dönüş) ve **Kaynaklar** (Backrest URL veya restic repo; ekle/düzenle/test/kaldır, parola yanıtlarda dönmez). Masaüstünde sayaçlı sekmeler, iki sütun uygulama ızgarası; mobilde tek sütun. Hiçbir bulgu kendiliğinden güncelleme başlatmaz. `ALCOVE_BACKREST_URL`, `ALCOVE_TRIVY_DIR`, `ALCOVE_RESTIC_BIN` ile yapılandırılır; kaynaklar `data/maintenance-sources.json` dosyasında tutulur.
- **Uygulama widget'ları:** Uptime Kuma, AdGuard Home, Jellyfin, qBittorrent, özel JSON API ve Hızlı Notlar. Veriler sunucu tarafında vekil üzerinden çekilir; gizli anahtarlar tarayıcıya gönderilmez.
- **İşlem Merkezi:** Mağaza kurulumu, güncelleme, arşiv ve yükleme işleri canlı ilerlemeyle takip edilir.
- **Oturum:** Belirli bir süre işlem yapılmazsa **otomatik kilit ekranı** açılır (`Alt+L` ile elle de kilitlenebilir). Kilit durumu oturumda saklanır ve sayfa yenilense bile parola ile açılması gerekir. **Tüm cihazlardan çıkış** seçeneği var. GitHub Releases üzerinden güncelleme kontrolü yapılır.
- **Hesap kurtarma:** Kurulumda bir kez gösterilen 8 tek kullanımlık kod (yalnız tuzlu SHA-256 özetleri saklanır); girişte **Parolamı unuttum** ile sıfırlama; Ayarlar → Güvenlik & Sistem'te etkin kod sayısı ve **Kodları yenile**. Sunucuda `alcove auth reset --user <ad> --password-stdin [--data-dir <dizin>]` (servis durdurulmuşken) parolayı sıfırlar, tüm oturumları kapatır ve yeni kodları terminale basar. Eski kurulumlarda kodlar Ayarlar'dan yenilenerek üretilir.
- **Aile modu & kullanıcı yönetimi:** Yönetici tek ekrandan sınırlı aile üyeleri ekler; kullanıcı başına klasör erişimi ve ana ekranda görünecek uygulamalar atanır. Üyeler yalnız kendi atanmış klasörlerini ve uygulamalarını görür; sistem diskleri, bulut, terminal, Docker Studio, yedek dışa aktarma, aygıt yönetimi ve kullanıcı yönetimi yalnız yöneticidedir. Klasör izinleri sunucuda uygulanır, sembolik bağlantı hedefleri de denetlenir; üye yalnız kendi paylaşımlarını görür/siler. Askıya alma, parola sıfırlama, oturum kapatma ve silme anında etkilidir. Üyelerin görünüm tercihleri ayrı saklanır. Kullanıcılar panelindeki kendi hesabında **Hesabım** sekmesi (profil, 11 gradyan simge + 12 hayvan emojisi avatar — baş harflerle 24 seçenek, 256 px yükleme, oturum özeti) ve sadeleştirilmiş klasör izin ağacı (seçim özeti/etiketler, varsayılan kapalı dallar) bulunur.
- **Mevcut ters vekille uyum ve SSO kapısı:** Alcove mevcut NPM, Caddy veya Traefik kurulumunun önüne geçmez; dış kapı olarak kalırlar. İstenirse ters vekil `auth_request` ile Alcove `forward-auth` kapısına bağlanabilir: tarayıcı Alcove giriş ekranına `rd` ile döner, API istekleri 401 alır. `ALCOVE_COOKIE_DOMAIN=.example.com` ile oturum aynı üst alan adındaki alt alanlarda paylaşılabilir; uygulamaların kendi girişleri ve mevcut ters vekil rotaları değişmez. Aile üyeliği Alcove görünürlüğünü yönetir; uygulamanın kendi hesabını ya da ters vekil rotasını silmez.

### 7. Uygulama Mağazası
- **Keşfet:** Uygulamanın adını bilmiyorsan bir ihtiyaç seç veya “fotoğraflarımı saklamak istiyorum” gibi bir örnekle ara. Yerleşik kartlarda ilk adımı incele. Gelişmiş ayarlardan Compose tanımına ulaş.
- **Kurulu:** Mağazadan eklediğin projeyi kendi verdiğin adla ara. **Yenile** ile durumu tekrar oku. **Başlat**, durmuş konteynerleri yeniden oluşturmadan çalıştırır. **Yönet** tanımı açar. **Başka kopya** güncelleme değildir. Haricî Compose projeleri yalnız ad, servis, dizin, imaj veya etiket eşleşmesiyle **Kurulu adayı** olarak gösterilir; kullanıcı **Bağla…** ile onaylamadan sahiplik/veri devralınmaz.
- **Görünümler ve sınıflandırma:** **Keşfet**, **Kurulu**, **Güncellemeler** ve **Kaynaklar** görünümleri; kurulum önizlemesinde `Hazır / Bilgi gerekli / Elle düzenle / Uyumsuz` durum etiketi.
- **Kolay kurulum:** Bilinen web portu çakışmasında başka bir port seçebilirsin. Yerleşik Immich şablonunda veritabanı parolası kurulum sırasında üretilir; Compose dosyasında düz metindir. Dosya ve yedek erişimini sınırla.
- **Sınırlar:** Katalog sayısı uyumluluk garantisi değildir. İmajları indirmek için ağ gerekebilir. Yeni kurulum aynı adlı proje veya taslağın yerini alamaz. Mevcut tanımı Docker Studio’dan düzenle.
- **Önerilen (27 Yerleşik):** Adlandırılmış Docker volume kullanan TR/EN şablonlar (*AdGuard Home, Jellyfin, Immich, Paperless-ngx, Vaultwarden, Stirling-PDF, Uptime Kuma, Navidrome, Open WebUI, n8n, Memos, Actual Budget, Beszel, FileBrowser, Syncthing, Home Assistant, Nginx Proxy Manager, Dozzle, qBittorrent, FreshRSS, IT-Tools, Portainer CE, Homepage, Nextcloud, Webtop, Guacamole, OpenList*).
- **Topluluk katalogları:** Üç topluluk kataloğu — **CasaOS**, **Umbrel** ve **Runtipi**. Kaynak adı mağaza kartlarında, kaynak seçicide ve kurulum önizlemesinde görünür; tarifler ilgili projelerin herkese açık uygulama listelerinden alınır. Alcove bu projelerden bağımsızdır; adlar yalnızca kaynağı belirtmek için kullanılır. **Tümü** görünümünde eşleşen paketleri aynı kartta karşılaştır veya her kaynağı ayrı gez. Kurmadan önce Compose içindeki bağlantıları, klasörleri ve izinleri incele.
- **URL'den Compose İçe Aktar:** `docker-compose.yml` bağlantısını yapıştır; SSRF korumasıyla indirilir, düzenlenip başlatılır.

### 8. Docker Studio ve Sistem
- **Docker Studio:** Konteyner yaşam döngüsü, isteğe bağlı canlı CPU/RAM ölçümü, Hızlı Konteyner Sihirbazı, canlı log, gizli değer maskeli İncele, Compose Stack editörü, İmaj/Volume/Ağ yönetimi.
- **Compose:** “Taslağı Kaydet” etkin dosyayı değiştirmez. Taslağı uygulamak için “Düzenle → Kaydet & Başlat” kullan. Başlatma başarısızsa taslak saklanır; konteynerlerdeki değişiklikler otomatik geri alınmaz.
- **Sistem & Yedekleme:** Tarihsel CPU/RAM grafikleri, kopyalanabilir LAN/Tailscale IP listesi, yayınlanan port haritası, JSON ayar/kısayol dışa aktarma ve geri yükleme. **Yedek kapsamı:** ayarlar, kısayollar ve uzak masaüstü profilleri; uygulama verileri dahil değildir.

---

## Hızlı Başlangıç

### Seçenek 1 — Tek-Satır Kurulum (Linux / Raspberry Pi, Önerilen)

```bash
curl -fsSL https://kadirhamza.com/install.sh | bash
```

**Desteklenen mimariler:** `amd64`, `arm64` (Raspberry Pi 4/5) ve `armv7` (Raspberry Pi 3). Hazır ikili için Go ve Node.js gerekmez.

Kurulum betiği bulut bağlantıları için rclone, güvenlik taramaları için Trivy kurmayı dener. Sistem modunda ayrıca Docker/Compose ve yedek geri yükleme için Restic kurmayı dener. Bunlar Alcove'un temel işlevleri için şart değildir. Kurulum adımlarını `--no-docker`, `--no-rclone`, `--no-trivy` veya `--no-restic` ile ayrı ayrı atlayabilirsiniz. `--user` Docker ve Restic için sistem paketi kurmaz. [Kurulum ve bağımlılıklar](docs/INSTALL.md#özelliklere-göre-bağımlılıklar).

### Seçenek 2 — Docker Compose ile Sunucuda Çalıştır

```bash
git clone https://github.com/akdrhmz/alcove.git
cd alcove
mkdir -p data
ALCOVE_UID=$(id -u) ALCOVE_GID=$(id -g) DOCKER_GID=$(stat -c %g /var/run/docker.sock) docker compose up -d --build
```

`mkdir -p data` veri dizinini kendi kullanıcınızla oluşturur; dizin yoksa Compose artık onu `root` olarak oluşturmaz ve başlamadan hata verir. `ALCOVE_UID`, `ALCOVE_GID` ve `DOCKER_GID` konteyneri ana makine kullanıcısı ve Docker soketi grubuyla eşler. Mevcut `data` dizinine dokunulmaz; eski bir kurulumda `root` tarafından oluşturulduysa, doğru kullanıcıya ait olduğunu ve yazılabildiğini kontrol edin.

Kurulum sonunda servis **yalnız `http://127.0.0.1:8080`** üzerinde dinler; ilk yönetici hesabı ilk başlatmada yazdırılan tek kullanımlık setup anahtarıyla oluşturulur (systemd altında: `sudo journalctl -u alcove` veya kullanıcı modunda `journalctl --user -u alcove`). Başka cihazlardan erişim için TLS sonlandıran ters vekil (Nginx Proxy Manager, Caddy) kullanın — portu doğrudan ağa/dışarıya açmayın. Ayrıntı: [Kurulum](docs/INSTALL.md), [Sorun giderme](docs/TROUBLESHOOTING.md), [Güvenlik](docs/SECURITY.md), [Yedekleme](docs/BACKUP.md).

### Seçenek 3 — Doğrudan Go İkilisi ile (Docker veya Podman)

```bash
make build
./alcove
```

### Seçenek 4 — Docker Olmadan Hemen Dene (Demo Modu)

```bash
make demo
# veya: ALCOVE_DEMO=1 ALCOVE_LISTEN=127.0.0.1:8080 ALCOVE_DATA_DIR=/tmp/alcove-demo-data ALCOVE_FILES_ROOT=/tmp/alcove-demo-files ./alcove
# Tarayıcı: http://localhost:8080 · Bu yerel önizleme public demo için izolasyon sağlamaz.
```

---

## Ortam Değişkenleri

| Değişken | Varsayılan | Açıklama |
|---|---|---|
| `ALCOVE_LISTEN` | `127.0.0.1:8080` | Dinlenecek IP ve port |
| `ALCOVE_DATA_DIR` | `./data` | Hesap, oturum, ayarlar, paylaşımlar, duvar kağıdı, `bin/rclone` |
| `ALCOVE_STACKS_DIR` | `<DATA_DIR>/stacks` | Yönetilen Compose YAML dizini |
| `ALCOVE_FILES_ROOT` | `$HOME` (container'da `/files`) | Dosya yöneticisi güvenli kök dizini |
| `ALCOVE_DOCKER_SOCKET` | Otomatik algılama | Docker veya Podman Unix soketi |
| `ALCOVE_ENABLE_TERMINAL` | `true` | `false` yapılırsa PTY terminal ve exec API'si kapatılır; demo modunda her zaman kapalı |
| `ALCOVE_FORWARD_AUTH` | `false` | `1`/`true` yapılırsa ters vekil `auth_request` için `GET /api/auth/forward-auth` uç noktası açılır (`alcove_sso` oturum çerezi veya HTTP Basic doğrulaması) |
| `ALCOVE_COOKIE_DOMAIN` | boş (host-only) | Oturum ve `alcove_sso` çerezlerini üst alan adındaki alt alanlarla paylaşmak için etki alanı (ör. `.example.com`) |
| `ALCOVE_BACKREST_URL` | boş | İsteğe bağlı Backrest adresi (ör. `http://127.0.0.1:9898`). Doğrudan Restic kaynağını kullanmak için gerekmez. |
| `ALCOVE_TRIVY_DIR` | `<DATA_DIR>/security/trivy` | Güvenlik Merkezi Trivy önbellek dizini; eski JSON raporları da buradan okunur |
| `ALCOVE_TRIVY_BIN` | `trivy` (`PATH` veya sistem yolları) | Güvenlik Merkezi taramasında kullanılan Trivy ikilisi (`ALCOVE_FILES_ROOT` içindeki ikililer güvenlik nedeniyle reddedilir) |
| `ALCOVE_RESTIC_BIN` | `restic` | Restic depolarını listelemek ve dosya geri yüklemek için kullanılan ikili. Başka konumdaysa servise mutlak yol verin. |
| `ALCOVE_DEMO` | `false` | `1` yapıldığında örnek verilerle önizleme modunda açılır |
| `ALCOVE_TRUSTED_PROXIES` | `127.0.0.0/8,::1/128` | `X-Forwarded-For` yalnız bu IP/CIDR listesindeki vekillerden kabul edilir; NPM/Docker ağı ayrıca eklenmeli |

---

## Belgeler ve Geliştirme

- [**ARCHITECTURE.md**](./ARCHITECTURE.md) — Paket yapısı, API haritası, sıfır bağımlılık ilkesi, güvenlik kuralları ve **ASLA YAPMA** listesi.
- [**DESIGN_SYSTEM.md**](./DESIGN_SYSTEM.md) — Tasarım token'ları, simge sistemi, etkileşim kalıpları ve görsel ilkeler.
- [**CONTRIBUTING.md**](./CONTRIBUTING.md) — Yerel geliştirme, test komutları ve katkı akışı.
- [**CHANGELOG.md**](./CHANGELOG.md) — Sürüm notları.
- [**docs/INSTALL.md**](./docs/INSTALL.md) · [**TROUBLESHOOTING.md**](./docs/TROUBLESHOOTING.md) · [**SECURITY.md**](./docs/SECURITY.md) · [**BACKUP.md**](./docs/BACKUP.md) · [**FAQ.md**](./docs/FAQ.md)

## Destek ve Geri Bildirim

- **E-posta:** support@kadirhamza.com
- **Web:** [kadirhamza.com](https://kadirhamza.com)
- **Hata / öneri:** GitHub Issues veya e-posta.

Güvenlik açıkları için [SECURITY.md](docs/SECURITY.md) içindeki bildirim adımını izleyin.

## Lisans

Alcove, [GNU Affero General Public License v3.0 or later](./LICENSE) (**AGPL-3.0-or-later**) ile lisanslanmıştır.

Bu programı dağıtırsanız ya da değiştirilmiş bir sürümünü ağ üzerinden başkalarına sunarsanız (SaaS/hosting dahil), kaynak kodunu aynı lisansla paylaşmak zorundasınız.

Copyright (C) 2026 Kadir Hamza
