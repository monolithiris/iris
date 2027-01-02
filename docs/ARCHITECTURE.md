
# Architecture

iris v1.7.0 is a lightweight native C++17 Win32 launcher/capture tool built on a vendored, patched OpenWatch v1.0.8 snapshot. The product direction is deliberately focused: a compact dark purple-themed launcher with three sidebar tabs (**Play**, **Live Game**, **Replays**) and a bundled Direct3D 11/ImGui replay editor overlay.

## Components

- **Launcher (`src\launcher`)** — C++17 Win32 GUI and CLI. `main.cpp`/`gui.cpp` implement the three tabs; `library.cpp`/`library.h` implement Add Demo, Export Bundle, offline-store inventory/sync/delete, live-origin checks and legacy adoption; `harvest.cpp` handles local-store extraction; `replaymeta.cpp` owns library layout/meta/migration; `import.cpp` is the built-in native OpenWatch store importer; `live.cpp` performs read-only live replay discovery/harvest; `jobs.cpp` runs background worker jobs; `preferences.cpp` persists schema-2 `config.json`; `activity_log.cpp`, `library_view.cpp`, `editdraft.cpp`, `theme.cpp`, `text_layout.cpp`, `window_layout.cpp` are small UI helpers; `overlay.cpp` injects the overlay; `selftest.cpp` is the offline selftest (212 checks).
- **Overlay (`overlay\ow2_overlay.dll`)** - prebuilt native replay editor injected into `Overwatch.exe`/`mygame.exe` after Play Offline. It hooks IDXGISwapChain Present/ResizeBuffers and renders the ImGui editor: **REPLAYS - Replay Library**, **CAMERA**, **VISUALS**, **WORLD**, **RECORD**. It also provides host-module discovery, replay binding, playback controls, seek dispatch, FOV/roll view hooks, qUINT post-processing + RTGI Diffuse with ADoF, post-depth alignment, world lighting, recording, and the data-only replay loader.

## Replay lifecycle (v1.6.0)

1. **Live server recording** — OpenWatch records a finished match into the server's replay store. In game, **Career → Replays** loads the match row; Iris **Live Game → Scan Live Game** finds the match id/root in the game process memory and verifies the manifest; **Harvest Replay** downloads and verifies all chunks and writes `data\replays\<match-id>\` with `meta.json` (`live_origin`, status `live`/`expired`) plus `manifest.json`.
2. **Local library** — canonical folder `data\replays\<match-id>\replay.prp` (+ optional `manifest.json`, `meta.json`, `raw\`). Complete entries are usable offline and editable; partials are isolated in parallel `replay.partial.prp`/`meta.partial.json` files.
3. **Play Offline store** — `state\local\replays\index.json` + `<32hex>.prp`. OpenWatch serves Career → Replays from it and serves the View HTTP route `/r/<match>/manifest.json` + chunks. Complete library entries sync into it before Play Offline and after add/harvest while stopped; OpenWatch also files live/offline match recordings here directly. Store entries not in the library are preserved.

**Unified inventory (launcher + overlay):** both read the library and the store index (exact u64 match ids) and merge by match id. The overlay is read-only and shows library entries (`[Iris] <name>`) plus healthy store-only entries (`[Recording] <id> — Career only`), with per-row `Offline ready` / `Not synced` status. Loading is gated on a healthy store entry; the loader then probes the local OpenWatch HTTP manifest route and writes the mode-3 source string into the game. A WinHTTP probe is attempted first with a direct loopback Winsock HTTP fallback (required because WinHTTP open is denied inside `mygame.exe`). If the route is unavailable (non-ready entry), load is refused with an explanatory message rather than silently using the direct-file path that renders black after seeking.

**Launcher inventory:** library rows, live-only scan rows, and store-only `RECORDED` rows share one list. Details show explicit `Offline` and `Career` status lines (Career visibility matches OpenWatch `Recent`: newest 10 non-training entries per account plus pinned). Local loopback Play Offline roots (`127.0.0.1:23728`/`13728`) are treated as local sources, not `LIVE`. Store-only rows expose **Extract to Library**, which runs the safe local harvest path (header match-id validation, never overwrites differing library copies, skips identical copies without sidecar writes). Legacy `Documents\demos` recordings (excluding `downloaded\` mirrors and `exported\` duplicates) are adopted into the library on launcher start with originals preserved.

**Game host compatibility:** live/loader/binding/playback/seek/FOV/world modules resolve either `Overwatch.exe` or `mygame.exe` as the host module; the launcher prefers `Overwatch.exe` on auto-detection.

## Intentional v1.6.0 simplification

Relative to the public v1.5.0 launcher branch, v1.6.0 deliberately removes its additional UI layers (toolbar search/filter/sort, multi-select batch panels, staged-import review, creator metadata editors, undo/redo, activity drawer, map-name catalog, Paths & Tools screen and extra launcher source modules). The launcher is again small, single-purpose and easier to verify; existing library folders and `meta.json` fields (including optional older fields) remain compatible and unknown fields are preserved.

## Build, test and release

- Launcher: `cmd /c src\launcher\build.bat` (MSVC 2022 Build Tools, `/MT`, `/Brepro`), committed as `bin\iris.exe`.
- Overlay: prebuilt `overlay\ow2_overlay.dll` (required release payload file, copied byte-for-byte; includes Dear ImGui MIT and MinHook/HDE BSD-2 notices in `overlay\NOTICE.txt`).
- OpenWatch runtime: built from vendored `vendor\openwatch` with pinned Go 1.27.5 (`python src\build\build_openwatch_win.py`).
- Release: `python release\build_installer.py` → deterministic installer/portable/metadata in `release\dist`; `python src\release\verify_release.py --dist release\dist --version <version>` verifies checksums/manifest/zip/notes/fingerprints.
- GitHub Actions `.github\workflows\release.yml`: plan → build (read-only) → protected publish, with version/VERSION/tag consistency, prerelease detection, stale-asset cleanup, pre/post-upload verification. Tag `v<version>` or push to `main` decides create/update/prerelease/skip.
- Verification for v1.7.0: engine CTest 15/15 (`ui_headless_test` 1,627 checks; `v141_engine_test` 160 checks; `dof_test` 37 checks); launcher selftest 212/212; live qUINT/RTGI post pipeline and bright-FX restore under ADoF, 21:9 Hor+ viewmodel FOV, 200% render-scale lifecycle, launcher Compatibility tips tooltip, 21:9/letterboxed six-pass rendering, 600 fps accurate capture, SPACE/F1 key policy and launcher-handled folder opening verified.
