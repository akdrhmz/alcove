package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var versionID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
var versionValue = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,79}$`)

// Version reads package metadata, not the Compose schema, a sidecar tag or a registry release.
func (c *CommunityClient) Version(ctx context.Context, source, id string) (string, error) {
	if !versionID.MatchString(id) || strings.Contains(id, "..") {
		return "", errors.New("geçersiz paket")
	}
	var path string
	switch source {
	case "casaos":
		path = "IceWhaleTech/CasaOS-AppStore/main/Apps/" + url.PathEscape(id) + "/docker-compose.yml"
	case "umbrel":
		path = "getumbrel/umbrel-apps/master/" + url.PathEscape(id) + "/umbrel-app.yml"
	case "runtipi":
		path = "runtipi/runtipi-appstore/master/apps/" + url.PathEscape(id) + "/config.json"
	default:
		return "", errors.New("bilinmeyen kaynak")
	}
	body, err := c.fetchText(ctx, "https://raw.githubusercontent.com/"+path)
	if err != nil {
		return "", err
	}
	return packageVersion(source, body), nil
}

func packageVersion(source, body string) string {
	var value string
	switch source {
	case "runtipi":
		var cfg struct {
			Version string `json:"version"`
		}
		if json.Unmarshal([]byte(body), &cfg) == nil {
			value = cfg.Version
		}
	case "umbrel", "casaos":
		// Only accept simple scalars at the expected level. Do not guess on unfamiliar YAML.
		inMeta := false
		for _, line := range strings.Split(body, "\n") {
			if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			if source == "casaos" {
				if !strings.HasPrefix(line, " ") {
					inMeta = strings.TrimSpace(line) == "x-casaos:"
				}
				if !inMeta || !strings.HasPrefix(line, "  ") {
					continue
				}
				line = line[2:]
			}
			if raw, ok := strings.CutPrefix(line, "version:"); ok {
				raw, _, _ = strings.Cut(raw, " #")
				value = strings.Trim(strings.TrimSpace(raw), `"'`)
				break
			}
		}
	}
	if !versionValue.MatchString(value) {
		return ""
	}
	return value
}
