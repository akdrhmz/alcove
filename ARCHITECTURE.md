# Alcove — Mimari ve Güvenlik Rehberi

Bu belge Alcove'un teknik mimarisini, veri akışını, güvenlik değişmezlerini (invariants) ve gelecekteki geliştirmelerde **kesinlikle bozulmaması gereken kuralları** tanımlar.

---

## 1. Temel Mimari Felsefe: Sade Mühendislik

Alcove, aşırı mühendislikten ve gereksiz bağımlılıklardan kaçınan sade bir mimariyle kuruldu:

1. **Sıfır Harici Bağımlılık (`go.mod` = 0 third-party):** Yalnızca Go standart kütüphanesi (`net/http`, `crypto/pbkdf2`, `embed`, `syscall`). Harici ORM, ağır web framework, npm/Webpack/Vite derleme zinciri yok.
2. **Tek Statik İkili (~12 MB):** Web arayüzü (gömülü `xterm.js` ve `noVNC` dahil) `//go:embed all:web` ile doğrudan Go ikilisine gömülür; `CGO_ENABLED=0` ile Linux `amd64` ve `arm64` için saniyeler içinde çevrimdışı derlenir.
3. **Doğrudan Konteyner Motoru:** `/var/run/docker.sock`, `/run/docker.sock` ve `/run/podman/podman.sock` soketleriyle doğrudan Unix soket HTTP üzerinden konuşur — arada Portainer, proxy veya sahte executor katmanı yoktur.
4. **Tek Komutla Çalışır:** Zorunlu manuel TLS, CLI kurulum sihirbazı veya harici DB kurulumu istemez; ilk açılışta tarayıcıdan yönetici hesabı oluşturur.

---

## 2. Paket Haritası

