# Building Intunja

## Terminal CLI

```bash
cd core
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=v1.0.0" -o intunja .
./intunja --version
```

Cross-compile with `GOOS`/`GOARCH` for `linux`, `darwin` (amd64, arm64).

## Desktop app

`mygo.json` defines the app (`com.mindsgn.intunja`, version `1.0.0`,
`magnet` URL scheme, `.torrent` association, Windows/Linux metadata, and
the updater public key plus `mindsgn-studio/intunja` release source with
prefix `desktop-v`).

```bash
# Build one target into ./build
./scripts/build.sh -platform linux/amd64

# Build every release target
./scripts/build.sh

# Use a specific output folder / skip installers
./scripts/build.sh -platform windows/amd64 -o dist/desktop -skip-installer

# Or call mygo directly
go tool mygo build -platform "darwin/universal,windows/amd64,windows/arm64,linux/amd64,linux/arm64"
```

Targets: `darwin/amd64`, `darwin/arm64`, `darwin/universal`,
`windows/amd64`, `windows/arm64`, `linux/amd64`, `linux/arm64`.

`mygo build` produces:

- macOS: `.app` bundle and `.dmg` (signing/notarizing requires macOS and
  credentials).
- Windows: app files and `<slug>-setup-<version>-<arch>.exe` (NSIS).
- Linux: binary, `.desktop`, icons, `.deb`, `.rpm`, PKGBUILD,
  `install.sh`, and a tar.gz archive.
- Update archives, delta updates and `update-<platform>.json` when the
  update signing private key is available.

### Update signing key

`mygo.json` embeds the **public** key generated for this repository. A
local private key exists at `.mygo-keys/mygo-update.key` (gitignored). It
was generated with `go tool mygo keygen -o .mygo-keys` and must be moved to
a password manager and copied to the GitHub Actions secret
`MYGO_UPDATER_PRIVATE_KEY`; then delete the local copy.

Without the private key, apps still build, and `mygo build` prints that
update files were not signed. The installed app refuses unsigned or
wrongly signed updates. To rotate keys, run `go tool mygo keygen -o
.mygo-keys -force`, update `updates.publicKey` in `mygo.json`, and replace
the secret; old installs only accept updates signed by their embedded key.

### Local verification performed

`go tool mygo build -platform linux/amd64 -o /tmp/intunja-build` completed
and produced the Linux binary, `.deb`, `.rpm`, tar.gz install script and
`PKGBUILD`. macOS/Windows packaging was not run locally.
