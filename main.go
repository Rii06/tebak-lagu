package main

import (
	"bufio"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"tebak-lagu/internal/server"
)

//go:embed web/*
var embeddedWeb embed.FS

func main() {
	loadDotEnv(".env")

	port := envOr("PORT", "8080")
	cfg := server.ServerConfig{
		DefaultBaseURL: envOr("AI_BASE_URL", "https://api.deepseek.com/v1"),
		DefaultModel:   envOr("AI_MODEL", "deepseek-chat"),
		DefaultAPIKey:  strings.TrimSpace(os.Getenv("AI_API_KEY")),
	}

	webFS, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		log.Fatalf("gagal memuat embedded web: %v", err)
	}

	handler := server.NewHandler(cfg, webFS, nil, nil)
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("Tebak Lagu Suara Robot berjalan di http://localhost:%s (AI server key: %v)", port, cfg.DefaultAPIKey != "")
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("server berhenti: %v", err)
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// loadDotEnv reads simple KEY=VALUE lines from .env if present (without overriding existing env vars).
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}
