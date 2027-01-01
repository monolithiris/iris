# iris -- launcher, native importer and read-only replay capture

`iris.exe` is a native Win32 (C++17, static CRT `/MT`, GUI subsystem, version `1.0.0`)
launcher for OpenWatch, a strictly read-only replay capture tool, and a built-in `.prp`
importer for OW 1.74 build 104319. It is built on a vendored, patched OpenWatch v1.0.8
snapshot. One executable, no Python at runtime, no runtime DLLs, no console window in GUI
mode. Source: `src/launcher/`. The launcher works with `mygame.exe`, `Overwatch.exe`, or
any compatible Overwatch 1.74 client executable name: the configured or auto-detected
game executable's filename supplies the process/module name used by status, capture,
attach, and conflict checks.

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
  config.json                    created on first run, or minimal from installer /GAMEEXE= when missing; upgraded in place
  data\replays\                  exports: <match>.prp / <match>.partial.prp + <match>.manifest.json
    <match>\                     raw manifest.json, wire\<sha256>.zst, decoded\chunkNN.bin
  state\                         OPENWATCH_CONFIG_DIR: profiles, local\replays, local\cache, local\collision, logs
  logs\openwatch-dll\            --log-dir for the OpenWatch DLL log
  logs\openwatch-prep.log        first-run preparation log (written by the GUI)
```

Source/build repo:

```text
<repo>\
  bin\iris.exe            build output (+ bin\obj\ intermediates)
  src\launcher\                  C++ sources + build.bat
  src\build\build_openwatch_win.py
  src\release\prepare_payload.py assembles the runtime payload
  vendor\openwatch\              OpenWatch source + patches; build\openwatch.exe (dev build)
  release\                       Inno Setup script, build_installer.py, VERSION
  docs\                          these documents
```

`<repo>` is resolved by `repo_dir()`: `IRIS_REPO`, else the exe folder or its parent
(when the exe is in `bin\`), else the `iris` repo folder; a candidate counts only if
`vendor\openwatch\go.mod` exists. Without a repo the value is empty (installed layout).

## Build

```bat
src\launcher\build.bat
```

Calls VS 2022 Build Tools `vcvars64.bat`, then compiles
`util.cpp sha256.cpp zstdraw.cpp json.cpp prp.cpp http.cpp memory.cpp capture.cpp import.cpp
selftest.cpp gui.cpp main.cpp` with
`cl /nologo /std:c++17 /O2 /MT /EHsc /Brepro /DUNICODE /D_UNICODE /DWIN32_LEAN_AND_MEAN /DNOMINMAX /utf-8 /W3 /Gy`
and links `/SUBSYSTEM:WINDOWS /OPT:REF /OPT:ICF /INCREMENTAL:NO user32.lib gdi32.lib shell32.lib advapi32.lib winhttp.lib ws2_32.lib`.
`/Brepro` makes builds deterministic. CI runs the same script, or a temporary copy with the
`vcvars64.bat` path discovered via `vswhere` when the default BuildTools path is absent.

Source modules: `util` (paths, atomic writes, env block, CLI output), `sha256`, `zstdraw`
(raw-block zstd frame decoder), `json`, `prp` (0xa9 header, record-stream validator,
assembler), `http` (WinHTTP GET + retry), `memory` (read-only game process + snapshot
source), `capture` (config, capture pipeline, export listing), `import` (native importer,
OpenWatch path resolution, first-run bootstrap, command builders), `selftest`, `gui`, `main`.

## Configuration (`config.json`)

Created with defaults if missing; an older/minimal file is rewritten in place when standard
keys are missing. Existing values are kept; a dev-repo OpenWatch default is normalized to
empty (auto). Unknown keys are ignored and dropped when the file is rewritten; missing keys
use defaults; out-of-range numbers fall back/clamp; a malformed file is reported
(`config_error` in `--status`, footer `config error (defaults used)` in the GUI) and defaults
are used without overwriting it. UTF-8 BOM is accepted.

| key | default | meaning |
|---|---|---|
| `game_path` | `""` (empty = auto-detect; detected path persisted) | Path to the Overwatch 1.74 game executable (`mygame.exe`, `Overwatch.exe`, or any compatible client executable name), used for OpenWatch play/prepare, status, capture, attach, and conflict checks. Empty triggers auto-detection; see "Game executable resolution" below. |
| `account` | `Player` | `--account` for OpenWatch play and the importer |
| `replay_root` | `http://127.0.0.1:13728/` | replay server root (trailing `/` added); requests `r/<match>/manifest.json` and `r/<match>/<sha256>` |
| `export_dir` | `<base>\data\replays` | export folder; relative values resolve against `<base>` (created config stores the absolute path) |
| `repo_dir` | resolved, maybe empty | source/build repo path (see above) |
| `editor_exe` | `""` | optional editor for "Play in Editor"; button disabled while empty/missing |
| `auto_monitor` | `false` | persisted Auto-monitor checkbox state |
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

