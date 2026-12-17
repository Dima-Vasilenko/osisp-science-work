// Command server runs the Linux Resource Monitor & Analyzer backend.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"linux-resource-monitor/internal/api"
	"linux-resource-monitor/internal/config"
	"linux-resource-monitor/internal/engine"
	"linux-resource-monitor/internal/storage"
	"linux-resource-monitor/internal/sysinfo"
)

func main() {
	configPath := flag.String("config", "", "path to JSON config file (optional)")
	addr := flag.String("addr", "", "listen address override (e.g. 127.0.0.1:8080)")
	dbPath := flag.String("db", "", "SQLite database path override")
	staticDir := flag.String("static", "", "frontend dist directory override")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if *addr != "" {
		cfg.ListenAddr = *addr
	}
	if *dbPath != "" {
		cfg.DBPath = *dbPath
	}
	if *staticDir != "" {
		cfg.StaticDir = *staticDir
	}

	store, err := storage.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("storage: %v", err)
	}
	defer store.Close()

	eng := engine.New(cfg, store)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	eng.Start(ctx)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           api.New(eng, cfg).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("Linux Resource Monitor %s listening on http://%s", sysinfo.Version, cfg.ListenAddr)
		log.Printf("database: %s | proc: %s | cgroup root: %s", cfg.DBPath, cfg.ProcRoot, cfg.CgroupRoot)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("shutting down...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}
	eng.Stop()
	log.Printf("stopped")
}
