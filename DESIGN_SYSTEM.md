# Alcove — Tasarım Sistemi

Bu belge Alcove arayüzünün görsel kimliğini, tasarım kararlarının arkasındaki ilkeleri ve gelecekte arayüzü genişletirken uyulması gereken sayısal kuralları kaydeder.

## Marka Kimliği

- **Ad:** Alcove — “Your server. Your space.”
- **Simge:** Squircle cam zemin üzerinde dış kemer ve üç iç sütun; uygulamalar, veriler ve sistem kaynakları aynı alanda.
- **Paket:** `assets/brand/Alcove_Logo_Paketi/` (38 dosya: SVG marka kilitleri, uygulama/şeffaf PNG setleri 16–1024 px, `favicon.ico`, maskable PWA, koyu/açık wordmark’lar; kullanım notları paket içindeki `README.txt`).
- **Renkler:** `#BAE6FD` (dış kemer), `#7DD3FC` (sol sütun), `#A78BFA` (orta sütun), `#5EEAD4` (sağ sütun); koyu uygulama zemini `#20384E → #25203F`, ince çerçeve `#475569`, sayfa zemini `#0B1220`.
- **Dosyalar:** Çalışma zamanı kopyaları `cmd/alcove/web/`: `/alcove.svg` (cam uygulama simgesi), `/alcove-mark.svg` (şeffaf ana simge), `/alcove-180.png` (apple-touch), `/alcove-192.png` / `/alcove-512.png` (PWA any), `/alcove-maskable-192.png` / `/alcove-maskable-512.png` (PWA maskable), `/favicon.ico`; üst çubuk ve Hakkında aynı kemer-sütun formunu kullanır.
- **Kullanım:** İşaret yalnız kendi squircle zemini veya sade tek renk üzerinde; rengi değiştirilmez, esnetilmez. Küçük boyutta üç sütun korunur.

---

## 1. Tasarım ve Mühendislik İlkeleri

Alcove arayüzü şu ilkelerle geliştirilir:

| İlke | Uygulaması |
|---|---|
| **Buzlu cam malzeme** | Cam yüzeyler, koyu/açık tema kontrast eşiği (`>= 4.5:1`), `prefers-reduced-motion` desteği, sıfır emoji ve saf vektör ikon disiplini. |
| **Karakterli, sakin arayüz** | Tek odak, abartısız ve amaca yönelik hareket; gereksiz büyük harf etiket ve süs degrade yok. |
| **Katmanlama ve durumlar** | Tek derinlik stratejisi, ince yüzey katmanları, görünmez ama bulunabilir kenarlıklar (`rgba(255,255,255,0.13)`), konsantrik köşe yarıçapları; tüm durumlar (`default/hover/focus/loading/empty/error`) tanımlı. |
| **Sayısal disiplin** | **4px tabanlı boşluk ölçeği** (`4 · 8 · 12 · 16 · 24 · 32px`), **1.25 Major Third tipografi ölçeği** (`12 · 14 · 16 · 20 · 24px`, 12px altı yok) ve verilerde monospace `tabular-nums`. |
| **Sade mühendislik** | Minimum kodla maksimum işlevsellik, sıfır harici kütüphane, her sürüm sonrası güvenlik/ölçek/hata/ölü-kod denetimi. |

### Tasarım Referansları
- **Cam masaüstü ilkeleri:** Tam ekran nefes alan duvar kağıdı, ortada cam arama çubuğu, duvar kağıdı üzerinde serbest duran büyük Squircle (`76×76px`) uygulama ikonları ve altta yüzen cam Dock.
- **Cam sistem widget'ları:** Yuvarlak CPU/RAM göstergeli cam widget'lar, disk doluluk çubukları ve dahili Dosyalar uygulaması.
- **Pencere katmanı:** Masaüstü pencere katmanı, üst durum çubuğu, hızlı kontrol merkezi ve topluluk uygulama şablonları.

---

## 2. Sayısal Tasarım Token'ları (`cmd/alcove/web/app.css`)

### Boşluk Ölçeği (4px Katları — Dışına Çıkma)
```css
--s-1: 4px;   /* mikro boşluk (etiket-değer) */
--s-2: 8px;   /* öğeler arası */
--s-3: 12px;  /* kompakt bileşen içi */
--s-4: 16px;  /* kart / widget içi */
--s-6: 24px;  /* pencere içi / bölüm arası */
--s-8: 32px;  /* masaüstü ana dikey ritim */
```