Fixed 536x367 outer window (client 520x328) titled `iris`:

- **Status lines**: game (`<resolved exe filename> PID n | base 0x... | build 104319` or not running),
  replay (`STREAMED <match> -- decoded buffers ready a/b`, `local file ...`, `controller
  idle`, ...), capture/import/prep result, footer (`OpenWatch: not running | running (PID n)
  | external server running (PID n)`, optional `[openwatch.exe MISSING]`, replay root,
  `editor set`, footer notes, `config error (defaults used)`).
- **Play Offline** -- enabled only when the resolved game executable is not running, no `openwatch.exe` is
  running, no iris child is active and no worker is busy. Refuses if the resolved game executable is
  already running (one game at a time) or another `openwatch.exe` is running. Missing
  binary/dir shows a reinstall message. If first-run data is missing it runs preparation
  (above), then starts:
  `"<openwatch_exe>" play --game "<game_path>" --account "<account>" --bnet-port 1119 --signon-port 23726 --relay-port 21119 --lobby-port 23724 --game-port 23730 --replays-port 23728 --ingest-port 23727 --log-dir "<base>\logs\openwatch-dll"`,
  with cwd = `openwatch_dir`,
  `OPENWATCH_CONFIG_DIR=<base>\state`, `CREATE_NO_WINDOW | CREATE_SUSPENDED`, assigned to a
  job object (`KILL_ON_JOB_CLOSE`) then resumed. Only `<base>\state` (if missing) and the
  log directory are created; existing state contents are never touched by iris.
  **Why `--signon-port 23726`:** the live OpenWatchLauncher/SSH tunnel occupies loopback
  13724/13726/13728/13729/13731 (and 1120), and OpenWatch's embedded server always binds
  its password sign-in port (default 13726). `vendor\openwatch\cmd\openwatch\play.go` is
  patched to accept `--signon-port`; the full isolated set above lets Play Offline run
  beside the old launcher (CONFIRMED: a `serve` with this exact port set and
  `OPENWATCH_CONFIG_DIR=<base>\state` binds 1119, 21119, 23724, 23726, 23727, 23728 TCP +
  23730 UDP and serves the replay route at `http://127.0.0.1:23728/`; without
  `--signon-port` it fails with `the password sign-in port TCP 13726: ... Only one usage of
  each socket address`).
- **Stop** -- `TerminateJobObject` on the job holding only the process tree started by Play
  Offline (fallback `TerminateProcess` on the direct child if job assignment was refused).
  Closing iris also terminates its own OpenWatch child tree.
- **Capture Replay** -- enabled while the resolved game executable runs and no worker is
  busy; fresh read-only attach + memory scan + capture on a worker thread.
- **Open Replays Folder** -- `ShellExecute open <export_dir>`.
- **Play in Editor** -- optional placeholder: `editor_exe "<selected .prp>"` (selected list
  row, else newest). Disabled while `editor_exe` is empty/missing, no `.prp` exists, or a
  worker is busy.
- **Import to Offline Server** -- enabled only when at least one `.prp` export exists, no
  iris child is running, no worker is busy and **no `openwatch.exe` process is
  running** (read-only Toolhelp32 check). Clicking re-checks and refuses otherwise. Runs the
  **native in-process importer** on a worker thread with state dir `<base>\state`, account
  `config.account`, and selection = highlighted list row else newest `.prp`. Because the
  click already verified no `openwatch.exe` is running, a pre-existing
  `state\local\admin.json` can only be stale, so the GUI passes `allow_running` (the native
  equivalent of `--allow-running`) and notes that in the result dialog. All other import
  options are defaults (`instance=2`, `team=1`, `winner=-1`, now UTC). Status shows
  `Import: importing <file> to offline server ...`, then `Import: OK - replay imported to
  offline server` or `Import: FAILED - <error>` / `Import: FAILED (exit N)`. The dialog
  shows `Replay imported to the offline server.` plus an output tail (up to 1800 chars), or
  the failure reason and output tail. No Python, no child process.
- **Auto-monitor checkbox** -- `Auto-monitor (streamed replays)`: each poll re-reads the
  cached controller address; for a streamed server replay (`http-chunks`) whose match id is
  not already completely captured, a capture worker starts immediately for a new match and
  retries an incomplete match at most every 30 s (dedupe by match id; complete
  short-circuits). State is saved to `config.json`.
- **Exported replays list** -- `*.prp` in `export_dir`, newest first; double-click reveals
  the file in Explorer.

Polling is light: Toolhelp32 lookups (resolved game executable filename, `openwatch.exe`)
+ fixed-address vtable qword check and controller read (~KB) per second. A full memory scan runs once when
game/controller appears, when the controller vtable disappears, every 5 s while no
controller is found, and on every manual Capture Replay.

## CLI (same exe, no window when args are given)

