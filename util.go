package main

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// fit truncates s to width w (ANSI aware) and pads with spaces so every
// rendered row has exactly the same width.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	if pad := w - ansi.StringWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func nvl(s, fb string) string {
	if s == "" {
		return fb
	}
	return s
}

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

var htmlUnescape = strings.NewReplacer(
	"&amp;", "&",
	"&lt;", "<",
	"&gt;", ">",
	"&quot;", `"`,
	"&#39;", "'",
	"&#x27;", "'",
	"&nbsp;", " ",
)

func stripHTML(s string) string {
	s = strings.TrimPrefix(s, "<rendered-html>")
	s = strings.TrimSuffix(s, "</rendered-html>")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = htmlUnescape.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// wrapText word-wraps each line of s to at most max columns, preserving
// explicit newlines (useful for option example/default code blocks).
func wrapText(s string, max int) []string {
	if max <= 0 {
		return []string{s}
	}
	var out []string
	for _, para := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if strings.TrimSpace(para) == "" {
			out = append(out, "")
			continue
		}
		cur := ""
		for _, wd := range strings.Fields(para) {
			switch {
			case cur == "":
				cur = wd
			case ansi.StringWidth(cur)+1+ansi.StringWidth(wd) <= max:
				cur += " " + wd
			default:
				out = append(out, cur)
				cur = wd
			}
		}
		if cur != "" {
			out = append(out, cur)
		}
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

var versionRe = regexp.MustCompile(`^(\d+\.\d+)`)
