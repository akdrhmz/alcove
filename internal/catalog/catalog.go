package catalog

import (
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// TemplateRevision identifies the bundled Compose set, not the binary or image.
// Bump it when the bundled templates change.
const TemplateRevision = "2026.12.25-1"

// remotePortRe matches the portable default-port placeholder used by the
// GitHub catalog (akdrhmz/alcove-apps): ${PORT:-8096}.
var remotePortRe = regexp.MustCompile(`\$\{PORT:-\d+\}`)
var dataDirRe = regexp.MustCompile(`\{\{DATA_DIR(?::([A-Za-z0-9_.-]+))?\}\}`)
var jellyfinMediaRe = regexp.MustCompile(`(?m)^(\s*-\s*)["']?jellyfin_media:/media["']?\s*$`)
var jellyfinMediaVolumeRe = regexp.MustCompile(`(?m)^[ 	]+jellyfin_media:[ 	]*\r?\n?`)

// ValidateDataDir accepts only an absolute, normalised host folder. The folder
// is used inside a quoted Compose volume entry, so interpolation characters
// and control characters are never accepted.
func ValidateDataDir(raw string) error {
	dir := strings.TrimSpace(raw)
	if dir == "" {
		return nil
	}
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || dir == "/" {
		return errors.New("veri klasörü mutlak ve normalleştirilmiş bir yol olmalı (ör. /srv/medya)")
	}
	for _, r := range dir {
		if r < 32 || r == '"' || r == '\'' || r == '$' || r == '`' || r == '\\' || r == ':' {
			return errors.New("veri klasöründe tırnak, $, ters bölü, iki nokta veya denetim karakteri kullanılamaz")
		}
	}
	return nil
}

func applyDataDir(compose, raw string) string {
	dir := strings.TrimSpace(raw)
	out := dataDirRe.ReplaceAllStringFunc(compose, func(m string) string {
		if dir != "" {
			return dir
		}
		sub := dataDirRe.FindStringSubmatch(m)
		if len(sub) > 1 {
			return sub[1]
		}
		return ""
	})
	if dir != "" && dir != "jellyfin_media" {
		out = jellyfinMediaRe.ReplaceAllStringFunc(out, func(line string) string {
			prefix := jellyfinMediaRe.FindStringSubmatch(line)[1]
			return prefix + `"` + dir + `:/media"`
		})
		if strings.Contains(compose, "jellyfin_media:/media") {
			out = jellyfinMediaVolumeRe.ReplaceAllString(out, "")
		}
	}
	return out
}

type AppTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"` // network | media | photos | security | ai | productivity | monitoring | storage | smarthome | tools
	TaglineTR   string `json:"tagline_tr"`
	TaglineEN   string `json:"tagline_en"`
	DescTR      string `json:"desc_tr"`
	DescEN      string `json:"desc_en"`
	Icon        string `json:"icon"`
	Logo        string `json:"logo,omitempty"`
	Tone        string `json:"tone"` // sky | emerald | violet | amber | rose
	DefaultPort int    `json:"default_port"`
	Image       string `json:"image"`
	Version     string `json:"version,omitempty"`
	Compose     string `json:"compose"`
}

func RenderCompose(tpl AppTemplate, port int, dataDir string) string {
	if port <= 0 {
		port = tpl.DefaultPort
	}
	p := strconv.Itoa(port)
	out := strings.ReplaceAll(tpl.Compose, "{{PORT}}", p)
	out = remotePortRe.ReplaceAllString(out, p)
	return applyDataDir(out, dataDir)
}