### Tipografi Ölçeği (Major Third 1.25 — 12px Altı Yasak)
- **Arayüz:** `Inter, -apple-system, BlinkMacSystemFont, "SF Pro Display", "Segoe UI", system-ui, sans-serif`
- **Veri / Kod / Port / IP / Saat:** `JetBrains Mono, Fira Code, ui-monospace, monospace` + `font-variant-numeric: tabular-nums`
- **Boyutlar:** `--t-xs: 12px` · `--t-sm: 14px` · `--t-md: 16px` · `--t-lg: 20px` · `--t-xl: 24px` (yalnızca masaüstü saat göstergesi `36px`).

> `--s-5` ve `--s-7` tanımlı **değildir**; ara değer gerekirse açık piksel yaz (ör. `gap: 28px 20px`) veya önce token ekle. Tanımsız `var()` sessizce `0` olur.

### Simge Boyutu Token'ları
- **Masaüstü** (`body[data-desktop-icon-size]`, tercih `desktop_icon_size`): `.icon-grid` üzerinde `--tile-w / --tile-sq / --tile-logo-sz / --tile-r`.
  - `sm`: 94 / 60 / 36 / 16px · `md` (varsayılan): 112 / 76 / 46 / 22px · `lg`: 132 / 92 / 56 / 24px.
