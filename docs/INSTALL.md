
# Install Guide

iris installs everything it needs for offline play into its own folder and keeps runtime data separate from any other OpenWatch installation. It works with `mygame.exe`, `Overwatch.exe`, or any compatible Overwatch 1.74 client executable name.

## Option A: Installer (recommended)

1. Download `iris-Setup-<version>.exe` from the latest Release.
2. Run it (per-user, no admin required; Windows 10 x64+). Default folder: `%USERPROFILE%\Documents\Overwatch\iris` (changeable in the directory page or with `/DIR=...`). It adds Start Menu entries and an optional Desktop shortcut, installs no drivers or services, and does not launch iris automatically.
3. There is no game-executable wizard page. On first launch, iris auto-detects `mygame.exe` / `Overwatch.exe`; change it later with `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"` or by editing `game_path` in `config.json`.
4. Launch **iris** from the Start Menu (or install folder). The window is a compact dark OpenWatch-launcher-inspired GUI with a **purple** accent and three sidebar tabs: **Play** (offline), **Live Game** (remote server replays), and **Replays** (the Replay Library with **Library** and **Settings** sub-tabs). On the **Play** tab click **Play Offline**; on first use it prepares the OpenWatch client profile and data cache/collision from your own Overwatch 1.74 install (a few minutes, ~1 GB, one-time), then starts the game and auto-injects the bundled replay editor overlay. Press **Insert** in game to open/close the editor controls. The overlay adds a **H** hotkey to hide/show the bottom seek bar, a Camera FOV minimum of **10°**, collapsible ReShade-style Visuals groups with header checkboxes, **LOG MODE (flat log-like)** in Looks / Visual Presets (session-only toggle: snapshots current post settings, enables Post-processing, applies a flat LOG-like grade; unchecking restores the previous settings), SSAO **Protect bright FX from AO** (default on), autofocus controls with an on-screen AF ring + natural refocus/exaggeration, a per-keyframe **Influence** slider (25–200%, default 125%), Dolly completion pose release (returns to the normal player camera; optional Preferences hold), and the five-tab **WORLD** (`WORLD / Environment`) tab for confirmed OW 1.74 map lighting controls (Sun, Sky / Ambient colour, Lighting / Exposure, Fog, Reset Sun/Reset World; no weather table; changes restore automatically when the overlay hides or the replay exits). The launcher itself has no white focus outline when tabbing (Tab/Enter navigation still works). No Python or separate OpenWatch build is required.

For unattended installs / pre-setting the game executable:

```powershell
iris-Setup-<version>.exe /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe" /VERYSILENT
```

`/GAME_EXE=` is accepted as an alias for `/GAMEEXE=` (case-insensitive). `/GAMEEXE=` is used only when `config.json` does not already exist: setup then writes a minimal `config.json` containing `{"game_path":"<path>"}`. Existing `config.json` is never overwritten, including on upgrades. A `config.json` baked into the payload with `release\build_installer.py --game-exe PATH` is copied on a fresh install if present and no `/GAMEEXE=` is given.

### Installation options / Windows compatibility

- Setup is a minimal per-user Inno Setup installer for **Windows 10 x64 or newer** (`MinVersion=10.0`, x64). Low-memory, non-solid compression; no admin rights, drivers, or services; no post-install auto-launch. Installer behavior is unchanged in 1.4.0 (and 1.2.x/1.3.3).
- Uninstall is listed in Apps & features for the current user.
- **If setup has issues on a PC, use the portable zip instead** (`iris-Portable-<version>.zip`); it runs the same payload.
- Requirements to run: Windows 10 x64+ and a lawfully obtained Overwatch 1.74 install (build 104319).

Installed layout:

```text
%USERPROFILE%\Documents\Overwatch\iris\
  iris.exe                   launcher (native C++17, no Python)
  openwatch\                 bundled runtime: openwatch.exe, openwatch.dll, data\, licenses
  overlay\                     bundled replay editor overlay (ow2_overlay.dll + NOTICE.txt + MSVC runtime DLLs); Insert toggles menu
  config.json                optional: minimal from /GAMEEXE= or payload --game-exe; otherwise created on first run
  state\                     OpenWatch state: profile, local\replays (offline store), cache, collision
  data\replays\              Replay Library: one folder per demo (<match-id>\replay.prp + manifest.json + meta.json + optional raw\)
  logs\                      launcher / OpenWatch logs, overlay-inject.log
```

