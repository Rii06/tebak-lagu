package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"tebak-lagu/internal/ai"
	"tebak-lagu/internal/fallback"
)

const defaultLRCLIBBase = "https://lrclib.net"

var (
	lrcTimestampRe  = regexp.MustCompile(`^\s*\[\d{1,2}:\d{2}(?:\.\d{1,3})?\]\s*`)
	sectionHeaderRe = regexp.MustCompile(`(?i)^\s*[\[\(]?(verse|chorus|pre-chorus|bridge|intro|outro|hook|reff|interlude|instrumental|part)\b.*[\]\):]?\s*$`)
)

// Client fetches real song lyrics from LRCLIB.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

// NewClient creates a LRCLIB client with a 6s per-request timeout.
func NewClient() *Client {
	return &Client{
		BaseURL:    defaultLRCLIBBase,
		HTTPClient: &http.Client{Timeout: 6 * time.Second},
	}
}

type lrclibTrack struct {
	TrackName    string `json:"trackName"`
	ArtistName   string `json:"artistName"`
	PlainLyrics  string `json:"plainLyrics"`
	SyncedLyrics string `json:"syncedLyrics"`
	Instrumental bool   `json:"instrumental"`
}

// FetchExcerpt retrieves a clean 4-line lyric excerpt for the given song.
func (c *Client) FetchExcerpt(ctx context.Context, title, artist string) (string, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = defaultLRCLIBBase
	}

	// 1. Exact lookup via /api/get
	getURL := base + "/api/get?track_name=" + url.QueryEscape(title) + "&artist_name=" + url.QueryEscape(artist)
	if track, err := c.fetchSingle(ctx, getURL); err == nil {
		if ex := pickFromTrack(track); ex != "" {
			return ex, nil
		}
	}

	// 2. Fallback fuzzy lookup via /api/search?q=artist+title
	searchURL := base + "/api/search?q=" + url.QueryEscape(artist+" "+title)
	if tracks, err := c.fetchSearch(ctx, searchURL); err == nil {
		for _, tr := range tracks {
			if ex := pickFromTrack(tr); ex != "" {
				return ex, nil
			}
		}
	}

	// 3. Fallback title-only lookup (helps collaborations/aliases like "Band A & Band B")
	// Requires matching at least the primary artist token so we don't grab an unrelated cover/song.
	titleURL := base + "/api/search?q=" + url.QueryEscape(title)
	tracks, err := c.fetchSearch(ctx, titleURL)
	if err != nil {
		return "", err
	}
	artistToken := primaryArtistToken(artist)
	for _, tr := range tracks {
		if artistToken != "" && !strings.Contains(strings.ToLower(tr.ArtistName), artistToken) {
			continue
		}
		if ex := pickFromTrack(tr); ex != "" {
			return ex, nil
		}
	}
	return "", errors.New("lirik tidak ditemukan di LRCLIB")
}

func primaryArtistToken(artist string) string {
	fields := strings.Fields(strings.ToLower(artist))
	for _, f := range fields {
		f = strings.Trim(f, ",.&()[]")
		if len(f) >= 2 && f != "the" && f != "feat" && f != "ft" {
			return f
		}
	}
	return ""
}

func (c *Client) fetchSingle(ctx context.Context, endpoint string) (lrclibTrack, error) {
	var tr lrclibTrack
	body, err := c.doGET(ctx, endpoint)
	if err != nil {
		return tr, err
	}
	if err := json.Unmarshal(body, &tr); err != nil {
		return tr, err
	}
	return tr, nil
}

func (c *Client) fetchSearch(ctx context.Context, endpoint string) ([]lrclibTrack, error) {
	body, err := c.doGET(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var tracks []lrclibTrack
	if err := json.Unmarshal(body, &tracks); err != nil {
		return nil, err
	}
	return tracks, nil
}

func (c *Client) doGET(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "TebakLaguRobot/1.0 (https://github.com/tebak-lagu)")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("lrclib status non-200")
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256*1024))
}

func pickFromTrack(tr lrclibTrack) string {
	if tr.Instrumental {
		return ""
	}
	raw := tr.PlainLyrics
	if strings.TrimSpace(raw) == "" {
		raw = tr.SyncedLyrics
	}
	return ExtractExcerpt(raw)
}