```text
alcove/
├── cmd/alcove/
│   ├── main.go                 # Giriş noktası, -healthcheck, //go:embed all:web, graceful shutdown
│   └── web/                    # Derleme adımı YOK — tarayıcıya olduğu gibi gider
│       ├── index.html          # SPA kabuğu + duvar kağıdı katmanları (?v=pkgNN önbellek kırıcı)
│       ├── app.css             # Tüm tasarım tokenları, cam OS stilleri, simge/sidebar/pencere stilleri
│       ├── app.js              # Uygulama kabuğu, kimlik, render ve ortak olaylar
│       ├── state.js            # Durum, geçici UI durumu, temel yardımcılar
│       ├── desktop.js          # Masaüstü, pencereler, widget ve yoklama
│       ├── files.js / cloud.js # Dosyalar, önizleme, paylaşım ve bulut
│       ├── store.js / docker.js# Mağaza, kurulum, Docker Studio ve sistem
│       ├── remote.js           # Terminal ve VNC
│       ├── settings.js         # Kullanıcı tercihleri ve ayarlar
│       ├── icons.js            # Çizgi SVG ikonlar + Fluent klasör/dosya simgeleri (fileVisualIcon)
│       ├── discovery.js        # Mağaza keşif/eşleştirme mantığı (tests/kesif.test.mjs)
│       ├── qr.js               # ISO/IEC 18004 SVG QR üretici (tests/qr.test.mjs)
│       └── vendor/             # Kopyalanmış, sürümü sabit üçüncü taraf JS (npm yok)
│           ├── xterm/          # xterm.js 5.5.0 + FitAddon 0.10.0
│           └── novnc/          # noVNC 1.5.0 (tek 180 KB ESM ve lisanslar)
├── internal/
│   ├── config/config.go        # Ortam değişkenleri, soket algılama, const Version
│   ├── store/
│   │   ├── store.go            # Atomik 0600+fsync state.json: hesap, oturum, Preferences, kısayol,
│   │   │                       #   VNC/SSH kayıtları, widget'lar, paylaşımlar; normalizePrefs() doğrulama
│   │   └── restore.go          # JSON yedek içe aktarma (hep-ya-hiç)
│   ├── docker/                 # client.go (Unix soket HTTP), compose.go, install.go (kurulum kaydı), link.go
│   ├── system/metrics.go       # /proc & /sys telemetri, disk listesi, sparkline geçmişi
│   ├── catalog/                # catalog.go (27 şablon), community.go (topluluk katalogları + SSRF), version.go
│   ├── files/
│   │   ├── files.go            # Symlink-kilitli kök (Resolve), listeleme, editör, yükleme
│   │   ├── ops.go              # Kopyala/Taşı (diskler arası), CopyTo/MoveTo
│   │   ├── zip.go              # archive/zip akışı, zip-slip korumalı açma
│   │   ├── docx.go             # .docx/.odt metin önizleme (stdlib XML)
│   │   └── sheet.go            # .xlsx/.ods/.csv tablo önizleme (stdlib XML)
│   ├── cloud/
│   │   ├── rclone.go           # FUSE'suz rclone CLI sarmalayıcı (list/copy/upload/mkdir/delete)
│   │   ├── install.go          # Root'suz rclone indirme: downloads.rclone.org → GitHub Releases yedeği
│   │   └── oauth.go            # Ekransız tarayıcı-içi OAuth akışı
│   ├── terminal/
│   │   ├── terminal.go         # Tek seferlik exec API
│   │   └── pty.go              # Saf syscall PTY + WebSocket köprüsü (/api/terminal/ws)
│   ├── ws/ws.go                # Ortak RFC 6455 el sıkışması ve çerçeveler
│   ├── vnc/proxy.go            # Saf Go WebSocket↔TCP VNC köprüsü (/api/vnc/ws)
│   └── server/
│       ├── server.go           # Router, CSP, sistem, tercihler ve yedek
│       ├── auth.go             # Oturum, CSRF, Origin ve rate-limit
│       ├── files.go            # Dosyalar ve sistem diski koruması
│       ├── docker.go           # Docker, Compose ve katalog uçları
│       ├── remote.go           # Terminal ve uzak masaüstü
│       ├── shares.go           # /s/{token} paylaşım sayfası + kısa link, parola, QR, tema eşleme
│       ├── cloud.go            # /api/cloud/* uçları
│       ├── jobs.go             # Canlı iş kuyruğu (/api/jobs)
│       ├── widgets.go          # Uygulama widget vekili + gizli anahtar maskeleme
│       ├── catalog_setup.go    # Mağaza kurulum ön kontrolleri
│       └── link.go             # Haricî proje bağlama
├── third_party/novnc/          # Gömülü noVNC paketinin karşılık gelen kaynakları
├── docs/                       # Kurulum, güvenlik, karşılaştırma ve SSS belgeleri
├── tests/                      # Node.js ve tarayıcı test betikleri (kesif.test.mjs, qr.test.mjs, magaza_test.py)
├── install.sh                  # Linux/RPi tek satır kurulum (systemd, --user, --build, --no-rclone)
├── Dockerfile                  # 2 aşamalı Alpine + docker-cli + docker-cli-compose
├── docker-compose.yml          # Tek komutla canlı kurulum
└── .github/workflows/verify.yml# go vet + go test -race + amd64/arm64 derleme
```

### Ön yüz akışı (`app.js`)

- **Tek durum nesnesi:** `state` (oturum, pencereler, dosyalar, `prefs` …). Kalıcı kullanıcı tercihleri yalnız `state.prefs` içinde tutulur ve `persistPrefs(patch)` ile `PUT /api/prefs` üzerinden kaydedilir.
- **Çizim:** `render()` HTML dizgisi üretir, ardından `bindPageEvents()` ortak ve yalnız görünür pencerelere ait olay bağlayıcılarını çağırır. Canlı `xterm` ve `noVNC` DOM düğümleri yeniden çizimde ayrılıp geri takılır (oturum kopmaz).
- **Yoklama (5 sn):** Pencere açıkken veya düzenleme modunda yalnız üst çubuk güncellenir. Masaüstünde konteyner/kısayol imzası (`desktopAppsSignature`) değişmediyse sadece widget'lar ve saat yamalanır (`patchDesktopTelemetryLive`); tam `render()` yalnız liste değiştiğinde yapılır.
- **Yeni bir tercih eklemek:** (1) `store.Preferences` alanı + `normalizePrefs` sınırı + `DefaultPrefs`, (2) `store_test.go`, (3) `state.js` → `state.prefs` varsayılanı + `settings.js` → `applyPrefs()` normalizasyonu, (4) Ayarlar arayüzü + varsa “Görünümü Sıfırla” listesi.

