
# Release / Installer Build

Builds the Windows installer, portable zip, payload manifest, fingerprints, checksums and release
notes for iris. The current version is stored in `VERSION` / `release\VERSION`; release notes are
generated from the actual build outputs, so exact sizes and hashes live in `release\dist\` (and in
the GitHub Release assets), never hardcoded in documentation.

## Authoritative build path

This is the single supported path for release artifacts:

1. **Launcher** - build `bin\iris.exe` from the rebranded public source on Windows with Visual
   Studio 2022 Build Tools (`cmd /c src\launcher\build.bat`, which compiles with `/Brepro`), test
   it, and commit it. `bin\iris.exe` is tracked in the repository. **CI packages this committed,
   reviewed binary as-is; it does not rebuild the launcher with a different runner toolchain.**
2. **OpenWatch** - build `vendor\openwatch\build\openwatch.exe` + `openwatch.dll` from the vendored
   source with the pinned Go toolchain (`Go 1.27.5`, `GOTOOLCHAIN=local`):
   `python src\build\build_openwatch_win.py`. The Go server build is deterministic for the same
   commit and toolchain (`-trimpath`, pinned Go version); the MSVC-built `openwatch.dll` depends on
   the Visual Studio toolchain version installed on the build machine, so byte-identical output is
   guaranteed only on the same toolchain. CI pins the Go version and records artifact hashes.
3. **Payload + installer + archive** - `python release\build_installer.py` cleans `release\dist\`,
   assembles the payload with `src\release\prepare_payload.py`, validates it, writes the license
   page, compiles `release\iris.iss` with Inno Setup 6.7.4 (pinned SHA-256 when downloaded),
   builds the portable zip with fixed timestamps, and writes deterministic metadata. Identical
   inputs produce identical `payload-manifest.json`, `fingerprints.json`, portable zip and
   release notes on the same toolchain (`payload-manifest.json` contains no timestamp and lists
   files in sorted order).
4. **Verify** - `python src\release\verify_release.py --dist release\dist --version <version>`
   checks checksums, manifest/portable-zip consistency, release notes and fingerprints. CI runs the
   same script before upload and against the downloaded GitHub Release assets after upload.

## Prerequisites

- Windows 10 x64 or newer with Visual Studio 2022 Build Tools (Desktop C++), Python 3.12+.
- Go 1.27.5 and Git on `PATH` (to build OpenWatch).
- Inno Setup 6.7.4: `release\build_installer.py` locates it automatically, and downloads/installs
  it into `tools\innosetup` when missing (download is verified against the pinned SHA-256; network
  required on first use).

## Build

```powershell
# 1. Launcher -> bin\iris.exe (authoritative; commit/test before releasing)
cmd /c src\launcher\build.bat

# 2. OpenWatch server + client DLL -> vendor\openwatch\build\
python src\build\build_openwatch_win.py

# 3. Installer + portable zip + metadata -> release\dist\
python release\build_installer.py

