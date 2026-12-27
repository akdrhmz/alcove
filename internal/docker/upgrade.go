package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
)

var composeImageLine = regexp.MustCompile(`(?m)^([ \t]*image:[ \t]*)(["']?)([^"'\s#]+)(["']?)([ \t]*(?:#.*)?)$`)

func imageRepo(ref string) string {
	ref = strings.TrimSpace(ref)
	if i := strings.Index(ref, "@"); i >= 0 {
		ref = ref[:i]
	}
	// A colon only starts a tag when it follows the last path separator.
	lastSlash := strings.LastIndex(ref, "/")
	if i := strings.LastIndex(ref, ":"); i > lastSlash {
		ref = ref[:i]
	}
	return ref
}

func composeImageRefs(compose string) []string {
	var refs []string
	for _, m := range composeImageLine.FindAllStringSubmatch(compose, -1) {
		if len(m) >= 4 && m[3] != "" {
			refs = append(refs, m[3])
		}
	}
	return refs
}

// rewriteComposeImages updates only image references whose repository appears
// in the catalog template. Everything else in the user's Compose stays intact.
func rewriteComposeImages(existing, template string) (string, int) {
	wanted := map[string]string{}
	for _, ref := range composeImageRefs(template) {
		if repo := imageRepo(ref); repo != "" {
			wanted[repo] = ref
		}
	}
	if len(wanted) == 0 {
		return existing, 0
	}
	changed := 0
	out := composeImageLine.ReplaceAllStringFunc(existing, func(line string) string {
		m := composeImageLine.FindStringSubmatch(line)
		if len(m) < 5 {
			return line
		}
		repo := imageRepo(m[3])
		next, ok := wanted[repo]
		if !ok || next == m[3] {
			return line
		}
		changed++
		return m[1] + m[2] + next + m[4] + m[5]
	})
	return out, changed
}

func (m *ComposeManager) findStack(ctx context.Context, name string) (*Stack, error) {
	if !ValidStackName(name) {
		return nil, fmt.Errorf("geçersiz stack adı %q (yalnız küçük harf, rakam, - ve _)", name)
	}
	stacks, err := m.ListStacks(ctx)
	if err != nil {
		return nil, err
	}
	for i := range stacks {
		if stacks[i].Name == name {
			return &stacks[i], nil
		}
	}
	return nil, nil
}

func (m *ComposeManager) externalEditablePath(ctx context.Context, name string) (string, error) {
	st, err := m.findStack(ctx, name)
	if err != nil {
		return "", err
	}
	if st == nil {
		return "", errors.New("yığın bulunamadı")
	}
	if st.Managed {
		return "", ErrProjectExists
	}
	p := st.ExternalComposePath
	if p == "" {
		return "", errors.New("bu harici projenin Compose dosyası bulunamadı")
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("geçersiz Compose yolu")
	}
	ext := strings.ToLower(filepath.Ext(p))
	if ext != ".yml" && ext != ".yaml" {
		return "", errors.New("geçersiz Compose dosyası")
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return "", errors.New("dosyaya erişilemedi (Compose)")
	}
	return p, nil
}

func (m *ComposeManager) ReadComposeForManage(ctx context.Context, name string) (active, draft string, external bool, err error) {
	if !ValidStackName(name) {
		return "", "", false, fmt.Errorf("geçersiz stack adı %q (yalnız küçük harf, rakam, - ve _)", name)
	}
	st, err := m.findStack(ctx, name)
	if err != nil {
		return "", "", false, err
	}
	if st == nil {
		return "", "", false, errors.New("yığın bulunamadı")
	}
	if st.Managed {
		active, draft, err = m.ReadCompose(name)
		return active, draft, false, err
	}
	p, err := m.externalEditablePath(ctx, name)
	if err != nil {
		return "", "", false, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", "", false, err
	}
	if fi.Size() > 1<<20 {
		return "", "", false, errors.New("dosya çok büyük (Compose)")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", "", false, err
	}
	return string(b), "", true, nil
}

func (m *ComposeManager) SaveComposeForManage(ctx context.Context, name, content string, deploy bool) (string, string, error) {
	if strings.TrimSpace(content) == "" {
		return "", "", errors.New("docker-compose.yml içeriği boş olamaz")
	}
	st, err := m.findStack(ctx, name)
	if err != nil {
		return "", "", err
	}
	if st == nil {
		return "", "", errors.New("yığın bulunamadı")
	}
	if st.Managed {
		return m.SaveCompose(ctx, name, content, deploy)
	}
	p, err := m.externalEditablePath(ctx, name)
	if err != nil {
		return "", "", err
	}
	path, out, err := m.saveExternal(ctx, name, p, content, deploy)
	if err == nil && deploy {
		m.refreshExternalLink(ctx, name)
	}
	return path, out, err
}

