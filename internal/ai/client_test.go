package ai

import "testing"

func TestValidateBaseURL(t *testing.T) {
	valid := []string{
		"https://api.deepseek.com/v1",
		"https://openrouter.ai/api/v1",
		"http://localhost:11434/v1",
		"http://127.0.0.1:8000/v1",
	}
	for _, u := range valid {
		if err := ValidateBaseURL(u); err != nil {
			t.Errorf("expected %q to be valid, got %v", u, err)
		}
	}

	invalid := []string{
		"",
		"http://example.com/v1",
		"ftp://api.deepseek.com/v1",
		"not-a-url",
	}
	for _, u := range invalid {
		if err := ValidateBaseURL(u); err == nil {
			t.Errorf("expected %q to be invalid", u)
		}
	}
}

func TestParseCandidatesFencedAndDedup(t *testing.T) {
	raw := "Berikut daftarnya:\n```json\n" +
		`[
			{"title":"Komang","artist":"Raim Laode","year":2022,"region":"Indonesia","genre":"Pop","subgenre":"Ballad","lang":"id"},
			{"title":"Sial","artist":"Mahalini","year":2023,"region":"Indonesia","genre":"Pop","subgenre":"Galau","lang":"id"},
			{"title":"Mati-Matian","artist":"Mahalini","year":2024,"region":"Indonesia","genre":"Pop","subgenre":"Galau","lang":"id"},
			{"title":"Sial","artist":"Other Artist","year":2023,"region":"Indonesia","genre":"Pop","subgenre":"Galau","lang":"id"},
			{"title":"Satu Bulan","artist":"Bernadya","year":2023,"region":"Indonesia","genre":"Pop","subgenre":"Galau","lang":"ID-id"}
		]` +
		"\n```"

	got, err := ParseCandidates(raw, []string{"komang"}, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 candidates after exclude+dedup, got %d: %+v", len(got), got)
	}
	if got[0].Title != "Sial" || got[1].Title != "Satu Bulan" {
		t.Fatalf("unexpected candidates: %+v", got)
	}
	if got[1].Lang != "id" {
		t.Fatalf("expected normalized lang 'id', got %q", got[1].Lang)
	}

	// With maxPerArtist=2, both Mahalini tracks should be kept
	got2, err := ParseCandidates(raw, []string{"komang"}, 2)
	if err != nil {
		t.Fatalf("unexpected error with maxPerArtist=2: %v", err)
	}
	if len(got2) != 3 {
		t.Fatalf("expected 3 candidates with maxPerArtist=2, got %d", len(got2))
	}
}

func TestResolveChatEndpoint(t *testing.T) {
	cases := map[string]string{
		"https://api.deepseek.com/v1":                  "https://api.deepseek.com/v1/chat/completions",
		"https://api.deepseek.com/v1/":                 "https://api.deepseek.com/v1/chat/completions",
		"https://api.deepseek.com/v1/chat/completions": "https://api.deepseek.com/v1/chat/completions",
	}
	for in, want := range cases {
		if got := ResolveChatEndpoint(in); got != want {
			t.Errorf("ResolveChatEndpoint(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseCandidatesWithThinkAndObjectWrapper(t *testing.T) {
	raw := "<think>Saya akan memilih lagu pop Indonesia terbaru [draft]</think>\n" +
		`{"songs":[{"title":"Gala Bunga Matahari","artist":"Sal Priadi","year":2024,"region":"Indonesia","genre":"Pop","subgenre":"Indie Pop","lang":"id"}]}`
	got, err := ParseCandidates(raw, nil, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].Title != "Gala Bunga Matahari" {
		t.Fatalf("unexpected candidates: %+v", got)
	}
}

func TestParseQueryListAndCuratedIndices(t *testing.T) {
	qs, err := ParseQueryList("```json\n[\"hipdut\", \"hip hop dangdut\", \"hipdut\"]\n```")
	if err != nil {
		t.Fatalf("ParseQueryList error: %v", err)
	}
	if len(qs) != 2 || qs[0] != "hipdut" {
		t.Fatalf("unexpected queries: %v", qs)
	}

	idx, err := ParseCuratedIndices("Pilihan: [2, 0, 99, 2, -1, 1]", 5)
	if err != nil {
		t.Fatalf("ParseCuratedIndices error: %v", err)
	}
	if len(idx) != 3 || idx[0] != 2 || idx[1] != 0 || idx[2] != 1 {
		t.Fatalf("unexpected indices: %v", idx)
	}
}
