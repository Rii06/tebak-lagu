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
		count = 20
	}

	endpoint := ResolveChatEndpoint(cfg.BaseURL)

	payload := chatRequest{
		Model:       model,
		Temperature: 0.95,
		MaxTokens:   3500,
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
	candidates, err := ParseCandidates(rawContent, req.ExcludeTitles)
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

func buildUserPrompt(req BatchRequest, count int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Buatkan daftar %d lagu nyata yang variatif (jangan terlalu klise, semua artis harus berbeda).\n", count)

	if cp := strings.TrimSpace(req.CustomPrompt); cp != "" {
		fmt.Fprintf(&b, "Permintaan utama user: %s\n", cp)
	} else {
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
	}

	if req.Difficulty != "" {
		fmt.Fprintf(&b, "- Tingkat kesulitan: %s\n", req.Difficulty)
	}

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

// ParseCandidates extracts a JSON array of songs from raw LLM output,
// strips <think> blocks, supports {"songs":[...]} wrappers, removes excluded titles,
// and deduplicates by title and artist.
func ParseCandidates(content string, excludeTitles []string) ([]Candidate, error) {
	cleaned := thinkBlockRe.ReplaceAllString(content, "")
	cleaned = strings.TrimSpace(cleaned)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```JSON")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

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
	seenArtists := make(map[string]struct{})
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
		if _, dupArtist := seenArtists[al]; dupArtist {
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
		seenArtists[al] = struct{}{}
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
