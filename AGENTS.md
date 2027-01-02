# Agent Guide — Intunja

This file tells coding agents how to work in this repository. Follow it for
every change.

## Project facts

- Intunja is a native desktop and terminal BitTorrent client in pure Go.
- Desktop UI: MyGo (`github.com/egoist/mygo/ui`). No HTML, CSS, JavaScript,
  WebView, Electron, Tauri or React. No frontend build step.
- Root module: `github.com/mindsgn-studio/intunja` (Go 1.27.3 pinned in
  `go.mod`). Nested module: `core/` (Go 1.25.4) — the engine and terminal UI.
- `core/` must stay independent of root packages. The CLI must keep working.
- Key packages: `internal/settings` (settings store), `internal/downloads`
  (queue and manager), `internal/desktop` (UI, platform services, app
  lifecycle), `resources/` (embedded brand assets), `cmd/desktop` (entry).
- Icon source of truth is `resources/logo.svg`. MyGo needs PNG icons, so
  `resources/icon.png` (1024×1024) and `resources/tray.png` (32×32) are
  rendered from the SVG. Re-render both when the SVG changes.

## Feature workflow (required for every feature)

Do these steps in order:

1. `git checkout main && git pull origin main`
2. Create a feature branch: `git checkout -b feat/<short-name>`
3. Write unit tests first. Make sure they fail for the missing feature.
4. Write end-to-end tests (for the desktop UI, drive the headless MyGo tester
   `ui.NewTester`; for the engine/manager, use local loopback peers and temp
   directories).
5. Implement the feature.
6. Update `CHANGELOG.md`: add a `## [X.Y.Z] - YYYY-MM-DD` section for the
   version this change will bump to, with `Added` and/or `Fixed` bullets
   describing the change (see Versioning). Never bump the version without
   this section — release builds fail at upload without release notes.
7. Run the tests until they pass.
8. Bump the version in `mygo.json` as described under Versioning.
9. Commit with a clear message, then push the branch.

Never skip or weaken tests to make them pass. Never depend on the internet,
public trackers or real user data in tests.

## Versioning (required for every fix and feature)

Update `mygo.json` `version` and `CHANGELOG.md` for every fix or feature
before committing. Use Semantic Versioning (`MAJOR.MINOR.PATCH`):

- Fix, correction or internal maintenance: increment `PATCH` (`1.0.0` →
  `1.0.1`).
- New feature or user-visible capability: increment `MINOR` and reset `PATCH`
  to zero (`1.0.1` → `1.1.0`).
- Breaking change: increment `MAJOR` and reset `MINOR` and `PATCH` to zero
  (`1.1.0` → `2.0.0`).