Uninstalling removes the app files; `config.json`, `state\`, `data\`, and `logs\` are preserved. See the Releases page for version notes.

## Game executable resolution

| Source | Behaviour |
| --- | --- |
| `config.json` `game_path` | Explicit path to the game executable; used for OpenWatch play/prepare, status, capture, attach, scan, harvest, and conflict checks. |
| Installer CLI | `/GAMEEXE=PATH` (alias `/GAME_EXE=`, case-insensitive) writes a minimal `config.json` with `game_path` only when no `config.json` exists; existing config is never overwritten. There is no game-executable wizard page. |
| Auto-detect (default) | If `game_path` is unset or empty, the launcher searches common Overwatch install locations (`C:\Overwatch\_retail_`, `C:\Program Files (x86)\Overwatch\_retail_`, `C:\Program Files\Overwatch\_retail_`), matching case-insensitive `mygame.exe` / `Overwatch.exe`. The detected path is saved to `config.json`; a clear message is shown if no game is found. |
| Launcher CLI | `iris.exe --set-game PATH` verifies `PATH` exists and saves `game_path`; a one-run `--game PATH` override is accepted by `--status`, `--print-play-command`, `--scan-live`, `--harvest-live`, `--capture-once`, `--prepare`, `--inject-overlay`, `--inject-full-suite`, and the GUI. |

The process name and module for status, capture, attach, scan, harvest, and "already running" checks are derived from the resolved executable's filename, so no single executable name is assumed.

## Live Game tab: official/remote server replays

1. Play on the OpenWatch server via the official OpenWatchLauncher (for example a server with replay root `http://132.145.201.135:13728/`; through the SSH tunnel the root is `http://127.0.0.1:13728/`).
2. In game, open **Career → Replays** for the match so the row/record (`r/<matchid>/`) is loaded. Pressing **Share** is optional — iris does not need the 6-character code (codes resolve only on the same server and have no HTTP lookup).
3. In iris open **Live Game** → **Scan Live Game**. The scan is read-only and user-triggered only: it searches the running game's memory for `r/<matchid>/` rows, replay root URLs (`http://<server>:13728/`), and the `ReplayController` source, then verifies each candidate manifest over HTTP (`GET <root>r/<match>/manifest.json`; `header.instance_id` must match).
4. Select a replay → **Harvest Replay**. iris performs a headless HTTP fetch of the manifest and **all** chunks, verifies every chunk's SHA-256/size, decodes raw-block zstd, validates the record stream, and writes the library folder `data\replays\<match-id>\replay.prp` + `manifest.json` + `meta.json` with `live_origin` (existing user-edited meta is kept).
5. If any chunk fails (404, timeout, hash/size mismatch, decode error), the stream is incomplete, or you cancel, the harvest aborts, deletes temporary/partial files (including `.partial.prp`), and shows a clear error. A live harvest never leaves a partial export.
6. **Inject iris Full Suite (Live Game)** (Live Game tab) opens a warning modal with the live-game risks (experimental/unsupported, may crash/destabilize the game, may cause false-positive anti-cheat/automated bans or violate server rules; own account/risk); tick **I understand the risks and accept full responsibility** to enable **Inject Anyway** (Cancel/Esc closes without injecting). Auto-injection only happens after Play Offline, never into an already-running game.

Equivalent CLI:

```powershell
iris.exe --scan-live [--pid N] [--game PATH] [--root URL] [--json]
iris.exe --harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] [--timeout SEC]
iris.exe --harvest-match <matchid> --root http://132.145.201.135:13728/ [--out DIR]
```

There is no client-side disk cache of remote replays (the game keeps the stream in `ReplayController` memory; the server keeps its in-memory stream cache). Harvesting over the server's View HTTP route is how you keep a `.prp`. The remote route is paced at 2 MiB/s and retention applies (replays can expire/404), so pin a replay in game if it must stay available. Share codes resolve only on the same server; to send a `.prp` to someone on another server/local offline server, transfer the file or an **Export Bundle…** out-of-band and import it while their server is stopped (Replays → Library → **Add Demo…**, which auto-syncs complete demos into the offline store when stopped; or **Sync Library to Offline Game Now** / CLI `--import` / `--add-to-offline`).

## Replay Library (Replays tab, v1.4.0)

Full details are in `docs\LIBRARY.md`. In brief:

- **Two sub-tabs** - **Library** (title/Replays + Library/Settings sub-tabs + right-aligned **Add Demo…** + clean list/details; no filter chips and no helper line — the list always shows all rows, and each list card shows only the display name + tag pills) and **Settings** (**Automation & Capture**: Auto-harvest local replays, Auto-monitor live capture, Capture Replay, Harvest Local; **Play & Tools**: Open Replays Folder, Play in Editor, **Sync Library to Offline Game Now**; sync note; **Status & Log**).
- **Folder layout** — `data\replays\<match-id>\replay.prp`, `manifest.json` (when available), `meta.json`, optional `raw\`; partials are `replay.partial.prp` + `meta.partial.json` (+ optional `manifest.partial.json`) and never clobber the complete replay. Legacy flat files auto-migrate on first library scan (idempotent, display name preserved; conflicts left untouched, moved entries logged to `migration.log`).
- **Tags** — primary `LIVE` (purple pill = live server only), `IMPORTED` (green pill = saved locally in your iris library / usable offline), `LIVE + IMPORTED` (split purple `LIVE` + green `IMPORTED` pills = both) plus warnings `PARTIAL` / `EXPIRED` (warning/red pills). 1.4.0 renamed the old `OFFLINE` / `LIVE + OFFLINE` tags to `IMPORTED` / `LIVE + IMPORTED`; CLI `--list-replays` tags/JSON use the new names (`tags[]`/`primary_tag` are `LIVE`/`IMPORTED`/`LIVE + IMPORTED`; `availability` adds `imported`, keeping `offline` as a legacy alias). No filter chips or helper line — the list always shows all rows. Verified live-only entries from the current Live Game scan are virtual (nothing on disk until harvested). Three locations still exist internally (live server, iris library, offline OpenWatch store) but you only see LIVE / IMPORTED tags.
- **Auto-sync** — complete library demos auto-import into the offline Play Offline store (`state\local\replays\index.json`) before Play Offline starts and when the server is stopped after add/harvest, so they appear in Career → Replays; partials are skipped and existing store entries not in the library are preserved. No Add/Remove Offline Game buttons in the UI; **Settings → Sync Library to Offline Game Now** runs the sync on demand (close Play Offline first).
- **Library details** — all metadata lives in the details pane: Name, Date (local time; stored as `happened_at` UTC) editor, source, duration, size, partial flag, library path, offline status, and live origin (live-only rows show duration/chunks there too). Actions: **Save Details**, **Export Bundle…**, **Delete Library Copy** / **Delete Partial**, **Check Live** / **Harvest Replay** for live rows. **Delete Library Copy** removes the library copy **and** its offline-store copy when Play Offline/server is stopped (otherwise it refuses with `Delete refused: close Play Offline/game first.`); **Delete Partial** keeps the complete sibling.
- **In-game overlay selector** — the overlay's **REPLAYS - Demo Library** list scans the iris Replay Library (`<library>\<match-id>\replay.prp` + `meta.json` top-level `name`) and lists entries with `source = Iris` and a friendly `[Iris] <name>` label (read-only; partials/missing meta skipped gracefully; optional **Iris Library** source filter; old `Documents\demos`/`ReplayArchive` scanning remains). Library root: `IRIS_LIBRARY_DIR` (passed by the launcher to the game/overlay), else `IRIS_HOME\data\replays`, else `%USERPROFILE%\Documents\Overwatch\iris\data\replays`.
- **Add Demo…** — opens the **Add Demo to Library** modal (**Add .prp Files…** multi-select, **Add Demo Folder…**, **Cancel**; note `Library demos sync automatically into Play Offline when the server is stopped.`) and uses modern Windows Explorer-style Common Item Dialogs (`IFileOpenDialog` / `IFileDialog`: `Choose replay .prp files` multi-select, `Choose demo folder` with `FOS_PICKFOLDERS`) + drag/drop: loose `.prp` or demo folder (`replay.prp` + `meta.json`/`manifest.json`, `<Name>.prp` + `<Name>.meta.json`, or an exported bundle); name override → meta → folder → filename stem → `Replay <id8>`; match id meta/manifest → header `instance_id` → filename (if a match id) → deterministic SHA-256 local id for zero-ID native files; date override → meta → manifest generated → file mtime; strict validation rejects partial/invalid; copies into the library as `IMPORTED` (`source: "manual"`); complete demos auto-sync to the offline store; identical duplicates are not recopied (name/date override applies to existing meta, live_origin preserved); different content for an existing match id is refused without overwriting.
- **Meta** — `meta.json` keeps the 1.1.0 fields (`version`, `match_id`, `name`, `happened_at` UTC, `source`, `duration_s`, optional `map`/`mode`, `updated_utc`) and adds `live_origin: {root, match_id, last_seen_utc, status}` (`status`: `live` / `expired`; probe errors keep the last known status) for live HTTP replays; Add Demo writes `source: "manual"`, unknown fields are preserved on save.
- **Export Bundle…** — modern Explorer-style folder picker (`IFileOpenDialog` `FOS_PICKFOLDERS`, `Choose folder to export bundle into`) and `<dest>\<Sanitized Name>\<Sanitized Name>.prp` + `meta.json` (complete library replays only; bundle meta clears `live_origin`/`manifest_path`, sets `partial: false`).

```powershell
$it = "$env:USERPROFILE\Documents\Overwatch\iris\iris.exe"
& $it --list-replays --json
& $it --set-replay-meta <matchid> --name "Finals" --date "2027-01-01 21:13"
& $it --add-demo "C:\path\to\demo-folder" --import
& $it --add-to-offline <matchid>
& $it --export-bundle <matchid> --dest "C:\path\to\bundles"
& $it --check-live <matchid> [--root URL] [--timeout MS]
& $it --remove-from-offline <matchid>
& $it --delete-replay <matchid>
```

Offline selftest: **104 checks** total on the rebuilt 1.4.0 launcher (library checks above plus auto-sync, delete-demo, 1.3.3 pill/list/overlay-selector checks, and 1.4.0 `IMPORTED` / `LIVE + IMPORTED` tag checks; run `iris.exe --selftest --fixture <ReplayArchive>`). The final dev run passed **96/104** while the user's live `openwatch.exe` was running because the 8 sync/delete checks are process-gated on no running OpenWatch — run with Play Offline/OpenWatch stopped for the full pass (the 1.3.3 launcher passed 104/104). Engine tests: `camera_test` 242/242, `adapter_test` 42/42, DOF/SSAO harness 67/67.

## Live-game injection warning

**Injecting `iris Full Suite` into a live OpenWatch / official server session is experimental and unsupported. It may not work fully, may crash, freeze or destabilize the game (losing match progress), and may trigger false-positive anti-cheat detections, automated bans, or violate server rules. Only proceed on your own account and at your own risk; prefer Play Offline or a private test environment.**

The **Live Game** tab's **Inject iris Full Suite (Live Game)** button opens the warning modal (checkbox + **Inject Anyway**; Cancel/Esc cancels without injecting); confirmed attempts log `risk=accepted` to `logs\overlay-inject.log`. CLI live full-suite injection requires the risk flag:

```powershell
iris.exe --inject-full-suite --game "C:\Overwatch\_retail_\Overwatch.exe" --accept-injection-risk
```

Without `--accept-injection-risk` it refuses with warnings and exit 2. `--inject-overlay` remains explicit automation (live use unsupported/risky):

```powershell
iris.exe --inject-overlay --game "C:\Overwatch\_retail_\Overwatch.exe"
```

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

`release\build_installer.py` assembles the minimal runtime payload (`src\release\prepare_payload.py`: `iris.exe`, `openwatch.exe`, `openwatch.dll`, `data\*.json|csv`, licenses, and the required bundled `overlay\ow2_overlay.dll` + `NOTICE.txt` + MSVC runtime DLLs), compiles `release\iris.iss` with Inno Setup (auto-downloaded to `tools\innosetup` if missing), writes SHA-256 checksums and a portable zip. `--game-exe PATH` is passed through to `prepare_payload.py --game-exe PATH`, which writes `game_path` into the payload's `config.json`; the installer copies that payload config on a fresh install (unless `/GAMEEXE=` is given) and uninstall preserves it. The prebuilt `overlay\ow2_overlay.dll` is tracked in the repository; no overlay rebuild is needed to build a release.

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

All ports are configurable under `openwatch_ports` in `config.json`. Play Offline only refuses if the resolved game executable or another `openwatch.exe` is already running. Offline-store sync (**Sync Library to Offline Game Now**) and the store-removal part of **Delete Library Copy** also refuse/ask to close Play Offline while `openwatch.exe` is running.

## Releases after new commits

`.github\workflows\release.yml` runs on pushes to `main`, `v*` tags, and manual dispatch: it rebuilds the launcher and OpenWatch from source, checks the release tag/version against existing releases, and publishes a new Release with the installer, portable zip, manifest and checksums (current version in `release\VERSION`: `1.4.0`). See `release\README.md` for build details.