# 4. Verify the local release folder
python src\release\verify_release.py --dist release\dist --version <version>
```

### Smoke checks

`python src\release\smoke_check.py --launcher bin\iris.exe --version <version>` (and against the
staged payload launcher with `--expect-openwatch-present`) runs `--help`, `--status` and
`--print-play-command` with `IRIS_HOME` pointed at a temporary directory, so it
never touches real user data. CI runs these checks on the committed launcher and the packaged
payload.

### Game executable argument

The installer is minimal: it has no game-executable wizard page and no JSON scanning/patching code.
By default the launcher auto-detects `mygame.exe` / `Overwatch.exe` on first start, and
`iris.exe --set-game PATH` changes it later. To bake a specific executable into the build:

```powershell
python release\build_installer.py --game-exe "C:\Overwatch\_retail_\Overwatch.exe"
```

This calls `src\release\prepare_payload.py --game-exe ...`, which writes `config.json` with
`game_path` into the payload; the installer copies that payload `config.json` on a fresh install
when present and no `/GAMEEXE=` is given, and uninstall preserves it. At install time
`/GAMEEXE=<path>` (alias `/GAME_EXE=`, case-insensitive) writes a minimal `config.json` containing
`{"game_path":"<path>"}` only when no `config.json` already exists, e.g. for silent installs:

```powershell
iris-Setup-<version>.exe /VERYSILENT /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"
```

Existing `config.json` is never overwritten, including on upgrades. The installer performs no
post-install auto-launch. Minimal installer behavior is unchanged: no game-executable wizard page,
no admin/drivers/services, `/GAMEEXE=` writes a minimal `config.json` only when none exists.

## Options

| Option | Meaning |
| --- | --- |
| `--version X` | Version string (default: `VERSION` / `release\VERSION`) |
| `--game-exe PATH` | Bake `game_path` into the payload `config.json` (copied on fresh install; preserved by uninstall) |
| `--payload-dir DIR` | Use an already assembled payload |
| `--staging-dir DIR` / `--dist-dir DIR` | Override staging / output folders (`dist` is cleaned before each build) |
| `--keep-staging` | Build/validate a fresh payload in a temp sibling, then preserve any existing `<staging>\payload` as `payload.keep`/`payload.keep-2` before installing the new payload; failed builds leave the old tree untouched |
| `--no-portable` / `--no-installer` | Skip the portable zip / Inno Setup build (checksums/notes only list built assets) |
| `--iscc PATH` / `--inno-dir DIR` | Explicit Inno Setup compiler or install directory |
| `--ensure-inno` | Locate or install Inno Setup only (does not build artifacts) |

## Outputs (`release\dist\`)

- `iris-Setup-<version>.exe` - minimal per-user Inno Setup installer (Windows 10 x64+, no admin, no
  drivers or services, no post-install auto-launch; low-memory non-solid compression). Installs into
  `%USERPROFILE%\Documents\Overwatch\iris` by default (or a custom `/DIR=`); Start Menu entries +
  optional Desktop shortcut; uninstall keeps `config.json`, `state\`, `data\`, `logs\`. `/GAMEEXE=`
  and payload `config.json` always land at `<install dir>\config.json` beside the launcher, which
  the launcher reads when no home env override is set (so custom installs keep the supplied path;
  upgrades never overwrite config). If setup has issues on a PC, the portable zip is the alternative.
- `iris-Portable-<version>.zip` - same payload at the archive root (unzip anywhere, run `iris.exe`).
- `payload-manifest.json` - deterministic SHA-256 and size of every payload file (no timestamp).
- `fingerprints.json` - machine-readable sizes and SHA-256 of the payload components and final
  release artifacts, emitted by `build_installer.py` from the actual outputs.
- `RELEASE_NOTES.md` - generated release notes (What's-new, new-machine instructions, payload/build
  summary computed from the actual build, and checksums).
- `SHA256SUMS.txt` - checksums for the installer, portable zip, payload manifest,
  `fingerprints.json` and `RELEASE_NOTES.md`.

## Payload contents

`iris.exe`, `openwatch\openwatch.exe`, `openwatch\openwatch.dll`, `openwatch\data\` (32 JSON/CSV
files), `openwatch\LICENSE`, `openwatch\NOTICE`, `openwatch\CREDITS.md`, `openwatch\LICENSES\*`, and
the bundled replay editor overlay `overlay\ow2_overlay.dll` (+ `overlay\NOTICE.txt`, which carries the
Dear ImGui MIT and MinHook BSD-2 notices and the Microsoft redistributable notice for the app-local
MSVC runtime DLLs `overlay\msvcp140.dll`, `overlay\vcruntime140.dll`, `overlay\vcruntime140_1.dll`).
The overlay DLL and MSVC runtime DLLs are required: `prepare_payload.py` fails clearly if any is
missing, records them in `payload-manifest.json`, and payload validation allows only `ow2_overlay.dll`,
`NOTICE.txt`, `msvcp140.dll`, `vcruntime140.dll`, and `vcruntime140_1.dll` under `overlay\`.
Assembled and external (`--payload-dir`) payloads are validated against the same required-file
set (launcher, OpenWatch exe/dll/data schemas/licenses/CREDITS, and all five overlay files),
so an incomplete external payload is rejected before packaging. No Python
runtime, source, state, replays, logs, or user config (unless `--game-exe`/`--write-config` was
requested; a payload `config.json` is copied on fresh installs and preserved by uninstall) is
bundled. Project code is covered by the repository `LICENSE`; OpenWatch and overlay third-party
notices are included in the payload and on the installer license page (which names the actual
release version).

## CI Release

`.github\workflows\release.yml` runs on pushes to `main`, `v*` tags, and `workflow_dispatch`:

- **Plan** validates `VERSION` / `release\VERSION` / tag agreement, derives the prerelease flag from
  the version suffix in every trigger path, resolves create/update/skip and keys concurrency by
  tag/version.
- **Build** packages the committed `bin\iris.exe`, builds OpenWatch with the pinned Go toolchain,
  runs launcher/portable smoke checks, builds the installer/portable/metadata, verifies the local
  dist, and uploads workflow artifacts.
- **Publish** (protected `release` environment, write permission only here) cleans stale release
  assets, publishes or updates the GitHub Release with the installer, portable zip, payload
  manifest, `fingerprints.json`, `RELEASE_NOTES.md` and `SHA256SUMS.txt`, never moves `latest`
  backwards for an older release update, and runs `verify_release.py` against the uploaded assets
  (downloaded back and compared with the built dist).

See `docs\PAYLOAD.md` for payload layout details and `docs\INSTALL.md` for source-build prerequisites.
