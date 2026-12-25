package deezer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsNonOriginal(t *testing.T) {
	blocked := []string{
		"Komang (Live Version)",
		"Sial - Karaoke",
		"Pupus (Acoustic)",
		"Dan (Cover)",
		"Garam & Madu (Sped Up)",
	}
	for _, title := range blocked {
		if !IsNonOriginal(title) {
			t.Errorf("expected %q to be flagged non-original", title)
		}
	}

	allowed := []string{
		"Garam & Madu (Sakit Dadaku)",
		"Calon Mantu Idaman (Maman Fvndy Remix)",
		"Kasih Aba Aba",
		"Alive",
	}
	for _, title := range allowed {
		if IsNonOriginal(title) {
			t.Errorf("expected %q to be allowed", title)
		}
	}
}

func TestApplyArtistLimit(t *testing.T) {
	tracks := []Track{
		{Title: "Song A", Artist: "Naykilla"},
		{Title: "Song B", Artist: "naykilla"},
		{Title: "Song C", Artist: "Naykilla"},
		{Title: "Song D", Artist: "TENXI"},
	}

	got1 := ApplyArtistLimit(tracks, 1)
	if len(got1) != 2 {
		t.Fatalf("limit=1: got %d tracks, want 2", len(got1))
	}

	got2 := ApplyArtistLimit(tracks, 2)
	if len(got2) != 3 {
		t.Fatalf("limit=2: got %d tracks, want 3", len(got2))
	}

	gotAll := ApplyArtistLimit(tracks, 0)
	if len(gotAll) != 4 {
		t.Fatalf("limit=0 (unlimited): got %d tracks, want 4", len(gotAll))
	}
}

func TestBuildQueriesNormalization(t *testing.T) {
	q := BuildQueries("Indonesia", "R&B/Hip-Hop", "Semua", "Semua Era", "hiphop indonesia")
	if len(q) == 0 || !strings.Contains(strings.ToLower(q[0]), "hip hop indonesia") {
		t.Fatalf("expected normalized 'hip hop indonesia', got %v", q)
	}

	q2 := BuildQueries("Indonesia", "Dangdut/Koplo", "Hipdut", "3 Tahun Terakhir", "")
	if len(q2) == 0 || !strings.Contains(strings.ToLower(q2[0]), "hipdut") {
		t.Fatalf("expected subgenre hipdut in query, got %v", q2)
	}
}

func TestFetchCandidatesMockServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/playlist":
			_, _ = w.Write([]byte(`{"data":[{"id":101,"title":"Hipdut","nb_tracks":10}]}`))
		case "/playlist/101/tracks":
			_, _ = w.Write([]byte(`{"data":[
				{"title":"Garam & Madu","artist":{"name":"TENXI"}},
				{"title":"Kasih Aba Aba","artist":{"name":"Naykilla"}},
				{"title":"Kasih Aba Aba (Live)","artist":{"name":"Naykilla"}},
				{"title":"Sudah Dimainkan","artist":{"name":"Akbar Chalay"}}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	got, err := c.FetchCandidates(context.Background(), []string{"hipdut"}, FetchOptions{
		ExcludeTitles:    []string{"sudah dimainkan"},
		AvoidNonOriginal: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 filtered tracks, got %d: %+v", len(got), got)
	}
}
