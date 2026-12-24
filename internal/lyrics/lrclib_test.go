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
[00:14.00] Baris dua masih di verse awal
[00:16.00] Baris tiga lanjut cerita lagu
[00:18.00] Baris empat menuju pre-chorus
[00:20.00] [Chorus]
[00:22.00] Sebab kau terlalu indah dari sekedar kata
[00:24.00] Dunia berhenti sejenak menikmati indahmu
[00:26.00] Dan apabila tak bersamamu
[00:28.00] Ku pastikan ku jalani dunia tak seindah kemarin
[00:30.00] Baris sembilan masih bernyanyi
[00:32.00] Baris sepuluh di bagian tengah
[00:34.00] Baris sebelas menjelang bridge
[00:36.00] Baris dua belas yang penuh makna
[00:38.00] Baris tiga belas pengulangan chorus
[00:40.00] Baris empat belas penutup lagu
`
	ex := ExtractExcerpt(raw)
	lines := strings.Split(ex, "\n")
	if len(lines) != 12 {
		t.Fatalf("expected 12 lines, got %d:\n%s", len(lines), ex)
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
