package catalog

// bundledVersions mirrors the version field in
// akdrhmz/alcove-apps index.json so the storefront still shows concrete
// release numbers when the GitHub catalog is unreachable and the bundled
// templates are used. Keep both lists in sync and bump TemplateRevision when
// these values change.
var bundledVersions = map[string]string{
	"adguardhome":   "1.0.3",
	"jellyfin":      "12.4",
	"uptime-kuma":   "2.5.13",
	"vaultwarden":   "1.38.0",
	"stirling-pdf":  "3.6.2",
	"filebrowser":   "2.63.23",
	"openlist":      "4.2.10",
	"syncthing":     "2.2.0",
	"homeassistant": "2026.12.3",
	"npm":           "2.17.1",
	"dozzle":        "11.6.6",
	"qbittorrent":   "5.3.1",
	"portainer":     "2.45.6",
	"homepage":      "2.11.0",
	"nextcloud":     "35.0.4",
	"immich":        "4.0.1",
	"paperless-ngx": "3.6.3",
	"navidrome":     "0.66.0",
	"open-webui":    "0.14.3",
	"n8n":           "3.7.6",
	"memos":         "26.11.3",
	"actual-budget": "26.12.0",
	"beszel":        "0.21.2",
	"freshrss":      "1.31.1",
	"it-tools":      "2024.10.22",
	"webtop":        "e3522475-ls18",
	"guacamole":     "1.6.0",
}
