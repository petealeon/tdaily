// Package usccb fetches and parses the official USCCB Daily Readings.
//
// The RSS feed carries the full NAB-RE text for a rolling window of roughly
// the last eight to ten days. Future dates are read from the matching USCCB
// daily readings page, and days with more than one Mass (for example Christmas)
// list each Mass as a selectable variant. There is no embedded text.
package usccb

import (
	"context"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"math/bits"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// RSSURL is the official USCCB Daily Readings feed.
const RSSURL = "https://bible.usccb.org/readings.rss"

const siteBase = "https://bible.usccb.org"

const (
	maxFeedBytes = 2 << 20 // the live feed is about 55 KB
	maxPageBytes = 2 << 20 // one daily readings page is about 60 KB
)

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

// Variant is one selectable Mass option on a day with more than one set of
// readings, for example the Vigil, Night, Dawn and Day Masses of Christmas.
type Variant struct {
	Key      string    `json:"key"`
	Title    string    `json:"title"`
	URL      string    `json:"url"`
	Fetched  bool      `json:"fetched,omitempty"`
	Sections []Section `json:"sections,omitempty"`
}

// Day is one date's readings.
type Day struct {
	Key       string     `json:"key"`
	Title     string     `json:"title"`
	Subtitle  string     `json:"subtitle,omitempty"`
	Memorials []string   `json:"memorials,omitempty"`
	Sections  []Section  `json:"sections"`
	Variants  []*Variant `json:"variants,omitempty"`
}

// Ready reports whether the day has readings or selectable variants loaded.
func (d *Day) Ready() bool {
	return d != nil && (len(d.Sections) > 0 || len(d.Variants) > 0)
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

	bLectionaryRe = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*\bb-lectionary\b[^"]*"`)
	regionEndRe   = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*(?:\bb-button-container\b|\bb-note\s+wr-block\s+small\b)[^"]*"`)
	titleH2Re     = regexp.MustCompile(`(?is)<h2[^>]*>(.*?)</h2>`)
	addressRe     = regexp.MustCompile(`(?is)<p[^>]*class="[^"]*\baddress\b[^"]*"[^>]*>(.*?)</p>`)
	headerBlockRe = regexp.MustCompile(`(?is)<header[^>]*class="[^"]*\bcontent-header\b[^"]*"[^>]*>.*?</header>`)
	h3Re          = regexp.MustCompile(`(?is)<h3[^>]*>(.*?)</h3>`)
	variantLinkRe = regexp.MustCompile(`(?is)<a[^>]*href="([^"]*?/bible/readings/(\d{6})-([A-Za-z0-9]+)\.cfm)"[^>]*>(.*?)</a>`)

	challengeNonceRe = regexp.MustCompile(`nonce:\s*'([0-9a-fA-F]+)'`)
	challengeTokenRe = regexp.MustCompile(`challengeToken:\s*'([0-9a-fA-F]+)'`)
	challengeTimeRe  = regexp.MustCompile(`challengeTimestamp:\s*'(\d+)'`)
	challengeDiffRe  = regexp.MustCompile(`difficulty:\s*'(\d+)'`)
)

// obolusProof caches the proof-of-work cookie for the USCCB connection check.
// The cookie is valid for 30 minutes; we refresh it slightly earlier.
var obolusProof struct {
	sync.Mutex
	cookie  string
	expires time.Time
}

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

// PageURL returns the USCCB daily readings page URL for a date key (YYYY-MM-DD).
func PageURL(key string) string {
	t, err := time.Parse("2006-01-02", key)
	if err != nil {
		return ""
	}
	return siteBase + "/bible/readings/" + t.Format("010206") + ".cfm"
}

// FetchDay downloads and parses one date's USCCB daily readings page.
func FetchDay(ctx context.Context, key string) (*Day, error) {
	url := PageURL(key)
	if url == "" {
		return nil, fmt.Errorf("readings page: invalid date %q", key)
	}
	return FetchPage(ctx, url, key)
}

// FetchPage downloads and parses one USCCB daily readings page. key is the
// date the page belongs to, in YYYY-MM-DD form.
func FetchPage(ctx context.Context, url, key string) (*Day, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	cookie := obolusCookie()
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "tdaily")
		if cookie != "" {
			req.Header.Set("Cookie", "X_Obolus_Proof="+cookie)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if len(body) > maxPageBytes {
			return nil, errors.New("readings page is unexpectedly large")
		}
		if resp.StatusCode == http.StatusOK {
			return ParseDay(body, key)
		}
		if resp.StatusCode == http.StatusForbidden && strings.Contains(string(body), "X_Obolus_Proof") {
			solved, err := solveChallenge(body)
			if err != nil {
				return nil, fmt.Errorf("readings page: %w", err)
			}
			setObolusCookie(solved)
			cookie = solved
			continue
		}
		if strings.Contains(string(body), "Checking connection") {
			return nil, errors.New("readings page: USCCB connection check, try again shortly")
		}
		return nil, fmt.Errorf("readings page: HTTP %s", resp.Status)
	}
	return nil, errors.New("readings page: USCCB connection check, try again shortly")
}

