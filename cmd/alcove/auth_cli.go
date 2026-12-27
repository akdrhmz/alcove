package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/akdrhmz/alcove/internal/store"
)

func runAuthCommand(args []string) int {
	if len(args) == 0 || args[0] != "reset" {
		fmt.Fprintln(os.Stderr, "kullanım: alcove auth reset --user <ad> --password-stdin [--data-dir <dizin>]")
		return 2
	}
	fs := flag.NewFlagSet("alcove auth reset", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	user := fs.String("user", "", "yönetici kullanıcı adı")
	dataDir := fs.String("data-dir", "", "Alcove veri dizini (varsayılan ALCOVE_DATA_DIR veya kurulum yolu)")
	passStdin := fs.Bool("password-stdin", false, "yeni parolayı standart girdiden oku")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if strings.TrimSpace(*user) == "" || !*passStdin {
		fmt.Fprintln(os.Stderr, "kullanım: alcove auth reset --user <ad> --password-stdin [--data-dir <dizin>]")
		return 2
	}
	dir := strings.TrimSpace(*dataDir)
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("ALCOVE_DATA_DIR"))
	}
	if dir == "" {
		dir = findDefaultDataDir()
	}
	if dir == "" {
		fmt.Fprintln(os.Stderr, "veri dizini bulunamadı; ALCOVE_DATA_DIR ayarla veya --data-dir ver")
		return 1
	}
	if info, err := os.Stat(filepath.Join(dir, "state.json")); err != nil || info.IsDir() {
		fmt.Fprintf(os.Stderr, "veri dizininde state.json bulunamadı (%s)\n", dir)
		return 1
	}
	unlock, err := store.AcquireDataLock(dir)
	if err != nil {
		if errors.Is(err, store.ErrDataLocked) {
			fmt.Fprintln(os.Stderr, "Alcove servisi çalışıyor; önce durdurun (systemctl --user stop alcove veya servis adınız), sonra tekrar deneyin.")
		} else {
			fmt.Fprintf(os.Stderr, "veri dizini açılamadı (%s): %v\n", dir, err)
		}
		return 1
	}
	defer unlock()
	st, err := store.Open(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "veri dizini okunamadı (%s): %v\n", dir, err)
		return 1
	}
	if st.NeedsSetup() {
		fmt.Fprintln(os.Stderr, "henüz yönetici hesabı kurulmamış")
		return 1
	}
	line, err := bufio.NewReader(io.LimitReader(os.Stdin, 4096)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintf(os.Stderr, "parola okunamadı: %v\n", err)
		return 1
	}
	newPass := strings.TrimRight(line, "\r\n")
	codes, err := st.ResetAdminPasswordCLI(*user, newPass)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	fmt.Printf("Parola sıfırlandı; tüm açık oturumlar kapatıldı.\n\nYeni tek kullanımlık kurtarma kodları (bir daha gösterilmez):\n")
	for _, c := range codes {
		fmt.Println("  " + c)
	}
	return 0
}

func findDefaultDataDir() string {
	candidates := []string{"./data"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "share", "alcove", "data"),
			filepath.Join(home, ".local", "share", "alcove"),
		)
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "state.json")); err == nil {
			return dir
		}
	}
	return ""
}
