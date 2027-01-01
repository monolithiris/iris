# Self-Contained Runtime Payload (installed / portable layout)

The installer and portable zip ship a self-contained runtime payload. The payload folder is
itself the runtime base (default `%USERPROFILE%\Documents\Overwatch\iris`, or a custom
install folder / `IRIS_HOME`) and contains everything OpenWatch needs to start. No
Python runtime and no separate OpenWatch build are needed by end users.

```text
<base>\
  iris.exe
  payload-manifest.json        deterministic prepare_payload metadata; safe to delete at runtime
  config.json                  optional; from --game-exe (or --write-config), or minimal from installer /GAMEEXE= when missing; launcher migrates to schema 2 + ui prefs (v1.5.0 includes search/filter/sort/splitter/Date line/last dirs) on load
  openwatch\
    openwatch.exe
    openwatch.dll
    LICENSE
    NOTICE
    CREDITS.md
    LICENSES\
      BSD-2-Clause.txt
      BSD-3-Clause.txt
      LicenseRef-OpenWatch-Snapshot-1.0.txt
      MIT.txt
    data\*.json, data\*.csv   (32 files; .pb copied if present)
  overlay\
    ow2_overlay.dll            (required; bundled replay editor overlay, copied byte-for-byte)
    NOTICE.txt                 (third-party notices: Dear ImGui MIT, MinHook/HDE BSD-2, MSVC runtime notice)
    msvcp140.dll               (required app-local MSVC runtime DLL, redistributed under Microsoft's terms)
    vcruntime140.dll           (required app-local MSVC runtime DLL, redistributed under Microsoft's terms)
    vcruntime140_1.dll         (required app-local MSVC runtime DLL, redistributed under Microsoft's terms)
```

