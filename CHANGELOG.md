# Alcove — Sürüm Notları

Alcove’un yayımlanan sürümlerindeki değişiklikler.

## v0.1.52 — Yedek geri yükleme

- Sistem kurulum betiği yedek geri yükleme için Restic paketini kurmayı dener. `--no-restic` bu adımı atlar.
- Depodaki Dockerfile ile derlenen imaj Restic içerir. Backrest ve VNC ayrı kurulur.
- [Kurulum](docs/INSTALL.md) ve [yedekleme](docs/BACKUP.md) rehberleri güncellendi.

## v0.1.51 — 26 Aralık 2026 — İlk halka açık ön sürüm

**Alcove** ilk kez herkese açık: ev sunucunuz için tek ikili, sıfır bağımlılıklı cam masaüstü.

### Öne çıkanlar

- **Cam masaüstü:** Sürüklenebilir/yapışabilen/bölünebilen pencereler, ortada komut araması, canlı sistem widget'ları, dock, tema stüdyosu (16 hazır profil, açık/koyu/sistem, 16 vurgu rengi, 16 duvar kağıdı ve cam ince ayarları).
- **Alcove kimliği:** Tam logo paketi — kemer ve üç sütunlu uygulama simgesi, şeffaf/tek renk işaretler, koyu/açık wordmark’lar, 16–1024 PNG, `favicon.ico`, maskable PWA, apple-touch; üst çubuk ve Hakkında aynı marka işaretini kullanır.
- **Dosyalar:** Hızlı Erişim, sürükle-bırak, dosya türü simgeleri, resim/PDF/video/ses/ofis belgesi önizlemesi, metin düzenleyici.
- **Paylaşım:** Kısa link, parola/süre/indirme sınırı ve gömülü QR üretimi.
- **Bulut:** `rclone` + OpenList ile bulut bağlantıları; ekransız sihirbaz.
- **Uygulama Mağazası:** 27 yerleşik şablon ve üç topluluk kataloğu (**CasaOS / Umbrel / Runtipi**); kaynak adı kartlarda ve kaynak seçicide görünür, aynı uygulamanın sürümleri karşılaştırılır, kurulum öncesi tarif/port denetimi yapılır. Kaynak yönetimi tek noktadadır: üstteki **Kaynaklar** sekmesi.
- **Terminal ve Uzak Masaüstü:** PTY tabanlı web terminali, kayıtlı SSH kısayolları, VNC köprüsü.
- **Docker Studio:** Konteyner yaşam döngüsü, log/incele, Compose Stack editörü, imaj/volume/ağ yönetimi.
- **Bakım ve Güncelleme Merkezleri:** Sistem paketleri, Alcove sürümü, imaj güncellemeleri, mağaza güncellemeleri; Backrest/Restic yedek kapsamı görünürlüğü ve ayar dışa/içe aktarma.
- **Güvenlik:** Tek kullanımlık setup anahtarı, PBKDF2 parolalar, oturum kilidi, host-only çerez, forward-auth kapısı, dosya kökü hapsinde `openat2` tabanlı disk yardımcısı.
- **Ayarlar → Hakkında:** Sürüm, geliştirici, destek e-postası ve lisans bilgisi; mobilde özellik çipleri sıkılaştırıldı, Yedekleme Uzak Erişim'in yanında.
- **Kullanıcılar / profiller:** 24 hazır avatar seçeneği (11 gradyan simge + 12 hayvan emojisi + baş harfler), 6×4 ızgara; yeni Gün Işığı, Ay Işığı, Palet, Tekboynuz ve Kaplumbağa.
- **Ayarlar → Bağlantılar:** Mobilde ters proxy eşleme satırları dikey ve sola hizalı; hedef `host:port` bölünmeden okunur.
- **Bakım Merkezi:** Sekmeler dar ekranda tek satır; Hakkında çipleri taşmaz.
- **Çok dillilik:** Türkçe ve İngilizce arayüz.

### Güvenlik ve kalite

- 31 güvenlik bulgusu + 21 ek aday kapatıldı; oturum/çerez ayrımı, dışlama ve symlink kaçakları, dosya yükleme sınırları, komut ortamı sızıntıları ve indirme doğrulamaları sıkılaştırıldı.
- Dockerfile imajları digest ile sabitlendi, container kök olmayan kullanıcıyla çalışır; CI action'ları SHA ile pinlendi.
- Kurulum betiği Alcove, rclone `v1.76.1` ve Trivy 0.77.0 indirmelerini SHA-256 ile doğrular; sabit sürüm/özet kullanır.
- `go vet`, `go test -race ./...` ve Node testleri yeşil; Go araç zinciri 1.26.12.

### Kurulum

```bash
curl -fsSL https://raw.githubusercontent.com/akdrhmz/alcove/main/install.sh | bash
```

İlk yönetici hesabı, kurulum çıktısındaki tek kullanımlık setup anahtarıyla oluşturulur. Ayrıntı: [docs/INSTALL.md](docs/INSTALL.md) · [docs/FAQ.md](docs/FAQ.md)

### Lisans

AGPL-3.0-or-later. Copyright (C) 2026 Kadir Hamza.
