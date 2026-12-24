package lyrics

import (
	"strings"
	"testing"
)

func TestExtractExcerptCleansTimestampsAndHeaders(t *testing.T) {
	raw := `
[00:05.00] [Intro]
[00:08.10] Yeah
[00:12.00] Baris satu pembuka lagu ini
[00:16.00] Baris dua masih di verse awal
[00:20.00] [Chorus]
[00:24.00] Sebab kau terlalu indah dari sekedar kata
[00:28.00] Dunia berhenti sejenak menikmati indahmu
[00:32.00] Dan apabila tak bersamamu
[00:36.00] Ku pastikan ku jalani dunia tak seindah kemarin
[00:40.00] Baris penutup lagu yang panjang
`
	ex := ExtractExcerpt(raw)
	lines := strings.Split(ex, "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 lines, got %d:\n%s", len(lines), ex)
	}
	if strings.Contains(ex, "[Chorus]") || strings.Contains(ex, "[00:") {
		t.Fatalf("excerpt should not contain headers or timestamps:\n%s", ex)
	}
}

func TestExtractExcerptRejectsTooShort(t *testing.T) {
	if ex := ExtractExcerpt("Oh\nYeah\n"); ex != "" {
		t.Fatalf("expected empty excerpt for filler-only lyrics, got %q", ex)
	}
}
