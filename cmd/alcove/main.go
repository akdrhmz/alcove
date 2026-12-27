package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/akdrhmz/alcove/internal/config"
	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/files"
	"github.com/akdrhmz/alcove/internal/server"
	"github.com/akdrhmz/alcove/internal/store"
	"github.com/akdrhmz/alcove/internal/system"
	"github.com/akdrhmz/alcove/internal/terminal"
)

//go:embed all:web
var embeddedWeb embed.FS

func main() {
	if len(os.Args) > 1 && os.Args[1] == "auth" {
		os.Exit(runAuthCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "disk-helper" {
		os.Exit(system.RunDiskHelper(os.Args[2:]))
	}
	healthcheck := flag.Bool("healthcheck", false, "check local /healthz and exit 0 on healthy")
	versionFlag := flag.Bool("version", false, "print Alcove version")
	publicDemo := flag.Bool("public-demo", false, "serve the isolated read-only example desktop")
	demoListen := flag.String("demo-listen", "127.0.0.1:8080", "listen address for --public-demo")
	flag.Parse()

	if *versionFlag {
		fmt.Printf("alcove %s\n", config.Version)
		return
	}
	if *publicDemo {
		if err := servePublicDemo(*demoListen); err != nil {
			log.Fatalf("demo sunucusu: %v", err)
		}
		return
	}

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		log.Fatalf("yapılandırma hatası: %v", err)
	}

	if *healthcheck {
		os.Exit(runHealthcheck(cfg.Listen))
	}

	unlockData, err := store.AcquireDataLock(cfg.DataDir)
	if err != nil {
		log.Fatalf("veri dizini kilidi alınamadı (%s): %v", cfg.DataDir, err)
	}
	defer unlockData()

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		log.Fatalf("veri dizini açılamadı (%s): %v", cfg.DataDir, err)
	}

	dc := docker.NewClient(cfg.DockerSocket, cfg.DemoMode)
	cm := docker.NewComposeManager(cfg.StacksDir, dc)
	sc := system.NewCollector()
	fm, err := files.NewManager(cfg.FilesRoot)
	if err != nil {
		log.Printf("dosya yöneticisi uyarısı (%s): %v", cfg.FilesRoot, err)
	}
	tr := terminal.NewRunner(cfg.EnableTerminal, cfg.FilesRoot)

	webRoot, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		log.Fatalf("gömülü web arayüzü okunamadı: %v", err)
	}

	srv := server.New(cfg, st, dc, cm, sc, fm, tr, webRoot)
	if st.NeedsSetup() {
		log.Printf("İlk kurulum anahtarı: %s", srv.SetupToken())
	}
	httpServer := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go srv.RunUpdateScanLoop(ctx)

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutCtx)
	}()

	printBanner(cfg, dc.Info(context.Background()))
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("sunucu hatası: %v", err)
	}
}

func runHealthcheck(listen string) int {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return 0
	}
	return 1
}

func printBanner(cfg config.Config, eng docker.EngineInfo) {
	_, port, _ := net.SplitHostPort(cfg.Listen)
	log.Printf("Alcove v%s başlatıldı — http://localhost:%s (dinlenen: %s)", config.Version, port, cfg.Listen)
	if ip := localLANIP(); ip != "" {
		log.Printf("Yerel ağ adresi: http://%s:%s", ip, port)
	}
	if cfg.DemoMode {
		log.Printf("Mod: DEMO ÖNİZLEME (ALCOVE_DEMO=1)")
	} else if eng.Available {
		log.Printf("Motor: %s %s (%s) — %d/%d konteyner çalışıyor", eng.Runtime, eng.Version, eng.Socket, eng.ContainersRunning, eng.ContainersTotal)
	} else {
		log.Printf("Motor uyarısı: %s erişilemedi (%s) — panel yine de açılır", eng.Socket, eng.Error)
	}
}

func localLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
				return ipnet.IP.String()
			}
		}
	}
	return ""
}
