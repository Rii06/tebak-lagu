package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var thinkBlockRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

// Config holds OpenAI-compatible provider credentials and endpoint.
type Config struct {
	BaseURL string `json:"baseUrl"`
	Model   string `json:"model"`
	APIKey  string `json:"apiKey"`
}

// BatchRequest describes what kind of songs to generate.
type BatchRequest struct {
	Region        string
	Genre         string
	Subgenre      string
	Era           string
	Difficulty    string
	CustomPrompt  string
	ExcludeTitles []string
	MaxPerArtist  int // 0 = unlimited
	Count         int
}

// Candidate is a song suggested by the AI before lyrics enrichment.
type Candidate struct {
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Year     int    `json:"year"`
	Region   string `json:"region"`
	Genre    string `json:"genre"`
	Subgenre string `json:"subgenre"`
	Lang     string `json:"lang"`
}

// Client calls OpenAI-compatible chat completion APIs.
type Client struct {
	HTTPClient *http.Client
}

// NewClient creates an AI client with a 60s timeout.
func NewClient() *Client {
	return &Client{
		HTTPClient: &http.Client{Timeout: 60 * time.Second},
	}
}

// ValidateBaseURL ensures only https:// or local http:// endpoints are allowed.
func ValidateBaseURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("base URL kosong")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("format base URL tidak valid")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || host == "127.0.0.1" {
			return nil
		}
		return errors.New("base URL harus menggunakan https:// (kecuali localhost)")
	default:
		return errors.New("skema base URL tidak didukung")
	}
}

type thinkingConfig struct {
	Type string `json:"type"`
}

