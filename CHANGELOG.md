# Changelog

All notable changes to Intunja are documented here.

## [1.2.0] - 2027-01-02

### Added

- The terminal UI now runs on the shared `core/downloads` manager and
  `core/settings` store. It gets the persistent download queue with its
  concurrent limit and FIFO promotion, completed downloads freeing a slot,
  the data-directory lock and typed error messages, in line with the
  desktop app.
- Old terminal `config.json` files in the engine format migrate
  automatically to the shared settings format, keeping the download
  directory, incoming port, seeding option and rate limits. A corrupt
  config file is recovered with a `.corrupt` copy instead of blocking
  startup.
- Torrent details in the terminal UI show the destination, peers, seeders
  and upload rate. The configuration view shows the concurrent limit and
  rate limits, and a completed download shows a status message.

## [1.1.13] - 2027-01-02

### Fixed

- Download progress now counts wanted files only, so stopping a file no
  longer stops the torrent from reaching 100%.
- Completed downloads free their concurrent download slot and start the next
  queued torrent. The queue keeps FIFO order, and starting a single file no
  longer bypasses the queue limit.
- Settings changes that do not affect the engine (theme, notifications,
  desktop behaviour) no longer rebuild the torrent client.
- Saved download directories and per-torrent destinations are stored as
  resolved absolute paths.
- Deleting a torrent removes the torrent from the engine before touching its
  files, removes `.part` files, and removes the stored `.torrent` copy.
- Failed restores from the database are removed instead of being retried
  forever, and magnet metadata names are persisted as soon as they arrive.
- The terminal client closes the engine on exit, strips control characters
  from torrent names, and truncates by display width.
- Magnet links opened from the operating system now open the Add dialog for
  confirmation instead of downloading immediately.
- Magnet peer hints that point to private, loopback, link-local or unspecified
  addresses are ignored.
- A data-directory lock stops two Intunja processes from using the same data
  directory at once.

## [1.1.12] - 2027-01-02

### Fixed

- Removed two unused items in `core/downloads/manager.go` that failed the
  `golangci-lint` unused check on the GitHub runner.

## [1.1.11] - 2027-01-02

### Added

- Moved the settings store and downloads manager into the shared `core/`
  module as `core/settings` and `core/downloads`, so the desktop app and
  the terminal UI can use the same manager. The core packages no longer
  import the desktop module: they return typed errors, and the desktop UI
  translates those errors into the app language.

## [1.1.10] - 2027-01-01

### Fixed

- Fixed update checks failing with 404 on macOS apps built as
  `darwin/universal` (the local `scripts/build-release.sh` flavour): the
  release workflow now builds `darwin/universal` in addition to
  `darwin/arm64` and `darwin/amd64`, so every installed build flavour
  finds its `update-<target>.json` manifest. The missing universal
  manifest and assets were also uploaded to the published 1.1.8 release.

## [1.1.9] - 2027-01-01

### Fixed

- Desktop releases are now created published (public) instead of as
  drafts, in both the automated workflow and `scripts/github-release.sh`
  (which gained a `--draft` opt-out). Also fixed the release publish job
  failing with `not a git repository`: it now sets `GH_REPO` explicitly
  because it has no checkout for `gh` to infer the repository from, which
  previously left completed builds stuck as unpublished drafts.

## [1.1.8] - 2027-01-01

### Fixed

- Backfilled the missing release notes for 1.1.2-1.1.6 in this file, and
  added a check to `scripts/test.sh` that the current `mygo.json` version
  always has a changelog section.

## [1.1.7] - 2027-01-01

### Added

- `AGENTS.md` now requires a `CHANGELOG.md` section matching the bumped
  version for every fix or feature. Missing release notes previously made
  `mygo build -upload` fail after compiling, leaving empty draft releases
  (e.g. 1.1.6).

## [1.1.6] - 2027-01-01

### Fixed

- Fixed stopped files downloading a piece when a torrent is started. The
  engine no longer raises every piece's priority (`DownloadAll`) and then
  lowers stopped files again; starting a torrent now drops stopped files
  to no priority before scheduling the started ones, so a deselected file
  stays at zero completed pieces.

## [1.1.5] - 2027-01-01

### Fixed

- Fixed automated desktop releases failing to create the release tag in
  CI (`Committer identity unknown`): the auto-release workflow now sets
  the git committer identity before running `git tag`.

## [1.1.4] - 2027-01-01

### Fixed

