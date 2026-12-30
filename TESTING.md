# Testing

All tests are hermetic: temporary directories, loopback-only torrent
clients, a local seeder, and fakes for platform/updater services. No
test uses public trackers or the internet.

## Run

```bash
./scripts/test.sh              # gofmt, go vet, mygo vet, core race, desktop tests

cd core && go test -race ./...
go test ./...                  # root: settings, downloads, desktop UI
go test -race ./...            # CI also runs the desktop/settings tests with race
go tool mygo vet               # native UI static check
```

Individual suites:

```bash
cd core && go test -race ./engine -run 'TestPerTorrentDestination|TestFileStatesPersistAndRestore|TestRateLimitConfigValidation' -v
go test ./internal/settings -count=1 -v
go test ./internal/downloads -count=1 -v
go test ./internal/desktop -count=1 -v
```

## What is covered

### Core (`core/engine`, `core/cmd`)

Existing magnet/`.torrent` add, start/pause/delete, per-file controls,
persistence and TUI tests, plus phase 4 tests for per-torrent
destination, file-state persistence/restore and rate-limit config
validation. Tests run with `-race`.

### Settings (`internal/settings`)

Defaults, validation, normalization, atomic save, corrupt-file recovery,
queued hashes and reload.

### Downloads manager (`internal/downloads`)

Validation and duplicate rejection, magnet add and persistence across
restart, queue limit and queue restore, settings apply (rates/port/
concurrency), local loopback transfer from a local seeder to completion,
completion events, delete with and without files, `.torrent` file add,
duplicate `.torrent` file and restore from stored file.

### Desktop (`internal/desktop`)

Headless MyGo UI tests (`ui.NewTester`) with fake platform/updater:

- empty state, add magnet validation, adding a torrent row;
- sidebar filters, search, detail panel, copy/open/reveal/remove actions;
- settings dialog, toggles and save errors, update check/install flow,
  progress and relaunch, updates disabled/error states;
- path handling (`.torrent`/magnet validation), settings errors;
- completion notification path and suppression when notifications are off.

Not covered by automated tests: real OS tray/window/Quit event loops,
signed/notarized installers, actual update server downloads, native
notification display and start-at-login registration. These need packaged
builds on real desktops.