type chatRequest struct {
	Model           string          `json:"model"`
	Temperature     float64         `json:"temperature"`
	MaxTokens       int             `json:"max_tokens"`
	Thinking        *thinkingConfig `json:"thinking,omitempty"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
	Messages        []chatMessage   `json:"messages"`
}

func isDeepSeek(baseURL string) bool {
	return strings.Contains(strings.ToLower(baseURL), "deepseek")
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// ResolveChatEndpoint returns the chat/completions URL without duplicating the suffix.
func ResolveChatEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(strings.ToLower(base), "/chat/completions") {
		return base
	}
	return base + "/chat/completions"
}

// TestConnection performs a minimal chat completion request to verify credentials and model.
func (c *Client) TestConnection(ctx context.Context, cfg Config) error {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return errors.New("API key AI kosong")
	}
	if err := ValidateBaseURL(cfg.BaseURL); err != nil {
		return err
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = "deepseek-chat"
	}

	payload := chatRequest{
		Model:       model,
		Temperature: 0,
		MaxTokens:   5,
		Messages:    []chatMessage{{Role: "user", Content: "Reply OK"}},
	}
	if isDeepSeek(cfg.BaseURL) {
		payload.Thinking = &thinkingConfig{Type: "disabled"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, ResolveChatEndpoint(cfg.BaseURL), bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("gagal menghubungi AI API: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if err != nil {
		return err
	}

	var parsed chatResponse
	_ = json.Unmarshal(respBytes, &parsed)
	if resp.StatusCode >= 400 {
		if parsed.Error != nil && parsed.Error.Message != "" {
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, parsed.Error.Message)
		}
		return fmt.Errorf("HTTP %d dari AI API", resp.StatusCode)
	}
	if len(parsed.Choices) == 0 {
		return errors.New("respons AI kosong (cek Base URL dan nama model)")
	}
	return nil
}

// GenerateBatch asks the LLM for a diverse list of songs matching req.
func (c *Client) GenerateBatch(ctx context.Context, cfg Config, req BatchRequest) ([]Candidate, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("API key AI kosong")
	}
	if err := ValidateBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = "deepseek-chat"
	}
	count := req.Count
	if count <= 0 || count > 30 {
		count = 15
	}

	endpoint := ResolveChatEndpoint(cfg.BaseURL)

	payload := chatRequest{
		Model:       model,
		Temperature: 0.95,
		MaxTokens:   8192,
		Messages: []chatMessage{
			{
				Role: "system",
				Content: "Kamu adalah kurator musik profesional untuk game Tebak Lagu. " +
					"Langsung jawab dengan JSON array valid tanpa teks tambahan, tanpa komentar, tanpa penjelasan panjang. " +
					"Setiap elemen objek wajib memiliki field: title, artist, year (integer), region, genre, subgenre, lang (kode ISO 2 huruf: id, en, ko, atau ja). " +
					"Semua lagu harus nyata, memiliki lirik vokal (bukan instrumental), dan setiap lagu wajib dari artis yang BERBEDA.",
			},
			{
				Role:    "user",
				Content: buildUserPrompt(req, count),
			},
		},
	}
	if isDeepSeek(cfg.BaseURL) {
		payload.Thinking = &thinkingConfig{Type: "enabled"}
		payload.ReasoningEffort = "low"
	}

	resp, respBytes, err := c.doChatRequest(ctx, endpoint, cfg.APIKey, payload)
	if err != nil {
		return nil, err
	}
	// If a custom DeepSeek-compatible proxy rejects thinking/reasoning_effort with HTTP 400, retry once without them.
	if resp.StatusCode == http.StatusBadRequest && (payload.Thinking != nil || payload.ReasoningEffort != "") {
		payload.Thinking = nil
		payload.ReasoningEffort = ""
		resp, respBytes, err = c.doChatRequest(ctx, endpoint, cfg.APIKey, payload)
		if err != nil {
			return nil, err
		}
	}

	var parsed chatResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("AI API error HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("respons AI tidak valid: %w", err)
	}
	if resp.StatusCode >= 400 {
		msg := fmt.Sprintf("AI API error HTTP %d", resp.StatusCode)
		if parsed.Error != nil && parsed.Error.Message != "" {
			msg = parsed.Error.Message
		}
		return nil, errors.New(msg)
	}
	if len(parsed.Choices) == 0 {
		return nil, errors.New("AI tidak mengembalikan pilihan lagu")
	}

	rawContent := parsed.Choices[0].Message.Content
	candidates, err := ParseCandidates(rawContent, req.ExcludeTitles, req.MaxPerArtist)
	if err != nil {
		preview := strings.ReplaceAll(strings.TrimSpace(rawContent), "\n", " ")
		if len(preview) > 240 {
			preview = preview[:240] + "..."
		}
		log.Printf("ai parse failed (model=%s, len=%d): %v | preview=%q", model, len(rawContent), err, preview)
		return nil, err
	}
	return candidates, nil
}

// PlanDeezerQueries asks the LLM to translate user prompt & filters into 2-3 concise
// Deezer playlist search queries (fast call without reasoning overhead).
func (c *Client) PlanDeezerQueries(ctx context.Context, cfg Config, req BatchRequest) ([]string, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("API key AI kosong")
	}
	if err := ValidateBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = "deepseek-chat"
	}

	payload := chatRequest{
		Model:       model,
		Temperature: 0.4,
		MaxTokens:   300,
		Messages: []chatMessage{
			{
				Role: "system",
				Content: "Kamu adalah asisten pencarian playlist musik di Deezer. " +
					"Ubah permintaan & filter user menjadi 2-3 kata kunci pencarian playlist Deezer yang singkat (1-4 kata), alami, dan umum dipakai orang membuat playlist " +
					"(contoh: \"hipdut\", \"hip hop indonesia\", \"galau indonesia 2000an\", \"anime opening\"). " +
					"Langsung jawab HANYA dengan JSON array string tanpa teks tambahan, contoh: [\"hipdut\",\"hip hop dangdut\"].",
			},
			{
				Role:    "user",
				Content: buildFilterSummary(req),
			},
		},
	}
	if isDeepSeek(cfg.BaseURL) {
		payload.Thinking = &thinkingConfig{Type: "disabled"}
	}

	raw, err := c.execSimpleChat(ctx, cfg, payload)
	if err != nil {
		return nil, err
	}
	return ParseQueryList(raw)
}

// CurateCandidates asks the LLM to select the best targetCount songs from a larger
// Deezer candidate list so the result matches vibe, genre, era, difficulty, and artist limits.
func (c *Client) CurateCandidates(ctx context.Context, cfg Config, req BatchRequest, candidates []Candidate, targetCount int) ([]Candidate, error) {
	if len(candidates) == 0 {
		return nil, errors.New("kandidat kosong")
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("API key AI kosong")
	}
	if err := ValidateBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}
	if targetCount <= 0 {
		targetCount = 15
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = "deepseek-chat"
	}

	pool := candidates
	if len(pool) > 60 {
		pool = pool[:60]
	}

	var b strings.Builder
	b.WriteString(buildFilterSummary(req))
	if req.MaxPerArtist > 0 {
		fmt.Fprintf(&b, "\nAturan: maksimal %d lagu per artis.", req.MaxPerArtist)
	}
	fmt.Fprintf(&b, "\nPilih maksimal %d nomor indeks terbaik yang paling cocok dari daftar berikut:\n", targetCount)
	for i, cand := range pool {
		fmt.Fprintf(&b, "%d: %s — %s\n", i, cand.Title, cand.Artist)
	}
	b.WriteString("Kembalikan HANYA JSON array berisi angka indeks, contoh: [0, 3, 5, 8]")

	payload := chatRequest{
		Model:       model,
		Temperature: 0.3,
		MaxTokens:   512,
		Messages: []chatMessage{
			{
				Role: "system",
				Content: "Kamu adalah kurator musik untuk game Tebak Lagu. " +
					"Pilih lagu yang paling akurat sesuai genre, tema, era, dan tingkat popularitas yang diminta user dari daftar yang diberikan. " +
					"Langsung jawab HANYA dengan JSON array angka indeks tanpa teks tambahan.",
			},
			{
				Role:    "user",
				Content: b.String(),
			},
		},
	}
	if isDeepSeek(cfg.BaseURL) {
		payload.Thinking = &thinkingConfig{Type: "disabled"}
	}

	raw, err := c.execSimpleChat(ctx, cfg, payload)
	if err != nil {
		return nil, err
	}
	indices, err := ParseCuratedIndices(raw, len(pool))
	if err != nil {
		return nil, err
	}

	selected := make([]Candidate, 0, len(indices))
	for _, idx := range indices {
		selected = append(selected, pool[idx])
	}
	selected = ApplyArtistLimit(selected, req.MaxPerArtist)
	if len(selected) == 0 {
		return nil, errors.New("hasil kurasi AI kosong")
	}
	if len(selected) > targetCount {
		selected = selected[:targetCount]
	}
	return selected, nil
}

func (c *Client) execSimpleChat(ctx context.Context, cfg Config, payload chatRequest) (string, error) {
	endpoint := ResolveChatEndpoint(cfg.BaseURL)
	resp, respBytes, err := c.doChatRequest(ctx, endpoint, cfg.APIKey, payload)
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusBadRequest && payload.Thinking != nil {
		payload.Thinking = nil
		resp, respBytes, err = c.doChatRequest(ctx, endpoint, cfg.APIKey, payload)
		if err != nil {
			return "", err
		}
	}
	var parsed chatResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("AI API error HTTP %d", resp.StatusCode)
		}
		return "", fmt.Errorf("respons AI tidak valid: %w", err)
	}
	if resp.StatusCode >= 400 {
		msg := fmt.Sprintf("AI API error HTTP %d", resp.StatusCode)
		if parsed.Error != nil && parsed.Error.Message != "" {
			msg = parsed.Error.Message
		}
		return "", errors.New(msg)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("respons AI kosong")
	}
	return parsed.Choices[0].Message.Content, nil
}

func (c *Client) doChatRequest(ctx context.Context, endpoint, apiKey string, payload chatRequest) (*http.Response, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, nil, fmt.Errorf("gagal menghubungi AI API: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, nil, err
	}
	return resp, respBytes, nil
}

func buildFilterSummary(req BatchRequest) string {
	var b strings.Builder
	if cp := strings.TrimSpace(req.CustomPrompt); cp != "" {
		fmt.Fprintf(&b, "- Tema / Permintaan utama: %s\n", cp)
	}
	if req.Region != "" && !strings.EqualFold(req.Region, "Semua") {
		fmt.Fprintf(&b, "- Wilayah/Bahasa: %s\n", req.Region)
	}
	if req.Genre != "" && !strings.EqualFold(req.Genre, "Semua") {
		fmt.Fprintf(&b, "- Genre: %s\n", req.Genre)
	}
	if req.Subgenre != "" && !strings.EqualFold(req.Subgenre, "Semua") {
		fmt.Fprintf(&b, "- Subgenre: %s\n", req.Subgenre)
	}
	if req.Era != "" && !strings.EqualFold(req.Era, "Semua Era") {
		fmt.Fprintf(&b, "- Era/Tahun: %s (tahun saat ini %d)\n", req.Era, time.Now().Year())
	}
	if req.Difficulty != "" {
		fmt.Fprintf(&b, "- Popularitas: %s\n", req.Difficulty)
	}
	if b.Len() == 0 {
		b.WriteString("- Lagu populer Indonesia & internasional yang seru untuk ditebak\n")
	}
	return b.String()
}

func buildUserPrompt(req BatchRequest, count int) string {
	var b strings.Builder
	artistRule := "boleh lebih dari satu lagu dari artis yang sama jika cocok"
	if req.MaxPerArtist == 1 {
		artistRule = "semua artis harus berbeda"
	} else if req.MaxPerArtist > 1 {
		artistRule = fmt.Sprintf("maksimal %d lagu per artis", req.MaxPerArtist)
	}
	fmt.Fprintf(&b, "Buatkan daftar %d lagu nyata yang variatif (%s).\n", count, artistRule)
	b.WriteString(buildFilterSummary(req))

	if len(req.ExcludeTitles) > 0 {
		limit := req.ExcludeTitles
		if len(limit) > 40 {
			limit = limit[len(limit)-40:]
		}
		fmt.Fprintf(&b, "- JANGAN sertakan lagu berikut karena sudah dimainkan: %s\n", strings.Join(limit, ", "))
	}

	b.WriteString("Kembalikan HANYA JSON array: [{\"title\":\"...\",\"artist\":\"...\",\"year\":2023,\"region\":\"Indonesia\",\"genre\":\"Pop\",\"subgenre\":\"Pop Galau\",\"lang\":\"id\"}]")
	return b.String()
}

func stripLLMFormatting(content string) string {
	cleaned := thinkBlockRe.ReplaceAllString(content, "")
	cleaned = strings.TrimSpace(cleaned)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```JSON")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	return strings.TrimSpace(cleaned)
}

