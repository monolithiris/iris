
![iris](assets/Iris-GitHub.png)

# iris

A lightweight standalone launcher, replay-capture tool, and native replay importer for **Overwatch 1.74 (build 104319)**, **built on [OpenWatch](https://git.bore.rip/OpenWatch/OpenWatch)** — the open-source-available community server/client project.

Play offline with custom games and bots, harvest replays from official/remote OpenWatch servers on the **Live Game** tab, record and capture replays from OpenWatch servers, and import them into your offline library — **one small installer, no Python, no separate OpenWatch build**.

**Windows 10 x64+ · self-contained installer and portable zip · built on OpenWatch · no Python runtime**

---

## What's new in 1.1.0

- **Redesigned iris GUI** — compact dark OpenWatch-launcher-inspired window (dark title bar, sidebar, cards) with a **purple** accent, custom-drawn rounded buttons/cards/selectable lists, custom title-bar minimize/maximize/close, and sidebar tabs **Play** (offline), **Live Game**, and **Replays**.
- **Live Game tab** — harvest replays from official/remote OpenWatch servers: play on OpenWatch via the official launcher, in game open Career → Replays (press Share optional), then in iris open **Live Game** → **Scan Live Game** (read-only scan of game memory for `r/<matchid>/` rows, replay root URLs such as `http://<server>:13728/`, and the ReplayController source; verifies manifests over HTTP) → select a replay → **Harvest Replay** (headless HTTP fetch of the manifest + all chunks, SHA-256 verification, raw-block zstd decode, assembled `.prp` + sidecar + meta in `data\replays`). Scan is user-triggered/tab-entry only; no background memory scan runs while playing.
- **Live Game full-suite injection with risk warnings** — the warning-styled **Inject iris Full Suite (Live Game)** button opens a modal with the experimental/unsupported warnings (may not work fully, may crash/destabilize the game, may trigger false-positive anti-cheat or automated bans / violate server rules; own account/risk). Injection is enabled only after ticking **I understand the risks and accept full responsibility** and clicking **Inject Anyway**; Cancel/Esc closes without injecting. Confirmed attempts show a persistent **Risk** row/note and log `risk=accepted`. Auto-injection only happens after **Play Offline**, never into an already-running game. CLI: `--inject-full-suite [--pid N] [--game PATH] [--overlay PATH] --accept-injection-risk` (refuses without the flag, exit 2 + warnings); `--inject-overlay` remains explicit automation (live use unsupported/risky).
- **Replay Manager + metadata** — the **Replays** tab is a split view: exported list (display name, local date, duration, size, partial tag) + details pane with editable **Name** and **Happened (local time)** fields (inline editing, Ctrl+A/C/X/V, Enter/Tab/switching fields/clicking elsewhere save, Esc revert, validation), **Save Details**, **Delete Replay** (dark confirm modal; removes `.prp`, `.manifest.json`, `.meta.json` and raw `<match>\` folder; deleting a partial keeps the complete sibling), **Open Folder**, **Play in Editor**, **Import to Offline Server**, local harvest/auto-harvest, Auto-monitor, and Capture Replay. Metadata lives in `<match>.meta.json` / `<match>.partial.meta.json` (`version`, `match_id`, `name`, `happened_at` UTC, `source`, `duration_s`, optional `map`/`mode`, `updated_utc`); defaults are `Replay <id8>`, and re-harvest/capture never overwrites existing meta. CLI: `--list-replays [--out DIR] [--json]`, `--set-replay-meta <match> [--out DIR] --name NAME --date DATE [--json]`, `--delete-replay <match> [--out DIR]`.
- **Strict live harvest** — live/HTTP harvest fetches all chunks; if any chunk hits 404, timeout, hash/size or decode error, an incomplete stream, or cancel, it aborts, deletes temporary/partial files (including `.partial.prp`), and shows a clear error. It never leaves a partial live replay export behind. `--harvest-match` is strict too (`--deadline S` overall override).
- **Timeouts** — per-request/per-chunk timeout 10 s; overall timeout is adaptive/configurable (`live_harvest_timeout_s`, default `0` = auto deadline `max(10 s, ceil(total_wire_bytes / 1.5 MiB/s) + 10 s)`, or `--timeout SEC` / a positive value 1..3600). Existing/minimal `config.json` files are auto-upgraded in place with the new key. A fixed 10 s overall limit is far too short for large remote replays paced at 2 MiB/s (30 MB has a 14.5 s pace floor; measured official 1.35 MB ≈0.81–0.97 s; local loopback 30 MB ≈0.34 s). See [docs/LAUNCHER.md](docs/LAUNCHER.md) for measured timings.
- **New CLI** — `--scan-live [--pid N] [--game PATH] [--root URL] [--json]`, `--harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] [--timeout SEC]`, `--list-replays`, `--set-replay-meta`, `--delete-replay`, and `--inject-full-suite ... --accept-injection-risk`.

---

## Features

| Feature | What it does |
| --- | --- |
| **Installer / Releases** | Minimal per-user Inno Setup installer and portable zip published on Releases. Windows 10 x64+, no admin, no drivers or services, no post-install auto-launch. Bundles the launcher, the replay editor overlay, and a minimal OpenWatch runtime (`openwatch.exe`, `openwatch.dll`, `data\`, licenses). No Python, Go, or separate OpenWatch build needed to run. |
| **Play tab (Play Offline)** | Starts the bundled OpenWatch server with the game on an isolated port set: custom games, bots, automatic match recording, and the in-game Replays tab. First run prepares the OpenWatch client profile and data cache from your own game install automatically, then auto-injects the bundled editor overlay (auto-injection runs only for games launched by Play Offline). |
| **Live Game tab** | **Scan Live Game** (read-only, user-triggered) finds remote/streamed replay match ids and replay root URLs in game memory and verifies manifests over HTTP; **Harvest Replay** fetches the full replay headlessly with strict all-chunks verification; **Inject iris Full Suite (Live Game)** opens the risk-warning modal (required checkbox + **Inject Anyway**) for manual injection into an already-running game. |
| **Strict Live Harvest** | Live/HTTP harvest is all-or-nothing: every chunk must download, match size + SHA-256, decode, and validate; any failure or cancel aborts, cleans up temp/partial outputs (including `.partial.prp`), and reports a clear error. |
| **Replay Editor Overlay** | Bundled `overlay\ow2_overlay.dll` adds in-game camera/replay editor controls over Direct3D 11. **Insert** toggles the editor menu. Auto-injected only after Play Offline (`overlay_enabled` default `true`); manual live-game injection uses the Live Game **Inject iris Full Suite (Live Game)** warning modal, or CLI `--inject-full-suite ... --accept-injection-risk` / explicit `--inject-overlay [--pid N] [--game PATH] [--overlay PATH]`; log at `logs\overlay-inject.log`. |
| **Replay Manager / Metadata** | **Replays** tab split view: list (display name, local date, duration, size, partial tag) + details pane to edit Name and Happened (local time) stored as UTC in `<match>.meta.json` (`<match>.partial.meta.json` for partials), Save Details, Delete Replay with confirm modal (partial deletion keeps the complete sibling), and `--list-replays` / `--set-replay-meta` / `--delete-replay` CLI. |
| **Headless Replay Harvest** | Local: exports finished matches from the OpenWatch local replay store (`state\local\replays\index.json` + `.prp`) to `data\replays\<match>.prp` plus sidecar + metadata without launching/playing a replay (no ReplayController or memory scan needed). Automatic local harvest is on by default (`harvest_local_auto`); `--harvest-match` / `--harvest-live` fetch manifest + all chunks over HTTP (strict; `--deadline S` override). |
| **Replays tab / Native Replay Import** | Exported replay list + Replay Manager details, local harvest/auto-harvest, Auto-monitor, Capture Replay, **Open Folder**, **Play in Editor**, **Import to Offline Server** (built-in C++ importer adds `.prp` files to the offline replay store so they appear in Career → Replays; no external runtime required). |
| **Replay Capture** | Attaches read-only to a running Overwatch 1.74 game process (any OpenWatch launcher/server) and exports server-streamed replays to real `.prp` files. |
| **Fast Local Replays** | Local replay chunks served over loopback are no longer capped by the shared 2 MiB/s throttle; replay rows refresh on returning to the menu or opening Career → Replays. |
| **Any Compatible Game Executable** | Works with `mygame.exe`, `Overwatch.exe`, or any compatible Overwatch 1.74 client executable name. The launcher resolves the executable from config or auto-detection; process name and module for status, capture, attach, scan, harvest, and conflict checks follow that executable. |
| **Random Bot Skins** | Hero bots (`.bot`, `.pocket`, `.ally`, custom-game fillers) get seeded random skins and occasional golden weapons. |

Workshop-code importing is planned but not implemented yet.

---

## Built on OpenWatch

iris wraps a vendored, patched **OpenWatch v1.0.8** snapshot (`vendor/openwatch/`) and ships the compiled OpenWatch runtime inside the installer (`openwatch\openwatch.exe`, `openwatch.dll`, `data\`, licenses). OpenWatch provides sign-in, lobby, match simulation, the game client DLL, and the replay store/streaming protocol. All OpenWatch source and license notices are included under `vendor/openwatch/` (OpenWatch Snapshot License 1.0; non-commercial).

---

## What you need on a new machine

| Goal | Download from Releases | Also need | Not needed |
| --- | --- | --- | --- |
| **Just play / harvest / capture replays** (normal user) | **`iris-Setup-<version>.exe`** (recommended) — includes the launcher + complete bundled OpenWatch runtime | Windows 10 x64+ and a lawfully obtained **Overwatch 1.74 (build 104319)** install; game executable is auto-detected on first launch (no game-executable wizard page) | Python, Go, Git, Visual Studio, a separate OpenWatch download or build |
| **No installer / setup fallback** | `iris-Portable-<version>.zip` — same payload, unzip and run `iris.exe` | Same as above | Installer |
| **Build from source / develop** | This repository (clone or source ZIP) | Visual Studio 2022 C++ Build Tools, Python 3.12+ (build scripts only), Go 1.27.2+, Git; Inno Setup auto-downloads | Prebuilt binary |

So on a fresh PC, **the installer from Releases is the only download you need**. Optional: `SHA256SUMS.txt` to verify downloads. After installing, click **Play Offline** once — the first run prepares the OpenWatch client profile and data cache from your game install automatically.

**Installation options / Windows compatibility:** Setup is a minimal per-user Inno Setup installer for **Windows 10 x64 or newer** (`MinVersion=10.0`, x64). It needs no admin rights and installs no drivers or services, and it does not launch iris automatically. If setup has issues on a PC, use the portable zip instead; it runs the same payload.

---

## Game Executable Support

iris is not tied to one process name. It works with `mygame.exe`, `Overwatch.exe`, or any compatible Overwatch 1.74 client executable name; the resolved executable's filename supplies the process/module name used for status, capture, attach, scan, harvest, and conflict checks.

| Setting | Behaviour |
| --- | --- |
| Installer (default) | The installer has no game-executable wizard page. It installs per-user without auto-launching iris; the launcher auto-detects `mygame.exe` / `Overwatch.exe` on first start. |
| Installer command line | `iris-Setup-<version>.exe /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"` (alias `/GAME_EXE=`, case-insensitive; add `/VERYSILENT` for unattended installs). Only when no `config.json` exists yet, setup writes a minimal `config.json` containing `{"game_path":"<path>"}`. Existing `config.json` is never overwritten, including on upgrades. |
| Auto-detect (default) | If `game_path` is unset or empty, the launcher searches common Overwatch install locations (`C:\Overwatch\_retail_`, `C:\Program Files (x86)\Overwatch\_retail_`, `C:\Program Files\Overwatch\_retail_`), matching case-insensitive `mygame.exe` / `Overwatch.exe`. The detected path is saved to `config.json`; a clear message is shown if no game is found. |
| Manual config | Set `"game_path": "C:\\Overwatch\\_retail_\\Overwatch.exe"` (or any compatible client executable path) in `config.json`. |
| Launcher CLI | `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"` verifies the path exists and saves `game_path`; a one-run `--game PATH` override is accepted by `--status`, `--print-play-command`, `--scan-live`, `--harvest-live`, `--capture-once`, `--prepare`, `--inject-overlay`, `--inject-full-suite`, and the GUI (`iris.exe --game PATH`). |

First run uses the resolved executable: if `state\local\client_profile.json` is missing or was prepared for a different executable path, `client prepare --game <resolved>` runs again; the data cache and Play Offline also use the resolved path.

---

## Download / Install

Download the latest **`iris-Setup-<version>.exe`** (or `iris-Portable-<version>.zip`) from the repository's **Releases** page (GitHub Actions builds and publishes a fresh installer after new commits), or build from source below. Setup is a minimal per-user Inno Setup installer: Windows 10 x64+, no drivers or services, no admin rights, no post-install auto-launch; it adds Start Menu entries and an optional Desktop shortcut. If setup has issues on a PC, use the portable zip instead.

| Item | Location |
| --- | --- |
| Install folder / runtime base | `%USERPROFILE%\Documents\Overwatch\iris` (per-user, no admin; override with `IRIS_HOME`) |
| Launcher | `iris.exe` |
| Bundled replay editor overlay | `overlay\ow2_overlay.dll` (+ `overlay\NOTICE.txt`); auto-injected only after Play Offline, **Insert** toggles the menu; manual live-game injection uses the Live Game risk-warning modal (**Inject iris Full Suite (Live Game)**) |
| Bundled OpenWatch runtime | `openwatch\` (`openwatch.exe`, `openwatch.dll`, `data\`, licenses) |
| User data (kept on uninstall/upgrade) | `config.json`, `state\`, `data\replays\`, `logs\` |

Requirements to run: Windows 10 x64+ and a lawfully obtained **Overwatch 1.74** install (build 104319). The bundled overlay uses Direct3D 11 / D3DCompiler_47 (present on Windows 10+) plus app-local MSVC runtime DLLs (`msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll`) bundled in `overlay\` next to `ow2_overlay.dll`.

### First run

1. Launch **iris** from the Start Menu, the optional Desktop shortcut, or the install folder. If auto-detection misses your install, run `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"` (or edit `game_path` in `config.json`).
2. On the **Play** tab, click **Play Offline**. On first use it prepares `state\local\client_profile.json` for the resolved game executable and the OpenWatch data cache/collision from your game install (a few minutes, ~1 GB, one-time), then starts the game and auto-injects the bundled overlay (`logs\overlay-inject.log`).
3. In game, press **Insert** to open the camera/replay editor controls. Use **Capture Replay** for streamed replays, **Harvest Local Replays** for finished local OpenWatch matches, and **Import to Offline Server** to make `.prp` files appear in Career → Replays.

### Live Game tab (official/remote OpenWatch servers)

1. Play on the OpenWatch server through the official OpenWatchLauncher as usual.
2. In game, open **Career → Replays** for the match so its row/record (`r/<matchid>/`) is loaded (pressing **Share** is optional; iris does not need a 6-character code).
3. Open iris → **Live Game** → **Scan Live Game**. The scan is read-only and only runs on this click/tab entry (no background memory scan while playing): it searches game memory for `r/<matchid>/` rows and replay root URLs (e.g. `http://132.145.201.135:13728/`, or `http://127.0.0.1:13728/` through the OpenWatchLauncher SSH tunnel), checks the `ReplayController` source, and verifies candidate manifests over HTTP.
4. Select a replay row → **Harvest Replay**. iris fetches the manifest and **all** chunks over HTTP headlessly, verifies size + SHA-256, decodes raw-block zstd, validates the record stream, and writes `data\replays\<match>.prp` + `<match>.manifest.json` sidecar + `<match>.meta.json` (created only if missing; user-edited meta is never overwritten).
5. **Strict**: if any chunk fails (404, timeout, hash/size mismatch, decode error, incomplete stream) or you cancel, the harvest aborts, deletes temporary/partial files (including `.partial.prp`), and shows a clear error. No partial live export is left behind.
6. **Live-game full-suite injection (experimental, risky):** click **Inject iris Full Suite (Live Game)**. A warning modal lists the risks; tick **I understand the risks and accept full responsibility** to enable **Inject Anyway** (Cancel/Esc closes without injecting). Confirmed injections show a persistent **Risk** row/note and log `risk=accepted`. Auto-injection never happens into an already-running game (auto-inject only after Play Offline).

**Live-game injection disclaimer:** injecting `iris Full Suite` into a live OpenWatch / official server session is experimental and unsupported. It may not work fully, may crash, freeze or destabilize the game (the match in progress or unsaved progress can be lost), and may trigger false-positive anti-cheat detections, automated bans, or violate server rules. Only use it on your own account and at your own risk; prefer Play Offline or a private test environment. CLI equivalent: `iris.exe --inject-full-suite [--pid N] [--game PATH] [--overlay PATH] --accept-injection-risk` (refuses without the flag, exit 2 with warnings; `--inject-overlay` remains explicit automation with live use unsupported/risky).

### Window controls

| Tab / control | Action |
| --- | --- |
| **Play** tab | Offline flow: status card (game, OpenWatch/data pack, replay monitor, overlay, local harvest, results, logs); **Play Offline** prepares data if needed, then starts local OpenWatch + the game on an isolated port set and injects the bundled overlay (becomes **Stop OpenWatch Server** while running; **Preparing…** + **Cancel** during first-run preparation); **Open Replays Folder**. |
| **Live Game** tab | Instruction line (play on OpenWatch, open Career → Replays, Share optional), status card (Game, Replay root, Overlay, optional Risk row), **Scan Live Game** (read-only memory scan + HTTP manifest verification; **Cancel** while scanning), **Inject iris Full Suite (Live Game)** (warning modal: heading + risk bullets, **I understand the risks and accept full responsibility** checkbox enabling **Inject Anyway**; Cancel/Esc closes without injecting), **Open Replays Folder**, live replays list (ready/saved/expired/unreachable; selectable), **Harvest Replay** (strict headless HTTP harvest; **Cancel** while harvesting), **Strict · no partial files** note and progress/error line. |
| **Replays** tab | Replay Manager split view: **Harvest Local Replays** (**Cancel** while running), **Auto-harvest local** (persists `harvest_local_auto`, default `true`), **Auto-monitor** (persists `auto_monitor`, default `false`; on-demand only when off), **Capture Replay** (**Cancel** while capturing); exported list (display name, local date, duration, size, **partial** tag; double-click reveals in Explorer); **Details** pane with editable **Name** and **Happened (local time)** fields (click to edit; Ctrl+A/C/X/V, Shift+arrows/Home/End, Backspace/Delete; Enter/Tab/clicking elsewhere/Save Details commits; Esc reverts; invalid/empty input rejected), **Save Details**, **Delete Replay** (dark confirm modal), **Open Folder** (`data\replays\`), **Play in Editor** (`editor_exe`), **Import to Offline Server** (adds a selected `.prp` to the offline replay store `state\local\replays`; requires OpenWatch stopped), status box. |
| **Window chrome** | Custom-drawn 900x600 resizable dark window: custom title bar (drag, minimize/maximize/close), sidebar tabs **Play** / **Live Game** / **Replays**, purple accent, rounded buttons/cards/selectable lists/checkboxes. |

CLI flags: `--selftest`, `--status`, `--capture-once`, `--fetch-match`, `--harvest-match`, `--harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] [--timeout SEC]`, `--scan-live [--pid N] [--game PATH] [--root URL] [--json]`, `--harvest-local [--state-dir DIR] [--out DIR] [--force]`, `--list-replays [--out DIR] [--json]`, `--set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--json]`, `--delete-replay <match> [--out DIR]`, `--inject-overlay [--pid N] [--game PATH] [--overlay PATH]`, `--inject-full-suite [--pid N] [--game PATH] [--overlay PATH] --accept-injection-risk`, `--import`, `--prepare`, `--print-play-command`, `--set-game`, and the global `--game PATH` override. See [docs/LAUNCHER.md](docs/LAUNCHER.md) and [docs/OVERLAY.md](docs/OVERLAY.md).

### Replay Manager and metadata (`<match>.meta.json`)

Every export can carry a metadata sidecar next to the replay: `<match>.meta.json` for `<match>.prp`, `<match>.partial.meta.json` for `<match>.partial.prp`. Fields: `version` (1), `match_id`, `name`, `happened_at` (UTC ISO-8601 `YYYY-MM-DDTHH:MM:SSZ`), `source` (`local-store` | `http` | `capture` | `imported` | `unknown`), `duration_s`, optional `map`/`mode`, and `updated_utc`. Missing meta files are created lazily with defaults: name `Replay <first8>`; `happened_at` from local-store sidecar `start` (then `end`, then `generated`) or the file mtime; duration/map/mode from the sidecar/manifest; re-harvest, capture, and local harvest never overwrite an existing meta file. In the **Replays** tab the list shows name, local date, duration, size and a **partial** tag; the details pane edits Name + Happened (local time, stored as UTC; accepts `YYYY-MM-DD` or `YYYY-MM-DD HH:MM`). Partial captures show "Partial capture — editing disabled". **Delete Replay** asks for confirmation in a dark modal: deleting a complete export removes `<match>.prp`, `<match>.manifest.json`, `<match>.meta.json` and the raw `<match>\` folder; deleting a partial removes only the partial `.prp` and its partial metadata/sidecar (the complete sibling is kept).

```powershell
iris.exe --list-replays --json
iris.exe --set-replay-meta <matchid> --name "Finals" --date "2027-01-01 21:13"
iris.exe --delete-replay <matchid>
```

### Config keys (most-used)

| Key | Default | Meaning |
| --- | --- | --- |
| `harvest_local_auto` | `true` | Automatically export finished local OpenWatch replays from `state\local\replays` to `data\replays` when the local index changes (no memory scan). |
| `live_harvest_timeout_s` | `0` (auto) | Overall timeout in seconds for live/strict HTTP harvest. `0` = auto adaptive deadline `max(10 s, ceil(total_wire_bytes / 1.5 MiB/s) + 10 s)`; a positive value (1..3600, clamped) fixes it. Per-request/per-chunk timeout stays 10 s. Existing/minimal `config.json` is auto-upgraded in place on load (adds missing keys including this one). |
| `overlay_enabled` | `true` | Auto-inject the bundled overlay into the game launched by Play Offline. |
| `overlay_dll` | `overlay\ow2_overlay.dll` | Overlay DLL path (relative to `<base>`, exe folder, then repo). |
| `overlay_wait_ms` | `60000` | How long Play Offline waits for the game process before injecting the overlay. |

Full config table is in [docs/LAUNCHER.md](docs/LAUNCHER.md).

---

## Build from Source

```powershell
# Launcher -> bin\iris.exe
cmd /c src\launcher\build.bat

