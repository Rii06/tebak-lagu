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
	"tebak-lagu/internal/deezer"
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
	deezer   *deezer.Client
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
		deezer:   deezer.NewClient(),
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

// SetDeezerClient overrides the default Deezer client (useful for testing).
func (h *Handler) SetDeezerClient(c *deezer.Client) {
	if c != nil {
		h.deezer = c
	}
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
	Region           string     `json:"region"`
	Genre            string     `json:"genre"`
	Subgenre         string     `json:"subgenre"`
	Era              string     `json:"era"`
	Difficulty       string     `json:"difficulty"`
	CustomPrompt     string     `json:"customPrompt"`
	ExcludeTitles    []string   `json:"excludeTitles"`
	MaxPerArtist     *int       `json:"maxPerArtist,omitempty"`
	AvoidNonOriginal *bool      `json:"avoidNonOriginal,omitempty"`
	AIConfig         *ai.Config `json:"aiConfig,omitempty"`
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

	maxPerArtist := 1
	if req.MaxPerArtist != nil {
		maxPerArtist = *req.MaxPerArtist
		if maxPerArtist < 0 {
			maxPerArtist = 0
		}
	}
	avoidNonOriginal := true
	if req.AvoidNonOriginal != nil {
		avoidNonOriginal = *req.AvoidNonOriginal
	}

	aiCfg := h.resolveAIConfig(req.AIConfig)
	hasAI := strings.TrimSpace(aiCfg.APIKey) != ""
	aiReq := ai.BatchRequest{
		Region:        req.Region,
		Genre:         req.Genre,
		Subgenre:      req.Subgenre,
		Era:           req.Era,
		Difficulty:    req.Difficulty,
		CustomPrompt:  req.CustomPrompt,
		ExcludeTitles: req.ExcludeTitles,
		MaxPerArtist:  maxPerArtist,
		Count:         15,
	}

	// 1. Automatic Deezer Playlist pipeline (with optional AI query planning + curation)
	usedAI := false
	var queries []string
	if hasAI {
		if planned, err := h.aiClient.PlanDeezerQueries(r.Context(), aiCfg, aiReq); err == nil && len(planned) > 0 {
			queries = planned
			usedAI = true
		} else if err != nil {
			log.Printf("ai query planner failed, using built-in query builder: %v", err)
		}
	}
	if len(queries) == 0 {
		queries = deezer.BuildQueries(req.Region, req.Genre, req.Subgenre, req.Era, req.CustomPrompt)
	}

	if tracks, err := h.deezer.FetchCandidates(r.Context(), queries, deezer.FetchOptions{
		ExcludeTitles:    req.ExcludeTitles,
		AvoidNonOriginal: avoidNonOriginal,
	}); err == nil && len(tracks) > 0 {
		candidates := tracksToCandidates(tracks, req)

		if hasAI && len(candidates) > 20 {
			if curated, cerr := h.aiClient.CurateCandidates(r.Context(), aiCfg, aiReq, candidates, 15); cerr == nil && len(curated) > 0 {
				candidates = curated
				usedAI = true
			} else if cerr != nil {
				log.Printf("ai curation failed, falling back to shuffled deezer pool: %v", cerr)
				candidates = trimCandidates(candidates, maxPerArtist, 15)
			}
		} else {
			candidates = trimCandidates(candidates, maxPerArtist, 15)
		}

		songs := h.lrc.EnrichBatch(r.Context(), candidates, 8)
		log.Printf("deezer batch stats: queries=%v raw=%d selected=%d lrclib_matched=%d used_ai=%v",
			queries, len(tracks), len(candidates), len(songs), usedAI)
		if len(songs) > 0 {
			source := "deezer"
			if usedAI {
				source = "deezer+ai"
			}
			writeJSON(w, http.StatusOK, batchResponseBody{
				Source: source,
				Songs:  songs,
			})
			return
		}
	} else if err != nil {
		log.Printf("deezer fetch failed (queries=%v): %v", queries, err)
	}

	// 2. Fallback to direct AI generation when Deezer has no playable matches
	if hasAI {
		candidates, err := h.aiClient.GenerateBatch(r.Context(), aiCfg, aiReq)
		if err == nil && len(candidates) > 0 {
			songs := h.lrc.EnrichBatch(r.Context(), candidates, 8)
			log.Printf("ai direct batch stats: candidates=%d lrclib_matched=%d", len(candidates), len(songs))
			if len(songs) > 0 {
				writeJSON(w, http.StatusOK, batchResponseBody{
					Source: "ai",
					Songs:  songs,
				})
				return
			}
			log.Printf("ai batch ok (%d candidates) but lrclib returned 0 matches", len(candidates))
			h.writeFallback(w, req, maxPerArtist, "Lirik dari LRCLIB tidak ditemukan untuk batch ini; menggunakan katalog lokal sementara.")
			return
		}
		notice := "Gagal menghubungi Deezer & AI; beralih ke katalog lokal."
		if err != nil {
			log.Printf("ai batch failed (base=%s model=%s): %v", aiCfg.BaseURL, aiCfg.Model, err)
			notice = fmt.Sprintf("Deezer tidak menemukan kecocokan & AI gagal (%s); beralih ke katalog lokal.", err.Error())
		}
		h.writeFallback(w, req, maxPerArtist, notice)
		return
	}

	// 3. Final fallback to embedded local catalog
	h.writeFallback(w, req, maxPerArtist, "Tidak dapat memuat lagu dari Deezer/LRCLIB; menggunakan katalog lokal sementara.")
}

func tracksToCandidates(tracks []deezer.Track, req batchRequestBody) []ai.Candidate {
	region := strings.TrimSpace(req.Region)
	if region == "" || strings.EqualFold(region, "Semua") {
		region = "Campuran"
	}
	genre := strings.TrimSpace(req.Genre)
	if genre == "" || strings.EqualFold(genre, "Semua") {
		genre = "Musik"
	}
	subgenre := strings.TrimSpace(req.Subgenre)
	if strings.EqualFold(subgenre, "Semua") {
		subgenre = ""
	}
	out := make([]ai.Candidate, 0, len(tracks))
	for _, tr := range tracks {
		out = append(out, ai.Candidate{
			Title:    tr.Title,
			Artist:   tr.Artist,
			Region:   region,
			Genre:    genre,
			Subgenre: subgenre,
		})
	}
	return out
}

func trimCandidates(candidates []ai.Candidate, maxPerArtist, limit int) []ai.Candidate {
	limited := ai.ApplyArtistLimit(candidates, maxPerArtist)
	if limit > 0 && len(limited) > limit {
		limited = limited[:limit]
	}
	return limited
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

func (h *Handler) writeFallback(w http.ResponseWriter, req batchRequestBody, maxPerArtist int, notice string) {
	songs := fallback.Pick(fallback.Filter{
		Region:        req.Region,
		Genre:         req.Genre,
		Subgenre:      req.Subgenre,
		Era:           req.Era,
		CustomPrompt:  req.CustomPrompt,
		ExcludeTitles: req.ExcludeTitles,
		CurrentYear:   time.Now().Year(),
	})
	if maxPerArtist > 0 {
		counts := make(map[string]int, len(songs))
		filtered := make([]fallback.Song, 0, len(songs))
		for _, s := range songs {
			key := strings.ToLower(strings.TrimSpace(s.Artist))
			if counts[key] >= maxPerArtist {
				continue
			}
			counts[key]++
			filtered = append(filtered, s)
		}
		if len(filtered) > 0 {
			songs = filtered
		}
	}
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
