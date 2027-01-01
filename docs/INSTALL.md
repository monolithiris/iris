
# Install Guide

iris installs everything it needs for offline play into its own folder and keeps runtime data separate from any other OpenWatch installation. It works with `mygame.exe`, `Overwatch.exe`, or any compatible Overwatch 1.74 client executable name.

## Option A: Installer (recommended)

1. Download `iris-Setup-<version>.exe` from the latest Release.
2. Run it (per-user, no admin required; Windows 10 x64+). Default folder: `%USERPROFILE%\Documents\Overwatch\iris` (changeable in the directory page or with `/DIR=...`). It adds Start Menu entries and an optional Desktop shortcut, installs no drivers or services, and does not launch iris automatically.
3. There is no game-executable wizard page. On first launch, iris auto-detects `mygame.exe` / `Overwatch.exe`; change it later with `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"` or by editing `game_path` in `config.json`.
4. Launch **iris** from the Start Menu (or install folder). The window is a compact dark OpenWatch-launcher-inspired GUI with a **purple** accent and three sidebar tabs: **Play** (offline), **Live Game**, and **Replays**. On the **Play** tab click **Play Offline**; on first use it prepares the OpenWatch client profile for the resolved executable and the data cache/collision from your own Overwatch 1.74 install (a few minutes, ~1 GB, one-time), then starts the game and auto-injects the bundled replay editor overlay. Press **Insert** in game to open/close the editor controls. No Python or separate OpenWatch build is required.

For unattended installs / pre-setting the game executable:

```powershell
iris-Setup-<version>.exe /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe" /VERYSILENT
```

`/GAME_EXE=` is accepted as an alias for `/GAMEEXE=` (case-insensitive). `/GAMEEXE=` is used only when `config.json` does not already exist: setup then writes a minimal `config.json` containing `{"game_path":"<path>"}`. Existing `config.json` is never overwritten, including on upgrades. A `config.json` baked into the payload with `release\build_installer.py --game-exe PATH` is copied on a fresh install if present and no `/GAMEEXE=` is given.

### Installation options / Windows compatibility

- Setup is a minimal per-user Inno Setup installer for **Windows 10 x64 or newer** (`MinVersion=10.0`, x64). Low-memory, non-solid compression; no admin rights, drivers, or services; no post-install auto-launch. Installer behavior is unchanged in 1.1.0.
- Uninstall is listed in Apps & features for the current user.
- **If setup has issues on a PC, use the portable zip instead** (`iris-Portable-<version>.zip`); it runs the same payload.
- Requirements to run: Windows 10 x64+ and a lawfully obtained Overwatch 1.74 install (build 104319).

Installed layout:

```text
%USERPROFILE%\Documents\Overwatch\iris\
  iris.exe                   launcher (native C++17, no Python)
  openwatch\                 bundled runtime: openwatch.exe, openwatch.dll, data\, licenses
  overlay\ow2_overlay.dll    bundled replay editor overlay (+ NOTICE.txt); Insert toggles menu
  config.json                optional: minimal from /GAMEEXE= or payload --game-exe; otherwise created on first run
  state\                     OpenWatch state: profile, local\replays, cache, collision
  data\replays\              captured/exported .prp files (+ <match>.manifest.json sidecars)
  logs\                      launcher / OpenWatch logs, overlay-inject.log
```

