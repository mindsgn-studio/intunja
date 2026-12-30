# Architecture

Intunja has two front ends over one engine. Both are pure Go and compile
without cgo.

```
cmd/desktop ──▶ internal/desktop ──▶ internal/downloads ──▶ core/engine
                  (MyGo UI, tray,      (queue, settings,      (anacrolix/torrent,
                   dialogs, OS)         row mapping)           SQLite state)
core/main.go ───▶ core/engine, core/cmd (terminal UI)
```

## Modules

- **Root module** `github.com/mindsgn-studio/intunja` (Go 1.27.3,
  `github.com/egoist/mygo` pinned to `v1.0.0-beta.19` as a Go tool).
- **Nested module** `github.com/mindsgn-studio/intunja/core` (Go 1.25.4),
  included with `replace github.com/mindsgn-studio/intunja/core => ./core`.
  It has no dependency on the desktop packages, so the CLI stays usable
  on its own.

## Engine (`core/engine`)

The engine owns one `anacrolix/torrent.Client` and a SQLite persistence
layer. In addition to the original magnet/.torrent add, start/pause,
delete and per-file API, it now supports:

- per-torrent destination (`NewMagnetAt`, `NewTorrentFileAt`,
  `SetTorrentDestination`) and per-torrent storage backed by
  `storage.NewFile`;
- download/upload rate limiters (`MaxDownloadRate`, `MaxUploadRate`);
- desired file selection that survives restart
  (`SetTorrentFileStates`, persisted in `files_state`);
- rehydration of destination and file state on startup
  (`RehydrateFromPersister`);
- `Close()` for graceful shutdown, closing storage and the client;
- network-isolation switches (`LoopbackOnly`, `DisableDHT`,
  `DisableTrackers`, `DisableUTP`, `NoDefaultPortForwarding`) used by
  hermetic tests and available to embedders;
- `AddClientPeer` to pair two local clients in tests;
- `Configure` now closes the old client before binding a new port, with
  rollback on failure.

Data is stored in SQLite (`torrents` table plus new `destination` and
`files_state` columns, migrated with `ALTER TABLE` when missing) and
magnet/`.torrent` sources in the torrent store directory.

## Desktop packages

### `internal/settings`

JSON settings with defaults, validation, normalization and atomic writes
(temp file + rename). A corrupt or missing file falls back to defaults
and is rewritten. `Queued` stores info hashes waiting for a download
slot. Defaults: max concurrent 3, close to tray on, notifications on,
theme System, port 50007, start at login off, start minimized off.

### `internal/downloads`

`Manager` validates and adds magnets/`.torrent` files, enforces
duplicates and the concurrent limit, persists the queue, maps engine
torrents to UI rows and files, emits completion events, applies settings
(changing port/limits via `Configure` and rehydrating), and closes the
engine. It is independent of MyGo so it is tested with local loopback
peers only.

### `internal/desktop`

- `ui.go` builds the native MyGo view with signals: sidebar filters,
  search, row list, detail panel and files, add dialog, settings dialog,
  update flow, theme and toast. `Refresh` polls the manager once a second
  and forwards completion events to notifications.
- `platform.go` defines `Platform` (folder/file pickers, open/reveal,
  clipboard, notifications, login item) and `UpdateService`, with native
  implementations wrapping MyGo and fakes used by tests.
- `app.go` wires the lifecycle:
  - single-instance lock; second instances forward `.torrent` paths or
    magnets to the first window;
  - `magnet:` URL events, OS open-file events, drag-and-drop files and
    startup arguments (`filterLaunchArgs`);
  - window close hides to tray when `CloseToTray` is on; explicit Quit,
    `OnBeforeQuit` (`Quitting`) and the last-window-closed path can quit;
  - `OnQuit` stops the ticker, closes the manager (flushing state), the
    tray and the log file;
  - a tray with Show, Add Magnet, Add .torrent, Settings and Quit, and a
    tooltip updated with active count and rates each tick;
  - start-at-login registration synced with settings for packaged builds
    only;
  - logging to stderr and a per-user log file.

## Data flow

1. User adds a magnet or selects a `.torrent` (UI, drop, URL, file
   association, second instance).
2. `Desktop` calls `Manager.AddMagnet` / `AddTorrentFile`; the manager
   validates, deduplicates, decides started vs queued, persists and asks
   the engine to create the torrent.
3. The engine downloads and persists state. Each second the ticker runs
   `Desktop.Refresh` on the UI loop, which reads `Manager.Poll` (rows and
   events). Completion events become platform notifications.
4. Pause/resume/queue changes go back through the manager to the engine;
   settings changes persist and reconfigure the engine atomically.

## Native UI only

The UI is built with MyGo's `ui` package. There is no HTML, CSS,
JavaScript, WebView, Electron, Tauri or React frontend, and no frontend
build step.
