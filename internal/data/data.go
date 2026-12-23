// Package data owns feed caching and the single explicit refresh path.
package data

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"time"

	"github.com/petealeon/tdaily/internal/podcast"
	"github.com/petealeon/tdaily/internal/store"
	"github.com/petealeon/tdaily/internal/usccb"
)

// ErrOffline marks a feed fetch that failed because the network was
// unreachable. Callers can test for it with errors.Is to show an offline
// message instead of a transport error.
var ErrOffline = errors.New("internet unavailable")

// TTL is the only cache lifetime. The UI never refreshes on a timer; a stale
// cache is served first and refreshed only when the user presses r.
const TTL = 30 * time.Minute

const (
	readingsCache  = "readings.json"
	podcastCache   = "podcast.json"
	dayCachePrefix = "day-"
)

// Load starts from cache without touching the network. It fetches only a feed
// that has never been cached, so an existing offline cache always opens fast.
// Refresh is the explicit path used by the r key.
func Load() (*usccb.Feed, *podcast.Feed, error) {
	readings, readingsErr := loadCached[usccb.Feed](readingsCache)
	episodes, podcastErr := loadCached[podcast.Feed](podcastCache)

	var errs []error
	if readings == nil {
		fetched, err := usccb.Fetch(context.Background())
		if err != nil {
			errs = append(errs, markOffline(err))
		} else {
			readings = fetched
			if err := store.Save(readingsCache, fetched); err != nil {
				errs = append(errs, fmt.Errorf("cache readings: %w", err))
			}
		}
	}
	if episodes == nil {
		fetched, err := podcast.Fetch(context.Background())
		if err != nil {
			errs = append(errs, markOffline(err))
		} else {
			episodes = fetched
			if err := store.Save(podcastCache, fetched); err != nil {
				errs = append(errs, fmt.Errorf("cache podcast: %w", err))
			}
		}
	}

	MergeFuture(readings, episodes)
	if readings == nil && episodes == nil {
		return nil, nil, errors.Join(readingsErr, podcastErr, errors.Join(errs...))
	}
	return readings, episodes, errors.Join(errs...)
}

// MergeFuture adds future dates that have a podcast episode to the readings
// feed. Each added date is a placeholder until its text is loaded, unless a
// cached day for it already exists.
func MergeFuture(readings *usccb.Feed, episodes *podcast.Feed) {
	if readings == nil {
		return
	}
	if readings.Days == nil {
		readings.Days = make(map[string]*usccb.Day)
	}
	maxFuture := ""
	if episodes != nil {
		for key := range episodes.ByDate {
			if !validKey(key) {
				continue
			}
			if key > maxFuture {
				maxFuture = key
			}
		}
	}
	if maxFuture == "" {
		return
	}
	start := time.Now().Format("2006-01-02")
	if len(readings.Order) > 0 {
		last := readings.Order[len(readings.Order)-1]
		if t, err := time.Parse("2006-01-02", last); err == nil {
			if next := t.AddDate(0, 0, 1).Format("2006-01-02"); next > start {
				start = next
			}
		}
	}
	if start > maxFuture {
		return
	}
	order := append([]string(nil), readings.Order...)
	for key := start; key <= maxFuture; {
		if _, ok := readings.Days[key]; !ok {
			day := &usccb.Day{Key: key}
			if cached, err := loadCachedDay(key); err == nil && cached.Ready() {
				cached.Key = key
				day = cached
			}
			readings.Days[key] = day
			if !containsKey(order, key) {
				order = append(order, key)
			}
		}
		t, err := time.Parse("2006-01-02", key)
		if err != nil {
			break
		}
		key = t.AddDate(0, 0, 1).Format("2006-01-02")
	}
	sort.Strings(order)
	readings.Order = order
}

// Stale reports whether either feed is missing or older than TTL. Load serves
// stale cache anyway; the UI uses this only to suggest pressing r.
func Stale(readings *usccb.Feed, episodes *podcast.Feed) bool {
	return readings == nil || episodes == nil ||
		!fresh(readings.FetchedAt) || !fresh(episodes.FetchedAt)
}

