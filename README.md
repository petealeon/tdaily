# tdaily

A small, fast terminal reader for Catholic Daily Mass readings.

`tdaily` uses official USCCB sources at runtime:

- **Text:** the [USCCB Daily Readings RSS](https://bible.usccb.org/readings.rss), which carries the NAB-RE text for a rolling window of roughly the last eight to ten days, including today.
- **Future text:** the USCCB daily readings page for the date, loaded on demand and cached. The site's connection check is a small proof-of-work step; `tdaily` solves it automatically before it loads a page.
- **Audio:** the [USCCB Daily Mass Reading podcast](https://feeds.soundcloud.com/users/soundcloud:users:838970026/sounds.rss), matched to dates by episode title. The podcast publishes well ahead of the RSS feed.

Future dates are shown when the podcast has an episode for them. Days with more than one Mass, such as Christmas, list each Mass and you can select any of them. There is no embedded Bible corpus, lectionary generator, or fallback translation.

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
| `[` / `]` | Previous / next Mass when a day has more than one |
| `Tab` / `Shift+Tab` | Next / previous reading |
| `PgUp` / `PgDn` | Scroll the reading |
| `space` | Play, pause, or replay the podcast |
| `←` / `→` | Seek 10 seconds |
| `y` | Copy the current reading |
| `r` | Refresh both feeds |
| `?` | Open the scrollable key guide |
| `q` / `Ctrl+C` | Quit |

The date rail on the left shows every date in the current feed plus future
dates that have a podcast episode, formatted `DD-MM`. The podcast player sits
above the readings with a live progress bar and play/pause state. On a day
with several Masses, a mass selector appears above the reading tabs; use `[`
and `]` to choose one. The tab strip selects Reading I, the Psalm, Reading II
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

A future date works in the TUI and CLI. If its text is not cached, `tdaily`
fetches the USCCB page for that date.

## Cache and offline use

Parsed feeds are cached as JSON in `os.UserCacheDir()/tdaily/` (normally
`~/.cache/tdaily/`). Each fetched future day has its own `day-YYYY-MM-DD.json`
cache file, including any Mass variants, so an RSS refresh never removes it.
Set `TDAILY_CACHE_DIR` to override the location.

The app starts from cache without touching the network. A missing cache is
fetched once; after that, feeds are refreshed only when you press `r`. The
status line suggests a refresh when the cache is older than 30 minutes, but
stale cache is still served, so the app remains usable offline. If a refresh
fails because the internet is unavailable, the status line says so and keeps
showing the cached readings.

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
