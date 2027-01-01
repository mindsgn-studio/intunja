# Releasing

There are two release lines on the same repository:

| Tag | Workflow path | Assets |
|---|---|---|
| `vX.Y.Z` | `release` job | CLI tar.gz archives, `checksums.txt`, Homebrew tap formula update |
| `desktop-vX.Y.Z` | `desktop-*` jobs | macOS `.app`/`.dmg`, Windows setup `.exe`s, Linux `.deb`/`.rpm`/tar.gz/PKGBUILD, signed update archives/manifests, checksums |

`mygo.json` `version` must be bumped and match the tag. The workflow's
prepare job fails if `desktop-vX.Y.Z` does not match `mygo.json`.

## Automated desktop releases on merge to main

Every push to `main` (each merge) runs `.github/workflows/auto-release.yml`.
It compares the `mygo.json` version before and after the push
(`scripts/release-decide.sh`):

- **Version changed and `desktop-v<version>` does not exist yet:** creates
  a draft GitHub release (notes from `CHANGELOG.md`), pushes the tag
  explicitly (draft releases don't create the tag ref), then dispatches
  `release.yml` on that tag to build Windows/macOS/Linux and publish. No
  personal access token is needed: dispatch events are exempt from the rule
  that `GITHUB_TOKEN`-created tags don't trigger workflows. The tag job
  therefore requests both `contents: write` (tag/release) and
  `actions: write` (dispatch); without the latter it fails with
  `403 Resource not accessible by integration`.
- **Version unchanged or tag already exists:** skipped with a notice in the
  workflow summary. Per `AGENTS.md` every fix/feature bumps the version, so
  a merged change that should ship must include its bump.

Manual tagging below still works and is idempotent with automation (an
existing tag is skipped, never recreated). If automation created the tag
but the dispatched run failed (e.g. `MYGO_UPDATER_PRIVATE_KEY` was unset),
set the secret and re-run: Actions → Release → Run workflow, selecting the
`desktop-v<version>` tag. The `release`/`desktop-*` jobs are unchanged.

## Create a tag and GitHub release locally

Use `scripts/github-release.sh` after you commit the version and changelog
changes on `main`. It reads `version` from `mygo.json`, creates the matching
`desktop-vX.Y.Z` tag, and creates the GitHub release with notes from
`CHANGELOG.md`.

```bash
./scripts/github-release.sh --dry-run   # show the plan
./scripts/github-release.sh             # create draft release and push tag
```

The default is a draft release. The pushed tag starts the release workflow,
which builds the assets, uploads them to the existing draft and publishes it.
Use `--publish` to create an already published release, or `--notes-file FILE`
to supply custom release notes. The script needs the GitHub CLI (`gh`) and a
signed-in account (`gh auth login`).

## Desktop release flow

1. Update `version` in `mygo.json` and add the version's section to
   `CHANGELOG.md`. The release notes are extracted from that section.
2. Push a tag `desktop-vX.Y.Z`.
3. `test` and `desktop-test` run formatting, vet, `mygo vet`, and race
   tests.
4. `desktop-prepare` checks the version, extracts notes and creates the
   draft GitHub release `desktop-vX.Y.Z`.
5. `desktop-build` runs three matrix jobs:
   - macOS runner: `darwin/arm64,darwin/amd64`, imports any signing
     certificate/notary credentials, builds `.app`/`.dmg`.
   - Ubuntu runner: `windows/amd64,windows/arm64`, installs NSIS and
     `osslsigncode`, builds signed (when configured) installers.
   - Ubuntu runner: `linux/amd64,linux/arm64`, builds archives and
     distro packages.
   Each job runs `go tool mygo build ... -upload`, which uploads assets
   and signed update files (`update-<platform>.json`, archives, deltas)
   to the draft release.
6. `desktop-publish` downloads all draft assets, writes and uploads
   `checksums.txt`, and publishes the draft.

## Required repository secrets

Update signing (required for desktop release; fail-fast if missing):

- `MYGO_UPDATER_PRIVATE_KEY` — contents of `mygo-update.key` from
  `go tool mygo keygen` (on this machine the local copy is
  `/etc/secrets/intunja.key/mygo-update.key`; also keep it in a secret
  manager). Required in the repository where the workflow runs, including
  for automated releases on merge to main.

macOS signing/notarization (optional; if absent the macOS build is
unsigned/ad-hoc):

- `MACOS_CERTIFICATE` — base64 of the Developer ID Application `.p12`
- `MACOS_CERTIFICATE_PASSWORD`
- `MACOS_SIGNING_IDENTITY` — e.g. `Developer ID Application: Name (TEAMID)`
- `APPLE_ID`, `APPLE_TEAM_ID`, `APPLE_APP_PASSWORD` — notary credentials;
  all three enable notarization when the certificate is imported.

Windows signing (optional; if absent the Windows build is unsigned):

- `WINDOWS_CERTIFICATE` — base64 of the `.pfx`
- `WINDOWS_CERTIFICATE_PASSWORD`

CLI release only:

- `HOMEBREW_TAP_TOKEN` — token allowed to push the tap repository.

No secret values belong in the repository, `mygo.json` or workflow
files. CI writes certificates only to `$RUNNER_TEMP` and patches the
runner's checkout of `mygo.json` from environment variables.

## Before the first release

- Confirm the repository owner. Existing workflows, `mygo.json`
  `updates.github` and the Homebrew formula use
  `mindsgn-studio/intunja`, while the local `origin` remote is
  `git@github.com:mindsgn/intunja.git`. They must match the repository
  where releases are actually published and where update manifests are
  fetched from.
- Set `MYGO_UPDATER_PRIVATE_KEY`. The committed public key in
  `mygo.json` corresponds to the local private key at
  `/etc/secrets/intunja.key/mygo-update.key` (loaded by default by
  `scripts/build-release.sh`; legacy fallback `.mygo-keys/mygo-update.key`).
- Add signing secrets above for trusted macOS/Windows installs.
- Get a signed, notarized macOS build and a signed Windows build checked
  on real machines. These have not been run in this workspace.

## Local release dry run

```bash
./scripts/release.sh desktop-v1.0.0 -platform linux/amd64 -o /tmp/intunja-release
```

The script checks the tag against `mygo.json`, runs `scripts/test.sh`,
and invokes `mygo build` with the version. Add `-upload` with `GH_TOKEN`
and `MYGO_UPDATER_PRIVATE_KEY` set to upload to a draft release, or let
CI do it.