// EnrichBatch fetches LRCLIB lyrics for candidates concurrently (up to maxWorkers)
// and returns a shuffled slice of playable songs that have verified lyrics.
func (c *Client) EnrichBatch(ctx context.Context, candidates []ai.Candidate, maxWorkers int) []fallback.Song {
	if len(candidates) == 0 {
		return nil
	}
	if maxWorkers <= 0 {
		maxWorkers = 8
	}

	sem := make(chan struct{}, maxWorkers)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var songs []fallback.Song

	for _, cand := range candidates {
		wg.Add(1)
		go func(item ai.Candidate) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			excerpt, err := c.FetchExcerpt(ctx, item.Title, item.Artist)
			if err != nil || excerpt == "" {
				return
			}

			mu.Lock()
			songs = append(songs, fallback.Song{
				Title:    item.Title,
				Artist:   item.Artist,
				Year:     item.Year,
				Region:   item.Region,
				Genre:    item.Genre,
				Subgenre: item.Subgenre,
				Lang:     DetectLang(excerpt, item.Lang),
				Lyrics:   excerpt,
			})
			mu.Unlock()
		}(cand)
	}

	wg.Wait()

	rand.Shuffle(len(songs), func(i, j int) {
		songs[i], songs[j] = songs[j], songs[i]
	})
	return songs
}

// ExtractExcerpt cleans raw or LRC-synced lyrics and returns up to 12 lines
// starting around 25% into the song so it covers verse + chorus cleanly.
func ExtractExcerpt(raw string) string {
	const excerptLines = 12

	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	rawLines := strings.Split(raw, "\n")

	var lines []string
	for _, l := range rawLines {
		l = lrcTimestampRe.ReplaceAllString(l, "")
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if sectionHeaderRe.MatchString(l) {
			continue
		}
		// Skip tiny filler lines like "ooh", "yeah", "ah"
		if len([]rune(l)) < 5 {
			continue
		}
		lines = append(lines, l)
	}

	if len(lines) < 2 {
		return ""
	}
	if len(lines) <= excerptLines {
		return strings.Join(lines, "\n")
	}

	// Pick a 12-line window starting around 25% of the song.
	start := len(lines) * 25 / 100
	if start+excerptLines > len(lines) {
		start = len(lines) - excerptLines
	}
	return strings.Join(lines[start:start+excerptLines], "\n")
}

var (
	enStopwords = map[string]struct{}{
		"the": {}, "and": {}, "you": {}, "that": {}, "with": {}, "for": {}, "this": {},
		"have": {}, "from": {}, "your": {}, "i'm": {}, "it's": {}, "don't": {}, "can't": {},
		"we": {}, "she": {}, "he": {}, "they": {}, "know": {}, "feel": {}, "like": {},
		"my": {}, "me": {}, "are": {}, "was": {}, "but": {}, "all": {}, "not": {},
		"just": {}, "want": {}, "still": {}, "about": {}, "everything": {}, "there's": {},
	}
	idStopwords = map[string]struct{}{
		"yang": {}, "dan": {}, "aku": {}, "kamu": {}, "kau": {}, "tidak": {}, "tak": {},
		"ini": {}, "itu": {}, "untuk": {}, "dengan": {}, "kita": {}, "dia": {}, "ada": {},
		"bisa": {}, "dalam": {}, "dari": {}, "rasa": {}, "hati": {}, "cinta": {}, "selalu": {},
		"semua": {}, "ku": {}, "mu": {}, "akan": {}, "jadi": {}, "bila": {}, "saat": {},
		"hanya": {}, "pernah": {}, "masih": {}, "karena": {}, "jangan": {}, "sudah": {},
		"kowe": {}, "ora": {}, "sing": {}, "atiku": {}, "nanging": {},
	}
)

// DetectLang infers the spoken language directly from the actual lyrics text
// (e.g., Indonesian indie bands singing in English, or English K-Pop songs).
func DetectLang(lyrics, fallbackLang string) string {
	var hangul, kana int
	for _, r := range lyrics {
		switch {
		case r >= 0xAC00 && r <= 0xD7AF:
			hangul++
		case (r >= 0x3040 && r <= 0x309F) || (r >= 0x30A0 && r <= 0x30FF):
			kana++
		}
	}
	if hangul >= 4 {
		return "ko"
	}
	if kana >= 4 {
		return "ja"
	}

	var enScore, idScore int
	for _, raw := range strings.Fields(strings.ToLower(lyrics)) {
		w := strings.Trim(raw, `",.!?;:()[]`)
		if _, ok := enStopwords[w]; ok {
			enScore++
		}
		if _, ok := idStopwords[w]; ok {
			idScore++
		}
	}

	if enScore >= 3 && enScore > idScore*2 {
		return "en"
	}
	if idScore >= 3 && idScore > enScore*2 {
		return "id"
	}
	if fallbackLang != "" {
		return fallbackLang
	}
	return "en"
}
