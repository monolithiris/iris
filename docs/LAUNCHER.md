# iris -- launcher, native importer and read-only replay capture

`iris.exe` is a native Win32 (C++17, static CRT `/MT`, GUI subsystem, version `1.1.0`)
launcher for OpenWatch, a strictly read-only replay capture tool, a live/server and
headless local replay harvester/exporter, a bundled editor-overlay injector, and a built-in
`.prp` importer for OW 1.74 build 104319. It is built on a vendored, patched OpenWatch
v1.0.8 snapshot. One executable, no Python at runtime, no runtime DLLs, no console window
in GUI mode. Source: `src/launcher/`. The launcher works with `mygame.exe`,
`Overwatch.exe`, or any compatible Overwatch 1.74 client executable name: the configured or
auto-detected game executable's filename supplies the process/module name used by status,
capture, harvest, overlay injection/attach, and conflict checks.

## What's new in 1.1.0

- **Redesigned GUI** — compact dark OpenWatch-launcher-inspired window (dark title bar,
  sidebar, cards) with a **purple** accent, custom-drawn rounded buttons/cards/selectable
  lists, custom title-bar minimize/maximize/close, and sidebar tabs **Play** (offline), **Live
  Game**, and **Replays**.
- **Live Game tab** — for official/remote OpenWatch servers: **Scan Live Game** (read-only,
  user-triggered memory scan for `r/<matchid>/` rows, replay root URLs such as
  `http://<server>:13728/`, and the `ReplayController` source; verifies manifests over
  HTTP), select a replay, **Harvest Replay** (headless HTTP fetch of manifest + all chunks,
  SHA-256 verification, raw-block zstd decode, assembled `.prp` + sidecar in
  `data\replays`). Scan is user-triggered/tab-entry only; no background memory scan runs
  while playing.
- **Live Game full-suite injection with big risk warnings** — the warning-styled
  **Inject iris Full Suite (Live Game)** button never injects directly: a modal shows the
  risks (experimental/unsupported, may not work fully, may crash/destabilize the game, may
  cause false-positive anti-cheat/automated bans or violate server rules; own account/risk)
  and requires ticking **I understand the risks and accept full responsibility** to enable
  **Inject Anyway** (Cancel/Esc closes without injecting). Confirmed attempts log
  `risk=accepted` and show a persistent **Risk** row/note. Auto-injection only happens after
  **Play Offline**, never into an already-running game. CLI `--inject-full-suite [--pid N]
  [--game PATH] [--overlay PATH] --accept-injection-risk` refuses without the flag (exit 2
  + warnings); `--inject-overlay` remains explicit automation (live use
  unsupported/risky).
