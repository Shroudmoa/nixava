package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const indexTTL = 7 * 24 * time.Hour

var indexClient = &http.Client{Timeout: 90 * time.Second}

type indexCacheFile struct {
	SavedAt time.Time `json:"saved_at"`
	Items   []Item    `json:"items"`
}

func nixavaCacheDir() string {
	if d := os.Getenv("NIXAVA_CACHE_DIR"); d != "" {
		return d
	}
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			base = os.TempDir()
		} else {
			base = filepath.Join(home, ".cache")
		}
	}
	return filepath.Join(base, "nixava")
}

func indexCachePath(cat Category) string {
	name := "index"
	switch cat {
	case CatHomeManager:
		name = "home-manager"
	case CatDarwin:
		name = "darwin"
	}
	return filepath.Join(nixavaCacheDir(), name+".json")
}

func readIndexCache(cat Category) ([]Item, time.Time, bool) {
	data, err := os.ReadFile(indexCachePath(cat))
	if err != nil {
		return nil, time.Time{}, false
	}
	var f indexCacheFile
	if err := json.Unmarshal(data, &f); err != nil || len(f.Items) == 0 {
		return nil, time.Time{}, false
	}
	return f.Items, f.SavedAt, true
}

func writeIndexCache(cat Category, items []Item) {
	f := indexCacheFile{SavedAt: time.Now(), Items: items}
	data, err := json.Marshal(f)
	if err != nil {
		return
	}
	dir := nixavaCacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".index-*.json")
	if err != nil {
		return
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return
	}
	tmp.Close()
	_ = os.Rename(name, indexCachePath(cat))
}

// loadIndex returns a cached index when it is fresh (or as a stale
// fallback on network failure), otherwise it downloads and parses it.
func loadIndex(cat Category) ([]Item, error) {
	cached, saved, ok := readIndexCache(cat)
	if ok && time.Since(saved) < indexTTL {
		return cached, nil
	}

	items, err := fetchIndex(cat)
	if err != nil {
		if ok {
			return cached, nil
		}
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Title < items[j].Title })
	writeIndexCache(cat, items)
	return items, nil
}

func fetchIndex(cat Category) ([]Item, error) {
	var url string
	switch cat {
	case CatHomeManager:
		url = hmDocBase
	case CatDarwin:
		url = darwinDocBase
	default:
		return nil, fmt.Errorf("no remote index for this category")
	}

	body, err := httpGet(url)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	if cat == CatHomeManager {
		return parseHomeManager(body)
	}
	return parseDarwin(body)
}

func httpGet(url string) (io.ReadCloser, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "nixava/0.2 (https://github.com/Shroudmoa/nixava)")
	resp, err := indexClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp.Body, nil
}