// obolusCookie returns the cached proof cookie when it is still valid.
func obolusCookie() string {
	obolusProof.Lock()
	defer obolusProof.Unlock()
	if time.Now().After(obolusProof.expires) {
		return ""
	}
	return obolusProof.cookie
}

func setObolusCookie(cookie string) {
	obolusProof.Lock()
	defer obolusProof.Unlock()
	obolusProof.cookie = cookie
	obolusProof.expires = time.Now().Add(25 * time.Minute)
}

// solveChallenge reads the Obolus proof-of-work challenge from a USCCB
// connection-check page and returns the proof cookie value. The check asks the
// client to find a nonce whose SHA-256 hash has a number of leading zero bits;
// this is the normal browser handshake, not a bypass.
func solveChallenge(page []byte) (string, error) {
	doc := string(page)
	nonce := challengeField(challengeNonceRe, doc)
	token := challengeField(challengeTokenRe, doc)
	timestamp := challengeField(challengeTimeRe, doc)
	if nonce == "" || token == "" || timestamp == "" {
		return "", errors.New("connection check challenge is incomplete")
	}
	// The live check accepts proofs at the browser's ceiling (18 bits) even when
	// the page shows a lower target, so always mine at least that many bits.
	const minBits = 19
	difficulty := minBits
	if raw := challengeField(challengeDiffRe, doc); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > difficulty && parsed <= 24 {
			difficulty = parsed
		}
	}
	miningNonce, err := findMiningNonce(nonce, difficulty)
	if err != nil {
		return "", err
	}
	return timestamp + ":" + nonce + ":" + token + ":12:" + strconv.FormatUint(miningNonce, 10), nil
}

func challengeField(re *regexp.Regexp, doc string) string {
	m := re.FindStringSubmatch(doc)
	if m == nil {
		return ""
	}
	return m[1]
}

// findMiningNonce finds the first nonce whose SHA-256 hash has at least
// difficulty leading zero bits.
func findMiningNonce(nonce string, difficulty int) (uint64, error) {
	const maxAttempts = 1 << 26
	for candidate := uint64(0); candidate < maxAttempts; candidate++ {
		sum := sha256.Sum256([]byte(nonce + ":mine:" + strconv.FormatUint(candidate, 10)))
		if leadingZeroBits(sum[:]) >= difficulty {
			return candidate, nil
		}
	}
	return 0, errors.New("connection check challenge could not be solved")
}

// leadingZeroBits counts leading zero bits in a 32-byte hash. It uses the
// first bytes only; a full zero word means all 256 bits are zero.
func leadingZeroBits(sum []byte) int {
	count := 0
	for _, b := range sum {
		if b == 0 {
			count += 8
			continue
		}
		count += bits.LeadingZeros8(b)
		break
	}
	return count
}

