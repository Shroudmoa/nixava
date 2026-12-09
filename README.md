# nixava

TUI for searching the Nix ecosystem.

One three-pane Bubbletea TUI over six categories: packages, NixOS options,
the NixOS wiki, Home Manager options, nix-darwin options, and a curated index
of third-party flakes and modules.

## Layout

```
╭┤categories├──────╮╭┤Packages├────────╮╭┤detail├──────╮
│ ▸ 1 pkg          ││ nginx     1.30.4 ││ nginx   1.30.4    │
...
╰────────────╯╰────────────╯╰──────╯
```

- **categories** (rail): `j/k` move, `l` open results, `h` back to search.
- **results**: live query results, `j/k` move, `enter` expand, `space` pin,
  `l` open detail, `h` rail.
- **detail**: selected item, `j/k` move selection, `h`/`l` go back.

## Sources

| Category     | Source                                                        |
| ------------ | ------------------------------------------------------------- |
| packages     | search.nixos.org (Elasticsearch)                             |
| options      | search.nixos.org options index (`type: option`)              |
| wiki         | live MediaWiki API (`action=query`, search snippets)         |
| home-manager| rendered Home Manager manual HTML + 7 day cache              |
| darwin       | rendered nix-darwin manual HTML + 7 day cache                |
| flakes       | curated `flakes.json` index                                  |

## Keys

| Key           | Action                                        |
| ------------- | --------------------------------------------- |
| `enter`       | search / expand                               |
| `tab` / `1-6` | cycle / jump categories                     |
| `j` / `k`     | move (rail, results, detail)                 |
| `h` / `l`     | pane focus back / forward / into detail     |
| `/`           | focus search                                  |
| `space`       | pin result                                    |
| `y` / `e` / `p`| copy name / nix-env / nix profile          |
| `s`           | copy snippet (options)                       |
| `r`           | `nix-shell -p <pkg>` (packages)             |
| `o`           | open source / homepage                        |
| `c`           | switch channel (`up`, or `c` in results)     |
| `g` / `G`     | top / bottom                                  |
| `ctrl+d` / `ctrl+u` | page down / up                          |
| `?`           | help                                          |
| `esc`         | back / clear query / quit                    |
| `q`           | quit (browse states)                         |

## Install

```sh
nix profile install github:Shroudmoa/nixava
```

```sh
go build -o nixava .
```

## Development

```sh
go test ./...
NIXAVA_LIVE_TESTS=1 go test -run Live -v .
go vet ./...
gofmt -l .
nix build
```
