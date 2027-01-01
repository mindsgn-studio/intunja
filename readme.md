# Intunja — native desktop and terminal BitTorrent client

Intunja is a BitTorrent client built on
[anacrolix/torrent](https://github.com/anacrolix/torrent). It ships as:

- a **native desktop app** written in Go with [MyGo](https://github.com/egoist/mygo)
  (no Electron, no web view, no JavaScript frontend), and
- the original **terminal UI** in `core/`.

Downloads, settings, torrent state and logs use per-user directories, not
the folder you launch from. Desktop builds target macOS (arm64, amd64),
Windows (amd64, arm64) and Linux (amd64, arm64, with `.deb`, `.rpm`,
Arch PKGBUILD and a tar.gz install script).

![License](https://img.shields.io/badge/license-AGPL--3.0-green.svg)

## Desktop app

### Features

- **Add downloads** from a magnet link, a `.torrent` file, a file drop, a
  `magnet:` URL, a `.torrent` file association, or a second-instance launch.
- **Download list** with search, status filters (All, Downloading,
  Completed, Paused, Queued), progress, rates, peers, size and status.
- **Detail panel** with per-file list, start/pause/resume, copy magnet or
  info hash, open destination, reveal, and remove with optional file
  deletion.
- **Queue** with a configurable maximum number of concurrent downloads.
  Extra torrents stay queued and start when a slot is freed; the queue
  survives a restart.
- **Per-torrent destination** and per-file selection.
- **Rate limits** (download and upload, KB/s) and incoming port.
- **Tray and background**: closing the main window hides to the tray by
  default and downloads continue. The tray menu shows, adds torrents, opens
  settings and quits. **Quit** shuts the engine down gracefully.
- **Start at login** (installed builds) and **start minimized to tray**.
- **Completion notifications** (toggleable); clicking a notification shows
  the window and selects the torrent.
- **Settings** saved atomically to JSON with validation, plus recovery
  from a corrupt settings file.
- **Auto-updates** through MyGo's signed updater. The update UI checks for
  a release, shows notes and progress, installs and relaunches. The
  installed app verifies every update against the public key in
  `mygo.json`. Builds made without the private key are valid apps but do
  not produce signed update files.
- **Themes**: System, Light and Dark.

### Where things live (desktop)

`App.Path(PathUserData)` is `~/Library/Application Support/Intunja` on
macOS, `$XDG_CONFIG_HOME/Intunja` (usually `~/.config/Intunja`) on Linux,
and `%AppData%\Intunja` on Windows. In it:

- `settings.json` — preferences and the persisted queue
- `intunja.db` — SQLite torrent state (magnet, stored `.torrent` path,
  destination, file selection, started state)
- `torrents/` — copies of added `.torrent` files used for restore

Logs go to `~/Library/Logs/Intunja/intunja-desktop.log` on macOS and
`<user data>/logs/intunja-desktop.log` elsewhere. The default download
folder is the user's Downloads folder plus `Intunja`.

### Build and run the desktop app

Requirements: **Go 1.27.3** for the root module (the pinned toolchain is
selected from `go.mod`; `core/` uses Go 1.25.4). Xcode command line tools
are needed for a macOS `.app`/`.dmg`; Windows installers need NSIS (or
Windows); Linux packages need standard packaging tools present on Ubuntu.

```bash
# Development build (live reload); see DEVELOPMENT.md
go tool mygo dev

# Production packages; see BUILD.md
./scripts/build.sh -platform linux/amd64

# Run all checks (core + desktop)
./scripts/test.sh
```

`scripts/build.sh` defaults to
`darwin/universal,windows/amd64,windows/arm64,linux/amd64,linux/arm64`.
It uses the local update signing key from
`/etc/secrets/intunja.key/mygo-update.key` (override with
`MYGO_UPDATER_KEY_FILE`) when `MYGO_UPDATER_PRIVATE_KEY` is not set; the
legacy `.mygo-keys/mygo-update.key` is the fallback. **Never commit that
key.**

## Terminal UI (`core/`)

```bash
git clone https://github.com/mindsgn-studio/intunja
cd intunja/core
go build -o intunja .
./intunja            # TUI
./intunja --version
./intunja --config /path/to/config.json
```

The TUI has the same engine features (including rate limits, destination
and file selection in the engine API), with a keyboard interface: add
magnet/`.torrent`, start/pause/delete, details, config view. See
`core/` for its config JSON and key bindings. Its state lives under
`base.ConfigDir()` (`~/.config/intunja/` on Linux,
`~/Library/Application Support/intunja/` on macOS) in `config.json`,
`intunja.db` and `torrents/`; downloads default to
`~/Downloads/intunja/`.

## Repository layout

| Path | What it is |
|---|---|
| `cmd/desktop/` | Desktop entry point |
| `internal/settings/` | Desktop settings store |
| `internal/downloads/` | Desktop torrent/queue manager over `core/engine` |
| `internal/desktop/` | MyGo native UI, platform services and app lifecycle |
| `core/` | Reusable torrent engine and terminal UI |
| `scripts/` | `test.sh`, `build.sh`, `release.sh` |
| `mygo.json` | MyGo app identity, file associations, update public key |
| `.github/workflows/` | CI and release pipelines |

More: [ARCHITECTURE.md](ARCHITECTURE.md) ·
[DEVELOPMENT.md](DEVELOPMENT.md) · [BUILD.md](BUILD.md) ·
[TESTING.md](TESTING.md) · [RELEASE.md](RELEASE.md) ·
[CONTRIBUTING.md](CONTRIBUTING.md) · [CHANGELOG.md](CHANGELOG.md)

## Known limitations

- Tray, notifications, start-at-login, file associations, deep links and
  the updater only work in packaged builds; `mygo dev` and plain
  `go run ./cmd/desktop` do not register OS integrations.
- Auto-update metadata currently points at `mindsgn-studio/intunja` with
  tag prefix `desktop-v`. The local `origin` remote is `mindsgn/intunja`;
  align the repository owner and `updates.github` before the first release.
- `go tool mygo build` was verified locally for Linux amd64 only. Signed
  and notarized macOS/Windows packages require certificates and CI
  runners; see [RELEASE.md](RELEASE.md).
- No search/tracker discovery, RSS, peer exchange UI, bandwidth
  scheduling, or per-file priority controls.
- The desktop UI is in English only.
- There is no TUI per-file key binding; file selection is available in
  the desktop app and the engine API.

## License

GNU Affero General Public License v3.0 or later — see `LICENSE` and
`NOTICE` (parts of `core/engine` are derived from
jpillora/cloud-torrent, AGPL-3.0).

**Made by PHUMZILE STUDIO (PTY) LTD**
