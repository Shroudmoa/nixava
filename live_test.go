package main

import (
	"os"
	"testing"
)

// These hit the network. Run with: NIXAVA_LIVE_TESTS=1 go test -run Live -v
func live(t *testing.T) {
	t.Helper()
	if os.Getenv("NIXAVA_LIVE_TESTS") == "" {
		t.Skip("set NIXAVA_LIVE_TESTS=1 to run network tests")
	}
}

func TestLivePackages(t *testing.T) {
	live(t)
	items, total, elapsed, err := searchES(CatPackages, "hello", "unstable", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("packages total=%d elapsed=%s n=%d", total, elapsed, len(items))
	if len(items) == 0 {
		t.Fatal("no package hits")
	}
	if items[0].Title != "hello" {
		t.Errorf("expected hello first, got %q", items[0].Title)
	}
	if len(items[0].Commands) == 0 {
		t.Error("package has no install commands")
	}
}

func TestLiveOptions(t *testing.T) {
	live(t)
	items, total, elapsed, err := searchES(CatOptions, "services.nginx.enable", "unstable", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("options total=%d elapsed=%s n=%d", total, elapsed, len(items))
	if len(items) == 0 {
		t.Fatal("no option hits")
	}
	it := items[0]
	if it.Title != "services.nginx.enable" {
		t.Errorf("title: %q", it.Title)
	}
	if it.Type != "boolean" || it.Default != "false" {
		t.Errorf("props: type=%q default=%q", it.Type, it.Default)
	}
	if len(it.Commands) == 0 || it.Commands[0].Value != "services.nginx.enable = false;" {
		t.Errorf("snippet: %+v", it.Commands)
	}
}

func TestLiveWiki(t *testing.T) {
	live(t)
	items, total, elapsed, err := searchWiki("nginx", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("wiki total=%d elapsed=%s n=%d", total, elapsed, len(items))
	if len(items) == 0 {
		t.Fatal("no wiki hits")
	}
	if items[0].Source == "" || items[0].Homepage != items[0].Source {
		t.Errorf("wiki item without url: %+v", items[0])
	}
}

func TestLiveIndexes(t *testing.T) {
	live(t)
	for _, cat := range []Category{CatHomeManager, CatDarwin} {
		items, err := fetchIndex(cat)
		if err != nil {
			t.Fatalf("%s: %v", categories[cat].name, err)
		}
		t.Logf("%s: %d options", categories[cat].name, len(items))
		if len(items) < 500 {
			t.Errorf("%s: suspiciously few options (%d)", categories[cat].name, len(items))
		}
	}
}
