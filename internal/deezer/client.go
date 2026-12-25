package deezer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const defaultDeezerBase = "https://api.deezer.com"

var nonOriginalRe = regexp.MustCompile(`(?i)\b(live|karaoke|instrumental|acoustic|cover|sped up|slowed|nightcore|tribute)\b`)

// Client queries Deezer's public playlist & track endpoints (no API key required).
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

// NewClient creates a Deezer client with an 8s per-request timeout.
func NewClient() *Client {
	return &Client{
		BaseURL:    defaultDeezerBase,
		HTTPClient: &http.Client{Timeout: 8 * time.Second},
	}
}

// Playlist represents a Deezer playlist summary.
type Playlist struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	NbTracks int    `json:"nb_tracks"`
}

// Track represents a minimal playable track from Deezer.
type Track struct {
	Title  string
	Artist string
}

// FetchOptions controls how Deezer playlist tracks are gathered and filtered.
type FetchOptions struct {
	ExcludeTitles     []string
	AvoidNonOriginal  bool
	MaxPlaylists      int
	TracksPerPlaylist int
}

type playlistSearchResponse struct {
	Data []Playlist `json:"data"`
}

type playlistTracksResponse struct {
	Data []struct {
		Title  string `json:"title"`
		Artist struct {
			Name string `json:"name"`
		} `json:"artist"`
	} `json:"data"`
}

func (c *Client) baseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if b == "" {
		return defaultDeezerBase
	}
	return b
}

func (c *Client) doGET(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "TebakLaguRobot/1.0")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("deezer status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 512*1024))
}

// SearchPlaylists finds public Deezer playlists matching query.
func (c *Client) SearchPlaylists(ctx context.Context, query string, limit int) ([]Playlist, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, errors.New("query kosong")
	}
	if limit <= 0 {
		limit = 4
	}
	endpoint := fmt.Sprintf("%s/search/playlist?q=%s&limit=%d", c.baseURL(), url.QueryEscape(q), limit)
	body, err := c.doGET(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var parsed playlistSearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	return parsed.Data, nil
}

// GetPlaylistTracks fetches tracks belonging to a Deezer playlist.
func (c *Client) GetPlaylistTracks(ctx context.Context, playlistID int64, limit int) ([]Track, error) {
	if playlistID <= 0 {
		return nil, errors.New("playlist id tidak valid")
	}
	if limit <= 0 {
		limit = 40
	}
	endpoint := fmt.Sprintf("%s/playlist/%d/tracks?limit=%d", c.baseURL(), playlistID, limit)
	body, err := c.doGET(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var parsed playlistTracksResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]Track, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		title := strings.TrimSpace(item.Title)
		artist := strings.TrimSpace(item.Artist.Name)
		if title == "" || artist == "" {
			continue
		}
		out = append(out, Track{Title: title, Artist: artist})
	}
	return out, nil
}