# OpenWatch server + client DLL -> vendor\openwatch\build\
python src\build\build_openwatch_win.py

# Installer + portable zip -> release\dist\
python release\build_installer.py

# Optional: preset game_path in the payload's config.json
python release\build_installer.py --game-exe "C:\Overwatch\_retail_\Overwatch.exe"
```

`--game-exe PATH` on `release\build_installer.py` is passed to `src\release\prepare_payload.py --game-exe PATH`, which writes `game_path` into the payload's `config.json`; the installer copies a payload `config.json` on a fresh install when present and no `/GAMEEXE=` is given (preserved on upgrade/uninstall). The prebuilt `overlay\ow2_overlay.dll` is tracked in the repository and required by `prepare_payload.py` (it fails clearly if missing); no overlay rebuild is needed. Source builds need Visual Studio 2022 Build Tools (C++), Python 3.12+ (build scripts only), and Go 1.27.2+ / Git for OpenWatch. Runtime needs none of them. Full instructions: [docs/INSTALL.md](docs/INSTALL.md).

---

## Repository Layout

```text
bin\iris.exe                   built launcher
overlay\ow2_overlay.dll        bundled replay editor overlay (prebuilt; Insert toggles menu)
src\
  launcher\                    C++17 Win32 launcher + capture + live/local harvest + overlay injector + native importer + build.bat
  build\build_openwatch_win.py builds OpenWatch server + client DLL
  release\prepare_payload.py   assembles the self-contained runtime payload (launcher + OpenWatch + overlay)
