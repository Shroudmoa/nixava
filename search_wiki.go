package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const wikiAPI = "https://wiki.nixos.org/w/api.php"

var wikiClient = &http.Client{Timeout: 15 * time.Second}

type wikiResponse struct {
	Query struct {
		Search []struct {
			Title     string `json:"title"`
			Snippet   string `json:"snippet"`
			PageID    int    `json:"pageid"`
			Size      int    `json:"size"`
			WordCount int    `json:"wordcount"`
		} `json:"search"`
		SearchInfo struct {
			TotalHits int `json:"totalhits"`
		} `json:"searchinfo"`
	} `json:"query"`
	Error *struct {
		Info string `json:"info"`
	} `json:"error"`
}

func searchWiki(query string, from, size int) ([]Item, int, time.Duration, error) {
	start := time.Now()
	if query == "" {
		return nil, 0, 0, nil
	}

	v := url.Values{}
	v.Set("action", "query")
	v.Set("list", "search")
	v.Set("srsearch", query)
	v.Set("srlimit", fmt.Sprint(size))
	v.Set("sroffset", fmt.Sprint(from))
	v.Set("srprop", "snippet|wordcount")
	v.Set("format", "json")

	req, err := http.NewRequest("GET", wikiAPI+"?"+v.Encode(), nil)
	if err != nil {
		return nil, 0, 0, err
	}
	req.Header.Set("User-Agent", "nixava/0.2 (https://github.com/Shroudmoa/nixava)")

	resp, err := wikiClient.Do(req)
	if err != nil {
		return nil, 0, time.Since(start), err
	}
	defer resp.Body.Close()

	var out wikiResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, 0, time.Since(start), err
	}
	if out.Error != nil && out.Error.Info != "" {
		return nil, 0, time.Since(start), fmt.Errorf("wiki: %s", out.Error.Info)
	}

	items := make([]Item, 0, len(out.Query.Search))
	for _, r := range out.Query.Search {
		u := "https://wiki.nixos.org/wiki/" + urlPath(r.Title)
		it := Item{
			Title:    r.Title,
			Desc:     nvl(cleanWikiSnippet(r.Snippet), "-"),
			Source:   u,
			Homepage: u,
			Extra:    []KV{{"words", fmt.Sprint(r.WordCount)}},
			Commands: []Command{{"url", u}},
		}
		it.prepare()
		items = append(items, it)
	}
	return items, out.Query.SearchInfo.TotalHits, time.Since(start), nil
}

var (
	wikiTemplateRe = regexp.MustCompile(`\{\{[^{}]*\}\}`)
	wikiLinkRe     = regexp.MustCompile(`\[\[(?:[^\]|]*\|)?([^\]]*)\]\]`)
	wikiInterwiki  = regexp.MustCompile(`\[\[[a-zA-Z][a-zA-Z-]*:[^\]]*\]\]`)
	wikiExternalRe = regexp.MustCompile(`\[https?://[^\]\s]*(?:\s+[^\]]*)?\]`)
	wikiBareURLRe  = regexp.MustCompile(`\bhttps?://[^\s\]|]+`)
	wikiOrphanRe   = regexp.MustCompile(`[\[\]]`)
	wikiEmptyRe    = regexp.MustCompile(`\(\s*\)`)
)

// cleanWikiSnippet removes the HTML and the leftover MediaWiki markup the
// search API leaves in snippets.
func cleanWikiSnippet(s string) string {
	s = strings.ReplaceAll(s, "\n...", " … ")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = htmlUnescape.Replace(s)
	// Unescaping can reveal markup that was written as text in the page
	// source (e.g. &lt;code&gt;), so strip tags a second time.
	s = htmlTagRe.ReplaceAllString(s, "")
	// Templates can nest one level; peel them off until stable.
	for i := 0; i < 3; i++ {
		s = wikiTemplateRe.ReplaceAllString(s, "")
	}
	s = wikiInterwiki.ReplaceAllString(s, "")
	s = wikiLinkRe.ReplaceAllString(s, "$1")
	s = wikiExternalRe.ReplaceAllStringFunc(s, func(m string) string {
		inner := strings.TrimSuffix(strings.TrimPrefix(m, "["), "]")
		if _, label, found := strings.Cut(inner, " "); found {
			return " " + strings.TrimSpace(label)
		}
		return ""
	})
	s = wikiEmptyRe.ReplaceAllString(s, "")
	s = wikiBareURLRe.ReplaceAllString(s, "")
	s = wikiOrphanRe.ReplaceAllString(s, "")
	s = strings.Join(strings.Fields(s), " ")
	// Search snippets often start mid-sentence with an ellipsis marker.
	s = strings.TrimPrefix(s, "...")
	s = strings.TrimPrefix(s, "…")
	s = strings.TrimSpace(s)
	return strings.Trim(s, " ,;:-:")
}

func urlPath(s string) string {
	return (&url.URL{Path: s}).EscapedPath()
}
