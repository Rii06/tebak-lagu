package fallback

import (
	_ "embed"
	"encoding/json"
	"math/rand/v2"
	"strings"
)

//go:embed songs.json
var songsJSON []byte

// Song represents a playable song item returned to the frontend.
type Song struct {
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Year     int    `json:"year"`
	Region   string `json:"region"`
	Genre    string `json:"genre"`
	Subgenre string `json:"subgenre"`
	Lang     string `json:"lang"`
	Lyrics   string `json:"lyrics"`
}

// Filter controls how fallback songs are narrowed down.
type Filter struct {
	Region        string
	Genre         string
	Subgenre      string
	Era           string
	ExcludeTitles []string
	CurrentYear   int
}

var catalog []Song

func init() {
	if err := json.Unmarshal(songsJSON, &catalog); err != nil {
		panic("fallback: invalid embedded songs.json: " + err.Error())
	}
}

// All returns a copy of the full fallback catalog.
func All() []Song {
	out := make([]Song, len(catalog))
	copy(out, catalog)
	return out
}

// Pick returns a shuffled slice of songs matching the filter.
// If strict filtering yields no songs, it progressively relaxes era/subgenre/genre/region
// so the user always gets playable songs.
func Pick(f Filter) []Song {
	excluded := make(map[string]struct{}, len(f.ExcludeTitles))
	for _, t := range f.ExcludeTitles {
		excluded[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}

	match := func(useRegion, useGenre, useSubgenre, useEra, useExclude bool) []Song {
		var res []Song
		for _, s := range catalog {
			if useExclude {
				if _, skip := excluded[strings.ToLower(strings.TrimSpace(s.Title))]; skip {
					continue
				}
			}
			if useRegion && !isAll(f.Region) && !strings.EqualFold(s.Region, f.Region) {
				continue
			}
			if useGenre && !isAll(f.Genre) && !strings.EqualFold(s.Genre, f.Genre) {
				continue
			}
			if useSubgenre && !isAll(f.Subgenre) && !strings.EqualFold(s.Subgenre, f.Subgenre) {
				continue
			}
			if useEra && !isAll(f.Era) && !matchesEra(s.Year, f.Era, f.CurrentYear) {
				continue
			}
			res = append(res, s)
		}
		return res
	}

	// Progressive relaxation: full -> drop subgenre -> drop era -> drop genre -> region only -> all unplayed -> full catalog
	attempts := [][5]bool{
		{true, true, true, true, true},
		{true, true, false, true, true},
		{true, true, false, false, true},
		{true, false, false, false, true},
		{false, false, false, false, true},
		{false, false, false, false, false},
	}

	var picked []Song
	for _, a := range attempts {
		picked = match(a[0], a[1], a[2], a[3], a[4])
		if len(picked) > 0 {
			break
		}
	}

	rand.Shuffle(len(picked), func(i, j int) {
		picked[i], picked[j] = picked[j], picked[i]
	})
	return picked
}

func isAll(v string) bool {
	v = strings.TrimSpace(strings.ToLower(v))
	return v == "" || v == "semua" || v == "all" || v == "semua era"
}

func matchesEra(year int, era string, currentYear int) bool {
	if currentYear <= 0 {
		currentYear = 2026
	}
	switch strings.ToLower(strings.TrimSpace(era)) {
	case "3 tahun terakhir":
		return year >= currentYear-3
	case "2020-an":
		return year >= 2020 && year <= 2029
	case "2010-an":
		return year >= 2010 && year <= 2019
	case "2000-an":
		return year >= 2000 && year <= 2009
	case "90-an":
		return year >= 1990 && year <= 1999
	case "klasik (<1990)", "klasik":
		return year < 1990
	default:
		return true
	}
}
