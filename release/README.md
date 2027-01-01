# Release / Installer Build

Builds the Windows installer, portable zip, payload manifest and checksums for iris (current version: `1.0.1`).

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
iris-Setup-1.0.1.exe /VERYSILENT /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"
```

Existing `config.json` is never overwritten, including on upgrades. The installer performs no post-install auto-launch. Minimal installer behavior is unchanged in 1.0.1: no game-executable wizard page, no admin/drivers/services, `/GAMEEXE=` writes a minimal `config.json` only when none exists.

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

- `iris-Setup-<version>.exe` â€” minimal per-user Inno Setup installer (Windows 10 x64+, no admin, no drivers or services, no post-install auto-launch; low-memory non-solid compression). Installs into `%USERPROFILE%\Documents\Overwatch\iris`; Start Menu entries + optional Desktop shortcut; uninstall keeps `config.json`, `state\`, `data\`, `logs\`. If setup has issues on a PC, the portable zip is the alternative.
- `iris-Portable-<version>.zip` â€” same payload at the archive root (unzip anywhere, run `iris.exe`).
- `payload-manifest.json` â€” SHA-256 of every payload file.
- `SHA256SUMS.txt` â€” checksums for the release assets.
- `RELEASE_NOTES.md` â€” generated release notes (includes the 1.0.1 "What's new" section, new-machine instructions and checksums).

## Payload contents

`iris.exe`, `openwatch\openwatch.exe`, `openwatch\openwatch.dll`, `openwatch\data\` (32 JSON/CSV files), `openwatch\LICENSE`, `openwatch\NOTICE`, `openwatch\LICENSES\*`, and the bundled replay editor overlay `overlay\ow2_overlay.dll` (+ `overlay\NOTICE.txt`, which carries the Dear ImGui MIT and MinHook BSD-2 notices). The overlay DLL is required: `prepare_payload.py` fails clearly if `overlay\ow2_overlay.dll` is missing, records it in `payload-manifest.json`, and payload validation allows only `overlay\ow2_overlay.dll` / `overlay\NOTICE.txt` under `overlay\`. No Python runtime, source, state, replays, logs, or user config (unless `--game-exe`/`--write-config` was requested; a payload `config.json` is copied on fresh installs and preserved by uninstall) is bundled.

1.0.1 payload additions: `overlay\ow2_overlay.dll` (11,261,952 bytes / 10.74 MiB) and `overlay\NOTICE.txt` (4,989 bytes), adding ~10.74 MiB of overlay content (+10.84 MiB total payload growth including the updated launcher). The launcher auto-injects the overlay after Play Offline (`overlay_enabled` default `true`, `overlay_dll` default `overlay\ow2_overlay.dll`), and the release notes document the headless harvest CLI/GUI, fast loopback replay chunks, replay refresh fix, and overlay Insert menu.

## CI Release

`.github\workflows\release.yml` runs on pushes to `main`, `v*` tags, and manual `workflow_dispatch`: builds the launcher and OpenWatch from source, checks version/tag against existing releases, builds the installer + portable zip, and publishes or updates the GitHub Release with all assets.
