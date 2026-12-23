package data

import (
	"errors"
	"net"
	"net/url"
	"testing"
	"time"

	"github.com/petealeon/tdaily/internal/podcast"
	"github.com/petealeon/tdaily/internal/store"
	"github.com/petealeon/tdaily/internal/usccb"
)

func TestLoadUsesFreshCache(t *testing.T) {
	t.Setenv("TDAILY_CACHE_DIR", t.TempDir())

	readings := &usccb.Feed{
		Days:      map[string]*usccb.Day{"2026-12-03": {Key: "2026-12-03"}},
		Order:     []string{"2026-12-03"},
		FetchedAt: time.Now(),
	}
	episodes := &podcast.Feed{
		ByDate:    map[string]*podcast.Episode{"2026-12-03": {URL: "https://example.com/episode.mp3"}},
		FetchedAt: time.Now(),
	}
	if err := store.Save(readingsCache, readings); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(podcastCache, episodes); err != nil {
		t.Fatal(err)
	}

	gotReadings, gotEpisodes, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(gotReadings.Order) != 1 || gotReadings.Order[0] != "2026-12-03" {
		t.Errorf("readings = %v", gotReadings.Order)
	}
	if gotEpisodes.ByDate["2026-12-03"] == nil {
		t.Error("podcast episode missing from fresh cache")
	}
}

func TestLoadServesStaleCacheWithoutNetwork(t *testing.T) {
	t.Setenv("TDAILY_CACHE_DIR", t.TempDir())

	old := time.Now().Add(-2 * TTL)
	readings := &usccb.Feed{
		Days:      map[string]*usccb.Day{"2026-12-03": {Key: "2026-12-03"}},
		Order:     []string{"2026-12-03"},
		FetchedAt: old,
	}
	episodes := &podcast.Feed{
		ByDate:    map[string]*podcast.Episode{"2026-12-03": {URL: "https://example.com/episode.mp3"}},
		FetchedAt: old,
	}
	if err := store.Save(readingsCache, readings); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(podcastCache, episodes); err != nil {
		t.Fatal(err)
	}

	gotReadings, gotEpisodes, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if gotReadings == nil || gotEpisodes == nil {
		t.Fatal("stale cache should still be served")
	}
	if !Stale(gotReadings, gotEpisodes) {
		t.Error("old cache should be reported stale")
	}
}

func TestFresh(t *testing.T) {
	if !fresh(time.Now()) {
		t.Error("now should be fresh")
	}
	if fresh(time.Time{}) {
		t.Error("zero time should be stale")
	}
	if fresh(time.Now().Add(-2 * TTL)) {
		t.Error("old timestamp should be stale")
	}
}

func TestMergeFutureAddsDatesFromPodcast(t *testing.T) {
	t.Setenv("TDAILY_CACHE_DIR", t.TempDir())

	today := time.Now().Format("2006-01-02")
	tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	twoDays := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	readings := &usccb.Feed{
		Days: map[string]*usccb.Day{
			today: {Key: today, Sections: []usccb.Section{{Label: "Reading 1", Lines: []usccb.Line{{Text: "today"}}}}},
		},
		Order: []string{today},
	}
	cached := &usccb.Day{
		Key:      twoDays,
		Title:    "Cached Day",
		Sections: []usccb.Section{{Label: "Reading 1", Lines: []usccb.Line{{Text: "cached"}}}},
	}
	if err := SaveDay(twoDays, cached); err != nil {
		t.Fatal(err)
	}
	episodes := &podcast.Feed{ByDate: map[string]*podcast.Episode{
		tomorrow: {URL: "https://example.com/a.mp3"},
		twoDays:  {URL: "https://example.com/b.mp3"},
	}}
	MergeFuture(readings, episodes)

	wantOrder := []string{today, tomorrow, twoDays}
	if len(readings.Order) != len(wantOrder) {
		t.Fatalf("order = %v, want %v", readings.Order, wantOrder)
	}
	for i, key := range wantOrder {
		if readings.Order[i] != key {
			t.Errorf("order[%d] = %q, want %q", i, readings.Order[i], key)
		}
	}
	if readings.Days[tomorrow] == nil || readings.Days[tomorrow].Ready() {
		t.Errorf("tomorrow should be a placeholder before fetch: %+v", readings.Days[tomorrow])
	}
	if readings.Days[twoDays] == nil || readings.Days[twoDays].Title != "Cached Day" {
		t.Errorf("cached future day was not loaded: %+v", readings.Days[twoDays])
	}
}

func TestLoadDayUsesCache(t *testing.T) {
	t.Setenv("TDAILY_CACHE_DIR", t.TempDir())

	key := "2027-01-01"
	day := &usccb.Day{
		Key:      key,
		Title:    "Cached Day",
		Sections: []usccb.Section{{Label: "Reading 1", Lines: []usccb.Line{{Text: "alpha"}}}},
	}
	if err := SaveDay(key, day); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDay(key)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Cached Day" || len(got.Sections) != 1 {
		t.Errorf("LoadDay = %+v", got)
	}
}

func TestEnsureDayAddsCachedDayToFeed(t *testing.T) {
	t.Setenv("TDAILY_CACHE_DIR", t.TempDir())

	key := "2027-01-02"
	if err := SaveDay(key, &usccb.Day{
		Key:      key,
		Title:    "Second Day",
		Sections: []usccb.Section{{Label: "Reading 1", Lines: []usccb.Line{{Text: "beta"}}}},
	}); err != nil {
		t.Fatal(err)
	}
	feed := &usccb.Feed{
		Days:  map[string]*usccb.Day{"2026-12-23": {Key: "2026-12-23"}},
		Order: []string{"2026-12-23"},
	}
	if err := EnsureDay(feed, key); err != nil {
		t.Fatal(err)
	}
	if feed.Days[key] == nil || !feed.Days[key].Ready() {
		t.Fatalf("day not added: %+v", feed.Days[key])
	}
	if len(feed.Order) != 2 || feed.Order[1] != key {
		t.Errorf("order = %v", feed.Order)
	}
}

func TestMarkOffline(t *testing.T) {
	transport := &url.Error{
		Op:  "Get",
		URL: "https://example.com",
		Err: &net.DNSError{Err: "no such host", Name: "example.com", IsNotFound: true},
	}
	if err := markOffline(transport); !errors.Is(err, ErrOffline) {
		t.Errorf("transport error was not marked offline: %v", err)
	}
	tlsErr := &url.Error{
		Op:  "Get",
		URL: "https://example.com",
		Err: errors.New("tls: failed to verify certificate"),
	}
	if err := markOffline(tlsErr); errors.Is(err, ErrOffline) {
		t.Errorf("TLS error was marked offline: %v", err)
	}
	if err := markOffline(errors.New("readings feed: HTTP 503")); errors.Is(err, ErrOffline) {
		t.Errorf("HTTP error was marked offline: %v", err)
	}
	if err := markOffline(nil); err != nil {
		t.Errorf("markOffline(nil) = %v", err)
	}
}
