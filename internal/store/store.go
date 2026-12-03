// Package store persists the two parsed feeds in the user cache directory.
package store

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Dir returns the cache directory, creating it if needed. TDAILY_CACHE_DIR
// overrides the default and is useful for tests.
func Dir() (string, error) {
	if d := os.Getenv("TDAILY_CACHE_DIR"); d != "" {
		return d, os.MkdirAll(d, 0o700)
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "tdaily")
	return d, os.MkdirAll(d, 0o700)
}

// Load decodes a cached JSON file into v.
func Load(name string, v any) error {
	d, err := Dir()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(d, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Save writes v atomically so a crash cannot leave a half-written cache.
func Save(name string, v any) error {
	d, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(d, name+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(d, name))
}
