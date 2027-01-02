
# Install Guide

iris installs everything it needs for offline play into its own folder and keeps runtime data separate from any other OpenWatch installation. It works with `Overwatch.exe` (preferred) and `mygame.exe`.

## Option A: Installer (recommended)

1. Download `iris-Setup-<version>.exe` from the latest Release.
2. Run it (per-user, no admin required; Windows 10 x64+). Default folder: `%USERPROFILE%\Documents\Overwatch\iris` (changeable in the directory page or with `/DIR=...`). It adds Start Menu entries and an optional Desktop shortcut, installs no drivers or services, and does not launch iris automatically.
3. There is no game-executable wizard page. On first launch, iris auto-detects `Overwatch.exe` (preferred) or `mygame.exe`; change it later with `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"` or by editing `game_path` in `config.json`.
4. Launch **iris** from the Start Menu (or install folder). The window has three sidebar tabs: **Play** (offline), **Live Game** (live-server replay scan/harvest), and **Replays** (the Replay Library with **Library** and **Settings** sub-tabs). On **Play**, click **Play Offline**; first use prepares the OpenWatch client profile and data cache from your own Overwatch 1.74 install (a few minutes, ~1 GB, one-time), then starts the game and auto-injects the bundled replay editor overlay. Play Offline forces 200% render scale during play and restores your original value on exit; the **Compatibility tips** chip on the Play tab explains the recommended game settings. Press **Insert** in game to open/close the editor controls.

For unattended installs / pre-setting the game executable:

```powershell
iris-Setup-<version>.exe /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe" /VERYSILENT
```

`/GAME_EXE=` is accepted as an alias. `/GAMEEXE=` is used only when `config.json` does not already exist: setup then writes a minimal `config.json` containing `{"game_path":"<path>"}`. Existing `config.json` is never overwritten, including on upgrades. Upgrades preserve `config.json`, `state\`, `data\` and `logs\`.

## Option B: Portable zip

Extract `iris-Portable-<version>.zip` and run `iris.exe`. Runtime data still defaults to `%USERPROFILE%\Documents\Overwatch\iris` (override with `IRIS_HOME`, or keep `config.json` next to `iris.exe` when no home override is set).

## Installed layout

```text
%USERPROFILE%\Documents\Overwatch\iris\
  iris.exe                   launcher (native C++17, no Python)
  openwatch\                 bundled runtime: openwatch.exe, openwatch.dll, data\, licenses, CREDITS.md
  overlay\                   bundled replay editor overlay (ow2_overlay.dll + NOTICE.txt + MSVC runtime DLLs)
  config.json                optional: minimal from /GAMEEXE= or payload --game-exe; otherwise created on first run
  state\                     OpenWatch state: profile, local\replays (offline store), cache, collision
  data\replays\              Replay Library: <match-id>\replay.prp, manifest.json, meta.json, optional raw\
  logs\                      launcher / OpenWatch logs, overlay-inject.log, library-offline-sync.log, migration.log