func currentOwnerLabel() string {
	u, err := user.Current()
	if err != nil || u.Username == "" {
		return ""
	}
	if g, gerr := user.LookupGroupId(u.Gid); gerr == nil && g.Name != "" {
		return u.Username + ":" + g.Name
	}
	return u.Username
}

func friendlyWriteError(dir string, err error) error {
	if !errors.Is(err, os.ErrPermission) {
		return err
	}
	owner := currentOwnerLabel()
	userName := strings.Split(owner, ":")[0]
	if userName == "" {
		userName = "Alcove kullanıcısı"
	}
	chown := userName
	if owner != "" {
		chown = owner
	}
	return fmt.Errorf("dizine yazma izni yok (Compose): %s — Alcove '%s' kullanıcısı bu dizine yazamıyor. Çözüm: sudo chown -R %s %s", dir, userName, chown, dir)
}

// Check the directory before starting an external edit/update so the user
// gets an actionable error instead of a raw CreateTemp "permission denied".
func ensureComposeDirWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".alcove-write-check-*")
	if err != nil {
		return friendlyWriteError(dir, err)
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

func (m *ComposeManager) saveExternal(ctx context.Context, name, p, content string, deploy bool) (string, string, error) {
	if strings.TrimSpace(content) == "" {
		return "", "", errors.New("docker-compose.yml içeriği boş olamaz")
	}
	if err := ensureComposeDirWritable(filepath.Dir(p)); err != nil {
		return "", "", err
	}
	if !m.writeMu.TryLock() {
		return "", "", errBusy
	}
	defer m.writeMu.Unlock()
	fi, err := os.Stat(p)
	if err != nil {
		return "", "", err
	}
	if fi.Size() > 1<<20 {
		return "", "", errors.New("dosya çok büyük (Compose)")
	}
	old, err := os.ReadFile(p)
	if err != nil {
		return "", "", err
	}
	if string(old) == content {
		if !deploy {
			return p, "", nil
		}
		out, err := m.run(ctx, name, p, "up")
		return p, out, err
	}
	if err := writeBackup(p, old); err != nil {
		return "", "", err
	}
	if err := writeConfigAtomic(p, content, fi.Mode().Perm()); err != nil {
		return "", "", err
	}
	if !deploy {
		return p, "", nil
	}
	out, err := m.run(ctx, name, p, "up")
	if err != nil {
		// Roll back the file and the stack, and report what actually happened:
		// claiming "restored" when either step failed would mislead the admin.
		var rbErrs []error
		if werr := writeConfigAtomic(p, string(old), fi.Mode().Perm()); werr != nil {
			rbErrs = append(rbErrs, fmt.Errorf("eski YAML dosyası geri yazılamadı: %w", werr))
		}
		if _, rerr := m.run(ctx, name, p, "up"); rerr != nil {
			rbErrs = append(rbErrs, fmt.Errorf("eski yığın yeniden başlatılamadı: %w", rerr))
		}
		if len(rbErrs) == 0 {
			return p, out, fmt.Errorf("yeni YAML uygulanamadı, eski dosya ve yığın geri yüklendi: %w", err)
		}
		return p, out, errors.Join(append([]error{fmt.Errorf("yeni YAML uygulanamadı ve geri alma tamamlanamadı: %w", err)}, rbErrs...)...)
	}
	return p, out, nil
}

func writeBackup(path string, content []byte) error {
	bak := path + ".alcove-bak"
	return writeConfigAtomic(bak, string(content), 0o600)
}

func writeConfigAtomic(path, content string, mode os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".alcove-edit-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.WriteString(content); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// UpgradeStackImages rewrites matching image lines from the catalog template,
// pulls and applies them. On failure the previous file is restored.
func (m *ComposeManager) UpgradeStackImages(ctx context.Context, name, template, latestVersion string) (string, error) {
	if !ValidStackName(name) {
		return "", fmt.Errorf("geçersiz stack adı %q (yalnız küçük harf, rakam, - ve _)", name)
	}
	if !strings.Contains(template, "image:") {
		return "", errors.New("katalog şablonunda imaj bulunamadı")
	}
	st, err := m.findStack(ctx, name)
	if err != nil {
		return "", err
	}
	if st == nil {
		return "", errors.New("yığın bulunamadı")
	}
	var p string
	managed := st.Managed
	if managed {
		if p, err = m.stackFile(name); err != nil {
			return "", err
		}
	} else {
		if p, err = m.externalEditablePath(ctx, name); err != nil {
			return "", err
		}
	}
	if err := ensureComposeDirWritable(filepath.Dir(p)); err != nil {
		return "", err
	}
	if !m.writeMu.TryLock() {
		return "", errBusy
	}
	defer m.writeMu.Unlock()
	fi, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if fi.Size() > 1<<20 {
		return "", errors.New("dosya çok büyük (Compose)")
	}
	old, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	updated, changed := rewriteComposeImages(string(old), template)
	if changed == 0 {
		return "", errors.New("güncellenecek imaj satırı bulunamadı; YAML özelleştirilmiş olabilir")
	}
	if err := writeBackup(p, old); err != nil {
		return "", err
	}
	if err := writeConfigAtomic(p, updated, fi.Mode().Perm()); err != nil {
		return "", err
	}
	receiptPath := filepath.Join(filepath.Dir(p), installFile)
	var (
		origRec receipt
		haveRec bool
	)
	if managed {
		// Keep the install receipt in sync so editing through a catalog
		// upgrade does not turn the stack into "changed".
		if rec, ok := readReceipt(receiptPath, name); ok {
			origRec = rec
			haveRec = true
			rec.Revision = revision([]byte(updated))
			rec.Origin.TemplateVersion = latestVersion
			if err := writeReceiptReplace(receiptPath, rec); err != nil {
				if rollbackErr := writeConfigAtomic(p, string(old), fi.Mode().Perm()); rollbackErr != nil {
					return "", fmt.Errorf("kurulum kaydı güncellenemedi ve eski YAML geri yüklenemedi: %w (geri yükleme: %v)", err, rollbackErr)
				}
				return "", fmt.Errorf("kurulum kaydı güncellenemedi, eski YAML geri yüklendi: %w", err)
			}
		}
	}
	rollback := func() error {
		var errs []error
		if err := writeConfigAtomic(p, string(old), fi.Mode().Perm()); err != nil {
			errs = append(errs, fmt.Errorf("eski YAML geri yüklenemedi: %w", err))
		}
		if managed && haveRec {
			if err := writeReceiptReplace(receiptPath, origRec); err != nil {
				errs = append(errs, fmt.Errorf("eski kurulum kaydı geri yüklenemedi: %w", err))
			}
		}
		return errors.Join(errs...)
	}
	out, err := m.run(ctx, name, p, "pull")
	if err != nil {
		if rbErr := rollback(); rbErr != nil {
			return out, fmt.Errorf("yeni imaj çekilemedi ve geri dönüş tamamlanamadı: %w (geri dönüş: %v)", err, rbErr)
		}
		return out, fmt.Errorf("yeni imaj çekilemedi, eski YAML geri yüklendi: %w", err)
	}
	out2, err := m.run(ctx, name, p, "up")
	if err != nil {
		if rbErr := rollback(); rbErr != nil {
			return out + out2, fmt.Errorf("yeni sürüm başlatılamadı ve geri dönüş tamamlanamadı: %w (geri dönüş: %v)", err, rbErr)
		}
		if _, upErr := m.run(ctx, name, p, "up"); upErr != nil {
			return out + out2, fmt.Errorf("yeni sürüm başlatılamadı, eski YAML geri yüklendi ama eski sürüm başlatılamadı: %w (eski sürüm: %v)", err, upErr)
		}
		return out + out2, fmt.Errorf("yeni sürüm başlatılamadı, eski YAML geri yüklendi: %w", err)
	}
	if !managed {
		m.refreshExternalLink(ctx, name)
	}
	return out + out2, nil
}

func writeReceiptReplace(file string, rec receipt) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	f, err := os.CreateTemp(dir, ".alcove-receipt-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// After Alcove changes an external project, refresh its identity receipt
// (container IDs may change when Compose recreates containers).
func (m *ComposeManager) refreshExternalLink(ctx context.Context, name string) {
	file := m.linkPath(name)
	rec, ok := readReceipt(file, name)
	if !ok {
		return
	}
	containers, err := m.client.Containers(ctx)
	if err != nil {
		return
	}
	engine := m.engineID(ctx)
	token, _ := externalIdentity(engine, name, containers)
	if token == "" || token == rec.Revision {
		return
	}
	rec.Revision = token
	_ = writeReceiptReplace(file, rec)
}
