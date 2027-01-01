# Self-Contained Runtime Payload (installed / portable layout)

The installer and portable zip ship a self-contained runtime payload. The payload folder
is itself the runtime base (default `%USERPROFILE%\Documents\Overwatch\iris`, or a
custom install folder / `IRIS_HOME`) and contains everything OpenWatch needs to
start. No Python runtime and no separate OpenWatch build are needed by end users.

```text
<base>\
  iris.exe
  payload-manifest.json        prepare_payload metadata; safe to delete at runtime (includes overlay files)
  config.json                  optional; from --game-exe (or --write-config), or minimal from installer /GAMEEXE= when missing
  openwatch\
    openwatch.exe
    openwatch.dll
    LICENSE
    NOTICE
    LICENSES\
      BSD-2-Clause.txt
      BSD-3-Clause.txt
      LicenseRef-OpenWatch-Snapshot-1.0.txt
      MIT.txt
    data\*.json, data\*.csv   (32 files, 3,543,984 bytes for build 104319; .pb copied if present)
  overlay\
    ow2_overlay.dll            (required; rebuilt for 1.4.0 - 11,356,160 bytes, SHA-256 5b3cfafc...f44a77; copied byte-for-byte)
    NOTICE.txt                 (copied when present; Dear ImGui MIT + MinHook/HDE BSD-2 notices)
    msvcp140.dll               (required app-local MSVC runtime DLL; 557,728 bytes)
    vcruntime140.dll           (required app-local MSVC runtime DLL; 124,544 bytes)
    vcruntime140_1.dll         (required app-local MSVC runtime DLL; 49,792 bytes)
```