```

Uninstalling removes the app files; `config.json`, `state\`, `data\`, and `logs\` are preserved. Legacy `looks.json` is copied (never deleted) into the overlay home when found. See the Releases page for version notes.

## Game executable resolution

| Source | Behaviour |
| --- | --- |
| `config.json` `game_path` | Explicit path to the game executable; used for OpenWatch play/prepare, status, capture, attach, scan, harvest, and conflict checks. |
| Installer CLI | `/GAMEEXE=PATH` (alias `/GAME_EXE=`) writes a minimal `config.json` with `game_path` only when no config exists. |
| Auto-detect (default) | Searches common Overwatch install locations (`C:\Overwatch\_retail_`, `C:\Program Files (x86)\Overwatch\_retail_`, `C:\Program Files\Overwatch\_retail_`), preferring `Overwatch.exe` and accepting `mygame.exe`. The default-path config is re-detected if the old name is still configured. |
| Launcher CLI | `iris.exe --set-game PATH` verifies `PATH` exists and saves `game_path`; `--game PATH` overrides for one run on supported commands. |

The launcher and overlay live modules accept both `Overwatch.exe` and the legacy `mygame.exe` process name (same OW 1.74 build, `SizeOfImage=0x3799000`).

## Live Game tab: live-server replays

1. Play on an OpenWatch server via the OpenWatch launcher and finish a match.
2. In game, open **Career → Replays** and select/view the match so its replay row loads.
3. In iris open **Live Game** → **Scan Live Game** (read-only, user-triggered). It finds the replay root and match id in the running game and verifies the manifest over HTTP.
4. Select the verified replay → **Harvest Replay**. iris fetches the manifest and all chunks, verifies sizes/SHA-256, validates the stream, writes the library folder with `live_origin`, and syncs it to the Play Offline store. Partial files are deleted on failure/cancel.

Equivalent CLI:

```powershell
iris.exe --scan-live [--pid N] [--game PATH] [--root URL] [--json]
iris.exe --harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] [--timeout SEC]
iris.exe --harvest-match <matchid> --root http://<server>:13728/ [--out DIR]
```

There is no client-side cache of remote replays; harvesting over the server's View HTTP route is how you keep a `.prp`. Remote downloads are paced and replays can expire/404. Share codes resolve only on the same server; transfer `.prp` files or **Export Bundle…** out-of-band for other servers.

## Replay Library (Replays tab)

Full details are in `docs\LIBRARY.md`. In brief:

- **Folder layout** — `data\replays\<match-id>\replay.prp`, optional `manifest.json`, `meta.json`, optional `raw\`; partials use `replay.partial.prp` + `meta.partial.json` and never clobber complete replays. Legacy flat files migrate automatically; conflicts are left in place and logged.
- **Unified inventory (v1.6.0)** — library entries, verified live-only scan rows, and healthy store-only **`RECORDED`** rows are merged by match id. Details show **Offline** store status and **Career** visibility/reasons. Store-only rows offer **Extract to Library**.
- **Legacy recordings (v1.6.0)** — unique recordings in the old `Documents\demos` folder tree are copied into the library on launcher start (originals kept; `downloaded\` and `exported\` skipped).
- **Actions** — Save Details (Name/Date; unknown `meta.json` fields preserved), Add Demo…, Export Bundle… (collision-safe Keep Both/Replace/Cancel), Check Live, Harvest Replay, Delete Library Copy / Delete Partial, Extract to Library, Play in Editor.
- **Sync** — complete library demos sync automatically into the Play Offline store before Play Offline starts and after add/harvest while the server is stopped; partials are skipped and store entries outside the library are kept. **Sync Library to Offline Game Now** runs it on demand (close Play Offline first). **Delete Library Copy** removes the matching store entry when Play Offline is stopped.
- **Career visibility** — OpenWatch lists the newest 10 non-training store entries per account (plus pinned). Details reports `Career: visible` or the reason it is hidden; hidden entries still load in the overlay through the local HTTP route.
- **Metadata compatibility** — `meta.json` keeps the original fields; optional fields from older releases (including creator tags/notes/rating/collection) are preserved untouched on save. Export Bundles carry name/date/source/duration/map/mode and clear live links.

## Build from source

Prerequisites: Windows x64, Visual Studio 2022 Build Tools (Desktop C++), Python 3.12+ (build scripts only), Go 1.27.5 and Git on `PATH`.

```powershell
git clone <repo-url> iris
cd iris
cmd /c src\launcher\build.bat
python src\build\build_openwatch_win.py
python release\build_installer.py
python src\release\verify_release.py --dist release\dist --version <version>
```

`release\build_installer.py` cleans `release\dist\`, assembles the minimal runtime payload (`iris.exe`, bundled `openwatch\`, required `overlay\ow2_overlay.dll` + runtime DLLs/licenses), compiles the per-user Inno Setup installer with checksum-pinned Inno Setup 6.7.4, writes deterministic `payload-manifest.json`, `fingerprints.json`, `SHA256SUMS.txt` and `RELEASE_NOTES.md`, and builds the fixed-timestamp portable zip. CI packages the committed `bin\iris.exe` as-is, builds OpenWatch with the pinned toolchain, verifies the dist, and publishes the GitHub Release.

## CLI

Run `iris.exe --help` for the authoritative option list. Common commands include `--list-replays [--out DIR] [--state-dir DIR] [--json]`, `--add-demo <file.prp|folder>`, `--export-bundle <match> --dest DIR`, `--export-all-bundles --dest DIR`, `--delete-replay <match>`, `--set-replay-meta <match>`, `--check-live <match>`, `--harvest-local`, `--harvest-live`, `--scan-live`, `--import`, `--add-to-offline`, `--remove-from-offline`, `--clear-stale-marker`, `--set-game PATH`, and `--selftest [--fixture DIR]`. Use an isolated `IRIS_HOME` when testing.

## Verification (v1.7.0)

- Engine CTest: **15/15** pass (`ui_headless_test` 1,627 checks; `v141_engine_test` 160 checks including the SPACE/F1 key policy; `dof_test` 37 checks for the qUINT post suite + RTGI + bright-FX protection).
- Launcher selftest: **212/212** pass in isolated temp homes.
- Live-tested: qUINT/RTGI post pipeline and bright-FX restore under ADoF, 21:9 Hor+ viewmodel FOV, 200% render-scale lifecycle, launcher Compatibility tips tooltip, 21:9/letterboxed six-pass rendering, 600 fps accurate capture, SPACE/F1 key policy, and launcher-handled folder opening.
