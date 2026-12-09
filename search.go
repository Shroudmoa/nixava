package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The credentials below are the public ones embedded in the search.nixos.org
// frontend. They are not secrets.
const (
	esUser = "aWVSALXpZv"
	esPass = "X8gPHnzL52wFEekuxsfQ9cSh"
)

var (
	esSchema    = "48"
	probeClient = &http.Client{Timeout: 3 * time.Second}
	esClient    = &http.Client{Timeout: 20 * time.Second}
)

type esResponse struct {
	Hits struct {
		Total struct {
			Value int `json:"value"`
		} `json:"total"`
		Hits []struct {
			Source esSource `json:"_source"`
		} `json:"hits"`
	} `json:"hits"`
	Error *json.RawMessage `json:"error,omitempty"`
}

// esSource is the union of the package and option documents that live in
// the same search.nixos.org index.
type esSource struct {
	Type string `json:"type"`

	// package
	Attr        string          `json:"package_attr_name"`
	Version     string          `json:"package_pversion"`
	Description string          `json:"package_description"`
	LongDesc    string          `json:"package_longDescription"`
	Programs    []string        `json:"package_programs"`
	Homepage    json.RawMessage `json:"package_homepage"`
	Licenses    []License       `json:"package_license_set"`
	Pname       string          `json:"package_pname"`

	// option
	OptionName    string `json:"option_name"`
	OptionDesc    string `json:"option_description"`
	OptionType    string `json:"option_type"`
	OptionDefault string `json:"option_default"`
	OptionExample string `json:"option_example"`
	OptionSource  string `json:"option_source"`
	OptionFlake   any    `json:"option_flake"`
}

type License struct {
	Raw      string
	SpdxID   string
	FullName string
}

