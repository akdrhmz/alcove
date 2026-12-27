package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/akdrhmz/alcove/internal/store"
)

// diskHelperPath is the root-owned helper that mounts a partition inside the
// files root. Alcove runs as a regular user, so mounting relies on the
// narrow sudoers rule documented in docs/DISK-ATAMA.md.
const diskHelperPath = "/usr/local/sbin/alcove-disk-helper"

var supportedDiskFS = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "btrfs": true, "xfs": true,
	"vfat": true, "exfat": true, "ntfs": true, "ntfs3": true, "fuseblk": true,
}

type blockDevice struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Size       uint64 `json:"size"`
	FSType     string `json:"fstype"`
	Label      string `json:"label"`
	Mountpoint string `json:"mountpoint"`
	Type       string `json:"type"`
	Model      string `json:"model"`
	Removable  bool   `json:"removable"`
	Transport  string `json:"transport"`
}

type diskView struct {
	blockDevice
	Folder     string `json:"folder,omitempty"`
	Assignable bool   `json:"assignable"`
	Reason     string `json:"reason,omitempty"`
}

type lsblkNode struct {
	Name       string      `json:"name"`
	Path       string      `json:"path"`
	Size       uint64      `json:"size"`
	FSType     string      `json:"fstype"`
	Label      string      `json:"label"`
	Mountpoint string      `json:"mountpoint"`
	Type       string      `json:"type"`
	Model      string      `json:"model"`
	RM         bool        `json:"rm"`
	Tran       string      `json:"tran"`
	Children   []lsblkNode `json:"children"`
}