// Refresh fetches both feeds and writes each cache independently so a failure
// in one feed never discards the other.
func Refresh() (*usccb.Feed, *podcast.Feed, error) {
	var errs []error

	readings, err := usccb.Fetch(context.Background())
	if err != nil {
		errs = append(errs, markOffline(err))
	} else if err := store.Save(readingsCache, readings); err != nil {
		errs = append(errs, fmt.Errorf("cache readings: %w", err))
	}

	episodes, err := podcast.Fetch(context.Background())
	if err != nil {
		errs = append(errs, markOffline(err))
	} else if err := store.Save(podcastCache, episodes); err != nil {
		errs = append(errs, fmt.Errorf("cache podcast: %w", err))
	}

	MergeFuture(readings, episodes)
	return readings, episodes, errors.Join(errs...)
}

// LoadDay returns a day from its own cache file, or fetches the USCCB page and
// caches it. It is used for dates outside the rolling RSS feed.
func LoadDay(key string) (*usccb.Day, error) {
	if day, err := loadCachedDay(key); err == nil && day.Ready() {
		return day, nil
	}
	day, err := usccb.FetchDay(context.Background(), key)
	if err != nil {
		return nil, markOffline(err)
	}
	if err := SaveDay(key, day); err != nil {
		return day, fmt.Errorf("cache day: %w", err)
	}
	return day, nil
}

// FetchVariant downloads one Mass variant page and returns its readings.
func FetchVariant(url, key string) (*usccb.Day, error) {
	day, err := usccb.FetchPage(context.Background(), url, key)
	if err != nil {
		return nil, markOffline(err)
	}
	return day, nil
}

// SaveDay writes one day to its own cache file so an RSS refresh never removes it.
func SaveDay(key string, day *usccb.Day) error {
	if !validKey(key) {
		return fmt.Errorf("invalid date %q", key)
	}
	return store.Save(dayCachePrefix+key+".json", day)
}

// EnsureDay makes sure key is present and loaded in the feed, fetching it when
// it is missing. The CLI uses it for dates outside the RSS window.
func EnsureDay(feed *usccb.Feed, key string) error {
	if feed == nil {
		return errors.New("no readings in the feed")
	}
	if day := feed.Days[key]; day != nil && day.Ready() {
		return nil
	}
	day, err := LoadDay(key)
	if err != nil && day == nil {
		return err
	}
	if feed.Days == nil {
		feed.Days = make(map[string]*usccb.Day)
	}
	feed.Days[key] = day
	if !containsKey(feed.Order, key) {
		feed.Order = append(feed.Order, key)
		sort.Strings(feed.Order)
	}
	return err
}

// EnsureVariants fetches any unfetched Mass variant pages for one day and
// caches the updated day. Days without variants are left alone.
func EnsureVariants(feed *usccb.Feed, key string) error {
	if feed == nil {
		return errors.New("no readings in the feed")
	}
	day := feed.Days[key]
	if day == nil || len(day.Variants) == 0 {
		return nil
	}
	var errs []error
	for i, variant := range day.Variants {
		if variant.Fetched && len(variant.Sections) > 0 {
			continue
		}
		fetched, err := FetchVariant(variant.URL, key)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		day.Variants[i].Sections = fetched.Sections
		day.Variants[i].Fetched = true
	}
	if err := SaveDay(key, day); err != nil {
		errs = append(errs, fmt.Errorf("cache day: %w", err))
	}
	return errors.Join(errs...)
}

func loadCachedDay(key string) (*usccb.Day, error) {
	if !validKey(key) {
		return nil, fmt.Errorf("invalid date %q", key)
	}
	day := new(usccb.Day)
	if err := store.Load(dayCachePrefix+key+".json", day); err != nil {
		return nil, err
	}
	if day.Key == "" {
		day.Key = key
	}
	return day, nil
}

func validKey(key string) bool {
	if len(key) != len("2006-01-02") {
		return false
	}
	_, err := time.Parse("2006-01-02", key)
	return err == nil
}

func containsKey(keys []string, key string) bool {
	for _, candidate := range keys {
		if candidate == key {
			return true
		}
	}
	return false
}

func loadCached[T any](name string) (*T, error) {
	v := new(T)
	if err := store.Load(name, v); err != nil {
		return nil, err
	}
	return v, nil
}

func fresh(t time.Time) bool {
	return !t.IsZero() && time.Since(t) <= TTL
}

// markOffline distinguishes an unreachable network from a bad feed or a cache
// write failure, so the UI can explain that cached readings are still in use.
func markOffline(err error) error {
	if err == nil {
		return nil
	}
	// http.Client wraps every transport failure in *url.Error. Look through it
	// so a TLS or proxy error is not reported as a missing internet connection.
	unwrapped := err
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		unwrapped = urlErr.Err
	}
	var netErr net.Error
	if !errors.As(unwrapped, &netErr) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrOffline, err)
}
