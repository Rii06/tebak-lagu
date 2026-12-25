package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"tebak-lagu/internal/ai"
	"tebak-lagu/internal/deezer"
	"tebak-lagu/internal/lyrics"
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
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failSrv.Close()

	h := NewHandler(ServerConfig{}, nil, nil, &lyrics.Client{BaseURL: failSrv.URL, HTTPClient: failSrv.Client()})
	h.SetDeezerClient(&deezer.Client{BaseURL: failSrv.URL, HTTPClient: failSrv.Client()})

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

func TestBatchDeezerPlusAICurationAndArtistLimit(t *testing.T) {
	// Mock Deezer returning 25 tracks (triggers AI curation because > 20)
	deezerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/playlist":
			_, _ = w.Write([]byte(`{"data":[{"id":77,"title":"Hipdut","nb_tracks":25}]}`))
		case "/playlist/77/tracks":
			var items []string
			for i := 1; i <= 25; i++ {
				artist := fmt.Sprintf("Artist %d", i%5)
				items = append(items, fmt.Sprintf(`{"title":"Track %d","artist":{"name":"%s"}}`, i, artist))
			}
			_, _ = w.Write([]byte(`{"data":[` + strings.Join(items, ",") + `]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer deezerSrv.Close()

	// Mock LRCLIB returning valid Indonesian lyrics for any track
	lrcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"trackName":"Track","artistName":"Artist","plainLyrics":"Ini baris lirik pertama yang panjang\nIni baris lirik kedua yang panjang\nIni baris lirik ketiga yang panjang"}`))
	}))
	defer lrcSrv.Close()

	// Mock OpenAI-compatible server: 1st call plans queries, 2nd call curates indices
	aiCalls := 0
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aiCalls++
		if aiCalls == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"[\"hipdut\"]"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"[0,1,2,3,4,5,6,7,8,9]"}}]}`))
	}))
	defer aiSrv.Close()

	h := NewHandler(ServerConfig{
		DefaultBaseURL: aiSrv.URL,
		DefaultModel:   "mock-model",
		DefaultAPIKey:  "test-key",
	}, nil, &ai.Client{HTTPClient: aiSrv.Client()}, &lyrics.Client{BaseURL: lrcSrv.URL, HTTPClient: lrcSrv.Client()})
	h.SetDeezerClient(&deezer.Client{BaseURL: deezerSrv.URL, HTTPClient: deezerSrv.Client()})

	body := []byte(`{"customPrompt":"hipdut indonesia","maxPerArtist":1}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/songs/batch", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var resp batchResponseBody
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp.Source != "deezer+ai" {
		t.Fatalf("expected source=deezer+ai, got %q", resp.Source)
	}
	if aiCalls != 2 {
		t.Fatalf("expected 2 AI calls (plan + curate), got %d", aiCalls)
	}
	if len(resp.Songs) == 0 || len(resp.Songs) > 5 {
		t.Fatalf("expected 1..5 unique-artist songs, got %d", len(resp.Songs))
	}
	seenArtists := make(map[string]bool)
	for _, s := range resp.Songs {
		if seenArtists[s.Artist] {
			t.Fatalf("duplicate artist %q despite maxPerArtist=1", s.Artist)
		}
		seenArtists[s.Artist] = true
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
