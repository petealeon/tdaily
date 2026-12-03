package data

import (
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
