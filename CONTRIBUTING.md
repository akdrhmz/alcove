# Alcove — Katkı Rehberi

Alcove'ye ilgi gösterdiğiniz için teşekkürler. Bu depo **release kanalıdır**: `main` üzerindeki her commit, testlerden geçmiş bir sürüm anlık görüntüsüdür ve sürüm etiketleriyle (`v0.1.x`) yayımlanır. Günlük geliştirme ayrı bir hatta yürür; buraya gelen katkılar bakımcı tarafından oraya taşınır.

## Bir sorun veya öneri

- **Hata / öneri:** GitHub Issues açın; sürümü (`alcove --version`), dağıtımı, yeniden üretim adımlarını ve beklenen sonucu yazın. Günlük akış: `journalctl -u alcove -n 80 --no-pager` (`--user` modunda `--user` ekleyin).
- **Güvenlik açığı:** Herkese açık issue açmayın; [SECURITY.md](docs/SECURITY.md) içindeki özel rapor adımını kullanın.

## Katkı akışı

1. Küçük ve tek konulu değişiklikler: depoyu forklayın, yeni bir dal açın (`fix/...`, `feat/...`, `docs/...`), değişikliği yapın.
2. Pull request açın: neyi neden değiştirdiğinizi, hangi komutları çalıştırdığınızı ve varsa ekran görüntüsünü ekleyin.
3. Bakımcı değişikliği gözden geçirip geliştirme hattına taşır; bir sonraki sürümde release deposunda görünür.

Büyük özellik veya davranış değişikliklerinden önce bir issue açıp yaklaşımı konuşmak boşa emek harcamayı önler.

## Yerel geliştirme

Gereksinimler: **Go 1.26.12+**, sürüm testleri için **Node 22.7+**. Docker veya Podman isteğe bağlıdır; konteyner ve mağaza özellikleri Docker/Podman soketi yokken kapalı kalır.

```bash
# Derle
make build

# Docker gerekmeden önizleme (örnek verilerle)
make demo                 # http://localhost:8080

# Testler
make test                 # go vet + go test -race ./...
for f in cmd/alcove/web/*.js; do node --input-type=module --check < "$f"; done
node --test tests/kesif.test.mjs tests/qr.test.mjs tests/icons.test.mjs tests/stack-view.test.mjs tests/compose-check.test.mjs
```

Kurulum betiğini `bash tests/install-release.sh` ve `bash tests/install-dependencies.sh` ile çevrimdışı sınayın. Gerçek kurulum testini ayrı bir VM'de çalıştırın. İsteğe bağlı araçları kurmadan sınamak için `--no-docker --no-rclone --no-trivy --no-restic` kullanın.

## Kod ilkeleri

- **Sıfır bağımlılık:** `go.mod` yalnız Go standart kütüphanesi kullanır. Yeni üçüncü taraf Go paketi, npm paketi, bundler veya CSS framework eklemeyin. Arayüz `cmd/alcove/web/` altında saf ES modülleri ve tek `app.css` dosyasıdır.
- **Derleme adımı yok:** Web dosyaları `//go:embed` ile ikiliye gömülür; yeni dosya eklemeyi unutmayın.
- **CSP:** `script-src 'self'`. Satır içi `onclick`/`onerror` kullanmayın; olayları `addEventListener` ile bağlayın. Kullanıcı girdisini HTML'e yazmadan önce `esc()` ile kaçırın.
- **API güvenliği:** Yazma uç noktaları `s.auth(true, ...)` (CSRF + Origin) kullanır. Dosya yolları `Resolve` path-jail'i ile, dış URL'ler SSRF doğrulamasıyla (`validatePublicHTTPS`) korunur; yeni işleyicilere test yazın.
- **Gizli değerler:** Loglara ve hata metinlerine sır yazmayın; testlerde sabit gerçek parola kullanmayın.
- **Arayüz:** Renkler, boşluklar ve yarıçaplar `app.css` içindeki mevcut değişkenlerden gelir (`--s-*`, `--fg`, `--fg-2`, `--accent*`, `--glass-card`, `--border`, `--r-*`). Yeni ikon adı `icons.js` sözlüğüne eklenir (testler eksik adı yakalar). Hem koyu hem açık cam temada ve mobil genişlikte kontrol edin.
- **Önbellek kırıcı:** Bir web modülü veya CSS değiştiğinde `index.html`, `sw.js` ve modül import'larındaki `?v=pkgNN` ile `CACHE_NAME` sürümünü artırın.
- **Sürüm:** Tek kaynak `internal/config/config.go` → `const Version`; README ve CHANGELOG aynı sürümü gösterir.
- **Sadelik:** En küçük ve en anlaşılır değişikliği tercih edin; kullanılmayan soyutlama eklemeyin.

## PR kontrol listesi

- [ ] `make test` yeşil (vet + race)
- [ ] JS modülleri sözdizimi temiz; Node testleri yeşil
- [ ] `make build` statik ikili üretiyor, `alcove --version` yeni sürümü gösteriyor
- [ ] Web değiştiyse `pkgNN` ve `sw.js` sürümü artırıldı; koyu/açık tema ve 390/1440 px kontrol edildi
- [ ] Yeni uç nokta/işleyici için test var; gizli değer loglanmıyor

## Lisans

Katkılar [AGPL-3.0-or-later](LICENSE) ile lisanslanır; pull request açarak bu lisansla dağıtılmasına razı olursunuz.