`src\release\prepare_payload.py` produces this folder from the repository; nothing else is
copied (no Go/C++/Python source, `tools\`, `docs\`, tests, `state\`, profiles, logs, cache,
replays, addons, `build\`, or `OpenWatchServer.exe` alias). Required payload files are checked
identically by the source assembler and the external-payload validator in
`release\build_installer.py` (`--payload-dir`): `iris.exe`, `openwatch\openwatch.exe`,
`openwatch\openwatch.dll`, `openwatch\data\schemas_174.json`, `openwatch\LICENSE`,
`openwatch\NOTICE`, `openwatch\CREDITS.md`, the four OpenWatch license files under
`openwatch\LICENSES\`, and all five overlay files (`ow2_overlay.dll`, `NOTICE.txt`,
`msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll`). An incomplete external payload is
rejected before packaging; validation also allows only those overlay files under `overlay\`.
OpenWatch itself does not need the overlay to start; the launcher auto-injects it into the game
after Play Offline (see `docs\OVERLAY.md`).

## Generated fingerprints and sizes

Exact payload counts, file sizes and SHA-256 hashes are **not hardcoded in this document**.
Every build computes them from the actual files and writes them to `release\dist\`:

- `payload-manifest.json` - deterministic manifest from `prepare_payload.py` (entries sorted by
  relative path, no generation timestamp; `files` + `total_bytes` for the payload, excluding the
  manifest itself). `release\build_installer.py` writes the dist-level `payload-manifest.json`
  covering the staging payload including the nested manifest.
- `fingerprints.json` - machine-readable fingerprints of the final payload components (launcher,
  overlay, overlay group, OpenWatch group), manifest, release notes and final artifacts
  (installer, portable zip).
- `RELEASE_NOTES.md` - generated from the actual payload/artifacts, with a computed build summary
  and checksums section.
- `SHA256SUMS.txt` - checksums covering the installer, portable zip, payload manifest,
  `fingerprints.json` and `RELEASE_NOTES.md`.

Because identical inputs produce identical manifests/fingerprints/portable zips on the same
toolchain, two clean builds can be compared directly. `src\release\verify_release.py` validates
a local `release\dist` (or downloads and validates published GitHub release assets) against all
of these files. Do not copy sizes or hashes from old releases into docs; read them from the
release assets or build outputs instead.

### Published v1.5.0 release assets (2027-01-01)

The released v1.5.0 assets were built by GitHub Actions from public `main` `149c594`
and verified against the workflow artifact and API digests (`verify_release.py --dist`
OK). Authoritative published values:

- Launcher `iris.exe`: **2,724,864 bytes**, SHA-256
  `60e4cfde32635e0b7bce376a945b0bb149c2e3985bbfc1593d334cd60a020198`.
- Overlay `overlay\ow2_overlay.dll`: **11,457,024 bytes**, SHA-256
  `ebd063dc2548452e6ba9ddbb0f88c1b03b4fe993b64696cb1c87637ff8913001` (title/version-only
  rebuild from v1.4.2; overlay group 5 files, 12,194,437 bytes).
- Payload: **47 files, 65,265,023 bytes**; `payload-manifest.json` **8,222 bytes**,
  SHA-256 `f9340ca9552495eb037285ad47dc8f308de9ae21c05eb83bb0d3bfc51ed40073`
  (`file_count` 48, total 65,273,245 bytes including the nested manifest).
- `iris-Portable-1.5.0.zip`: **28,062,845 bytes**, SHA-256
  `d66eb4356345cdb9bbe2b7ab86d3d3349db7ede74804c32a10e540d9a6b1d950`.
- `iris-Setup-1.5.0.exe`: **29,503,347 bytes**, SHA-256
  `7ab86b36cf760520380355eb44b6cbfc3e0debbbf9d7d3208384fdb11760f71a`.
- Metadata: `fingerprints.json` 1,595 bytes
  `23ebe5b40f820baac88ad2aec3cbfe62c71c8de4e0f3b14f0f2c9675776171e5`;
  `RELEASE_NOTES.md` 7,342 bytes
  `9259a98f0b1f9560b0668b4a4336b7486098f5f90fe7360bd9c7345fdd9fe115`;
  `SHA256SUMS.txt` 432 bytes
  `0d92a6c611213eeeee273d9b15a62b37756f24879178401eee7160911aaffec7`. Selected
  evidence and test notes are in `outputs\evidence\v1.5.0\` (`fingerprints.json`,
  `SHA256SUMS.txt`, `RELEASE_NOTES.md`, `summary.txt`, `V150_launcher.md`, selected
  screenshots). Historical v1.4.2/v1.4.1 values are superseded and kept only in
  historical evidence folders.

## Root discovery and required runtime files

- `internal/paths/find.go`: `FindRoot()` tries the working directory, then the program's
  own folder (`filepath.Dir(os.Executable())`), and walks upward looking for
  `data/schemas_174.json`. The first match is the OpenWatch root. So `<base>\openwatch`
  works both when launched with cwd `<base>\openwatch` and by absolute exe path from
  another cwd.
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
  absent in the installed layout and is not required.
- `data\`: 32 `.json`/`.csv` files are copied (plus any `.pb` if present). The `.go` files
  (`embed.go`, `launcher_payload.go`, `launcher_payload_dev.go`) are build-time embed
  sources and are not copied. `launcher_payload.go` only embeds a DLL for
  `-tags owportable` builds; the local build uses the DLL beside the exe.
- `addons\`: not required in the runtime folder. With `OPENWATCH_CONFIG_DIR` set,
  `paths.Addons` is `<state>\addons`; the repo's root `addons\` holds only `README.md`.
  `openwatch.exe addons` returns exit 0 with no root `addons\` folder present.
- `OpenWatchServer.exe` in `vendor\openwatch\build` is byte-identical to `openwatch.exe`;
  the alias is omitted from the payload, saving ~44 MiB.
- `LICENSE`, `NOTICE`, `CREDITS.md`, `LICENSES\` (4 files) are included for license
  compliance; the binaries do not need them to start.
- `overlay\ow2_overlay.dll` is the bundled replay editor overlay, required in the release
  payload. `overlay\NOTICE.txt` carries its third-party notices (Dear ImGui MIT,
  MinHook/HDE BSD-2) and the Microsoft redistributable notice for the three app-local MSVC
  runtime DLLs (`msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll`) shipped beside it.
  All are copied byte-for-byte (the notice text is brand-sanitized when exporting the public
  repository); no overlay rebuild is performed by the release scripts.

## State / cache and first-run preparation

No `state\`, `profile.json`, `profiles\`, `client_profile.json`, cache, collision, or logs
are ever included. With `OPENWATCH_CONFIG_DIR=<base>\state`, OpenWatch creates the profile
template/account profile on first start and rebuilds the graph/collision cache from the
user's read-only game install. iris automates this before Play Offline using the
resolved game executable (`game_path`, or auto-detected when unset/empty; the detected path
is saved to `config.json`): if `<state>\local\client_profile.json` is missing or records a
different executable path it runs `openwatch.exe client prepare --game <resolved game>`; if
`<state>\local\cache\pack.json` is missing or `<state>\local\collision` is empty it runs
`openwatch.exe data build --game <resolved game>` (hidden, with status text; GUI log at
`<base>\logs\openwatch-prep.log`; CLI `--prepare`). The data cache and Play Offline use the
same resolved path. Copying an existing `state\local\cache`,
`state\local\collision`, `client_profile.json`, and `game_path.txt` into a temp state dir
gives a fast clean serve startup.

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
  detected game path on first run); on first run it creates schema-2 `config.json` (with
  empty `openwatch_exe`/`openwatch_dir`, the detected `game_path` or empty, and a default
  `ui` block including v1.5.0 library search/filter/sort/splitter/Date line/last dirs) in
  the resolved runtime home (`IRIS_HOME` → `IRIS_HOME` → `<exe_dir>\config.json`
  when present → `Documents\Overwatch\iris`). Unversioned/v1
  configs migrate with `config.json.v1.bak-<unix>` backup; corrupt files are backed up to
  `config.json.corrupt-<unix>` and logged to `logs\config.log`; unknown keys are preserved.
- `--game-exe PATH`: writes `config.json` with `"game_path": "<PATH>"` (plus the standard
  defaults) so the installed/portable app starts with that game executable. The installer
  has no game-executable wizard page: it copies a payload `config.json` on a fresh install
  when present (unless `/GAMEEXE=` is given) and uninstall preserves it; `/GAMEEXE=` writes
  a minimal config only when no `config.json` exists. Build scripts pass it through:
  `python release\build_installer.py --game-exe "C:\Overwatch\_retail_\Overwatch.exe"`
  invokes `prepare_payload.py --game-exe ...`. `/GAMEEXE=` and a payload `config.json` are
  always written to `<install dir>\config.json` beside the launcher, including custom
  `/DIR=` installs; the launcher reads `<exe_dir>\config.json` when no runtime-home env
  override is set (the default install dir is also the default Documents home), and upgrades
  never overwrite an existing config.
- `--write-config`: writes `config.json` with relative `openwatch\openwatch.exe` /
  `openwatch` (resolved against `<base>` first, then `<repo>`; works when base contains
  the bundle). `--write-config --config-base <install base>` writes absolute paths rooted at
  `<install base>` instead. The template carries the standard isolated ports
  (1119/23726/21119/23724/23730/23728/23727), `replay_root:
  http://127.0.0.1:13728/`, `export_dir: data\replays`, `harvest_local_auto: true`,
  `live_harvest_timeout_s: 0` (0 = auto adaptive overall deadline
  `max(10 s, ceil(total_wire_bytes / 1.5 MiB/s) + 10 s)`, per-request/per-chunk timeout
  stays 10 s), `overlay_enabled: true`, `overlay_dll: overlay\ow2_overlay.dll`,
  `overlay_wait_ms: 60000`; `game_path` is empty (auto-detect) unless `--game-exe PATH` is
  given. `config.json` is unnecessary for normal installs because of auto-detection. An
  older/minimal `config.json` (including one without `live_harvest_timeout_s`) is upgraded
  in place on load by the launcher, adding missing standard keys with their defaults.

The script is stdlib-only, verifies the required files listed above, rejects
forbidden source/state/log paths and file types (`.go/.py/.cpp/...`,
`state/logs/src/vendor/tools/...`), allows only `ow2_overlay.dll` / `NOTICE.txt` /
`msvcp140.dll` / `vcruntime140.dll` / `vcruntime140_1.dll` under `overlay\` (plus
`openwatch\CREDITS.md` as the only allowed `.md`), and by default smoke-tests
`openwatch.exe version` + `openwatch.exe addons` (exercises root discovery) from
`out\openwatch` with a throwaway `OPENWATCH_CONFIG_DIR` (unchanged by the overlay; no overlay
execution during payload assembly).

## Payload and install verification

- `payload-manifest.json` has `schema`, `tool`, `note`, `total_files`, `total_bytes` and
  sorted `files` entries (`path`, `size`, `sha256`); it has no timestamp, so clean builds
  with identical inputs produce identical bytes.
- `release\build_installer.py` validates the payload (same required set for assembled and
  `--payload-dir` external payloads) and writes `payload-manifest.json` (dist-level, including
  the nested manifest), `RELEASE_NOTES.md`, `fingerprints.json` and `SHA256SUMS.txt`;
  `release\dist` is cleaned before each build so stale assets never linger, and
  `--no-portable`/`--no-installer` only list assets that were actually built.
- `--keep-staging` never builds in-place over an existing staging tree: it builds and
  validates a fresh payload in a temp sibling, then preserves any existing `<staging>\payload`
  as `<staging>\payload.keep` (or `payload.keep-2`, ...) before installing the new payload. A
  failed build leaves the existing `<staging>\payload` untouched (no `--force` is passed to a
  kept tree); the kept backup remains for inspection after a successful build. v1.4.2 QC2
  fixed both the prepare and `--skip-prepare` fallback paths so a failure/post-swap error
  never erases an existing tree; repeated keeps preserve each `payload.keep*`.
- `src\release\verify_release.py --dist release\dist --version <version>` verifies the
  checksum file, manifest/portable-zip contents (including the nested manifest), release
  notes checksums and fingerprints; with `--tag v<version> --repo owner/name` it downloads
  the published release assets into a temp folder, verifies them and can compare them with
  a local dist (`--compare-dist`).
- Installer behavior: per-user Inno Setup installer (Windows 10 x64+, no admin, no drivers
  or services, no post-install auto-launch), installs the payload root, preserves
  `config.json`, `state\`, `data\`, `logs\` across upgrades/uninstalls. The installer
  license page includes the project `LICENSE`, the dynamic release version in its notice,
  the OpenWatch Snapshot License 1.0, and the overlay/MSVC notices.
- `src\release\smoke_check.py --launcher <exe>` runs `--help`, `--status` and
  `--print-play-command` with an isolated temporary home (`IRIS_HOME`/`IRIS_HOME`)
  so CI and local checks never touch real user runtime data.
- v1.4.2 QC2 required-file parity: both `prepare_payload.py` and
  `build_installer.py --payload-dir` reject missing/empty `schemas_174.json`, each of the
  five overlay files, each OpenWatch license file, `CREDITS.md`, `LICENSE`/`NOTICE`,
  OpenWatch exe/dll and launcher (matrix of all missing-file cases returned rc1). A
  temp-AppId installer verified custom `/DIR=` + `/GAMEEXE=` places `config.json` beside
  the launcher, default-like install creates none without `/GAMEEXE=`, upgrade preserves
  config/state/replays/logs, and uninstall removes app files while keeping user data.
