// Package podcast parses the official USCCB Daily Mass Reading podcast feed.
//
// Audio comes from the SoundCloud mirror, which publishes episodes well ahead
// of the text feed. Episodes are matched to dates by their title.
package podcast

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// RSSURL is the official USCCB Daily Mass Reading podcast feed.
const RSSURL = "https://feeds.soundcloud.com/users/soundcloud:users:838970026/sounds.rss"

const maxFeedBytes = 8 << 20

// Episode is one podcast episode.
type Episode struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	Duration int    `json:"duration"` // seconds; 0 when unknown
}

// Feed maps a date key (YYYY-MM-DD) to its episode.
type Feed struct {
	ByDate    map[string]*Episode `json:"byDate"`
	FetchedAt time.Time           `json:"fetchedAt"`
}

var (
	dateRe    = regexp.MustCompile(`(?i)\bfor\s+([A-Za-z]+\s+\d{1,2},\s*\d{4})`)
	suffixRe  = regexp.MustCompile(`(?i)[-–—]\s*(DAY|VIGIL)\s*$`)
	httpURLRe = regexp.MustCompile(`^https?://[^\s"'\\]+$`)
)

// Fetch downloads and parses the podcast feed.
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
		return nil, fmt.Errorf("podcast feed: HTTP %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxFeedBytes {
		return nil, errors.New("podcast feed is unexpectedly large")
	}
	return Parse(body)
}

type rssDoc struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title     string `xml:"title"`
	Enclosure struct {
		URL string `xml:"url,attr"`
	} `xml:"enclosure"`
	Duration string `xml:"duration"`
}

// Parse turns a podcast RSS document into a Feed.
func Parse(data []byte) (*Feed, error) {
	var doc rssDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("podcast feed: %w", err)
	}
	exact := make(map[string]*Episode)
	suffixed := make(map[string]*Episode)
	for _, item := range doc.Channel.Items {
		title := collapse(html.UnescapeString(item.Title))
		key := dateFromTitle(title)
		if key == "" || !httpURLRe.MatchString(item.Enclosure.URL) {
			continue
		}
		ep := &Episode{
			Title:    title,
			URL:      item.Enclosure.URL,
			Duration: parseDuration(item.Duration),
		}
		if suffixRe.MatchString(title) {
			if _, ok := suffixed[key]; !ok {
				suffixed[key] = ep
			}
		} else if _, ok := exact[key]; !ok {
			exact[key] = ep
		}
	}
	for key, ep := range suffixed {
		if _, ok := exact[key]; !ok {
			exact[key] = ep
		}
	}
	return &Feed{ByDate: exact, FetchedAt: time.Now()}, nil
}

func dateFromTitle(title string) string {
	m := dateRe.FindStringSubmatch(title)
	if m == nil {
		return ""
	}
	date := collapse(m[1])
	for _, layout := range []string{"January 2, 2006", "Jan 2, 2006"} {
		if t, err := time.Parse(layout, date); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

func parseDuration(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	total := 0
	for _, part := range strings.Split(s, ":") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return total
}

func collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// FormatDuration renders seconds as m:ss or h:mm:ss.
func FormatDuration(seconds int) string {
	if seconds < 0 {
		seconds = 0
	}
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