- **Replay Manager + metadata** — **Replays** tab split view: exported list (display name,
  local date, duration, size, partial tag) + details pane with editable **Name** and
  **Happened (local time)** fields (inline editing, Ctrl+A/C/X/V, Enter/Tab/switching
  fields/tabs/click-elsewhere save, Esc revert, validation), **Save Details**, **Delete Replay** (dark
  confirm modal; removes `.prp`, `.manifest.json`, `.meta.json`, raw `<match>\` folder;
  deleting a partial keeps the complete sibling), **Open Folder**, **Play in Editor**,
  **Import to Offline Server**. Metadata sidecars `<match>.meta.json` /
  `<match>.partial.meta.json` (`version`, `match_id`, `name`, `happened_at` UTC, `source`,
  `duration_s`, optional `map`/`mode`, `updated_utc`), lazy defaults `Replay <id8>`,
  re-harvest never overwrites existing meta. CLI `--list-replays`, `--set-replay-meta`,
  `--delete-replay`.
- **Strict live harvest** — live/HTTP harvest requires all chunks; any 404, timeout,
  hash/size or decode error, incomplete stream, or cancel aborts, deletes temporary/partial
  files (including `.partial.prp`), and shows a clear error. `--harvest-match` is strict
  too (`--deadline S` overall override).
- **Timeouts** — per-request/per-chunk timeout 10 s; overall timeout is adaptive or
  configurable (`live_harvest_timeout_s`, default `0` = auto; `--timeout SEC`); existing
  configs are auto-upgraded in place with the new key.
- **CLI** — `--scan-live [--pid N] [--game PATH] [--root URL] [--json]`, `--harvest-live
  [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] [--timeout SEC]`,
  `--list-replays [--out DIR] [--json]`, `--set-replay-meta <match> [--out DIR] [--name
  NAME] [--date DATE] [--json]`, `--delete-replay <match> [--out DIR]`, and
  `--inject-full-suite ... --accept-injection-risk`.
- **Offline selftest** — 64/64 checks pass (strict harvest, Replay Manager metadata sidecars,
  rename/date validation, deletion and partial handling).

Evidence labels: **CONFIRMED** = executed/measured, **INFERRED**, **UNVERIFIED**.

## Layout

`<base>` is the runtime base folder: `%USERPROFILE%\Documents\Overwatch\iris`
(known Windows Documents folder) unless `IRIS_HOME` is set. It is independent of
where `iris.exe` lives. Installed / portable runtime layout:

```text
<base>\
  iris.exe
  payload-manifest.json          installer metadata only; safe to delete
  openwatch\                     bundled OpenWatch runtime
    openwatch.exe
    openwatch.dll
    data\*.json, data\*.csv      read-only data (schemas_174.json is the root marker)
    LICENSE, NOTICE, LICENSES\
  overlay\ow2_overlay.dll        bundled replay editor overlay (+ NOTICE.txt); Insert toggles menu
  config.json                    created on first run, or minimal from installer /GAMEEXE= when missing; upgraded in place
  data\replays\                  exports: <match>.prp / <match>.partial.prp + <match>.manifest.json + <match>.meta.json / <match>.partial.meta.json
    <match>\                     raw manifest.json, wire\<sha256>.zst, decoded\chunkNN.bin
  state\                         OPENWATCH_CONFIG_DIR: profiles, local\replays, local\cache, local\collision, logs
  logs\openwatch-dll\            --log-dir for the OpenWatch DLL log
  logs\openwatch-prep.log        first-run preparation log (written by the GUI)
  logs\overlay-inject.log        overlay injection log (auto after Play Offline / manual full-suite / --inject-overlay; risk=accepted for live full-suite)
```

Source/build repo:

```text
<repo>\
  bin\iris.exe            build output (+ bin\obj\ intermediates)
  overlay\ow2_overlay.dll        bundled replay editor overlay (+ NOTICE.txt)
  src\launcher\                  C++ sources + build.bat
  src\build\build_openwatch_win.py
  src\release\prepare_payload.py assembles the runtime payload (including overlay\)
  vendor\openwatch\              OpenWatch source + patches; build\openwatch.exe (dev build)
  release\                       Inno Setup script, build_installer.py, VERSION
  docs\                          these documents (see OVERLAY.md for the overlay)
```

`<repo>` is resolved by `repo_dir()`: `IRIS_REPO`, else the exe folder or its parent
(when the exe is in `bin\`), else the `iris` repo folder; a candidate counts only if
`vendor\openwatch\go.mod` exists. Without a repo the value is empty (installed layout).

## Build

```bat
src\launcher\build.bat
```

Calls VS 2022 Build Tools `vcvars64.bat`, then compiles
`util.cpp sha256.cpp zstdraw.cpp json.cpp prp.cpp http.cpp memory.cpp capture.cpp
replaymeta.cpp live.cpp harvest.cpp overlay.cpp import.cpp selftest.cpp gui.cpp main.cpp`
with
`cl /nologo /std:c++17 /O2 /MT /EHsc /Brepro /DUNICODE /D_UNICODE /DWIN32_LEAN_AND_MEAN /DNOMINMAX /utf-8 /W3 /Gy`
and links `/SUBSYSTEM:WINDOWS /OPT:REF /OPT:ICF /INCREMENTAL:NO user32.lib gdi32.lib shell32.lib advapi32.lib winhttp.lib ws2_32.lib`.
`/Brepro` makes builds deterministic. CI runs the same script, or a temporary copy with the
`vcvars64.bat` path discovered via `vswhere` when the default BuildTools path is absent.

Source modules: `util` (paths, atomic writes, env block, CLI output), `sha256`, `zstdraw`
(raw-block zstd frame decoder), `json`, `prp` (0xa9 header, record-stream validator,
assembler), `http` (WinHTTP GET + retry), `memory` (read-only game process + snapshot
source), `capture` (config, capture pipeline, export listing), `replaymeta` (Replay Manager
metadata sidecars `<match>.meta.json`, lazy defaults, date normalization, listing sorting,
strict delete), `live` (Live Game read-only memory hint scan, HTTP manifest verification,
strict all-or-nothing harvest + cleanup), `harvest` (headless local replay-store export +
sidecars + meta init), `overlay` (overlay DLL
resolution, remote-thread injection, injection log), `import` (native importer, OpenWatch
path resolution, first-run bootstrap, command builders), `selftest`, `gui`, `main`.

## Configuration (`config.json`)

Created with defaults if missing; an older/minimal file is rewritten in place when standard
keys are missing (auto-upgrade adds missing keys with defaults, including
`live_harvest_timeout_s: 0` from 1.1.0). Existing values are kept; a dev-repo OpenWatch
default is normalized to empty (auto). Unknown keys are ignored and dropped when the file is
rewritten; missing keys use defaults; out-of-range numbers fall back/clamp; a malformed file
is reported
(`config_error` in `--status`, footer `config error (defaults used)` in the GUI) and defaults
are used without overwriting it. UTF-8 BOM is accepted.

| key | default | meaning |
|---|---|---|
| `game_path` | `""` (empty = auto-detect; detected path persisted) | Path to the Overwatch 1.74 game executable (`mygame.exe`, `Overwatch.exe`, or any compatible client executable name), used for OpenWatch play/prepare, status, capture, attach, and conflict checks. Empty triggers auto-detection; see "Game executable resolution" below. |
| `account` | `Player` | `--account` for OpenWatch play and the importer |
| `replay_root` | `http://127.0.0.1:13728/` | replay server root (trailing `/` added); requests `r/<match>/manifest.json` and `r/<match>/<sha256>` |
| `export_dir` | `<base>\data\replays` | export folder; relative values resolve against `<base>` (created config stores the absolute path) |
| `repo_dir` | resolved, maybe empty | source/build repo path (see above) |
| `editor_exe` | `""` | optional external editor for "Play in Editor"; button disabled while empty/missing |
| `auto_monitor` | `false` | persisted Auto-monitor checkbox state |
| `harvest_local_auto` | `true` | automatically harvest/export finished local OpenWatch replays from `state\local\replays` to `data\replays` (persisted Auto-harvest local checkbox; no game/replay viewer needed) |
| `live_harvest_timeout_s` | `0` (auto) | overall timeout in seconds for live/strict HTTP harvest (`--harvest-live`, `--harvest-match`, GUI Harvest Replay). `0` = auto adaptive deadline `max(10 s, ceil(total_wire_bytes / 1.5 MiB/s) + 10 s)` (see "Live Game" below); a positive value (clamped to 1..3600) fixes it in seconds. Per-request/per-chunk timeout is 10 s for strict harvest. |
| `overlay_enabled` | `true` | auto-inject the bundled editor overlay into the game launched by Play Offline |
| `overlay_dll` | `overlay\ow2_overlay.dll` | overlay DLL path for auto-injection and `--inject-overlay`; relative paths resolve against `<base>`, then exe folder, then repo |
| `overlay_wait_ms` | `60000` | how long Play Offline waits for the game process before injecting the overlay (1000..600000) |
| `poll_ms` | `1000` | UI poll interval (200..60000) |
| `http_timeout_s` | `15` | per-request timeout (1..300) |
| `http_retries` | `3` | attempts for transient HTTP errors (1..10); HTTP 404 is terminal |
| `http_retry_delay_s` | `1.0` | base retry delay (0..30), exponential, capped 30 s |
| `openwatch_exe` | `""` (auto) | OpenWatch executable; see resolution below |
| `openwatch_dir` | `""` (auto) | working directory; empty = folder of the resolved exe |
| `openwatch_ports` | `{"bnet":1119,"signon":23726,"relay":21119,"lobby":23724,"game":23730,"replays":23728,"ingest":23727}` | isolated Play Offline port set; each 1..65535, invalid values use the default; `signon_port` accepted as an alias for `signon` |
| `log_dir` | `logs\openwatch-dll` | passed as `--log-dir` to `openwatch play` (relative to `<base>` unless absolute) |

Unknown/extra config keys are ignored on load; no external runtime (Python or otherwise) is
invoked.

### OpenWatch resolution (`openwatch_exe` / `openwatch_dir`)

- **Auto** (default, or any configured value equal to `vendor\openwatch\build\openwatch.exe`
  or ending in that dev suffix): if the exe is running from inside `<repo>` and
  `<repo>\vendor\openwatch\build\openwatch.exe` exists, use that dev build; otherwise use
  the installed bundle `<base>\openwatch\openwatch.exe`; else fall back to the dev build if
  present; else report the installed location as missing. The working directory is the
  exe's folder (`<base>\openwatch` for the bundle).
- **Explicit** non-auto path: used as given (relative paths resolve against `<base>` first
  if the file exists there, else against `<repo>`). `openwatch_dir` if set resolves the
  same way; if empty or missing it falls back to the exe's folder.
- Portable zip note: bundled OpenWatch resolves from `<exe_dir>\openwatch\openwatch.exe`
  when unzipped anywhere. The default runtime base (config/state/replays/logs) is still
  `Documents\Overwatch\iris`; set `IRIS_HOME=<unzipped folder>` to keep
  everything portable next to the exe.
- If no binary is found, Play Offline shows a reinstall error naming
  `openwatch\openwatch.exe`; `--status` reports `openwatch_present: false`.

### Game executable resolution (`game_path`)

- **Supported names:** `mygame.exe`, `Overwatch.exe`, or any compatible Overwatch 1.74
  client executable name. The executable filename supplies the process name and module
  used for status, capture, attach, and "already running" conflict checks; no single
  filename is assumed.
- **Auto-detect** (default; when `game_path` is unset or empty): the launcher scans
  `C:\Overwatch\_retail_`, `C:\Program Files (x86)\Overwatch\_retail_`, and
  `C:\Program Files\Overwatch\_retail_` for case-insensitive `mygame.exe` / `Overwatch.exe`
  (preferring `mygame.exe` when both exist), and persists the first match to
  `config.json` as `game_path`. If none is found, `game_path` stays empty and the launcher
  shows a clear message naming the expected executable and how to set it. An explicit
  `game_path` that does not exist is preserved and reported as missing (not silently
  replaced). `IRIS_GAME_CANDIDATES` (semicolon-separated exe paths or
  directories) overrides the candidate list for tests.
- **Explicit config:** `"game_path": "C:\\Overwatch\\_retail_\\Overwatch.exe"` (or any
  compatible client path, including custom executable names) is used as given for OpenWatch
  play/prepare, data build, capture, attach, and conflict checks.
- **CLI:** `--set-game PATH` verifies `PATH` exists (resolving a relative path) and writes
  `game_path` to `config.json` (persisted for later runs). A one-run `--game PATH` override
  is accepted by `--status`, `--print-play-command`, `--capture-once`, and `--prepare`
  without changing `config.json`; `iris.exe --game PATH` alone starts the GUI with
  that override.

## First-run preparation

Before Play Offline starts OpenWatch, the launcher resolves the game executable (above)
and checks the state folder (`<base>\state`):

1. If `<state>\local\client_profile.json` is missing or its recorded executable differs
   from the resolved game path, it runs
   `"<openwatch_exe>" client prepare --game "<resolved game>"`.
2. If `<state>\local\cache\pack.json` is missing or `<state>\local\collision` is empty, it
   runs `"<openwatch_exe>" data build --game "<resolved game>"`. The data cache and Play
   Offline use the same resolved path.

Both run hidden (`CREATE_NO_WINDOW`), with cwd = `openwatch_dir`,
`OPENWATCH_CONFIG_DIR=<state>`, and captured stdout+stderr. The data build reads the game
install once and takes a few minutes, producing roughly 1 GB under `state\local\cache` +
`state\local\collision`. Nothing is bundled in the installer and the game install is only
read. Progress is shown in the status line (`Preparing OpenWatch client profile...`,
`Preparing OpenWatch data (first run, a few minutes)...`). On finish (or failure) the GUI
writes `<base>\logs\openwatch-prep.log`. On success the GUI starts Play Offline
automatically, unless the resolved game process or `openwatch.exe` appeared meanwhile
(then it asks the user to click Play Offline again). On failure a dialog shows the step, error, output tail,
and log path. CLI equivalent: `--prepare [--state-dir DIR] [--game PATH]` (CLI does not
write the log file). Missing OpenWatch binary fails with a clear reinstall message.

## GUI (no arguments)

In 1.1.0 the GUI is a custom-drawn 900x600 (96 DPI, DPI-aware) dark
OpenWatch-launcher-inspired layout: dark custom title bar (drag-to-move,
minimize/maximize/close; resizable frame; best-effort Windows 11 dark frame + rounded
corners), 176 px sidebar with brand `iris` · v1.1.0, cards/rows, a **purple** accent
(`#a78bfa`), and custom-drawn rounded buttons/cards/selectable lists/checkboxes. Window
title/class: `iris` / `IrisMainWindow`. Sidebar tabs: **Play**, **Live Game**, **Replays**.

- **Play tab** -- offline OpenWatch launcher:
  - Heading `Play Offline`, a hint line (ready / refusal reason), **Play Offline** button
    (becomes **Stop OpenWatch Server** while its child runs; **Preparing…** with
    **Cancel** during first-run preparation), and **Open Replays Folder**.
  - Status card rows: game (`<resolved exe filename> PID n`, base, or not
    running/not configured), OpenWatch bundle/data pack state, replay monitor
    (`STREAMED <match>`, `local file`, `idle`, `on-demand only (Auto-monitor off)`),
    overlay status, local replays/harvest status, capture/import/prep results, logs hint
    (`logs\openwatch-prep.log`, `logs\overlay-inject.log`), and footer (`OpenWatch: not
    running | running (PID n) | external server running (PID n)`, optional
    `[openwatch.exe MISSING]`, replay root, `editor set`, notes, `config error (defaults
    used)`).
  - **Play Offline** -- enabled only when the resolved game executable is not running, no
    `openwatch.exe` is running, no iris child is active and no worker is busy.
    Refuses if the resolved game executable is already running (one game at a time) or
    another `openwatch.exe` is running. Missing binary/dir shows a reinstall message. If
    first-run data is missing it runs preparation (above), then starts:
    `"<openwatch_exe>" play --game "<game_path>" --account "<account>" --bnet-port 1119 --signon-port 23726 --relay-port 21119 --lobby-port 23724 --game-port 23730 --replays-port 23728 --ingest-port 23727 --log-dir "<base>\logs\openwatch-dll"`,
    with cwd = `openwatch_dir`, `OPENWATCH_CONFIG_DIR=<base>\state`,
    `CREATE_NO_WINDOW | CREATE_SUSPENDED`, assigned to a job object
    (`KILL_ON_JOB_CLOSE`) then resumed. Only `<base>\state` (if missing) and the log
    directory are created; existing state contents are never touched by iris. When
    `overlay_enabled` is true (default) and the game process appears (waits up to
    `overlay_wait_ms`, default 60000 ms), the launcher injects `overlay_dll` (default
    `overlay\ow2_overlay.dll`) into the launched game on a background thread and logs the
    result to `<base>\logs\overlay-inject.log`; press **Insert** in game to toggle the
    overlay editor controls (see `docs\OVERLAY.md`).
    **Why `--signon-port 23726`:** the live OpenWatchLauncher/SSH tunnel occupies loopback
    13724/13726/13728/13729/13731 (and 1120), and OpenWatch's embedded server always binds
    its password sign-in port (default 13726). `vendor\openwatch\cmd\openwatch\play.go` is
    patched to accept `--signon-port`; the full isolated set above lets Play Offline run
    beside the old launcher (CONFIRMED: a `serve` with this exact port set and
    `OPENWATCH_CONFIG_DIR=<base>\state` binds 1119, 21119, 23724, 23726, 23727, 23728 TCP +
    23730 UDP and serves the replay route at `http://127.0.0.1:23728/`; without
    `--signon-port` it fails with `the password sign-in port TCP 13726: ... Only one usage
    of each socket address`).
  - **Stop OpenWatch Server** -- `TerminateJobObject` on the job holding only the process
    tree started by Play Offline (fallback `TerminateProcess` on the direct child if job
    assignment was refused). Closing iris also terminates its own OpenWatch child
    tree.
- **Live Game tab** -- official/remote server workflow (see "Live Game" section below):
  - Instruction line: "Play on the OpenWatch server, then open Career → Replays and
    select a replay (press Share if you like). iris scans the running game read-only,
    verifies the replay manifest, and harvests it headlessly — no playback needed."
  - Status card rows: **Game**, **Replay root**, **Overlay**, and a persistent **Risk**
    row after a confirmed live full-suite injection.
  - **Scan Live Game** (becomes **Scanning…** with **Cancel**) -- read-only, user-triggered
    scan of the running game for `r/<matchid>/` rows, `r/<...>/manifest.json` references
    (including ReplayController source URL strings) and replay root URLs (e.g.
    `http://<server>:13728/`); roots are probed in order (`memory` / `config` /
    `fallback`), candidate manifests are verified over HTTP, and results appear as a
    selectable **Live replays** list with tags `ready` / `saved` / `expired` /
    `unreachable` (verified first; match id, duration, chunks, wire size, root trimmed;
    unverified shows error/`replay open in game`/memory hits). Entering the tab starts one
    scan per running game PID if not already scanned; clicking rescans. No background scan
    runs while playing.
  - **Inject iris Full Suite (Live Game)** (warning/danger-styled; becomes
    **Injecting iris Full Suite…**) -- enabled while the game runs and no injection is in
    progress. It never injects directly: clicking opens the **live-game injection warning
    modal** (`LIVE GAME INJECTION — USE AT YOUR OWN RISK`, target line `<game> · PID n ·
    injects overlay\ow2_overlay.dll (+ MSVC runtime preload)`, four warning bullets, `You
    accept full responsibility for any consequences.`, checkbox **I understand the risks
    and accept full responsibility**, **Cancel** and danger-styled **Inject Anyway**
    enabled only when checked; Esc/Cancel closes without injecting). After confirm,
    injection runs on a background thread (no relaunch); the Live Game tab sets a
    persistent **Risk** row/note ("Live injection used — experimental, unsupported; you
    accepted full responsibility.") and logs every attempt to `logs\overlay-inject.log`
    with `risk=accepted` (`full-suite live inject requested ... risk=accepted`, then
    `full-suite live ok|failed ... risk=accepted`; missing DLL logs
    `full-suite live skip ... risk=accepted`). Press **Insert** in game to toggle the
    overlay. Auto-injection only happens after **Play Offline**; the launcher never
    auto-injects into an already-running game.
  - Select a verified replay row, then **Harvest Replay** (becomes **Harvesting…** with
    **Cancel**) -- strict headless HTTP harvest (manifest + all chunks, SHA-256, zstd raw
    decode, assemble `.prp` + strict sidecar + `<match>.meta.json` into `data\replays`).
    Progress/result/error is shown in the tab (`Harvest complete: N/N chunks · X MB in
    T s → <file>`, `Harvest failed: <error>`, `Harvest cancelled — no partial files were
    kept.`), the replay list refreshes, and on any failure or cancel temp/partial files
    (including `.partial.prp`) are deleted. A `Strict · no partial files` note sits beside
    the button.
  - **Open Replays Folder** -- `ShellExecute open <export_dir>`.
- **Replays tab** -- Replay Manager (list + details editor):
  - Top controls: **Harvest Local Replays** (becomes **Harvesting…** with **Cancel**),
    **Auto-harvest local** checkbox (`harvest_local_auto`, default `true`),
    **Auto-monitor** checkbox (`auto_monitor`, default `false`), and **Capture Replay**
    (becomes **Capturing…** with **Cancel**; enabled while the game runs).
  - **Harvest Local Replays** -- headless export of finished matches from the OpenWatch
    local replay store (`state\local\replays\index.json` + finished `.prp` files) to
    `<export_dir>\<match>.prp` plus `<match>.manifest.json` sidecar and metadata (lazy
    `<match>.meta.json`, never overwriting an existing meta), without opening or playing a
    replay and without any ReplayController/memory scan. Shows progress/result in the
    status box (`Local replay harvest: X exported, Y updated, Z skipped, N failed`).
  - **Auto-harvest local** -- when the local replay `index.json` signature changes,
    finished local replays are harvested automatically without clicking the button (no
    memory scans).
  - **Auto-monitor** -- each poll re-reads the cached controller address; for a streamed
    server replay (`http-chunks`) whose match id is not already completely captured, a
    capture worker starts immediately for a new match and retries an incomplete match at
    most every 30 s (dedupe by match id; complete short-circuits). State is saved to
    `config.json`. When off, the launcher is on-demand only and does not periodically scan
    game memory.
  - **Exported replays** split-view list (left): `*.prp` exports sorted by `happened_at`
    descending (fallback mtime), then name; each row shows display name, local date,
    duration, size, and a **partial** tag for `*.partial.prp`; header shows file/partial
    counts; empty state explains harvest/capture options. Double-click reveals the file in
    Explorer.
  - **Details pane** (right, for the selected export): editable **Name** field and
    **Happened (local time)** field (`YYYY-MM-DD HH:MM` placeholder; local time input is
    stored as UTC), inline editing via click/typing, Ctrl+A/C/X/V, Shift+arrows/Home/End
    selection, Backspace/Delete, Home/End/arrows; **Enter**, **Tab**, **Save Details**,
    switching fields/rows/tabs, or clicking elsewhere commits; **Esc** reverts; empty
    names are rejected (`Name cannot be empty (not saved).`) and invalid dates show
    `Invalid date. Use YYYY-MM-DD [HH:MM]`; Save Details saves the current buffers, shows
    `Saved.`, re-sorts by edited date and keeps selection. Editing is disabled for partial
    captures (`Partial capture — editing disabled.`). Meta summary line shows source,
    duration, size, optional map/mode. Buttons: **Save Details**, **Delete Replay**,
    **Open Folder**, **Play in Editor**, **Import to Offline Server**.
  - **Delete Replay** -- opens a dark confirmation modal (`Delete replay?` +
    `Permanently delete "<name>"?`); for a complete export it warns that `.prp`,
    `.manifest.json`, `.meta.json` and any raw capture folder are removed; for a partial
    it warns that the partial `.prp` and partial metadata/sidecar are removed while the
    complete export (if any) is kept. **Cancel**/Esc closes; **Delete Replay** confirms
    and reports `Replay deleted.` / `Deleted "<name>" (<file>) and its sidecars.`
  - **Open Folder** (`Open Replays Folder`) -- `ShellExecute open <export_dir>`.
  - **Play in Editor** -- optional: `editor_exe "<selected .prp>"` (selected row, else
    newest); disabled while `editor_exe` is empty/missing, no `.prp` exists, or a worker
    is busy.
  - **Import to Offline Server** -- enabled only when no iris child is running, no
    worker is busy and **no `openwatch.exe` process is running** (read-only Toolhelp32
    check); clicking re-checks and refuses otherwise. Runs the **native in-process
    importer** on a worker thread with state dir `<base>\state`, account `config.account`,
    and selection = highlighted list row else newest `.prp`. Because the click already
    verified no `openwatch.exe` is running, a pre-existing `state\local\admin.json` can
    only be stale, so the GUI passes `allow_running` (the native equivalent of
    `--allow-running`). All other import options are defaults (`instance=2`, `team=1`,
    `winner=-1`, now UTC). Status shows `Importing <file> to offline server (native
    importer)…`, then `Import OK - replay imported to offline server. ...` or
    `Import FAILED ...`. No Python, no child process.
  - **Capture Replay** -- fresh read-only attach + memory scan + capture on a worker
    thread for live server-streamed replays; `--capture-once` keeps the partial-capture
    behavior. Status box shows `Capture: COMPLETE ...` / `Capture: PARTIAL ...` /
    `Capture: FAILED ...`.
  - **Status box** (bottom, 3 lines): local harvest, capture, and last import/delete
    result (or a tip that metadata lives in `<match>.meta.json`).

Polling is light: Toolhelp32 lookups (resolved game executable filename, `openwatch.exe`)
+ fixed-address vtable qword check and cached controller read (~KB) per second. A full
memory scan is **not** run periodically while Auto-monitor is off; it runs on a manual
**Capture Replay** click, and at most every 5 s only when Auto-monitor is explicitly
enabled. The **Live Game** scan is separate from polling and runs only on a **Scan Live
Game** click or on entering the Live Game tab (once per running game PID).

### Replay Manager metadata (`<match>.meta.json`)

Each export can have a metadata sidecar next to it in `export_dir`: `<match>.meta.json` for
`<match>.prp`, `<match>.partial.meta.json` for `<match>.partial.prp` (non-standard file
names use the sanitized stem). Schema (written atomically, UTF-8 JSON, `version: 1`):

| Field | Meaning |
| --- | --- |
| `version` | Schema version (`1`). |
| `match_id` | `<16hex>-<16hex>` match id (or sanitized stem for non-standard names). |
| `name` | Display name; default `Replay <first8>` of the match id. |
| `happened_at` | UTC ISO-8601 `YYYY-MM-DDTHH:MM:SSZ`. UI/CLI input without a timezone is local time and is converted to UTC; `YYYY-MM-DD` alone is accepted as local midnight. |
| `source` | `local-store` (local harvest sidecar), `http` (strict live/HTTP harvest), `capture` (viewer/`--capture-once`), `imported`, or `unknown`. |
| `duration_s` | Duration in seconds from the sidecar (`capture.duration_total_s`, `seconds`, or embedded manifest last chunk end). |
| `map`, `mode` | Optional numeric values from the embedded manifest header. |
| `updated_utc` | Last write time (UTC). |

- **Lazy creation / defaults:** a missing meta file is created when an export is listed
  (`list_replay_entries(..., true)`, `--list-replays`, Replays tab) or after a successful
  capture/harvest (`ensure_replay_meta`). `happened_at` derivation prefers the local-store
  sidecar `start`, then `end`, then `generated` (or the embedded manifest/sidecar wall
  clock), falling back to the `.prp` file mtime; bare exports default to
  `Replay <first8>`, `source: unknown`, `duration_s: 0`.
- **Never clobbers edits:** capture (`capture.cpp` complete exports), local harvest
  (`harvest.cpp`), and strict live harvest (`live.cpp`) call `ensure_replay_meta`, which
  creates `<match>.meta.json` only when it does not exist. Re-harvesting/capturing the same
  match atomically replaces the `.prp`/sidecar but preserves a user-edited meta file.
- **Sorting:** the Replays tab list and `--list-replays` sort by `happened_at` descending
  (fallback file mtime), then name.
- **Editing:** inline Name + Happened fields in the Replays tab (partial captures are
  read-only: "Partial capture — editing disabled.") or `--set-replay-meta`. Writes are
  atomic (`write_file_atomic`).
- **Deletion (`delete_replay_entry`):** a complete export removes `<match>.prp`,
  `<match>.manifest.json`, `<match>.meta.json`, and the raw `<match>\` capture folder if
  present; a partial export removes `<match>.partial.prp`, `<match>.partial.meta.json`, and
  its partial sidecar only — the complete sibling (`.prp`, `.manifest.json`, `.meta.json`,
  raw folder) is kept.

## CLI (same exe, no window when args are given)

Output goes to inherited stdout/stderr (pipes/redirection) or the attached parent console
(`AttachConsole` + `CONOUT$`). PowerShell `& iris.exe --selftest | ...`, Python
`subprocess.run`, and `Start-Process -Wait` wait for exit; from `cmd.exe` scripts use
`start /wait` or redirection. `--help`, `-h`, `/?` print usage. Unknown arguments print
usage and exit 2.

| command | behaviour |
|---|---|
| `--selftest [--fixture DIR]` | offline; default fixture `<parent of base>\ReplayArchive` (e.g. `%USERPROFILE%\Documents\Overwatch\ReplayArchive` for the default base; pass `--fixture` when `IRIS_HOME` changes base). Embedded vectors + fixture checks + in-process loopback HTTP capture (503 retry, resume, complete upgrade), strict-harvest checks (auto deadline, memory hints, complete/replace/404/hash/decode/cancel/deadline cleanup), and Replay Manager metadata checks (lazy meta defaults, rename/date validation, sorting, delete complete/partial). **64/64 checks** pass. Exit 0 iff all checks pass. |
| `--status [--pid N]` | JSON status: tool/version, base_dir, config (current keys), config_created/config_error, resolved `openwatch_exe`/`openwatch_dir`/`openwatch_present`, editor presence, game (`running`, `pid`, `process_count`, `base`, `build`, `source`), scan stats, controller (`found`, `address`, `kind`, `active`, `source`, `match_id`, `duration_s`, `clock_s`, chunks, warnings), exports (name, size, partial). Accepts global `--game PATH`. |
| `--capture-once [--pid N] [--root URL] [--out DIR] [--retries N] [--retry-delay S] [--timeout S]` | one fresh read-only attach + scan + poll against the resolved game process; streamed replay -> capture pipeline; local-file/idle -> clean report. Exit 0 report/capture ok, 2 attach/no controller, 3 capture failed. Accepts global `--game PATH`. |
| `--fetch-match <match> [--root URL] [--out DIR] [--manifest PATH] [--retries N] [--retry-delay S] [--timeout S] [--deadline S]` | no game; strict fetch: manifest (`--manifest` local file or `GET <root>r/<match>/manifest.json`) + **all** chunks from `<root>`, verify size/SHA-256, decode raw-block zstd, validate record stream, assemble `<out>\<match>.prp` + strict sidecar (no partial files; `.partial.prp`/temp removed on failure/cancel). `--timeout` per-request/chunk seconds (1..300, default 10), `--retries` attempts (1..10, default 2), `--retry-delay` seconds (default 0.5), `--deadline` overall seconds (default `live_harvest_timeout_s`, 0 = auto). Prints `[capture]` + `[harvest] ok` lines. Exit 0 only on complete `.prp`, 3 on failure, 2 bad args/manifest. |
| `--harvest-local [--state-dir DIR] [--out DIR] [--force]` | no game / no viewer / no memory scan: read the OpenWatch local replay store (`<state>\local\replays\index.json` + finished `.prp` files; default state `<base>\state`) and export each finished match to `<out>\<match>.prp` plus sidecar (default out `<base>\data\replays`). Validates size/header/record stream; same-content outputs are skipped unless `--force`; never writes to the state dir; `incoming\*.part` is never read. Prints `[harvest]` progress/results. Exit 0 if the harvest ran with no failed entries, 1 otherwise. |
| `--harvest-match <matchid> [--root URL] [--out DIR] [--manifest FILE] [--retries N] [--retry-delay S] [--timeout S] [--deadline S]` | strict headless HTTP harvest alias for `--fetch-match`: no game; fetch manifest (unless `--manifest FILE` given) + **all** chunks from `<root>` (default `replay_root`) over HTTP, verify/decode/assemble to `<out>\<match>.prp` + strict sidecar; same options/defaults as `--fetch-match`. Any failed/missing/invalid chunk, incomplete stream, or cancel aborts and removes temp/partial outputs (including `.partial.prp`). Exit 0 only when the complete `.prp` was assembled, 3 otherwise, 2 bad args/manifest. |
| `--scan-live [--pid N] [--game PATH] [--root URL] [--json]` | read-only live scan of the running game (accepts `--pid` or resolved game executable / `--game PATH`; `--root URL` overrides the config extra root): searches committed readable memory for `r/<16hex>-<16hex>/` row strings (and `r/<...>/manifest.json` references) and replay root URLs (e.g. `http://<server>:13728/`), probes roots in order (memory replay-port roots, config/`--root`, loopback 13728/23728 fallbacks, other observed roots up to 12), and verifies manifests over HTTP (3 s probe; `header.instance_id` must match). Prints `[scan-live]` roots/matches (or JSON with `--json`: `pid`, `game_exe`, `base`, `regions`, `mb_scanned`, `scan_sec`, `roots`, `roots_observed`, `matches` with `match_id`/`verified`/`status`/`root`/`chunks`/`wire_bytes`/`duration_s`/`build`/`map`/`mode`/`memory_hits`/`manifest_ref`, `verified`). Exit 0 when the scan itself succeeded (even with 0 matches), 2 attach/pid error. User-triggered one-shot; no background scan. |
| `--harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] [--timeout S]` | scan the running game + strict headless harvest for official/remote server replays: requires a running game/pid (`--pid` or resolved game executable / `--game PATH`); runs the same read-only scan first, then stores the first verified match (or `--match ID`, must be verified by the scan unless `--root` is given; `--root URL` overrides the root). With both `--match` and `--root`, a failed scan is tolerated and the direct fetch proceeds. Fetches manifest + **all** chunks over HTTP, verifies size/SHA-256, decodes raw-block zstd, validates, and assembles `<out>\<match>.prp` + strict sidecar (`<base>\data\replays` by default). Per-request/per-chunk timeout 10 s, 2 attempts/0.5 s; overall timeout `--timeout` or `live_harvest_timeout_s` (0 = auto). Any 404, timeout, hash/decode error, incomplete stream, or cancel aborts, deletes temp/partial files (including `.partial.prp`), and exits non-zero with a clear `[harvest-live] FAILED ... Harvest failed: ...` error. Exit 0 ok, 2 scan/args/not-verified, 3 harvest failed; never leaves a partial live export. |
| `--list-replays [--out DIR] [--json]` | lists exports in `export_dir` (or `--out DIR`) with metadata (lazily creating default `<match>.meta.json` when missing), sorted by `happened_at` descending then name. Text lines: `[replays] match=... name="..." happened_at=... local="..." source=... [duration=...] size=... partial=true|false file=...`; with `--json`: `{out_dir, count, replays:[{match_id, name, happened_at, happened_local, source, duration_s, map?, mode?, updated_utc, size, partial, file, meta, meta_exists}]}`. Exit 0. |
| `--set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--json]` | load/create metadata for the export (`<match>`, `<match>.prp`, or `<match>.partial.prp`; complete preferred) and set `--name NAME` (trimmed, must be non-empty) and/or `--date DATE` (local `YYYY-MM-DD` or `"YYYY-MM-DD HH:MM"`, stored as UTC ISO; other ISO forms with `T`/seconds/offset/Z accepted by the parser). Saves atomically (`updated_utc` refreshed), prints `[set-replay-meta] ok ...` or the entry JSON with `--json`. Exit 0 ok, 2 bad args/not found/invalid name or date, 1 load/save failure. |
| `--delete-replay <match> [--out DIR]` | delete an export: `<match>.prp` (or `.partial.prp`) plus sidecars/meta and, for a complete export, the raw `<match>\` folder; deleting a partial keeps any complete sibling. Prints `[delete-replay] ok file=...` or `FAILED ... error=...`. Exit 0 ok, 2 not found/bad args, 1 delete error. |
| `--inject-overlay [--pid N] [--game PATH] [--overlay PATH]` | explicit automation: inject the bundled editor overlay (`--overlay` or config `overlay_dll`, default `overlay\ow2_overlay.dll`; relative to `<base>`, exe folder, or repo) into the running game process (`--pid N`, or the resolved game exe / `--game PATH`; refuses if not running). Live use is unsupported/risky (help warns); no risk-ack flag required. Idempotent if the module is already loaded. Logs `cli pid=... dll=... ok=...` to `<base>\logs\overlay-inject.log`; exit 0 on success, 1 on failure. |
| `--inject-full-suite [--pid N] [--game PATH] [--overlay PATH] --accept-injection-risk` | LIVE-GAME iris Full Suite injection (overlay DLL + MSVC runtime preload). **Refuses without `--accept-injection-risk`** (alias `--i-understand-risk`): prints the live-game risk warnings (experimental/unsupported, may crash/destabilize the game, false-positive anti-cheat/automated bans or server-rule violations, own account/risk) and exits **2** without injecting. With the flag prints the warning, logs `full-suite cli requested pid=... dll=... risk=accepted`, then `full-suite cli pid=... dll=... ok=... risk=accepted` (plus `risk note` output on success) to stdout and `<base>\logs\overlay-inject.log`. Exit 0 ok, 1 failure/not running/DLL missing, 2 refused/missing risk flag. |
| `--print-play-command` | JSON with `base_dir`, resolved `openwatch_exe`/`openwatch_present`/`openwatch_dir`, `log_dir`, `state_dir`, `env` (`OPENWATCH_CONFIG_DIR=...`), `openwatch_ports`, exact `play_command` (using the resolved game path), current `openwatch_pids` and game pids, and `import_mode: "built-in"`. No Python fields. Accepts global `--game PATH`. |
| `--import <file.prp> [--state-dir DIR] [--account NAME] [--account-id N] [--name NAME] [--match LO-HI] [--instance N] [--team N] [--winner N] [--when ISO] [--replace] [--dry-run] [--allow-running] [--allow-training]` | built-in importer (same code as the GUI button). Default state dir `<base>\state`, account `config.account`. Exit 0 ok, 2 validation/index error, 3 `local\admin.json` present without `--allow-running`, 1 I/O. See `docs/REPLAY_IMPORT.md`. |
| `--prepare [--state-dir DIR] [--game PATH]` | prepare OpenWatch first-run client profile + data pack (`client prepare` / `data build`) using the resolved game executable. Defaults: state `<base>\state`, game `config.game_path` (auto-detected on config load when empty). Prints `[prepare]` progress/output; exit 0 ok, 1 failed, 130 cancelled. No log file is written by the CLI. |
| `--set-game PATH` | Verify `PATH` exists and save it as `game_path` in `config.json`, then exit (exit 1 if missing/unwritable, 2 if path missing from args). |
| `--game PATH` | One-run override accepted by `--status`, `--print-play-command`, `--capture-once`, `--scan-live`, `--harvest-live`, `--prepare`, `--inject-overlay`, `--inject-full-suite`, and (alone) the GUI; uses `PATH` for this invocation without changing `config.json`. |
| `--snapshot NAME [--snapshot-dir DIR] [--ctl-addr HEX] [--base HEX]` | offline diagnostic on `--status`/`--capture-once`: reads a `replay_archiver.py`-style memory snapshot (`<name>.bin` + `<name>_regions.json`, default `%TEMP%`) instead of a process. `--ctl-addr` skips the scan and derives the base from the controller vtable when `--base` is omitted. |

### Native import summary (details in `docs/REPLAY_IMPORT.md`)

`--import` and the GUI button call `run_import_native()` in-process (no subprocess). It
validates the `.prp` (magic `prp\x09`, flags, section, 20-byte frames, first-frame snapshot,
Practice Range/Tutorial mode rejection unless `--allow-training`), resolves the local
account (config/`--account`, profile `player_name`, CRC32-derived account ID or
`--account-id`), refuses while `<state>\local\admin.json` exists unless `--allow-running`,
loads and preserves `index.json` (refusing malformed JSON, refusing duplicate match unless
`--replace`), copies the file atomically to `<state>\local\replays\<32hex>.prp`, backs up
`index.json` to `index.json.bak-<UTC stamp>`, and atomically replaces `index.json`.
`--dry-run` prints the planned entry without creating directories or writing files.

## Headless replay harvest (1.0.1)

OpenWatch records every offline match to `state\local\replays\<id>.prp` and indexes it in
`state\local\replays\index.json`. iris 1.0.1 exports finished local matches
without launching the game or opening/playing a replay:

- **CLI:** `iris.exe --harvest-local [--state-dir DIR] [--out DIR] [--force]`
  reads `index.json` + finished `.prp` files from the local replay store and writes
  `<out>\<match>.prp` + `<match>.manifest.json` (defaults: state `<base>\state`, out
  `<base>\data\replays`). Partial/unfinished files are skipped; `--force` overwrites
  existing outputs.
- **HTTP CLI (strict since 1.1.0):** `iris.exe --harvest-match <matchid>
  [--root URL] [--out DIR]` fetches the manifest + **all** chunks headlessly over HTTP
  from `<root>` (default `replay_root`) and assembles the `.prp` + strict sidecar; any
  failed chunk/cancel aborts and removes partial/temp outputs (see Live Game below).
- **GUI:** **Replays** tab -> **Harvest Local Replays** button and **Auto-harvest local**
  checkbox; with `harvest_local_auto` true (default) finished local replays are harvested
  automatically when the local replay index changes (no memory scans).
- No `ReplayController`, memory scan, or replay viewer is needed for local harvest;
  `--capture-once` and the viewer capture path remain for live server-streamed replays.

OpenWatch 1.0.1 also removes the shared 2 MiB/s throttle from the replay HTTP route for
loopback requests, so local replay chunks load near-instantly, and fixes replay-list
refresh (`51902`/refresh now resends complete rows+records) so rows refresh on returning
to the menu or opening Career > Replays without creating another custom game.

## Live Game: official/remote server scan + strict HTTP harvest (1.1.0)

Replays played on an official/remote OpenWatch server exist only on that server: the game
streams them into `ReplayController` memory and neither OpenWatch nor the game keeps a
client-side disk cache. The **Live Game** tab (and `--scan-live` / `--harvest-live`)
discovers the match id + server replay root from the running game and then harvests the
replay headlessly over the server's View HTTP route.

### Workflow

1. Play on the OpenWatch server through the official OpenWatchLauncher as usual.
2. In game, open **Career → Replays** for the match so its replay row/record is loaded
   (the row/record carries the match id as `r/<16hex>-<16hex>/`). Pressing **Share** is
   optional — iris does not need or resolve the 6-character link code.
3. In iris open the **Live Game** tab and click **Scan Live Game** (or CLI
   `--scan-live [--pid N] [--game PATH]`). The scan is read-only and runs only on this
   click/tab entry; there is **no background memory scan** while playing.
4. Select the scanned replay row and click **Harvest Replay** (or CLI `--harvest-live`).
   iris fetches the manifest and **all** chunks over HTTP headlessly, verifies
   SHA-256, decodes raw-block zstd, validates the record stream, and assembles
   `<base>\data\replays\<match>.prp` + `<match>.manifest.json` sidecar (or `--out DIR`),
   then creates `<match>.meta.json` if missing (never overwriting a user-edited meta).
5. If any chunk fails or the harvest is cancelled, the harvest aborts, deletes
   temporary/partial files (including `<match>.partial.prp`), and shows a clear error.
6. **Live-game full-suite injection (experimental, risky):** click the warning-styled
   **Inject iris Full Suite (Live Game)** button on the Live Game tab. It opens a modal
   with the heading `LIVE GAME INJECTION — USE AT YOUR OWN RISK`, target line, risk
   bullets and a required checkbox **I understand the risks and accept full
   responsibility**; only then is danger-styled **Inject Anyway** enabled. **Cancel**/Esc
   closes without injecting. Confirmed attempts show a persistent **Risk** row/note and
   log `risk=accepted` to `logs\overlay-inject.log`; press **Insert** in game. Auto-inject
   runs only for the game launched by **Play Offline**, never into an already-running
   game. CLI equivalent: `--inject-full-suite [--pid N] [--game PATH] [--overlay PATH]
   --accept-injection-risk` (refuses without the flag, exit 2 + warnings); `--inject-overlay`
   remains explicit automation with live use unsupported/risky.

**Live-game injection disclaimer:** injecting `iris Full Suite` into a live OpenWatch /
official server session is experimental and unsupported. It may not work fully, may crash,
freeze or destabilize the game (the match in progress or unsaved progress can be lost), and
may trigger false-positive anti-cheat detections, automated bans, or violate server rules.
Only proceed on your own account and at your own risk; prefer Play Offline or a private
test environment.

Example server roots: direct hosted server `http://132.145.201.135:13728/`; through the
OpenWatchLauncher SSH tunnel `http://127.0.0.1:13728/`; or a host's `--replays-url`
proxy URL. The View route is GET/HEAD only, needs no login/cookie, and is keyed by the
128-bit match id (`r/<match0:016x>-<match1:016x>/manifest.json` and
`.../<chunk sha256>`); it has no listing endpoint and no code lookup.

### Scan (`--scan-live` / Scan Live Game)

- Read-only attach (`OpenProcess(0x0410)` / `ReadProcessMemory`) to the running game
  process (`--pid N`, or the resolved game executable / `--game PATH`; module name taken
  from the resolved executable or probed `mygame.exe` / `Overwatch.exe` / `overwatch.exe`).
- Scans committed readable `MEM_PRIVATE`/`MEM_MAPPED` regions (non-guard, non-noaccess)
  in 4 MiB blocks with a 300-byte carry (same region filter as the controller scan) and
  extracts memory hints: `r/<16hex>-<16hex>/` row strings (and `r/<...>/manifest.json`
  references, which include the `ReplayController` source URL strings) plus
  `http(s)://host:port/` replay root prefixes. The ReplayController source/header match id
  therefore shows up as a candidate match/source hint.
- Candidate root probe order: memory-discovered roots on replay ports `13728` / `23728`
  (highest hit count first), config `replay_root`, loopback fallbacks `http://127.0.0.1:13728/`
  and `http://127.0.0.1:23728/`, then other observed memory roots (excluding ports 80/443
  and Blizzard hosts) up to 12 roots. Each candidate match is verified over HTTP:
  `GET <root>r/<match>/manifest.json` (3 s per-manifest probe timeout) must parse and its
  `header.instance_id` must equal the match id; rows are marked `verified`, `expired`
  (HTTP 404) or `unreachable`, with verified rows sorted first, carrying match id, root,
  chunks, wire bytes, duration, build/map/mode and memory-hit count.
- Results are shown as selectable replay rows in the Live Game tab; `--scan-live` prints
  them. Only a user-triggered scan (button click or entering the Live Game tab) performs
  the memory scan; nothing scans game memory in the background while playing.

### Harvest (`--harvest-live` / Harvest Replay) and strict handling

- Needs a match id and replay root: from the selected scan row (GUI) or from `--match ID`
  / `--root URL` (CLI). With only `--pid` / the running game, a scan supplies them.
- **Headless HTTP fetch:** `GET <root>r/<match>/manifest.json`, then
  `GET <root>r/<match>/<sha256>` for every manifest chunk (sequential), verifies chunk
  size + SHA-256, decodes raw-block zstd frames, validates the record stream, and
  assembles the `0xa9` header + record streams + 20-byte terminator into
  `<out>\<match>.prp` + `<out>\<match>.manifest.json` sidecar and creates
  `<out>\<match>.meta.json` if missing. `--harvest-match` / `--fetch-match` need no game
  once the match id + root are known; `--harvest-live` requires the running game/pid for
  its scan (see CLI table); no auth is used.
- **Strict all-or-nothing:** live/HTTP harvest requires every chunk `0..N-1`. If any chunk
  returns 404, times out, fails size/SHA-256 verification, fails zstd/record-stream
  validation, if the stream is incomplete, or if the harvest is cancelled, the harvest
  **aborts**, deletes the temporary work directory (`.iris-harvest-<match>-<pid>-<tick>-<n>.tmp`
  in the output folder), deletes `<match>.partial.prp`, deletes the `.prp`/sidecar if no
  prior complete export existed, and reports a clear error
  (`incomplete replay (x/y chunks): ...; partial output removed`). A live harvest never
  leaves a partial `.prp` export behind. A previously complete export is preserved on
  failure and atomically replaced only on success. The sidecar is written with
  `strict: true`, `complete: true`, `state: "complete"`, `deadline_s`, `elapsed_s` and
  `wire_bytes`. `--harvest-match` (and `--fetch-match`) follow the same strict rule;
  `--capture-once` / viewer capture keep their partial-capture behavior.
- **Retries:** each request attempts `retries` times (strict harvest default 2 attempts,
  0.5 s delay); 404 and other 4xx except 408/429 are not retried.
- **Why strict:** a truncated replay silently exported as complete would fail later or
  mislead; the live harvest consumes a server-produced full stream, so a missing chunk
  means the export is not usable. Strict mode also leaves only `<match>.prp` +
  `<match>.manifest.json` in the export folder (no `wire/`, `decoded/` or per-match
  manifest workspace), unlike `--capture-once` viewer capture.

### Timeouts and measured timings

- **Per-request/per-chunk timeout: 10 s** (`chunk_timeout_s` = 10; connect/idle/stall
  timeout of the async WinHTTP GET, which is cancel-aware and also bounded by the overall
  hard deadline). Remote OpenWatch serves chunks sequentially under a shared **2 MiB/s
  pacer**; the request rate limit is 600/min per IP (loopback 6000/min).
- **Overall timeout: adaptive/configurable**, `live_harvest_timeout_s` (default `0` =
  auto) or `--timeout SEC`. Auto deadline = `max(10 s, ceil(total_wire_bytes / 1.5 MiB/s)
  + 10 s)`: it scales with the manifest/chunk totals plus the 2 MiB/s remote pacer, so
  large remote replays are not cut off; an explicit positive number (1..3600) fixes the
  overall budget in seconds. The manifest probe uses at most 2 × 10 s (20 s) before the
  auto deadline is known.
- **Measured timings (official remote server + local loopback):**
  - Official remote root `http://132.145.201.135:13728/`, match
    `07723ea2154c13f8-0603c9885ed21694` (1.35 MB / 1,351,472 B wire, 8 chunks): manifest
    70.6 ms, chunks 0.9003 s, manifest+chunks 0.9709 s (effective 1.43 MiB/s; per-chunk body
    rate 2.10–2.20 MiB/s = the 2 MiB/s pacer plus the free first 16 KiB slice). Installed
    `iris.exe --harvest-match` took **0.807-0.836 s** total including fetch, decode, assembly
    and writes (1.54–1.60 MiB/s), 8/8 chunks, `.prp` 1,351,544 B.
  - Local loopback 30 MB replay (36 chunks, 30,324,060 B): chunks verified in **0.338 s**
    (85.5 MiB/s, per-chunk 0.7–25.3 ms); total `--harvest-match` **0.96 s** (loopback is
    unpaced).
  - 30 MB at 2 MiB/s: pace floor **14.46 s**; ~18–20 s at the measured 1.43–1.60 MiB/s
    aggregate; auto deadline **30 s**. 64 MiB: 32 s floor, deadline 53 s. 128 MiB recording
    cap: 64 s floor + overhead, deadline 96 s.
  - Scan: native C++ full-memory scan measured **~1.66–1.68 s** for ~4.4 GB / ~15k regions
    (vs 98.9 s for a naive Python ctypes scan).
- A fixed **10 s overall** timeout (the per-request default) is therefore too short for
  large remote replays: 30 MB already has a 14.5 s pace floor and 128 MiB has a 64 s pace
  floor before RTT/decode/retry overhead. That is why 10 s applies per request/chunk,
  while the overall budget defaults to auto (`live_harvest_timeout_s: 0`): 1.35 MB → 11 s,
  30 MB → 30 s, 64 MiB → 53 s, 128 MiB → 96 s.

### Sharing and moving harvested files

- In-game 6-character Share/Import link codes are resolved only by the **same server's**
  lobby store (no cross-server federation, no HTTP lookup endpoint, no upload route), so
  iris cannot resolve a code and cannot upload a `.prp` to a remote server.
- To send a harvested `.prp` to someone on another server or a local offline server:
  transfer the file out-of-band, stop the recipient's OpenWatch server, and import it
  (`--import` or **Import to Offline Server**), then start the server and open
  Career → Replays. A native harvested `.prp` (from `--harvest-local`) has a zero header
  `instance_id`, so CLI import needs `--match <16hex>-<16hex>`; captured/assembled `.prp`
  files carry the match id in the header. In-game playback of externally imported `.prp`
  files remains UNVERIFIED here.

## Overlay injection (1.0.1; full-suite live flow in 1.1.0)

See `docs\OVERLAY.md` for the bundled `overlay\ow2_overlay.dll` (camera/replay editor
controls; **Insert** toggles the menu). Auto-injected **only** after Play Offline when
`overlay_enabled` is true (default) using `overlay_dll` (default
`overlay\ow2_overlay.dll`); the launcher never auto-injects into an already-running game.

Manual live-game injection runs through the **Live Game** tab's warning-styled **Inject
iris Full Suite (Live Game)** button, which opens the risk modal (risk bullets, required
checkbox **I understand the risks and accept full responsibility**, **Inject Anyway**
enabled only when checked, **Cancel**/Esc closes without injecting). Confirmed attempts
set a persistent **Risk** row/note and log `risk=accepted` to `logs\overlay-inject.log`
(`full-suite live ... risk=accepted`). CLI: `--inject-full-suite [--pid N] [--game PATH]
[--overlay PATH] --accept-injection-risk` (refuses without the flag, exit 2 + warnings; log
`full-suite cli ... risk=accepted`), or explicit automation `--inject-overlay [--pid N]
[--game PATH] [--overlay PATH]` (live use unsupported/risky; log `cli ...`).

**Live-game injection disclaimer:** experimental/unsupported; may not work fully, may
crash/freeze/destabilize the game and lose match progress, may trigger false-positive
anti-cheat detections, automated bans, or violate server rules; own account and own risk
only; prefer Play Offline or a private test environment.

## Capture logic

### Read-only memory access (live)

- Process discovery: Toolhelp32 lookup of the resolved game executable filename (for
  example `mygame.exe` or `Overwatch.exe`); image base from the target module list (never
  a fixed PID/base).
- Handle: **`OpenProcess(0x0410)` only** = `PROCESS_VM_READ | PROCESS_QUERY_INFORMATION`.
  APIs: `ReadProcessMemory`, `VirtualQueryEx`, Toolhelp32. No write, injection, or Print
  Screen APIs exist in the binary.
- Scan: `VirtualQueryEx`; committed, readable
  (`PAGE_READONLY/READWRITE/WRITECOPY/EXECUTE_READ/EXECUTE_READWRITE/EXECUTE_WRITECOPY`),
  non-guard, non-noaccess `MEM_PRIVATE`/`MEM_MAPPED` regions; 4 MiB blocks with 7-byte
  carry; 8-byte-aligned qword search for `base + 0x2618a60`; <= 64 hits; validated hits
  require vtable match, `status_f8 <= 0xFFFF`, session/stream pointers zero or canonical
  (`0x10000 < p < 0x7FFFFFFFFFFF`, 8-aligned). Measured ~1.5 s for ~4.4 GB / ~14.9k regions.
- Controller `+0x18` source string (char* or inline fallback), `+0xd8` wrapper/session,
  `+0xe0` local stream, `+0xf8` status:
  - wrapper `+0x20` 0xa9 header (`prp\x09`, `tickMS` 1..1000) -> match id from
    `instance_id`; `+0x1f8` data source, `+0x258` duration, `+0x260` clock.
  - data source vtable RVA `0x2618e58`, `+0x10` base string (read only after validation),
    `+0x48` chunk array, `+0x50` count, `+0x58` capacity; valid when count 1..4096 and cap
    >= count.
  - chunk object (0x100 B): hash via `char*` at `+0x00` (64 hex) else raw 32 bytes at
    `+0xd0`; offset `+0x20`, time `+0x28`, end `+0x30`, size `+0x38`, keyframe ptr
    `+0x40`/count `+0x48` (<= 8192, 16 B `{double t; u64 o}`), state `+0xf0`, stream
    descriptor `+0xf8`.
  - Classification: `http-chunks` (server-streamed), `local-file`, `no-datasource`,
    `unsupported-datasource`, `initializing`, `idle`. Runtime manifest reconstructed with
    archiver defaults (`version=1, epoch=1, final=true, paused=false, desc_*=0`).
  - Live decoded chunk: only `state == 3`; descriptor `+0x1c` length, `+0x20` pos, `+0x28`
    buffer; canonical buffer, `0 < length <= 64 MiB`, `length <= chunk.size`, full read,
    state re-checked `== 3`, valid record stream. Expected length: next chunk offset -
    offset, else `size - 15` (chunks 0-2) / `size - 18` (later); mismatch noted, not fatal.

### Manifest

1. `--manifest PATH` (or local bytes) when provided (`manifest-file`).
2. Else `GET <root>r/<match>/manifest.json` (`http`); must parse and its
   `header.instance_id` must equal the requested match.
3. Else runtime-reconstructed manifest from the live controller (`runtime`).

The manifest used is stored verbatim (runtime: pretty-printed) at
`<out>\<match>\manifest.json`. Notes record server-manifest failures and runtime-vs-server
differences.

### Chunks

- Existing validated decoded buffers (`<out>\<match>\decoded\chunkNN.bin`) load first; live
  `state == 3` buffers are read next (preferred; a differing old decoded file is kept as
  `chunkNN.prev-<sha8>.bin`); HTTP wire decode fills the rest.
- HTTP: `GET <root>r/<match>/<sha256>`, `Accept: */*`, WinHTTP, no proxy. Transient
  errors/5xx retried with exponential backoff; **404 terminal**. Response must match
  manifest `size` (if non-zero) and `sha256`. Wire saved at
  `<out>\<match>\wire\<sha256>.zst`; existing wire reused only when its SHA-256 matches
  (resume).
- **zstd wire decode** (`zstdraw.cpp`): single frame (magic `28 b5 2f fd`), generic frame
  header (FCS 0/1/2/4/8 bytes, single-segment/window descriptor, dict-id skip), **raw blocks
  (type 0)** and RLE blocks (type 1), <= 128 KiB/block; **compressed blocks (type 2)
  rejected with a clear error** (`compressed zstd block (type 2) at block N is not
  supported; only raw-block frames are handled`); checksum flag, trailing bytes, truncation,
  size mismatch rejected. OpenWatch `stream.go:zstdRaw` writes single-segment frames with
  4-byte FCS + raw blocks <= 128 KiB (fixture bytes start `28 b5 2f fd a0 ...`).
- Decoded bytes must pass `parse_record_stream`: 20-byte LE records
  `{u32 seq_flags, u32, u32 payloadSize, u32, f32 timeDelta}`; `seq = seq_flags & 0x7FFFFFFF`
  non-decreasing; `payloadSize == 0` is a terminator and must be last;
  `payloadSize <= 0x3FFFEC`; `0 <= timeDelta <= 86400`; payload in bounds; >= 1 record;
  cumulative time sums `timeDelta` after the first record.

### Assembly and outputs

- Header (0xa9 bytes) from `manifest.header` (mirrors `replay_archiver.build_header_from_manifest`
  + OpenWatch `stream.go:manifest()`): magic `prp\x09`; `build` = header build or `104319`
  (`ClientBuild`) when 0; tagged qwords `(0x08000000<<32)|map` and `(0x02300000<<32)|mode`
  when non-zero; `param`, `tickMS` (default 1), `stepMS`, `team0_color`, `team1_color`;
  `instance_id` `seq_lo/seq_hi/src_lo/src_hi` at `0x38..0x47`; flags byte at `0x48` with
  the **section bit `0x02` cleared** (`flags & ~0x02`); bytes `0x49..0xa8` zero (signature
  not emitted).
- Stream: decoded chunks `0..prefix-1` (contiguous prefix from chunk 0) parsed as one
  record stream; if not already terminated, a 20-byte terminator
  `{u32 last_seq (bit31 clear), 0, 0, 0, f32 0.0}` is appended.
- Complete capture: `<out>\<match>.prp`; a stale `<out>\<match>.partial.prp` is deleted only
  after the complete file is in place.
- Partial capture: `<out>\<match>.partial.prp` -- never written as `<match>.prp`;
  `complete=false`, `state="partial"`, `is_partial_prefix=true`.
- Sidecar `<out>\<match>.manifest.json`: `{schema:1, tool, generated, match_id,
  manifest_source, complete, state, manifest:<original manifest>, capture:{match_id,
  complete, state, total_chunks, decoded_chunks, wire_chunks, contiguous_prefix,
  missing_decoded, missing_wire, captured_until_s, duration_total_s, prp_file, prp_sha256,
  prp_size, records, keyframes, last_seq, cumulative_time_s, appended_terminator,
  is_partial_prefix?, manifest_source, root, out_dir, match_dir, downloaded, skipped_wire,
  decoded_from_wire, live_decoded, failed:{idx: msg}, notes, game_pid?, game_build}}`.
- All writes atomic: temp file in destination directory + `FlushFileBuffers` +
  `MoveFileExW(MOVEFILE_REPLACE_EXISTING|MOVEFILE_WRITE_THROUGH)`.
- No `index.json`; exports are listed from top-level `*.prp` files.

### Known OpenWatch quirk (not a iris bug)

OpenWatch's replay server `BuildStream` re-trims already-trimmed captures via
`firstPlayerKeyframe`, which loses a couple of seconds when the replay is served/played
through the Replays tab. The native importer reports this as a `note` whenever
`firstPlayerKeyframe > 0` (fixture: `BuildStream serves from frame index 127 -> 4348 frames,
7 chunks, 68.544 s` of the file's `70.560 s`). iris assembles `.prp` exactly as the
old archiver did; the fixture `replay.prp` SHA-256 matches `9e705b7e...a833`. Details and
the re-trim measurement are in `docs/REPLAY_IMPORT.md`.

### Implementation notes

- Capture (`--capture-once` / viewer capture) may write partial files as
  `<match>.partial.prp`; complete files are `<match>.prp` with a
  `<match>.manifest.json` sidecar and raw `wire/` + `decoded/` chunks.
- Strict live/HTTP harvest (`--harvest-live`, `--harvest-match`, GUI **Harvest Replay**)
  is all-or-nothing: it assembles only after every chunk verifies/decodes and removes
  temp/partial files (including any `<match>.partial.prp`) on failure or cancel.
- `OpenProcess` uses only `0x0410` (read/query).
- Section flag is masked in the assembled header (value-identical for manifests already
  cleared, e.g. fixture/server manifests).
- zstd decoding is raw/RLE-block only (OpenWatch's encoder); compressed blocks fail per
  chunk with a clear message (wire still saved).
- JSON float output uses shortest round-trip (`std::to_chars`, fallback `%.17g`).
- Auto-monitor retries incomplete streamed captures every 30 s.
- Import is the built-in native importer (no external runtime dependency).

## Limitations

- Live capture is client-side only: it captures streamed replays the running game exposes
  (live decoded buffers) and/or that the replay server still serves during capture. Local
  mode-7 replays are reported as `local-file` and not dumped by live capture; use
  `--harvest-local` / the GUI harvest buttons (no game needed) for finished matches in
  the OpenWatch local replay store. Expired server data (404) cannot be recovered.
- Headless local harvest only exports finished matches present in the OpenWatch local
  replay store (`state\local\replays\index.json` + `.prp`); it never launches/plays a
  replay, uses no ReplayController, and needs no memory scan. `--harvest-match` /
  `--harvest-live` require the manifest/chunks to be served by the given root; the
  remote server's 2 MiB/s pacer, 600 req/min rate limit, retention (recent-10/pin/1 GiB
  cap) and 404 on dropped replays still apply, and a 6-letter share code cannot be
  resolved over HTTP.
- Live Game scan reads only the running game process (read-only `0x0410`) and verifies
  candidates over HTTP; it needs the replay row loaded in game (or a known match id/root
  for `--harvest-live`/`--harvest-match`). Scan is user-triggered only (no background
  memory scan while playing); no remote replay is cached on disk by the game/client.
- Live/strict HTTP harvest does not decode real compressed zstd blocks (raw/RLE blocks
  only, matching OpenWatch's encoder); any chunk failure aborts and cleans up rather than
  exporting a partial live file.
- **Live-game full-suite injection is experimental and unsupported:** it may not work
  fully, may crash, freeze or destabilize the game (losing match progress), and may trigger
  false-positive anti-cheat detections, automated bans, or violate server rules. Use only
  on your own account and at your own risk; prefer Play Offline or a private test
  environment. The GUI modal requires the **I understand the risks and accept full
  responsibility** checkbox + **Inject Anyway**; CLI `--inject-full-suite` refuses without
  `--accept-injection-risk` (exit 2). `--inject-overlay` remains explicit automation with
  live use unsupported/risky. Auto-injection happens only after Play Offline.
- **Replay Manager metadata** (`<match>.meta.json` / `<match>.partial.meta.json`) is
  launcher-only (OpenWatch ignores it); only display name and happened time are editable,
  partial captures are read-only in the details pane, and deleted exports cannot be undone
  (the dark confirm modal warns what will be removed). Duplicate/partial siblings follow
  the deletion rules above.
- The bundled overlay requires Windows 10 x64+, Direct3D 11 / D3DCompiler_47 (present on
  Windows 10+), and the Microsoft Visual C++ 2015-2022 x64 runtime (normally present with
  the game). Overlay injection failures are logged to `logs\overlay-inject.log` and do
  not block normal game play. See `docs\OVERLAY.md`.
- Only `channels[0]` is handled; one data source per session.
- Wire chunks with real zstd compression are not decoded.
- In-game playback of generated/imported `.prp` files remains UNVERIFIED here; validation
  is against the documented record-stream rules and byte-equality with the verified fixture.
- Auto-monitor runs only in the GUI (CLI is one-shot).
- Closing the launcher (or Stop) terminates the OpenWatch process tree it started; because
  that is a hard termination, `state\local\admin.json` may remain stale. The GUI import
  passes `allow_running` only after verifying no `openwatch.exe` is running; CLI import
  requires explicit `--allow-running`.
- Import requires the OpenWatch server stopped, and the server must be restarted afterward
  to see the new entry.
- First-run preparation needs a readable game install and takes minutes (~1 GB of state).
- Missing bundled OpenWatch binary cannot be auto-repaired; reinstall iris.

## Verification Summary

- **Selftest** — `iris.exe --selftest --fixture <ReplayArchive>` runs the offline
  checks (fixture wire chunks -> decode -> SHA-256 -> assemble, loopback HTTP
  retry/404/resume, complete upgrade path), 1.1.0 strict-harvest checks (auto deadline
  formula `1.35 MB = 11 s`, `30 MB = 30 s`, `0 = 10 s`; memory hint extraction; complete
  harvest writes `<match>.prp` + sidecar + meta only; re-harvest atomically replaces a
  prior complete export, removes a stale `.partial.prp` and keeps edited meta; 404 /
  SHA-256 mismatch / decode failure / cancel / overall-deadline failures remove
  partial/temp outputs and preserve a prior complete export), and Replay Manager metadata
  checks (lazy `<match>.meta.json` defaults from local-store/strict-HTTP/bare sidecars
  incl. `Replay <id8>`, `happened_at`, source, duration, map/mode; rename + local date
  edit saved atomically, reloaded, preserved by `ensure_replay_meta`; date validation
  offsets/local midnight/Z/rejections; sorting by `happened_at` desc; delete complete
  removes `.prp`/sidecars/meta/raw folder while partial delete keeps the complete export;
  temp cleanup). **64/64 checks pass.** With a custom `IRIS_HOME`, pass `--fixture`
  explicitly.
- **Replay Manager / metadata (1.1.0)** — `--list-replays [--out DIR] [--json]`,
  `--set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--json]`, and
  `--delete-replay <match> [--out DIR]` share the same `replaymeta` module as the Replays
  tab split view (details editor, Save Details, dark Delete Replay confirmation modal,
  partial tag, `Partial capture — editing disabled.`).
- **Headless local harvest (1.0.1)** — `--harvest-local` exports finished local store
  matches to `<out>\<match>.prp` + sidecar without a game process; GUI **Harvest Local
  Replays** button and **Auto-harvest local** checkbox (`harvest_local_auto`, default
  true) use the same path.
- **Live Game scan + strict harvest (1.1.0)** — `--scan-live [--pid N] [--game PATH]
  [--root URL] [--json]` performs the read-only memory scan (`r/<matchid>/` rows, replay
  root URLs, `ReplayController` source hints) and HTTP manifest verification;
  `--harvest-live [--match ID] [--root URL] [--pid N] [--out DIR] [--timeout SEC]` and
  `--harvest-match ... [--deadline S]` perform the strict all-chunks HTTP harvest; GUI
  **Live Game** tab exposes **Scan Live Game**, selectable results, **Harvest Replay**
  (`Strict · no partial files`), and **Inject iris Full Suite (Live Game)** with its risk
  modal. Any chunk failure/cancel aborts, deletes temp/partial files (including
  `.partial.prp`), and errors. Per-request/per-chunk timeout is 10 s; overall timeout is
  `live_harvest_timeout_s` (0 = auto adaptive, auto-upgraded in existing configs) or
  `--timeout SEC` (`--deadline SEC` on `--harvest-match`). Measured timings are summarized
  above.
- **Live-game injection risk flow (1.1.0)** — clicking **Inject iris Full Suite (Live
  Game)** opens the warning modal instead of injecting; **Inject Anyway** stays disabled
  until **I understand the risks and accept full responsibility** is ticked; Cancel/Esc
  closes without injecting; confirmed attempts set a persistent **Risk** row/note and log
  `risk=accepted`; CLI `--inject-full-suite` refuses without `--accept-injection-risk`
  (exit 2 + warnings) and logs `risk=accepted` with the flag; auto-injection remains
  Play Offline only.
- **Fast local chunks / replay refresh (1.0.1)** — loopback replay HTTP requests are not
  throttled to 2 MiB/s; replay rows refresh on menu return / Career > Replays open
  (`51902` refresh resends complete rows+records).
- **Overlay injection (1.0.1; Live Game full-suite flow in 1.1.0)** —
  `overlay\ow2_overlay.dll` is present in the payload and installed layout; Play Offline
  auto-injects it (`overlay_enabled` default true, `overlay_dll` default
  `overlay\ow2_overlay.dll`); manual live-game injection uses the Live Game warning modal
  (**Inject iris Full Suite (Live Game)**) or CLI `--inject-full-suite ... --accept-injection-risk`
  / explicit `--inject-overlay [--pid N] [--game PATH] [--overlay PATH]`; all log to
  `logs\overlay-inject.log`. The overlay itself exposes camera/replay controls and
  **Insert** toggles the editor menu.
- **Generic game executable** — auto-detection resolves `mygame.exe` or `Overwatch.exe`
  (case-insensitive) under common Overwatch install folders and persists `game_path`;
  a renamed dummy `Overwatch.exe` process is detected by `--status` and used by
  `--print-play-command` / `--prepare`; explicit `/GAMEEXE=` installs write the chosen
  `game_path` only when no `config.json` exists (existing config is never overwritten);
  profile mismatch re-runs `client prepare`.
- **Native import** — `--import <replay.prp> --dry-run` validates and prints the planned
  entry without writes; real import writes the file and atomically updates `index.json`
  with backup, duplicate refusal/replace and admin-lock checks.
- **Capture** — read-only attach (`OpenProcess(0x0410)` read access, `ReadProcessMemory`),
  memory manifest/chunk scan, loopback HTTP chunk fetch with retry/resume, zstd raw-block
  decode + SHA-256 verification, `.prp` / `.partial.prp` assembly.
- **Offline play** — bundled OpenWatch first-run preparation (`client prepare` when profile
  missing or mismatched, `data build` when cache/collision missing) and isolated port set
  (bnet 1119, signon 23726, relay 21119, lobby 23724, game 23730, replays 23728,
  ingest 23727).

### Not exercised in automated tests

- Full interactive `Play Offline` game launch/stop cycle through the GUI (server startup and
  first-run command sequencing were verified separately with stubs/real `client prepare`).
- Live streamed-replay auto-capture against a real replay server.
- GUI `Play in Editor` and `Open Replays Folder` clicks.
- In-game playback of imported/generated `.prp` files.
- Interactive in-game overlay controls/keybindings after injection beyond the Insert
  menu toggle; live overlay injection into a running game is tested separately from the
  automated launcher selftest.
- Interactive Live Game GUI click-through (Scan Live Game / Harvest Replay / Inject iris
  Full Suite warning modal) against a real official remote server beyond CLI/live
  evidence; the scan/heap-string and strict-harvest paths are covered by `--scan-live` /
  `--harvest-live` and the live harvest research. The risk modal/checkbox/Esc flow and
  the Replay Manager inline editing/clipboard/confirm-modal interactions are UI code paths
  not covered by automated selftest.
- Live full-suite injection into a real live/official session (experimental/unsupported;
  risky) — only the refusal/logging/refusal-without-flag behavior is deterministic.
