# Alcove — Sürüm Notları

Bu dosya public release kanalının değişiklik günlüğüdür. Geliştirme hattının ayrıntılı iç kaydı private depoda tutulur; sürüm yayımlanırken bu dosya depoya `CHANGELOG.md` olarak girer.

## v0.1.67 — 28 Aralık 2026

- **Tam ekran menüsü okunur:** Sağ kenardan açılan dikey panel koyu ve opak; yazılar 13 px ve yüksek kontrastlı.
- **Yer:** Panel artık sağ kenara yapışık, tutamaç hizasında (dikey orta) açılıyor.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.66 — 28 Aralık 2026

- **Tam ekranda çubuk yok:** Masaüstünde tam ekrana geçince üst araç çubuğu gizlenir; sağ kenarda dikey ortada yarı gizli, 4 noktalı küçük bir tutamaç kalır (hover/odakla tam genişler).
- **Tutamaç paneli:** Tıklayınca sağ üstte açılan panelde başlık, Bağlantılar, Tam ekrandan çık, Sığdır, Pano, Ctrl+Alt+Del, Ayrı Pencere, Yeniden bağlan ve Düzenle dikey listelenir; dış tıklama/Escape kapatır.
- **Mobil aynı:** Dokunmatikteki ⋮ menüsü ve düzeni değişmedi.

## v0.1.65 — 28 Aralık 2026

- **Masaüstü VNC çubuğu sadeleşti:** Başlık ve bağlantı adresi tek satırda; adres daha okunur (13 px, ana metin rengi). Araç çubuğu 44 → 32 px.
- **İkincil araçlar `⋯` menüsünde:** Pano, Ctrl+Alt+Del, Ayrı Pencere, Yeniden bağlan ve Düzenle sağdaki menüye taşındı; çubuk dar pencerede de alt satıra taşmıyor.
- **Mobil düzen aynı:** Dokunmatikteki `⋯` menüsü ve düğmeler değişmedi.

## v0.1.64 — 28 Aralık 2026

- **Mobil VNC klavye düğmesi düzeltildi:** Klavye paneli açıkken düğmeye tekrar dokununca panel kapanır; Android klavye açılıp kapanma döngüsü bitti.
- **Güncelleme taraması mağazayı da kapsıyor:** Otomatik tarama ve "Şimdi tara" Alcove sürümü, sistem paketleri ve imajların yanında mağaza uygulama güncellemelerini de tazeler.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.63 — 28 Aralık 2026

- **Kompakt mobil Terminal:** Hedef, durum ve Ctrl+C üstte; diğer araçlar ⋮ menüsünde.
- **Mobil VNC:** ⋮ menüsüne Ayrı Pencere eklendi. Ekran yönü değişirken tam ekran korunuyor.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.62 — 28 Aralık 2026

- **Telefonda daha geniş uzak masaüstü:** Üstte Bağlantılar, bağlantı durumu ve tam ekran düğmesi kaldı. Sık kullanılan klavye ve fare araçları sağ kenarda dikey; diğer seçenekler ⋮ menüsünde.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.61 — 28 Aralık 2026

- **Uzak masaüstü menüsü sadeleşti:** Telefon tam ekranında üç nokta ayrı bir düğme, menü onunla hizalı. Bağlantı adı ve adresi menüyü doldurmuyor; pano ve bağlantı düzenleme tam ekrandan çıkmadan açılıyor.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.60 — 28 Aralık 2026

- **Telefon tam ekranında daha geniş uzak masaüstü:** Üst araç çubuğu tam ekranda gizleniyor; bağlantıya dönüş, sığdırma, tam ekran, fare modu, pano, klavye ve yenileme gibi tüm seçenekler sağ alttaki ⋮ menüsünde toplanıyor.
- **Tam ekranda yazılar okunur:** Açık temada da tam ekran araç yazıları koyu zemin üzerinde net görünüyor.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.59 — 28 Aralık 2026

- **Uzak Masaüstü telefonda tam ekran:** Telefonda "Tam Ekran" düğmesi artık ekranı yataya kilitleyip araç çubuğunu tek satıra indiriyor; 16:9 masaüstü dikey ekranda ince bir şerit gibi kalmıyor, alanı dolduruyor.
- **Yatay telefon yerleşimi:** Telefon yatay tutulduğunda VNC penceresi taşmıyor; bağlantı ekranı pencere içine sığıyor.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.58 — 28 Aralık 2026

- **Hatalar artık gizlenmiyor:** Güncelleme sayacı bir denetim okunamadığında 0 yerine uyarı gösteriyor; sunucuya ulaşılamadığı üst çubukta "Bağlantı koptu" olarak beliriyor; yedek durumunda okunamayan depolar ve eksik kapsam nedeniyle birlikte yazılıyor.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.57 — 28 Aralık 2026

- **Güncelleme Merkezi artık hataları gizlemiyor:** Bir denetim kaynağı okunamazsa başlık "Her şey güncel" göstermiyor; okunamayan bölümler yazılıyor ve rozetler "Okunamadı" oluyor. Kısmi imaj taraması ve otomatik tarama hataları da görünür durumda.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.56 — 28 Aralık 2026

- **Panelden güncelleme engeli görünür oldu:** Bir sürüm varken panelden güncelleme kullanılamıyorsa artık nedeni yazılıyor. Engel kurulum dizini izinlerinden kaynaklanıyorsa "Sorunu Düzelt" düğmesiyle grup/diğer yazma izinleri tek tıkla kaldırılıyor ve "Alcove'u Güncelle" düğmesi açılıyor.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.55 — 28 Aralık 2026

