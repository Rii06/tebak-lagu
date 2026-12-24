package fallback

import (
	"strings"
	"testing"
)

func TestCatalogIntegrity(t *testing.T) {
	songs := All()
	if len(songs) < 30 {
		t.Fatalf("expected at least 30 fallback songs, got %d", len(songs))
	}

	seen := make(map[string]bool)
	for i, s := range songs {
		if strings.TrimSpace(s.Title) == "" || strings.TrimSpace(s.Artist) == "" || strings.TrimSpace(s.Lyrics) == "" {
			t.Fatalf("song %d missing required fields: %+v", i, s)
		}
		if s.Year < 1950 || s.Year > 2030 {
			t.Fatalf("song %q has suspicious year %d", s.Title, s.Year)
		}
		if s.Lang == "" || s.Region == "" || s.Genre == "" {
			t.Fatalf("song %q missing metadata", s.Title)
		}
		key := strings.ToLower(s.Title + "|" + s.Artist)
		if seen[key] {
			t.Fatalf("duplicate fallback song: %s - %s", s.Artist, s.Title)
		}
		seen[key] = true
	}
}

func TestPickFilteringAndExclusion(t *testing.T) {
	res := Pick(Filter{
		Region:        "Indonesia",
		Genre:         "Pop",
		Era:           "3 Tahun Terakhir",
		CurrentYear:   2026,
		ExcludeTitles: []string{"Sial"},
	})
	if len(res) == 0 {
		t.Fatal("expected non-empty result for Indonesia Pop 3 Tahun Terakhir")
	}
	for _, s := range res {
		if strings.EqualFold(s.Title, "Sial") {
			t.Fatal("excluded title 'Sial' should not be returned")
		}
		if s.Region != "Indonesia" || s.Genre != "Pop" || s.Year < 2023 {
			t.Fatalf("unexpected song in filtered result: %+v", s)
		}
	}
}

func TestPickRelaxesWhenEmpty(t *testing.T) {
	res := Pick(Filter{
		Region:   "Indonesia",
		Genre:    "EDM",
		Subgenre: "Nonexistent Subgenre",
	})
	if len(res) == 0 {
		t.Fatal("expected fallback relaxation to return songs")
	}
}

func TestPickInfersFromCustomPrompt(t *testing.T) {
	res := Pick(Filter{
		Region:       "Semua",
		Genre:        "Semua",
		Era:          "Semua Era",
		CustomPrompt: "Lagu pop Indonesia 3 tahun terakhir",
		CurrentYear:  2026,
	})
	if len(res) == 0 {
		t.Fatal("expected Indonesia Pop recent songs from customPrompt")
	}
	for _, s := range res {
		if s.Region != "Indonesia" || s.Genre != "Pop" || s.Year < 2023 {
			t.Fatalf("customPrompt filter leaked unrelated song: %+v", s)
		}
	}
}
