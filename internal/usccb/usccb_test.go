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

func TestDayPlainVariants(t *testing.T) {
	day := &Day{
		Key:   "2026-12-25",
		Title: "Christmas",
		Variants: []*Variant{
			{Key: "Vigil", Title: "Vigil Mass", Fetched: true, Sections: []Section{{
				Label: "Reading 1", Citation: "Isa 62:1-5", Lines: []Line{{Text: "Vigil line."}},
			}}},
			{Key: "Day", Title: "Mass during the Day"},
		},
	}
	got := day.Plain()
	for _, want := range []string{"== Vigil Mass ==", "Vigil line.", "== Mass during the Day ==", "(not loaded)"} {
		if !strings.Contains(got, want) {
			t.Errorf("plain text missing %q:\n%s", want, got)
		}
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

func TestPageURL(t *testing.T) {
	if got := PageURL("2027-01-01"); got != "https://bible.usccb.org/bible/readings/010127.cfm" {
		t.Errorf("PageURL = %q", got)
	}
	if got := PageURL("bad"); got != "" {
		t.Errorf("PageURL(bad) = %q, want empty", got)
	}
}

func TestParseDayVariants(t *testing.T) {
	page := `<html><body>
<div class="wr-block b-lectionary"><div class="innerblock">
<h2>The Nativity of the Lord (Christmas)</h2>
<p>Lectionary: 13, 14, 15, 16</p>
</div></div>
<div class="wr-block b-lectionary"><div class="innerblock">
<p><a href="https://bible.usccb.org/bible/readings/122526-Vigil.cfm">Vigil Mass</a></p>
<p><a href="/bible/readings/122526-Night.cfm">Mass during the Night</a></p>
<p><a href="/bible/readings/122526-Dawn.cfm">Mass at Dawn</a></p>
<p><a href="/bible/readings/122526-Day.cfm">Mass during the Day</a></p>
</div></div>
<div class="b-button-container"><p>footer</p></div>
</body></html>`
	day, err := ParseDay([]byte(page), "2026-12-25")
	if err != nil {
		t.Fatal(err)
	}
	if day.Title != "The Nativity of the Lord (Christmas)" {
		t.Errorf("title = %q", day.Title)
	}
	if len(day.Sections) != 0 {
		t.Errorf("sections = %d, want 0", len(day.Sections))
	}
	if len(day.Variants) != 4 {
		t.Fatalf("variants = %d, want 4", len(day.Variants))
	}
	want := []string{"Vigil Mass", "Mass during the Night", "Mass at Dawn", "Mass during the Day"}
	for i, w := range want {
		if day.Variants[i].Title != w {
			t.Errorf("variant %d title = %q, want %q", i, day.Variants[i].Title, w)
		}
	}
	if day.Variants[0].URL != "https://bible.usccb.org/bible/readings/122526-Vigil.cfm" {
		t.Errorf("variant URL = %q", day.Variants[0].URL)
	}
	if day.Variants[3].Key != "Day" {
		t.Errorf("variant key = %q", day.Variants[3].Key)
	}
}

func TestParseDaySections(t *testing.T) {
	page := `<html><body>
<div class="wr-block b-lectionary"><div class="innerblock">
<h2>The Nativity of the Lord (Christmas)<br>Mass during the Day</h2>
<p>Lectionary: 16</p>
</div></div>
<div class="wr-block b-verse"><div class="innerblock">
<header class="content-header"><h3 class="name">Reading I</h3>
<p class="address"><a href="x">Isaiah 52:7-10</a></p></header>
<p>How beautiful upon the mountains<br>are the feet of him.</p>
<header class="content-header"><h3 class="name">Responsorial Psalm</h3>
<p class="address"><a href="x">Psalm 98:1</a></p></header>
<p>R. <strong>All the ends of the earth.</strong><br>Sing a new song.<br>R. <strong>All the ends of the earth.</strong></p>
<header class="content-header"><h3 class="name">Gospel</h3>
<p class="address"><a href="x">John 1:1-18</a></p></header>
<p>In the beginning was the Word.</p>
<p>OR:<br><br><a href="x">John 1:1-5, 9-14</a></p>
<p>The true light was coming.</p>
</div></div>
<div class="b-button-container"><p>footer</p></div>
</body></html>`
	day, err := ParseDay([]byte(page), "2026-12-25")
	if err != nil {
		t.Fatal(err)
	}
	if day.Title != "The Nativity of the Lord (Christmas)" || day.Subtitle != "Mass during the Day" {
		t.Errorf("title = %q / %q", day.Title, day.Subtitle)
	}
	if len(day.Variants) != 0 {
		t.Errorf("variants = %d, want 0", len(day.Variants))
	}
	if len(day.Sections) != 3 {
		t.Fatalf("sections = %d, want 3", len(day.Sections))
	}
	first := day.Sections[0]
	if first.Label != "Reading I" || first.Citation != "Isaiah 52:7-10" {
		t.Errorf("first header = %q / %q", first.Label, first.Citation)
	}
	if len(first.Lines) != 2 || first.Lines[1].Text != "are the feet of him." {
		t.Errorf("first lines = %+v", first.Lines)
	}
	psalm := day.Sections[1]
	if len(psalm.Lines) != 3 {
		t.Fatalf("psalm lines = %d, want 3", len(psalm.Lines))
	}
	if psalm.Lines[0].Text != "R. All the ends of the earth." || psalm.Lines[2].Text != psalm.Lines[0].Text {
		t.Errorf("psalm lines = %+v", psalm.Lines)
	}
	gospel := day.Sections[2]
	foundCitation := false
	for _, line := range gospel.Lines {
		if line.Text == "John 1:1-5, 9-14" {
			foundCitation = true
		}
	}
	if !foundCitation {
		t.Errorf("Gospel alternate citation missing: %+v", gospel.Lines)
	}
	tabs := usccbTabs(day)
	if len(tabs) != 3 {
		t.Errorf("tabs = %d, want 3", len(tabs))
	}
}

func usccbTabs(day *Day) []Tab {
	return TabsFromSections(day.Sections)
}

func TestParseDayRejectsEmptyPage(t *testing.T) {
	if _, err := ParseDay([]byte("<html><body><p>Checking connection...</p></body></html>"), "2027-01-01"); err == nil {
		t.Error("expected an error for a page with no readings")
	}
	if _, err := ParseDay([]byte(`<div class="wr-block b-lectionary"><h2>Daily Readings</h2></div>`), "2027-01-01"); err == nil {
		t.Error("expected an error for a page without sections or variants")
	}
}