### API haritası (özet)

| Alan | Uçlar |
|---|---|
| Kimlik | `POST /api/auth/{setup,login,recover,lock,logout,logout-all,password,recovery-codes}`, `GET /api/auth/status` |
| Kullanıcılar (yönetici) | `GET/POST /api/users`, `PATCH/DELETE /api/users/{username}`, `POST /api/users/{username}/{suspend,password,sessions/revoke}` |
| Tercih/Yedek | `GET/PUT /api/prefs` (kullanıcı başına), `GET /api/backup/export`, `POST /api/backup/import`, `GET/POST /api/wallpaper` (yükleme yönetici) |
| Dosyalar | `GET /api/files`, `/download`, `/preview`, `/doc-preview`, `/sheet-preview`, `/places`; `POST /api/files/{upload,mkdir,rename,copy,move,extract,zip-create,zip-download,sys-unlock,sys-lock}`; `PUT /api/files/content`; `DELETE /api/files` |
| Paylaşım | `GET/POST /api/shares`, `DELETE /api/shares/{token}`, `GET/POST /s/{token}`, `GET /s/{token}/bg` |
| Bulut | `GET /api/cloud/{status,remotes,list,download}`, `POST /api/cloud/{install-rclone,remotes,oauth/start,oauth/complete,mkdir,upload,transfer}`, `DELETE /api/cloud/{item,remotes/{name},oauth/{id}}` |
| Terminal/VNC | `GET /api/terminal/{status,ws}`, `POST /api/terminal/exec`, `GET /api/vnc/ws`, `/api/desktops`, `/api/ssh` |
| Widget/İş | `/api/widgets`, `GET /api/widgets/{id}/data`, `GET/DELETE /api/jobs` |
| Docker | `/api/containers/*`, `/api/stacks/*`, `/api/images/*`, `/api/volumes`, `/api/networks`, `/api/catalog/*` |
| Sistem | `GET /api/system`, `GET /api/system/update-check`, `GET /healthz` |

---

## 3. Güvenlik Değişmezleri (ASLA ZAYIFLATMA)

Yeni bir uç nokta veya özellik eklerken aşağıdaki kurallar **zorunludur**:

1. **Parola & Kilitleme (`internal/store/store.go`):**
   - PBKDF2-SHA256 (`310.000` tur) **her zaman `s.mu` kilidinin dışında** çalıştırılır; aksi hâlde tek bir yavaş giriş tüm API isteklerini dondurur.
   - `state.json` bozuksa `Open()` **hata döndürüp başlatmayı durdurur** — asla sessizce `NeedsSetup=true` durumuna düşmez.
   - `ChangePassword()` çağrıldığında mevcut oturum dışındaki **tüm diğer oturumlar iptal edilir**.
   - Durum dosyası daima `0600` izinli geçici dosyaya yazılıp `fsync()` + atomik `os.Rename()` ile değiştirilir.
2. **Kimlik Doğrulama & CSRF (`internal/server/auth.go`):**
   - Oturum çerezi: `HttpOnly`, `SameSite=Lax`, HTTPS arkasında otomatik `Secure`.
   - Tüm yazma istekleri (`POST`, `PUT`, `DELETE`): `s.auth(true, ...)` ile hem `Origin == Host` hem `X-CSRF-Token` doğrular.
   - `POST /api/auth/lock` oturum kilidini atomik durum dosyasında saklar. Kilitli oturum korumalı uçlarda `423 Locked` alır; parola ile giriş yeni oturum oluşturur ve önceki kilitli oturumu kaldırır. Sayfa yenilemede `/api/auth/status` kilit durumunu bildirir.
   - `/api/auth/login`: IP başına 5 dakikada 10 başarısız deneme sonrası `429 Too Many Requests` (bellek sızıntısına karşı kova haritası otomatik budanır).
   - Kurtarma kodları (`internal/store/store.go`): 8 adet 160-bit tek kullanımlık kod; `state.json`'da yalnız 16 baytlık tuz + SHA-256 özeti tutulur, düz metin saklanmaz/loglanmaz. `POST /api/auth/recover` veya Ayarlar'daki `POST /api/auth/recovery-codes` başarılı olduğunda kod tüketilir/yenilenir, tüm oturumlar iptal edilir ve yeni 8 kod üretilir. Giriş sınırlayıcısını paylaşır.
   - Veri kilidi (`internal/store/lock.go`): sunucu `<DATA_DIR>/alcove.lock` üzerinde `flock` tutar; `alcove auth reset --user <ad> --password-stdin [--data-dir <dizin>]` kilidi alamazsa reddeder. Servis durdurulduktan sonra parolayı sıfırlar, tüm oturumları kapatır ve yeni kodları terminale basar; parola komut satırı argümanı olarak kabul edilmez.
