package system

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// Disk helper: mounts/unmounts partitions strictly inside the configured files
// root. It is the single source of truth (installed as a thin wrapper around
// `alcove disk-helper`). All target paths are opened with openat2 relative
// to the base directory with RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS, so a
// symlink swap between validation and the mount syscall cannot redirect the
// operation outside the files root or onto the files root itself.

const (
	openat2ResolveNoSymlinks = 0x04
	openat2ResolveBeneath    = 0x08
	// openat2 is syscall 437 on amd64 and arm64 (same number on both).
	sysOpenat2 = 437
	// Linux UMOUNT_NOFOLLOW from <sys/mount.h>.
	umountNoFollow = 0x8

	efiSystemPartGUID = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"
)

// diskConfExpectedOwner returns the required uid/gid for the disk helper config
// file. Always root:root in production; overridden only in unit tests.
var diskConfExpectedOwner = func() (uint32, uint32) { return 0, 0 }

type openHow struct {
	flags   uint64
	mode    uint64
	resolve uint64
}

var diskDeviceRe = regexp.MustCompile(`^/dev/[A-Za-z0-9][A-Za-z0-9._-]*$`)

type diskMount struct {
	majMin string
	source string
	target string
	fstype string
}

func readMountInfo() []diskMount {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	return parseMountInfo(string(b))
}

func parseMountInfo(raw string) []diskMount {
	var out []diskMount
	for _, line := range strings.Split(raw, "\n") {
		if e, ok := parseMountInfoLine(line); ok {
			out = append(out, e)
		}
	}
	return out
}

func unescapeMountField(s string) string {
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}

func parseMountInfoLine(line string) (diskMount, bool) {
	fields := strings.Fields(line)
	if len(fields) < 7 {
		return diskMount{}, false
	}
	sep := -1
	for i, fl := range fields {
		if fl == "-" {
			sep = i
			break
		}
	}
	if sep < 0 || sep+2 >= len(fields) {
		return diskMount{}, false
	}
	return diskMount{
		majMin: fields[2],
		target: unescapeMountField(fields[4]),
		fstype: fields[sep+1],
		source: unescapeMountField(fields[sep+2]),
	}, true
}

func linuxMajorMinor(rdev uint64) (uint32, uint32) {
	major := uint32((rdev>>8)&0xfff) | uint32((rdev>>32)&^uint64(0xfff))
	minor := uint32(rdev&0xff) | uint32((rdev>>12)&^uint64(0xff))
	return major, minor
}

func loadDiskConf() (base, owner string, uid, gid int, err error) {
	// Never trust caller environment variables when running privileged as root.
	return loadDiskConfFrom("/etc/default/alcove-disk", os.Geteuid() != 0)
}

