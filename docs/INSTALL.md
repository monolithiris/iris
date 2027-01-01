# Install Guide

iris installs everything it needs for offline play into its own folder and keeps runtime data separate from any other OpenWatch installation. It works with `mygame.exe`, `Overwatch.exe`, or any compatible Overwatch 1.74 client executable name.

## Option A: Installer (recommended)

1. Download `iris-Setup-<version>.exe` from the latest Release.
2. Run it (per-user, no admin required; Windows 10 x64+). Default folder: `%USERPROFILE%\Documents\Overwatch\iris` (changeable in the directory page or with `/DIR=...`). It adds Start Menu entries and an optional Desktop shortcut, installs no drivers or services, and does not launch iris automatically.
3. There is no game-executable wizard page. On first launch, iris auto-detects `mygame.exe` / `Overwatch.exe`; change it later with `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"` or by editing `game_path` in `config.json`.
4. Launch **iris** from the Start Menu (or install folder). Click **Play Offline**; on first use it prepares the OpenWatch client profile for the resolved executable and the data cache/collision from your own Overwatch 1.74 install (a few minutes, ~1 GB, one-time), then starts the game and auto-injects the bundled replay editor overlay. Press **Insert** in game to open/close the editor controls. No Python or separate OpenWatch build is required.

For unattended installs / pre-setting the game executable:

```powershell
iris-Setup-<version>.exe /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe" /VERYSILENT
```

`/GAME_EXE=` is accepted as an alias for `/GAMEEXE=` (case-insensitive). `/GAMEEXE=` is used only when `config.json` does not already exist: setup then writes a minimal `config.json` containing `{"game_path":"<path>"}`. Existing `config.json` is never overwritten, including on upgrades. A `config.json` baked into the payload with `release\build_installer.py --game-exe PATH` is copied on a fresh install if present and no `/GAMEEXE=` is given.

### Installation options / Windows compatibility

- Setup is a minimal per-user Inno Setup installer for **Windows 10 x64 or newer** (`MinVersion=10.0`, x64). Low-memory, non-solid compression; no admin rights, drivers, or services; no post-install auto-launch.
- Uninstall is listed in Apps & features for the current user.
- **If setup has issues on a PC, use the portable zip instead** (`iris-Portable-<version>.zip`); it runs the same payload.
- Requirements to run: Windows 10 x64+ and a lawfully obtained Overwatch 1.74 install (build 104319).

Installed layout:

```text
%USERPROFILE%\Documents\Overwatch\iris\
  iris.exe            launcher (native C++17, no Python)
  openwatch\                 bundled runtime: openwatch.exe, openwatch.dll, data\, licenses
  overlay\ow2_overlay.dll    bundled replay editor overlay (+ NOTICE.txt); Insert toggles menu
  config.json                optional: minimal from /GAMEEXE= or payload --game-exe; otherwise created on first run
  state\                     OpenWatch state: profile, local\replays, cache, collision
  data\replays\              captured/exported .prp files (+ <match>.manifest.json sidecars)
  logs\                      launcher / OpenWatch logs, overlay-inject.log
```

