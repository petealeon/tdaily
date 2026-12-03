// Package usccb fetches and parses the official USCCB Daily Readings RSS feed.
//
// The feed carries the full NAB-RE text for a rolling window of roughly the
// last eight to ten days, including today. Only those dates exist in this
// package: there is deliberately no future-date fetch and no embedded text.
package usccb

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// RSSURL is the official USCCB Daily Readings feed.
const RSSURL = "https://bible.usccb.org/readings.rss"

const maxFeedBytes = 2 << 20 // the live feed is about 55 KB

// Run is one styled slice of a line. The feed marks emphasis with <em>.
type Run struct {
	Text   string `json:"text"`
	Italic bool   `json:"italic"`
}

// Line is one line of a reading. Par groups lines into paragraphs.
type Line struct {
	Text   string `json:"text"`
	Italic bool   `json:"italic"`
	Par    int    `json:"par"`
	Runs   []Run  `json:"runs,omitempty"`
}

// Section is one reading within the day (Reading 1, Psalm, Gospel, ...).
type Section struct {
	Label    string `json:"label"`
	Citation string `json:"citation"`
	Lines    []Line `json:"lines"`
}

// Day is one date's readings.
type Day struct {
	Key       string    `json:"key"`
	Title     string    `json:"title"`
	Memorials []string  `json:"memorials,omitempty"`
	Sections  []Section `json:"sections"`
}

// Feed is the parsed RSS feed.
type Feed struct {
	Days      map[string]*Day `json:"days"`
	Order     []string        `json:"order"`
	FetchedAt time.Time       `json:"fetchedAt"`
}

// Tab groups sections for the reading-tab strip.
type Tab struct {
	Key      string
	Label    string
	Sections []Section
}

var (
	memorialRe  = regexp.MustCompile(`(?is)<ul class="nested">(.*?)</ul>`)
	anchorRe    = regexp.MustCompile(`(?is)<a[^>]*>(.*?)</a>`)
	h4OpenRe    = regexp.MustCompile(`(?i)<h4[^>]*>`)
	paraRe      = regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)
	brRe        = regexp.MustCompile(`(?i)<br\s*/?>`)
	tagRe       = regexp.MustCompile(`(?s)<[^>]*>`)
	emRe        = regexp.MustCompile(`(?i)<em\b[^>]*>|</em>`)
	readingsRe  = regexp.MustCompile(`(?i)^Readings for the `)
	titleDateRe = regexp.MustCompile(`^[A-Za-z]+ \d{1,2}, \d{4}\s*[-–—]\s*`)
	cfmRe       = regexp.MustCompile(`(\d{2})(\d{2})(\d{2})\.cfm`)
)

// Fetch downloads and parses the readings feed.
func Fetch(ctx context.Context) (*Feed, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, RSSURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "tdaily")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("readings feed: HTTP %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxFeedBytes {
		return nil, errors.New("readings feed is unexpectedly large")
	}
	return Parse(body)
}

