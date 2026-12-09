package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func testModel(w, h int) model {
	m := newModel("unstable", "nginx")
	m.width = w
	m.height = h
	m.input.Width = clamp(w/2-8, 10, 60)

	items := []Item{
		{
			Title:    "services.nginx.enable",
			Desc:     "Whether to enable Nginx Web Server, a very long description that should wrap inside the preview pane without overflowing its width.",
			Type:     "boolean",
			Default:  "false",
			Example:  "true",
			Homepage: "https://search.nixos.org/options?channel=unstable&query=services.nginx.enable",
			Extra:    []KV{{Label: "declared in", Value: "nixos/modules/services/web-servers/nginx/default.nix"}},
			Commands: []Command{{Label: "snippet", Value: "services.nginx.enable = false;"}},
		},
		{Title: "nginx", Version: "1.27.0", Desc: "A reverse proxy and web server", License: "BSD-2-Clause"},
		{Title: "nginxQuic", Version: "1.27.0", Desc: "nginx with HTTP/3"},
	}
	for i := 0; i < 40; i++ {
		items = append(items, Item{Title: fmt.Sprintf("filler-%02d", i), Desc: "padding to exercise scrolling"})
	}

	m.category = CatOptions
	rs := m.rs(CatOptions)
	rs.items = items
	rs.total = len(items)
	rs.loaded = true
	rs.expanded = 0
	rs.elapsed = 12 * time.Millisecond

	m.rs(CatHomeManager).loading = true
	m.indexState[CatHomeManager] = idxBuilding

	m.state = stateResults
	m.input.Blur()
	return m
}

func assertExactFrame(t *testing.T, m model, w, h int) {
	t.Helper()
	lines := strings.Split(m.View(), "\n")
	if len(lines) != h {
		t.Fatalf("%dx%d: got %d lines, want %d", w, h, len(lines), h)
	}
	for i, l := range lines {
		if got := ansi.StringWidth(l); got != w {
			t.Fatalf("%dx%d line %d: width %d, want %d: %q", w, h, i, got, w, l)
		}
	}
}

func TestViewLayout(t *testing.T) {
	for _, w := range []int{50, 70, 120} {
		for _, h := range []int{20, 30, 45} {
			m := testModel(w, h)
			m.rs(CatOptions).cursor = 1
			m.ensureVisible()
			assertExactFrame(t, m, w, h)
		}
	}
}

func TestViewSmallTerminal(t *testing.T) {
	// Narrow terminals drop the category rail, and very narrow ones drop
	// the preview as well. Layout must still be exact.
	for _, w := range []int{30, 44, 51, 79} {
		m := testModel(w, 18)
		assertExactFrame(t, m, w, 18)
	}
}

func TestViewNoResults(t *testing.T) {
	m := newModel("unstable", "")
	m.width, m.height = 100, 24
	assertExactFrame(t, m, 100, 24)
	if !strings.Contains(m.View(), "type and press enter") {
		t.Fatalf("missing empty-state hint:\n%s", m.View())
	}
}

func TestViewIndexBuilding(t *testing.T) {
	m := newModel("unstable", "")
	m.width, m.height = 100, 24
	m.category = CatHomeManager
	m.indexState[CatHomeManager] = idxBuilding
	m.rs(CatHomeManager).loading = true
	assertExactFrame(t, m, 100, 24)
	if !strings.Contains(m.View(), "building index") {
		t.Fatalf("missing index build state")
	}
}

func TestViewHelp(t *testing.T) {
	m := testModel(100, 45)
	m = press(m, "?")
	if m.state != stateHelp {
		t.Fatalf("state: %v", m.state)
	}
	assertExactFrame(t, m, 100, 45)
	out := m.View()
	if !strings.Contains(out, "categories") || !strings.Contains(out, "toggle help") {
		t.Fatalf("help missing sections:\n%s", out)
	}
}

func TestViewChannel(t *testing.T) {
	m := testModel(100, 30)
	m.altChannel = "24.11"
	m.state = stateChannel
	assertExactFrame(t, m, 100, 30)
	out := m.View()
	if !strings.Contains(out, "24.11") || !strings.Contains(out, "h/l switch") {
		t.Fatalf("channel mode missing alternate channel:\n%s", out)
	}
}

func TestLayoutWidths(t *testing.T) {
	cases := []struct{ w, rail, list, detail int }{
		{120, 20, 57, 43},
		{100, 18, 46, 36},
		{83, 18, 36, 29},
		{80, 18, 34, 28},
		{70, 14, 56, 0},
		{51, 14, 37, 0},
		{45, 0, 45, 0},
		{40, 0, 40, 0},
		{30, 0, 30, 0},
	}
	for _, c := range cases {
		m := model{width: c.w, height: 30}
		rail, list, detail, _ := m.layout()
		if rail != c.rail || list != c.list || detail != c.detail {
			t.Fatalf("width %d: got (%d,%d,%d), want (%d,%d,%d)", c.w, rail, list, detail, c.rail, c.list, c.detail)
		}
		if c.w >= 46 && rail+list+detail != c.w {
			t.Fatalf("width %d: panes do not fill the frame (%d)", c.w, rail+list+detail)
		}
	}
}
