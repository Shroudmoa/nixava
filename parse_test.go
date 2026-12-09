package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const hmFixture = `<html><body>
<h2 id="opt-programs.git.enable"><a class="header" href="#opt-programs.git.enable">programs.git.enable</a></h2>
<p>Whether to enable Git.</p>
<p><em>Type:</em>
boolean</p>
<p><em>Default:</em></p>
<pre><code class="language-nix">false
</code></pre>
<p><em>Example:</em></p>
<pre><code class="language-nix">true
</code></pre>
<p><em>Declared by:</em></p>
<ul><li><a href="https://example.test/git.nix">x</a></li></ul>
<h2 id="opt-programs.git.attributes"><a class="header" href="#opt-programs.git.attributes">programs.git.attributes</a></h2>
<p>List of defining attributes.</p>
<p><em>Type:</em>
list of string</p>
</body></html>`

func TestParseHomeManager(t *testing.T) {
	items, err := parseHomeManager(strings.NewReader(hmFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items", len(items))
	}
	it := items[0]
	if it.Title != "programs.git.enable" {
		t.Fatalf("title: %q", it.Title)
	}
	if it.Desc != "Whether to enable Git." {
		t.Fatalf("desc: %q", it.Desc)
	}
	if it.Type != "boolean" || it.Default != "false" || it.Example != "true" {
		t.Fatalf("props: %+v", it)
	}
	if it.Source != "https://example.test/git.nix" {
		t.Fatalf("source: %q", it.Source)
	}
	if len(it.Commands) == 0 || it.Commands[0].Value != "programs.git.enable = false;" {
		t.Fatalf("snippet: %+v", it.Commands)
	}
}

func TestParseHomeManagerEmpty(t *testing.T) {
	if _, err := parseHomeManager(strings.NewReader("<html><body>nope</body></html>")); err == nil {
		t.Fatal("expected error for changed layout")
	}
}

const darwinFixture = `<html><body>
<dl class="variablelist">
<dt><span class="term"><a class="term" href="#opt-environment.darwinConfig"><code class="option">environment.darwinConfig</code></a></span></dt>
<dd>
<p>The path of the darwin configuration.nix.</p>
<p><span class="emphasis"><em>Type:</em></span>
string</p>
<p><span class="emphasis"><em>Default:</em></span></p><pre><code class="programlisting nix">"/etc/nix/nix.conf"
</code></pre>
<p><span class="emphasis"><em>Example:</em></span></p><pre><code class="programlisting nix">"/custom"
</code></pre>
<p><span class="emphasis"><em>Declared by:</em></span></p>
<table class="simplelist"><tr><td><code><a href="https://example.test/darwin.nix">x</a></code></td></tr></table>
</dd>
</dl>
</body></html>`

func TestParseDarwin(t *testing.T) {
	items, err := parseDarwin(strings.NewReader(darwinFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	it := items[0]
	if it.Title != "environment.darwinConfig" {
		t.Fatalf("title: %q", it.Title)
	}
	if it.Desc != "The path of the darwin configuration.nix." {
		t.Fatalf("desc: %q", it.Desc)
	}
	if it.Type != "string" || it.Default != `"/etc/nix/nix.conf"` || it.Example != `"/custom"` {
		t.Fatalf("props: %+v", it)
	}
	if it.Source != "https://example.test/darwin.nix" {
		t.Fatalf("source: %q", it.Source)
	}
}

func TestParseDarwinEmpty(t *testing.T) {
	if _, err := parseDarwin(strings.NewReader("<html><body>nope</body></html>")); err == nil {
		t.Fatal("expected error for changed layout")
	}
}

func TestBuildQuery(t *testing.T) {
	pkg := buildQuery("package", "hello", 30, 0)
	if !strings.Contains(pkg, `"package"`) || !strings.Contains(pkg, "package_attr_name^9") {
		t.Fatalf("package query: %s", pkg)
	}
	opt := buildQuery("option", "services.nginx.enable", 30, 10)
	if !strings.Contains(opt, `"option"`) || !strings.Contains(opt, "option_name^9") {
		t.Fatalf("option query: %s", opt)
	}
	if !strings.Contains(opt, `"from":10`) {
		t.Fatalf("from not set: %s", opt)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(opt), &v); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
}

func TestMapPackage(t *testing.T) {
	it := mapPackage(esSource{
		Attr:        "hello",
		Version:     "2.12",
		Description: "A friendly greeting program",
		Programs:    []string{"hello"},
		Licenses:    []License{{SpdxID: "GPL-3.0-only"}},
		Homepage:    json.RawMessage(`"https://www.gnu.org/software/hello/"`),
	})
	if it.Title != "hello" || it.Version != "2.12" {
		t.Fatalf("basic: %+v", it)
	}
	if it.License != "GPL-3.0-only" {
		t.Fatalf("license: %q", it.License)
	}
	if it.Homepage != "https://www.gnu.org/software/hello/" {
		t.Fatalf("homepage: %q", it.Homepage)
	}
	if len(it.Commands) != 2 || it.Commands[1].Label != "nix-env" {
		t.Fatalf("commands: %+v", it.Commands)
	}
}

func TestMapOption(t *testing.T) {
	it := mapOption(esSource{
		OptionName:    "services.nginx.enable",
		OptionDesc:    "<rendered-html><p>Whether to enable Nginx.</p></rendered-html>",
		OptionType:    "boolean",
		OptionDefault: "false",
		OptionExample: "true",
		OptionSource:  "nixos/modules/services/web-servers/nginx/default.nix",
	}, "unstable")
	if it.Title != "services.nginx.enable" || it.Type != "boolean" {
		t.Fatalf("basic: %+v", it)
	}
	if it.Desc != "Whether to enable Nginx." {
		t.Fatalf("desc: %q", it.Desc)
	}
	if !strings.Contains(it.Source, "search.nixos.org/options") {
		t.Fatalf("source: %q", it.Source)
	}
	if it.Commands[0].Value != "services.nginx.enable = false;" {
		t.Fatalf("snippet: %q", it.Commands[0].Value)
	}
}

func TestSearchLocal(t *testing.T) {
	all := []Item{
		{Title: "git"},
		{Title: "git-lfs"},
		{Title: "python3"},
		{Title: "nginx"},
	}
	items, total := searchLocal(all, "git", 0, 10)
	if total != 2 || len(items) != 2 {
		t.Fatalf("total=%d n=%d", total, len(items))
	}
	if items[0].Title != "git" {
		t.Fatalf("exact match should rank first: %v", items[0].Title)
	}

	// empty query pages the whole index
	items, total = searchLocal(all, "", 2, 2)
	if total != 4 || len(items) != 2 || items[0].Title != "python3" {
		t.Fatalf("paging: %v total=%d", items, total)
	}
}

func TestOptionSnippet(t *testing.T) {
	if got := optionSnippet(Item{Title: "a.b", Default: "true"}); got != "a.b = true;" {
		t.Fatalf("got %q", got)
	}
	if got := optionSnippet(Item{Title: "a.b"}); got != "a.b = <value>;" {
		t.Fatalf("got %q", got)
	}
}