Every version bump must ship with a matching `CHANGELOG.md` section headed
`## [X.Y.Z] - YYYY-MM-DD` (the new version, today's date) containing
`Added` and/or `Fixed` bullets for the change, in the same commit as the
bump. This is required, not optional: `mygo build -upload` fails the
release (`CHANGELOG.md has no notes for X.Y.Z`) when the section is
missing, leaving an empty draft release behind.

Do not edit `cmd/desktop/main.go` version (`dev`); MyGo supplies the packaged
version from `mygo.json` or the release tag. Release tags must be
`desktop-vX.Y.Z` and match `mygo.json` `version` exactly. Include the version
bump in the same commit as the change.

## Go best practices

- Format with `gofmt`; `go vet` and `go tool mygo vet` must pass.
- Prefer small, focused packages and functions. Keep dependencies one-way:
  `cmd/desktop → internal/desktop → internal/downloads → core/engine`.
- Return errors to the caller; wrap them with context (`fmt.Errorf("...: %w", err)`).
  Do not panic on user input or I/O errors.
- Handle every error. Log or show user-facing messages where appropriate.
- Use `context` for cancellation and timeouts on long operations.
- Make concurrency explicit. Share state only with mutexes, channels or
  atomics. Avoid holding locks across I/O or UI updates. Run long work in
  goroutines and post UI updates back to the UI thread (`Window.Update`).
- Keep tests hermetic: `t.TempDir()`, loopback-only torrent clients, fake
  `Platform` and `UpdateService`. Run core tests with `-race`.
- Use meaningful names. Add doc comments on exported identifiers.
- Avoid unnecessary allocations in hot paths. Reuse slices and buffers where
  it helps.
- Keep functions testable: put OS access behind interfaces (`Platform`,
  `UpdateService`) and pure logic in helpers.
- Do not add a dependency unless the project already uses it or the feature
  clearly needs it.

## UI/UX best practices

### Visual hierarchy

- Make the primary action obvious. Use one primary button per area.
- Group related controls. Use clear headings, spacing and dividers.
- Use the theme tokens below. Do not hard-code colors in views.
- Keep text readable: body text 13–15 px, headings 17–20 px, muted text only
  for secondary information.

### Desktop layout

- Use a persistent sidebar for primary navigation.
- Use a top toolbar for contextual actions.
- Use tables and split views when appropriate.
- Support keyboard shortcuts.
- Support drag-and-drop where it makes sense.
- Avoid excessively large buttons and unnecessary whitespace.
- Make good use of available screen space.

### Window sizes

Support these sizes:

| Size | Layout |
|---|---|
| 1280 × 720 | minimum practical working layout |
| 1440 × 900 | comfortable desktop layout |
| 1920 × 1080 | expanded layout |
| Ultrawide | additional columns and workspace |

### Navigation and interaction

Support both mouse and keyboard.

| Feature | Best practice |
|---|---|
| Navigation | Persistent sidebar |
| Search | Global search shortcut |
| Save | Cmd/Ctrl + S |
| Close dialog | Esc |
| New item | Cmd/Ctrl + N |
| Delete | Confirmation for destructive actions |
| Context menu | Right-click support |
| Selection | Keyboard and mouse |
| Forms | Logical tab order |

On macOS use Cmd. On Windows and Linux use Ctrl.

Also consider:

- Resizable sidebars.
- Remembering window dimensions.
- Remembering the last opened workspace.
- Multi-window support when it is useful.
- Native file pickers.
- Native notifications.

### Native desktop experience

| Feature | Recommendation |
|---|---|
| Window controls | Native minimize, maximize, close |
| File access | Native file dialogs |
| Clipboard | System clipboard integration |
| Notifications | Native OS notifications |
| Updates | Automatic update mechanism |
| Menus | Native application menus |
| System tray | Optional background functionality |
| Startup | User-controlled launch at login |
| Deep links | Register application URL schemes |
| Multi-monitor | Remember window placement |

### Performance

- Fast initial startup.
- Avoid blocking the main or UI thread.
- Lazy-load expensive features.
- Paginate large datasets.
- Use virtualized lists for large tables.
- Process large files in background workers.
- Avoid unnecessary polling.
- Monitor memory leaks.
- Cache expensive computations appropriately.

### Accessibility

- Keyboard navigation throughout the application.
- Visible focus indicators.
- Screen-reader labels on controls, images and lists.
- Proper text contrast.
- Scalable typography.
- Reduced-motion support.
- Meaningful error messages.
- Never rely on color alone.

### Application states

Every screen and feature must handle more than the success state:

| State | When | Example message |
|---|---|---|
| Loading | Work is in progress | Loading your data... |
| Empty | There is nothing yet | No records found. Create your first record. |
| Error | Work failed | Something went wrong. Try again. |
| Success | Work completed | Your changes have been saved. |

Also handle:

- Unsaved changes.
- Offline mode.
- Permission denied.
- Partial failure.
- Background processing.
- Interrupted operations.

## Color scheme

Use these tokens for the light and dark themes. Do not invent new colors for
standard surfaces, text or borders.

| Token | Light | Dark |
|---|---|---|
| background | `#F4F7FF` | `#091540` |
| surface | `#FFFFFF` | `#101D4A` |
| surfaceSecondary | `#EAF0FF` | `#172653` |
| primary | `#1B2CC1` | `#7692FF` |
| secondary | `#7692FF` | `#ABD2FA` |
| text | `#091540` | `#FFFFFF` |
| textSecondary | `#536487` | `#ABD2FA` |
| border | `#DCE5FA` | `#293B70` |
| accent | `#ABD2FA` | `#1B2CC1` |

Keep the logo readable on the surface behind it. The logo uses a light
white-to-cyan gradient, so show it on a dark tile.

## Verification

Run the smallest check that covers the change, then the full local check
before a commit when the change is not trivial:

```bash
./scripts/test.sh              # gofmt, go vet, mygo vet, core race, desktop tests
cd core && go test -race ./...
go test ./...
go tool mygo vet
```

For UI changes, verify layout with headless MyGo tester tests in
`internal/desktop/desktop_test.go`. Native window, tray, updater and login
behavior need a packaged build on a real desktop; state clearly what you
could not verify.

## Git and repository rules

- Never commit keys, certificates, passwords, tokens, `.mygo-keys/`,
  `/build/`, `/dist/`, `.mygo` or user data.
- Keep commits focused on one feature or fix.
- AI agents must not add co-author trailers or "Generated with" footers to
  commits. Write the commit message only.
- Do not push to `main` directly during feature work; push the feature
  branch.
- Do not add generated build output.
- Keep the desktop UI native to MyGo and keep `core/` self-contained.
