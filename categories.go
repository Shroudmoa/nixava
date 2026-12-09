package main

// Category is the top-level searchable thing. Each one has its own data
// source behind searchCategory.
type Category int

const (
	CatPackages Category = iota
	CatOptions
	CatWiki
	CatHomeManager
	CatDarwin
	CatFlakes
	categoryCount
)

type categoryInfo struct {
	name  string
	short string
	hint  string
}

var categories = [categoryCount]categoryInfo{
	{"Packages", "pkg", "nixpkgs packages"},
	{"Options", "opt", "NixOS options"},
	{"Wiki", "wiki", "wiki.nixos.org"},
	{"Home Manager", "hm", "home-manager options"},
	{"Darwin", "darwin", "nix-darwin options"},
	{"Flakes", "flakes", "third-party flakes & modules"},
}

// indexed reports whether the category is served from a locally built
// index (as opposed to a live HTTP query).
func (c Category) indexed() bool {
	return c == CatHomeManager || c == CatDarwin || c == CatFlakes
}

func (c Category) valid() bool {
	return c >= 0 && c < categoryCount
}
