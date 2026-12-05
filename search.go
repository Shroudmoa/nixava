package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	esUser = "aWVSALXpZv"
	esPass = "X8gPHnzL52wFEekuxsfQ9cSh"
)

var (
	esSchema    = "48"
	versionRe   = regexp.MustCompile(`^(\d+\.\d+)`)
	probeClient = &http.Client{Timeout: 3 * time.Second}
)

type Response struct {
	Hits struct {
		Total struct {
			Value int `json:"value"`
		} `json:"total"`
		Hits []Hit `json:"hits"`
	} `json:"hits"`
	Error *json.RawMessage `json:"error,omitempty"`
}

type Hit struct {
	Source Package `json:"_source"`
}

type Package struct {
	Attr        string    `json:"package_attr_name"`
	Version     string    `json:"package_pversion"`
	Description string    `json:"package_description"`
	Programs    []string  `json:"package_programs"`
	Homepage    any       `json:"package_homepage"`
	Licenses    []License `json:"package_license_set"`
	Pname       string    `json:"package_pname"`
	LongDesc    string    `json:"package_longDescription"`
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

func search(query, channel string, size, from int) (*Response, time.Duration, error) {
	return doSearch(query, channel, size, from, false)
}

func doSearch(query, channel string, size, from int, retried bool) (*Response, time.Duration, error) {
	url := fmt.Sprintf("https://search.nixos.org/backend/latest-%s-nixos-%s/_search", esSchema, channel)
	payload := buildQuery(query, size, from)

	start := time.Now()
	req, err := http.NewRequest("POST", url, strings.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	req.SetBasicAuth(esUser, esPass)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	elapsed := time.Since(start)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, err
	}

	var out Response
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
				return doSearch(query, channel, size, from, true)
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

func buildQuery(query string, size, from int) string {
	q := map[string]any{
		"from": from,
		"size": size,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": []map[string]any{
					{"term": map[string]any{"type": map[string]any{"value": "package"}}},
				},
				"must": []map[string]any{
					{
						"dis_max": map[string]any{
							"tie_breaker": 0.7,
							"queries": []map[string]any{
								{
									"multi_match": map[string]any{
										"type":     "cross_fields",
										"query":    query,
										"analyzer": "whitespace",
										"operator": "and",
										"fields": []string{
											"package_attr_name^9",
											"package_attr_name.*^5.4",
											"package_pname^6",
											"package_pname.*^3.6",
											"package_description^1.3",
											"package_longDescription^1",
										},
									},
								},
								{
									"multi_match": map[string]any{
										"type":      "best_fields",
										"query":     query,
										"analyzer":  "whitespace",
										"operator":  "and",
										"fields":    []string{"package_programs^7.5"},
										"fuzziness": 1,
									},
								},
							},
						},
					},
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
