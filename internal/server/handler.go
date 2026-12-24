package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"

	"tebak-lagu/internal/ai"
	"tebak-lagu/internal/fallback"
	"tebak-lagu/internal/lyrics"
)

// ServerConfig holds server-side default AI configuration.
type ServerConfig struct {
	DefaultBaseURL string
	DefaultModel   string
	DefaultAPIKey  string
}

// Handler serves API endpoints and embedded static frontend assets.
type Handler struct {
	cfg      ServerConfig
	aiClient *ai.Client
	lrc      *lyrics.Client
	mux      *http.ServeMux
}

// NewHandler constructs the application HTTP handler.
func NewHandler(cfg ServerConfig, webFS fs.FS, aiClient *ai.Client, lrcClient *lyrics.Client) *Handler {
	if cfg.DefaultBaseURL == "" {
		cfg.DefaultBaseURL = "https://api.deepseek.com/v1"
	}
	if cfg.DefaultModel == "" {
		cfg.DefaultModel = "deepseek-chat"
	}
	if aiClient == nil {
		aiClient = ai.NewClient()
	}
	if lrcClient == nil {
		lrcClient = lyrics.NewClient()
	}

	h := &Handler{
		cfg:      cfg,
		aiClient: aiClient,
		lrc:      lrcClient,
		mux:      http.NewServeMux(),
	}

	h.mux.HandleFunc("GET /api/health", h.handleHealth)
	h.mux.HandleFunc("GET /api/config", h.handleConfig)
	h.mux.HandleFunc("POST /api/ai/test", h.handleAITest)
	h.mux.HandleFunc("POST /api/songs/batch", h.handleBatch)

	if webFS != nil {
		h.mux.Handle("/", http.FileServerFS(webFS))
	}
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"hasServerKey":   strings.TrimSpace(h.cfg.DefaultAPIKey) != "",
		"defaultBaseUrl": h.cfg.DefaultBaseURL,
		"defaultModel":   h.cfg.DefaultModel,
	})
}

func (h *Handler) handleAITest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	defer r.Body.Close()

	var override ai.Config
	_ = json.NewDecoder(r.Body).Decode(&override)

	aiCfg := h.resolveAIConfig(&override)
	if err := h.aiClient.TestConnection(r.Context(), aiCfg); err != nil {
		log.Printf("ai test failed (base=%s model=%s): %v", aiCfg.BaseURL, aiCfg.Model, err)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"model": aiCfg.Model,
	})
}

type batchRequestBody struct {
	Region        string     `json:"region"`
	Genre         string     `json:"genre"`
	Subgenre      string     `json:"subgenre"`
	Era           string     `json:"era"`
	Difficulty    string     `json:"difficulty"`
	CustomPrompt  string     `json:"customPrompt"`
	ExcludeTitles []string   `json:"excludeTitles"`
	AIConfig      *ai.Config `json:"aiConfig,omitempty"`
}

type batchResponseBody struct {
	Source string          `json:"source"`
	Notice string          `json:"notice,omitempty"`
	Songs  []fallback.Song `json:"songs"`
}

func (h *Handler) handleBatch(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	defer r.Body.Close()

	var req batchRequestBody
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body JSON tidak valid"})
		return
	}

	aiCfg := h.resolveAIConfig(req.AIConfig)

	if strings.TrimSpace(aiCfg.APIKey) != "" {
		candidates, err := h.aiClient.GenerateBatch(r.Context(), aiCfg, ai.BatchRequest{
			Region:        req.Region,
			Genre:         req.Genre,
			Subgenre:      req.Subgenre,
			Era:           req.Era,
			Difficulty:    req.Difficulty,
			CustomPrompt:  req.CustomPrompt,
			ExcludeTitles: req.ExcludeTitles,
			Count:         20,
		})
		if err == nil && len(candidates) > 0 {
			songs := h.lrc.EnrichBatch(r.Context(), candidates, 8)
			log.Printf("ai batch stats: candidates=%d lrclib_matched=%d", len(candidates), len(songs))
			if len(songs) > 0 {
				writeJSON(w, http.StatusOK, batchResponseBody{
					Source: "ai",
					Songs:  songs,
				})
				return
			}
			// AI succeeded but LRCLIB returned no matches
			log.Printf("ai batch ok (%d candidates) but lrclib returned 0 matches", len(candidates))
			h.writeFallback(w, req, "Lirik dari LRCLIB tidak ditemukan untuk batch AI ini; menggunakan katalog lokal sementara.")
			return
		}
		notice := "Gagal menghubungi AI; beralih ke katalog lokal."
		if err != nil {
			log.Printf("ai batch failed (base=%s model=%s): %v", aiCfg.BaseURL, aiCfg.Model, err)
			notice = fmt.Sprintf("AI gagal (%s); beralih ke katalog lokal.", err.Error())
		}
		h.writeFallback(w, req, notice)
		return
	}

	notice := ""
	if strings.TrimSpace(req.CustomPrompt) != "" {
		notice = "API Key AI belum diisi, jadi prompt bebas memakai katalog lokal. Isi API Key di Pengaturan AI untuk mode AI penuh."
	}
	h.writeFallback(w, req, notice)
}

func (h *Handler) resolveAIConfig(override *ai.Config) ai.Config {
	cfg := ai.Config{
		BaseURL: h.cfg.DefaultBaseURL,
		Model:   h.cfg.DefaultModel,
		APIKey:  h.cfg.DefaultAPIKey,
	}
	if override != nil {
		if strings.TrimSpace(override.BaseURL) != "" {
			cfg.BaseURL = strings.TrimSpace(override.BaseURL)
		}
		if strings.TrimSpace(override.Model) != "" {
			cfg.Model = strings.TrimSpace(override.Model)
		}
		if strings.TrimSpace(override.APIKey) != "" {
			cfg.APIKey = strings.TrimSpace(override.APIKey)
		}
	}
	return cfg
}

func (h *Handler) writeFallback(w http.ResponseWriter, req batchRequestBody, notice string) {
	songs := fallback.Pick(fallback.Filter{
		Region:        req.Region,
		Genre:         req.Genre,
		Subgenre:      req.Subgenre,
		Era:           req.Era,
		CustomPrompt:  req.CustomPrompt,
		ExcludeTitles: req.ExcludeTitles,
		CurrentYear:   time.Now().Year(),
	})
	writeJSON(w, http.StatusOK, batchResponseBody{
		Source: "fallback",
		Notice: notice,
		Songs:  songs,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
