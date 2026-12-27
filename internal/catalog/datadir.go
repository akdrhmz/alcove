package catalog

import (
	"regexp"
	"strings"
)

// DataDirField describes one optional host-folder override for an app's
// primary data volume. Volume and Target match the exact Compose mount line
// (source:target, optionally read-only).
type DataDirField struct {
	LabelTR     string `json:"label_tr"`
	LabelEN     string `json:"label_en"`
	Placeholder string `json:"placeholder"`
	HelpTR      string `json:"help_tr"`
	HelpEN      string `json:"help_en"`
	Volume      string `json:"volume"`
	Target      string `json:"target"`
	ReadOnly    bool   `json:"read_only,omitempty"`
}

var appDataDirFields = map[string]DataDirField{
	"jellyfin": {
		LabelTR: "Medya klasörü (isteğe bağlı)", LabelEN: "Media folder (optional)",
		Placeholder: "/srv/filmler", HelpTR: "Mevcut film/dizi arşivini bağla. Boş bırakılırsa adlandırılmış birim kullanılır.",
		HelpEN: "Attach an existing media library. Empty uses the named volume.",
		Volume: "jellyfin_media", Target: "/media",
	},
	"immich": {
		LabelTR: "Kütüphane klasörü (isteğe bağlı)", LabelEN: "Library folder (optional)",
		Placeholder: "/srv/fotograflar", HelpTR: "Yüklenen fotoğraf/videoların ./library yerine bu klasörde tutulmasını sağlar. Boş bırakılırsa adlandırılmış birim kullanılır.",
		HelpEN: "Stores uploaded photos/videos in this host folder instead of the named upload volume.",
		Volume: "immich_upload", Target: "/data",
	},
	"navidrome": {
		LabelTR: "Müzik klasörü (salt okunur)", LabelEN: "Music folder (read-only)",
		Placeholder: "/srv/muzik", HelpTR: "Mevcut müzik arşivini salt okunur bağlar; uygulama bu klasörü değiştirmez.",
		HelpEN: "Mounts your music library read-only; the app cannot change it.",
		Volume: "navidrome_music", Target: "/music", ReadOnly: true,
	},
	"qbittorrent": {
		LabelTR: "İndirme klasörü (isteğe bağlı)", LabelEN: "Downloads folder (optional)",
		Placeholder: "/srv/indirilenler", HelpTR: "İndirilen dosyaların tutulacağı ana makine klasörü.",
		HelpEN: "Host folder where completed downloads are stored.",
		Volume: "qbittorrent_downloads", Target: "/downloads",
	},
	"paperless-ngx": {
		LabelTR: "Belge arşivi (media) klasörü", LabelEN: "Document archive (media) folder",
		Placeholder: "/srv/belgeler", HelpTR: "Taranan belgelerin arşiv kopyası bu klasörde tutulur; tüketilen dosyalar ayrı birimde kalır.",
		HelpEN: "Archived document copies live in this host folder; consumed files stay in the separate volume.",
		Volume: "paperless_media", Target: "/usr/src/paperless/media",
	},
	"homeassistant": {
		LabelTR: "Yapılandırma klasörü", LabelEN: "Configuration folder",
		Placeholder: "/srv/homeassistant", HelpTR: "Home Assistant yapılandırmasını ana makinede görünür tutar.",
		HelpEN: "Keeps Home Assistant configuration on the host.",
		Volume: "homeassistant_config", Target: "/config",
	},
	"openlist": {
		LabelTR: "Veri klasörü", LabelEN: "Data folder",
		Placeholder: "/srv/openlist", HelpTR: "OpenList veritabanı ve ayarları için ana makine klasörü.",
		HelpEN: "Host folder for OpenList database and settings.",
		Volume: "openlist_data", Target: "/opt/openlist/data",
	},
	"vaultwarden": {
		LabelTR: "Veri klasörü", LabelEN: "Data folder",
		Placeholder: "/srv/vaultwarden", HelpTR: "Kasa veritabanı ve ekleri bu klasörde tutulur; yedeğe dahil etmeyi unutma.",
		HelpEN: "Vault database and attachments live here; include it in backups.",
		Volume: "vaultwarden_data", Target: "/data",
	},
	"open-webui": {
		LabelTR: "Veri klasörü", LabelEN: "Data folder",
		Placeholder: "/srv/open-webui", HelpTR: "Sohbet geçmişi ve modeller için ana makine klasörü.",
		HelpEN: "Host folder for chat history and uploaded models.",
		Volume: "open_webui_data", Target: "/app/backend/data",
	},
	"memos": {
		LabelTR: "Veri klasörü", LabelEN: "Data folder",
		Placeholder: "/srv/memos", HelpTR: "Notlar ve ekler için ana makine klasörü.",
		HelpEN: "Host folder for notes and attachments.",
		Volume: "memos_data", Target: "/var/opt/memos",
	},
	"actual-budget": {
		LabelTR: "Veri klasörü", LabelEN: "Data folder",
		Placeholder: "/srv/butce", HelpTR: "Bütçe veritabanı için ana makine klasörü.",
		HelpEN: "Host folder for the budget database.",
		Volume: "actual_data", Target: "/data",
	},
	"n8n": {
		LabelTR: "Veri klasörü", LabelEN: "Data folder",
		Placeholder: "/srv/n8n", HelpTR: "İş akışları ve kimlik bilgileri bu klasörde tutulur; erişimi sınırla.",
		HelpEN: "Workflows and credentials live here; restrict access.",
		Volume: "n8n_data", Target: "/home/node/.n8n",
	},
}

// DataDirFieldFor returns the optional host-folder field of a known app.
func DataDirFieldFor(appID string) (DataDirField, bool) {
	f, ok := appDataDirFields[strings.ToLower(strings.TrimSpace(appID))]
	return f, ok
}

func quoteMeta(s string) string { return regexp.QuoteMeta(s) }

// ApplyAppDataDir replaces the known app's primary named-volume mount with a
// host bind mount when dir is non-empty. Unmatched/custom YAML stays intact.
func ApplyAppDataDir(compose, appID, dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return compose
	}
	f, ok := DataDirFieldFor(appID)
	if !ok || f.Volume == "" || f.Target == "" {
		return compose
	}
	pattern := `(?m)^([ \t]*-[ \t]*)["']?` + quoteMeta(f.Volume) + `:` + quoteMeta(f.Target) + `(:ro)?["']?[ \t]*$`
	re, err := regexp.Compile(pattern)
	if err != nil {
		return compose
	}
	return re.ReplaceAllStringFunc(compose, func(line string) string {
		m := re.FindStringSubmatch(line)
		if m == nil {
			return line
		}
		mode := m[2]
		if f.ReadOnly {
			// Fields declared read-only are always mounted :ro, whether or not
			// the template spelled it out.
			mode = ":ro"
		}
		quoted := `"` + dir + `:` + f.Target + mode + `"`
		return m[1] + quoted
	})
}