Uninstalling removes the app files; `config.json`, `state\`, `data\`, and `logs\` are preserved.

### What's new in 1.1.0

- **Redesigned GUI**: sleek dark OpenWatch-launcher-inspired window (dark title bar, sidebar, cards) with a **purple** accent, custom-drawn rounded buttons/cards/selectable lists, custom title-bar minimize/maximize/close, and sidebar tabs **Play** (offline), **Live Game**, and **Replays**.
- **Live Game tab**: for official/remote OpenWatch servers. Play on OpenWatch through the official launcher, in game open **Career → Replays** (press **Share** optional), then in iris open **Live Game** and click **Scan Live Game** (read-only, user-triggered scan of game memory for `r/<matchid>/` rows, replay root URLs such as `http://<server>:13728/`, and the ReplayController source; manifests are verified over HTTP). Select a replay and click **Harvest Replay** to fetch the manifest + all chunks headlessly over HTTP, verify SHA-256, decode raw-block zstd, and assemble `data\replays\<match>.prp` + sidecar + meta. Scan runs only on click/tab entry; there is no background memory scan while playing.
- **Live Game full-suite injection with risk warnings**: the warning-styled **Inject iris Full Suite (Live Game)** button opens a modal with the experimental/unsupported warnings (may not work fully, may crash/destabilize the game, may cause false-positive anti-cheat/automated bans or violate server rules; own account/risk). **Inject Anyway** is enabled only after ticking **I understand the risks and accept full responsibility**; Cancel/Esc closes without injecting. Confirmed attempts show a Risk row/note and log `risk=accepted`. Auto-injection only happens after **Play Offline**, never into an already-running game. CLI: `iris.exe --inject-full-suite [--pid N] [--game PATH] [--overlay PATH] --accept-injection-risk` (refuses without the flag, exit 2 + warnings); `--inject-overlay` remains explicit automation (live use unsupported/risky).
- **Replay Manager + metadata**: the **Replays** tab is a split view: exported list (display name, local date, duration, size, partial tag) + details pane with editable **Name** and **Happened (local time)** fields (inline editing, Ctrl+A/C/X/V, Enter/Tab/switching fields/clicking elsewhere save, Esc revert, validation), **Save Details**, **Delete Replay** (dark confirm modal; removes `.prp`, `.manifest.json`, `.meta.json` and raw `<match>\` folder; deleting a partial keeps the complete sibling), **Open Folder**, **Play in Editor**, **Import to Offline Server**, local harvest/auto-harvest, Auto-monitor, Capture Replay. Metadata sidecars `<match>.meta.json` / `<match>.partial.meta.json` (`version`, `match_id`, `name`, `happened_at` UTC, `source`, `duration_s`, optional `map`/`mode`, `updated_utc`); defaults `Replay <id8>`, re-harvest never overwrites existing meta. CLI: `--list-replays [--out DIR] [--json]`, `--set-replay-meta <match> [--out DIR] --name NAME --date DATE [--json]`, `--delete-replay <match> [--out DIR]`.
- **Strict live harvest**: live/HTTP harvest requires all chunks. Any 404, timeout, hash/size or decode error, incomplete stream, or cancel aborts the harvest, deletes temporary/partial files (including `.partial.prp`), and shows a clear error. It never leaves a partial live replay export. `--harvest-match` is strict as well (`--deadline S` override).
- **Timeouts**: per-request/per-chunk timeout 10 s; overall timeout is adaptive/configurable via `live_harvest_timeout_s` (default `0` = auto deadline `max(10 s, ceil(total_wire_bytes / 1.5 MiB/s) + 10 s)`: 1.35 MB → 11 s, 30 MB → 30 s, 64 MiB → 53 s, 128 MiB → 96 s) or `--timeout` (`--harvest-live`) / `--deadline` (`--harvest-match`) / a positive value (1..3600). Existing/minimal `config.json` files are auto-upgraded in place with the new key. A fixed 10 s overall limit is too short for large remote replays paced at 2 MiB/s (30 MB has a 14.5 s pace floor; measured official 1.35 MB harvest ≈0.81–0.97 s; local loopback 30 MB ≈0.34 s). Measured timings are in `docs\LAUNCHER.md`.
- **New CLI**: `iris.exe --scan-live [--pid N] [--game PATH] [--root URL] [--json]`, `iris.exe --harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] [--timeout SEC]`, `--list-replays`, `--set-replay-meta`, `--delete-replay`, `--inject-full-suite ... --accept-injection-risk`.
- **Overlay injection**: auto-injection after **Play Offline** (`overlay_enabled` default `true`, `overlay_dll` default `overlay\ow2_overlay.dll`, `overlay_wait_ms` default `60000`) is unchanged and runs only for Play Offline; manual live-game injection uses the Live Game **Inject iris Full Suite (Live Game)** warning modal or CLI (above). Press **Insert** in game for camera/replay editor controls. Overlay third-party notices are in `overlay\NOTICE.txt`. Offline selftest passes 64/64 checks.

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
2. In game, open **Career → Replays** for the match so the row/record (`r/<matchid>/`) is loaded. Pressing **Share** is optional — iris does not need the 6-character code (codes only resolve on the same server and have no HTTP lookup).
3. In iris open **Live Game** → **Scan Live Game**. The scan is read-only and user-triggered only: it searches the running game's memory for `r/<matchid>/` rows, replay root URLs (`http://<server>:13728/`), and the `ReplayController` source, then verifies each candidate manifest over HTTP (`GET <root>r/<match>/manifest.json`; `header.instance_id` must match).
4. Select a replay → **Harvest Replay**. iris performs a headless HTTP fetch of the manifest and **all** chunks, verifies every chunk's SHA-256/size, decodes raw-block zstd, validates the record stream, and writes `data\replays\<match>.prp` + `<match>.manifest.json` sidecar + `<match>.meta.json` (created only if missing; existing user-edited meta is kept).
5. If any chunk fails (404, timeout, hash/size mismatch, decode error), the stream is incomplete, or you cancel, the harvest aborts, deletes temporary/partial files (including `.partial.prp`), and shows a clear error. A live harvest never leaves a partial export.
6. **Inject iris Full Suite (Live Game)** (Live Game tab) opens a warning modal with the live-game risks (experimental/unsupported, may crash/destabilize the game, may cause false-positive anti-cheat/automated bans or violate server rules; own account/risk); tick **I understand the risks and accept full responsibility** to enable **Inject Anyway** (Cancel/Esc closes without injecting). Auto-injection only happens after Play Offline, never into an already-running game.