// ParseQueryList extracts a JSON array of search query strings from LLM output.
func ParseQueryList(content string) ([]string, error) {
	cleaned := stripLLMFormatting(content)
	startArr := strings.Index(cleaned, "[")
	endArr := strings.LastIndex(cleaned, "]")
	if startArr == -1 || endArr <= startArr {
		return nil, errors.New("JSON array query tidak ditemukan")
	}
	var raw []string
	if err := json.Unmarshal([]byte(cleaned[startArr:endArr+1]), &raw); err != nil {
		return nil, fmt.Errorf("gagal parse query Deezer dari AI: %w", err)
	}
	seen := make(map[string]struct{}, len(raw))
	var out []string
	for _, q := range raw {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		key := strings.ToLower(q)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, q)
		if len(out) >= 3 {
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New("daftar query AI kosong")
	}
	return out, nil
}

// ParseCuratedIndices extracts valid unique integer indices in [0, total) from LLM output.
func ParseCuratedIndices(content string, total int) ([]int, error) {
	cleaned := stripLLMFormatting(content)
	startArr := strings.Index(cleaned, "[")
	endArr := strings.LastIndex(cleaned, "]")
	if startArr == -1 || endArr <= startArr {
		return nil, errors.New("JSON array indeks kurasi tidak ditemukan")
	}
	var raw []int
	if err := json.Unmarshal([]byte(cleaned[startArr:endArr+1]), &raw); err != nil {
		return nil, fmt.Errorf("gagal parse indeks kurasi AI: %w", err)
	}
	seen := make(map[int]struct{}, len(raw))
	var out []int
	for _, idx := range raw {
		if idx < 0 || idx >= total {
			continue
		}
		if _, dup := seen[idx]; dup {
			continue
		}
		seen[idx] = struct{}{}
		out = append(out, idx)
	}
	if len(out) == 0 {
		return nil, errors.New("tidak ada indeks kurasi valid dari AI")
	}
	return out, nil
}