func (l *License) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		l.Raw = s
		return nil
	}
	var obj struct {
		SpdxID   string `json:"spdxId"`
		FullName string `json:"fullName"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	l.SpdxID = obj.SpdxID
	l.FullName = obj.FullName
	return nil
}

func esKind(cat Category) string {
	if cat == CatOptions {
		return "option"
	}
	return "package"
}

// searchES runs a live search against search.nixos.org and normalizes the
// hits into Items.
func searchES(cat Category, query, channel string, from, size int) ([]Item, int, time.Duration, error) {
	kind := esKind(cat)
	res, elapsed, err := doSearch(kind, query, channel, size, from, false)
	if err != nil {
		return nil, 0, elapsed, err
	}
	items := make([]Item, 0, len(res.Hits.Hits))
	for _, h := range res.Hits.Hits {
		items = append(items, mapES(kind, h.Source, channel))
	}
	return items, res.Hits.Total.Value, elapsed, nil
}

func mapES(kind string, s esSource, channel string) Item {
	if kind == "option" {
		return mapOption(s, channel)
	}
	return mapPackage(s)
}

func mapPackage(s esSource) Item {
	it := Item{
		Title:    nvl(s.Attr, s.Pname),
		Version:  s.Version,
		Desc:     nvl(stripHTML(s.Description), "-"),
		Programs: s.Programs,
		License:  licenseLine(s.Licenses),
		Homepage: firstString(s.Homepage),
	}
	if ld := stripHTML(s.LongDesc); ld != "" && ld != it.Desc {
		it.Extra = append(it.Extra, KV{"about", ld})
	}
	if it.Homepage != "" {
		it.Source = it.Homepage
	}
	it.Commands = []Command{
		{"nix profile", "nix profile install nixpkgs#" + it.Title},
		{"nix-env", "nix-env -iA nixpkgs." + it.Title},
	}
	it.prepare()
	return it
}

func mapOption(s esSource, channel string) Item {
	name := s.OptionName
	it := Item{
		Title:   name,
		Desc:    nvl(stripHTML(s.OptionDesc), "-"),
		Type:    s.OptionType,
		Default: strings.TrimSpace(s.OptionDefault),
		Example: strings.TrimSpace(s.OptionExample),
	}
	it.Source = fmt.Sprintf(
		"https://search.nixos.org/options?channel=%s&from=0&size=1&sort=relevance&query=%s&show=%s",
		channel, urlQuery(name), urlQuery(name),
	)
	if s.OptionSource != "" {
		it.Extra = append(it.Extra, KV{"declared in", s.OptionSource})
	}
	if s.OptionFlake != nil {
		if f, ok := s.OptionFlake.(string); ok && f != "" {
			it.Extra = append(it.Extra, KV{"flake", f})
		}
	}
	it.Commands = []Command{{"snippet", optionSnippet(it)}}
	it.prepare()
	return it
}

// optionSnippet turns an option into a `name = value;` line using its
// default when one exists.
func optionSnippet(it Item) string {
	val := strings.TrimSpace(it.Default)
	switch val {
	case "":
		val = "<value>"
	case "true", "false":
		// keep as-is
	}
	if strings.Contains(val, "\n") {
		return it.Title + " = " + val + ";"
	}
	return it.Title + " = " + val + ";"
}

func urlQuery(s string) string {
	r := strings.NewReplacer(
		" ", "%20",
		"#", "%23",
		"&", "%26",
		"?", "%3F",
		"=", "%3D",
		"+", "%2B",
		"%", "%25",
	)
	return r.Replace(s)
}

func firstString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var arr []string
	if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
		return arr[0]
	}
	return ""
}

func licenseLine(ls []License) string {
	if len(ls) == 0 {
		return ""
	}
	out := make([]string, 0, len(ls))
	for _, l := range ls {
		switch {
		case l.Raw != "":
			out = append(out, l.Raw)
		case l.SpdxID != "":
			out = append(out, l.SpdxID)
		case l.FullName != "":
			out = append(out, l.FullName)
		}
	}
	return strings.Join(out, ", ")
}

func doSearch(kind, query, channel string, size, from int, retried bool) (*esResponse, time.Duration, error) {
	url := fmt.Sprintf("https://search.nixos.org/backend/latest-%s-nixos-%s/_search", esSchema, channel)
	payload := buildQuery(kind, query, size, from)

	start := time.Now()
	req, err := http.NewRequest("POST", url, strings.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	req.SetBasicAuth(esUser, esPass)
	req.Header.Set("Content-Type", "application/json")

	resp, err := esClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	elapsed := time.Since(start)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, err
	}

	var out esResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, 0, err
	}

	if out.Error != nil {
		var errObj struct {
			Reason string `json:"reason"`
		}
		reason := ""
		if json.Unmarshal(*out.Error, &errObj) == nil {
			reason = errObj.Reason
		}
		if !retried && strings.Contains(reason, "no such index") {
			if s, ok := resolveSchema(channel); ok {
				esSchema = s
				saveSchema(s)
				return doSearch(kind, query, channel, size, from, true)
			}
		}
		if reason != "" {
			return nil, 0, fmt.Errorf("%s", reason)
		}
		return nil, 0, fmt.Errorf("search error")
	}

	return &out, elapsed, nil
}

func resolveSchema(channel string) (string, bool) {
	cur, err := strconv.Atoi(esSchema)
	if err != nil {
		return "", false
	}
	for k := 5; k >= 1; k-- {
		s := strconv.Itoa(cur + k)
		if probeSchema(s, channel) {
			return s, true
		}
	}
	for k := 1; k <= 5; k++ {
		n := cur - k
		if n < 1 {
			break
		}
		s := strconv.Itoa(n)
		if probeSchema(s, channel) {
			return s, true
		}
	}
	return "", false
}

func probeSchema(schema, channel string) bool {
	url := fmt.Sprintf("https://search.nixos.org/backend/latest-%s-nixos-%s", schema, channel)
	req, err := http.NewRequest("HEAD", url, nil)
	if err != nil {
		return false
	}
	req.SetBasicAuth(esUser, esPass)
	resp, err := probeClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

func schemaCachePath() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "nixava", "schema")
}

func loadSchema() {
	p := schemaCachePath()
	if p == "" {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	s := strings.TrimSpace(string(data))
	if _, err := strconv.Atoi(s); err != nil {
		return
	}
	esSchema = s
}

func saveSchema(schema string) {
	p := schemaCachePath()
	if p == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(p, []byte(schema+"\n"), 0o644)
}

func buildQuery(kind, query string, size, from int) string {
	fields := []string{
		"package_attr_name^9",
		"package_attr_name.*^5.4",
		"package_pname^6",
		"package_pname.*^3.6",
		"package_description^1.3",
		"package_longDescription^1",
	}
	programFields := []string{"package_programs^7.5"}
	if kind == "option" {
		fields = []string{
			"option_name^9",
			"option_name.*^5.4",
			"option_description^1.3",
		}
		programFields = nil
	}

	queries := []map[string]any{{
		"multi_match": map[string]any{
			"type":     "cross_fields",
			"query":    query,
			"analyzer": "whitespace",
			"operator": "and",
			"fields":   fields,
		},
	}}
	if len(programFields) > 0 {
		queries = append(queries, map[string]any{
			"multi_match": map[string]any{
				"type":      "best_fields",
				"query":     query,
				"analyzer":  "whitespace",
				"operator":  "and",
				"fields":    programFields,
				"fuzziness": 1,
			},
		})
	}

	q := map[string]any{
		"from": from,
		"size": size,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": []map[string]any{
					{"term": map[string]any{"type": map[string]any{"value": kind}}},
				},
				"must": []map[string]any{
					{"dis_max": map[string]any{"tie_breaker": 0.7, "queries": queries}},
				},
			},
		},
	}
	data, _ := json.Marshal(q)
	return string(data)
}

func probeChannel(ch string) bool {
	url := fmt.Sprintf("https://search.nixos.org/backend/latest-%s-nixos-%s", esSchema, ch)
	req, err := http.NewRequest("HEAD", url, nil)
	if err != nil {
		return false
	}
	req.SetBasicAuth(esUser, esPass)
	resp, err := probeClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

func probeStableChannel() string {
	out, err := exec.Command("nixos-version").Output()
	if err != nil {
		return ""
	}
	m := versionRe.FindString(strings.TrimSpace(string(out)))
	if m == "" {
		return ""
	}
	var year, month int
	fmt.Sscanf(m, "%d.%d", &year, &month)
	for i := 0; i < 4; i++ {
		if month == 11 {
			month = 5
		} else {
			month = 11
			year--
		}
		ch := fmt.Sprintf("%d.%02d", year, month)
		if probeChannel(ch) {
			return ch
		}
	}
	return ""
}

func detectAltChannel(active string) string {
	if active == "unstable" {
		return probeStableChannel()
	}
	return "unstable"
}

func detectChannel() string {
	out, err := exec.Command("nixos-version").Output()
	if err != nil {
		return "unstable"
	}
	version := strings.TrimSpace(string(out))
	if strings.Contains(version, "pre") || strings.Contains(version, "unstable") {
		return "unstable"
	}
	m := versionRe.FindString(version)
	if m == "" {
		return "unstable"
	}
	if probeChannel(m) {
		return m
	}
	return "unstable"
}
