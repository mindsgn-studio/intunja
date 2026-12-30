# Contributing

1. Open an issue or discuss the change first for non-trivial work.
2. Keep the desktop UI native to MyGo (`github.com/egoist/mygo/ui`); do
   not add a browser, WebView, Electron, Tauri, React or JavaScript
   frontend.
3. Keep `core/` independent of the desktop module so the CLI keeps
   building and working.
4. Run `./scripts/test.sh` and `cd core && go test -race ./...` before
   opening a pull request.
5. Format Go with `gofmt`; keep tests hermetic (no public trackers,
   no internet, loopback fixtures and fakes only).
6. Never commit generated builds, `.mygo-keys/`, certificates, private
   keys, tokens or user data.
7. Describe what you tested and on which platform. UI changes should note
   whether they were checked in a packaged build, since headless tester
   tests do not cover native window/tray behavior.
8. By contributing you agree your changes are licensed under
   AGPL-3.0-or-later.
