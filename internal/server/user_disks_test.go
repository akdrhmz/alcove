package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanUserFolder(t *testing.T) {
	ok := map[string]string{
		"Aile":       "Aile",
		"Aile/Ömer":  "Aile/Ömer",
		" anne ":     "anne",
		"Aile/":      "Aile",
		"a/b/c":      "a/b/c",
		"veri-1_2.d": "veri-1_2.d",
	}
	for in, want := range ok {
		got, err := cleanUserFolder(in)
		if err != nil || got != want {
			t.Errorf("cleanUserFolder(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{"", " ", "/etc", "../x", "a/../b", "a//b", ".hidden", "a/.b", "a/b/c/d", "x|y", "x:y", "a\x00b", "a."}
	for _, in := range bad {
		if got, err := cleanUserFolder(in); err == nil {
			t.Errorf("cleanUserFolder(%q) = %q; want error", in, got)
		}
	}
}

func TestEnsureUserFolderRejectsNonEmptyAndSymlink(t *testing.T) {
	root := t.TempDir()
	target, err := ensureUserFolder(root, "Aile/Anne")
	if err != nil {
		t.Fatalf("create nested folder: %v", err)
	}
	if fi, err := os.Stat(target); err != nil || !fi.IsDir() {
		t.Fatalf("folder not created: %v", err)
	}
	if _, err := ensureUserFolder(root, "Aile/Anne"); err != nil {
		t.Fatalf("existing empty folder should be accepted: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "not.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureUserFolder(root, "Aile/Anne"); err == nil {
		t.Fatal("non-empty folder must be rejected")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureUserFolder(root, "link/x"); err == nil {
		t.Fatal("symlink segment must be rejected")
	}
}

func TestParseBlockDevicesIncludesWholeDiskWithFilesystem(t *testing.T) {
	raw := []byte(`{"blockdevices":[
		{"name":"sda","path":"/dev/sda","size":100,"fstype":null,"type":"disk","model":"Disk-A","rm":false,"tran":"sata","children":[
			{"name":"sda1","path":"/dev/sda1","size":50,"fstype":"ext4","type":"part","mountpoint":"/"}
		]},
		{"name":"sdb","path":"/dev/sdb","size":200,"fstype":"exfat","label":"USB","type":"disk","model":"USBStick","rm":true,"tran":"usb"},
		{"name":"sdc","path":"/dev/sdc","size":300,"fstype":null,"type":"disk","model":"Empty","rm":false,"tran":"sata","children":[
			{"name":"sdc1","path":"/dev/sdc1","size":300,"fstype":"vfat","type":"part"}
		]}
	]}`)
	devs, err := parseBlockDevices(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 3 {
		t.Fatalf("want 3 devices (sda1, sdb, sdc1), got %d: %+v", len(devs), devs)
	}
	byPath := map[string]blockDevice{}
	for _, d := range devs {
		byPath[d.Path] = d
	}
	if _, ok := byPath["/dev/sda"]; ok {
		t.Fatal("empty disk container must not be listed")
	}
	usb, ok := byPath["/dev/sdb"]
	if !ok || usb.Type != "disk" || usb.FSType != "exfat" || !usb.Removable || usb.Transport != "usb" {
		t.Fatalf("whole-disk USB filesystem missing metadata: %+v", usb)
	}
	part, ok := byPath["/dev/sdc1"]
	if !ok || part.Model != "Empty" || part.FSType != "vfat" {
		t.Fatalf("partition metadata not inherited: %+v", part)
	}
}

func TestDiskViewRemovableMountedRebindAndProtection(t *testing.T) {
	root := "/home/alice"
	cases := []struct {
		name       string
		d          blockDevice
		assignable bool
		folder     string
		reasonPart string
	}{
		{"unmounted part", blockDevice{Path: "/dev/sdb1", FSType: "ext4", Type: "part"}, true, "", ""},
		{"whole disk fs", blockDevice{Path: "/dev/sdb", FSType: "exfat", Type: "disk", Removable: true, Transport: "usb"}, true, "", ""},
		{"mounted removable outside", blockDevice{Path: "/dev/sdb1", FSType: "vfat", Type: "part", Removable: true, Transport: "usb", Mountpoint: "/media/alice/USB"}, true, "", "taşınabilir"},
		{"mounted internal outside", blockDevice{Path: "/dev/sda5", FSType: "ext4", Type: "part", Mountpoint: "/mnt/data"}, false, "", "bağlı"},
		{"mounted removable inside", blockDevice{Path: "/dev/sdb1", FSType: "ext4", Type: "part", Removable: true, Mountpoint: "/home/alice/Aile/USB"}, false, "Aile/USB", "çıkarılabilir"},
		{"mounted at root ancestor", blockDevice{Path: "/dev/sdd1", FSType: "ext4", Type: "part", Removable: true, Mountpoint: "/home"}, false, "", "dosya kökü"},
		{"swap", blockDevice{Path: "/dev/sda3", FSType: "swap", Type: "part", Mountpoint: "[SWAP]"}, false, "", "takas"},
		{"unsupported", blockDevice{Path: "/dev/sde1", FSType: "zfs", Type: "part"}, false, "", "desteklenmeyen"},
	}
	for _, tc := range cases {
		v := diskViewFor(root, tc.d)
		if v.Assignable != tc.assignable || v.Folder != tc.folder || !strings.Contains(v.Reason, tc.reasonPart) {
			t.Errorf("%s: got assignable=%v folder=%q reason=%q", tc.name, v.Assignable, v.Folder, v.Reason)
		}
	}
}

func TestUserDiskEndpointsAdminOnlyAndValidation(t *testing.T) {
	_, h := newTestServer(t)
	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var setupResp map[string]any
	if err := json.Unmarshal(raw, &setupResp); err != nil {
		t.Fatal(err)
	}
	admin.csrf, _ = setupResp["csrf"].(string)

	code, raw = admin.do(t, http.MethodPost, "/api/users", map[string]any{
		"username": "ogl", "password": "pass-1234", "folders": []string{}, "apps": []string{},
	})
	if code != http.StatusCreated {
		t.Fatalf("create member: %d %s", code, raw)
	}
	member := &familyTestClient{h: h}
	member.login(t, "ogl", "pass-1234")
	code, raw = member.do(t, http.MethodPost, "/api/auth/first-password", map[string]string{"current_password": "pass-1234", "new_password": "pass-5678"})
	if code != http.StatusOK {
		t.Fatalf("member first password: %d %s", code, raw)
	}
	if code, raw = member.do(t, http.MethodGet, "/api/users/disks", nil); code != http.StatusForbidden {
		t.Fatalf("member disk list expected 403, got %d %s", code, raw)
	}
	if code, raw = member.do(t, http.MethodPost, "/api/users/disks/mount", map[string]string{"device": "/dev/sda1", "folder": "Aile/X"}); code != http.StatusForbidden {
		t.Fatalf("member disk mount expected 403, got %d %s", code, raw)
	}

	code, raw = admin.do(t, http.MethodGet, "/api/users/disks", nil)
	if code == http.StatusInternalServerError {
		t.Skipf("lsblk unavailable in this environment: %s", raw)
	}
	if code != http.StatusOK {
		t.Fatalf("disk list: %d %s", code, raw)
	}
	var list struct {
		Items     []map[string]any `json:"items"`
		FilesRoot string           `json:"files_root"`
	}
	if err := json.Unmarshal(raw, &list); err != nil || list.Items == nil {
		t.Fatalf("disk list body: %s (%v)", raw, err)
	}

	for _, tc := range []struct {
		body map[string]any
		want int
	}{
		{map[string]any{"device": "/dev/alcove-nonexistent", "folder": "Aile/X"}, http.StatusBadRequest},
		{map[string]any{"device": "/dev/sda1", "folder": "../x"}, http.StatusBadRequest},
		{map[string]any{"device": "/dev/sda1", "folder": "/abs"}, http.StatusBadRequest},
		{map[string]any{"device": "sda1", "folder": "Aile/X"}, http.StatusBadRequest},
	} {
		code, raw = admin.do(t, http.MethodPost, "/api/users/disks/mount", tc.body)
		if code != tc.want {
			t.Errorf("mount %v: got %d %s; want %d", tc.body, code, raw, tc.want)
		}
	}

	for _, it := range list.Items {
		mp, _ := it["mountpoint"].(string)
		if mp == "" || strings.HasPrefix(mp, "[") {
			continue
		}
		dev, _ := it["path"].(string)
		if dev == "" {
			continue
		}
		code, raw = admin.do(t, http.MethodPost, "/api/users/disks/mount", map[string]any{"device": dev, "folder": "Aile/Mevcut"})
		if code != http.StatusConflict {
			t.Errorf("mounted device %s mount: got %d %s; want 409", dev, code, raw)
		}
		break
	}
}