- **Dosyalar** (tercih `files_icon_size`, 44–96 px, 4'ün katı, varsayılan 60): `:root` üzerinde `--files-icon-size` ve `--files-card-min = boyut + 58px`. Kaydırıcı sürüklenirken yalnız CSS değişkeni güncellenir, bırakınca kaydedilir (yeniden çizim yok).

### Konsantrik Köşe Yarıçapları
- Küçük kontrol (buton, input, rozet): `--r-sm: 8px`
- İç kart / bağlam menüsü: `--r-md: 12px`
- Panel / mağaza kartı: `--r-lg: 18px`
- Widget / OS penceresi / Kontrol Merkezi: `--r-xl: 24px`
- Masaüstü uygulama ikonu: `--r-squircle: 22px`

### Buzlu Cam Malzeme Katmanları
- Tüm cam yüzeyler tek bir malzeme ailesini paylaşır:
  - `backdrop-filter: blur(var(--glass-blur)) saturate(1.55..1.7)`
  - Üst kenarda ince ışık kırılması: `--specular: inset 0 1px 0 rgba(255,255,255,0.16)` (açık temada `0.85`)
  - Kullanıcı ayarlanabilir `--glass-blur` (`6–30px`) ve `--wallpaper-dim` (`0–80%`)
- **Kontrast Kuralı:** Duvar kağıdı üstündeki masaüstü metinleri her zaman `--desktop-shadow` ile okunaklı tutulur; pencere içindeki normal gövde metinleri hem Koyu Cam hem Açık Cam temasında `>= 4.5:1` kontrast sağlar.

---

## 3. Simge Sistemi (`cmd/alcove/web/icons.js`)

| Tür | Kaynak | Kural |
|---|---|---|
| Arayüz ikonları (`icon()`) | Lucide tarzı 24px çizgi seti | `stroke-width="1.75"`, `currentColor`; yeni ikon `PATHS` sözlüğüne eklenir |
| Klasörler (`fileVisualIcon`) | Kullanıcının KDE teması **Fluent Glass Twilight** `scalable/places/folder.svg` geometrisi | Arka kapak `opacity .56`, ön kapak `.84` + üstten hafif cam degrade, beyaz yaprak, çentik. Renk **sabit değil**: açık temada `var(--accent-solid)`, koyuda `var(--accent)` (`.hc-ico-folder` sınıfları). Özel klasör rozetleri (Belgeler, İndirilenler, Resimler, Videolar, Müzik, Masaüstü, Projeler) sağ altta düz beyaz. |
| Dosyalar | Twilight'ın miras aldığı **Fluent-orange** `mimetypes` | Köşesi kıvrık yuvarlak yaprak (`fluentDocSVG`). Renkler: PDF `#e84f43`, Word `#429bf4`, Excel `#0f9d58`, Arşiv `#e59d60`, Video `#8b5cf6`, Ses `#ec4899`, Resim `#14b8a6`, Yapılandırma `#0ea5e9`, Kod `#6366f1`; metin ve bilinmeyen türler açık gri kâğıt. |
| Uygulama logoları | `selfh.st/icons` (jsDelivr) | Yerel vektör yedek her zaman görünür; logo yalnız `load` + `naturalWidth > 0` sonrası belirir. Yüklenen/başarısız URL'ler `loadedIconURLs` / `failedIconURLs` içinde tutulur, yeniden çizimde geçiş animasyonu olmadan (`.no-fade`) çizilir. |

SVG `id` çakışmasını önlemek için degrade kimlikleri `_visUid` sayacıyla üretilir. Simgeler emoji veya bitmap içermez.

## 4. Etkileşim Kalıpları

- **Sağ tık:** Her etkileşimli yüzeyde `openCtxMenu(x, y, items)`; `null` öğeler atlanır, `{ sep: true }` ayraçtır. Tarayıcı menüsü global olarak bastırılır; anlamsız boş alanda menü açılmaz.
- **Sürükleyerek sıralama:** `draggable="true"` öğeler `<button>` olmamalıdır (Firefox/Chromium sürüklemeyi engelleyebilir) — `div role="button" tabindex="0"` + Enter/Space ile tıklama kullan. Bırakma yeri üst/alt yarıya göre `drag-over-top` / `drag-over-bottom` çizgisiyle gösterilir; bırakmadan hemen sonraki `click` 250 ms yok sayılır.
- **Esc katmanları:** bağlam menüsü → açılır pencere/popover → modal → OS penceresi → düzenleme modu sırasıyla kapanır.
- **Parola gerektiren işlemler:** `openConfirmPasswordModal()`; istekte `ignoreAuthLogout: true`.
- **Uzun işler:** `state.activeJobRequests` + `startFastJobPoll()` ile İşlem Merkezi'ne yansıt; yüklemelerde `XMLHttpRequest` ilerlemesi.

## 5. Arayüz Geliştirme Kuralları

1. **Emoji Yasak:** Yapısal ikon olarak asla emoji kullanma — tüm ikonlar `cmd/alcove/web/icons.js` içindeki tutarlı `stroke-width="1.75"` SVG setinden veya resmi `selfh.st/icons` logolarından gelir.
2. **CSP Güvenli Olaylar:** HTML şablon dizgileri içine `onclick=` veya `onerror=` yazma; ilgili pencerenin olay bağlayıcısında `data-*` öznitelikleriyle `addEventListener` bağla.
3. **Düzen Kaymasız Etkileşim:** Hover durumlarında boyut/padding değiştirip yanındaki öğeleri oynatma; yalnızca `transform`, `opacity`, `border-color` veya `background` kullan.
4. **Veri Güncelleme Nezaketi:** 5 saniyelik otomatik yenileme, kullanıcı bir modal/editör/arama kutusu içindeyken veya Dosyalar/Mağaza/Ayarlar/Terminal/VNC penceresindeyken tüm DOM'u yeniden çizmez. Masaüstünde de konteyner/kısayol listesi değişmediyse yalnız widget'lar ve saat yamalanır (simgeler kırpışmaz).
5. **Erişilebilirlik & Mobil:** `@media (prefers-reduced-motion: reduce)` her zaman korunur. 760 px ve altında tek araç görünümü, 761 px ve üzerinde masaüstü pencere düzeni kullanılır.

### Mobil tasarım kuralları

- Üst çubuk her zaman görünür. Ana sayfa ve açık uygulamanın kaydırma alanları birbirinden bağımsızdır. Dock gizlendiğinde pencere boşalan alanı kullanır. Çentik, sistem çubuğu ve ekran klavyesi hesaba katılır.
- En sık kullanılan eylemleri görünür ve kısa tut. Dosyalarda arama, sıralama ve yükleme; diğer eylemler etiketli üç nokta menüsünde. Sürükleme, split ve fareye bağlı kontrolleri dar ekranda gizle; dokunmatik alternatif sağla.
- Birincil dokunma hedefleri en az 44 px, metin 12 px veya üzeri. Uzun adları taşırmadan göster. Bilgi ve eylemler sadece renkle veya hover ile anlaşılmamalı.
- Kartlarda özet bilgi, ayrıntılı ekranda grafik ve yönetim işlemleri. Ayarlar kategoriden ayrıntıya, Mağaza ve Docker durumdan eyleme ilerlemeli. Dikey ve yatay ekranlarda aynı iş tamamlanabilmeli.
- Kabul kapsamı ve beş ürün karşılaştırması için [Mobil arayüz ve PWA](docs/MOBILE-PWA.md).
6. **Önbellek kırıcı:** Bir web modülü veya CSS değiştiğinde `index.html` ve ES modüllerinin import ifadelerindeki `?v=pkgNN` değerlerini birlikte artır.
