# Sıkça Sorulan Sorular

## Alcove nedir, kime göre?

Ev sunucunuzdaki Docker/Podman konteynerlerini, uygulama mağazasını, dosyaları, paylaşımları, bulut bağlantılarını, terminali ve uzak masaüstünü tek tarayıcı çalışma alanında toplayan, tek Go ikilisinden oluşan bir sunucu yöneticisidir. Sunucusunu kendi kuran ve arayüzü masaüstü gibi kullanmak isteyenlere yöneliktir.

## Hangi sistemlerde çalışır?

Linux `amd64`, `arm64` (Raspberry Pi 4/5) ve `armv7` (Raspberry Pi 3). Docker veya Podman varsa konteyner ve mağaza özellikleri açılır; yoksa arayüz, dosya yöneticisi ve terminal gibi temel bölümler çalışmaya devam eder. Kurulum systemd servisi oluşturur; `--user` modu root istemez.

## Docker şart mı?

Hayır. Docker/Podman yoksa konteyner yönetimi, mağaza kurulumları ve Docker Studio devre dışı kalır; diğer bölümler kullanılabilir. Sistem modundaki kurulum betiği Docker yoksa dağıtımın paket yöneticisiyle Docker Engine + Compose v2 kurmayı dener (`--no-docker` ile atlanır).

## Geri yükleme veya uzak masaüstü için ne gerekir?

Geri yükleme için Restic ve erişilebilir bir yedek deposu gerekir. Backrest isteğe bağlıdır. Uzak masaüstü için bağlandığınız cihazda çalışan bir VNC sunucusu gerekir. [Bağımlılıkların listesi](INSTALL.md#özelliklere-göre-bağımlılıklar).

## Ücretsiz mi? Lisansı ne?

Evet. Alcove [AGPL-3.0-or-later](https://www.gnu.org/licenses/agpl-3.0.html) ile lisanslanmıştır; kaynak kodu açıktır. Değiştirilmiş bir sürümü ağ üzerinden sunarsanız kaynak kodunu aynı lisansla paylaşmanız gerekir.

## Kurulumdan sonra neden yalnız `127.0.0.1:8080` dinliyor?

Güvenli varsayılan budur; arayüz TLS'siz ağa açılmaz. Başka cihazlardan erişim için Nginx Proxy Manager, Caddy veya Traefik gibi TLS sonlandıran bir ters vekil kullanın ([SECURITY.md](SECURITY.md)). `ALCOVE_LISTEN` ile geniş dinleme bilinçli bir tercihtir.

## İlk yönetici hesabını nasıl oluştururum?

Kurulum çıktısında ya da günlükte (`journalctl -u alcove`) yazdırılan tek kullanımlık setup anahtarıyla tarayıcıdaki kurulum ekranından. Anahtar kaybolduysa servis durmuşken `alcove auth reset --user admin --password-stdin` kullanılabilir.

## Uygulama mağazası nereden besleniyor?

27 yerleşik şablon ve üç topluluk kataloğu (**CasaOS**, **Umbrel**, **Runtipi**). Kaynak adı mağaza kartlarında ve kaynak seçicide açıkça görünür. Aynı uygulamanın farklı kaynaklardaki sürümleri tek kartta karşılaştırılır; kurulumdan önce tarif, port çakışması ve gereken klasörler denetlenir. Katalog sayısı uyumluluk garantisi değildir; kurmadan önce tarifi inceleyebilirsiniz. Alcove bu projelerden bağımsızdır; adlar yalnızca kaynağı belirtmek için kullanılır.

## Verilerim nerede tutulur?

- Hesap, oturum, ayarlar, paylaşımlar: `ALCOVE_DATA_DIR` (varsayılan `./data`; kurulumda `/var/lib/alcove` ya da `~/.local/share/alcove`).
- Yönetilen Compose dosyaları: `ALCOVE_STACKS_DIR`.
- Dosya yöneticisinin gördüğü kök: `ALCOVE_FILES_ROOT`.
- Uygulama verileri: konteynerlerin kendi volume/klasörleri.

Ayarlar `JSON` olarak dışa/içe aktarılabilir. Uygulama verileri bu dışa aktarmaya dahil değildir; düzenli yedek için [BACKUP.md](BACKUP.md) rehberini izleyin.

## Güncellemeler nasıl gelir?

Sürümler GitHub Releases üzerinden yayımlanır; ikili indirmeleri SHA-256 sağlama dosyasıyla doğrulanır. Arayüzdeki Güncelleme Merkezi Alcove sürümünü, sistem paketlerini, konteyner imajlarını ve mağaza güncellemelerini ayrı bölümlerde gösterir.

## Alcove'nin farkı ne?

Kısaca: Alcove tek ikili ve sıfır bağımlılıkla gelir, üç topluluk kataloğunu tek rafta toplar ve masaüstü pencere deneyimi sunar; ters vekil/TLS kurulumunu kullanıcıya bırakır ve tam bir işletim sistemi imajı değildir.

## Demoyu nasıl denerim?

Docker olmadan: `make demo` ya da `ALCOVE_DEMO=1 ALCOVE_DATA_DIR=/tmp/alcove-demo-data ./alcove` → `http://localhost:8080`. Örnek verilerle önizleme modunda açılır; gerçek Docker işlemleri yapılmaz.

## Nereden destek alırım?

- E-posta: **support@kadirhamza.com**
- Web: [kadirhamza.com](https://kadirhamza.com)
- Depo: GitHub Issues (hata/öneri)

Güvenlik açıkları için lütfen [SECURITY.md](SECURITY.md) içindeki özel rapor adımını izleyin.
