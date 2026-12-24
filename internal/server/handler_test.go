package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestHealthAndConfigEndpoints(t *testing.T) {
	h := NewHandler(ServerConfig{
		DefaultBaseURL: "https://api.deepseek.com/v1",
		DefaultModel:   "deepseek-chat",
		DefaultAPIKey:  "secret-should-not-leak",
	}, nil, nil, nil)

	// Health
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}

	// Config
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("config status = %d, want 200", rec.Code)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("secret-should-not-leak")) {
		t.Fatal("config endpoint leaked server API key!")
	}
	var cfg map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil {
		t.Fatalf("invalid config JSON: %v", err)
	}
	if cfg["hasServerKey"] != true {
		t.Fatalf("expected hasServerKey=true, got %v", cfg["hasServerKey"])
	}
}

func TestBatchFallbackWhenNoKey(t *testing.T) {
	h := NewHandler(ServerConfig{}, nil, nil, nil)

	body := []byte(`{"region":"Indonesia","genre":"Pop","era":"3 Tahun Terakhir"}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/songs/batch", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("batch status = %d, want 200", rec.Code)
	}

	var resp batchResponseBody
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid batch JSON: %v", err)
	}
	if resp.Source != "fallback" {
		t.Fatalf("expected source=fallback, got %q", resp.Source)
	}
	if len(resp.Songs) == 0 {
		t.Fatal("expected fallback songs to be non-empty")
	}
}

func TestStaticIndexServing(t *testing.T) {
	mockWeb := fstest.MapFS{
		"index.html": {Data: []byte("<!DOCTYPE html><title>Tebak Lagu</title>")},
	}
	h := NewHandler(ServerConfig{}, mockWeb, nil, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("index status = %d, want 200", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("<title>Tebak Lagu</title>")) {
		t.Fatalf("unexpected index body: %s", rec.Body.String())
	}
}
