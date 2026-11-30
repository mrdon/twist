# Release Process

Releases are built by GitHub Actions (`.github/workflows/release.yml`) when a
`v*` tag is pushed:

```bash
git tag v0.2.0
git push origin v0.2.0
```

The workflow:

1. **test**: runs the test suite.
2. **goreleaser**: cross-compiles the binaries, then creates the GitHub release
   with archives, single-file binaries, and `checksums.txt`
   (config: `.goreleaser.yaml`).
3. **dmg / msi**: download the binaries from that release, package them, and
   attach the result to the same release.
4. **flatpak / flatpak-deploy**: build a GPG-signed flatpak repo from the Linux
   binary and publish it to GitHub Pages at https://mrdon.github.io/twist/.
   Existing installs get the new version with `flatpak update`.

## What Gets Built

| Platform | Assets |
|---|---|
| Linux (amd64, arm64) | `twist_Linux_x86_64`, `twist_Linux_arm64`, matching `.tar.gz`; Flatpak (x86_64) on Pages |
| macOS (universal) | `twist_Darwin_universal`, `.tar.gz`, and `twist_Darwin_universal.dmg` |
| Windows (amd64) | `twist_Windows_x86_64.exe`, `.zip`, and `twist_Windows_x86_64.msi` |

Packaging sources live in `packaging/`:

- `packaging/macos/README.txt` is included in the `.dmg` (built with `hdiutil` on a macOS runner).
- `packaging/windows/twist.wxs` is the WiX v5 installer, which installs to
  Program Files and adds twist to the system `PATH`.
- `packaging/flatpak/io.github.mrdon.twist.yml` wraps the static Linux binary
  on the freedesktop runtime with network access only. `build-repo.sh` builds
  the signed repo plus `twist.flatpakref`. The repo is signed with the key in
  `repo-key.gpg`; the private half is the `FLATPAK_GPG_PRIVATE_KEY` secret, and
  the key ID is set in `release.yml`. Replacing the key breaks updates for
  existing installs, so keep it.
  `setup-pages.sh` is the one-time GitHub setup (secret, Pages, deploy rules).

Nothing is code-signed or notarized. macOS users clear the quarantine flag once,
and Windows SmartScreen may ask for confirmation.

## Rebuilding Packages

If a packaging job fails, fix it and rerun just the packaging for an existing
release from the Actions tab: run **Release** with the tag as input. That skips
the tests and GoReleaser and rebuilds the `.dmg`, `.msi`, and the flatpak repo.

## Local Builds

```bash
make build          # bin/twist with dev version info
make build-all      # snapshot of all platforms into dist/ (needs goreleaser)
make release-check  # validate .goreleaser.yaml
```

Version info is set via ldflags
(`-X main.version=... -X main.commit=... -X main.date=...`) and shown by
`twist --version`.
