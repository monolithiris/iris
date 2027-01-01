# iris Architecture

iris is a lightweight C++17 Win32 launcher/capture tool built on a vendored, patched OpenWatch v1.0.8 snapshot.

## Layout

```text
iris\  (installed folder)
  iris.exe              launcher: capture + local harvest + native import + bootstrap + OpenWatch supervisor + overlay injector
  openwatch\                   bundled OpenWatch runtime: openwatch.exe, openwatch.dll, data\, licenses
  overlay\ow2_overlay.dll      bundled replay editor overlay (Insert toggles menu) + NOTICE.txt
  config.json                  runtime settings, including game_path, openwatch_ports, harvest_local_auto, overlay_enabled/overlay_dll/overlay_wait_ms
  state\                       OpenWatch writable state (OPENWATCH_CONFIG_DIR)
  data\replays\                captured/exported .prp files and .manifest.json sidecars
  logs\                        launcher / OpenWatch DLL logs, openwatch-prep.log, overlay-inject.log
```

Source/build repository:

```text
bin\iris.exe            built launcher
overlay\ow2_overlay.dll        bundled replay editor overlay (prebuilt, copied byte-for-byte; + NOTICE.txt)
src\
  launcher\                    C++17 Win32 launcher + capture engine + local harvester + overlay injector + native importer + build.bat
  build\build_openwatch_win.py builds OpenWatch server + client DLL
  release\prepare_payload.py   assembles the minimal runtime payload (launcher + OpenWatch + overlay)
vendor\openwatch\              OpenWatch source + iris patches (license included)
release\                       Inno Setup script, installer/portable builder, VERSION
.github\workflows\release.yml  CI: rebuild installer + publish release on new commits
docs\                          INSTALL Â· LAUNCHER Â· OVERLAY Â· REPLAY_IMPORT Â· BOT_SKINS Â· PATCHES Â· PAYLOAD Â· ARCHITECTURE
```

The launcher resolves its runtime data folder to `%USERPROFILE%\Documents\Overwatch\iris` (`IRIS_HOME` overrides). OpenWatch binaries resolve from `config.json` (`openwatch_exe`/`openwatch_dir`) if set, otherwise from the dev repo (`vendor\openwatch\build\`) when present or the installed bundle (`<runtime base>\openwatch\`).

## Game executable resolution

iris works with `mygame.exe`, `Overwatch.exe`, or any compatible Overwatch 1.74 client executable name. The resolved executable's filename supplies the process/module name used for status, capture, attach, and conflict checks.

- If `config.json` `game_path` is unset or empty, the launcher auto-detects case-insensitive `mygame.exe` / `Overwatch.exe` in `C:\Overwatch\_retail_`, `C:\Program Files (x86)\Overwatch\_retail_`, and `C:\Program Files\Overwatch\_retail_` (preferring `mygame.exe`), then persists the detected path to `config.json`. If none is found, it reports a clear message instead of guessing; an explicit missing `game_path` is reported as missing.
- `iris.exe --set-game PATH` verifies `PATH` exists and writes `game_path` to `config.json`; a one-run `--game PATH` override is accepted by `--status`, `--print-play-command`, `--capture-once`, `--prepare`, and the GUI.
- The installer is a minimal per-user Inno Setup installer (Windows 10 x64+, no admin, no drivers/services, no auto-launch, no game-executable wizard page). It writes a minimal `config.json` (`{"game_path":"<path>"}`) only when `/GAMEEXE=` (alias `/GAME_EXE=`, case-insensitive) is passed and no `config.json` exists; existing `config.json` is never overwritten, including on upgrades.
- Build-time `release\build_installer.py --game-exe PATH` passes `--game-exe PATH` to `src\release\prepare_payload.py`, which writes `config.json` into the payload; the installer copies a payload `config.json` on a fresh install when present and no `/GAMEEXE=` is given, and uninstall preserves it.

## Data flow

1. **Offline play** â€” `iris.exe` resolves the game executable and ensures `state\local\client_profile.json` (via `openwatch.exe client prepare --game <resolved>`, re-run when the profile is missing or recorded for a different executable) and the data cache/collision (via `openwatch.exe data build --game <resolved>`, first run only, with progress) exist, then runs `<openwatch.exe> play --game <resolved> --account Player` with `OPENWATCH_CONFIG_DIR=<runtime>\state` and isolated ports (bnet 1119, signon 23726, relay 21119, lobby 23724, game 23730, replays 23728, ingest 23727). OpenWatch starts its local server, injects `openwatch.dll`, and stops the server when the game ends. Every match self-records to `state\local\replays\<id>.prp`; bot hero skins are randomized by the source patch.
2. **Overlay injection** â€” after Play Offline launches the game (or on explicit `--inject-overlay [--pid N] [--game PATH] [--overlay PATH]`), the launcher injects `overlay\ow2_overlay.dll` (default `overlay_dll`; disable with `overlay_enabled: false`) into the resolved game process and logs to `logs\overlay-inject.log`. Inside the game the overlay hooks Direct3D 11 Present and draws the camera/replay editor controls; **Insert** opens/closes the editor menu.
3. **Replay capture (live server-streamed)** â€” the launcher attaches read-only (`OpenProcess(0x0410)` / `ReadProcessMemory`) to the process named by the resolved game executable (for example `mygame.exe` or `Overwatch.exe`), finds the `ReplayController` (`base + 0x2618a60`), reads the match id/header/chunk table, downloads chunks from the replay root (`http://127.0.0.1:13728/`, zstd raw-block frames) or falls back to decoded buffers in game memory, verifies SHA-256, and assembles the `0xa9` header + record streams + 20-byte terminator into `data\replays\<match>.prp` (or `.partial.prp`).
4. **Headless local harvest/export** â€” no game, `ReplayController`, or memory scan is needed. `--harvest-local [--state-dir DIR] [--out DIR] [--force]` reads `state\local\replays\index.json` and finished `.prp` files and exports them to `data\replays\<match>.prp` with a `.manifest.json` sidecar; `--harvest-match <matchid> [--root URL] [--out DIR]` fetches the manifest + chunks over HTTP and assembles the `.prp`. The GUI offers a **Harvest Local Replays** button and an **Auto-harvest local** checkbox (`harvest_local_auto`, default `true`). OpenWatch's replay route skips the shared 2 MiB/s throttle on loopback, and replay rows refresh on returning to the menu / opening Career > Replays.
5. **Native import** â€” built-in C++ importer (`src\launcher\import.cpp`) validates a `.prp`, copies it to `state\local\replays\<32hex>.prp`, and atomically updates `index.json` with an entry owned by the local account (no Python), so it appears in Career â†’ Replays offline.
6. **Packaging/releases** â€” `src\release\prepare_payload.py` copies the launcher + minimal OpenWatch files + required `overlay\ow2_overlay.dll` (+ `overlay\NOTICE.txt`) into a payload (and writes `config.json` with `game_path` when given `--game-exe`); `release\build_installer.py` stages and validates the payload (allowing only the launcher, `openwatch\`, `overlay\`, optional config/manifest; rejecting state/source/Python), compiles the minimal Inno Setup installer (per-user, Windows 10 x64+, no auto-launch, `/GAMEEXE=` writes config only when missing) and portable zip; `.github\workflows\release.yml` rebuilds and publishes on new commits/tags.