func loadDiskConfFrom(confPath string, allowEnv bool) (base, owner string, uid, gid int, err error) {
	if allowEnv {
		if v := os.Getenv("ALCOVE_DISK_CONF"); v != "" {
			confPath = v
		}
	}
	fi, err := os.Lstat(confPath)
	if err != nil {
		return "", "", 0, 0, diskFail("yapılandırma dosyası okunamadı (%s): %v", confPath, err)
	}
	if !fi.Mode().IsRegular() {
		return "", "", 0, 0, diskFail("yapılandırma dosyası normal bir dosya olmalı: %s", confPath)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return "", "", 0, 0, diskFail("yapılandırma dosyası sahipliği doğrulanamadı: %s", confPath)
	}
	wantUID, wantGID := diskConfExpectedOwner()
	if st.Uid != wantUID || st.Gid != wantGID {
		return "", "", 0, 0, diskFail("yapılandırma dosyası root:root sahipliğinde olmalı: %s", confPath)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return "", "", 0, 0, diskFail("yapılandırma dosyası grup veya diğer kullanıcılar tarafından yazılabilir olmamalı: %s", confPath)
	}
	data, err := os.ReadFile(confPath)
	if err != nil {
		return "", "", 0, 0, diskFail("yapılandırma dosyası okunamadı (%s): %v", confPath, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(k) {
		case "ALCOVE_DISK_BASE":
			base = v
		case "ALCOVE_DISK_OWNER":
			owner = v
		}
	}
	if allowEnv {
		if v := os.Getenv("ALCOVE_DISK_BASE"); v != "" {
			base = v
		}
		if v := os.Getenv("ALCOVE_DISK_OWNER"); v != "" {
			owner = v
		}
	}
	if base == "" || !filepath.IsAbs(base) {
		return "", "", 0, 0, diskFail("ALCOVE_DISK_BASE mutlak bir yol olmalı")
	}
	base = filepath.Clean(base)
	if base == "/" || base == "/root" || strings.HasPrefix(base, "/root/") {
		return "", "", 0, 0, diskFail("ALCOVE_DISK_BASE güvensiz bir dizin olamaz: %s", base)
	}
	if owner == "" {
		return "", "", 0, 0, diskFail("ALCOVE_DISK_OWNER tanımlı olmalı")
	}
	uid, gid, err = lookupIDs(owner)
	if err != nil {
		return "", "", 0, 0, err
	}
	if uid == 0 {
		return "", "", 0, 0, diskFail("ALCOVE_DISK_OWNER root olamaz")
	}
	return base, owner, uid, gid, nil
}

func diskFail(format string, a ...any) error { return fmt.Errorf(format, a...) }

// openTargetUnder opens target relative to the (already resolved) base using
// openat2 with RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS. Returns the opened dir fd
// and the canonical expected path of the target.
func openTargetUnder(baseReal, target string) (int, string, error) {
	t := filepath.Clean(target)
	rel, err := filepath.Rel(baseReal, t)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return -1, "", diskFail("hedef dosya kökünün dışında: %s", target)
	}
	baseFD, err := syscall.Open(baseReal, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, "", diskFail("dosya kökü açılamadı (%s): %v", baseReal, err)
	}
	defer syscall.Close(baseFD)

	how := openHow{
		flags:   syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW,
		resolve: openat2ResolveBeneath | openat2ResolveNoSymlinks,
	}
	relp, err := syscall.BytePtrFromString(rel)
	if err != nil {
		return -1, "", diskFail("geçersiz hedef: %v", err)
	}
	fd, _, errno := syscall.Syscall6(sysOpenat2, uintptr(baseFD), uintptr(unsafe.Pointer(relp)),
		uintptr(unsafe.Pointer(&how)), unsafe.Sizeof(how), 0, 0)
	runtime.KeepAlive(relp)
	if errno == syscall.ENOSYS || errno == syscall.EINVAL {
		// Older kernel without openat2: fall back to a no-follow open of the
		// canonical path after a full symlink evaluation.
		real, rerr := filepath.EvalSymlinks(t)
		if rerr != nil {
			return -1, "", diskFail("hedef klasör yok: %s", target)
		}
		if real != t || real == baseReal || !strings.HasPrefix(real, baseReal+string(os.PathSeparator)) {
			return -1, "", diskFail("hedef dosya kökünün dışında veya sembolik bağlantı içeriyor: %s", target)
		}
		ffd, ferr := syscall.Open(real, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if ferr != nil {
			return -1, "", diskFail("hedef klasör açılamadı: %s", target)
		}
		return ffd, real, nil
	}
	if errno != 0 {
		return -1, "", diskFail("hedef klasör güvenli açılamadı (%s): %v", target, errno)
	}
	return int(fd), filepath.Join(baseReal, rel), nil
}

func lookupIDs(name string) (int, int, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return 0, 0, diskFail("kullanıcı bulunamadı: %s", name)
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 != nil || err2 != nil {
		return 0, 0, diskFail("kullanıcı kimliği okunamadı: %s", name)
	}
	return uid, gid, nil
}

func blkidTag(dev, tag string) string {
	for _, args := range [][]string{
		{"-o", "value", "-s", tag, "--", dev},
		{"-p", "-o", "value", "-s", tag, "--", dev},
	} {
		cmd := exec.Command("blkid", args...)
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
		out, err := cmd.Output()
		if err == nil {
			if v := strings.TrimSpace(string(out)); v != "" {
				return v
			}
		}
	}
	return ""
}

func blkidType(dev string) string {
	return blkidTag(dev, "TYPE")
}

func isEFISystemPartition(dev, fstype string) bool {
	pt := blkidTag(dev, "PART_ENTRY_TYPE")
	if strings.EqualFold(pt, efiSystemPartGUID) || strings.EqualFold(pt, "0xef") {
		return true
	}
	if fstype == "vfat" {
		if strings.EqualFold(blkidTag(dev, "PART_ENTRY_NAME"), "EFI System Partition") {
			return true
		}
	}
	return false
}

func hasDeviceHolders(sysDevBlockRoot, majMin string) bool {
	if majMin == "" {
		return false
	}
	entries, err := os.ReadDir(filepath.Join(sysDevBlockRoot, majMin, "holders"))
	return err == nil && len(entries) > 0
}

func removableDevice(dev string) bool {
	return removableDeviceIn("/sys/class/block", dev)
}

func removableDeviceIn(sysBlockRoot, dev string) bool {
	name := strings.TrimPrefix(dev, "/dev/")
	if name == "" || strings.Contains(name, "/") {
		return false
	}
	entry := filepath.Join(sysBlockRoot, name)
	if b, err := os.ReadFile(filepath.Join(entry, "removable")); err == nil {
		return strings.TrimSpace(string(b)) == "1"
	}
	resolved, err := filepath.EvalSymlinks(entry)
	if err != nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(resolved, "..", "removable"))
	return err == nil && strings.TrimSpace(string(b)) == "1"
}

