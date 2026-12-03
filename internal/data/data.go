// Package data owns feed caching and the single explicit refresh path.
package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/petealeon/tdaily/internal/podcast"
	"github.com/petealeon/tdaily/internal/store"
	"github.com/petealeon/tdaily/internal/usccb"
)

// TTL is the only cache lifetime. The UI never refreshes on a timer; a stale
// cache is served first and refreshed only when the user presses r.
const TTL = 30 * time.Minute

const (
	readingsCache = "readings.json"
	podcastCache  = "podcast.json"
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
			errs = append(errs, err)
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
			errs = append(errs, err)
		} else {
			episodes = fetched
			if err := store.Save(podcastCache, fetched); err != nil {
				errs = append(errs, fmt.Errorf("cache podcast: %w", err))
			}
		}
	}

	if readings == nil && episodes == nil {
		return nil, nil, errors.Join(readingsErr, podcastErr, errors.Join(errs...))
	}
	return readings, episodes, errors.Join(errs...)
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
		errs = append(errs, err)
	} else if err := store.Save(readingsCache, readings); err != nil {
		errs = append(errs, fmt.Errorf("cache readings: %w", err))
	}

	episodes, err := podcast.Fetch(context.Background())
	if err != nil {
		errs = append(errs, err)
	} else if err := store.Save(podcastCache, episodes); err != nil {
		errs = append(errs, fmt.Errorf("cache podcast: %w", err))
	}

	return readings, episodes, errors.Join(errs...)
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
