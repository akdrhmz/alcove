package system

import (
	"os"
	"os/user"
	"path/filepath"
	"syscall"
	"testing"
)

func TestParseMountInfoMajorMinor(t *testing.T) {
	raw := `28 1 259:2 / / rw,relatime shared:1 - ext4 /dev/root rw
35 28 8:17 / /mnt/My\040Disk rw,nosuid,nodev - ext4 /dev/sdb1 rw
invalid line`
	got := parseMountInfo(raw)
	if len(got) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(got), got)
	}
	if got[0].majMin != "259:2" || got[0].target != "/" || got[0].source != "/dev/root" || got[0].fstype != "ext4" {
		t.Fatalf("entry 0 = %+v", got[0])
	}
	if got[1].majMin != "8:17" || got[1].target != "/mnt/My Disk" || got[1].source != "/dev/sdb1" {
		t.Fatalf("entry 1 = %+v", got[1])
	}
}

func TestLinuxMajorMinor(t *testing.T) {
	// Standard Linux dev_t for 8:17 -> (8<<8)|17 = 2065
	maj, min := linuxMajorMinor((8 << 8) | 17)
	if maj != 8 || min != 17 {
		t.Fatalf("got %d:%d, want 8:17", maj, min)
	}
	// Extended minor > 255: major=259, minor=258 -> (259<<8) | (258&0xff) | ((258&^0xff)<<12)
	rdev := uint64(259<<8) | uint64(258&0xff) | (uint64(258&^0xff) << 12)
	maj, min = linuxMajorMinor(rdev)
	if maj != 259 || min != 258 {
		t.Fatalf("got %d:%d, want 259:258", maj, min)
	}
}

