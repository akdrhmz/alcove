package cloud

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	rcloneInstallTimeout = 90 * time.Second
	rcloneMaxZipBytes    = 80 << 20  // 80 MiB
	rcloneMaxBinBytes    = 120 << 20 // 120 MiB
	// Pinned rclone release and the SHA-256 of its published SHA256SUMS file.
	// The archive we install must match the pinned checksum list exactly; a
	// tampered artifact or sums file aborts the install instead of falling
	// back to an unverified download.
	rclonePinnedVersion = "v1.76.1"
	rcloneSumsSHA256    = "b696a9be533b6e60112674b04b6e913c82dcd92842bc46e7e215c0cf7b1cb791"
)

func rcloneArchSuffix(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "linux-amd64.zip", nil
	case "arm64":
		return "linux-arm64.zip", nil
	case "arm":
		return "linux-arm-v7.zip", nil
	default:
		return "", fmt.Errorf("desteklenmeyen mimari: %s", goarch)
	}
}

func rcloneDownloadURL(goos, goarch string) (string, error) {
	if goos != "linux" {
		return "", fmt.Errorf("otomatik rclone kurulumu yalnızca Linux'ta destekleniyor (%s/%s)", goos, goarch)
	}
	suffix, err := rcloneArchSuffix(goarch)
	if err != nil {
		return "", err
	}
	return "https://downloads.rclone.org/" + rclonePinnedVersion + "/rclone-" + rclonePinnedVersion + "-" + suffix, nil
}

func rcloneSumsURL() string {
	return "https://downloads.rclone.org/" + rclonePinnedVersion + "/SHA256SUMS"
}

// fetchRcloneSums downloads and authenticates rclone's SHA256SUMS file (its
// own SHA-256 is pinned in rcloneSumsSHA256) and returns filename -> hash.
func fetchRcloneSums(ctx context.Context) (map[string]string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rcloneSumsURL(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Alcove")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rclone sağlama listesi indirilemedi: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rclone sağlama listesi indirilemedi (HTTP %d)", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), rcloneSumsSHA256) {
		return nil, errors.New("rclone SHA256SUMS dosyası beklenen özetle eşleşmiyor")
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && len(fields[0]) == 64 {
			out[fields[1]] = fields[0]
		}
	}
	return out, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// InstallRclone downloads the pinned official static rclone release into
// <DataDir>/bin/rclone after verifying it against rclone's published SHA-256
// checksum list, without requiring root privileges.
func (m *Manager) InstallRclone(ctx context.Context) (Status, error) {
	dlURL, err := rcloneDownloadURL(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return Status{}, err
	}
	sums, err := fetchRcloneSums(ctx)
	if err != nil {
		return Status{}, err
	}
	want := sums[path.Base(dlURL)]
	if want == "" {
		return Status{}, errors.New("rclone sağlama listesinde arşiv bulunamadı")
	}
	return m.installRcloneFromURL(ctx, dlURL, want)
}

func (m *Manager) installRcloneFromURL(ctx context.Context, dlURL, wantSHA256 string) (Status, error) {
	if m.dataDir == "" {
		return Status{}, errors.New("veri dizini tanımlı değil")
	}
	if !m.installMu.TryLock() {
		return Status{}, errors.New("rclone kurulumu zaten sürüyor")
	}
	defer m.installMu.Unlock()

	binDir := filepath.Join(m.dataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return Status{}, fmt.Errorf("bin dizini oluşturulamadı: %w", err)
	}

	dlCtx, cancel := context.WithTimeout(ctx, rcloneInstallTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, dlURL, nil)
	if err != nil {
		return Status{}, fmt.Errorf("indirme isteği oluşturulamadı: %w", err)
	}
	req.Header.Set("User-Agent", "Alcove")

	client := &http.Client{Timeout: rcloneInstallTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return Status{}, fmt.Errorf("rclone indirilemedi: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Status{}, fmt.Errorf("rclone indirilemedi (HTTP %d)", resp.StatusCode)
	}

	zipTmp, err := os.CreateTemp(binDir, ".rclone-zip-*.tmp")
	if err != nil {
		return Status{}, fmt.Errorf("geçici arşiv dosyası oluşturulamadı: %w", err)
	}
	zipPath := zipTmp.Name()
	defer func() { _ = os.Remove(zipPath) }()

	written, err := io.Copy(zipTmp, io.LimitReader(resp.Body, rcloneMaxZipBytes+1))
	if err != nil {
		_ = zipTmp.Close()
		return Status{}, fmt.Errorf("rclone arşivi indirilirken hata: %w", err)
	}
	if written > rcloneMaxZipBytes {
		_ = zipTmp.Close()
		return Status{}, errors.New("rclone arşivi izin verilen boyut sınırını (80 MiB) aşıyor")
	}
	if err := zipTmp.Close(); err != nil {
		return Status{}, fmt.Errorf("geçici arşiv kapatılamadı: %w", err)
	}
	if wantSHA256 != "" {
		got, herr := fileSHA256(zipPath)
		if herr != nil {
			return Status{}, fmt.Errorf("rclone arşivi özeti hesaplanamadı: %w", herr)
		}
		if !strings.EqualFold(got, wantSHA256) {
			return Status{}, errors.New("rclone arşivi SHA-256 özeti yayımlanan sağlamayla eşleşmiyor")
		}
	}

	tmpBin := filepath.Join(binDir, ".rclone.tmp")
	if err := extractRcloneBinary(zipPath, written, tmpBin); err != nil {
		_ = os.Remove(tmpBin)
		return Status{}, err
	}
	if err := os.Chmod(tmpBin, 0o755); err != nil {
		_ = os.Remove(tmpBin)
		return Status{}, fmt.Errorf("çalıştırma izni verilemedi: %w", err)
	}
	finalBin := filepath.Join(binDir, "rclone")
	if err := os.Rename(tmpBin, finalBin); err != nil {
		_ = os.Remove(tmpBin)
		return Status{}, fmt.Errorf("rclone ikilisi yerleştirilemedi: %w", err)
	}

	m.refreshBinary()
	return m.Status(), nil
}

func extractRcloneBinary(zipPath string, zipSize int64, dstPath string) error {
	f, err := os.Open(zipPath)
	if err != nil {
		return fmt.Errorf("arşiv açılamadı: %w", err)
	}
	defer f.Close()

	zr, err := zip.NewReader(f, zipSize)
	if err != nil {
		return fmt.Errorf("geçersiz zip arşivi: %w", err)
	}

	var target *zip.File
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		if path.Base(zf.Name) == "rclone" {
			target = zf
			break
		}
	}
	if target == nil {
		return errors.New("arşiv içinde rclone ikilisi bulunamadı")
	}

	rc, err := target.Open()
	if err != nil {
		return fmt.Errorf("rclone ikilisi arşivden açılamadı: %w", err)
	}
	defer rc.Close()

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return fmt.Errorf("hedef geçici dosya oluşturulamadı: %w", err)
	}
	n, err := io.Copy(out, io.LimitReader(rc, rcloneMaxBinBytes+1))
	if err != nil {
		_ = out.Close()
		return fmt.Errorf("rclone çıkarılırken hata: %w", err)
	}
	if n == 0 {
		_ = out.Close()
		return errors.New("arşivdeki rclone ikilisi boş")
	}
	if n > rcloneMaxBinBytes {
		_ = out.Close()
		return errors.New("rclone ikilisi izin verilen boyut sınırını (120 MiB) aşıyor")
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("çıkarılan dosya kapatılamadı: %w", err)
	}
	return nil
}
