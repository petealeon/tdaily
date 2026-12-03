package podcast

import "testing"

func feed(items string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` +
		`<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0">` +
		`<channel><title>USCCB Podcast</title>` + items + `</channel></rss>`
}

func item(title, url, duration string) string {
	return `<item><title>` + title + `</title>` +
		`<enclosure url="` + url + `" type="audio/mpeg"/>` +
		`<itunes:duration>` + duration + `</itunes:duration></item>`
}

func TestParsePrefersExactOverVariants(t *testing.T) {
	data := feed(
		item("Daily Mass Reading Podcast for December 4, 2026", "https://example.com/exact.mp3", "05:43") +
			item("Daily Mass Reading Podcast for December 4, 2026 – DAY", "https://example.com/day.mp3", "6:00") +
			item("Daily Mass Reading Podcast for December 5, 2026 – VIGIL", "https://example.com/vigil.mp3", "1:02:03"),
	)
	f, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	dec4 := f.ByDate["2026-12-04"]
	if dec4 == nil {
		t.Fatal("December 4 missing")
	}
	if dec4.URL != "https://example.com/exact.mp3" {
		t.Errorf("December 4 chose %q, want the exact episode", dec4.URL)
	}
	if dec4.Duration != 343 {
		t.Errorf("duration = %d, want 343", dec4.Duration)
	}
	dec5 := f.ByDate["2026-12-05"]
	if dec5 == nil || dec5.URL != "https://example.com/vigil.mp3" {
		t.Fatalf("December 5 should fall back to the VIGIL variant, got %+v", dec5)
	}
	if dec5.Duration != 3723 {
		t.Errorf("duration = %d, want 3723", dec5.Duration)
	}
}

func TestParseSkipsInvalidURL(t *testing.T) {
	data := feed(item("Daily Mass Reading Podcast for December 6, 2026", "javascript:alert(1)", "1:00"))
	f, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.ByDate["2026-12-06"]; ok {
		t.Error("invalid enclosure URL should be ignored")
	}
}

func TestParseDuration(t *testing.T) {
	cases := map[string]int{"": 0, "343": 343, "05:43": 343, "1:02:03": 3723, "junk": 0}
	for in, want := range cases {
		if got := parseDuration(in); got != want {
			t.Errorf("parseDuration(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	cases := map[int]string{0: "0:00", 59: "0:59", 343: "5:43", 3723: "1:02:03"}
	for in, want := range cases {
		if got := FormatDuration(in); got != want {
			t.Errorf("FormatDuration(%d) = %q, want %q", in, got, want)
		}
	}
}
