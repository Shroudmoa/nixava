package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestFit(t *testing.T) {
	if got := fit("abc", 5); got != "abc  " {
		t.Fatalf("fit pad: %q", got)
	}
	if got := fit("abcdef", 4); ansi.StringWidth(got) != 4 {
		t.Fatalf("fit truncate width: %q (%d)", got, ansi.StringWidth(got))
	}
	if got := fit("x", 0); got != "" {
		t.Fatalf("fit zero: %q", got)
	}
}

func TestWrapText(t *testing.T) {
	got := wrapText("one two three", 7)
	want := []string{"one two", "three"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("wrap: %#v", got)
	}
	// explicit newlines are preserved as separate lines
	got = wrapText("a\nb", 10)
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("wrap newline: %#v", got)
	}
}

func TestStripHTML(t *testing.T) {
	got := stripHTML("<rendered-html><p>Hello &amp; <b>bye</b></p></rendered-html>")
	if got != "Hello & bye" {
		t.Fatalf("strip: %q", got)
	}
}

func TestCleanWikiSnippet(t *testing.T) {
	got := cleanWikiSnippet(`<span class="searchmatch">Nginx</span> [[NixOS|the distro]] {{file|/etc/x}} here`)
	if strings.Contains(got, "{{") || strings.Contains(got, "[[") {
		t.Fatalf("markup left: %q", got)
	}
	if !strings.Contains(got, "the distro") {
		t.Fatalf("link text lost: %q", got)
	}

	// Real-world snippet shape: external link + wikipedia interwiki stub.
	raw := `<span class="searchmatch">Nginx</span> <a href="https://nginx.org/">https://nginx.org/</a> {{PAGENAME}}] ([[wikipedia:en:{{PAGENAME}}]]) is a lightweight web server`
	got = cleanWikiSnippet(raw)
	for _, bad := range []string{"http", "{{", "[[", "( )", "()", "wikipedia:"} {
		if strings.Contains(got, bad) {
			t.Fatalf("residue %q in %q", bad, got)
		}
	}
	if !strings.Contains(got, "is a lightweight web server") {
		t.Fatalf("text lost: %q", got)
	}

	// Bare external link with no label disappears entirely.
	got = cleanWikiSnippet(`[https://example.test/x] trailing text`)
	if got != "trailing text" {
		t.Fatalf("bare link: %q", got)
	}
}

func TestCleanWikiSnippetCodeAndEllipsis(t *testing.T) {
	got := cleanWikiSnippet(`...-flake-utils not recommended; use &lt;code&gt;system&lt;/code&gt; instead`)
	if got != "flake-utils not recommended; use system instead" {
		t.Fatalf("got %q", got)
	}
	got = cleanWikiSnippet(`…dangling marker`)
	if got != "dangling marker" {
		t.Fatalf("ellipsis: %q", got)
	}
}