3. **Dosya Yöneticisi Kök Kilidi (`internal/files/files.go`):**
   - Her yol `Resolve()` üzerinden geçer ve `filepath.EvalSymlinks` + `filepath.Rel` ile `ALCOVE_FILES_ROOT` dışına symlink veya `..` kaçışı engellenir.
   - `/api/files/download?inline=1` **yalnızca güvenli resim uzantılarını** (`.png/.jpg/.jpeg/.gif/.webp/.avif`) satır içi sunar; `.html`/`.svg` vb. daima `Content-Disposition: attachment` olarak indirilir (Stored XSS engeli).
4. **Topluluk Mağazası & URL İçe Aktarma SSRF Koruması (`internal/catalog/community.go`):**
   - Yalnızca `https://` kabul edilir; DNS çözümlemesiyle loopback, RFC1918 özel ağ ve link-local IP'ler reddedilir.
   - `http.Client.CheckRedirect` her HTTP yönlendirmesinde aynı `validatePublicHTTPS` denetimini tekrarlar (yönlendirmeli SSRF engeli).
5. **Katı CSP (`internal/server/server.go`):**
   - `default-src 'self'; script-src 'self'; img-src 'self' data: blob: https:; frame-src 'self' http: https:; connect-src 'self' ws: wss:`. HTML şablonlarında (`index.html`, `app.js` dizgileri, `shares.go` paylaşım sayfası) **asla inline `onclick=`, `onerror=` veya inline `<script>` yazılmaz**; tüm olaylar `addEventListener` ile bağlanır. Üçüncü taraf JS yalnız `web/vendor/` altından, aynı kökenden yüklenir.
6. **Terminal ve VNC (`internal/terminal/`, `internal/vnc/`):**
   - WebSocket el sıkışması da oturum çerezi + boş olmayan `Origin == Host` denetiminden geçer. Konteyner adı regex ile doğrulanır. `ALCOVE_ENABLE_TERMINAL=false` hem PTY hem exec uçlarını sunucu tarafında kapatır (yalnız düğmeyi gizlemek yetmez).
   - VNC köprüsü yalnızca kayıtlı/algılanmış hedeflere bağlanır; açık TCP vekili değildir.
7. **Sistem diski koruması (`internal/server/files.go`):**
   - `Sistem (/)` bağlaması varsayılan salt okunur. `POST /api/files/sys-unlock` yönetici parolasıyla 10 dakikalık yazma izni verir. `/` üzerinde silme ayrıca `X-Confirm-Password` başlığı ister. Çekirdek dizinler (`/etc`, `/usr`, `/boot`, `/bin`, `/lib`, `/var`, `/home`, `/root`, `/proc`, `/sys`, `/dev` …) kilit açık olsa bile `403` döner. Arayüzde düğme gizlemek koruma sayılmaz; kural sunucudadır.
   - Yanlış parola (`401`) kullanıcıyı Alcove oturumundan düşürmez (`ignoreAuthLogout`).
8. **Paylaşım (`internal/server/shares.go`):**
   - Token'lar `crypto/rand` Base62; parola PBKDF2 ile saklanır; süre/indirme sınırı sunucuda uygulanır. Klasör paylaşımı yalnız paylaşılan kökün altını sunar (aynı `Resolve` kilidi). Duvar kağıdı yalnız geçerli token ile `/s/{token}/bg` üzerinden verilir.
