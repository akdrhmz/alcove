package system

import (
	"fmt"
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
)

type openHow struct {
	flags   uint64
	mode    uint64
	resolve uint64
}

var diskDeviceRe = regexp.MustCompile(`^/dev/[A-Za-z0-9][A-Za-z0-9._-]*$`)

type diskMount struct {
	source string
	target string
	fstype string
}

func readMountInfo() []diskMount {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []diskMount
	buf := make([]byte, 64*1024)
	var acc string
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			acc += string(buf[:n])
			for {
				i := strings.IndexByte(acc, '\n')
				if i < 0 {
					break
				}
				line := acc[:i]
				acc = acc[i+1:]
				if e, ok := parseMountInfoLine(line); ok {
					out = append(out, e)
				}
			}
		}
		if rerr != nil {
			break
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
		target: unescapeMountField(fields[4]),
		fstype: fields[sep+1],
		source: unescapeMountField(fields[sep+2]),
	}, true
}

func loadDiskConf() (base, owner string) {
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		base = filepath.Clean(home)
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		owner = u.Username
	}
	conf := os.Getenv("ALCOVE_DISK_CONF")
	if conf == "" {
		conf = "/etc/default/alcove-disk"
	}
	if data, err := os.ReadFile(conf); err == nil {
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
	}
	if v := os.Getenv("ALCOVE_DISK_BASE"); v != "" {
		base = v
	}
	if v := os.Getenv("ALCOVE_DISK_OWNER"); v != "" {
		owner = v
	}
	return base, owner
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

func blkidType(dev string) string {
	cmd := exec.Command("blkid", "-o", "value", "-s", "TYPE", "--", dev)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func removableDevice(dev string) bool {
	name := strings.TrimPrefix(dev, "/dev/")
	b, err := os.ReadFile("/sys/class/block/" + name + "/removable")
	return err == nil && strings.TrimSpace(string(b)) == "1"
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

	fd, canon, err := openTargetUnder(baseReal, target)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	var fst syscall.Stat_t
	if err := syscall.Fstat(fd, &fst); err != nil {
		return diskFail("hedef klasör okunamadı: %v", err)
	}
	if int(fst.Uid) != uid {
		return diskFail("hedef klasör beklenen kullanıcıya ait değil")
	}

	mounts := readMountInfo()
	for _, m := range mounts {
		if m.source != dev {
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
		if err := syscall.Unmount(m.target, 0); err != nil {
			return diskFail("mevcut çıkarılabilir bağlantı kaldırılamadı (%s): %v", m.target, err)
		}
	}
	for _, m := range mounts {
		if m.target == canon {
			return diskFail("hedef klasör zaten bağlı: %s", canon)
		}
	}

	fstype := blkidType(dev)
	var flags uintptr = syscall.MS_NOATIME | syscall.MS_NOSUID | syscall.MS_NODEV
	var data string
	switch fstype {
	case "ext2", "ext3", "ext4", "btrfs", "xfs":
	case "vfat", "exfat", "ntfs", "ntfs3", "fuseblk":
		data = fmt.Sprintf("uid=%d,gid=%d,umask=022", uid, gid)
	case "":
		return diskFail("dosya sistemi tanınmıyor (bölüm biçimlendirilmemiş olabilir)")
	default:
		return diskFail("desteklenmeyen dosya sistemi: %s", fstype)
	}

	err = withDirFD(fd, func() error {
		// Target is "." relative to the cwd set from the pinned dir fd: the
		// kernel resolves it from the inode itself, not the user path.
		return syscall.Mount(dev, ".", fstype, flags, data)
	})
	if err != nil {
		return diskFail("bağlama başarısız (%s → %s): %v", dev, canon, err)
	}
	_ = syscall.Fchown(fd, uid, gid)
	return nil
}

func diskHelperUnmount(target, baseReal string) error {
	fd, canon, err := openTargetUnder(baseReal, target)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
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
	return withDirFD(fd, func() error {
		if err := syscall.Unmount(".", 0); err != nil {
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
	base, owner := loadDiskConf()
	baseReal, err := filepath.EvalSymlinks(base)
	if err != nil {
		fmt.Fprintf(os.Stderr, "alcove-disk-helper: dosya kökü çözümlenemedi (%s): %v\n", base, err)
		return 1
	}
	uid, gid, err := lookupIDs(owner)
	if err != nil {
		fmt.Fprintf(os.Stderr, "alcove-disk-helper: %v\n", err)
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