func TestLoadDiskConfFrom(t *testing.T) {
	curUser, err := user.Current()
	if err != nil || curUser.Uid == "0" {
		t.Skip("requires non-root current user")
	}

	dir := t.TempDir()
	baseDir := filepath.Join(dir, "files")
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Missing file fails closed
	if _, _, _, _, err := loadDiskConfFrom(filepath.Join(dir, "missing"), false); err == nil {
		t.Fatal("expected error for missing config file")
	}

	// 2. Non-root owned file fails closed with default expected owner (0:0)
	nonRootConf := filepath.Join(dir, "nonroot.conf")
	if err := os.WriteFile(nonRootConf, []byte("ALCOVE_DISK_BASE="+baseDir+"\nALCOVE_DISK_OWNER="+curUser.Username+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := loadDiskConfFrom(nonRootConf, false); err == nil {
		t.Fatal("expected error when config is not owned by root:root")
	}

	// Override expected owner to current user for remaining validation tests.
	origOwnerFn := diskConfExpectedOwner
	diskConfExpectedOwner = func() (uint32, uint32) {
		return uint32(os.Getuid()), uint32(os.Getgid())
	}
	t.Cleanup(func() { diskConfExpectedOwner = origOwnerFn })

	writeConf := func(name, content string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 3. Group/world writable config fails closed
	badPerm := writeConf("badperm.conf", "ALCOVE_DISK_BASE="+baseDir+"\nALCOVE_DISK_OWNER="+curUser.Username+"\n", 0o664)
	if _, _, _, _, err := loadDiskConfFrom(badPerm, false); err == nil {
		t.Fatal("expected error for group-writable config")
	}

	// 4. Root owner fails closed
	rootOwner := writeConf("rootowner.conf", "ALCOVE_DISK_BASE="+baseDir+"\nALCOVE_DISK_OWNER=root\n", 0o644)
	if _, _, _, _, err := loadDiskConfFrom(rootOwner, false); err == nil {
		t.Fatal("expected error for root owner")
	}

	// 5. Unsafe base "/" or "/root" fails closed
	slashBase := writeConf("slash.conf", "ALCOVE_DISK_BASE=/\nALCOVE_DISK_OWNER="+curUser.Username+"\n", 0o644)
	if _, _, _, _, err := loadDiskConfFrom(slashBase, false); err == nil {
		t.Fatal("expected error for base=/")
	}
	rootBase := writeConf("rootbase.conf", "ALCOVE_DISK_BASE=/root\nALCOVE_DISK_OWNER="+curUser.Username+"\n", 0o644)
	if _, _, _, _, err := loadDiskConfFrom(rootBase, false); err == nil {
		t.Fatal("expected error for base=/root")
	}

	// 6. Valid config succeeds and ignores env vars when allowEnv=false
	validConf := writeConf("valid.conf", "ALCOVE_DISK_BASE="+baseDir+"\nALCOVE_DISK_OWNER="+curUser.Username+"\n", 0o644)
	t.Setenv("ALCOVE_DISK_BASE", "/tmp/evil")
	t.Setenv("ALCOVE_DISK_OWNER", "root")
	gotBase, gotOwner, uid, _, err := loadDiskConfFrom(validConf, false)
	if err != nil {
		t.Fatalf("valid config failed: %v", err)
	}
	if gotBase != baseDir || gotOwner != curUser.Username || uid == 0 {
		t.Fatalf("unexpected valid config result: base=%q owner=%q uid=%d", gotBase, gotOwner, uid)
	}
}

func TestRemovableDeviceParentFallback(t *testing.T) {
	sysRoot := t.TempDir()
	// Simulate /sys/devices/.../sdb (with removable=1) and /sys/devices/.../sdb/sdb1 (partition without removable)
	devDir := filepath.Join(sysRoot, "devices", "sdb")
	partDir := filepath.Join(devDir, "sdb1")
	classBlock := filepath.Join(sysRoot, "class", "block")
	if err := os.MkdirAll(partDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(classBlock, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "removable"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(devDir, filepath.Join(classBlock, "sdb")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(partDir, filepath.Join(classBlock, "sdb1")); err != nil {
		t.Fatal(err)
	}

	if !removableDeviceIn(classBlock, "/dev/sdb") {
		t.Fatal("expected /dev/sdb to be removable")
	}
	if !removableDeviceIn(classBlock, "/dev/sdb1") {
		t.Fatal("expected partition /dev/sdb1 to inherit removable=1 from parent disk")
	}

	// Non-removable disk
	fixedDir := filepath.Join(sysRoot, "devices", "sda")
	fixedPart := filepath.Join(fixedDir, "sda1")
	if err := os.MkdirAll(fixedPart, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixedDir, "removable"), []byte("0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fixedPart, filepath.Join(classBlock, "sda1")); err != nil {
		t.Fatal(err)
	}
	if removableDeviceIn(classBlock, "/dev/sda1") {
		t.Fatal("expected /dev/sda1 to be non-removable")
	}
}

func TestMountFSTypeAndOptions(t *testing.T) {
	fs, data, chownAfter, err := mountFSTypeAndOptions("ntfs", 1000, 1000)
	if err != nil || fs != "ntfs3" || data != "uid=1000,gid=1000,umask=022" || chownAfter {
		t.Fatalf("ntfs mapping = (%q, %q, %v, %v)", fs, data, chownAfter, err)
	}
	if _, _, _, err := mountFSTypeAndOptions("fuseblk", 1000, 1000); err == nil {
		t.Fatal("expected fuseblk to be rejected")
	}
	fs, data, chownAfter, err = mountFSTypeAndOptions("ext4", 1000, 1000)
	if err != nil || fs != "ext4" || data != "" || !chownAfter {
		t.Fatalf("ext4 mapping = (%q, %q, %v, %v)", fs, data, chownAfter, err)
	}
}

func TestIsDirFDEmptyAndHolders(t *testing.T) {
	emptyDir := t.TempDir()
	fd, err := syscall.Open(emptyDir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)

	empty, err := isDirFDEmpty(fd)
	if err != nil || !empty {
		t.Fatalf("expected empty=true, got (%v, %v)", empty, err)
	}
	// Original fd must still be usable.
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		t.Fatalf("original fd closed prematurely: %v", err)
	}

	if err := os.WriteFile(filepath.Join(emptyDir, "file.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty, err = isDirFDEmpty(fd)
	if err != nil || empty {
		t.Fatalf("expected empty=false after adding file, got (%v, %v)", empty, err)
	}

	// Device holders check
	sysDev := t.TempDir()
	holdersDir := filepath.Join(sysDev, "8:1", "holders")
	if err := os.MkdirAll(holdersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if hasDeviceHolders(sysDev, "8:1") {
		t.Fatal("empty holders dir should return false")
	}
	if err := os.WriteFile(filepath.Join(holdersDir, "dm-0"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasDeviceHolders(sysDev, "8:1") {
		t.Fatal("non-empty holders dir should return true")
	}
}