`src\release\prepare_payload.py` produces this folder from the iris repo; nothing
else is copied (no Go/C++/Python source, `tools\`, `docs\`, tests, `state\`, profiles,
logs, cache, replays, addons, `build\`, or `OpenWatchServer.exe` alias). The overlay DLL
is a required release payload file: `prepare_payload.py` fails clearly if
`<repo>\overlay\ow2_overlay.dll` (or one of the three MSVC runtime DLLs) is missing, and
validation allows only `ow2_overlay.dll`, `NOTICE.txt`, `msvcp140.dll`,
`vcruntime140.dll`, and `vcruntime140_1.dll` under `overlay\`. OpenWatch itself does
not need the overlay to start; the launcher auto-injects it into the game after Play
Offline (see `docs\OVERLAY.md`).

## Root discovery and required runtime files (verified in source + live test)

- `internal/paths/find.go`: `FindRoot()` tries the working directory, then the program's
  own folder (`filepath.Dir(os.Executable())`), and walks upward looking for
  `data/schemas_174.json`. The first match is the OpenWatch root. So `<base>\openwatch`
  works both when launched with cwd `<base>\openwatch` and by absolute exe path from
  another cwd (both tested).
- `internal/paths/paths.go`: `Data = <root>\data` (read-only);
  `BnetDescriptors = <root>\data\bnet_descriptors.pb` (optional, absent in repo). When
  `OPENWATCH_CONFIG_DIR=<base>\state` is set, all writable state (`local\`, `local\cache`,
  `local\collision`, `local\replays`, `logs\`, `profiles\`, `addons\`, `profile.json`,
  `local\client_profile.json`, `local\game_path.txt`, ...) lives under that state dir,
  never under `<base>\openwatch`.
- `openwatch.dll`: `play`/`join` default to `openwatch.dll` beside `openwatch.exe`
  (`cmd/openwatch/client.go: clientDLLPath`). It must sit next to `openwatch.exe` in
  `<base>\openwatch\`, not in a `build\` subfolder. `lobby.go` also probes
  `<root>\build\openwatch.dll` as an optional integrity-attestation path; that path is
  absent in the installed layout and is not required (serve starts clean without it).
- `data\`: 32 `.json`/`.csv` files (3.38 MiB) are copied (plus any `.pb` if present). The
  `.go` files (`embed.go`, `launcher_payload.go`, `launcher_payload_dev.go`) are build-time
  embed sources and are not copied. `launcher_payload.go` only embeds a DLL for
  `-tags owportable` builds; the dev build uses the DLL beside the exe.
- `addons\`: not required in the runtime folder. With `OPENWATCH_CONFIG_DIR` set,
  `paths.Addons` is `<state>\addons`; the repo's root `addons\` holds only `README.md`.
  `openwatch.exe addons` returns exit 0 with no root `addons\` folder present.
- `OpenWatchServer.exe` in `vendor\openwatch\build` is byte-identical to `openwatch.exe`
  (SHA-256 `85A6CAD1...6B6F09`); the alias is omitted, saving ~44.3 MiB.
- `LICENSE`, `NOTICE`, `LICENSES\` (4 files) are included for license compliance; the
  binaries do not need them to start.
- `overlay\ow2_overlay.dll` (rebuilt for 1.4.0: 11,356,160 bytes / 10.83 MiB, SHA-256
  `5b3cfafcce39538284bb1022c7c3b8ca30335ad8f81d0b0b90cc344d05f44a77`; the 1.3.3 rebuild
  was 11,292,672 bytes / 10.77 MiB, SHA-256
  `3c0cc2c831a6dfc09fa361a880a7f268256cab910518502acc36bd9cd7ad0989`; 11,266,048 bytes
  in 1.2.x) is the bundled replay editor overlay, required in the release
  payload (v1.0.1+); `overlay\NOTICE.txt` carries its
  third-party notices, and the three MSVC runtime DLLs (`msvcp140.dll`,
  `vcruntime140.dll`, `vcruntime140_1.dll`) are shipped app-local beside it (required
  since 1.2.0). All are copied byte-for-byte and never brand-transformed.

## Payload sizes (1.4.0)

The 1.4.0 payload has **46 manifest files** (launcher + unchanged OpenWatch runtime +
overlay with its app-local MSVC runtime DLLs); both `iris.exe` and
`overlay\ow2_overlay.dll` were rebuilt for 1.4.0 (launcher: `IMPORTED` /
`LIVE + IMPORTED` tag rename, white focus-outline removal; overlay: FOV minimum 10°,
**H** seek-bar toggle, collapsible Visuals tab with header checkboxes, LOG MODE
(flat log-like), autofocus controls + AF ring cue/natural refocus/exaggeration, SSAO
bright-FX protection, per-keyframe influence, Dolly completion pose release, and the
five-tab **WORLD** / Environment map-lighting tab).

| Part | Files | Bytes | MiB |
| --- | ---: | ---: | ---: |
| `iris.exe` | 1 | 1,713,664 | 1.63 |
| `openwatch\` runtime (exe, dll, data, licenses) | 40 | 50,342,008 (unchanged) | 48.01 |
| `overlay\` (ow2_overlay.dll rebuilt, NOTICE.txt, 3 MSVC runtime DLLs) | 5 | 12,093,213 | 11.53 |
| **Payload total** | **46** | **64,148,885** | **61.18** |

`iris.exe`: 1,713,664 bytes, SHA-256
`3422e6999d24ec7605ec37d7fb7297532abccf393527b532540297e7622851aa`.
`overlay\ow2_overlay.dll`: 11,356,160 bytes, SHA-256
`5b3cfafcce39538284bb1022c7c3b8ca30335ad8f81d0b0b90cc344d05f44a77` (OpenWatch runtime,
`overlay\NOTICE.txt`, and the three overlay MSVC runtime DLLs are unchanged from
1.2.x/1.3.3).
No new launcher config keys and no installer behavior changes in 1.4.0.
`payload-manifest.json` is written by `prepare_payload.py` (`files: 46`,
`total_bytes: 64,148,885`, 7,639 bytes); `release\dist\payload-manifest.json` counts
47 files including the nested manifest (64,156,524 bytes). Offline selftest: **104
checks** total; the final launcher passed **96/104** in the dev run because the user's
live `openwatch.exe` was running — the 8 sync/delete checks are process-gated and
require Play Offline/OpenWatch stopped, where the full 104/104 pass is expected. Engine
checks: `camera_test` 242/242, `adapter_test` 42/42, DOF/SSAO harness 67/67. Release
notes (`release\build_installer.py`) document the 1.4.0 changes.

### Historical: 1.3.3 build of 2026-12-31

The 1.3.3 payload had **46 manifest files** (launcher + unchanged OpenWatch runtime +
overlay with its app-local MSVC runtime DLLs); both `iris.exe` and
`overlay\ow2_overlay.dll` were rebuilt in 1.3.3 (the overlay's **REPLAYS** selector now
scans the iris Replay Library and lists entries as `[Iris] <name>`).

| Part | Files | Bytes | MiB |
| --- | ---: | ---: | ---: |
| `iris.exe` | 1 | 1,715,200 | 1.64 |
| `openwatch\` runtime (exe, dll, data, licenses) | 40 | 50,342,008 (unchanged) | 48.01 |
| `overlay\` (ow2_overlay.dll rebuilt, NOTICE.txt, 3 MSVC runtime DLLs) | 5 | 12,029,725 | 11.47 |
| **Payload total** | **46** | **64,086,933** | **61.12** |

`iris.exe`: 1,715,200 bytes, SHA-256
`a23a634b21ff69cc4bc6ef32d948cc1bbc696e28309a20cb768f151cf11c156d`.
`overlay\ow2_overlay.dll`: 11,292,672 bytes, SHA-256
`3c0cc2c831a6dfc09fa361a880a7f268256cab910518502acc36bd9cd7ad0989` (OpenWatch runtime,
`overlay\NOTICE.txt`, and the three overlay MSVC runtime DLLs are unchanged from 1.2.x).
No new config keys and no installer behavior changes in 1.3.3.
`payload-manifest.json` is written by `prepare_payload.py` (`files: 46`,
`total_bytes: 64,086,933`, 7,639 bytes); `release\dist\payload-manifest.json` counts
47 files including the nested manifest (64,094,572 bytes). Offline selftest:
**104/104** checks pass on the rebuilt 1.3.3 launcher. Release notes
(`release\build_installer.py`) document the 1.3.3 changes.

### Historical: 1.2.1 build of 2026-12-31

The 1.2.1 payload had **46 manifest files** (launcher + unchanged OpenWatch runtime + overlay
with its app-local MSVC runtime DLLs); only `iris.exe` changed from 1.2.0 (the Replays
simplification + Explorer dialogs are launcher-only).

| Part | Files | Bytes | MiB |
| --- | ---: | ---: | ---: |
| `iris.exe` | 1 | 1,712,640 | 1.63 |
| `openwatch\` runtime (exe, dll, data, licenses) | 40 | 50,342,008 | 48.01 |
| `overlay\` (ow2_overlay.dll, NOTICE.txt, 3 MSVC runtime DLLs) | 5 | 12,003,101 | 11.45 |
| **Payload total** | **46** | **64,057,749** | **61.09** |

`iris.exe`: 1,712,640 bytes, SHA-256 `e1293d8ddd8a7e7c2e496992c49c0cfb28afc4b30fc259f6c35936c7d48c0cd8`.
The OpenWatch runtime, overlay DLL, `overlay\NOTICE.txt`, and MSVC runtime DLLs are
byte-identical to 1.2.0; no new config keys and no installer behavior changes in 1.2.1.
`payload-manifest.json` is written by `prepare_payload.py` (`files: 46`, `total_bytes: 64,057,749`,
7,639 bytes); `release\dist\payload-manifest.json` counts 47 files including the nested
manifest (64,065,388 bytes). Release notes (`release\build_installer.py`) document the 1.2.1
changes.

### Historical: 1.2.0 build of 2026-12-31

The 1.2.0 payload had **46 manifest files** (launcher + OpenWatch bundle + overlay with
its app-local MSVC runtime DLLs). `iris.exe` was the 1.2.0 launcher
(1,681,408 bytes, SHA-256 `fdcc51d0...34a1a1`); the Replay Library redesign, manual Add
Demo, Export Bundle, availability tags/location cards, and library CLI were launcher-only
changes (see `docs\LIBRARY.md`). The OpenWatch runtime files are byte-identical to 1.1.0
/ 1.0.1; the overlay DLL was rebuilt (same size class) and the three MSVC runtime DLLs
under `overlay\` were included.

Measured with `python src\release\prepare_payload.py --repo <repo> --out <temp> --force`
(2026-12-31):

| Part | Files | Bytes | MiB |
| --- | ---: | ---: | ---: |
| `iris.exe` | 1 | 1,681,408 | 1.60 |
| `openwatch\openwatch.exe` | 1 | 46,460,928 | 44.31 |
| `openwatch\openwatch.dll` | 1 | 254,976 | 0.24 |
| `openwatch\LICENSE` + `NOTICE` | 2 | 64,762 | 0.06 |
| `openwatch\LICENSES\*` | 4 | 17,358 | 0.02 |
| `openwatch\data\*` (32 json/csv) | 32 | 3,543,984 | 3.38 |
| `overlay\ow2_overlay.dll` | 1 | 11,266,048 | 10.74 |
| `overlay\NOTICE.txt` | 1 | 4,989 | 0.00 |
| `overlay\msvcp140.dll` | 1 | 557,728 | 0.53 |
| `overlay\vcruntime140.dll` | 1 | 124,544 | 0.12 |
| `overlay\vcruntime140_1.dll` | 1 | 49,792 | 0.05 |
| **Payload total** | **46** | **64,026,517** | **61.06** |

Delta vs the 1.1.0 payload (43 files / 63,018,997 bytes / 60.10 MiB): **+3 files,
+1,007,520 bytes (+0.96 MiB)** — launcher +271,360 bytes (1,410,048 -> 1,681,408),
`ow2_overlay.dll` +4,096 bytes (11,261,952 -> 11,266,048; SHA-256
`f97a2380ba5e5654f76f2e252d28049578d58ad0d647c81c84506e6979f2daa1`, previously
`d53cdd17...5208f0`), plus the three new overlay MSVC runtime DLLs (732,064 bytes total).
OpenWatch runtime files are unchanged. Historical: 1.1.0 vs 1.0.1 was +441,344 bytes
(+0.42 MiB), entirely the larger launcher binary (968,704 -> 1,410,048 bytes).

`prepare_payload.py` writes `<payload>\payload-manifest.json` (schema 1, `total_files: 46`,
`total_bytes: 64,026,517`, relative path + size + SHA-256 of every payload file including
all five `overlay\` files, excluding itself). The manifest's own byte size changes with
the hashes, so it is recorded on build (7,639 bytes in the measured run).
`release\build_installer.py` validates the staging folder and writes its own
`release\dist\payload-manifest.json` with `file_count: 47` because it also counts the
nested payload manifest as payload content installed into `{app}` (64,034,156 bytes
including the 7,639-byte nested manifest); the portable zip contains the same 47 files at
its root. `payload-manifest.json` is installer metadata only and safe to delete at
runtime.

Trimming notes: the OpenWatch executable is ~74% of the payload and the overlay DLL is
~18%. `data\` is already minimal (3.38 MiB total) and individual files are read by
lobby/game loaders, so all 32 are kept; only `data\schemas_174.json` is strictly required
as the discovery marker but the rest are loaded during play. `openwatch.dll` cannot be
trimmed (needed by `play`); `overlay\ow2_overlay.dll` is required for the bundled editor
overlay and is shipped prebuilt/byte-identical. No other meaningful trim is available
without rebuilding `openwatch.exe` smaller.

## State / cache and first-run preparation

No `state\`, `profile.json`, `profiles\`, `client_profile.json`, cache, collision, or logs
are ever included. With `OPENWATCH_CONFIG_DIR=<base>\state`, OpenWatch creates the profile
template/account profile on first start and rebuilds the graph/collision cache from the
user's read-only game install (build 104319: ~57 MiB cache + ~959 MiB collision, several
minutes). iris automates this before Play Offline using the resolved game executable
(`game_path`, or auto-detected when unset/empty; the detected path is saved to
`config.json`): if `<state>\local\client_profile.json` is missing or records a different
executable path it runs `openwatch.exe client prepare --game <resolved game>`; if
`<state>\local\cache\pack.json` is missing or `<state>\local\collision` is empty it runs
`openwatch.exe data build --game <resolved game>` (hidden, with status text; GUI log at
`<base>\logs\openwatch-prep.log`; CLI `--prepare`). The data cache and Play Offline use
the same resolved path. Copying an existing `state\local\cache`,
`state\local\collision`, `client_profile.json`, and `game_path.txt` into a temp state dir
gave a ~7 s clean serve startup in testing.

## Assembling the payload

```powershell
python src\release\prepare_payload.py `
  --repo <repo> `
  --out <repo>\release\staging\payload `
  --force
```

Options: `--repo PATH` (default: the repository containing the script), `--out DIR`
(required), `--launcher-exe PATH` (default `<repo>\bin\iris.exe`), `--force`
(replace non-empty `--out`), `--no-self-test` (skip `openwatch.exe version` + `addons`
smoke test), `--game-exe PATH` (write `config.json` into the payload with `game_path` set
to `PATH`), and optional config generation:

- Default: no `config.json` is written. The launcher auto-detects
  `<base>\openwatch\openwatch.exe` when `openwatch_exe`/`openwatch_dir` are absent/empty
  and auto-detects the game executable when `game_path` is unset/empty (persisting the
  detected game path on first run); on first run it creates `config.json` with empty
  `openwatch_exe`/`openwatch_dir` and the detected `game_path` (or empty if none found).
- `--game-exe PATH`: writes `config.json` with `"game_path": "<PATH>"` (plus the standard
  defaults) so the installed/portable app starts with that game executable. The installer
  has no game-executable wizard page: it copies a payload `config.json` on a fresh install
  when present (unless `/GAMEEXE=` is given) and uninstall preserves it; `/GAMEEXE=` writes
  a minimal config only when no `config.json` exists. Build scripts pass it through:
  `python release\build_installer.py --game-exe "C:\Overwatch\_retail_\Overwatch.exe"`
  invokes `prepare_payload.py --game-exe ...`.
- `--write-config`: writes `config.json` with relative `openwatch\openwatch.exe` /
  `openwatch` (resolved against `<base>` first, then `<repo>`; works when base contains
  the bundle). `--write-config --config-base <install base>` writes absolute paths rooted at
  `<install base>` instead. The template carries the standard isolated ports
  (1119/23726/21119/23724/23730/23728/23727), `replay_root:
  http://127.0.0.1:13728/`, `export_dir: data\replays`, `harvest_local_auto: true`,
  `live_harvest_timeout_s: 0` (1.1.0; 0 = auto adaptive overall deadline
  `max(10 s, ceil(total_wire_bytes / 1.5 MiB/s) + 10 s)`, per-request/per-chunk timeout
  stays 10 s; unchanged in 1.2.0/1.2.1/1.3.3/1.4.0, which add no new required config keys - the
  replay library uses `export_dir` default `data\replays` with one folder per demo), `overlay_enabled: true`,
  `overlay_dll: overlay\ow2_overlay.dll`, `overlay_wait_ms: 60000`;
  `game_path` is empty (auto-detect) unless `--game-exe PATH` is given. `config.json` is
  unnecessary for normal installs because of auto-detection. An older/minimal `config.json`
  (including one without `live_harvest_timeout_s`) is upgraded in place on load by the
  launcher, adding missing standard keys with their defaults (`live_harvest_timeout_s: 0`).

The script is stdlib-only, verifies required files (including `overlay\ow2_overlay.dll`
and the three MSVC runtime DLLs), rejects forbidden source/state/log paths and file types
(`.go/.py/.cpp/.md/...`, `state/logs/src/vendor/tools/...`), allows only `ow2_overlay.dll`
/ `NOTICE.txt` / `msvcp140.dll` / `vcruntime140.dll` / `vcruntime140_1.dll` under
`overlay\`, and by default smoke-tests `openwatch.exe version` + `openwatch.exe addons`
(exercises root discovery) from `out\openwatch` with a throwaway `OPENWATCH_CONFIG_DIR`
(unchanged by the overlay; no overlay execution during payload assembly).

## Test results

- Temp installed folder (only `openwatch.exe`, `openwatch.dll`, `data\` json/csv,
  `LICENSE`, `NOTICE`, `LICENSES\`; no `addons\`, no `build\`, no source):
  - `openwatch.exe version` -> exit 0; `openwatch.exe play -h` -> exit 0; `openwatch.exe
    addons` -> exit 0 from another cwd too (exe-dir fallback discovery confirmed).
  - `serve -game <game executable> -account Player --signon-port 23726
    --lobby-port 23724 --game-port 23730 --replays-port 23728 --ingest-port 23727` with cwd
    = temp `openwatch`, `OPENWATCH_CONFIG_DIR` = temp state (copied `local\cache`,
    `local\collision`, `client_profile.json`, `game_path.txt`): process stayed up; TCP
    listeners on 127.0.0.1:1119, 21119, 23724, 23726, 23727, 23728 (UDP 23730 game); log
    showed `[game] graph data of build 104319 made from the game's install`, profile
    created/loaded, `[integrity] Known module: openwatch.dll [own-dll]`, `Login service
    127.0.0.1:1119 ... lobby 127.0.0.1:23724 ...`, `Clean-install check ready: 18 code, 65
    data by hash ... build 1.74.0.0.104319`; stderr empty, no missing-file errors. Only
    that process was stopped; no live ports or existing state were touched.
  - Serve with a fresh empty state dir started and created
    `state\local\cache\graphs-104319-d130-8681b904.json.gz.lock` before being stopped
    after 8 s, confirming first-run cache rebuild from the install on demand.
- `prepare_payload.py --out <temp>\payload --force`: 1.0.1 exit 0 (43 files + manifest,
  62,577,653 bytes / 59.68 MiB) including `overlay\ow2_overlay.dll` (11,261,952 bytes,
  SHA-256 `d53cdd1789b78cf9e804d5b88fd6b80c1cd0c2a4ac80ea024ade08336e5208f0`) and
  `overlay\NOTICE.txt` (4,989 bytes); both present in `payload-manifest.json`; OpenWatch
  `version` + `addons` selftest OK. 1.1.0 has the same 43 files with the updated launcher
  (`iris.exe` 1,410,048 bytes), total 63,018,997 bytes (60.10 MiB), +441,344 bytes
  vs 1.0.1. 1.2.0: 46 payload files, 64,026,517 bytes (61.06 MiB) + 7,639-byte
  `payload-manifest.json`; `iris.exe` 1,681,408 bytes, `overlay\ow2_overlay.dll`
  11,266,048 bytes (SHA-256 `f97a2380...f2daa1`), plus `msvcp140.dll`, `vcruntime140.dll`,
  `vcruntime140_1.dll` and `NOTICE.txt` under `overlay\`; OpenWatch `version` + `addons`
  selftest OK; offline selftest **93/93**. (1.0.0 baseline was 41 files, 51,214,456 bytes.)
  1.2.1: 46 payload files, 64,057,749 bytes (61.09 MiB) + 7,639-byte payload-manifest.json; `iris.exe` 1,712,640 bytes (SHA-256 `e1293d8d...c0cd8`); OpenWatch/overlay files unchanged from 1.2.0; selftest **103/103**. 1.3.3: 46 payload files, 64,086,933 bytes (61.12 MiB) + 7,639-byte `payload-manifest.json`; `iris.exe` 1,715,200 bytes (SHA-256 `a23a634b...c156d`), `overlay\ow2_overlay.dll` 11,292,672 bytes (SHA-256 `3c0cc2c8...d7ad0989`), OpenWatch runtime unchanged from 1.2.0/1.2.1; selftest **104/104**. 1.4.0: 46 payload files, 64,148,885 bytes (61.18 MiB) + 7,639-byte `payload-manifest.json`; `iris.exe` 1,713,664 bytes (SHA-256 `3422e699...2851aa`), `overlay\ow2_overlay.dll` 11,356,160 bytes (SHA-256 `5b3cfafc...f44a77`), Overlay group 5 files 12,093,213 bytes / 11.53 MiB; OpenWatch runtime unchanged; selftest 104 checks (96/104 observed with a live `openwatch.exe` running; 104/104 expected with Play Offline stopped).
- `iris.exe` run from a copy of the payload with `IRIS_HOME=<payload>` (so
  base = exe folder, simulating an installed layout): `--status` created `config.json`
  and resolved `openwatch_exe=<payload>\openwatch\openwatch.exe`,
  `openwatch_present=true`, `openwatch_dir=<payload>\openwatch` (CONFIRMED on the 1.0.1
  `bin\iris.exe`, 872,448 bytes; 1.1.0 1,410,048 bytes; 1.2.0 `bin\iris.exe`
  is 1,681,408 bytes).
  With `--write-config --config-base <payload>` the same resolution results;
  `--print-play-command` emits the bundled exe and isolated ports.
- Portable zip: unzipped anywhere, the launcher resolves the bundled
  `<exe_dir>\openwatch\openwatch.exe` (verified). Runtime data (config/state/replays/logs)
  still defaults to `%USERPROFILE%\Documents\Overwatch\iris`; set
  `IRIS_HOME=<unzipped folder>` to keep everything next to the exe.