type rssDoc struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Description string `xml:"description"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
}

// Parse turns a readings RSS document into a Feed. It is exported so the CLI
// and tests can parse a saved document without touching the network.
func Parse(data []byte) (*Feed, error) {
	var doc rssDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("readings feed: %w", err)
	}
	feed := &Feed{Days: make(map[string]*Day), FetchedAt: time.Now()}
	for _, item := range doc.Channel.Items {
		key := dateKey(item.Link)
		if key == "" {
			key = dateKey(item.GUID)
		}
		if key == "" {
			key = dateKeyFromPubDate(item.PubDate)
		}
		if key == "" {
			continue
		}
		if _, exists := feed.Days[key]; exists {
			continue
		}
		sections, memorials := parseDescription(item.Description)
		if len(sections) == 0 {
			continue
		}
		title := textOf(item.Title)
		title = titleDateRe.ReplaceAllString(title, "")
		feed.Days[key] = &Day{
			Key:       key,
			Title:     title,
			Memorials: memorials,
			Sections:  sections,
		}
	}
	for key := range feed.Days {
		feed.Order = append(feed.Order, key)
	}
	sort.Strings(feed.Order)
	return feed, nil
}

func dateKey(s string) string {
	m := cfmRe.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	return normalizeKey("20" + m[3] + "-" + m[1] + "-" + m[2])
}

func dateKeyFromPubDate(s string) string {
	s = strings.TrimSpace(s)
	layouts := []string{
		time.RFC1123Z,
		time.RFC1123,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"02 Jan 2006 15:04:05 -0700",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

func normalizeKey(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}

func parseDescription(desc string) ([]Section, []string) {
	var memorials []string
	rest := desc
	if m := memorialRe.FindStringSubmatch(rest); m != nil {
		for _, a := range anchorRe.FindAllStringSubmatch(m[1], -1) {
			name := readingsRe.ReplaceAllString(textOf(a[1]), "")
			if name != "" {
				memorials = append(memorials, name)
			}
		}
		rest = strings.Replace(rest, m[0], "", 1)
	}
	// Everything after the separator is the copyright block.
	if cut := strings.Index(rest, "- - -"); cut >= 0 {
		rest = rest[:cut]
	}

	var sections []Section
	parts := h4OpenRe.Split(rest, -1)
	for _, part := range parts[1:] {
		closeAt := strings.Index(strings.ToLower(part), "</h4>")
		if closeAt < 0 {
			continue
		}
		header := part[:closeAt]
		body := part[closeAt+5:]

		citation := ""
		label := textOf(header)
		if a := anchorRe.FindStringSubmatch(header); a != nil {
			citation = textOf(a[1])
			label = textOf(anchorRe.ReplaceAllString(header, ""))
		}
		if label == "" {
			continue
		}

		var lines []Line
		for pi, para := range paraRe.FindAllStringSubmatch(body, -1) {
			for _, raw := range brRe.Split(para[1], -1) {
				runs := lineRunsOf(raw)
				if len(runs) == 0 {
					continue
				}
				text := joinRuns(runs)
				if text == "" {
					continue
				}
				if n := len(lines); n > 0 && lines[n-1].Text == text {
					continue // collapse consecutive psalm/alleluia refrains
				}
				italic := false
				for _, r := range runs {
					if r.Italic {
						italic = true
						break
					}
				}
				lines = append(lines, Line{Text: text, Italic: italic, Par: pi, Runs: runs})
			}
		}
		if len(lines) == 0 {
			continue
		}
		sections = append(sections, Section{Label: label, Citation: citation, Lines: lines})
	}
	return sections, memorials
}

func lineRunsOf(s string) []Run {
	var runs []Run
	italic := false
	last := 0
	add := func(part string, ital bool) {
		t := textOf(part)
		if t == "" {
			return
		}
		runs = append(runs, Run{Text: t, Italic: ital})
	}
	for _, loc := range emRe.FindAllStringIndex(s, -1) {
		if loc[0] > last {
			add(s[last:loc[0]], italic)
		}
		if strings.HasPrefix(strings.ToLower(s[loc[0]:loc[1]]), "</") {
			italic = false
		} else {
			italic = true
		}
		last = loc[1]
	}
	if last < len(s) {
		add(s[last:], italic)
	}
	return runs
}

func joinRuns(runs []Run) string {
	parts := make([]string, 0, len(runs))
	for _, r := range runs {
		parts = append(parts, r.Text)
	}
	return strings.Join(parts, " ")
}

// textOf is the single chokepoint for feed-derived strings. Tags are stripped
// both before and after entity decoding, so a decoded &lt;img&gt; can never
// reach the renderer as markup.
func textOf(s string) string {
	s = tagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = tagRe.ReplaceAllString(s, "")
	return collapseSpace(s)
}

func collapseSpace(s string) string {
	return strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
}

// Tabs groups the day's sections for display. Reading II becomes its own tab
// when present; the Alleluia/acclamation is folded ahead of the Gospel.
func (d *Day) Tabs() []Tab {
	var reading, psalm, reading2, gospel []Section
	for _, s := range d.Sections {
		l := strings.ToLower(s.Label)
		switch {
		case strings.Contains(l, "reading") && (strings.Contains(l, "2") || strings.Contains(l, "ii")):
			reading2 = append(reading2, s)
		case strings.Contains(l, "responsorial") || strings.Contains(l, "psalm"):
			psalm = append(psalm, s)
		case strings.Contains(l, "alleluia") || strings.Contains(l, "acclamation") || strings.Contains(l, "gospel"):
			gospel = append(gospel, s)
		default:
			reading = append(reading, s)
		}
	}

	var tabs []Tab
	if len(reading) > 0 {
		label := "READING"
		if len(reading2) > 0 {
			label = "READING I"
		}
		tabs = append(tabs, Tab{Key: "reading", Label: label, Sections: reading})
	}
	if len(psalm) > 0 {
		tabs = append(tabs, Tab{Key: "psalm", Label: "PSALM", Sections: psalm})
	}
	if len(reading2) > 0 {
		tabs = append(tabs, Tab{Key: "reading2", Label: "READING II", Sections: reading2})
	}
	if len(gospel) > 0 {
		tabs = append(tabs, Tab{Key: "gospel", Label: "GOSPEL", Sections: gospel})
	}
	return tabs
}

// Plain renders one tab as plain text, used by the copy action.
func (t Tab) Plain() string {
	var b strings.Builder
	for i, s := range t.Sections {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(strings.ToUpper(s.Label))
		if s.Citation != "" {
			b.WriteString(" — ")
			b.WriteString(s.Citation)
		}
		b.WriteString("\n\n")
		for _, line := range s.Lines {
			b.WriteString(line.Text)
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// Plain renders the whole day as plain text, in the feed's canonical order.
func (d *Day) Plain() string {
	var b strings.Builder
	if d.Title != "" {
		b.WriteString(d.Title)
		b.WriteString("\n")
	}
	b.WriteString(d.Key)
	b.WriteString("\n")
	for _, s := range d.Sections {
		b.WriteString("\n")
		b.WriteString(strings.ToUpper(s.Label))
		if s.Citation != "" {
			b.WriteString(" — ")
			b.WriteString(s.Citation)
		}
		b.WriteString("\n\n")
		for _, line := range s.Lines {
			b.WriteString(line.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}