- Fixed automated desktop releases failing to dispatch the build workflow
  (HTTP 403, `Resource not accessible by integration`): the auto-release
  job now requests `actions: write` in addition to `contents: write`, and
  pushes the release tag explicitly because a draft release does not
  create the tag ref until published.

## [1.1.3] - 2027-01-01

### Added

- Automated desktop releases on merge to main: when a merge bumps the
  `mygo.json` version, the repository now creates the matching
  `desktop-vX.Y.Z` tag and draft release and dispatches the existing
  release workflow to build Windows, macOS and Linux and publish. Merges
  without a version bump, or whose tag already exists, are skipped. The
  decision logic lives in `scripts/release-decide.sh` and is covered by
  `scripts/release-decide_test.sh`.

## [1.1.2] - 2027-01-01

### Changed

- `scripts/build-release.sh` and `scripts/build.sh` now load the MyGo
  updater signing key from `/etc/secrets/intunja.key/mygo-update.key` by
  default (a directory or the key file itself; override with
  `MYGO_UPDATER_KEY_FILE`). An exported `MYGO_UPDATER_PRIVATE_KEY` still
  wins, and the legacy `.mygo-keys/mygo-update.key` remains as a fallback.
- Rotated the updater signing public key in `mygo.json` to match the
  `/etc` keypair, updated the Linux maintainer to Phumzile Studio, and
  gitignored `.env`.

## [1.1.1] - 2027-01-01

### Fixed

- The desktop app (and CLI) no longer refuse to start when the saved
  download directory is gone or unusable (unmounted volume, permission
  denied, replaced by a file, read-only). Startup falls back to the
  default download directory in the user's Downloads folder, persists
  it, and logs the change; a deleted folder whose parent still exists
  is recreated in place. Choosing an unusable directory in Settings
  still shows an error instead of silently changing it.

## [1.1.0] - 2026-12-31

### Added

- MyGo i18n catalogs for the desktop app in `locales/en.json`, with generated
  typed translation functions in `locales/catalog_gen.go` and all desktop UI,
  dialog, notification and error text migrated to them.
- First-run spotlight tour for the desktop UI.
- `scripts/github-release.sh` to create the desktop Git tag and GitHub release
  from the version in `mygo.json`.

## [1.0.0] - 2026-12-30

### Added — native desktop app

- Native desktop client built with MyGo (`v1.0.0-beta.19`), using Go and
  MyGo native UI only (no Electron, WebView or JavaScript frontend).
- Add torrents by magnet link, `.torrent` file, drag and drop, `magnet:`
  URL, file association and second-instance launch; single-instance lock.
- Download list with search, status filters, live progress, rates, peers
  and sizes; detail panel with files, per-file start/stop and actions
  (copy magnet/info hash, open destination, reveal, remove with optional
  file deletion).
- Persistent queue with configurable concurrent downloads, per-torrent
  destination at add time, and settings persistence with corrupt-file
  recovery.
- Download/upload rate limits, incoming port, seeding toggle, theme
  selection, start at login, start minimized, close-to-tray and
  completion notifications.
- System tray with show, add, settings and quit; closing the window hides
  to tray by default while downloads continue; explicit Quit shuts the
  engine down gracefully.
- Signed auto-updates through MyGo's updater interface with release
  notes, install progress and relaunch; update public key configured in
  `mygo.json`.
- Native packaging for macOS (arm64/amd64), Windows (amd64/arm64) and
  Linux (amd64/arm64 with deb, rpm, PKGBUILD and tar.gz install script).

### Added — engine and CLI improvements

- Per-torrent download destinations with persisted destination and
  per-file selection state; new columns are migrated automatically.
- Rate limit configuration and validation.
- Graceful `Engine.Close()`, safer `Configure` with rollback, and
  loopback/network isolation switches for hermetic tests.
- Rehydration of destinations and selected files on restart.

### Added — tooling and documentation

- `scripts/test.sh`, `scripts/build.sh`, `scripts/release.sh`.
- CI for core, desktop tests with race detector, cross-compile checks for
  all desktop targets and a Linux desktop package artifact.
- Release workflow for `v*` (CLI) and `desktop-v*` (desktop packages,
  update manifests, checksums, optional macOS notarization and Windows
  signing).
- Architecture, development, build, testing, release and contributing
  documentation.

## [0.1.0]

- Initial terminal BitTorrent client (Bubble Tea + anacrolix/torrent),
  magnet and `.torrent` support, start/pause/delete, persistence.