9. **Widget vekili (`internal/server/widgets.go`):**
   - Gizli değerler (`Secret`) istemciye asla düz metin dönmez (`HasSecret` bayrağı). Vekil yanıt boyutu ve süresini sınırlar, farklı kökene yönlendirmede hassas başlıkları temizler ve link-local bağlantıları reddeder.
10. **Bulut (`internal/cloud/`):**
    - rclone yalnız `<DATA_DIR>/bin` altına indirilir; arşiv (80 MiB) ve ikili (120 MiB) boyut sınırı, geçici dosya + atomik `rename`. GitHub yedeği yalnız `https://github.com/` önekli varlık adreslerini kabul eder. rclone yapılandırma dosyası `0600`.
11. **Aile hesapları (`internal/store/users.go`, `internal/server/users.go`):**
    - Tek yönetici hesabı korunur; aile üyeleri `state.Users` altında eklenir. `UserAccessFor` rol/klasör/uygulama görünümünü verir. Dosya erişimi `MemberPathAllowed` ile istek yolu ve symlink hedefi üzerinde ayrı denetlenir; üye yalnız `ALCOVE_FILES_ROOT` altındaki atanmış klasörlere erişebilir. Üye oturumları askıya alınca, silinince veya parola sıfırlanınca düşer. Paylaşım `Owner` alanı üyeyi kendi paylaşımlarıyla sınırlar. `GetPrefsForUser`/`SavePrefsForUser` tercihleri kullanıcıya ayırır. Kullanıcı yönetimi ve yönetici uçları `s.admin` sarmalayıcısı kullanır; üye `GET /api/system` yalnız sade hostname/OS/uptime görür. Ters vekil ayarlarına dokunulmaz; mevcut NPM/Caddy/Traefik ve uygulama girişleri korunur.

---

## 4. "ASLA YAPMA" (Anti-Regresyon Kuralları)

- **ASLA** ağır frontend bundler (Vite/Webpack/React/Svelte + 400 MB `node_modules`) geri getirme — `cmd/alcove/web/` saf ES modülü + CSS olarak anında yüklenmeli ve derleme gerektirmeden çalışmalıdır.
- **ASLA** tek kullanımlık VM kilidi, sahte Docker executor veya `127.0.0.1` zorunlu dinleme kısıtı ekleme.
- **ASLA** yerleşik mağaza şablonlarında göreceli `./data` bind-mount varsayılanı kullanma — Alcove kendisi Docker konteyneri içindeyken host yolunu kırar; daima **adlandırılmış Docker volume** kullan.
- **ASLA** `compose down` başarısızsa ve projede konteyner kalmadığı doğrulanamıyorsa YAML klasörünü silme. Taslağı aynı dizinde `.alcove-draft.yml` olarak tut; `up` başarılı olmadan `docker-compose.yml` dosyasını değiştirme. Bu koruma çalışan servisleri geri almaz.
- **ASLA** `go.mod`'a standart kütüphaneyle 20 satırda çözülebilecek bir iş için harici bağımlılık ekleme. (`.docx/.xlsx` önizleme, QR, PTY, VNC köprüsü, zip ve OAuth stdlib ile yazıldı.)
- **ASLA** 5 saniyelik yoklamada koşulsuz `render()` çağırma — açık menüleri, sürüklemeyi, giriş odağını ve yüklenen logoları sıfırlar. Önce imza karşılaştır, sadece değişen parçayı yamala.
- **ASLA** `vendor/` altındaki kütüphaneleri CDN bağlantısıyla değiştirme; çevrimdışı çalışma ve CSP bozulur. Sürüm yükseltmesi dosyaların bütünüyle değiştirilmesi ve CHANGELOG notuyla yapılır.
- **ASLA** sistem diski veya paylaşım korumasını yalnız arayüzde uygulama; her yetki kararı sunucuda tekrar edilir.

### noVNC paketini yenileme
Karşılık gelen kaynaklar `third_party/novnc/` altında saklanır. Sürüm güncellemesinde lisansları koruyarak, geçici esbuild 0.28.2 ikilisiyle `esbuild third_party/novnc/core/rfb.js --bundle --format=esm --target=es2022 --minify --legal-comments=inline --outfile=cmd/alcove/web/vendor/novnc/rfb.js` çalıştırılır. Normal Go derlemesi ve çalıştırma için paketleyici gerekmez.