Output goes to inherited stdout/stderr (pipes/redirection) or the attached parent console
(`AttachConsole` + `CONOUT$`). PowerShell `& iris.exe --selftest | ...`, Python
`subprocess.run`, and `Start-Process -Wait` wait for exit; from `cmd.exe` scripts use
`start /wait` or redirection. `--help`, `-h`, `/?` print usage. Unknown arguments print
usage and exit 2.

| command | behaviour |
|---|---|
| `--selftest [--fixture DIR]` | offline; default fixture `<parent of base>\ReplayArchive` (e.g. `%USERPROFILE%\Documents\Overwatch\ReplayArchive` for the default base; pass `--fixture` when `IRIS_HOME` changes base). Embedded vectors + fixture checks + in-process loopback HTTP capture (503 retry, resume, complete upgrade). Exit 0 iff all checks pass (45/45 on the current build). |
| `--status [--pid N]` | JSON status: tool/version, base_dir, config (current keys), config_created/config_error, resolved `openwatch_exe`/`openwatch_dir`/`openwatch_present`, editor presence, game (`running`, `pid`, `process_count`, `base`, `build`, `source`), scan stats, controller (`found`, `address`, `kind`, `active`, `source`, `match_id`, `duration_s`, `clock_s`, chunks, warnings), exports (name, size, partial). Accepts global `--game PATH`. |
| `--capture-once [--pid N] [--root URL] [--out DIR] [--retries N] [--retry-delay S] [--timeout S]` | one fresh read-only attach + scan + poll against the resolved game process; streamed replay -> capture pipeline; local-file/idle -> clean report. Exit 0 report/capture ok, 2 attach/no controller, 3 capture failed. Accepts global `--game PATH`. |
| `--fetch-match <match> [--root URL] [--out DIR] [--manifest PATH] [--retries N] [--retry-delay S] [--timeout S]` | no game: fetch manifest (unless `--manifest` given) + chunks from root, verify, decode, assemble. Exit 0 if a `.prp`/`.partial.prp` was assembled, 3 otherwise, 2 bad args/manifest. |
| `--print-play-command` | JSON with `base_dir`, resolved `openwatch_exe`/`openwatch_present`/`openwatch_dir`, `log_dir`, `state_dir`, `env` (`OPENWATCH_CONFIG_DIR=...`), `openwatch_ports`, exact `play_command` (using the resolved game path), current `openwatch_pids` and game pids, and `import_mode: "built-in"`. No Python fields. Accepts global `--game PATH`. |
| `--import <file.prp> [--state-dir DIR] [--account NAME] [--account-id N] [--name NAME] [--match LO-HI] [--instance N] [--team N] [--winner N] [--when ISO] [--replace] [--dry-run] [--allow-running] [--allow-training]` | built-in importer (same code as the GUI button). Default state dir `<base>\state`, account `config.account`. Exit 0 ok, 2 validation/index error, 3 `local\admin.json` present without `--allow-running`, 1 I/O. See `docs/REPLAY_IMPORT.md`. |
| `--prepare [--state-dir DIR] [--game PATH]` | prepare OpenWatch first-run client profile + data pack (`client prepare` / `data build`) using the resolved game executable. Defaults: state `<base>\state`, game `config.game_path` (auto-detected on config load when empty). Prints `[prepare]` progress/output; exit 0 ok, 1 failed, 130 cancelled. No log file is written by the CLI. |
| `--set-game PATH` | Verify `PATH` exists and save it as `game_path` in `config.json`, then exit (exit 1 if missing/unwritable, 2 if path missing from args). |
| `--game PATH` | One-run override accepted by `--status`, `--print-play-command`, `--capture-once`, `--prepare`, and (alone) the GUI; uses `PATH` for this invocation without changing `config.json`. |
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

- Partial files are `<match>.partial.prp`; complete files are `<match>.prp` with a
  `<match>.manifest.json` sidecar and raw `wire/` + `decoded/` chunks.
- `OpenProcess` uses only `0x0410` (read/query).
- Section flag is masked in the assembled header (value-identical for manifests already
  cleared, e.g. fixture/server manifests).
- zstd decoding is raw/RLE-block only (OpenWatch's encoder); compressed blocks fail per
  chunk with a clear message (wire still saved).
- JSON float output uses shortest round-trip (`std::to_chars`, fallback `%.17g`).
- Auto-monitor retries incomplete streamed captures every 30 s.
- Import is the built-in native importer (no external runtime dependency).

## Limitations

- Client-side only: captures streamed replays the running game exposes (live decoded
  buffers) and/or that the replay server still serves during capture. Local mode-7 replays
  are reported as `local-file` and not dumped. Expired server data (404) cannot be recovered.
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

- **Selftest** — `iris.exe --selftest --fixture <ReplayArchive>` passes 45/45 checks
  (fixture wire chunks -> decode -> SHA-256 -> assemble, loopback HTTP retry/404/resume,
  complete upgrade path). With a custom `IRIS_HOME`, pass `--fixture` explicitly.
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