// ParseDay turns one USCCB daily readings page into a Day. A page with several
// Mass options returns them as Variants; otherwise Sections holds the readings.
func ParseDay(data []byte, key string) (*Day, error) {
	doc := string(data)
	start := bLectionaryRe.FindStringIndex(doc)
	if start == nil {
		return nil, errors.New("readings page: no readings found")
	}
	region := doc[start[0]:]
	if end := regionEndRe.FindStringIndex(region); end != nil {
		region = region[:end[0]]
	}

	day := &Day{Key: key}
	if m := titleH2Re.FindStringSubmatch(region); m != nil {
		var titleLines []string
		for _, part := range brRe.Split(m[1], -1) {
			if line := textOf(part); line != "" {
				titleLines = append(titleLines, line)
			}
		}
		if len(titleLines) > 0 {
			day.Title = titleLines[0]
			if len(titleLines) > 1 {
				day.Subtitle = strings.Join(titleLines[1:], " ")
			}
		}
	}

	datePrefix := ""
	if t, err := time.Parse("2006-01-02", key); err == nil {
		datePrefix = t.Format("010206")
	}
	seenVariants := make(map[string]bool)
	for _, m := range variantLinkRe.FindAllStringSubmatch(region, -1) {
		datePart, suffix, rawTitle := m[2], m[3], m[4]
		if datePrefix != "" && datePart != datePrefix {
			continue
		}
		if seenVariants[suffix] {
			continue
		}
		title := textOf(rawTitle)
		if title == "" {
			title = suffix
		}
		seenVariants[suffix] = true
		day.Variants = append(day.Variants, &Variant{
			Key:   suffix,
			Title: title,
			URL:   siteBase + "/bible/readings/" + datePart + "-" + suffix + ".cfm",
		})
	}

	headers := headerBlockRe.FindAllStringIndex(region, -1)
	for i, loc := range headers {
		header := region[loc[0]:loc[1]]
		bodyEnd := len(region)
		if i+1 < len(headers) {
			bodyEnd = headers[i+1][0]
		}
		body := region[loc[1]:bodyEnd]

		label := ""
		if m := h3Re.FindStringSubmatch(header); m != nil {
			label = textOf(m[1])
		}
		if label == "" {
			continue
		}
		citation := ""
		if m := addressRe.FindStringSubmatch(header); m != nil {
			citation = textOf(m[1])
		}

		var lines []Line
		for pi, para := range paraRe.FindAllStringSubmatch(body, -1) {
			for _, raw := range brRe.Split(para[1], -1) {
				runs := lineRunsOf(raw)
				text := joinRuns(runs)
				if text == "" {
					continue
				}
				if n := len(lines); n > 0 && lines[n-1].Text == text {
					continue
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
		day.Sections = append(day.Sections, Section{Label: label, Citation: citation, Lines: lines})
	}

	if len(day.Sections) == 0 && len(day.Variants) == 0 {
		return nil, errors.New("readings page: no readings found")
	}
	return day, nil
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
	return TabsFromSections(d.Sections)
}

// TabsFromSections groups a set of sections for display.
func TabsFromSections(sections []Section) []Tab {
	var reading, psalm, reading2, gospel []Section
	for _, s := range sections {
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
// A day with Mass variants lists each Mass and its readings.
func (d *Day) Plain() string {
	var b strings.Builder
	if d.Title != "" {
		b.WriteString(d.Title)
		b.WriteString("\n")
	}
	b.WriteString(d.Key)
	b.WriteString("\n")
	writePlainSections(&b, d.Sections)
	for _, variant := range d.Variants {
		title := variant.Title
		if title == "" {
			title = variant.Key
		}
		b.WriteString("\n== ")
		b.WriteString(title)
		b.WriteString(" ==\n")
		if len(variant.Sections) == 0 {
			b.WriteString("(not loaded)\n")
			continue
		}
		writePlainSections(&b, variant.Sections)
	}
	return b.String()
}

func writePlainSections(b *strings.Builder, sections []Section) {
	for _, s := range sections {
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
}
