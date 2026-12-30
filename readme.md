# Intunja — terminal BitTorrent client

A terminal BitTorrent client written in Go with Bubble Tea, built on
[anacrolix/torrent](https://github.com/anacrolix/torrent). Add torrents by
magnet link or `.torrent` file, watch live progress, and resume after a
restart — downloads, configuration and torrent state are kept in per-user
directories, not in the folder you launch from.

![Version](https://img.shields.io/github/v/release/mindsgn-studio/intunja)
![Go](https://img.shields.io/badge/Go-1.25.4-00ADD8.svg)
![License](https://img.shields.io/badge/license-AGPL--3.0-green.svg)

## Requirements

- **Go 1.25.4** (see `core/go.mod`) to build from source
- A terminal with 256-color support, at least roughly 80×24

## Build and run

```bash
git clone https://github.com/mindsgn-studio/intunja
cd intunja/core
go build -o intunja .
./intunja            # TUI
./intunja --version
./intunja --config /path/to/config.json
```

## Where things live

With no `--config`, Intunja uses your per-user config directory
(`os.UserConfigDir()`):

| OS | Config directory |
|---|---|
| Linux | `~/.config/intunja/` |
| macOS | `~/Library/Application Support/intunja/` |

In that directory: `config.json`, `intunja.db` (SQLite state: magnets,
stored `.torrent` paths, desired started/stopped state) and `torrents/`
(copies of added `.torrent` files used for restore).

Downloads go to `~/Downloads/intunja/` by default. On first run a default
`config.json` is created there for you to edit; restart Intunja to apply
changes.

If you have a database from an older version at `./downloads/intunja.db`
(relative to where you launched it), it is copied to the new location on
startup. The old file is left untouched and an existing new database is
never overwritten.

## Configuration

`config.json` (unknown/missing fields fall back to defaults; the file is
validated — port must be 1–65535 — and rewritten in normalized form):

```json
{
  "AutoStart": true,
  "DisableEncryption": false,
  "DownloadDirectory": "/home/you/Downloads/intunja",
  "EnableUpload": true,
  "EnableSeeding": true,
  "IncomingPort": 50007,
  "TorrentStoreDirectory": "/home/you/.config/intunja/torrents"
}
```

- `AutoStart` — start a torrent as soon as its metadata arrives. A torrent
  you previously paused stays stopped across restarts regardless.
- `DisableEncryption` — offer/accept plaintext-only MSE connections (no RC4
  encryption). Header obfuscation still applies, as with the library
  defaults.
- `DownloadDirectory`, `TorrentStoreDirectory` — see above.
- `EnableUpload` / `EnableSeeding` — allow uploading / keep seeding after
  completion.
- `IncomingPort` — listening port for incoming peers.

The in-app config view (`c`) is read-only; edit the JSON and restart.

## Usage

| Key | Action |
|-----|--------|
| `↑`/`↓` or `j`/`k` | Select torrent |
| `Enter` | Details view |
| `a` | Add a `.torrent` file (path prompt) |
| `m` | Add a magnet link |
| `s` | Start selected torrent |
| `p` | Pause selected torrent |
| `d` | Delete selected torrent — press `d` twice to confirm |
| `c` | View configuration |
| `Esc` | Back |
| `q` / `Ctrl+C` | Quit |

Pausing keeps the torrent loaded; pressing `s` resumes it in place.
Magnet links keep all their parameters (`dn`, `tr`, `ws`, `x.pe`, `so`,
…) — only trackers with unsupported schemes are dropped, with a warning.
Added `.torrent` files are copied to the torrent store so they survive
restarts even if the original file moves.

## Features

- Add by magnet link or `.torrent` file; restore both after restart
- Start / pause (in-place resume) / delete-with-confirmation
- Live progress, size, download rate and status per torrent
- Per-file start/stop in the engine API (`StartFile`/`StopFile`); there is
  no per-file key in the TUI yet
- Persistent started/stopped state per torrent

## Known limitations

- No bandwidth limits, watch folder, daemon/remote mode, or search
- No per-file selection in the TUI (engine API only)
- Settings are edited via the JSON file, not from the TUI

## Development

```bash
cd core
gofmt -l .
go vet ./...
go test -race ./...
go build ./...
# Version is injected at build time:
go build -ldflags "-X main.version=v0.1.0" -o intunja .
./intunja --version
```

CI runs the same checks on pull requests and pushes to `main`, and builds
with `CGO_ENABLED=0` for Linux and macOS on amd64 and arm64. Pushing a tag
like `v0.1.0` runs the checks, publishes archives with checksums, and
updates the Homebrew tap formula.

Tests use only localhost peers (a local seeder serving a generated file);
they do not depend on public trackers.

## License

GNU Affero General Public License v3.0 or later — see `LICENSE` and
`NOTICE` (parts of `core/engine` are derived from
jpillora/cloud-torrent, AGPL-3.0).

**Made by MINDSGN STUDIO (PTY) LTD**