vendor\openwatch\              OpenWatch v1.0.8 source + iris patches (license included)
release\                       Inno Setup script + installer/portable build script + VERSION
.github\workflows\release.yml  CI: rebuild + publish installer on new commits/releases
docs\                          INSTALL · LAUNCHER · OVERLAY · REPLAY_IMPORT · BOT_SKINS_PLAN · PATCHES · PAYLOAD · ARCHITECTURE
```

Runtime `config.json`, `state\`, `data\`, and `logs\` live outside the repo in `%USERPROFILE%\Documents\Overwatch\iris`.

---

## Documentation

| Document | Contents |
| --- | --- |
| [docs/INSTALL.md](docs/INSTALL.md) | Installer/release usage, game executable setup, Live Game tab/CLI steps, Replay Manager and metadata, live-game injection warning, build steps, isolated runtime checklist |
| [docs/LAUNCHER.md](docs/LAUNCHER.md) | GUI tabs/controls, Live Game workflow + full-suite injection risk modal, Replay Manager + metadata sidecars, config keys (incl. `live_harvest_timeout_s`), CLI flags (incl. `--scan-live`/`--harvest-live`/`--list-replays`/`--set-replay-meta`/`--delete-replay`/`--inject-full-suite`), strict harvest/timeouts, game/OpenWatch resolution, capture pipeline, limits |
| [docs/OVERLAY.md](docs/OVERLAY.md) | Bundled replay editor overlay: auto-injection (Play Offline only), manual full-suite injection warning modal + `--inject-full-suite --accept-injection-risk` / `--inject-overlay`, Insert menu, config keys, dependencies, logs |
| [docs/REPLAY_IMPORT.md](docs/REPLAY_IMPORT.md) | Offline replay store schema and native importer rules |
| [docs/BOT_SKINS_PLAN.md](docs/BOT_SKINS_PLAN.md) | How random bot skins work |
| [docs/PATCHES.md](docs/PATCHES.md) | OpenWatch source patches and rebuild steps |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | High-level layout, game executable resolution, and data flow (Play/Live Game/Replays) |
| [docs/PAYLOAD.md](docs/PAYLOAD.md) | Runtime payload layout, sizes, assembly and checks |

---

## Releases and Versioning

- Current version: **1.1.0** (`release\VERSION` / root `VERSION`).
- Pushing to `main` triggers `.github/workflows/release.yml`, which builds the launcher and OpenWatch from source, builds the Inno Setup installer + portable zip (payload includes `overlay\ow2_overlay.dll`), and publishes/updates a GitHub Release.
- First push of a version (from `VERSION`) creates stable `v<version>`; later commits with the same version create prerelease `v<version>-<shortsha>`; the same commit is skipped unless manually forced.
- The installer never overwrites an existing `config.json` (including on upgrades); upgrades keep `config.json`, `state\`, `data\`, and `logs\`; uninstall removes only installed files and leaves user data.

---

## Contributors

See [CONTRIBUTORS.md](CONTRIBUTORS.md). Built with contributions from **DeepSeek V4.1 Flash 1214** (OpenRouter model `deepseek/deepseek-v4.1-flash-1214`).

---

## License and Notices

- **iris** own code (`src\`, `docs\`, `release\`, overlay).
- **Bundled replay editor overlay** (`overlay\ow2_overlay.dll`) includes **Dear ImGui** (MIT License, Copyright (c) 2014-2025 Omar Cornut) and **MinHook / Hacker Disassembler Engine** (BSD 2-Clause); full notices are in `overlay\NOTICE.txt`.
- **Vendored OpenWatch** (`vendor\openwatch\`) is under the **OpenWatch Snapshot License 1.0** — see `vendor/openwatch/LICENSE`, `NOTICE`, and `LICENSES\`. Keep them intact when building or redistributing. This is a non-commercial local build; public hosting has source-availability obligations under that license.
- Overwatch is a trademark of Blizzard Entertainment; this project is an independent community tool and is not affiliated with or endorsed by Blizzard.
