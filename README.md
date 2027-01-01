![iris](assets/Iris-GitHub.png)

# iris

A lightweight standalone launcher, replay-capture tool, and native replay importer for **Overwatch 1.74 (build 104319)**, **built on [OpenWatch](https://git.bore.rip/OpenWatch/OpenWatch)** â€” the open-source-available community server/client project.

Play offline with custom games and bots, record matches, capture replays from other OpenWatch servers, and import them into your offline library â€” **one small installer, no Python, no separate OpenWatch build**.

**Windows 10 x64+ Â· self-contained installer and portable zip Â· built on OpenWatch Â· no Python runtime**

---

## What's new in 1.0.1

- **Bundled replay editor overlay** â€” `overlay\ow2_overlay.dll` ships in the installer/portable zip and is auto-injected into the game after **Play Offline**. Press **Insert** in game to open or close the camera/replay editor controls. Disable with `overlay_enabled: false`, point `overlay_dll` at another DLL, or tune `overlay_wait_ms` (default `60000`); manual injection is available via `--inject-overlay`.
- **Headless replay harvest/export** â€” export finished OpenWatch local replays without opening the game or scanning memory: CLI `--harvest-local [--state-dir DIR] [--out DIR] [--force]` and `--harvest-match <matchid> [--root URL] [--out DIR]`, plus GUI **Harvest Local Replays** button and **Auto-harvest local** checkbox (`harvest_local_auto`, default `true`). Live `--capture-once` / viewer capture remain for server-streamed replays.
- **Fast local replay loading** â€” the OpenWatch replay HTTP route no longer applies the shared 2 MiB/s throttle to loopback, so local replay chunks load near-instantly.
- **Replay list refresh fix** â€” OpenWatch replay rows now refresh when returning to the menu or opening Career â†’ Replays instead of requiring another custom game to be created.

---

## Features

| Feature | What it does |
| --- | --- |
| **Installer / Releases** | Minimal per-user Inno Setup installer and portable zip published on Releases. Windows 10 x64+, no admin, no drivers or services, no post-install auto-launch. Bundles the launcher, the replay editor overlay, and a minimal OpenWatch runtime (`openwatch.exe`, `openwatch.dll`, `data\`, licenses). No Python, Go, or separate OpenWatch build needed to run. |
| **Play Offline** | Starts the bundled OpenWatch server with the game on an isolated port set: custom games, bots, automatic match recording, and the in-game Replays tab. First run prepares the OpenWatch client profile and data cache from your own game install automatically, then auto-injects the bundled editor overlay. |
| **Replay Editor Overlay** | Bundled `overlay\ow2_overlay.dll` adds in-game camera/replay editor controls over Direct3D 11. **Insert** toggles the editor menu. Auto-injected after Play Offline (`overlay_enabled` default `true`); manual CLI `--inject-overlay [--pid N] [--game PATH] [--overlay PATH]`; log at `logs\overlay-inject.log`. |
| **Headless Replay Harvest** | Exports finished matches from the OpenWatch local replay store (`state\local\replays\index.json` + `.prp`) to `data\replays\<match>.prp` plus sidecar without launching/playing a replay (no ReplayController or memory scan needed). Automatic local harvest is on by default (`harvest_local_auto`); `--harvest-match` fetches manifest + chunks over HTTP. |
| **Native Replay Import** | Built-in C++ importer adds `.prp` files to the offline replay store so they appear in Career â†’ Replays. No external runtime required. |
| **Replay Capture** | Attaches read-only to a running Overwatch 1.74 game process (any OpenWatch launcher/server) and exports server-streamed replays to real `.prp` files. |
| **Fast Local Replays** | Local replay chunks served over loopback are no longer capped by the shared 2 MiB/s throttle; replay rows refresh on returning to the menu or opening Career â†’ Replays. |
| **Any Compatible Game Executable** | Works with `mygame.exe`, `Overwatch.exe`, or any compatible Overwatch 1.74 client executable name. The launcher resolves the executable from config or auto-detection; process name and module for status, capture, attach, and conflict checks follow that executable. |
| **Random Bot Skins** | Hero bots (`.bot`, `.pocket`, `.ally`, custom-game fillers) get seeded random skins and occasional golden weapons. |

Workshop-code importing is planned but not implemented yet.

---

## Built on OpenWatch

iris wraps a vendored, patched **OpenWatch v1.0.8** snapshot (`vendor/openwatch/`) and ships the compiled OpenWatch runtime inside the installer (`openwatch\openwatch.exe`, `openwatch.dll`, `data\`, licenses). OpenWatch provides sign-in, lobby, match simulation, the game client DLL, and the replay store/streaming protocol. All OpenWatch source and license notices are included under `vendor/openwatch/` (OpenWatch Snapshot License 1.0; non-commercial).

---

## What you need on a new machine

| Goal | Download from Releases | Also need | Not needed |
| --- | --- | --- | --- |
| **Just play / capture replays** (normal user) | **`iris-Setup-<version>.exe`** (recommended) â€” includes the launcher + complete bundled OpenWatch runtime | Windows 10 x64+ and a lawfully obtained **Overwatch 1.74 (build 104319)** install; game executable is auto-detected on first launch (no game-executable wizard page) | Python, Go, Git, Visual Studio, a separate OpenWatch download or build |
| **No installer / setup fallback** | `iris-Portable-<version>.zip` â€” same payload, unzip and run `iris.exe` | Same as above | Installer |
| **Build from source / develop** | This repository (clone or source ZIP) | Visual Studio 2022 C++ Build Tools, Python 3.12+ (build scripts only), Go 1.27.2+, Git; Inno Setup auto-downloads | Prebuilt binary |

So on a fresh PC, **the installer from Releases is the only download you need**. Optional: `SHA256SUMS.txt` to verify downloads. After installing, click **Play Offline** once â€” the first run prepares the OpenWatch client profile and data cache from your game install automatically.

**Installation options / Windows compatibility:** Setup is a minimal per-user Inno Setup installer for **Windows 10 x64 or newer** (`MinVersion=10.0`, x64). It needs no admin rights and installs no drivers or services, and it does not launch iris automatically. If setup has issues on a PC, use the portable zip instead; it runs the same payload.

---

## Game Executable Support

iris is not tied to one process name. It works with `mygame.exe`, `Overwatch.exe`, or any compatible Overwatch 1.74 client executable name; the resolved executable's filename supplies the process/module name used for status, capture, attach, and conflict checks.

| Setting | Behaviour |
| --- | --- |
| Installer (default) | The installer has no game-executable wizard page. It installs per-user without auto-launching iris; the launcher auto-detects `mygame.exe` / `Overwatch.exe` on first start. |
| Installer command line | `iris-Setup-<version>.exe /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"` (alias `/GAME_EXE=`, case-insensitive; add `/VERYSILENT` for unattended installs). Only when no `config.json` exists yet, setup writes a minimal `config.json` containing `{"game_path":"<path>"}`. Existing `config.json` is never overwritten, including on upgrades. |
| Auto-detect (default) | If `game_path` is unset or empty, the launcher searches common Overwatch install locations (`C:\Overwatch\_retail_`, `C:\Program Files (x86)\Overwatch\_retail_`, `C:\Program Files\Overwatch\_retail_`), matching case-insensitive `mygame.exe` / `Overwatch.exe`. The detected path is saved to `config.json`; a clear message is shown if no game is found. |
| Manual config | Set `"game_path": "C:\\Overwatch\\_retail_\\Overwatch.exe"` (or any compatible client executable path) in `config.json`. |
| Launcher CLI | `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"` verifies the path exists and saves `game_path` later; a one-run `--game PATH` override is accepted by `--status`, `--print-play-command`, `--capture-once`, `--prepare`, and the GUI. |

First run uses the resolved executable: if `state\local\client_profile.json` is missing or was prepared for a different executable path, `client prepare --game <resolved>` runs again; the data cache and Play Offline also use the resolved path.

---

## Download / Install

Download the latest **`iris-Setup-<version>.exe`** (or `iris-Portable-<version>.zip`) from the repository's **Releases** page (GitHub Actions builds and publishes a fresh installer after new commits), or build from source below. Setup is a minimal per-user Inno Setup installer: Windows 10 x64+, no drivers or services, no admin rights, no post-install auto-launch; it adds Start Menu entries and an optional Desktop shortcut. If setup has issues on a PC, use the portable zip instead.

| Item | Location |
| --- | --- |
| Install folder / runtime base | `%USERPROFILE%\Documents\Overwatch\iris` (per-user, no admin; override with `IRIS_HOME`) |
| Launcher | `iris.exe` |
| Bundled replay editor overlay | `overlay\ow2_overlay.dll` (+ `overlay\NOTICE.txt`); auto-injected after Play Offline, **Insert** toggles the menu |
| Bundled OpenWatch runtime | `openwatch\` (`openwatch.exe`, `openwatch.dll`, `data\`, licenses) |
| User data (kept on uninstall/upgrade) | `config.json`, `state\`, `data\replays\`, `logs\` |

Requirements to run: Windows 10 x64+ and a lawfully obtained **Overwatch 1.74** install (build 104319). The bundled overlay uses Direct3D 11 / D3DCompiler_47 (present on Windows 10+) plus app-local MSVC runtime DLLs (`msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll`) bundled in `overlay\` next to `ow2_overlay.dll`.

### First run

1. Launch **iris** from the Start Menu, the optional Desktop shortcut, or the install folder. If auto-detection misses your install, run `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"` (or edit `game_path` in `config.json`).
2. Click **Play Offline**. On first use it prepares `state\local\client_profile.json` for the resolved game executable and the OpenWatch data cache/collision from your game install (a few minutes, ~1 GB, one-time), then starts the game and auto-injects the bundled overlay (`logs\overlay-inject.log`).
3. In game, press **Insert** to open the camera/replay editor controls. Use **Capture Replay** for streamed replays from another running OpenWatch server, **Harvest Local Replays** for finished local OpenWatch matches, and **Import to Offline Server** to make `.prp` files appear in Career â†’ Replays.

### Window controls

- **Play Offline** â€” prepares data if needed, then starts local OpenWatch + the game on an isolated port set and injects the bundled overlay.
- **Capture Replay / Auto-monitor** â€” captures a streamed replay from a running game into `data\replays\`.
- **Harvest Local Replays / Auto-harvest local** â€” exports finished matches from the OpenWatch local replay store to `data\replays\<match>.prp` + sidecar without opening a replay; the checkbox persists `harvest_local_auto` (default `true`) for automatic local harvest when the replay index changes.
- **Import to Offline Server** â€” adds a selected `.prp` to the offline replay store (`state\local\replays`).
- **Open Replays Folder** â€” opens `data\replays\`.

CLI flags: `--selftest`, `--status`, `--capture-once`, `--fetch-match`, `--harvest-local [--state-dir DIR] [--out DIR] [--force]`, `--harvest-match <matchid> [--root URL] [--out DIR]`, `--inject-overlay [--pid N] [--game PATH] [--overlay PATH]`, `--import`, `--prepare`, `--print-play-command`, `--set-game`, and the global `--game PATH` override. See [docs/LAUNCHER.md](docs/LAUNCHER.md) and [docs/OVERLAY.md](docs/OVERLAY.md).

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
bin\iris.exe            built launcher
overlay\ow2_overlay.dll        bundled replay editor overlay (prebuilt; Insert toggles menu)
src\
  launcher\                    C++17 Win32 launcher + capture engine + native importer + build.bat
  build\build_openwatch_win.py builds OpenWatch server + client DLL
  release\prepare_payload.py   assembles the self-contained runtime payload (launcher + OpenWatch + overlay)
vendor\openwatch\              OpenWatch v1.0.8 source + iris patches (license included)
release\                       Inno Setup script + installer/portable build script + VERSION
.github\workflows\release.yml  CI: rebuild + publish installer on new commits/releases
docs\                          INSTALL Â· LAUNCHER Â· OVERLAY Â· REPLAY_IMPORT Â· BOT_SKINS_PLAN Â· PATCHES Â· PAYLOAD Â· ARCHITECTURE
```

Runtime `config.json`, `state\`, `data\`, and `logs\` live outside the repo in `%USERPROFILE%\Documents\Overwatch\iris`.

---

## Documentation

| Document | Contents |
| --- | --- |
| [docs/INSTALL.md](docs/INSTALL.md) | Installer/release usage, game executable setup, build steps, isolated runtime checklist |
| [docs/LAUNCHER.md](docs/LAUNCHER.md) | UI controls, config keys, CLI flags (incl. harvest/inject-overlay), game/OpenWatch resolution, capture pipeline, limits |
| [docs/OVERLAY.md](docs/OVERLAY.md) | Bundled replay editor overlay: injection, Insert menu, config keys, dependencies, logs |
| [docs/REPLAY_IMPORT.md](docs/REPLAY_IMPORT.md) | Offline replay store schema and native importer rules |
| [docs/BOT_SKINS_PLAN.md](docs/BOT_SKINS_PLAN.md) | How random bot skins work |
| [docs/PATCHES.md](docs/PATCHES.md) | OpenWatch source patches and rebuild steps |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | High-level layout, game executable resolution, and data flow |

---

## Releases and Versioning

- Current version: **1.0.1** (`release\VERSION` / root `VERSION`).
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
- **Vendored OpenWatch** (`vendor\openwatch\`) is under the **OpenWatch Snapshot License 1.0** â€” see `vendor/openwatch/LICENSE`, `NOTICE`, and `LICENSES\`. Keep them intact when building or redistributing. This is a non-commercial local build; public hosting has source-availability obligations under that license.
- Overwatch is a trademark of Blizzard Entertainment; this project is an independent community tool and is not affiliated with or endorsed by Blizzard.