// parseBlockDevices turns `lsblk -J` output into mountable block devices.
// Whole removable disks that carry a filesystem directly (superfloppy USB
// sticks) are included alongside partitions; empty disk containers are not.
func parseBlockDevices(out []byte) ([]blockDevice, error) {
	var parsed struct {
		Blockdevices []lsblkNode `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, err
	}
	devs := make([]blockDevice, 0)
	var walk func(nodes []lsblkNode, model, tran string, removable bool)
	walk = func(nodes []lsblkNode, model, tran string, removable bool) {
		for _, n := range nodes {
			if n.Model != "" {
				model = n.Model
			}
			if n.Tran != "" {
				tran = n.Tran
			}
			rem := removable || n.RM
			if n.Type == "part" || (n.Type == "disk" && strings.TrimSpace(n.FSType) != "") {
				p := n.Path
				if p == "" {
					p = "/dev/" + n.Name
				}
				devs = append(devs, blockDevice{
					Name:       n.Name,
					Path:       p,
					Size:       n.Size,
					FSType:     n.FSType,
					Label:      n.Label,
					Mountpoint: n.Mountpoint,
					Type:       n.Type,
					Model:      model,
					Removable:  rem,
					Transport:  tran,
				})
			}
			walk(n.Children, model, tran, rem)
		}
	}
	walk(parsed.Blockdevices, "", "", false)
	return devs, nil
}

// listBlockDevices returns the host partitions reported by lsblk.
func listBlockDevices(ctx context.Context) ([]blockDevice, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "lsblk", "-J", "-b", "-o", "NAME,PATH,SIZE,FSTYPE,LABEL,MOUNTPOINT,TYPE,MODEL,RM,TRAN").Output()
	if err != nil {
		return nil, errors.New("lsblk çalıştırılamadı")
	}
	devs, err := parseBlockDevices(out)
	if err != nil {
		return nil, errors.New("lsblk çıktısı okunamadı")
	}
	return devs, nil
}

func diskIsRemovable(d blockDevice) bool {
	return d.Removable || strings.EqualFold(strings.TrimSpace(d.Transport), "usb")
}

// diskFolderWithinRoot returns the relative folder when mountpoint is strictly
// inside root.
func diskFolderWithinRoot(root, mountpoint string) (string, bool) {
	if root == "" || mountpoint == "" || strings.HasPrefix(mountpoint, "[") {
		return "", false
	}
	root = filepath.Clean(root)
	mp := filepath.Clean(mountpoint)
	rel, err := filepath.Rel(root, mp)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// diskMountProtected reports whether mountpoint is the files root itself or an
// ancestor of it (for example /home backing /home/alice). Re-binding those
// mounts would remove the files root underneath Alcove, so they stay fixed.
func diskMountProtected(root, mountpoint string) bool {
	if root == "" || mountpoint == "" || strings.HasPrefix(mountpoint, "[") {
		return false
	}
	root = filepath.Clean(root)
	mp := filepath.Clean(mountpoint)
	if root == mp {
		return true
	}
	rel, err := filepath.Rel(mp, root)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func diskViewFor(root string, d blockDevice) diskView {
	v := diskView{blockDevice: d}
	if d.FSType == "swap" || d.Mountpoint == "[SWAP]" {
		v.Reason = "takas alanı"
		return v
	}
	supported := supportedDiskFS[d.FSType]
	if d.Mountpoint != "" {
		v.Reason = "bağlı"
		folder, inside := diskFolderWithinRoot(root, d.Mountpoint)
		if inside {
			v.Folder = folder
		}
		if !supported {
			if d.FSType == "" {
				v.Reason = "dosya sistemi yok"
			} else {
				v.Reason = "desteklenmeyen dosya sistemi: " + d.FSType
			}
			return v
		}
		if inside {
			if diskIsRemovable(d) {
				v.Reason = "çıkarılabilir · bağlı"
			}
			return v
		}
		if diskMountProtected(root, d.Mountpoint) {
			v.Reason = "bağlı (dosya kökü)"
			return v
		}
		if diskIsRemovable(d) {
			v.Assignable = true
			v.Reason = "çıkarılabilir · bağlı, hedefe taşınabilir"
		}
		return v
	}
	switch {
	case d.FSType == "":
		v.Reason = "dosya sistemi yok"
	case !supported:
		v.Reason = "desteklenmeyen dosya sistemi: " + d.FSType
	default:
		v.Assignable = true
	}
	return v
}

// cleanUserFolder normalizes a relative folder path inside the files root.
// It rejects absolute paths, dot segments, hidden names and control or shell
// unfriendly characters; at most three nested folders are allowed.
func cleanUserFolder(raw string) (string, error) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return "", errors.New("klasör adı boş")
	}
	if strings.HasPrefix(raw, "/") {
		return "", errors.New("klasör yolu köke göreli olmalı")
	}
	raw = strings.TrimRight(raw, "/")
	parts := strings.Split(raw, "/")
	if len(parts) > 3 {
		return "", errors.New("en fazla 3 klasör katmanı kullanılabilir")
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") {
			return "", errors.New("geçersiz klasör adı")
		}
		if utf8.RuneCountInString(part) > 64 {
			return "", errors.New("klasör adı çok uzun")
		}
		if strings.HasSuffix(part, ".") {
			return "", errors.New("klasör adı noktayla bitemez")
		}
		for _, r := range part {
			if r == '/' || r == '\\' || unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*`, r) {
				return "", errors.New("klasör adında geçersiz karakter var")
			}
		}
		out = append(out, part)
	}
	res := strings.Join(out, "/")
	if len(res) > 160 {
		return "", errors.New("klasör yolu çok uzun")
	}
	return res, nil
}

// ensureUserFolder creates the folder chain under root without following any
// existing symlink. The final folder must be new or empty so a mount never
// hides existing files.
func ensureUserFolder(root, rel string) (string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", errors.New("dosya kökü çözülemedi")
	}
	cur := rootAbs
	var created []string
	cleanup := func() {
		for i := len(created) - 1; i >= 0; i-- {
			_ = os.Remove(created[i])
		}
	}
	for _, part := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, part)
		info, lerr := os.Lstat(cur)
		if os.IsNotExist(lerr) {
			if merr := os.Mkdir(cur, 0o755); merr != nil {
				cleanup()
				return "", errors.New("klasör oluşturulamadı")
			}
			created = append(created, cur)
			continue
		}
		if lerr != nil {
			cleanup()
			return "", errors.New("klasör okunamadı")
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			cleanup()
			return "", errors.New("klasör yolu başka bir dosyayla çakışıyor")
		}
	}
	entries, err := os.ReadDir(cur)
	if err != nil {
		cleanup()
		return "", errors.New("klasör okunamadı")
	}
	if len(entries) > 0 {
		cleanup()
		return "", errors.New("hedef klasör boş değil")
	}
	return cur, nil
}

// ---- Disk partition endpoints (administrator only) ----