Uninstalling removes the app files; `config.json`, `state\`, `data\`, and `logs\` are preserved.

### What's new in 1.0.1

- **Replay editor overlay**: bundled `overlay\ow2_overlay.dll` is auto-injected after **Play Offline** (`overlay_enabled`, default `true`; `overlay_dll`, default `overlay\ow2_overlay.dll`; `overlay_wait_ms`, default `60000`). Press **Insert** in game for camera/replay editor controls. Manual: `iris.exe --inject-overlay [--pid N] [--game PATH] [--overlay PATH]`; log at `logs\overlay-inject.log`. Disable automatic injection by setting `"overlay_enabled": false` in `config.json`. The overlay uses the standard Microsoft Visual C++ 2015-2022 x64 runtime and Direct3D 11 / D3DCompiler_47 components (normally already present on Windows 10+ with the game); third-party notices are in `overlay\NOTICE.txt`.
- **Headless replay harvest/export**: `iris.exe --harvest-local [--state-dir DIR] [--out DIR] [--force]` exports finished matches from `state\local\replays\index.json` + `.prp` files to `data\replays\<match>.prp` + sidecar without opening the game; `--harvest-match <matchid> [--root URL] [--out DIR]` fetches manifest + chunks over HTTP. GUI adds the **Harvest Local Replays** button and **Auto-harvest local** checkbox (`harvest_local_auto`, default `true`). `--capture-once` and viewer capture remain for live server-streamed replays.
- **Fast local replay loading**: the OpenWatch replay HTTP route no longer throttles loopback to the shared 2 MiB/s limit, so local chunks load near-instantly.
- **Replay list refresh fix**: replay rows refresh when returning to the menu or opening Career > Replays without creating another custom game.

## Game executable resolution

| Source | Behaviour |
| --- | --- |
| `config.json` `game_path` | Explicit path to the game executable; used for OpenWatch play/prepare, status, capture, attach, and conflict checks. |
| Installer CLI | `/GAMEEXE=PATH` (alias `/GAME_EXE=`, case-insensitive) writes a minimal `config.json` with `game_path` only when no `config.json` exists; existing config is never overwritten. There is no game-executable wizard page. |
| Auto-detect (default) | If `game_path` is unset or empty, the launcher searches common Overwatch install locations (`C:\Overwatch\_retail_`, `C:\Program Files (x86)\Overwatch\_retail_`, `C:\Program Files\Overwatch\_retail_`), matching case-insensitive `mygame.exe` / `Overwatch.exe`. The detected path is saved to `config.json`; a clear message is shown if no game is found. |
| Launcher CLI | `iris.exe --set-game PATH` verifies `PATH` exists and saves `game_path`; a one-run `--game PATH` override is accepted by `--status`, `--print-play-command`, `--capture-once`, `--prepare`, and the GUI. |

The process name and module for status, capture, attach, and "already running" checks are derived from the resolved executable's filename, so no single executable name is assumed.

## Option B: Run from a portable zip

Extract `iris-Portable-<version>.zip` and run `iris.exe`. Runtime data still defaults to `%USERPROFILE%\Documents\Overwatch\iris` (override with `IRIS_HOME`). The game executable is auto-detected on first run, or set `game_path` via `config.json` / `--set-game`. The portable zip is also the fallback when setup has issues on a PC.

## Option C: Build from source

Prerequisites: Windows x64, Visual Studio 2022 Build Tools (Desktop C++), Python 3.12+ (build scripts only), Go 1.27.2+ and Git on `PATH`.

```powershell
git clone <repo-url> iris
cd iris

# 1. Launcher -> bin\iris.exe
cmd /c src\launcher\build.bat

# 2. OpenWatch server + client DLL -> vendor\openwatch\build\
python src\build\build_openwatch_win.py

# 3. Self-contained installer + portable zip -> release\dist\
python release\build_installer.py

# Optional: preset the game executable written into the payload's config.json
python release\build_installer.py --game-exe "C:\Overwatch\_retail_\Overwatch.exe"
```

`release\build_installer.py` assembles the minimal runtime payload (`src\release\prepare_payload.py`: `iris.exe`, `openwatch.exe`, `openwatch.dll`, `data\*.json|csv`, licenses, and the required bundled `overlay\ow2_overlay.dll`), compiles `release\iris.iss` with Inno Setup (auto-downloaded to `tools\innosetup` if missing), writes SHA-256 checksums and a portable zip. `--game-exe PATH` is passed through to `prepare_payload.py --game-exe PATH`, which writes `game_path` into the payload's `config.json`; the installer copies that payload config on a fresh install (unless `/GAMEEXE=` is given) and uninstall preserves it. The prebuilt `overlay\ow2_overlay.dll` is tracked in the repository; no overlay rebuild is needed to build a release.

## Isolation checklist

- iris does not modify or replace an existing `OpenWatchLauncher` or `%LOCALAPPDATA%\OpenWatch\PlayerClient`.
- `C:\Overwatch` is only read (except when the game itself runs); the data cache is built into `state\local\cache` + `state\local\collision`.
- Runtime data, profiles, cache, and replays stay in `%USERPROFILE%\Documents\Overwatch\iris`.
- **Play Offline** uses an isolated port set so it can run beside another launcher/tunnel:

| Service | Port | Service | Port |
| --- | ---: | --- | ---: |
| BNet login | `1119` | Lobby | `23724` |
| Relay | `21119` | Game (UDP) | `23730` |
| Sign-on | `23726` | Replays HTTP | `23728` |
| Ingest | `23727` | | |

All ports are configurable under `openwatch_ports` in `config.json`. Play Offline only refuses if the resolved game executable or another `openwatch.exe` is already running.

## Releases after new commits

`.github\workflows\release.yml` runs on pushes to `main`, `v*` tags, and manual dispatch: it rebuilds the launcher and OpenWatch from source, checks the release tag/version against existing releases, and publishes a new Release with the installer, portable zip, manifest and checksums (current version in `release\VERSION`: `1.0.1`). See `release\README.md` for build details.
