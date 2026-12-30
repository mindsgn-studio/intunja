# Development

## Requirements

- Go 1.27.3 toolchain for the root module. `go.mod` pins it and
  `GOTOOLCHAIN=auto` (the default) downloads it if your installed Go is
  older. CI uses `actions/setup-go` with `go-version-file: go.mod`.
- Go 1.25.4 or newer for `core/`; the root toolchain also builds `core/`.
- For packaging: standard Linux archive/package tools on Ubuntu, NSIS for
  Windows installers, Xcode command line tools for macOS bundles/DMGs.
- No Node, Bun, npm, browser or JavaScript toolchain: the UI is MyGo
  native UI.

## First steps

```bash
go mod download
go tool mygo doctor     # checks the environment for packaging support
./scripts/test.sh       # complete local verification
```

Run the desktop app in development (live reload):

```bash
go tool mygo dev
```

Or run the plain binary without packaging:

```bash
go run ./cmd/desktop
```

Development runs do not register file associations, URL handlers, start
at login or updates. Tray support may be unavailable on headless Linux
sessions; the app logs that and keeps running.

## Desktop code map

- `cmd/desktop/main.go`: sets the version and calls `desktop.Run`.
- `internal/settings`: settings schema, defaults, validation, atomic JSON.
- `internal/downloads`: engine lifecycle, queue, persistence, row mapping.
- `internal/desktop/ui.go`: MyGo signal model and all views/dialogs.
- `internal/desktop/platform.go`: OS services behind interfaces.
- `internal/desktop/app.go`: window, tray, menus, single instance, deep
  links, drag and drop, ticker, quit ordering.

When changing UI, verify layout with the headless MyGo tester tests in
`internal/desktop/desktop_test.go`; `go tool mygo vet` also checks signal
usage in view bodies (for example, do not read a signal once in a view
body; pass the signal or a function to a property or use `Show`/`For`).

When changing the engine, keep `core/` self-contained and run
`cd core && go test -race ./...`.

## Conventions

- Format with `gofmt`; `go vet` and `go tool mygo vet` must pass.
- Keep tests hermetic: local loopback peers, temporary directories, fake
  platform/updater services. Never depend on public trackers or internet.
- Do not commit keys, certificates, passwords, generated builds,
  `.mygo-keys/`, `/build/` or `dist/`.
- Keep the CLI working: changes under `core/` must not import root
  packages.
