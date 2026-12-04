# tdaily

A small, fast terminal reader for Catholic Daily Mass readings.

`tdaily` uses two official USCCB feeds at runtime:

- **Text:** the [USCCB Daily Readings RSS](https://bible.usccb.org/readings.rss), which carries the NAB-RE text for a rolling window of roughly the last eight to ten days, including today.
- **Audio:** the [USCCB Daily Mass Reading podcast](https://feeds.soundcloud.com/users/soundcloud:users:838970026/sounds.rss), matched to dates by episode title.

Only dates present in the text feed are available. There is deliberately no future-date scraping, embedded Bible corpus, lectionary generator, or fallback translation.

## Install

Requirements:

- Go 1.27 or newer to build.
- `mpv` on `PATH` for audio. It is optional; without it the app is a read-only reader.

```sh
git clone https://github.com/petealeon/tdaily.git
cd tdaily
make build
./tdaily
```

Or install directly:

```sh
go install github.com/petealeon/tdaily/cmd/tdaily@latest
```

## Keys

| Key | Action |
| --- | --- |
| `j` / `↓` | Next date |
| `k` / `↑` | Previous date |
| `g` / `G` | First / last date |
| `t` | Today, or the newest available date when today is not in the feed |
| `Tab` / `Shift+Tab` | Next / previous reading |
| `PgUp` / `PgDn` | Scroll the reading |
| `space` | Play, pause, or replay the podcast |
| `←` / `→` | Seek 10 seconds |
| `y` | Copy the current reading |
| `r` | Refresh both feeds |
| `?` | Open the scrollable key guide |
| `q` / `Ctrl+C` | Quit |

The date rail on the left shows every date in the current feed, formatted
`DD-MM`. The podcast player sits above the readings with a live progress bar
and play/pause state. The tab strip selects Reading I, the Psalm, Reading II
when present, and the Gospel. Use `PgUp` / `PgDn` to move through a long
reading; `j` / `k` are reserved for moving between dates.

Press `?` at any time for the same guide grouped by dates, readings, podcast,
and actions. The help itself scrolls with `j` / `k`, `PgUp` / `PgDn`, and
`g` / `G`.

When an episode finishes, the player shows `finished`. Press `space` to replay
it, or use `←` / `→` to restart near the end.

The CLI still uses `YYYY-MM-DD` for `--date`, `--print`, and `--json`; only the
TUI display is `DD-MM`.

Copying uses `wl-copy`, `xclip`, or `pbcopy`, whichever is installed. No clipboard library is linked in.

## CLI

```sh
tdaily                              # TUI, opens today when present
tdaily --date 2026-12-03            # TUI, opens that date if the feed has it
tdaily --print 2026-12-03           # plain text to stdout
tdaily --json  2026-12-03           # parsed day as JSON to stdout
tdaily --version
```

`--print` and `--json` also accept the date as a positional argument:

```sh
tdaily --print 2026-12-03
tdaily --json  2026-12-03
```

## Cache and offline use

Parsed feeds are cached as JSON in `os.UserCacheDir()/tdaily/` (normally
`~/.cache/tdaily/`). Set `TDAILY_CACHE_DIR` to override the location.

The app starts from cache without touching the network. A missing cache is
fetched once; after that, feeds are refreshed only when you press `r`. The
status line suggests a refresh when the cache is older than 30 minutes, but
stale cache is still served, so the app remains usable offline.

## Development

```sh
make test
make vet
make race
```

Tests use synthetic fixtures only. No scripture text or audio is committed to
this repository.

## Copyright

`tdaily` is MIT-licensed software. The scripture text and podcast audio are not
part of this repository and are not covered by its license. They are fetched at
runtime from the official USCCB feeds and cached only on your machine. Please
respect the publishers' terms when using that material.
