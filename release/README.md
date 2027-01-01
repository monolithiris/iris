
# Release / Installer Build

Builds the Windows installer, portable zip, payload manifest and checksums for iris (current version: `1.4.0`).

## Prerequisites

- Windows 10 x64 or newer with Visual Studio 2022 Build Tools (Desktop C++), Python 3.12+.
- Go 1.27.2+ and Git on `PATH` (to build OpenWatch).
- Inno Setup 6: `release\build_installer.py` locates it automatically, and downloads/installs it into `tools\innosetup` when missing (network required on first use).

## Build

```powershell
# 1. Launcher -> bin\iris.exe
cmd /c src\launcher\build.bat

# 2. OpenWatch server + client DLL -> vendor\openwatch\build\
python src\build\build_openwatch_win.py

# 3. Installer + portable zip + checksums -> release\dist\
python release\build_installer.py
```

### Game executable argument

The installer is minimal: it has no game-executable wizard page and no JSON scanning/patching code. By default the launcher auto-detects `mygame.exe` / `Overwatch.exe` on first start, and `iris.exe --set-game PATH` changes it later. To bake a specific executable into the build:

```powershell
python release\build_installer.py --game-exe "C:\Overwatch\_retail_\Overwatch.exe"
```

This calls `src\release\prepare_payload.py --game-exe ...`, which writes `config.json` with `game_path` into the payload; the installer copies that payload `config.json` on a fresh install when present and no `/GAMEEXE=` is given, and uninstall preserves it. At install time `/GAMEEXE=<path>` (alias `/GAME_EXE=`, case-insensitive) writes a minimal `config.json` containing `{"game_path":"<path>"}` only when no `config.json` already exists, e.g. for silent installs:

```powershell
iris-Setup-1.4.0.exe /VERYSILENT /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"
```

Existing `config.json` is never overwritten, including on upgrades. The installer performs no post-install auto-launch. Minimal installer behavior is unchanged in 1.4.0 (and 1.2.x/1.3.3): no game-executable wizard page, no admin/drivers/services, `/GAMEEXE=` writes a minimal `config.json` only when none exists.

## Options

| Option | Meaning |
| --- | --- |
| `--version X` | Version string (default: `VERSION` / `release\VERSION`) |
| `--game-exe PATH` | Bake `game_path` into the payload `config.json` (copied on fresh install; preserved by uninstall) |
| `--payload-dir DIR` | Use an already assembled payload |
| `--staging-dir DIR` / `--dist-dir DIR` | Override staging / output folders |
| `--no-portable` / `--no-installer` | Skip the portable zip / Inno Setup build |
| `--iscc PATH` / `--inno-dir DIR` | Explicit Inno Setup compiler or install directory |
| `--ensure-inno` | Locate or install Inno Setup only (does not build artifacts) |

## Outputs (`release\dist\`)

- `iris-Setup-<version>.exe` — minimal per-user Inno Setup installer (Windows 10 x64+, no admin, no drivers or services, no post-install auto-launch; low-memory non-solid compression). Installs into `%USERPROFILE%\Documents\Overwatch\iris`; Start Menu entries + optional Desktop shortcut; uninstall keeps `config.json`, `state\`, `data\`, `logs\`. If setup has issues on a PC, the portable zip is the alternative.
- `iris-Portable-<version>.zip` — same payload at the archive root (unzip anywhere, run `iris.exe`).
- `payload-manifest.json` — SHA-256 of every payload file.
- `SHA256SUMS.txt` — checksums for the release assets.
- `RELEASE_NOTES.md` — generated release notes (includes the 1.4.0 "What's new" section, new-machine instructions and checksums).

## Payload contents

`iris.exe`, `openwatch\openwatch.exe`, `openwatch\openwatch.dll`, `openwatch\data\` (32 JSON/CSV files), `openwatch\LICENSE`, `openwatch\NOTICE`, `openwatch\LICENSES\*`, and the bundled replay editor overlay `overlay\ow2_overlay.dll` (+ `overlay\NOTICE.txt`, which carries the Dear ImGui MIT and MinHook BSD-2 notices, plus the app-local MSVC runtime DLLs `overlay\msvcp140.dll`, `overlay\vcruntime140.dll`, `overlay\vcruntime140_1.dll`). The overlay DLL and MSVC runtime DLLs are required: `prepare_payload.py` fails clearly if any is missing, records them in `payload-manifest.json`, and payload validation allows only `ow2_overlay.dll`, `NOTICE.txt`, `msvcp140.dll`, `vcruntime140.dll`, and `vcruntime140_1.dll` under `overlay\`. No Python runtime, source, state, replays, logs, or user config (unless `--game-exe`/`--write-config` was requested; a payload `config.json` is copied on fresh installs and preserved by uninstall) is bundled.

The 1.4.0 payload has **46 manifest files, 64,148,885 bytes (61.18 MiB)** + 7,639-byte `payload-manifest.json` (`files: 46`, `total_bytes: 64,148,885`; `release\dist\payload-manifest.json` `file_count: 47` = 64,156,524 bytes) with both `iris.exe` and `overlay\ow2_overlay.dll` rebuilt (launcher: `IMPORTED` / `LIVE + IMPORTED` tags, white focus-outline removal; overlay: FOV 10° minimum, **H** seek-bar toggle, collapsible Visuals with header checkboxes, LOG MODE, autofocus controls + AF cue/natural refocus/exaggeration, SSAO bright-FX protection, per-keyframe influence, Dolly completion pose release, five-tab **WORLD** map-lighting tab). Launcher `iris.exe`: **1,713,664 bytes** (1.63 MiB), SHA-256 `3422e6999d24ec7605ec37d7fb7297532abccf393527b532540297e7622851aa`; overlay `overlay\ow2_overlay.dll`: **11,356,160 bytes** (10.83 MiB), SHA-256 `5b3cfafcce39538284bb1022c7c3b8ca30335ad8f81d0b0b90cc344d05f44a77` (overlay group 5 files 12,093,213 bytes / 11.53 MiB; OpenWatch runtime unchanged at 40 files, 50,342,008 bytes / 48.01 MiB). Selftest: 104 checks total; the final dev run passed 96/104 while the user's live `openwatch.exe` was running because the 8 sync/delete checks are process-gated on no running OpenWatch — run with Play Offline/OpenWatch stopped for the full pass. (Historical 1.3.3: 46 manifest files / `payload-manifest.json` 64,086,933 bytes / 61.12 MiB + 7,639-byte manifest; `release\dist\payload-manifest.json` `file_count: 47` = 64,094,572 bytes; launcher 1,715,200 bytes SHA-256 `a23a634b...c156d`, overlay 11,292,672 bytes SHA-256 `3c0cc2c8...d7ad0989`.)

## CI Release

`.github\workflows\release.yml` runs on pushes to `main`, `v*` tags, and manual `workflow_dispatch`: builds the launcher and OpenWatch from source, checks version/tag against existing releases, builds the installer + portable zip, and publishes or updates the GitHub Release with all assets.