func mountFSTypeAndOptions(blkidFS string, uid, gid int) (fsType, data string, chownAfter bool, err error) {
	switch blkidFS {
	case "ext2", "ext3", "ext4", "btrfs", "xfs":
		return blkidFS, "", true, nil
	case "vfat", "exfat":
		return blkidFS, fmt.Sprintf("uid=%d,gid=%d,umask=022", uid, gid), false, nil
	case "ntfs", "ntfs3":
		return "ntfs3", fmt.Sprintf("uid=%d,gid=%d,umask=022", uid, gid), false, nil
	case "":
		return "", "", false, diskFail("dosya sistemi tanınmıyor (bölüm biçimlendirilmemiş olabilir)")
	default:
		return "", "", false, diskFail("desteklenmeyen dosya sistemi: %s", blkidFS)
	}
}

func isDirFDEmpty(fd int) (bool, error) {
	dupFD, err := syscall.Dup(fd)
	if err != nil {
		return false, err
	}
	syscall.CloseOnExec(dupFD)
	f := os.NewFile(uintptr(dupFD), "")
	defer f.Close()
	_, _ = syscall.Seek(dupFD, 0, io.SeekStart)
	names, err := f.Readdirnames(1)
	if err == io.EOF {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return len(names) == 0, nil
}

func withDirFD(fd int, fn func() error) error {
	orig, err := syscall.Open(".", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(orig)
	if err := syscall.Fchdir(fd); err != nil {
		return err
	}
	defer func() { _ = syscall.Fchdir(orig) }()
	return fn()
}

func diskHelperMount(dev, target, baseReal string, uid, gid int) error {
	if !diskDeviceRe.MatchString(dev) {
		return diskFail("geçersiz aygıt yolu: %s", dev)
	}
	st, err := os.Lstat(dev)
	if err != nil {
		return diskFail("blok aygıtı bulunamadı: %s", dev)
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return diskFail("aygıt sembolik bağlantı olamaz: %s", dev)
	}
	if st.Mode()&os.ModeDevice == 0 || st.Mode()&os.ModeCharDevice != 0 {
		return diskFail("blok aygıtı değil: %s", dev)
	}
	devStat, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return diskFail("aygıt kimliği okunamadı: %s", dev)
	}
	devMaj, devMin := linuxMajorMinor(uint64(devStat.Rdev))
	devMajMin := fmt.Sprintf("%d:%d", devMaj, devMin)
	if hasDeviceHolders("/sys/dev/block", devMajMin) {
		return diskFail("aygıt başka bir depolama katmanı (LVM/RAID/şifreli) tarafından kullanılıyor: %s", dev)
	}

	fd, canon, err := openTargetUnder(baseReal, target)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	var preStat syscall.Stat_t
	if err := syscall.Fstat(fd, &preStat); err != nil {
		return diskFail("hedef klasör okunamadı: %v", err)
	}
	if int(preStat.Uid) != uid {
		return diskFail("hedef klasör beklenen kullanıcıya ait değil")
	}
	empty, err := isDirFDEmpty(fd)
	if err != nil {
		return diskFail("hedef klasör içeriği kontrol edilemedi: %v", err)
	}
	if !empty {
		return diskFail("hedef klasör boş değil: %s", canon)
	}

	mounts := readMountInfo()
	for _, m := range mounts {
		if m.source != dev && (m.majMin == "" || m.majMin != devMajMin) {
			continue
		}
		if m.target == canon {
			return diskFail("aygıt zaten bu klasöre bağlı: %s", dev)
		}
		// Never unmount the files root itself or an ancestor/mount backing it.
		if m.target == "/" || m.target == baseReal || strings.HasPrefix(baseReal, m.target+"/") {
			return diskFail("dosya kökünü taşıyan bağlantı taşınamaz: %s", m.target)
		}
		if strings.HasPrefix(m.target, baseReal+"/") {
			return diskFail("aygıt başka bir Alcove klasörüne bağlı: %s", m.target)
		}
		if !removableDevice(dev) {
			return diskFail("aygıt bağlı ve çıkarılabilir değil, bağlantı kaldırılmadı: %s", m.target)
		}
		if err := syscall.Unmount(m.target, umountNoFollow); err != nil {
			return diskFail("mevcut çıkarılabilir bağlantı kaldırılamadı (%s): %v", m.target, err)
		}
	}
	for _, m := range mounts {
		if m.target == canon {
			return diskFail("hedef klasör zaten bağlı: %s", canon)
		}
	}

	fstype := blkidType(dev)
	if isEFISystemPartition(dev, fstype) {
		return diskFail("EFI sistem bölümü bağlanamaz: %s", dev)
	}
	mountFS, data, chownAfter, err := mountFSTypeAndOptions(fstype, uid, gid)
	if err != nil {
		return err
	}
	var flags uintptr = syscall.MS_NOATIME | syscall.MS_NOSUID | syscall.MS_NODEV

	err = withDirFD(fd, func() error {
		// Target is "." relative to the cwd set from the pinned dir fd: the
		// kernel resolves it from the inode itself, not the user path.
		return syscall.Mount(dev, ".", mountFS, flags, data)
	})
	if err != nil {
		return diskFail("bağlama başarısız (%s → %s): %v", dev, canon, err)
	}
	if chownAfter {
		mountedFD, _, oerr := openTargetUnder(baseReal, canon)
		if oerr == nil {
			var newStat syscall.Stat_t
			if syscall.Fstat(mountedFD, &newStat) == nil && newStat.Dev != preStat.Dev {
				_ = syscall.Fchown(mountedFD, uid, gid)
			}
			_ = syscall.Close(mountedFD)
		}
	}
	return nil
}

func diskHelperUnmount(target, baseReal string) error {
	t := filepath.Clean(target)
	rel, err := filepath.Rel(baseReal, t)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return diskFail("hedef dosya kökünün dışında: %s", target)
	}
	parentRel := filepath.Dir(rel)
	baseName := filepath.Base(rel)
	if baseName == "" || baseName == "." || baseName == ".." {
		return diskFail("geçersiz hedef: %s", target)
	}

	var parentFD int
	var canon string
	if parentRel == "." {
		parentFD, err = syscall.Open(baseReal, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
		if err != nil {
			return diskFail("dosya kökü açılamadı (%s): %v", baseReal, err)
		}
		canon = filepath.Join(baseReal, baseName)
	} else {
		var parentCanon string
		parentFD, parentCanon, err = openTargetUnder(baseReal, filepath.Join(baseReal, parentRel))
		if err != nil {
			return err
		}
		canon = filepath.Join(parentCanon, baseName)
	}
	defer syscall.Close(parentFD)

	found := false
	for _, m := range readMountInfo() {
		if m.target == canon {
			found = true
			break
		}
	}
	if !found {
		return diskFail("hedef bağlı değil: %s", canon)
	}
	return withDirFD(parentFD, func() error {
		if err := syscall.Unmount(baseName, umountNoFollow); err != nil {
			return diskFail("bağlantı kaldırılamadı (%s): %v", canon, err)
		}
		return nil
	})
}

// RunDiskHelper implements `alcove disk-helper mount|unmount ...`; it must
// run as root (the installed wrapper is called through a narrow sudoers rule).
func RunDiskHelper(args []string) int {
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "alcove-disk-helper: root olarak çalıştırılmalı")
		return 1
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "alcove-disk-helper: kullanım: mount <aygıt> <hedef> | unmount <hedef>")
		return 1
	}
	base, _, uid, gid, err := loadDiskConf()
	if err != nil {
		fmt.Fprintf(os.Stderr, "alcove-disk-helper: %v\n", err)
		return 1
	}
	baseReal, err := filepath.EvalSymlinks(base)
	if err != nil {
		fmt.Fprintf(os.Stderr, "alcove-disk-helper: dosya kökü çözümlenemedi (%s): %v\n", base, err)
		return 1
	}
	if baseReal == "/" || baseReal == "/root" || strings.HasPrefix(baseReal, "/root/") {
		fmt.Fprintf(os.Stderr, "alcove-disk-helper: güvensiz dosya kökü: %s\n", baseReal)
		return 1
	}
	op := args[0]
	switch op {
	case "mount":
		if len(args) != 3 {
			fmt.Fprintln(os.Stderr, "alcove-disk-helper: mount için aygıt ve hedef gerekli")
			return 1
		}
		if err := diskHelperMount(args[1], args[2], baseReal, uid, gid); err != nil {
			fmt.Fprintf(os.Stderr, "alcove-disk-helper: %v\n", err)
			return 1
		}
	case "unmount":
		if len(args) != 2 {
			fmt.Fprintln(os.Stderr, "alcove-disk-helper: unmount için hedef klasör gerekli")
			return 1
		}
		if err := diskHelperUnmount(args[1], baseReal); err != nil {
			fmt.Fprintf(os.Stderr, "alcove-disk-helper: %v\n", err)
			return 1
		}
	default:
		fmt.Fprintf(os.Stderr, "alcove-disk-helper: bilinmeyen komut: %s\n", op)
		return 1
	}
	return 0
}