- **Parçalı ve sürdürülebilir yükleme:** Dosya ve bulut yüklemeleri parça parça ilerler; bağlantı kopsa bile kaldığı yerden devam eder. Bulut yüklemeleri birleştirme sonrası arka planda gönderilir.
- **Web terminal kalıcı oturumu:** Bağlantı kopsa ya da pencere kapansa bile kabuk oturumu bir süre yaşar; "Yeniden Bağlan" aynı oturuma kaldığı yerden döner. Ayrı pencerede devralma desteklenir.
- **Uzun işlemler:** Konteyner işlemleri, yığın silme, imaj/hacim temizliği ve yeniden başlatma, tarayıcı bağlantısı kesilse bile tamamlanır.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.54 — 27 Aralık 2026

- **Panelden Alcove güncelleme:** Güncelleme Merkezi'nde yönetici parolasıyla onaylanan "Alcove'u Güncelle" düğmesi eklendi. Yalnız aynı sürüm serisindeki kararlı yamalar, sürüm notundaki uyumluluk işaretiyle ve mimariye göre SHA-256 doğrulanarak kurulur; ayrı kullanıcı servisinde çalışır, sağlık kontrolü başarısız olursa önceki ikili geri yüklenir.
- **Kurulum betiği:** `--user` modunda Trivy güvenlik tarayıcısı dosya kökü dışına, sudo varsa `/usr/local/bin/trivy` konumuna kurulur.
- **İzole demo:** Alcove demo sitesi giriş yapılabilen geçici bir çalışma alanı oldu; tema, vurgu ve hazır duvar kâğıdı seçilebilir, örnek materyallerle dosya kopyalama/taşıma/adlandırma/silme ve önizleme çalışır. Duvar kâğıdı yükleme ve dosya içeriği düzenleme kapalıdır; çıkışta veya 45 dakika hareketsizlikte her şey sıfırlanır.

<!-- alcove-panel-update: patch-compatible -->

## v0.1.53 — 27 Aralık 2026

- **Güvenlik ve veri bütünlüğü:** Disk bağlama yardımcısı (`alcove-disk-helper`) aygıt/bölüm kontrolleri, `unmount` ve `ntfs3` desteğiyle sertleştirildi; paylaşım, üye klasör dışlama ve dosya kopyala/taşı/adlandır yol kontrolleri sıkılaştırıldı; S3 ve OAuth bulut kimlik bilgilerinin kaydı düzeltildi; Restic/Backrest geri yükleme güvenlik denetimleri ve VNC oturum doğrulaması güçlendirildi; sistem yükseltme ve WebSocket çerçeve okuma güvenliği iyileştirildi.
- **Canlı oturum ve uzun işlem dayanıklılığı:** Terminal ve VNC pencereleri küçültüldüğünde veya başka pencereye geçildiğinde bağlantı korunur; boşta kalan web/SSH terminalleri ve VNC oturumları için keepalive/zaman aşımı koruması (`90s`) eklendi; büyük bulut aktarımları, Docker kurulum/güncelleme, Restic geri yükleme ve `rclone` kurulumu ters vekil zaman aşımında yarıda kesilmez.
- **VNC mobil fare (touchpad) ve Android klavye:** Gömülü ve bağımsız VNC ekranlarına dokunmatik ↔ fare (touchpad) modu (1 parmak göreceli imleç, tek dokunuş sol tık, çift dokun+sürükle sürükle-bırak, 2 parmak sağ tık/kaydırma) ve tek dokunuşla açılan Android Gboard + Türkçe Unicode (`ğüşıöçĞÜŞİÖÇ`) + `Backspace` uyumlu klavye desteği eklendi.
- **Arayüz ve kurulum iyileştirmeleri:** Bildirim katmanı, koyu tema kontrastı, eksik CSS değişkenleri, VNC tam ekran `Escape` çıkışı, kullanıcı/dosya/güncelleme merkezi ve mağaza keşif hataları düzeltildi; `Dockerfile`, `docker-compose.yml` ve `install.sh` (yükseltme, `noexec /tmp`, `visudo`, `--user` yolu) iyileştirildi; gereksiz disk yazımları azaltıldı.
- **Son düzeltmeler:** VNC parola kutusu mobil fare katmanının üstünde; iptal edilen dokunma tıklama üretmez. İlk VNC bağlantısı pencere küçültülse de devam eder. Doğru sistem parolasıyla güncelleme ve yeniden başlatma için yeni sudo yetki oturumu açılır. Docker imaj taraması `HEAD` çalışmadığında kimlik doğrulamalı `GET` dener. Compose eksik veri dizinini `root` olarak oluşturmaz. rclone yapılandırması, güvenli dosya değişimi mümkün değilse olduğu gibi kalır.

## v0.1.52 — 27 Aralık 2026

- Sistem kurulum betiği yedek geri yükleme için dağıtımın Restic paketini kurmayı dener. `--no-restic` bu adımı atlar. Compose imajı Restic içerir. Kurulum rehberi özelliklerin bağımlılıklarını ayrı ayrı açıklar.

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
curl -fsSL https://raw.githubusercontent.com/akdrhmz/alcove/v0.1.51/install.sh | bash
```

İlk yönetici hesabı, kurulum çıktısındaki tek kullanımlık setup anahtarıyla oluşturulur. Ayrıntı: [docs/INSTALL.md](docs/INSTALL.md) · [docs/FAQ.md](docs/FAQ.md)

### Lisans

AGPL-3.0-or-later. Copyright (C) 2026 Kadir Hamza.