// FetchCandidates searches playlists for up to 3 queries concurrently, fetches their tracks,
// removes duplicates/excluded/non-original tracks, and returns a shuffled candidate slice.
func (c *Client) FetchCandidates(ctx context.Context, queries []string, opts FetchOptions) ([]Track, error) {
	cleanQueries := dedupStrings(queries, 3)
	if len(cleanQueries) == 0 {
		return nil, errors.New("tidak ada query pencarian Deezer")
	}
	maxPlaylists := opts.MaxPlaylists
	if maxPlaylists <= 0 {
		maxPlaylists = 5
	}
	tracksPerPlaylist := opts.TracksPerPlaylist
	if tracksPerPlaylist <= 0 {
		tracksPerPlaylist = 40
	}

	// 1. Search playlists concurrently per query
	playlistLists := make([][]Playlist, len(cleanQueries))
	var wg sync.WaitGroup
	for i, q := range cleanQueries {
		wg.Add(1)
		go func(idx int, query string) {
			defer wg.Done()
			if pls, err := c.SearchPlaylists(ctx, query, 4); err == nil {
				playlistLists[idx] = pls
			}
		}(i, q)
	}
	wg.Wait()

	// Round-robin pick unique playlists across queries so every query is represented
	seenPL := make(map[int64]struct{})
	var selectedPLs []Playlist
	for round := 0; round < 4 && len(selectedPLs) < maxPlaylists; round++ {
		for _, list := range playlistLists {
			if round >= len(list) {
				continue
			}
			pl := list[round]
			if pl.ID <= 0 || pl.NbTracks < 3 {
				continue
			}
			if _, dup := seenPL[pl.ID]; dup {
				continue
			}
			seenPL[pl.ID] = struct{}{}
			selectedPLs = append(selectedPLs, pl)
			if len(selectedPLs) >= maxPlaylists {
				break
			}
		}
	}

	if len(selectedPLs) == 0 {
		return nil, errors.New("tidak ada playlist Deezer yang cocok")
	}

	// 2. Fetch tracks from selected playlists concurrently
	var mu sync.Mutex
	var rawTracks []Track
	for _, pl := range selectedPLs {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			trs, err := c.GetPlaylistTracks(ctx, id, tracksPerPlaylist)
			if err != nil || len(trs) == 0 {
				return
			}
			mu.Lock()
			rawTracks = append(rawTracks, trs...)
			mu.Unlock()
		}(pl.ID)
	}
	wg.Wait()

	// 3. Filter excluded, non-original, and duplicate titles
	excluded := make(map[string]struct{}, len(opts.ExcludeTitles))
	for _, t := range opts.ExcludeTitles {
		excluded[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	seenTitles := make(map[string]struct{})
	var filtered []Track
	for _, tr := range rawTracks {
		tl := strings.ToLower(tr.Title)
		if _, skip := excluded[tl]; skip {
			continue
		}
		if _, dup := seenTitles[tl]; dup {
			continue
		}
		if opts.AvoidNonOriginal && IsNonOriginal(tr.Title) {
			continue
		}
		seenTitles[tl] = struct{}{}
		filtered = append(filtered, tr)
	}

	if len(filtered) == 0 {
		return nil, errors.New("tidak ada track valid dari playlist Deezer")
	}

	rand.Shuffle(len(filtered), func(i, j int) {
		filtered[i], filtered[j] = filtered[j], filtered[i]
	})
	return filtered, nil
}

// IsNonOriginal reports whether a track title indicates a live, karaoke, cover, or similar variant.
func IsNonOriginal(title string) bool {
	return nonOriginalRe.MatchString(title)
}

// ApplyArtistLimit enforces at most maxPerArtist tracks per artist (case-insensitive).
// A non-positive maxPerArtist means unlimited.
func ApplyArtistLimit(tracks []Track, maxPerArtist int) []Track {
	if maxPerArtist <= 0 {
		return tracks
	}
	counts := make(map[string]int, len(tracks))
	out := make([]Track, 0, len(tracks))
	for _, tr := range tracks {
		key := strings.ToLower(strings.TrimSpace(tr.Artist))
		if counts[key] >= maxPerArtist {
			continue
		}
		counts[key]++
		out = append(out, tr)
	}
	return out
}

// BuildQueries constructs 1-2 Deezer playlist search queries directly from filters
// when AI query planning is unavailable or skipped.
func BuildQueries(region, genre, subgenre, era, customPrompt string) []string {
	var queries []string

	if cp := normalizeQuery(customPrompt); cp != "" {
		queries = append(queries, cp)
		// If user also selected a specific region/genre not already mentioned, add a combined query
		var extra []string
		lower := strings.ToLower(cp)
		if !isAll(genre) && !strings.Contains(lower, strings.ToLower(cleanToken(genre))) {
			extra = append(extra, cleanToken(genre))
		}
		if !isAll(region) && !strings.Contains(lower, strings.ToLower(cleanToken(region))) {
			extra = append(extra, cleanToken(region))
		}
		if len(extra) > 0 {
			queries = append(queries, strings.TrimSpace(cp+" "+strings.Join(extra, " ")))
		}
		return dedupStrings(queries, 2)
	}

	var parts []string
	if !isAll(subgenre) {
		parts = append(parts, cleanToken(subgenre))
	} else if !isAll(genre) {
		parts = append(parts, cleanToken(genre))
	}
	if !isAll(region) {
		parts = append(parts, cleanToken(region))
	}
	if !isAll(era) {
		parts = append(parts, cleanEra(era))
	}

	if len(parts) == 0 {
		return []string{"hits indonesia", "top hits"}
	}
	queries = append(queries, normalizeQuery(strings.Join(parts, " ")))
	// If subgenre was used, also add a broader genre+region fallback query
	if !isAll(subgenre) && !isAll(genre) {
		broad := cleanToken(genre)
		if !isAll(region) {
			broad += " " + cleanToken(region)
		}
		queries = append(queries, normalizeQuery(broad))
	}
	return dedupStrings(queries, 2)
}

func normalizeQuery(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"hiphop", "hip hop",
		"HipHop", "hip hop",
		"HIPHOP", "hip hop",
		"kpop", "k-pop",
		"Kpop", "k-pop",
		"jpop", "j-pop",
		"Jpop", "j-pop",
		"R&B/Hip-Hop", "hip hop",
		"r&b/hip-hop", "hip hop",
		"Indie/Folk", "indie",
		"Ballad/Galau", "galau",
		"Dangdut/Koplo", "dangdut koplo",
		"OST/Anime", "anime ost",
		"J-Pop/Anime", "j-pop anime",
	)
	s = replacer.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func cleanToken(v string) string {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "barat":
		return "english"
	case "r&b/hip-hop":
		return "hip hop"
	case "indie/folk":
		return "indie"
	case "ballad/galau":
		return "galau"
	case "dangdut/koplo":
		return "dangdut koplo"
	case "ost/anime":
		return "anime ost"
	case "j-pop/anime":
		return "anime"
	default:
		return v
	}
}

func cleanEra(era string) string {
	switch strings.ToLower(strings.TrimSpace(era)) {
	case "3 tahun terakhir":
		return "terbaru"
	case "klasik (<1990)":
		return "klasik"
	default:
		return strings.TrimSpace(era)
	}
}

func isAll(v string) bool {
	v = strings.TrimSpace(strings.ToLower(v))
	return v == "" || v == "semua" || v == "all" || v == "semua era"
}

func dedupStrings(in []string, max int) []string {
	seen := make(map[string]struct{}, len(in))
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		key := strings.ToLower(s)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, s)
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out
}
