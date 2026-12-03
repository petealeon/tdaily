package usccb

import (
	"html"
	"strings"
	"testing"
)

func feedXML(title, link, desc string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` +
		`<rss version="2.0"><channel><title>USCCB Daily Readings</title>` +
		`<item><title>` + html.EscapeString(title) + `</title>` +
		`<link>` + link + `</link>` +
		`<description>` + html.EscapeString(desc) + `</description></item>` +
		`</channel></rss>`
}

func TestParseSyntheticFeed(t *testing.T) {
	desc := `<ul class="nested"><li><a href="#">Readings for the Memorial of Saint Francis Xavier</a></li></ul>` +
		`<h4>Reading 1 <a href="x">Isaiah 26:1-6</a></h4>` +
		`<p>In those days, the LORD said:<br>&ldquo;Come, my people.&rdquo;</p>` +
		`<h4>Responsorial Psalm <a href="x">Psalm 118:1 and 8-9</a></h4>` +
		`<p>R. (1)&nbsp;<em>Blessed is he who comes.</em><br>R. (1)&nbsp;<em>Blessed is he who comes.</em><br>Give thanks to the LORD.</p>` +
		`<h4>Alleluia <a href="x">Isaiah 55:6</a></h4>` +
		`<p>Alleluia, alleluia.<br>Seek the LORD while he may be found.</p>` +
		`<h4>Gospel <a href="x">Matthew 7:21, 24-27</a></h4>` +
		`<p>Jesus said to his disciples:<br>&ldquo;Not everyone who says to me, &lsquo;Lord, Lord,&rsquo;<br>will enter the Kingdom of heaven.&rdquo;</p>`

	feed, err := Parse([]byte(feedXML(
		"Memorial of Saint Francis Xavier, Priest",
		"https://bible.usccb.org/bible/readings/120326.cfm",
		desc,
	)))
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Order) != 1 || feed.Order[0] != "2026-12-03" {
		t.Fatalf("order = %v", feed.Order)
	}
	day := feed.Days["2026-12-03"]
	if day == nil {
		t.Fatal("day missing")
	}
	if day.Title != "Memorial of Saint Francis Xavier, Priest" {
		t.Errorf("title = %q", day.Title)
	}
	if len(day.Memorials) != 1 || day.Memorials[0] != "Memorial of Saint Francis Xavier" {
		t.Errorf("memorials = %v", day.Memorials)
	}
	if len(day.Sections) != 4 {
		t.Fatalf("sections = %d, want 4", len(day.Sections))
	}

	psalm := day.Sections[1]
	if psalm.Label != "Responsorial Psalm" || psalm.Citation != "Psalm 118:1 and 8-9" {
		t.Errorf("psalm header = %q / %q", psalm.Label, psalm.Citation)
	}
	if len(psalm.Lines) != 2 {
		t.Fatalf("psalm lines = %d, want 2 after refrain collapse", len(psalm.Lines))
	}
	if got := psalm.Lines[0].Text; got != "R. (1) Blessed is he who comes." {
		t.Errorf("psalm line = %q", got)
	}
	if !psalm.Lines[0].Italic {
		t.Error("psalm response should preserve <em> italics")
	}

	for _, s := range day.Sections {
		for _, line := range s.Lines {
			if strings.ContainsAny(line.Text, "<>") {
				t.Errorf("markup leaked into text: %q", line.Text)
			}
		}
	}

	tabs := day.Tabs()
	if len(tabs) != 3 {
		t.Fatalf("tabs = %v", tabs)
	}
	if tabs[0].Label != "READING" || tabs[1].Label != "PSALM" || tabs[2].Label != "GOSPEL" {
		t.Errorf("tab labels = %q %q %q", tabs[0].Label, tabs[1].Label, tabs[2].Label)
	}
	if len(tabs[2].Sections) != 2 {
		t.Errorf("gospel tab should hold Alleluia and Gospel, got %d", len(tabs[2].Sections))
	}

	if plain := day.Plain(); !strings.Contains(plain, "Matthew 7:21, 24-27") {
		t.Errorf("plain output missing citation:\n%s", plain)
	}
}

func TestTextStripsDecodedMarkup(t *testing.T) {
	desc := `<h4>Reading 1</h4><p>&lt;img src=x onerror=alert(1)&gt;safe &amp; sound</p>`
	feed, err := Parse([]byte(feedXML("Title", "https://bible.usccb.org/bible/readings/120326.cfm", desc)))
	if err != nil {
		t.Fatal(err)
	}
	day := feed.Days["2026-12-03"]
	if day == nil || len(day.Sections) != 1 || len(day.Sections[0].Lines) != 1 {
		t.Fatalf("unexpected parse: %+v", day)
	}
	got := day.Sections[0].Lines[0].Text
	if strings.Contains(got, "<") || strings.Contains(got, "onerror") {
		t.Errorf("markup survived: %q", got)
	}
	if got != "safe & sound" {
		t.Errorf("text = %q, want %q", got, "safe & sound")
	}
}

func TestTabsReadingII(t *testing.T) {
	day := &Day{Sections: []Section{
		{Label: "Reading 1"},
		{Label: "Responsorial Psalm"},
		{Label: "Reading 2"},
		{Label: "Alleluia"},
		{Label: "Gospel"},
	}}
	tabs := day.Tabs()
	want := []string{"READING I", "PSALM", "READING II", "GOSPEL"}
	if len(tabs) != len(want) {
		t.Fatalf("tabs = %d, want %d", len(tabs), len(want))
	}
	for i, w := range want {
		if tabs[i].Label != w {
			t.Errorf("tab %d = %q, want %q", i, tabs[i].Label, w)
		}
	}
	if len(tabs[3].Sections) != 2 {
		t.Errorf("gospel tab should hold Alleluia and Gospel, got %d", len(tabs[3].Sections))
	}
}

func TestTabPlain(t *testing.T) {
	tab := Tab{Label: "GOSPEL", Sections: []Section{{
		Label:    "Gospel",
		Citation: "Test 3:3",
		Lines:    []Line{{Text: "One two three."}},
	}}}
	got := tab.Plain()
	if !strings.Contains(got, "GOSPEL") || !strings.Contains(got, "Test 3:3") || !strings.Contains(got, "One two three.") {
		t.Errorf("tab plain text = %q", got)
	}
}

func TestDateKey(t *testing.T) {
	cases := map[string]string{
		"https://bible.usccb.org/bible/readings/120326.cfm":     "2026-12-03",
		"https://bible.usccb.org/bible/readings/122526.cfm?x=1": "2026-12-25",
		"https://bible.usccb.org/bible/readings/010127.cfm":     "2027-01-01",
		"https://example.com/nothing":                           "",
	}
	for in, want := range cases {
		if got := dateKey(in); got != want {
			t.Errorf("dateKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDateKeyFromPubDate(t *testing.T) {
	if got := dateKeyFromPubDate("Thu, 03 Dec 2026 05:00:00 -0500"); got != "2026-12-03" {
		t.Errorf("got %q", got)
	}
	if got := dateKeyFromPubDate("garbage"); got != "" {
		t.Errorf("got %q", got)
	}
}