func All() []AppTemplate {
	items := []AppTemplate{
		{
			ID: "adguardhome", Name: "AdGuard Home", Category: "network",
			TaglineTR: "Ağ genelinde reklam ve izleyici engelleyici DNS",
			TaglineEN: "Network-wide ad & tracker blocking DNS server",
			DescTR:    "Tüm ev ağındaki cihazlar için DoH/DoT destekli DNS reklam ve izleyici engelleyici.",
			DescEN:    "Encrypted DNS ad and tracker blocker with web dashboard for your entire LAN.",
			Icon:      "shield", Tone: "emerald", DefaultPort: 3000, Image: "adguard/adguardhome:latest",
			Compose: `services:
  adguardhome:
    image: adguard/adguardhome:latest
    container_name: adguardhome
    restart: unless-stopped
    ports:
      - "53:53/tcp"
      - "53:53/udp"
      - "{{PORT}}:3000/tcp"
      - "8083:80/tcp"
    volumes:
      - adguard_work:/opt/adguardhome/work
      - adguard_conf:/opt/adguardhome/conf
volumes:
  adguard_work:
  adguard_conf:
`,
		},
		{
			ID: "jellyfin", Name: "Jellyfin", Category: "media",
			TaglineTR: "Açık kaynaklı kişisel film, dizi ve müzik sunucusu",
			TaglineEN: "Open-source personal media server",
			DescTR:    "Aboneliksiz, tamamen yerel film, dizi ve müzik kütüphanesi akış sunucusu.",
			DescEN:    "Self-hosted movie, TV show and music streaming server with zero subscriptions.",
			Icon:      "play", Tone: "violet", DefaultPort: 8096, Image: "jellyfin/jellyfin:latest",
			Compose: `services:
  jellyfin:
    image: jellyfin/jellyfin:latest
    container_name: jellyfin
    restart: unless-stopped
    ports:
      - "{{PORT}}:8096"
    volumes:
      - jellyfin_config:/config
      - jellyfin_cache:/cache
      - jellyfin_media:/media
volumes:
  jellyfin_config:
  jellyfin_cache:
  jellyfin_media:
`,
		},
		{
			ID: "uptime-kuma", Name: "Uptime Kuma", Category: "monitoring",
			TaglineTR: "Modern servis ve web sitesi çalışma izleyici",
			TaglineEN: "Fancy self-hosted uptime monitoring tool",
			DescTR:    "HTTP, TCP, Ping ve Docker konteyner sağlık durumlarını izleyip anında bildirim gönderir.",
			DescEN:    "Monitors HTTP, TCP, Ping and Docker containers with instant alerts.",
			Icon:      "activity", Tone: "emerald", DefaultPort: 3001, Image: "louislam/uptime-kuma:1",
			Compose: `services:
  uptime-kuma:
    image: louislam/uptime-kuma:1
    container_name: uptime-kuma
    restart: unless-stopped
    ports:
      - "{{PORT}}:3001"
    volumes:
      - uptime_kuma_data:/app/data
volumes:
  uptime_kuma_data:
`,
		},
		{
			ID: "vaultwarden", Name: "Vaultwarden", Category: "security",
			TaglineTR: "Hafif, Bitwarden uyumlu kişisel parola kasası",
			TaglineEN: "Lightweight Bitwarden-compatible password vault",
			DescTR:    "Tüm resmi Bitwarden tarayıcı ve mobil uygulamalarıyla çalışan ultra-hafif şifre yöneticisi.",
			DescEN:    "Rust password server compatible with official Bitwarden desktop, mobile and browser clients.",
			Icon:      "lock", Tone: "sky", DefaultPort: 8222, Image: "vaultwarden/server:latest",
			Compose: `services:
  vaultwarden:
    image: vaultwarden/server:latest
    container_name: vaultwarden
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    volumes:
      - vaultwarden_data:/data
volumes:
  vaultwarden_data:
`,
		},
		{
			ID: "stirling-pdf", Name: "Stirling-PDF", Category: "productivity",
			TaglineTR: "Yerel hepsi-bir-arada PDF araç kutusu",
			TaglineEN: "Local all-in-one PDF manipulation toolkit",
			DescTR:    "PDF birleştirme, bölme, sıkıştırma, OCR ve dönüştürme işlemlerini internete yüklemeden yapar.",
			DescEN:    "Merge, split, compress, OCR and convert PDFs privately on your own server.",
			Icon:      "file", Tone: "rose", DefaultPort: 8085, Image: "frooodle/s-pdf:latest",
			Compose: `services:
  stirling-pdf:
    image: frooodle/s-pdf:latest
    container_name: stirling-pdf
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    environment:
      - DOCKER_ENABLE_SECURITY=false
    volumes:
      - stirling_pdf_configs:/configs
volumes:
  stirling_pdf_configs:
`,
		},
		{
			ID: "filebrowser", Name: "FileBrowser", Category: "storage",
			TaglineTR: "Hızlı web tabanlı dosya yöneticisi",
			TaglineEN: "Clean web-based file manager",
			DescTR:    "Sunucundaki dosyalara tarayıcıdan göz at, yükle, indir ve güvenli linkle paylaş.",
			DescEN:    "Browse, upload, edit and share files on your server from any browser.",
			Icon:      "folder", Tone: "amber", DefaultPort: 8082, Image: "filebrowser/filebrowser:latest",
			Compose: `services:
  filebrowser:
    image: filebrowser/filebrowser:latest
    container_name: filebrowser
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    volumes:
      - filebrowser_srv:/srv
      - filebrowser_db:/database
      - filebrowser_cfg:/config
volumes:
  filebrowser_srv:
  filebrowser_db:
  filebrowser_cfg:
`,
		},
		{
			ID: "openlist", Name: "OpenList", Category: "storage",
			TaglineTR: "WebDAV ve çoklu bulut depolama birleştirici (AList çatalı)",
			TaglineEN: "Unified multi-cloud & WebDAV file list server",
			DescTR:    "Google Drive, OneDrive, S3, WebDAV ve yerel klasörleri tek hızlı web arayüzü ve WebDAV sunucusunda birleştirir.",
			DescEN:    "Unifies cloud drives, S3, WebDAV and local storage behind a fast web UI and WebDAV endpoint.",
			Icon:      "cloud", Tone: "sky", DefaultPort: 5244, Image: "openlistteam/openlist:latest",
			Compose: `services:
  openlist:
    image: openlistteam/openlist:latest
    container_name: openlist
    restart: unless-stopped
    ports:
      - "{{PORT}}:5244"
    environment:
      - PUID=1000
      - PGID=1000
      - TZ=Europe/Istanbul
    volumes:
      - openlist_data:/opt/openlist/data
volumes:
  openlist_data:
`,
		},
		{
			ID: "syncthing", Name: "Syncthing", Category: "storage",
			TaglineTR: "Bulutsuz, şifreli cihazlar arası dosya eşitleme",
			TaglineEN: "Continuous peer-to-peer file synchronization",
			DescTR:    "Telefon, bilgisayar ve ev sunucusu arasında uçtan uca şifreli sürekli dosya senkronizasyonu.",
			DescEN:    "End-to-end encrypted file sync between your phone, laptop and home server.",
			Icon:      "refresh", Tone: "sky", DefaultPort: 8384, Image: "lscr.io/linuxserver/syncthing:latest",
			Compose: `services:
  syncthing:
    image: lscr.io/linuxserver/syncthing:latest
    container_name: syncthing
    restart: unless-stopped
    environment:
      - PUID=1000
      - PGID=1000
      - TZ=Europe/Istanbul
    ports:
      - "{{PORT}}:8384"
      - "22000:22000/tcp"
      - "22000:22000/udp"
    volumes:
      - syncthing_config:/config
      - syncthing_data:/data
volumes:
  syncthing_config:
  syncthing_data:
`,
		},
		{
			ID: "homeassistant", Name: "Home Assistant", Category: "smarthome",
			TaglineTR: "Yerel akıllı ev otomasyon merkezi",
			TaglineEN: "Open-source local smart home hub",
			DescTR:    "Işıklar, sensörler, prizler ve otomasyonları tek yerel merkezden buluta bağımlı olmadan yönet.",
			DescEN:    "Control lights, sensors and local automations privately without vendor clouds.",
			Icon:      "home", Tone: "sky", DefaultPort: 8123, Image: "ghcr.io/home-assistant/home-assistant:stable",
			Compose: `services:
  homeassistant:
    image: ghcr.io/home-assistant/home-assistant:stable
    container_name: homeassistant
    restart: unless-stopped
    ports:
      - "{{PORT}}:8123"
    environment:
      - TZ=Europe/Istanbul
    volumes:
      - homeassistant_config:/config
volumes:
  homeassistant_config:
`,
		},
		{
			ID: "npm", Name: "Nginx Proxy Manager", Category: "network",
			TaglineTR: "Görsel ters vekil sunucu ve otomatik Let's Encrypt SSL",
			TaglineEN: "Visual reverse proxy with automatic SSL",
			DescTR:    "Alan adlarını kolay arayüzle Docker servislerine yönlendir ve tek tıkla HTTPS sertifikası al.",
			DescEN:    "Expose internal Docker apps with clean domains and automatic Let's Encrypt certificates.",
			Icon:      "globe", Tone: "emerald", DefaultPort: 81, Image: "jc21/nginx-proxy-manager:latest",
			Compose: `services:
  npm:
    image: jc21/nginx-proxy-manager:latest
    container_name: nginx-proxy-manager
    restart: unless-stopped
    ports:
      - "80:80"
      - "{{PORT}}:81"
      - "443:443"
    volumes:
      - npm_data:/data
      - npm_letsencrypt:/etc/letsencrypt
volumes:
  npm_data:
  npm_letsencrypt:
`,
		},
		{
			ID: "dozzle", Name: "Dozzle", Category: "monitoring",
			TaglineTR: "Ultra-hafif gerçek zamanlı Docker log izleyici",
			TaglineEN: "Lightweight real-time Docker log viewer",
			DescTR:    "Tüm konteyner loglarını düşük bellek tüketimiyle canlı takip ve filtreleme arayüzü.",
			DescEN:    "Real-time streaming Docker log viewer with instant search and tiny footprint.",
			Icon:      "terminal", Tone: "amber", DefaultPort: 8888, Image: "amir20/dozzle:latest",
			Compose: `services:
  dozzle:
    image: amir20/dozzle:latest
    container_name: dozzle
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
`,
		},
		{
			ID: "qbittorrent", Name: "qBittorrent", Category: "media",
			TaglineTR: "Web arayüzlü hızlı torrent indirme yöneticisi",
			TaglineEN: "Web-based BitTorrent download client",
			DescTR:    "Sunucu üzerinde 7/24 çalışan, tarayıcıdan yönetilen düşük kaynaklı indirme istemcisi.",
			DescEN:    "Lightweight always-on BitTorrent client with full web interface.",
			Icon:      "download", Tone: "sky", DefaultPort: 8090, Image: "lscr.io/linuxserver/qbittorrent:latest",
			Compose: `services:
  qbittorrent:
    image: lscr.io/linuxserver/qbittorrent:latest
    container_name: qbittorrent
    restart: unless-stopped
    environment:
      - PUID=1000
      - PGID=1000
      - TZ=Europe/Istanbul
      - WEBUI_PORT={{PORT}}
    ports:
      - "{{PORT}}:{{PORT}}"
      - "6881:6881/tcp"
      - "6881:6881/udp"
    volumes:
      - qbittorrent_config:/config
      - qbittorrent_downloads:/downloads
volumes:
  qbittorrent_config:
  qbittorrent_downloads:
`,
		},
		{
			ID: "portainer", Name: "Portainer CE", Category: "tools",
			TaglineTR: "Klasik Docker konteyner yönetim arayüzü",
			TaglineEN: "Classic Docker container management UI",
			DescTR:    "İsteğe bağlı olarak gelişmiş Docker ağ, volume ve swarm işlemleri için ek yönetim aracı.",
			DescEN:    "Optional advanced Docker UI for detailed container, volume and swarm operations.",
			Icon:      "box", Tone: "sky", DefaultPort: 9000, Image: "portainer/portainer-ce:latest",
			Compose: `services:
  portainer:
    image: portainer/portainer-ce:latest
    container_name: portainer
    restart: unless-stopped
    ports:
      - "{{PORT}}:9000"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - portainer_data:/data
volumes:
  portainer_data:
`,
		},
		{
			ID: "homepage", Name: "Homepage", Category: "tools",
			TaglineTR: "Kişiselleştirilebilir modern servis başlangıç sayfası",
			TaglineEN: "Customizable modern application dashboard",
			DescTR:    "Docker etiketleriyle servisleri otomatik tanıyan hızlı ve şık başlangıç sayfası.",
			DescEN:    "Fast, YAML-driven homelab startpage with Docker service discovery.",
			Icon:      "grid", Tone: "violet", DefaultPort: 3005, Image: "ghcr.io/gethomepage/homepage:latest",
			Compose: `services:
  homepage:
    image: ghcr.io/gethomepage/homepage:latest
    container_name: homepage
    restart: unless-stopped
    ports:
      - "{{PORT}}:3000"
    volumes:
      - homepage_config:/app/config
      - /var/run/docker.sock:/var/run/docker.sock:ro
volumes:
  homepage_config:
`,
		},
		{
			ID: "nextcloud", Name: "Nextcloud", Category: "storage",
			TaglineTR: "Kişisel bulut depolama, takvim ve ofis paketi",
			TaglineEN: "Self-hosted cloud storage, calendar & collaboration",
			DescTR:    "Google Drive / iCloud alternatifi tam özellikli kendi kişisel bulut sunucun.",
			DescEN:    "Full-featured personal cloud drive, photos, contacts and calendar server.",
			Icon:      "cloud", Logo: "nextcloud", Tone: "sky", DefaultPort: 8088, Image: "nextcloud:stable",
			Compose: `services:
  nextcloud:
    image: nextcloud:stable
    container_name: nextcloud
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    volumes:
      - nextcloud_html:/var/www/html
volumes:
  nextcloud_html:
`,
		},
		{
			ID: "immich", Name: "Immich", Category: "photos",
			TaglineTR: "Kişisel fotoğraf ve video arşivi",
			TaglineEN: "Self-hosted photo and video library",
			DescTR:    "Telefon yedekleme, albümler ve harita görünümü. Bu şablon yeni kurulum içindir. Yüz ve nesne arama için ek makine öğrenimi servisi gerekir.",
			DescEN:    "Mobile backup, albums and map view. For new installations only. Face and object search require an additional machine learning service.",
			Icon:      "image", Logo: "immich", Tone: "violet", DefaultPort: 2283, Image: "ghcr.io/immich-app/immich-server:v4.0.1",
			Compose: `services:
  immich-server:
    image: ghcr.io/immich-app/immich-server:v4.0.1
    container_name: immich_server
    restart: unless-stopped
    ports:
      - "{{PORT}}:2283"
    environment:
      - DB_HOSTNAME=immich_postgres
      - DB_USERNAME=postgres
      - DB_PASSWORD={{AUTO_DB_PASSWORD}}
      - DB_DATABASE_NAME=immich
      - REDIS_HOSTNAME=immich_redis
    volumes:
      - immich_upload:/data
    depends_on:
      - immich_redis
      - immich_postgres
  immich_redis:
    image: docker.io/valkey/valkey:9
    container_name: immich_redis
    restart: unless-stopped
  immich_postgres:
    image: ghcr.io/immich-app/postgres:19-vectorchord1.5.0
    container_name: immich_postgres
    restart: unless-stopped
    shm_size: 128mb
    environment:
      - POSTGRES_PASSWORD={{AUTO_DB_PASSWORD}}
      - POSTGRES_USER=postgres
      - POSTGRES_DB=immich
      - POSTGRES_INITDB_ARGS=--data-checksums
    volumes:
      - immich_pg19:/var/lib/postgresql
volumes:
  immich_upload:
  immich_pg19:
`,
		},
		{
			ID: "paperless-ngx", Name: "Paperless-ngx", Category: "productivity",
			TaglineTR: "OCR destekli akıllı belge ve fatura arşivleyici",
			TaglineEN: "OCR-powered document management system",
			DescTR:    "PDF ve taranmış belgeleri otomatik metne çevirir, etiketler ve saniyeler içinde aratır.",
			DescEN:    "Scan, OCR, tag and full-text search all your PDFs, bills and receipts locally.",
			Icon:      "file", Logo: "paperless-ngx", Tone: "emerald", DefaultPort: 8010, Image: "ghcr.io/paperless-ngx/paperless-ngx:latest",
			Compose: `services:
  broker:
    image: docker.io/library/redis:7-alpine
    restart: unless-stopped
  webserver:
    image: ghcr.io/paperless-ngx/paperless-ngx:latest
    container_name: paperless-ngx
    restart: unless-stopped
    depends_on:
      - broker
    ports:
      - "{{PORT}}:8000"
    environment:
      - PAPERLESS_REDIS=redis://broker:6379
      - PAPERLESS_OCR_LANGUAGE=tur+eng
      - PAPERLESS_TIME_ZONE=Europe/Istanbul
    volumes:
      - paperless_data:/usr/src/paperless/data
      - paperless_media:/usr/src/paperless/media
      - paperless_consume:/usr/src/paperless/consume
volumes:
  paperless_data:
  paperless_media:
  paperless_consume:
`,
		},
		{
			ID: "navidrome", Name: "Navidrome", Category: "media",
			TaglineTR: "Modern kişisel müzik akış sunucusu (Subsonic uyumlu)",
			TaglineEN: "Modern self-hosted music streaming server",
			DescTR:    "Kendi FLAC/MP3 arşivini telefon ve bilgisayardan reklamsız, ultra hızlı dinle.",
			DescEN:    "Stream your personal FLAC/MP3 music collection anywhere via Subsonic-compatible apps.",
			Icon:      "music", Logo: "navidrome", Tone: "sky", DefaultPort: 4533, Image: "deluan/navidrome:latest",
			Compose: `services:
  navidrome:
    image: deluan/navidrome:latest
    container_name: navidrome
    restart: unless-stopped
    ports:
      - "{{PORT}}:4533"
    environment:
      - ND_SCANSCHEDULE=1h
    volumes:
      - navidrome_data:/data
      - navidrome_music:/music:ro
volumes:
  navidrome_data:
  navidrome_music:
`,
		},
		{
			ID: "open-webui", Name: "Open WebUI", Category: "ai",
			TaglineTR: "Ollama ve OpenAI uyumlu yapay zekâ sohbet arayüzü",
			TaglineEN: "Self-hosted AI chat interface for Ollama & OpenAI APIs",
			DescTR:    "Yerel Ollama modelleri veya harici API anahtarlarıyla çalışan modern ChatGPT benzeri panel.",
			DescEN:    "Feature-rich self-hosted AI web interface supporting local Ollama and OpenAI-compatible APIs.",
			Icon:      "terminal", Logo: "open-webui", Tone: "violet", DefaultPort: 3080, Image: "ghcr.io/open-webui/open-webui:main",
			Compose: `services:
  open-webui:
    image: ghcr.io/open-webui/open-webui:main
    container_name: open-webui
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    volumes:
      - open_webui_data:/app/backend/data
volumes:
  open_webui_data:
`,
		},
		{
			ID: "n8n", Name: "n8n", Category: "productivity",
			TaglineTR: "Görsel iş akışı ve webhook otomasyon platformu",
			TaglineEN: "Visual workflow & API automation platform",
			DescTR:    "Telegram, e-posta, webhook, veritabanı ve AI ajanlarını sürükle-bırak ile birbirine bağla.",
			DescEN:    "Connect APIs, webhooks, databases and AI workflows visually on your own server.",
			Icon:      "activity", Logo: "n8n", Tone: "rose", DefaultPort: 5678, Image: "docker.n8n.io/n8nio/n8n:latest",
			Compose: `services:
  n8n:
    image: docker.n8n.io/n8nio/n8n:latest
    container_name: n8n
    restart: unless-stopped
    ports:
      - "{{PORT}}:5678"
    environment:
      - GENERIC_TIMEZONE=Europe/Istanbul
      - TZ=Europe/Istanbul
    volumes:
      - n8n_data:/home/node/.n8n
volumes:
  n8n_data:
`,
		},
		{
			ID: "memos", Name: "Memos", Category: "productivity",
			TaglineTR: "Hafif, hızlı kişisel not ve bilgi akışı uygulaması",
			TaglineEN: "Lightweight privacy-first note-taking service",
			DescTR:    "Markdown destekli, anlık arama ve etiketlemeli, tek konteynerlik hızlı kişisel not defteri.",
			DescEN:    "Fast Markdown note-taking hub with tags, search and zero clutter.",
			Icon:      "edit", Logo: "memos", Tone: "amber", DefaultPort: 5230, Image: "neosmemo/memos:stable",
			Compose: `services:
  memos:
    image: neosmemo/memos:stable
    container_name: memos
    restart: unless-stopped
    ports:
      - "{{PORT}}:5230"
    volumes:
      - memos_data:/var/opt/memos
volumes:
  memos_data:
`,
		},
		{
			ID: "actual-budget", Name: "Actual Budget", Category: "productivity",
			TaglineTR: "Yerel kişisel finans ve bütçe takip sistemi",
			TaglineEN: "Local-first personal finance & budgeting app",
			DescTR:    "Gelir, gider, taksit ve birikim hedeflerini tamamen kendi sunucunda gizlilikle yönet.",
			DescEN:    "Fast envelope-style budgeting and expense tracking hosted privately.",
			Icon:      "database", Logo: "actual-budget", Tone: "emerald", DefaultPort: 5006, Image: "docker.io/actualbudget/actual-server:latest",
			Compose: `services:
  actual:
    image: docker.io/actualbudget/actual-server:latest
    container_name: actual-budget
    restart: unless-stopped
    ports:
      - "{{PORT}}:5006"
    volumes:
      - actual_data:/data
volumes:
  actual_data:
`,
		},
		{
			ID: "beszel", Name: "Beszel", Category: "monitoring",
			TaglineTR: "Ultra-hafif çoklu sunucu ve Docker kaynak izleyicisi",
			TaglineEN: "Lightweight multi-server & Docker resource monitor",
			DescTR:    "Birden fazla Linux makinesinin CPU, RAM, disk ve Docker geçmişini düşük kaynakla izler.",
			DescEN:    "Track historical CPU, memory, disk and Docker metrics across multiple hosts.",
			Icon:      "activity", Logo: "beszel", Tone: "sky", DefaultPort: 8092, Image: "henrygd/beszel:latest",
			Compose: `services:
  beszel:
    image: henrygd/beszel:latest
    container_name: beszel
    restart: unless-stopped
    ports:
      - "{{PORT}}:8090"
    volumes:
      - beszel_data:/beszel_data
volumes:
  beszel_data:
`,
		},
		{
			ID: "freshrss", Name: "FreshRSS", Category: "tools",
			TaglineTR: "Hızlı ve reklamsız kişisel RSS haber okuyucu",
			TaglineEN: "Fast self-hosted RSS news aggregator",
			DescTR:    "Tüm blog, haber sitesi, YouTube kanalı ve GitHub sürümlerini tek temiz akışta topla.",
			DescEN:    "Follow blogs, news, releases and feeds cleanly without algorithms.",
			Icon:      "globe", Logo: "freshrss", Tone: "sky", DefaultPort: 8084, Image: "lscr.io/linuxserver/freshrss:latest",
			Compose: `services:
  freshrss:
    image: lscr.io/linuxserver/freshrss:latest
    container_name: freshrss
    restart: unless-stopped
    environment:
      - PUID=1000
      - PGID=1000
      - TZ=Europe/Istanbul
    ports:
      - "{{PORT}}:80"
    volumes:
      - freshrss_config:/config
volumes:
  freshrss_config:
`,
		},
		{
			ID: "it-tools", Name: "IT-Tools", Category: "tools",
			TaglineTR: "Geliştiriciler için 70+ yerel araç (JSON, JWT, Cron, Hash)",
			TaglineEN: "70+ handy local developer utilities in one web app",
			DescTR:    "Base64, JWT çözücü, Cron hesaplayıcı, QR üretici, Regex ve ağ araçları — tamamen çevrimdışı.",
			DescEN:    "Token generators, formatters, converters and network calculators running locally.",
			Icon:      "terminal", Logo: "it-tools", Tone: "emerald", DefaultPort: 8086, Image: "corentinth/it-tools:latest",
			Compose: `services:
  it-tools:
    image: corentinth/it-tools:latest
    container_name: it-tools
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
`,
		},
		{
			ID: "webtop", Name: "Webtop (Linux Masaüstü)", Category: "tools",
			TaglineTR: "Tarayıcı içinden tam Linux XFCE masaüstü (KasmVNC)",
			TaglineEN: "Full Linux XFCE desktop streamed directly in your browser",
			DescTR:    "Alcove Uzak Masaüstü penceresinin içinde ses ve pano destekli tam Linux masaüstü ortamı çalıştırır.",
			DescEN:    "Runs a complete Linux desktop accessible inside Alcove Remote Desktop via KasmVNC.",
			Icon:      "monitor", Logo: "linuxserver-io", Tone: "violet", DefaultPort: 3015, Image: "lscr.io/linuxserver/webtop:ubuntu-xfce",
			Compose: `services:
  webtop:
    image: lscr.io/linuxserver/webtop:ubuntu-xfce
    container_name: webtop
    restart: unless-stopped
    security_opt:
      - seccomp:unconfined
    environment:
      - PUID=1000
      - PGID=1000
      - TZ=Europe/Istanbul
    ports:
      - "{{PORT}}:3000"
    volumes:
      - webtop_config:/config
    shm_size: "1gb"
volumes:
  webtop_config:
`,
		},
		{
			ID: "guacamole", Name: "Apache Guacamole", Category: "tools",
			TaglineTR: "Windows/XRDP (3389), VNC ve SSH için tarayıcı tabanlı ağ geçidi",
			TaglineEN: "Clientless remote desktop gateway for RDP, VNC and SSH",
			DescTR:    "Windows/XRDP (3389), VNC ve SSH bağlantılarını istemcisiz olarak tarayıcıdan yönetmeni sağlar.",
			DescEN:    "Access Windows/XRDP (3389), VNC and SSH desktops from any browser without plugins.",
			Icon:      "monitor", Tone: "emerald", DefaultPort: 8085, Image: "guacamole/guacamole:latest",
			Compose: `services:
  guacd:
    image: guacamole/guacd:latest
    container_name: guacamole-guacd
    restart: unless-stopped
  guacamole:
    image: guacamole/guacamole:latest
    container_name: guacamole
    restart: unless-stopped
    depends_on:
      - guacd
    ports:
      - "{{PORT}}:8080"
    environment:
      - GUACD_HOSTNAME=guacd
      - GUACD_PORT=4822
`,
		},
	}
	for i := range items {
		items[i].Version = bundledVersions[items[i].ID]
	}
	return items
}

func Find(id string) (AppTemplate, bool) {
	for _, a := range All() {
		if a.ID == id {
			return a, true
		}
	}
	return AppTemplate{}, false
}