func (s *Server) handleUserDisks(w http.ResponseWriter, r *http.Request, _ store.Session) {
	devs, err := listBlockDevices(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "diskler listelenemedi")
		return
	}
	root := ""
	if s.files != nil && s.files.Root() != "" {
		if p, aerr := filepath.Abs(s.files.Root()); aerr == nil {
			root = filepath.Clean(p)
		}
	}
	items := make([]diskView, 0, len(devs))
	for _, d := range devs {
		items = append(items, diskViewFor(root, d))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "files_root": root})
}

func (s *Server) handleUserDiskMount(w http.ResponseWriter, r *http.Request, _ store.Session) {
	if s.files == nil || s.files.Root() == "" {
		writeErr(w, http.StatusServiceUnavailable, "dosya kökü tanımlı değil")
		return
	}
	var body struct {
		Device string `json:"device"`
		Folder string `json:"folder"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	folder, err := cleanUserFolder(body.Folder)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	devPath := strings.TrimSpace(body.Device)
	if !strings.HasPrefix(devPath, "/dev/") || strings.ContainsAny(devPath, " \t\r\n") {
		writeErr(w, http.StatusBadRequest, "geçersiz aygıt yolu")
		return
	}
	devs, err := listBlockDevices(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "diskler listelenemedi")
		return
	}
	var dev *blockDevice
	for i := range devs {
		if devs[i].Path == devPath {
			dev = &devs[i]
			break
		}
	}
	if dev == nil {
		writeErr(w, http.StatusBadRequest, "seçilen disk bölümü bulunamadı")
		return
	}
	rootAbs, rerr := filepath.Abs(s.files.Root())
	if rerr != nil {
		writeErr(w, http.StatusInternalServerError, "dosya kökü çözülemedi")
		return
	}
	rootAbs = filepath.Clean(rootAbs)
	targetFolder := filepath.Join(rootAbs, filepath.FromSlash(folder))
	alreadyMounted := dev.Mountpoint != "" && dev.Mountpoint != "[SWAP]"
	if alreadyMounted {
		if filepath.Clean(dev.Mountpoint) == filepath.Clean(targetFolder) {
			writeErr(w, http.StatusConflict, "bölüm zaten bu klasöre bağlı: "+dev.Mountpoint)
			return
		}
		if _, inside := diskFolderWithinRoot(rootAbs, dev.Mountpoint); inside || !diskIsRemovable(*dev) || diskMountProtected(rootAbs, dev.Mountpoint) {
			writeErr(w, http.StatusConflict, "bölüm zaten bağlı: "+dev.Mountpoint)
			return
		}
		// A removable partition mounted outside the files root (desktop
		// automount) may be unmounted and mounted at the selected folder.
	}
	if dev.FSType == "swap" || dev.Mountpoint == "[SWAP]" {
		writeErr(w, http.StatusBadRequest, "takas alanı bağlanamaz")
		return
	}
	if dev.FSType == "" {
		writeErr(w, http.StatusBadRequest, "bölümde dosya sistemi yok (önce biçimlendirilmeli)")
		return
	}
	if !supportedDiskFS[dev.FSType] {
		writeErr(w, http.StatusBadRequest, "desteklenmeyen dosya sistemi: "+dev.FSType)
		return
	}
	if _, serr := os.Stat(diskHelperPath); serr != nil {
		writeErr(w, http.StatusServiceUnavailable, "disk bağlama yardımcısı kurulu değil")
		return
	}
	target, err := ensureUserFolder(s.files.Root(), folder)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sudo", "-n", diskHelperPath, "mount", devPath, target).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = "yardımcı çalıştırılamadı"
		}
		if strings.Contains(msg, "a password is required") || strings.Contains(msg, "a terminal is required") {
			msg = "sudo izni yok (alcove-disk kuralı kurulu değil ya da kullanıcı farklı)"
		}
		if runes := []rune(msg); len(runes) > 300 {
			msg = string(runes[:300])
		}
		writeErr(w, http.StatusBadGateway, "bölüm bağlanamadı: "+msg)
		return
	}
	// Confirm from lsblk that the partition is now mounted where we asked.
	mounted := false
	if after, lerr := listBlockDevices(r.Context()); lerr == nil {
		for _, d := range after {
			if d.Path == devPath && filepath.Clean(d.Mountpoint) == filepath.Clean(target) {
				mounted = true
				break
			}
		}
	}
	if !mounted {
		writeErr(w, http.StatusBadGateway, "bölüm bağlandı ama bağlama noktası doğrulanamadı")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"device":     devPath,
		"folder":     folder,
		"mountpoint": target,
		"rebound":    alreadyMounted,
	})
}