// ApplyArtistLimit keeps at most maxPerArtist candidates per artist (case-insensitive).
// A non-positive maxPerArtist means unlimited.
func ApplyArtistLimit(candidates []Candidate, maxPerArtist int) []Candidate {
	if maxPerArtist <= 0 {
		return candidates
	}
	counts := make(map[string]int, len(candidates))
	out := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		key := strings.ToLower(strings.TrimSpace(c.Artist))
		if counts[key] >= maxPerArtist {
			continue
		}
		counts[key]++
		out = append(out, c)
	}
	return out
}

// ParseCandidates extracts a JSON array of songs from raw LLM output,
// strips <think> blocks, supports {"songs":[...]} wrappers, removes excluded titles,
// deduplicates titles, and enforces maxPerArtist (0 = unlimited).
func ParseCandidates(content string, excludeTitles []string, maxPerArtist int) ([]Candidate, error) {
	cleaned := stripLLMFormatting(content)

	if cleaned == "" {
		return nil, errors.New("respons teks AI kosong (mungkin token habis di reasoning)")
	}

	var raw []Candidate
	startArr := strings.Index(cleaned, "[")
	endArr := strings.LastIndex(cleaned, "]")
	if startArr != -1 && endArr > startArr {
		if err := json.Unmarshal([]byte(cleaned[startArr:endArr+1]), &raw); err != nil {
			return nil, fmt.Errorf("gagal parse JSON lagu dari AI: %w", err)
		}
	} else {
		// Fallback: check if model wrapped the array inside an object like {"songs":[...]}
		startObj := strings.Index(cleaned, "{")
		endObj := strings.LastIndex(cleaned, "}")
		if startObj == -1 || endObj <= startObj {
			return nil, errors.New("JSON array tidak ditemukan pada respons AI")
		}
		var wrapper struct {
			Songs []Candidate `json:"songs"`
			Data  []Candidate `json:"data"`
		}
		if err := json.Unmarshal([]byte(cleaned[startObj:endObj+1]), &wrapper); err != nil {
			return nil, fmt.Errorf("gagal parse JSON objek dari AI: %w", err)
		}
		if len(wrapper.Songs) > 0 {
			raw = wrapper.Songs
		} else {
			raw = wrapper.Data
		}
		if len(raw) == 0 {
			return nil, errors.New("JSON array tidak ditemukan pada respons AI")
		}
	}

	excluded := make(map[string]struct{}, len(excludeTitles))
	for _, t := range excludeTitles {
		excluded[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}

	seenTitles := make(map[string]struct{})
	artistCounts := make(map[string]int)
	var out []Candidate

	for _, c := range raw {
		c.Title = strings.TrimSpace(c.Title)
		c.Artist = strings.TrimSpace(c.Artist)
		if c.Title == "" || c.Artist == "" {
			continue
		}
		tl := strings.ToLower(c.Title)
		al := strings.ToLower(c.Artist)
		if _, skip := excluded[tl]; skip {
			continue
		}
		if _, dup := seenTitles[tl]; dup {
			continue
		}
		if maxPerArtist > 0 && artistCounts[al] >= maxPerArtist {
			continue
		}
		c.Lang = normalizeLang(c.Lang, c.Region)
		if c.Region == "" {
			c.Region = "Campuran"
		}
		if c.Genre == "" {
			c.Genre = "Pop"
		}
		seenTitles[tl] = struct{}{}
		artistCounts[al]++
		out = append(out, c)
	}

	if len(out) == 0 {
		return nil, errors.New("tidak ada kandidat lagu valid dari respons AI")
	}
	return out, nil
}

func normalizeLang(lang, region string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if len(l) >= 2 {
		l = l[:2]
	}
	switch l {
	case "id", "en", "ko", "ja":
		return l
	}
	r := strings.ToLower(region)
	switch {
	case strings.Contains(r, "indo"):
		return "id"
	case strings.Contains(r, "k-pop") || strings.Contains(r, "korea"):
		return "ko"
	case strings.Contains(r, "j-pop") || strings.Contains(r, "anime") || strings.Contains(r, "jepang"):
		return "ja"
	default:
		return "en"
	}
}
