# Self-Contained Runtime Payload (installed / portable layout)

The installer and portable zip ship a self-contained runtime payload. The payload folder
is itself the runtime base (default `%USERPROFILE%\Documents\Overwatch\iris`, or a
custom install folder / `IRIS_HOME`) and contains everything OpenWatch needs to
start. No Python runtime and no separate OpenWatch build are needed by end users.

```text
<base>\
  iris.exe
  payload-manifest.json        prepare_payload metadata; safe to delete at runtime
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
```

`src\release\prepare_payload.py` produces this folder from the iris repo; nothing
else is copied (no Go/C++/Python source, `tools\`, `docs\`, tests, `state\`, profiles,
logs, cache, replays, addons, `build\`, or `OpenWatchServer.exe` alias).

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

## Payload sizes (current build of 2026-12-31)

| Part | Files | Bytes | MiB |
| --- | ---: | ---: | ---: |
| `iris.exe` | 1 | 872,448 | 0.83 |
| `openwatch\openwatch.exe` | 1 | 46,460,928 | 44.31 |
| `openwatch\openwatch.dll` | 1 | 254,976 | 0.24 |
| `openwatch\LICENSE` + `NOTICE` | 2 | 64,762 | 0.06 |
| `openwatch\LICENSES\*` | 4 | 17,358 | 0.02 |
| `openwatch\data\*` (32 json/csv) | 32 | 3,543,984 | 3.38 |
| **Payload total** | **41** | **51,214,456** | **48.84** |

`prepare_payload.py` writes `<payload>\payload-manifest.json` (6,888 bytes; schema 1,
`total_files: 41`, `total_bytes: 51,214,456`, relative path + size + SHA-256 of every
payload file, excluding itself). `release\build_installer.py` validates the staging folder
and writes its own `release\dist\payload-manifest.json` with `file_count: 42` /
`total_bytes: 51,221,344` because it also counts the nested payload manifest as payload
content installed into `{app}`; the portable zip contains the same 42 files at its root.
`payload-manifest.json` is installer metadata only and safe to delete at runtime.

Trimming notes: the OpenWatch executable is ~91% of the payload. `data\` is already minimal
(3.38 MiB total) and individual files are read by lobby/game loaders, so all 32 are kept;
only `data\schemas_174.json` is strictly required as the discovery marker but the rest are
loaded during play. `openwatch.dll` cannot be trimmed (needed by `play`). No other
meaningful trim is available without rebuilding `openwatch.exe` smaller.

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
  http://127.0.0.1:13728/`, `export_dir: data\replays`; `game_path` is empty (auto-detect)
  unless `--game-exe PATH` is given. `config.json` is unnecessary for normal installs
  because of auto-detection.

The script is stdlib-only, verifies required files, rejects forbidden source/state/log
paths and file types (`.go/.py/.cpp/.md/...`, `state/logs/src/vendor/tools/...`), and by
default smoke-tests `openwatch.exe version` + `openwatch.exe addons` (exercises root
discovery) from `out\openwatch` with a throwaway `OPENWATCH_CONFIG_DIR`.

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
- `prepare_payload.py --out <temp>\payload --force`: exit 0, 41 files + manifest,
  50,979,448 bytes with the earlier launcher; current build 51,214,456 bytes (48.84 MiB),
  selftest OK.
- `iris.exe` run from a copy of the payload with `IRIS_HOME=<payload>` (so
  base = exe folder, simulating an installed layout): `--status` created `config.json`
  and resolved `openwatch_exe=<payload>\openwatch\openwatch.exe`,
  `openwatch_present=true`, `openwatch_dir=<payload>\openwatch` (CONFIRMED on current
  `bin\iris.exe`, 872,448 bytes). With `--write-config --config-base <payload>`
  the same resolution results; `--print-play-command` emits the bundled exe and isolated
  ports.
- Portable zip: unzipped anywhere, the launcher resolves the bundled
  `<exe_dir>\openwatch\openwatch.exe` (verified). Runtime data (config/state/replays/logs)
  still defaults to `%USERPROFILE%\Documents\Overwatch\iris`; set
  `IRIS_HOME=<unzipped folder>` to keep everything next to the exe.