Equivalent CLI:

```powershell
iris.exe --scan-live [--pid N] [--game PATH] [--root URL] [--json]
iris.exe --harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] [--timeout SEC]
iris.exe --harvest-match <matchid> --root http://132.145.201.135:13728/ [--out DIR]
iris.exe --harvest-match <matchid> --root http://127.0.0.1:13728/ [--out DIR]
```

There is no client-side disk cache of remote replays (the game keeps the stream in `ReplayController` memory; the server keeps its in-memory stream cache). Harvesting over the server's View HTTP route is how you keep a `.prp`. The remote route is paced at 2 MiB/s and retention applies (replays can expire/404), so pin a replay in game if it must stay available. To send a `.prp` to someone on another server/local offline server, transfer the file and import it while their server is stopped (`--import`); native harvested `.prp` files have a zero header match id, so CLI import needs `--match <16hex>-<16hex>` (captured/assembled `.prp` files carry the match id in the header).

## Replay Manager (Replays tab) and metadata

The **Replays** tab is a split view: the exported replay list (display name, local date, duration, size, **partial** tag) and a details pane to edit **Name** and **Happened (local time)** inline (Enter/Tab/clicking elsewhere/Save Details commits; Esc reverts; validation rejects empty names/invalid dates), **Save Details**, **Delete Replay** (dark confirmation modal), **Open Folder**, **Play in Editor**, and **Import to Offline Server**. Metadata is stored in `<match>.meta.json` (or `<match>.partial.meta.json` for partial captures) with `version`, `match_id`, `name`, `happened_at` (UTC), `source`, `duration_s`, optional `map`/`mode`, and `updated_utc`; missing files are created lazily with defaults (`Replay <id8>`, happened time from local-store sidecar/start/end or file mtime) and re-harvest/capture never overwrite an existing meta. Deleting a complete export removes the `.prp`, `.manifest.json`, `.meta.json` and raw `<match>\` folder; deleting a partial keeps any complete sibling.

```powershell
iris.exe --list-replays --json
iris.exe --set-replay-meta <matchid> --name "Finals" --date "2027-01-01 21:13"
iris.exe --delete-replay <matchid>
```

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

`.github\workflows\release.yml` runs on pushes to `main`, `v*` tags, and manual dispatch: it rebuilds the launcher and OpenWatch from source, checks the release tag/version against existing releases, and publishes a new Release with the installer, portable zip, manifest and checksums (current version in `release\VERSION`: `1.1.0`). See `release\README.md` for build details.
