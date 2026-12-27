package cloud

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Remote definitions are written straight into the rclone config file so
// credentials never appear on a command line (ps, /proc/<pid>/cmdline).
// Values that rclone stores obscured are encoded by `rclone obscure -`, which
// reads the secret from stdin; everything else is written verbatim.

var remoteOptionKeyRe = regexp.MustCompile(`^[a-z0-9_]+$`)

// rcloneObscuredOptions lists option keys rclone expects to be obscured in its
// config file (Pass/IsPassword options of the backends Alcove supports).
var rcloneObscuredOptions = map[string]bool{
	"pass":              true,
	"secret_access_key": true,
	"client_secret":     true,
	"key_file_pass":     true,
}

func rcloneObscure(ctx context.Context, bin, value string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, "obscure", "-")
	cmd.Stdin = strings.NewReader(value)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", formatCmdErr("parola şifrelenemedi", errb.Bytes(), err)
	}
	v := strings.TrimSpace(out.String())
	if v == "" {
		return "", errors.New("rclone obscure boş çıktı döndürdü")
	}
	return v, nil
}

func sanitizeConfigValue(key, value string) (string, error) {
	if strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("geçersiz satır sonu içeren ayar değeri: %s", key)
	}
	return value, nil
}

// updateRemoteSection merges pairs into the [name] section of cfgPath. When
// replace is true the section is overwritten; otherwise existing keys of the
// section are preserved and only the given keys are updated. New secret
// values are obscured before writing. Other sections are left byte-for-byte.
func updateRemoteSection(ctx context.Context, bin, cfgPath, name string, pairs [][2]string, replace bool) error {
	cleaned, err := sanitizeConfigValue("name", name)
	if err != nil || !validRemoteName(cleaned) {
		return fmt.Errorf("geçersiz uzak adı: %s", name)
	}
	rendered := make([][2]string, 0, len(pairs))
	for _, kv := range pairs {
		key := strings.ToLower(strings.TrimSpace(kv[0]))
		if !remoteOptionKeyRe.MatchString(key) {
			return fmt.Errorf("geçersiz rclone ayar adı: %s", kv[0])
		}
		val, verr := sanitizeConfigValue(key, kv[1])
		if verr != nil {
			return verr
		}
		if rcloneObscuredOptions[key] && val != "" {
			val, verr = rcloneObscure(ctx, bin, val)
			if verr != nil {
				return verr
			}
		}
		rendered = append(rendered, [2]string{key, val})
	}

	existing, _ := os.ReadFile(cfgPath)
	lines := strings.Split(strings.TrimRight(string(existing), "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = nil
	}

	header := "[" + cleaned + "]"
	var kept []string
	var curSection bool
	var oldKeys map[string]string
	if !replace {
		oldKeys = map[string]string{}
	}
	for _, ln := range lines {
		trim := strings.TrimSpace(ln)
		if strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
			curSection = trim == header
			if curSection {
				continue
			}
		}
		if curSection {
			if !replace {
				if k, v, ok := strings.Cut(trim, "="); ok {
					oldKeys[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
				}
			}
			continue
		}
		kept = append(kept, ln)
	}
	// Drop trailing blank lines left by a removed section.
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}

	merged := map[string]string{}
	var order []string
	addKey := func(k, v string) {
		if _, seen := merged[k]; !seen {
			order = append(order, k)
		}
		merged[k] = v
	}
	if oldKeys != nil {
		keys := make([]string, 0, len(oldKeys))
		for k := range oldKeys {
			keys = append(keys, k)
		}
		for i := 0; i < len(keys); i++ {
			for j := i + 1; j < len(keys); j++ {
				if keys[j] < keys[i] {
					keys[i], keys[j] = keys[j], keys[i]
				}
			}
		}
		if k, ok := oldKeys["type"]; ok {
			addKey("type", k)
		}
		for _, k := range keys {
			if k != "type" {
				addKey(k, oldKeys[k])
			}
		}
	}
	for _, kv := range rendered {
		addKey(kv[0], kv[1])
	}

	out := append([]string{}, kept...)
	if len(out) > 0 {
		out = append(out, "")
	}
	out = append(out, header)
	for _, k := range order {
		out = append(out, fmt.Sprintf("%s = %s", k, merged[k]))
	}
	data := strings.Join(out, "\n") + "\n"

	dir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".rclone-conf-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, cfgPath); err != nil {
		// Fallback for filesystems where rename across the same dir fails due to
		// ownership/permissions: write in place with 0600.
		if werr := os.WriteFile(cfgPath, []byte(data), 0o600); werr != nil {
			return werr
		}
	}
	_ = os.Chmod(cfgPath, 0o600)
	return nil
}

// splitPairArgs converts rclone-style "key=value" arguments into pairs.
func splitPairArgs(args []string) [][2]string {
	out := make([][2]string, 0, len(args))
	for _, a := range args {
		if k, v, ok := strings.Cut(a, "="); ok {
			out = append(out, [2]string{k, v})
		}
	}
	return out
}

// rcloneEnvName converts a backend name/option key to rclone's environment
// variable form (uppercase, non-alphanumerics replaced by underscores).
func rcloneEnvName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r - 32)
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}
