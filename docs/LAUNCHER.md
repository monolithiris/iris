# iris -- launcher, native importer and read-only replay capture

`iris.exe` is a native Win32 (C++17, static CRT `/MT`, GUI subsystem, version `1.5.0`)
launcher for OpenWatch, a strictly read-only replay capture tool, a live/server and
headless local replay harvester/exporter, a bundled editor-overlay injector, a per-demo
replay library manager, and a built-in `.prp` importer for OW 1.74 build 104319. It is built on a vendored, patched OpenWatch
v1.0.8 snapshot. One executable, no Python at runtime, no runtime DLLs, no console window
in GUI mode. Source: `src/launcher/`. The launcher works with `mygame.exe`,
`Overwatch.exe`, or any compatible Overwatch 1.74 client executable name: the configured or
auto-detected game executable's filename supplies the process/module name used by status,
capture, harvest, overlay injection/attach, and conflict checks.

## What's new in 1.5.0

- **Library search, filters, sorting, map/mode details and layout** — toolbar row with
  search field (**Ctrl+F**, clear `×`, caret/selection), Undo/Redo, Sort dropdown and Add
  Demo. Search is case-insensitive ALL-token matching across display name, match id
  (hyphenated/compact), map/mode names + numeric ids (`map:91`, `mode:20`), source,
  collection, tags, notes, rating (`rating:5`/`5star`), stable key and `happened_at`.
  Filter chips with live counts computed against the current search: **All**, **Live**,
  **Imported**, **Live+Imported**, **Partial**, **Expired**. Seven sort modes: Date
  newest/oldest, Name A-Z/Z-A, Duration, Size, Recently modified (Default legacy order
  helper preserved). `MapModeCatalog` loads `game_maplist_174.json` from repo/exe/base
  dirs with embedded fallback (file entries override fallback) and displays
  `Temple of Anubis (91) · Mode: Assault (20)` / unknown `Map 9999` / missing `—` in
  rows, Details, staged review and command/capture views. Resizable list/Details splitter
  clamped to ratio 0.20–0.75 (min list 220 px, min Details 240 px); optional row
  **Date line** (`ui.library_metadata_line`) shows date/duration + compact `#tag` chips.
  Empty/no-selection/filter-empty states with **Clear Filters**. Remembered prefs in
  `config.json` schema `2` `ui.*`: `library_search`, `library_filter`, `library_sort`,
  `library_split_ratio`, `library_metadata_line`, `last_export_dir`, `last_import_dir`
  (old configs load defaults).
- **Multi-select and batch actions** — row checkbox/click, Ctrl-click toggle, Shift-click
  range over visible filtered rows, Ctrl+A select all visible, keyboard
  Up/Down/Home/End/PageUp/PageDown (+Shift range); selection keyed by stable row key,
  survives search/filter/sort/background refresh and prunes only removed keys. Hidden
  selections remain selected across searches/filters and are counted/announced
  ("N replay(s) selected (hidden by search/filter)"); batch actions act on all selected
  keys. Bulk bar: **Export…** (destination + target review, safe default **Keep Both &
  Export**, explicit **Replace Bundles** confirmation, Cancel/Esc writes nothing),
  **Rename…** (prefix/suffix/find/replace live preview, collision/invalid warnings,
  apply only changed), **Date…** (set local minute or exact-UTC shift `+30m`, `-2h`,
  `+1d`, `1d 2h`, `+1.5h`, live preview), **Metadata…** (tags/collection/rating 0–5/notes,
  applies only fields changed from prefill), **Delete…** (captured target names, stable
  keys, missing/changed skipped/cancelled safely; permanent, not undoable), **Check
  Live**, **Clear**. Single-row Details/context actions: **Reveal**, **Copy Name**,
  **Copy Path**, **Editor**, **Metadata…**, **Export Bundle…**, **Delete**, **Clear**.
- **Background `LauncherJobQueue`** — launcher-only FIFO worker thread (capture/overlay
  `JobRunner` unchanged): typed payload, itemized or custom jobs, determinate/
  indeterminate footer progress, cancellation between items (`ctx.cancelled()`),
  per-item `JobItemOutcome` (`ok/skipped/cancelled/message`), captured exceptions and
  completion notification drained on the UI thread. Routed through it: library refresh
  (startup/F5/post-job, coalesced), staged-import staging/commit, single/batch export,
  single/batch delete, metadata apply/batch rename/date/repair, Play Offline sync, Check
  Live. **Retry Failed** re-enqueues only failed/cancelled non-skipped items (or whole
  custom task) and survives automatic housekeeping follow-ups (refresh/sync/stage);
  new user-initiated job clears/replaces pending retry. Active Name/Date drafts and
  selection survive background refresh even when a job requested another selection.
- **Staged import review** — Add Demo/drag-drop stages asynchronously and opens
  **Add Demo — Review staged imports** instead of importing immediately: per-row source,
  date, short match id, map/duration and status **Ready**, **In library (skip)**
  (identical; default excluded, can be included to update metadata), **Batch duplicate**
  (re-staged when earlier duplicate excluded/removed), **Conflict** (same match id
  different content, blocked), **Partial** (blocked), **Invalid** (blocked). Per-row
  include checkbox, selection, editable Name/Date (`YYYY-MM-DD[ HH:MM]`, invalid
  rejected), **Select All** (non-blocked), **Remove** (re-stages remaining), **Add
  Selected (N)** disabled at 0, Cancel/Esc leaves library unchanged. **Include
  subfolders (recursive scan)** lives in Add Demo modal (drag/drop uses current value,
  default off; non-recursive parent folder shows blocked Invalid "No .prp replay found
  in folder"). Preflight is advisory/read-only; commit runs itemized job with strict
  `add_demo_to_library` validation, per-item Imported/Already/Metadata updated/error,
  completion summary, auto-sync only on clean completion, coalesced refresh, Retry
  Failed for missing/changed sources; sources never modified.
- **Creator metadata** — optional `meta.json` fields absent by default and written only
  when set: `user_tags` (string array trimmed/deduped case-insensitively preserving
  first casing), `notes` (multiline preserved), `rating` (integer 0–5; 0/blank unset),
  `collection` (trimmed string). Existing fields/unknown JSON fields preserved through
  edits, save/reload, CLI, migration and Export Bundles; Details shows tags/rating/
  collection + notes summary; list shows `#tag` chips. CLI `--set-replay-meta` adds
  `--tags a,b`, `--notes TEXT`, `--rating 0..5`, `--collection NAME`, `--clear-tags`,
  `--clear-notes`, `--clear-rating`, `--clear-collection`; invalid rating exits 2
  without writing; partial updates preserve other fields; `--list-replays --json`
  includes `user_tags`, `notes`, `rating`, `collection`; bundles carry metadata +
  unknown fields.
- **Undo/redo (session-only byte snapshots)** — `UndoStack` capacity 50 records exact
  before/after `meta.json` bytes per changed file; atomic restore; all-or-nothing
  conflict check (current bytes must equal recorded `after`, any external change aborts
  with message and no partial writes). Records batch rename, batch date, single/batch
  metadata, repair metadata and inline Name/Date commits; undo/redo restore/redo bytes
  then coalesce refresh, status/activity log `Undid:`/`Redid: … Metadata restored.`;
  buttons disabled when unavailable/busy. Delete (permanent), export, staged import and
  settings/path changes are not undoable.
- **Activity history, Settings Paths & Tools, status** — sidebar **Activity** button
  (entry count) opens right-side drawer over backdrop with newest-first entries (UTC
  time, severity, operation, message, detail), scroll, **Copy All**, **Open Logs**,
  **Clear**; entries for jobs, undo/redo, config/path updates with severity colors.
  Settings **Paths & Tools** card: Game path + **Browse Game…**/**Verify**, Editor path
  + **Browse Editor…**/**Verify**, **Open Replays Folder**, **Play in Editor**, **Sync
  Library to Offline Game Now**; native open-file dialogs, cancel leaves config
  unchanged, chosen paths persist and log activity; export/import destinations persist.
- **Keyboard shortcuts and focus** — Ctrl+F search; Ctrl+A select all visible rows
  (field text when search/modal field focused); F2 inline Name edit for one healthy row
  or Batch Rename for multi-select; Delete deletion request (text edit inside fields);
  F5 refresh (ignored while modal/open edit); Esc closes popup/modal/drawer, cancels
  active launcher job safely, collapses multi-select to primary then clears, or clears
  search depending on focus; Enter commits/activates; Tab/Shift+Tab cycles focusables;
  Space activates; row navigation keys above. Clicking outside search returns to row
  shortcuts; `shortcuts.h/.cpp` is a pure guarded mapping module (GUI implements
  equivalent guarded rules inline; duplicate logic noted as future refactor).
- **Overlay v1.5.0** — rebuilt only for title/version `1.5.0` (no behavior change from
  v1.4.2; CTest 13/13 unchanged). Reserved gates (production seeking, timeline editing,
  keyframe controls, capture pipeline) untouched.
- **Tests / builds (v1.5.0, CONFIRMED local)** — launcher offline selftest **197/197
  PASS** clean in isolated temp homes (181 prior preserved + 16 new: catalog,
  metadata/CSV/clamp, batch rename/date, view/search/filter counts, multi-select
  filtered/splitter, staged recursive preflight, duplicate restage/name-date
  validation/commit/source untouched, temp cleanup, jobs itemized/retry, cancel/
  exception, retry survives auto follow-ups, undo/redo bytes/conflict/capacity, prefs
  persistence/defaults/ratio clamp, shortcut guards, metadata roundtrip/export bundle/
  legacy clean meta). Engine CTest **13/13** (overlay title-only rebuild; counts
  unchanged: camera 242, adapter 42, v141 151, world 109, dof 81, settings 124,
  looks_persistence 93, ui_headless 80, logmode/looks/influence/dolly completion,
  ui_preview_test). v1.5 GUI suites 1–3 PASS (search/filter/sort/splitter/date line/
  multi-select/metadata/undo/redo/context/activity/Paths & Tools/restart; Ctrl+A/
  clipboard/staged import/retry/native pickers/F5; 36-import concurrent edit draft +
  hidden selection/batch delete), keys inline test PASS, restart inline test PASS,
  CLI smoke PASS, 400-entry synthetic performance run (below); 99 screenshots copied to
  evidence by main. Two clean private temp builds byte-identical and `verify_release.py`
  OK: launcher **2,721,792 bytes** SHA-256
  `5226df61446fcb046dc2e982f79a856c89f43c79b9f2229dae6e5b34d3f28254`; overlay
  **11,457,024 bytes** SHA-256
  `ebd063dc2548452e6ba9ddbb0f88c1b03b4fe993b64696cb1c87637ff8913001`; payload **47
  files, 65,259,917 bytes**; `payload-manifest.json` 8,236 bytes (`d20c129d…`; dist
  manifest 48 entries / 65,268,153 bytes); Portable 28,061,321 bytes
  `c6135166…`; Setup 29,504,205 bytes `446f12d6…`. **Private pre-final-docs snapshot
  only:** temp `fingerprints.json` `ef05f314…`, `RELEASE_NOTES.md` `7deb6448…`,
  `SHA256SUMS.txt` `141b29d1…`; adding the 1.5.0 What's-new notes changes generated
  notes/fingerprints/checksums — authoritative values are regenerated by the final
  build/release (`release\dist\fingerprints.json` / generated `RELEASE_NOTES.md`).
  v1.5.0 local builds are not published by this docs pass; export/push/install/release
  are performed by main after docs.

## What's new in 1.4.2 (historical)

- **Launcher architecture modules** — incremental extraction into small buildable units
  without broad rewrites:
  - `library_view.h/.cpp` — pure, Win32-free replay-library presentation model
    (row/search/filter/sort/selection helpers and `library_view_reconcile_selection`);
    `Default` sort preserves the legacy row order. The GUI still renders the existing
    single-selection All/Default list; search/filter/sort/multi-select UI and persisted
    sort/filter application are groundwork for v1.5.0.
  - `jobs.h/.cpp` — `JobRunner`/`JobContext` background job abstraction (single worker
    slot, submit/busy/kind, cancel flag, progress sequence, per-item `JobCompletionNotice`
    queue, `hold_busy_until_ack` for the GUI `WM_APP_WORKER_DONE` handshake). All existing
    launcher workers (scan, capture, prep, local harvest, live scan, strict harvest,
    Check Live, Add Demo) submit through it with the same progress/cancel/busy/status
    semantics; worker inputs are snapshotted before spawning.
  - `preferences.h/.cpp` — versioned `config.json` schema `2` plus `ui` preferences
    (window placement/size/maximized, last tab/subtab, future library sort/filter) with
    validation, clamps, safe defaults, atomic writes, unknown-key preservation, v1
    migration with backup, and corrupt-file recovery (`logs\config.log`). Definitions
    moved out of `capture.cpp`; the capture pipeline itself is untouched.
  - `activity_log.h/.cpp` — bounded in-memory ring buffer (200 entries: sequence, UTC
    time, severity, operation, message, detail) fed by config/sync/export/delete/stale
    marker results and drained worker completion notices; no activity drawer is drawn yet
    (v1.5.0).
  - `theme`, `text_layout`, `window_layout` — pure color/geometry/DPI helpers shared by
    painting and pointer/keyboard handling.
  - `library` adds a test-only OpenWatch process-probe injection seam
    (`set_offline_openwatch_probe_for_tests`) so sync/delete/stale-marker selftests use
    deterministic stopped/active doubles instead of depending on a host `openwatch.exe`.
- **Persistent launcher preferences** — `config.json` schema `2` adds a `ui` block
  (`window {positioned,x,y,w,h,maximized}`, `last_tab`, `replays_subtab`,
  `library_sort`, `library_filter`). Window placement is restored clamped to the monitor
  work area and minimum size, restored maximized when set, and saved on tab/subtab changes
  and normal close (`WM_DESTROY`). Unknown top-level and nested keys are preserved; no
  transient/busy/progress fields are persisted. Runtime home resolution is now
  `IRIS_HOME` → `IRIS_HOME` → `<exe_dir>\config.json` when present (portable/custom
  install, including installer `/GAMEEXE=`) → `%USERPROFILE%\Documents\Overwatch\iris`
  default; default installs resolve identically and env overrides still win.
- **QC round 2 reliability fixes (non-gated)** —
  - **#01 Delete confirmation identity:** deletion is bound to the captured replay key,
    match id/name/partial flag, and `replay.prp` existence; the confirm path re-resolves
    that identity against a fresh library scan and cancels safely if the target changed or
    disappeared. Modal dialogs (delete/add/inject/export-collision) block drag/drop and
    background reselection so another replay cannot be substituted under the modal.
  - **#02 Unreadable metadata preservation:** malformed/unreadable `meta.json` is never
    replaced by defaults; bytes are preserved and a Library/Details warning is shown.
    Details offers **Repair Metadata…** only for broken rows (writes a
    `meta.json.corrupt-<unix>[-n]` backup first, then valid defaults from
    manifest/mtime); CLI adds `--repair-replay-meta MATCH [--out DIR] [--json]`;
    `--list-replays --json` adds `meta_invalid`/`meta_unreadable`/`meta_warning`.
  - **#04 Offline store validation:** sync counts an index entry as present only when its
    store file has a valid 32-hex+`.prp` name, exists, is non-empty, and matches the
    entry's `bytes`; unhealthy entries are re-imported through the native importer
    (`repaired` counter) and delete cleans up unhealthy entries too.
  - **#12 Rename preserves exact seconds:** saving a name without changing the Date field
    keeps the original `happened_at` instant exactly; edited dates still normalize.
  - **#13 Cut clipboard safety:** cut erases text/selection only after clipboard transfer
    fully succeeds; busy/unavailable clipboard keeps text and selection with a status note.
  - **#14 Long-name caret geometry:** painting and click hit-testing share one
    `compute_edit_field_geometry`/`edit_caret_from_click` calculation (insets, horizontal
    scroll, end padding) so clicking a long scrolled name lands on the intended character.
  - **#15 Small-text contrast:** `C_DIM` changed from `#77787c` to `#96979d`
    (`theme::kDimRgb`), minimum WCAG 2.x contrast **4.71:1** across surfaces (old sidebar
    3.91:1 / field 4.10:1); disabled-control ink remains intentionally dimmer.
  - **#06 High-DPI window clamp:** startup and restored placement convert logical prefs to
    physical pixels and clamp size/position to the nearest monitor work area;
    `WM_GETMINMAXINFO` clamps the logical minimum 860x560 at 125–200% DPI to available
    work area and `WM_DPICHANGED`/`WM_DISPLAYCHANGE` re-clamp.
  - **#10 Custom-install config resolution:** launcher honors `<exe_dir>\config.json` when
    no runtime-home env override is set (verified on a temp custom install with an
    unversioned config: game path read, schema v2 migration in place, unknown key and
    `config.json.v1.bak-*` backup preserved).
  - **#05 Accessibility is not implemented** (known limitation/open item; see
    Limitations).
- **Engine/overlay (v1.4.2 rebuild)** — replay-time deterministic autofocus and film
  grain, versioned overlay `settings.json`, separated Looks/view flags and safe Looks
  persistence (QC2 #03); see `docs\OVERLAY.md` for schema, recovery, and measured
  tolerances.
- **Tests / builds (v1.4.2, CONFIRMED)** — launcher offline selftest **181/181 PASS** clean
  (164 previous checks + 17 new QC2 checks; OpenWatch probe injection makes sync/delete
  checks deterministic; isolated temp homes only). Engine permanent CTest suite
  **13/13** in Release: `camera_test` 242/242, `adapter_test` 42/42, `v141_engine_test`
  151, `world_runtime_test` 109, `dof_test` 81, `settings_test` 124,
  `looks_persistence_test` 93, `ui_headless_test` 80, plus log-mode, looks round-trip,
  influence, dolly completion and `ui_preview_test`. Release tooling: two clean builds
  byte-identical, `verify_release.py` OK; temp-AppId custom install/upgrade/uninstall
  verified (47 payload files match manifest, config placement checked).
  - Reference local build (from `fingerprints.json`): `bin\iris.exe`
    **2,137,088 bytes** SHA-256
    `be0fa73b528c7272233466e2bdb580fe2d9301f1aebb102993e3c7702adb3928`;
    `overlay\ow2_overlay.dll` **11,457,024 bytes** SHA-256
    `ca5bc8121d09d8ead7db690b8b5c1585c424e8cbde1d4d1749167103e359b77d`.
  - Payload: **47 files, 64,675,213 bytes**; `payload-manifest.json` 8,236 bytes
    (`file_count` 48, total 64,683,449 bytes including the nested manifest). Local
    deterministic artifacts: `iris-Portable-1.4.2.zip` 27,845,025 bytes SHA-256
    `0b217f9ff2ac251846009a5b5aad753f61e775e50ac816e419f8a879928a0242`;
    `iris-Setup-1.4.2.exe` 29,312,636 bytes SHA-256
    `4a4175151c1ec79fc03321cd3e9264303bfeb3221fdbe405014f6fdf75e7c53c`;
    `fingerprints.json` `189bc74e…`, `RELEASE_NOTES.md` `82e7fe12…`, `SHA256SUMS.txt`
    `8da6b3bc…` (full hashes in `outputs\evidence\v1.4.2\fingerprints.json`). v1.4.2 artifacts
    were built locally and are not published.
- **Deferred/gated** — production seeking, timeline editing, keyframe controls and the
  capture pipeline were not modified. QC round 2 demo-only items (#07 257-node limit,
  #08 24 fps scheduler, #09 empty capture, #16 effective FPS echo) are carried to the
  v1.6.0 isolated demonstrations. Accessibility (#05) is an open known limitation.

## What's new in 1.4.1 (historical)

- **Export Bundle collision safety and atomic staging** — export preflights the destination
  after filename sanitization (existing folders/files, case-insensitive and
  sanitized-identical matches, and same-batch collisions). The GUI collision modal defaults
  to and focuses **Keep Both** (adds ` (2)`, ` (3)`… with a 120-char base cap);
  **Replace…** opens a danger-styled confirmation defaulting to Cancel; **Cancel**/Esc
  leaves the existing bundle untouched. Bundles are staged in
  `<dest>\.iris-export-stage-*`, copy size/SHA-256 and meta are validated, then the staged
  folder is atomically renamed into place (Replace moves the old bundle aside, rolls back on
  failure, then deletes the backup). CLI:
  `--export-bundle <match> --dest DIR [--on-collision keep-both|replace|cancel] [--replace]
  [--json]` and batch `--export-all-bundles --dest DIR [...]` (per-item outcomes; invalid
  policy exits 2, cancel exits 4; the default never overwrites). See `docs\LIBRARY.md`.
- **Key-bound Name/Date edit drafts** — the Details editor is backed by a headless draft
  model keyed to the replay row (`<match>\replay.prp`), preserving text, selection, caret
  and validation errors across refresh, sorting, imports and background updates. If the
  original replay disappears, the draft is retained and a conflict message is shown rather
  than rebinding to another row; save rechecks key, match id and base metadata.
- **Map/mode decoding and reversible metadata migration** — consolidated
  `decode_map_mode_id`/`decode_prp_map_mode` (bounds-safe for short/incomplete headers;
  tagged and untagged ids handled), used for Add Demo, defaults, meta load and save. Library
  scan/list/add/export automatically corrects known tagged values (e.g.
  `576460752303423579 → 91`), saving the raw originals in `legacy_map`/`legacy_mode` plus
  `map_mode_migrated_utc`, preserving all other fields; re-running is a no-op and corrupt
  JSON is skipped untouched. CLI `--migrate-replay-meta [--out DIR] [--revert] [--json]`
  supports explicit migration and revert (revert refuses if map/mode was user-edited after
  migration; a later library scan re-migrates by design). Loose native-reel replays show
  `duration unknown` in plain output; JSON adds `duration_known`.
- **Runtime paths, `IRIS_HOME`, stale-marker recovery** — centralized launcher runtime paths
  (`runtime_home`/`runtime_paths`): base resolution checks `IRIS_HOME`, then
  `IRIS_HOME`, then `%USERPROFILE%\Documents\Overwatch\iris`; child processes receive
  `OPENWATCH_CONFIG_DIR`, `IRIS_LIBRARY_DIR`, `IRIS_HOME` and `IRIS_HOME`
  (`--print-play-command` shows them). A stale `state\local\admin.json` (no launcher child
  and no `openwatch.exe`) is detected with a GUI Settings warning + **Clear Stale Marker…**
  (auto-retries sync) and CLI `--clear-stale-marker [--state-dir DIR] [--json]`, which moves
  the marker aside to `admin.json.stale-<unix>` (reversible) and refuses (exit 3) if a
  session is active.
- **Subtle keyboard focus cue** — Tab/Shift+Tab now shows a subtle 2px purple accent
  border/tint on buttons, checkboxes, sidebar nav, segmented tabs and list rows (edit fields
  keep their accent); mouse clicks clear it. Navigation keys are unchanged and no new
  shortcuts were added.
- **Overlay/camera engine (bundled `overlay\ow2_overlay.dll`, rebuilt for 1.4.1)** — see
  `docs\OVERLAY.md`:
  - **WORLD single-writer fog fix** — WORLD now applies only the fields in its own mask
    (bits 0..8), so unset lighting fields never read/restore/write fog; disabling or
    `restore_all` still restores all fields including fog. **Reset World** resets only
    sun/ambient/lighting and preserves Visuals fog (`eng_fog`/`eng_compute_fog`/
    `eng_local_fog_detail`); added explicit WORLD **Reset Fog**; WORLD header shows a short
    status (`Map lighting attached (scan 2.7 s)` / `Not attached: …` / applying N fields),
    full detail in the tooltip and Debug panel.
  - **Centralized overlay paths (`app_paths`) and neutral strings** — home order is
    `IRIS_HOME` → decoded legacy home env → `%USERPROFILE%\Documents\Overwatch\iris` →
    `%TEMP%\iris`. Layout: `<home>\looks.json`, `dolly_path.json`, `streams\`,
    `logs\{overlay,binding,fov,playback,seek,replay_loader,ui_preview,migration}.log`,
    `overlay\{overlay.cfg,overlay_cmd.txt,overlay_status.txt,loader_cmd.txt,loader_status.txt}`,
    `temp\overlay_shot.bmp`; editor/looks/keyframes/capture defaults, logs, stream recorder
    fallback and preview use it. Env vars renamed to `IRIS_FOV_LOG`, `IRIS_PLAYBACK_LOG`,
    `IRIS_SEEK_LOG`, `IRIS_PLAYBACK_SEEK_MODE`, `IRIS_LIVE_FORCE_GEOMETRY`. Legacy
    `looks.json` is copied (never moved/deleted) to the new home if absent, logged to
    `logs\migration.log` and noted in VISUALS; hardcoded dev paths/old brand strings were
    removed (overlay/preview binaries scan clean).
  - **Hotkey policy and warnings** — the overlay window consumes only overlay-owned
    non-reserved keys (F1–F4, Insert, grave) while visible and not typing; reserved seeking,
    timeline, keyframe and capture keys pass through unchanged. CAMERA tab, HUD and Debug
    show `FOV/roll view hook unavailable - FOV/roll controls may not apply` when the
    render-view hook/FOV path is unavailable; title/About updated to **iris 1.4.1** and
    duplicate WORLD scanning text removed.
- **Release integrity and reproducible packaging** — `.gitattributes` (LF text, binary
  assets), deterministic `payload-manifest.json` (no timestamp, sorted entries) and dist
  manifest/fingerprints, fixed-timestamp sorted portable zip, checksum-pinned Inno Setup
  6.7.4 and `notimestamp`, root `LICENSE`, `openwatch\CREDITS.md` in the payload (47 files),
  dynamic installer license notice, rewritten CI (plan/build/publish; packages the committed
  tested launcher, pinned Go 1.27.5, protected publish, stale-asset cleanup, pre/post-upload
  verification), hardened `export_public.py` (staged export, dirty/non-git/wrong-origin
  refusals, binary-aware leak scan), plus `verify_release.py`, `smoke_check.py` and updated
  `release_check.py`. Exact sizes/hashes live in `release\dist\fingerprints.json` and
  `RELEASE_NOTES.md` (generated at build time), never hardcoded here.
- **Tests / builds (v1.4.1)** — launcher offline selftest **135/135 PASS** clean (no
  OpenWatch running; prior 104 + 31 new: export collision/staging, edit drafts, map/mode
  migration, paths, stale marker); `camera_test` **242/242**, `adapter_test` **42/42**,
  engine harness **151 passed / 0 failed**, WORLD fake-memory harness **109 passed / 0
  failed**; temp-AppId install/upgrade/uninstall fixture preservation passed; export
  guard/leak-scan tests passed; two clean local builds were byte-identical and
  `verify_release.py --dist` passed. Reference local build (from `fingerprints.json`):
  `bin\iris.exe` 1,893,376 bytes SHA-256
  `c5b72e487c39661f228bbe6a102302f955481dd379bc1b72597a979be7ae8b3e`; `overlay\ow2_overlay.dll`
  11,385,344 bytes SHA-256
  `eeb05302115f70c6315a27361e5d895dc791f3ead2748dc692d5ccaa14a53d1d`; overlay group 5 files
  12,122,771 bytes; OpenWatch group 41 files 50,344,412 bytes; payload 47 files
  64,359,821 bytes; `payload-manifest.json` 8,236 bytes (dist manifest 48 entries /
  64,368,057 bytes). Local deterministic examples in `outputs\evidence\v1.4.1`: Setup
  29,188,041 bytes SHA-256 `06502189…`, Portable 27,706,029 bytes SHA-256 `bfc96fed…`
  (full hashes in `fingerprints.json`). v1.4.1 artifacts were built locally and not
  published.

## What's new in 1.4.0 (historical)

- **Tag rename: `OFFLINE` → `IMPORTED`, `LIVE + OFFLINE` → `LIVE + IMPORTED`** —
  primary tags are now `LIVE` (**purple** = live server only), `IMPORTED` (**green** =
  saved locally in your iris library / usable offline), and `LIVE + IMPORTED` (split
  purple `LIVE` + green `IMPORTED` pills = both); warnings `PARTIAL` / `EXPIRED` stay
  warning/red. There are still no filter chips and no helper line; list cards show only
  the display name + tag pills, and all metadata stays in the Details pane. CLI
  `--list-replays` tags/JSON are updated accordingly: `tags[]` / `primary_tag` use
  `LIVE` / `IMPORTED` / `LIVE + IMPORTED`, and `availability` adds `imported` (with
  `offline` kept as a legacy alias). See `docs\LIBRARY.md`.
- **White focus outline fixed** — the sloppy white `C_INK` focus-ring strokes on
  buttons, checkboxes, sidebar nav, segmented tabs, and focus-only field strokes are
  removed; Tab/Shift+Tab/Enter/Space keyboard navigation (and the edit-field/selection
  styling) still works, with no visual white outline.
- **Overlay camera/UI (bundled `overlay\ow2_overlay.dll`, rebuilt for 1.4.0)** — see
  `docs\OVERLAY.md`:
  - **FOV minimum lowered to 10** — the top Camera FOV slider and the keyframe/node FOV
    controls/clamps now range 10..180 (was 20..180).
  - **H hotkey** — toggles/hides the overlay seeking bar (bottom scorebar/timeline)
    while transport hotkeys keep working; the key hints / controls list are updated.
  - **Visuals tab** — reworked into collapsible ReShade-style effect menus. Each effect
    group has a header checkbox that stays visible and clickable even when collapsed
    (Post-processing `post_enabled`, SSAO `post_ssao`, SSR/ray tracing `post_ssr`,
    Depth of Field `post_dof`); Looks presets and Engine render options are collapsible;
    per-value reset buttons and `looks.json` are preserved.
  - **LOG MODE (flat log-like)** — checkbox in Looks / Visual Presets: session-only
    toggle that snapshots the current post grade + `post_enabled`, enables
    Post-processing, and applies a flat LOG-like stylized grade (exposure 0.35 EV,
    contrast 0.72, saturation 0.55, temperature -0.08, tint 0.04, shadows 0.18,
    highlights -0.22, sharpen/vignette/grain/CA 0). Sliders remain tweakable; unchecking
    restores the exact previous post settings including `post_enabled`. Loading a look,
    **Default**, **Reset All**, **Reset Post**, or switching preset clears the Log Mode
    flag without restoring the snapshot; `looks.json` stores the values normally (no
    log flag persisted). Stylized grade on the 8-bit SDR backbuffer, not true log
    dynamic range.
  - **Autofocus controls & visual cue** — **Show autofocus point** (`post_dof_show_af`,
    default true) draws a ring + center dot on-screen at the AF point; **Auto-focus point
    X/Y** (`post_dof_af_x` / `post_dof_af_y`, 0..1, default 0.5), **AF circle radius**
    (`post_dof_af_radius`, 0.01..0.35, default 0.06 — 13-tap sampling + visual circle
    scale), **Focus change time (s)** (`post_dof_af_time`, 0.05..2.0, default 0.35),
    **Natural refocus** (`post_dof_af_natural`, default true), and **Autofocus
    exaggeration** 0–100% default 30 (`post_dof_af_exaggeration`): 0% stable, 25% barely
    perceptible, 50% natural smartphone blips, 75% pronounced hunting/slight focus
    breathing, 100% exaggerated struggling AF with repeated corrections; randomized
    organic timing with asymmetric brief defocus → slight overshoot → faster recovery/
    settle; 0%/natural-off bypass. See `docs\OVERLAY.md`.
  - **SSAO bright FX protection** — SSAO section checkbox **Protect bright FX from AO**
    (`post_ssao_protect_fx`, default **ON**, reset `x`): masks overlay AO on bright/
    additive gun FX (muzzle flashes/glows) using a perceptual peak smoothstep 0.65..0.92
    (AO blended to 1 on bright pixels; dark/mid geometry unchanged; off restores exact
    legacy AO). Engine/game FX ordering itself is not changed.
  - **Dolly completion pose release** — Dolly completion now pauses the replay and
    releases the external Dolly pose/FOV/roll, returning to the normal replay/player
    camera so the hero model and first-person weapon are visible (status `Dolly complete:
    paused at last node %.2f s (pose released - normal camera)`). Optional Preferences
    checkbox **Hold last pose after Dolly completes** default **OFF** restores the legacy
    pinned pose; console `dolly_hold_last_pose=0|1` (alias `dolly_hold=0|1`). Fixes the
    missing-gun cause (the old external Dolly hold pinned the camera outside the hero).
  - **Per-keyframe camera influence** — Camera tab selected-node **Influence** slider
    (25–200%, default **125%**, **Reset 125%**): higher = tighter hold/turn around the
    keyframe with less overshoot; lower = looser wider curve; 100% = legacy exact
    behaviour. 3-node Bezier auto handles scale by `1/influence` (manual untouched);
    4+-node cubic spline uses influenced cubic Hermite with natural-spline tangents
    scaled by `1/influence` (C1; explicit all-100% paths use legacy IWXMVM untouched);
    1/2-node linear unchanged. Path JSON has `"influence"` (old missing key defaults to
    1.25; clamped 0.25..2.0).
  - **WORLD tab (`WORLD / Environment`)** — fifth top tab (`REPLAYS`, `CAMERA`,
    `VISUALS`, `WORLD`, `RECORD`, fits 1024x576) for confirmed OW 1.74 map lighting
    controls. Status line (scanning/attached/not attached; mock in preview) and note
    that OW 1.74 has no weather table/state and changes auto-restore when the overlay
    hides or the replay exits (lighting adapts ~1-2 s). Collapsible sections: **Sun**
    (`Sun rotation (azimuth delta)` -180..180 deg, `Sun elevation delta` -55..55 deg,
    **Reset Sun**); **Sky / Ambient colour** (`Ambient / sky R/G/B` 0..8);
    **Lighting / Exposure** (behavioural labels: `Exposure / lighting A` 0.03..0.50,
    `Exposure / lighting B` 0.03..1.00, `Brightness` 0.05..1.00, `Exposure boost
    (strong)` 0.02..0.50, `Tone bias` -0.50..0.50, `Shade / tint A/B` 0..1.5); **Fog**
    (`Fog enabled`, `Compute fog` shared with Visuals → Engine render options, `Local
    fog detail` 1..4, visible effect unverified) + per-row reset `x` and **Reset World**.
    Backend: `LIGHTINGDATA` object (vtable RVA `0x27a7e70`): `+0x60` sun direction
    (confirmed rendered sun), `+0x34` ambient, 7 lighting scalars at `+0x90/+0x94/+0xcc/
    +0xd0/+0xf0/+0x100/+0x104`; single-field writes with readback + exact originals;
    async ~2.7 s attach scan on a background thread (never blocks Present); auto-restore
    on overlay hide/replay exit. No weather table/state in OW 1.74 (only
    `MAP_PLACEABLE_FOG`/`POSTPROCESSING` type-name strings; no engine Exposure/Tonemap/
    Weather strings); `LocalFogDetail` value RVA `0x3228f48`. Caveat: live host path
    compile-verified + backend live-probed separately; full overlay attach/apply live
    not yet exercised. See `docs\OVERLAY.md`.
  - The overlay's **REPLAYS - Demo Library** iris selector (`[Iris] <name>`, `source =
    Iris`, optional **Iris Library** filter, `IRIS_LIBRARY_DIR` roots) is preserved
    unchanged from 1.3.3.
- **Historical 1.4.0 build/test details** are superseded by later releases; current artifact sizes
  and SHA-256 values are generated at build time into `release\dist\fingerprints.json` and
  `RELEASE_NOTES.md` (v1.5.0 private snapshot values are summarized in "What's new in 1.5.0"
  above; v1.4.2/v1.4.1 values are historical and superseded; authoritative final 1.5.0
  fingerprints/notes are generated by the release build after the finalized 1.5.0 notes).

## What's new in 1.3.3 (historical)

- **Tag pill colors** — `OFFLINE` pills were **green** (available/saved locally in the
  iris library), `LIVE` pills **purple** (live server), `LIVE + OFFLINE` showed both a
  purple `LIVE` and a green `OFFLINE` pill; `PARTIAL` / `EXPIRED` stay warning/red.
  (1.4.0 renamed `OFFLINE` → `IMPORTED` and `LIVE + OFFLINE` → `LIVE + IMPORTED`.)
- **Replays tab decluttered further** — the tag filter/sort chips (**All · Live ·
  Offline · Live + Offline**) and the helper line (`Local demos. OFFLINE = saved here;
  LIVE = on server only; LIVE + OFFLINE = both.`) are removed; the list always shows all
  rows (no filter-empty-state text). Library is just the title/Replays + Library/Settings
  sub-tabs + right-aligned **Add Demo…** + clean list/details. List cards show only the
  display name + tag pills (no date/duration/size/match-id sub-line); all metadata
  (Name, Date, source, duration, size, partial, library path, offline status, live
  origin; live-only duration/chunks) lives in the Details pane.
- **Overlay replay selector** — the in-game overlay's **REPLAYS - Demo Library**
  selector now scans the iris Replay Library (`<library>\<match-id>\replay.prp` +
  `meta.json` top-level `"name"`) and lists entries with `source = Iris` + a friendly
  `[Iris] <name>` label, plus an optional **Iris Library** source filter. Library root
  from env `IRIS_LIBRARY_DIR` (launcher passes it into the Play Offline/game/overlay
  env), else `IRIS_HOME\data\replays`, else `%USERPROFILE%\Documents\Overwatch\iris\data\replays`
  (fallback iris layout); read-only scan, partials/missing meta skipped
  gracefully, old `Documents\demos`/`ReplayArchive` scanning remains. The bundled
  `overlay\ow2_overlay.dll` is rebuilt for 1.3.3. See `docs\OVERLAY.md`.

## What's new in 1.2.1 (historical)

- **Simplified tags + filters** — rows show primary tags `LIVE`, `OFFLINE`, `LIVE + OFFLINE`
  (old names; 1.4.0 renamed them to `LIVE` / `IMPORTED` / `LIVE + IMPORTED`) plus warnings
  `PARTIAL`, `EXPIRED`; the old secondary store badges and extra store
  filter are removed. Filters were **All · Live · Offline · Live + Offline**
  (`OFFLINE` = saved locally in the iris library, including `LIVE + OFFLINE`). Three
  locations still exist internally (live server, iris library, offline OpenWatch store),
  but the user only sees Live/IMPORTED tags.
- **Automatic library ↔ offline store sync** — complete library demos auto-import into
  `state\local\replays\index.json` before Play Offline starts and when the server is
  stopped after add/harvest; partials are skipped and existing store entries not in the
  library are preserved. No Add/Remove Offline Game buttons in the UI. **Settings** has
  **Sync Library to Offline Game Now**. **Delete Library Copy** removes the store entry
  too when stopped (otherwise asks to close Play Offline); **Delete Partial** keeps the
  complete sibling.
- **Replays tab decluttered** — sub-tabs **Library** (helper line, filter chips, **Add
  Demo…**, list/details with Name/Date, **Save Details**, **Export Bundle…**, **Delete
  Library Copy** / **Delete Partial**, **Check Live** / **Harvest** for live rows) and
  **Settings** (**Automation & Capture**: Auto-harvest local replays, Auto-monitor live
  capture, Capture Replay, Harvest Local; **Play & Tools**: Open Replays Folder, Play in
  Editor, Sync Library to Offline Game Now; sync note; **Status & Log**). Live Game tab
  simplified (no Open Replays Folder; Scan / Inject Full Suite / Harvest warning-gated);
  Play tab adds a one-line local-offline vs Live Game remote-server distinction.
- **Modern Explorer-style dialogs** — **Export Bundle…** and **Add Demo** use Windows
  Common Item Dialogs (`IFileOpenDialog` / `IFileDialog`: `FOS_PICKFOLDERS` folder picker
  and multi-select `.prp` files) instead of legacy tree-only pickers. See
  `docs\LIBRARY.md`.

## What's new in 1.2.0 (historical)

- **Replay Library redesign** — (tag names below are the old 1.2.x–1.3.3 names; 1.4.0
  renamed `OFFLINE` → `IMPORTED` and `LIVE + OFFLINE` → `LIVE + IMPORTED`) one folder per
  demo under `data\replays\<match-id>\`
  (`replay.prp`, `manifest.json` when available, `meta.json`, optional `raw\` chunks;
  partials as `replay.partial.prp` / `meta.partial.json` / optional `manifest.partial.json`
  that never clobber the complete replay). Legacy flat
  `data\replays\<match>.prp/.manifest.json/.meta.json` + raw `<match>\` folders
  auto-migrate on first library scan (idempotent, no data loss, display name preserved;
  moved entries logged to `<export_dir>\migration.log`). Internal ids stay stable;
  readable names are used only in **Export Bundle...**
  (`<Sanitized Name>\<Sanitized Name>.prp` + `meta.json`). See `docs\LIBRARY.md`.
- **Availability tags + live origins** — `LIVE`, `OFFLINE`, `LIVE + OFFLINE` plus
  `PARTIAL` / `EXPIRED` warnings; meta gains `live_origin: {root, match_id,
  last_seen_utc, status}` for replays sourced from live HTTP. The list merges library
  entries with live-only entries from the current Live Game scan (virtual, tagged `LIVE`,
  nothing on disk until harvested). (1.2.1 removes the secondary store badges and the
  extra store filter in favour of the simplified Live/Offline tags and auto-sync.)
- **Manual Add Demo** — **Add Demo…** button + drag/drop of `.prp` files/folders onto
  the window accepts a loose `.prp` or a demo folder (`replay.prp` +
  `meta.json`/`manifest.json`, `<Name>.prp` + `<Name>.meta.json`, or an exported
  bundle). Defaults: name meta → folder → filename stem → `Replay <id8>`; match id
  meta/manifest → header → filename → deterministic local id for zero-ID native files
  (SHA-256 of content, first 16 bytes as `<16hex>-<16hex>`). Strict validation rejects
  partial/invalid files; copies into the library as `OFFLINE` (`manual` source);
  identical duplicates are not recopied (explicit name/date override applies to existing
  meta, `live_origin` preserved); different content for an existing match id is refused
  without overwriting.
- **CLI** — `--add-demo <file.prp|folder> [--import] ...`, `--add-to-offline <match>`,
  `--export-bundle <match> --dest DIR`, `--check-live <match>`, `--remove-from-offline
  <match>`; `--list-replays --json` includes tags/availability/`live_origin`/offline
  presence/library paths; `--set-replay-meta` and `--delete-replay` are folder-aware.
  Existing `--harvest-*`, `--import`, `--scan-live`, `--inject-full-suite`, strict
  cleanup, and timeouts are preserved.

## What's new in 1.1.0 (historical)

- **Redesigned GUI** — (older tag names are historical; 1.4.0 renamed `OFFLINE` →
  `IMPORTED` and `LIVE + OFFLINE` → `LIVE + IMPORTED`) compact dark OpenWatch-launcher-inspired window (dark title bar,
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

`<base>` is the runtime base folder: `IRIS_HOME`, else `IRIS_HOME`, else
`%USERPROFILE%\Documents\Overwatch\iris` (known Windows Documents folder). It is
independent of where `iris.exe` lives. Installed / portable runtime layout:

```text
<base>\
  iris.exe
  payload-manifest.json          deterministic build metadata; safe to delete at runtime
  openwatch\                     bundled OpenWatch runtime
    openwatch.exe
    openwatch.dll
    data\*.json, data\*.csv      read-only data (schemas_174.json is the root marker)
    LICENSE, NOTICE, CREDITS.md, LICENSES\
  overlay\ow2_overlay.dll        bundled replay editor overlay (+ NOTICE.txt, MSVC runtime DLLs); Insert toggles menu
  config.json                    created on first run, or minimal from installer /GAMEEXE= when missing; upgraded in place
  data\replays\                  replay library: one folder per demo (legacy flat exports auto-migrate on first scan)
    <match-id>\                  stable internal match id
      replay.prp                 complete replay (or replay.partial.prp for a partial, never clobbering the complete one)
      manifest.json              server/capture manifest sidecar (when available)
      meta.json                  metadata (+ meta.partial.json for partials; includes live_origin and map/mode migration fields)
      raw\                       optional raw chunks: manifest.json, wire\<sha256>.zst, decoded\chunkNN.bin
  state\                         OPENWATCH_CONFIG_DIR: profiles, local\replays (offline OpenWatch store: index.json + <32hex>.prp), local\cache, local\collision, logs
  logs\openwatch-dll\            --log-dir for the OpenWatch DLL log
  logs\openwatch-prep.log        first-run preparation log (written by the GUI)
  logs\overlay-inject.log        overlay injection log (auto after Play Offline / manual full-suite / --inject-overlay; risk=accepted for live full-suite)
  logs\library-offline-sync.log  library → offline OpenWatch store auto-sync summary (written when demos are added or an entry fails)
  logs\config.log                config load/migration/corrupt-backup notes (v1.4.2)
  logs\migration.log             overlay legacy looks.json copy-migration note (overlay home layout; see docs\OVERLAY.md)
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
preferences.cpp activity_log.cpp jobs.cpp library_view.cpp map_names.cpp bulk_ops.cpp
staged_import.cpp undo_stack.cpp shortcuts.cpp theme.cpp text_layout.cpp window_layout.cpp
replaymeta.cpp editdraft.cpp library.cpp live.cpp harvest.cpp overlay.cpp import.cpp
selftest.cpp gui.cpp main.cpp` with
`cl /nologo /std:c++17 /O2 /MT /EHsc /Brepro /DUNICODE /D_UNICODE /DWIN32_LEAN_AND_MEAN /DNOMINMAX /utf-8 /W3 /Gy`
and links `/SUBSYSTEM:WINDOWS /OPT:REF /OPT:ICF /INCREMENTAL:NO user32.lib gdi32.lib shell32.lib comdlg32.lib advapi32.lib ole32.lib winhttp.lib ws2_32.lib`.
`/Brepro` makes builds deterministic. CI packages the committed, tested launcher binary
(`bin\iris.exe` in the public repo; `bin\iris.exe` here) as-is and does not rebuild
it with a different runner toolchain; OpenWatch is built with the pinned Go 1.27.5
(`GOTOOLCHAIN=local`) — see `release\README.md`.

Source modules: `util` (runtime home/paths including `<exe_dir>\config.json` precedence,
atomic writes, env block including child `IRIS_HOME`/`IRIS_HOME`/`IRIS_LIBRARY_DIR`,
CLI output), `sha256`, `zstdraw` (raw-block zstd frame decoder), `json`, `prp` (0xa9
header, record-stream validator, assembler, consolidated map/mode decode), `http` (WinHTTP
GET + retry), `memory` (read-only game process + snapshot source), `capture` (capture
pipeline, export listing; config definitions moved to `preferences`), `preferences`
(versioned `config.json` schema 2 + `ui` preferences load/validate/clamp/atomic save,
unknown-key preservation, migration/corrupt backup), `activity_log` (bounded in-memory
activity ring buffer), `jobs` (`JobRunner`/`JobContext` worker slot, progress/cancel,
per-item completion notification queue), `library_view` (pure replay-library
row/search/filter/sort/selection/reconciliation model used by the v1.5 toolbar),
`map_names` (game map/mode catalog with embedded fallback), `bulk_ops` (batch
rename/date/metadata previews and apply helpers), `staged_import` (staged import
preflight/commit), `undo_stack` (session-only byte-snapshot undo/redo with conflict
refusal), `shortcuts` (pure guarded shortcut mapping), `theme`/`text_layout`/
`window_layout` (pure color/contrast, edit-field caret geometry, DPI/work-area window
clamp helpers), `replaymeta` (Replay Library metadata `meta.json` / `meta.partial.json`,
lazy defaults, malformed/unreadable preservation + explicit repair, date normalization,
listing sorting, live_origin, optional creator metadata `user_tags`/`notes`/`rating`/
`collection`, folder-aware delete, reversible map/mode migration),
`editdraft` (key-bound Name/Date edit draft model; rename-only keeps exact seconds),
`library` (Add Demo, Export Bundle collision preflight/staging/atomic commit, offline-store
add/remove with store-file health validation/re-import, stale admin marker
detection/recovery, Check Live, per-demo folder layout, legacy flat migration +
`migration.log`, availability tags, test-only OpenWatch probe seam), `live` (Live Game
read-only memory hint scan, HTTP manifest verification, strict all-or-nothing harvest +
cleanup), `harvest` (headless local replay-store export + sidecars + meta init), `overlay`
(overlay DLL resolution, remote-thread injection, injection log), `import` (native
importer, OpenWatch path resolution, first-run bootstrap, command builders), `selftest`,
`gui`, `main`.

## Configuration (`config.json`)

Created with defaults if missing (schema `2` since v1.4.2). An older/unversioned or v1
valid file is migrated to schema `2` in place after validation: all existing keys are kept
with their values, a dev-repo OpenWatch default is normalized to empty (auto), out-of-range
numbers clamp/fall back to defaults, and wrong-type values use safe defaults. Unknown
top-level keys and unknown keys inside `openwatch_ports` and `ui`/`window` are **preserved**
across load/save. The original migrated file is copied to
`config.json.v1.bak-<unix>[-n]` before rewriting; a second load is a byte-stable no-op.
Writes are atomic (same-directory temp + flush + replace) and keep the original untouched
on failure. A malformed/truncated/non-object file is copied byte-for-byte to
`config.json.corrupt-<unix>[-n]`, the error plus backup name is logged to
`logs\config.log`, defaults are used in memory, and a fresh valid schema-2 file is written;
if the backup copy cannot be made, the loader refuses to overwrite the original. The GUI
footer shows `config error (defaults used)` and `--status` reports `config_error` until the
next clean run. UTF-8 BOM is accepted. Runtime home resolution is `IRIS_HOME` →
`IRIS_HOME` → `<exe_dir>\config.json` when it exists (portable/custom install, including
installer `/GAMEEXE=`) → `%USERPROFILE%\Documents\Overwatch\iris` default.

Schema `2` adds `"schema_version": 2` and a `ui` block (all optional; missing values use
defaults): `window {positioned, x, y, w, h, maximized}` clamped to the work area and
minimum 860x560, `last_tab` 0..2, `replays_subtab` 0..1, and canonical `library_search` /
`library_sort` / `library_filter` / `library_split_ratio` / `library_metadata_line` plus
`last_export_dir` / `last_import_dir` keys, all persisted and applied by the v1.5.0
toolbar/search/filter/sort/splitter/Date-line UI. Transient/busy/progress/error fields are
never persisted.

| key | default | meaning |
|---|---|---|
| `schema_version` | `2` | Config schema version (v1.4.2). Unversioned/v1 files migrate with a `config.json.v1.bak-<unix>` backup; unknown keys are preserved. |
| `ui` | defaults (all optional) | Launcher UI preferences: `window {positioned,x,y,w,h,maximized}`, `last_tab` (0..2), `replays_subtab` (0..1), `library_search`, `library_filter`, `library_sort` (7 modes + default), `library_split_ratio` (clamped 0.20–0.75; min list 220 / Details 240), `library_metadata_line` (Date line), `last_export_dir`, `last_import_dir`. Window values validated/clamped to monitor work area and min 860x560; old configs without new keys load defaults; invalid ratio clamps. |
| `game_path` | `""` (empty = auto-detect; detected path persisted) | Path to the Overwatch 1.74 game executable (`mygame.exe`, `Overwatch.exe`, or any compatible client executable name), used for OpenWatch play/prepare, status, capture, attach, and conflict checks. Empty triggers auto-detection; see "Game executable resolution" below. |
| `account` | `Player` | `--account` for OpenWatch play and the importer |
| `replay_root` | `http://127.0.0.1:13728/` | replay server root (trailing `/` added); requests `r/<match>/manifest.json` and `r/<match>/<sha256>` |
| `export_dir` | `<base>\data\replays` | replay Library root; relative values resolve against `<base>` (created config stores the absolute path). Each demo lives in `<export_dir>\<match-id>\` (see `docs\LIBRARY.md`). |
| `repo_dir` | resolved, maybe empty | source/build repo path (see above) |
| `editor_exe` | `""` | optional external editor for "Play in Editor"; button disabled while empty/missing |
| `auto_monitor` | `false` | persisted **Auto-monitor live capture** checkbox state |
| `harvest_local_auto` | `true` | automatically harvest/export finished local OpenWatch replays from `state\local\replays` into the library folders under `data\replays` (persisted **Auto-harvest local replays** checkbox in Replays → Settings → Automation & Capture; no game/replay viewer needed) |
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
  `Documents\Overwatch\iris`; set `IRIS_HOME=<unzipped folder>` (or
  `IRIS_HOME`) to keep everything portable next to the exe.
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

In 1.5.0 the GUI is the same custom-drawn 900x600 (96 DPI, DPI-aware) dark
OpenWatch-launcher-inspired layout: dark custom title bar (drag-to-move,
minimize/maximize/close; resizable frame; best-effort Windows 11 dark frame + rounded
corners), 176 px sidebar with brand `iris` · v1.5.0, cards/rows, a **purple** accent
(`#a78bfa`), and custom-drawn rounded buttons/cards/selectable lists/checkboxes. Window
title/class: `iris` / `IrisMainWindow`. Sidebar tabs: **Play**, **Live Game**, **Replays**
(Replay Library with **Library** / **Settings** sub-tabs) and an **Activity** sidebar
button (entry count; opens right-side history drawer). Ctrl+F search, F2 rename, Delete
request, F5 refresh, Ctrl+A select visible, Esc close/cancel/clear, Ctrl+Z/Y undo/redo,
Tab/Enter/Space focus and row navigation are supported with the existing subtle 2px purple
focus cue (`focusVisible` set by Tab/Shift+Tab, cleared on mouse clicks). Window
placement/size/maximized state, last tab, Replays subtab, search text, filter, sort,
splitter ratio, Date line and last export/import dirs restore from `config.json` `ui`
prefs, clamped to the nearest monitor work area and minimum 860x560; the logical minimum
scales with DPI but is clamped to available work area (125–200% DPI tested at 1366x768-class
work areas). Small informational text/placeholders use `C_DIM` `#96979d` (minimum 4.71:1
WCAG contrast; disabled control ink stays dimmer). Launcher binaries/strings use neutral
`iris` naming and runtime paths/env values (no developer paths; see the Overlay section of
`docs\OVERLAY.md` for the overlay home layout).

- **Play tab** -- offline OpenWatch launcher:
  - Heading `Play Offline`, a one-line distinction: `Offline client — iris runs its own
    local server. Live Game instead connects to a remote server.`, a hint line (ready /
    refusal reason), **Play Offline** button (becomes **Stop OpenWatch Server** while its
    child runs; **Preparing…** with **Cancel** during first-run preparation), and **Open
    Replays Folder**.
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
    with cwd = `openwatch_dir`, child environment `OPENWATCH_CONFIG_DIR=<base>\state`,
    `IRIS_LIBRARY_DIR=<base>\data\replays`, `IRIS_HOME=<base>`, `IRIS_HOME=<base>`,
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
- **Live Game tab** -- simplified official/remote server workflow (see "Live Game"
  section below; no Open Replays Folder button here — it lives in the Play tab and
  Replays → Settings):
  - Instruction line: `Connected to remote server — open a replay in-game, then Scan
    Live Game → Harvest Replay.`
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
- **Replays tab** -- Replay Library with two sub-tabs: **Library** and **Settings** (full
  details in `docs\LIBRARY.md`):
  - **Library sub-tab** (v1.5.0 workflow):
    - Title/Replays + **Library** / **Settings** sub-tabs + toolbar row A: search field
      (focus ring, caret/selection, clear `×`, **Ctrl+F**), Undo/Redo buttons, **Sort**
      dropdown (Default, Date newest/oldest, Name A-Z/Z-A, Duration, Size, Recently
      modified), **Add Demo…**, then filter chips with live counts (**All**, **Live**,
      **Imported**, **Live+Imported**, **Partial**, **Expired**) and the bulk action bar
      when rows are selected (`N selected`: **Export…**, **Rename…**, **Date…**,
      **Metadata…**, **Delete…**, **Check Live**, **Clear**; hidden-selection notice
      included).
    - Search is case-insensitive ALL-token across display name, match id
      (hyphenated/compact), map/mode names + numeric ids, source, collection, tags, notes,
      rating (`rating:5`/`5star`), stable key and `happened_at`; empty search/filter shows
      "No replays match your search or filter" with **Clear Filters**; Details shows
      "N replay(s) selected (hidden by search/filter)" when the primary row is filtered
      out. Map/mode display uses `MapModeCatalog` (`game_maplist_174.json` from repo/exe/
      base dirs, file overrides embedded fallback): `Temple of Anubis (91) · Mode: Assault
      (20)`, unknown `Map 9999`, missing `—`.
    - **Library list** (left): merges library entries from `data\replays\<match-id>\`
      with verified live-only rows from the current Live Game scan; sorted by the chosen
      sort mode (Default = legacy `happened_at` descending then name). List cards show
      display name + tag pills, and an optional **Date line** (`ui.library_metadata_line`)
      adds date/duration and compact `#tag` chips. Resizable splitter between list and
      Details (drag region, clamped ratio 0.20–0.75 / min 220 px list / 240 px Details).
      Pills: primary `LIVE` (**purple**) / `IMPORTED` (**green**) / `LIVE + IMPORTED`
      (split purple + green) plus warning/red `PARTIAL` / `EXPIRED`; CLI `--list-replays`
      uses the same tag names. Legacy flat files auto-migrate on first scan (idempotent,
      conflicts logged to `<export_dir>\migration.log`). Double-click reveals the demo
      file in Explorer (live-only rows open the library folder).
  - **Settings sub-tab**: **Automation & Capture** — **Auto-harvest local replays**
    (`harvest_local_auto`, default `true`), **Auto-monitor live capture** (`auto_monitor`,
    default `false`), **Capture Replay** (becomes **Capturing…** with **Cancel**; enabled
    while the game runs), **Harvest Local** (becomes **Harvesting…** with **Cancel**);
    **Paths & Tools** — Game path field + **Browse Game…**/**Verify** (`Verify Game: OK —
    … (mygame.exe)`), Editor path + **Browse Editor…**/**Verify** (`not configured`
    warning or OK), **Open Replays Folder** (`ShellExecute open <export_dir>`), **Play in
    Editor**, **Sync Library to Offline Game Now** (runs the library → offline store sync
    immediately; disabled/refused while Play Offline/`openwatch.exe` is running with
    `Sync skipped: Play Offline/OpenWatch is running - close it first.`). Native Windows
    open-file dialogs; cancel leaves config unchanged; chosen paths persist and log
    activity. Sync note (`Library demos sync automatically into Play Offline → Career →
    Replays.`); **Status & Log** (harvest/capture/sync status lines, sync-active/deferred
    line, overlay log tail, `logs\library-offline-sync.log` · `logs\overlay-inject.log`).
    When `state\local\admin.json` is stale (no launcher child and no `openwatch.exe`),
    Settings shows a warning and **Clear Stale Marker…**, which moves it aside to
    `admin.json.stale-<unix>` and auto-retries sync; an active session is never disturbed.
    All launcher runtime paths (config/logs/data/state/replays/export/screenshots/temp)
    resolve under the runtime base (`runtime_paths`).
  - **Activity drawer** — sidebar **Activity** button (with ring entry count, hidden when
    0) opens a right-side drawer over a backdrop: newest-first entries (UTC time,
    severity, operation, message, detail), scroll, **Copy All**, **Open Logs**, **Clear**
    ("No activity yet."); **Close**/backdrop/Esc. Entries logged for jobs (import/export/
    delete/sync/metadata/refresh/stage-import/check-live), undo/redo and config/path
    updates with success/warning/error colors; clicks consume actions and do not fall
    through.
  - **Undo/redo** — byte-snapshot `UndoStack` (capacity 50, session-only) records
    batch rename/date, single/batch metadata, repair metadata and inline Name/Date
    commits; toolbar **Undo**/**Redo** or Ctrl+Z/Ctrl+Y; all-or-nothing external-change
    conflict check aborts safely and leaves stack/files untouched; undo/redo restore
    exact bytes then coalesce refresh. Delete (permanent), export, staged import and
    settings/path changes are not undoable.
  - **Details pane** (right, for the selected entry): all metadata lives here —
    **Name**, **Date**, source, duration, size, partial flag, library path, offline
    status, and live origin; live-only rows show their duration/chunks in the details
    pane too. The **Name** and **Date** (local time; stored as `happened_at` UTC; 1.1.0
    label was *Happened*) inline editor is preserved (click/typing, Ctrl+A/C/X/V,
    Shift+arrows/Home/End, Backspace/Delete, Home/End/arrows; **Enter**, **Tab**, **Save
    Details**, switching fields/rows/tabs, or clicking elsewhere commits; **Esc**
    reverts; empty names rejected `Name cannot be empty (not saved).`; invalid dates
    `Invalid date. Use YYYY-MM-DD [HH:MM]`; Save Details shows `Saved.`, re-sorts and
    keeps selection; partial captures read-only `Partial capture — editing disabled.`).
    Meta summary shows source, duration, size, optional map/mode, library path, offline
    status, and live-origin/status when present. The details pane remains decluttered
    (no location cards, no Offline Game store card, no Add/Remove Offline Game buttons):
    - **Name / Date** inline editor + **Save Details** (persisted per-demo `meta.json`);
      the draft is bound to the replay row key, survives background refreshes (keeps
      text/caret/selection/validation errors) and on conflict (original disappears) is
      retained with an explanation rather than written to another replay; Esc/revert
      discards the draft and reloads the original state. Rename-only saves preserve the
      original `happened_at` seconds exactly; edited dates normalize. Loose native-reel
      entries without a known duration display `duration unknown`. Painting and click
      hit-testing share caret geometry (insets, horizontal scroll) for long names, and
      cut keeps text/selection if clipboard transfer fails.
      If `meta.json` is unreadable or malformed, its bytes are never overwritten by
      defaults: the Library bottom bar and Details show an orange warning, Name/Date
      editing is disabled for that row, and the action row shows **Repair Metadata…**
      instead of **Save Details** (only for broken rows). Repair copies the original bytes
      to `meta.json.corrupt-<unix>[-n]` beside it, then writes valid defaults from
      manifest/mtime; backups are skipped by library migration and stay in place.
    - **Creator metadata and actions:** optional `user_tags`, `notes`, `rating` (0–5),
      `collection` fields appear in Details (`Tags: … · Rating: N/5 · Collection: …`,
      `Notes: …` with newlines preserved in file/modal and shown as spaces in summary)
      and in list `#tag` chips. **Metadata…** opens the editor modal (prefills from the
      primary selected replay; with multi-selection only fields changed from prefill are
      applied to all selected; clearing a field removes it). Details actions and the
      right-click context menu offer **Reveal** (Explorer), **Copy Name**, **Copy Path**,
      **Editor** (Play in Editor), **Metadata…**, **Export Bundle…**, **Delete**, **Clear**.
      Copy Name/Path and Activity Copy All are verified against CF_UNICODETEXT; an unset
      editor reports `Play in Editor: no editor configured. Set "editor_exe" in config.json.`
    - **Delete Library Copy** (partials: **Delete Partial**; confirmation modal). The modal
      captures the replay identity (key, match id, name, partial flag) at open; all modals
      block drag/drop imports and background reselection. Confirming re-resolves the
      captured target against a fresh library scan and cancels safely (explaining why,
      deleting nothing) if it is missing or changed; it never falls back to the current
      selected row. Delete Library Copy removes the library folder **and** the matching
      offline-store entry + unreferenced store `.prp` copy when
      Play Offline/`openwatch.exe` is stopped; if the server is running it refuses and
      asks you to close Play Offline first. Delete Partial removes only the partial files
      and keeps the complete sibling.
    - **Export Bundle…** (complete library replays only; disabled/refused for live-only
      and partial rows): opens a modern Windows Explorer-style Common Item Dialog folder
      picker (`IFileOpenDialog` + `FOS_PICKFOLDERS`, `Choose folder to export bundle
      into`) and writes a readable bundle
      `<dest>\<Sanitized Name>\<Sanitized Name>.prp` + `meta.json` (readable names are
      used only in bundles; the library stays keyed by internal match id; bundle meta
      clears `live_origin`/`manifest_path`, sets `partial: false`). Preflight detects
      existing/case-insensitive/sanitized-identical and within-batch collisions: the
      collision modal defaults/focuses **Keep Both** (` (2)`, ` (3)`…), **Replace…** opens
      a danger-styled confirmation defaulting to Cancel, and Cancel/Esc leaves the existing
      bundle untouched. The bundle is staged in `<dest>\.iris-export-stage-*`, validated
      (copy size/SHA-256, meta parse/match_id/name), then atomically renamed into place;
      Replace moves the old bundle to `.iris-export-old-*` with rollback on failure. The
      status line reports outcome and final destination; staging leftovers are cleaned on
      any failure/cancel.
    - **Check Live** / **Harvest Replay** (shown for entries with a live origin or
      live-only rows): **Check Live** probes `GET <root>r/<match>/manifest.json` — HTTP
      200 sets `live_origin.status = live` and refreshes `last_seen_utc`, HTTP 404 sets
      `status = expired` and tags the row `EXPIRED` (writes `meta.json` for library
      entries; updates the live-only row in place); other errors show the error and keep
      the last known status. **Harvest Replay** runs the strict all-or-nothing HTTP
      harvest into the library (`data\replays\<match-id>\replay.prp` + `manifest.json` +
      `meta.json` with `live_origin`; temp/partial files removed on failure/cancel;
      strict cleanup and adaptive timeouts unchanged from 1.1.0). For a library entry it
      uses the recorded `live_origin.root`.
  - **Add Demo… / staged import review** (v1.5.0): opens the **Add Demo to Library**
    modal (**Add .prp Files…**, **Add Demo Folder…**, **Cancel**; note `Library demos
    sync automatically into Play Offline when the server is stopped.`)
    with modern Windows Explorer-style Common Item Dialogs (`IFileOpenDialog` /
    `IFileDialog`): multi-select `.prp` files (`Choose replay .prp files`) and folder
    picker (`FOS_PICKFOLDERS`, `Choose demo folder`), plus **Include subfolders
    (recursive scan)** checkbox (default off; drag/drop uses its current in-memory value).
    Drag/drop `.prp` files/folders onto the window does the same. Instead of importing
    immediately, staging runs asynchronously and opens **Add Demo — Review staged
    imports**.
    - **Preflight statuses (advisory/read-only over sources):** each row shows source
      detail, date (local), short match id, map/duration and status: **Ready**,
      **In library (skip)** (identical content; default excluded, can be included to
      update metadata), **Batch duplicate** (later duplicate of an earlier row;
      excluding/removing the first re-stages it Ready), **Conflict** (same match id,
      different content; blocked), **Partial** (blocked), **Invalid** (blocked). Dropping a
      folder with no immediate `.prp` shows blocked Invalid "No .prp replay found in
      folder" so recursion expectations are visible.
    - **Review controls:** per-row include checkbox, row selection, editable Name and
      Date (`YYYY-MM-DD` or `YYYY-MM-DD HH:MM`, blank/unchanged keeps source timestamp;
      invalid date rejected with modal error), **Select All** (includes all non-blocked),
      **Remove** (removes row and re-stages remaining duplicates/conflicts), **Add
      Selected (N)** (disabled at 0), Cancel/Esc logs cancellation and leaves library
      unchanged; recursive scan count appended to modal subtitle when enabled.
    - **Commit:** itemized launcher job; strict `add_demo_to_library` validation runs
      again at commit; per item Imported / Already in library / Metadata updated / error;
      completion `Import complete: X ok, Y skipped, Z failed, W cancelled`; activity log,
      auto-sync only after clean completion, coalesced refresh, **Retry Failed** for
      missing/changed sources. Sources are never modified; name/date overrides apply only
      to the copied library replay.
    - Accepted inputs/name/match-id/date resolution and strict `.prp` validation are
      unchanged: loose `.prp` or demo folder (`replay.prp` + meta/manifest, `<Name>.prp` +
      `<Name>.meta.json`, or exported bundle); display name override → meta → folder →
      filename stem → `Replay <id8>`; match id meta/manifest → header `instance_id` →
      filename → deterministic SHA-256 local id for zero-ID native files; date override →
      meta → manifest generated → file mtime; partial/invalid rejected without copying.
      Copies into `data\replays\<match-id>\` (`replay.prp`, `meta.json`, `manifest.json`
      if present; stale partials removed), `source: "manual"`, tagged `IMPORTED`; complete
      demos auto-sync when server stopped. Duplicates: identical content not recopied
      (name/date override applies to existing meta, `live_origin` preserved); different
      content for same match id refused without overwriting. A complete replay is never
      clobbered by partial/invalid input.
  - **Harvest Local** (Settings → Automation & Capture) -- headless export of finished
    matches from the OpenWatch local replay store (`state\local\replays\index.json` +
    finished `.prp` files) into `data\replays\<match-id>\` (`replay.prp` + `manifest.json`
    + `meta.json`, lazy meta never overwriting existing meta), without opening or playing
    a replay and without any ReplayController/memory scan. Shows progress/result in the
    status box.
  - **Auto-harvest local replays** checkbox (Settings → Automation & Capture) -- when
    the local replay `index.json` signature changes, finished local replays are
    harvested automatically without clicking the button (no memory scans).
  - **Auto-monitor live capture** (Settings → Automation & Capture) -- each poll re-reads the cached controller address; for a streamed
    server replay (`http-chunks`) whose match id is not already completely captured, a
    capture worker starts immediately for a new match and retries an incomplete match at
    most every 30 s (dedupe by match id; complete short-circuits). State is saved to
    `config.json`. When off, the launcher is on-demand only and does not periodically scan
    game memory.
  - **Capture Replay** (Settings → Automation & Capture) -- fresh read-only attach + memory scan + capture on a worker
    thread for live server-streamed replays into the per-demo folder (`replay.prp` or
    `replay.partial.prp` — partials never clobber the complete replay); `--capture-once`
    keeps the partial-capture behavior. Status box shows `Capture: COMPLETE ...` /
    `Capture: PARTIAL ...` / `Capture: FAILED ...`.
  - **Sync Library to Offline Game Now** (Settings → Paths & Tools) -- runs the automatic
    library → offline OpenWatch store sync immediately (complete library demos imported
    into `state\local\replays\index.json`; partials skipped; existing store entries not
    in the library preserved). Requires Play Offline/`openwatch.exe` stopped; otherwise
    refuses and asks to close Play Offline first. The same sync runs automatically before
    Play Offline starts and when the server is stopped after Add Demo/harvest.
  - **Status box** (bottom): local harvest, capture, sync, and last add/import/remove/
    delete result.

Polling is light: Toolhelp32 lookups (resolved game executable filename, `openwatch.exe`)
+ fixed-address vtable qword check and cached controller read (~KB) per second. A full
memory scan is **not** run periodically while Auto-monitor is off; it runs on a manual
**Capture Replay** click, and at most every 5 s only when Auto-monitor is explicitly
enabled. The **Live Game** scan is separate from polling and runs only on a **Scan Live
Game** click or on entering the Live Game tab (once per running game PID).

### Replay Library metadata (`meta.json`)

In 1.2.0 each demo folder `data\replays\<match-id>\` carries `meta.json` (and
`meta.partial.json` for a partial capture alongside `replay.partial.prp`). Legacy flat
`<match>.meta.json` / `<match>.partial.meta.json` files are migrated into the folder on
first library scan (display name preserved). Schema (written atomically, UTF-8 JSON,
`version: 1`):

| Field | Meaning |
| --- | --- |
| `version` | Schema version (`1`). |
| `match_id` | Stable internal match id (`<16hex>-<16hex>`, or deterministic local id for zero-ID native files). |
| `name` | Display name; default `Replay <first8>` of the match id (Add Demo defaults: meta → folder → filename stem → `Replay <id8>`). |
| `happened_at` | UTC ISO-8601 `YYYY-MM-DDTHH:MM:SSZ`. UI/CLI input without a timezone is local time and is converted to UTC; `YYYY-MM-DD` alone is accepted as local midnight. |
| `source` | `local-store` (local harvest), `http` (strict live/HTTP harvest), `capture` (viewer/`--capture-once`), `imported` (import), `manual` (Add Demo), or `unknown`. |
| `duration_s` | Duration in seconds from the sidecar (`capture.duration_total_s`, `seconds`, or embedded manifest last chunk end). |
| `map`, `mode` | Optional numeric values from the embedded manifest header. |
| `updated_utc` | Last write time (UTC). |
| `live_origin` | v1.2.0, for replays sourced from live HTTP: `{root, match_id, last_seen_utc, status}` — normalized server replay root URL (trailing `/`), live match id, last verification/harvest time (UTC), and live status: `live` (HTTP 200 / verified / harvested) or `expired` (HTTP 404 on **Check Live**/scan sync). Probe/network errors return an error and leave the last known status unchanged (legacy aliases `reachable`/`verified`/`ok` = live, `404`/`not_found`/`gone` = expired are read). |
| `legacy_map`, `legacy_mode` | v1.4.1, only on migrated records: original raw tagged map/mode values (64-bit) preserved for `--migrate-replay-meta --revert`; `map_mode_migrated_utc` records when the correction ran. Untagged 32-bit ids are never rewritten. |
| `user_tags` | v1.5.0 optional string array, absent by default; trimmed, deduped case-insensitively preserving first casing; written only when set. |
| `notes` | v1.5.0 optional string, absent by default; multiline preserved; summary shows newlines as spaces. |
| `rating` | v1.5.0 optional integer 0–5; 0/blank means unset (field removed); invalid CLI rating exits 2 without writing. |
| `collection` | v1.5.0 optional trimmed string, absent by default. |

- **Folder layout:** `<match-id>\replay.prp`, `manifest.json` (when available),
  `meta.json`, optional `raw\` chunks; partials are `replay.partial.prp` +
  `meta.partial.json` + optional `manifest.partial.json` and never overwrite the
  complete replay/meta/manifest/raw files. Unknown fields in an existing `meta.json`
  are preserved on save.
- **Lazy creation / defaults:** a missing `meta.json` is created when the library is
  scanned (Replays tab, `--list-replays`) or after a successful capture/harvest/Add Demo.
  `happened_at` derivation prefers the local-store sidecar `start`, then `end`, then
  `generated` (or the embedded manifest/sidecar wall clock), falling back to the `.prp`
  file mtime; bare exports default to `Replay <first8>`, `source: unknown`,
  `duration_s: 0`.
- **Creator metadata (v1.5.0):** optional `user_tags`, `notes`, `rating`, `collection`
  are absent by default and only written when set; they round-trip through `meta.json`,
  GUI Details/Metadata modal, batch Metadata apply, CLI `--set-replay-meta` and
  `--list-replays --json`, migration and Export Bundles; unknown fields are preserved;
  legacy clean metadata stays clean. Inline Name/Date remains the single authoritative
  name/date editor; batch rename/date and staged-import name/date edits update the same
  fields and Undo/Redo covers metadata/rename/date/repair/inline commits (session-only).
- **Malformed/unreadable preservation (v1.4.2):** an existing unreadable or invalid
  `meta.json` is never treated as missing and never overwritten by defaults; its bytes are
  preserved, load/save/migration refuse it, and `--list-replays` reports
  `meta_invalid`/`meta_unreadable` + `meta_warning` (plain text includes
  `meta_warning=...`). Repair is explicit only: GUI **Repair Metadata…** or CLI
  `--repair-replay-meta MATCH [--out DIR] [--json]` copies the original bytes to
  `meta.json.corrupt-<unix>[-n]` and writes valid defaults from manifest/mtime. Only a
  confirmed missing file auto-creates defaults.
- **Never clobbers edits:** capture, local harvest, strict live harvest, and Add Demo
  duplicate handling create/update metadata without clobbering a user-edited `name` /
  `happened_at`. Re-harvesting/capturing the same match atomically replaces the replay
  and manifest but preserves user-edited metadata.
- **Sorting:** the Replays tab list and `--list-replays` sort by `happened_at` descending
  (fallback file mtime), then name.
- **Editing:** inline Name + Date fields in the Replays tab (Date = local time, stored
  as `happened_at` UTC; partial captures are read-only: "Partial capture — editing
  disabled.") or `--set-replay-meta`. Writes are atomic (`write_file_atomic`); saving a
  name with an unchanged Date field preserves the exact original `happened_at` instant
  (seconds/timezone preserved); malformed/unreadable metadata refuses edits until repaired.
- **Deletion:** **Delete Library Copy** / `--delete-replay` removes the library folder for
  the match: `replay.prp`, `manifest.json`, `meta.json`, and `raw\` if present; deleting a
  partial removes `replay.partial.prp` + `meta.partial.json` (+ its partial sidecar) only
  — the complete replay, metadata, and offline-store copy stay. The GUI confirmation is
  bound to the identity captured when the modal opened and cancels safely if that replay
  disappeared or changed before confirmation. For a complete library entry, deletion also
  removes the matching Offline Game store entry (including unhealthy/raw index entries) +
  unreferenced store `.prp` copy (`state\local\replays\<32hex>.prp` + `index.json` entry)
  when Play Offline/`openwatch.exe` is stopped; if the server is running it refuses and
  asks you to close Play Offline first. The automatic sync recreates store entries for
  library demos before Play Offline starts and validates/re-imports unhealthy entries.
- **Export Bundle...:** writes `<dest>\<Sanitized Name>\<Sanitized Name>.prp` +
  `meta.json`; readable names appear only in bundles.

## CLI (same exe, no window when args are given)

Output goes to inherited stdout/stderr (pipes/redirection) or the attached parent console
(`AttachConsole` + `CONOUT$`). PowerShell `& iris.exe --selftest | ...`, Python
`subprocess.run`, and `Start-Process -Wait` wait for exit; from `cmd.exe` scripts use
`start /wait` or redirection. `--help`, `-h`, `/?` print usage. Unknown arguments print
usage and exit 2. `--help` is authoritative for the exact option list; `--allow-running`
and its alias `--server-stopped` are accepted by `--add-demo` (with `--import`),
`--add-to-offline`, and `--remove-from-offline`.

| command | behaviour |
|---|---|
| `--selftest [--fixture DIR]` | offline; default fixture `<parent of base>\ReplayArchive` (e.g. `%USERPROFILE%\Documents\Overwatch\ReplayArchive` for the default base; pass `--fixture` when `IRIS_HOME`/`IRIS_HOME` changes base). Embedded vectors + fixture checks + in-process loopback HTTP capture (503 retry, resume, complete upgrade), strict-harvest checks (auto deadline, memory hints, complete/replace/404/hash/decode/cancel/deadline cleanup), metadata checks (lazy meta defaults, rename/date validation, sorting, delete complete/partial), v1.2.0 Replay Library checks (folder layout + legacy flat migration + `migration.log` + idempotence, availability tags, Add Demo defaults/validation/duplicates/bundle re-import, Export Bundle, offline add/remove + `admin.json` refusal, Check Live 200/404/timeout), auto-sync, delete-demo, 1.3.3 pill-color/list/overlay-selector checks, 1.4.0 `IMPORTED` / `LIVE + IMPORTED` tag checks, 1.4.1 checks (export collision reasons/Keep Both/Replace/Cancel/atomic staging-failure/batch per-item outcomes, edit-draft refresh/disappearance/restore/save/conflict/Esc, tagged/untagged/short map-mode headers + add-demo decode + migration twice/corrupt/untagged/revert/scan auto, runtime paths/child env, stale marker detect/refuse/clear→sync+delete), 1.4.2 checks (OpenWatch probe-injection stopped/active doubles; `library_view` default order/filters/search/all sorts/keys/selection/reconcile; `jobs` busy/kind/progress/per-item/drain/cancel/hold-ack/exception; `activity_log` fields/ring eviction/queries/clear/seq; preferences 12 checks incl. schema 2 migration/corrupt/atomic/precedence; QC2 17 checks incl. delete identity, malformed meta preservation/repair, offline store health validation/re-import, rename seconds, clipboard cut, caret geometry, contrast, DPI clamp, home resolution), and **1.5.0 checks** (16 new: map/mode embedded+parsed catalog; tag CSV/normalize/dedupe + MetaPatch clamp/trim; batch rename preview/collisions/invalid; batch date exact-seconds/SetLocal/shift parser; library view metadata search + filter counts; multi-select filtered Ctrl/Shift/select-all/retain/splitter clamp; staged import recursive preflight statuses/meta; within-batch duplicate remove/restage + name/date edit validation + commit override + source untouched; temp cleanup; jobs itemized progress/outcomes/payload/retry only failed; jobs cancel remaining/custom task/exception; retryable failure survives auto refresh/sync/stage, retry only failed, new user job clears; undo/redo bytes/conflict refusal/capacity; prefs persist/old defaults/ratio clamp; shortcut mapping + focus/modal guards; metadata roundtrip tags/notes multiline/rating/collection/unknown + export bundle fields + legacy clean meta). **197 checks** total; v1.5.0 `bin\iris.exe` passed **197/197** clean in isolated temp homes (probe doubles mean no dependency on host `openwatch.exe`; still run with an isolated home/fixture and Play Offline/OpenWatch stopped). Exit 0 iff all checks pass. |
| `--status [--pid N]` | JSON status: tool/version, base_dir, config (current keys), config_created/config_error (includes a corrupt-recovery warning when applicable), resolved `openwatch_exe`/`openwatch_dir`/`openwatch_present`, editor presence, game (`running`, `pid`, `process_count`, `base`, `build`, `source`), scan stats, controller (`found`, `address`, `kind`, `active`, `source`, `match_id`, `duration_s`, `clock_s`, chunks, warnings), exports (name, size, partial). The config file is schema 2 with a `ui` block (v1.5.0 adds library search/filter/sort/splitter/Date line/last export-import dirs); corrupt configs are backed up to `config.json.corrupt-*` with a note in `logs\config.log`. Accepts global `--game PATH`. |
| `--capture-once [--pid N] [--root URL] [--out DIR] [--retries N] [--retry-delay S] [--timeout S]` | one fresh read-only attach + scan + poll against the resolved game process; streamed replay -> capture pipeline; local-file/idle -> clean report. Exit 0 report/capture ok, 2 attach/no controller, 3 capture failed. Accepts global `--game PATH`. |
| `--fetch-match <match> [--root URL] [--out DIR] [--manifest PATH] [--retries N] [--retry-delay S] [--timeout S] [--deadline S]` | no game; strict fetch: manifest (`--manifest` local file or `GET <root>r/<match>/manifest.json`) + **all** chunks from `<root>`, verify size/SHA-256, decode raw-block zstd, validate record stream, store into the library folder `<out>\<match>\replay.prp` + `manifest.json` + `meta.json` with `live_origin` (`<out>` is the library root, default `<base>\data\replays`; strict sidecar; no partial files; `.partial.prp`/temp removed on failure/cancel). `--timeout` per-request/chunk seconds (1..300, default 10), `--retries` attempts (1..10, default 2), `--retry-delay` seconds (default 0.5), `--deadline` overall seconds (default `live_harvest_timeout_s`, 0 = auto). Prints `[capture]` + `[harvest] ok` lines. Exit 0 only on complete `.prp`, 3 on failure, 2 bad args/manifest. |
| `--harvest-local [--state-dir DIR] [--out DIR] [--force]` | no game / no viewer / no memory scan: read the OpenWatch local replay store (`<state>\local\replays\index.json` + finished `.prp` files; default state `<base>\state`) and export each finished match into the library folder `<out>\<match-id>\replay.prp` + `manifest.json` + `meta.json` (default out `<base>\data\replays`; legacy flat outputs auto-migrate on first library scan). Validates size/header/record stream; same-content outputs are skipped unless `--force`; never writes to the state dir; `incoming\*.part` is never read. Prints `[harvest]` progress/results. Exit 0 if the harvest ran with no failed entries, 1 otherwise. |
| `--harvest-match <matchid> [--root URL] [--out DIR] [--manifest FILE] [--retries N] [--retry-delay S] [--timeout S] [--deadline S]` | strict headless HTTP harvest alias for `--fetch-match`: no game; fetch manifest (unless `--manifest FILE` given) + **all** chunks from `<root>` (default `replay_root`) over HTTP, verify/decode/assemble into `<out>\<match-id>\replay.prp` + `manifest.json` + `meta.json` (`live_origin`; `<out>` = library root); same options/defaults as `--fetch-match`. Any failed/missing/invalid chunk, incomplete stream, or cancel aborts and removes temp/partial outputs (including `.partial.prp`). Exit 0 only when the complete `.prp` was assembled, 3 otherwise, 2 bad args/manifest. |
| `--scan-live [--pid N] [--game PATH] [--root URL] [--json]` | read-only live scan of the running game (accepts `--pid` or resolved game executable / `--game PATH`; `--root URL` overrides the config extra root): searches committed readable memory for `r/<16hex>-<16hex>/` row strings (and `r/<...>/manifest.json` references) and replay root URLs (e.g. `http://<server>:13728/`), probes roots in order (memory replay-port roots, config/`--root`, loopback 13728/23728 fallbacks, other observed roots up to 12), and verifies manifests over HTTP (3 s probe; `header.instance_id` must match). Prints `[scan-live]` roots/matches (or JSON with `--json`: `pid`, `game_exe`, `base`, `regions`, `mb_scanned`, `scan_sec`, `roots`, `roots_observed`, `matches` with `match_id`/`verified`/`status`/`root`/`chunks`/`wire_bytes`/`duration_s`/`build`/`map`/`mode`/`memory_hits`/`manifest_ref`, `verified`). Exit 0 when the scan itself succeeded (even with 0 matches), 2 attach/pid error. User-triggered one-shot; no background scan. |
| `--harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] [--timeout S]` | scan the running game + strict headless harvest for official/remote server replays: requires a running game/pid (`--pid` or resolved game executable / `--game PATH`); runs the same read-only scan first, then stores the first verified match (or `--match ID`, must be verified by the scan unless `--root` is given; `--root URL` overrides the root). With both `--match` and `--root`, a failed scan is tolerated and the direct fetch proceeds. Fetches manifest + **all** chunks over HTTP, verifies size/SHA-256, decodes raw-block zstd, validates, and stores into `<out>\<match-id>\replay.prp` + `manifest.json` + `meta.json` (`live_origin`; `<out>` = library root, default `<base>\data\replays`). Per-request/per-chunk timeout 10 s, 2 attempts/0.5 s; overall timeout `--timeout` or `live_harvest_timeout_s` (0 = auto). Any 404, timeout, hash/decode error, incomplete stream, or cancel aborts, deletes temp/partial files (including `.partial.prp`), and exits non-zero with a clear `[harvest-live] FAILED ... Harvest failed: ...` error. Exit 0 ok, 2 scan/args/not-verified, 3 harvest failed; never leaves a partial live export. |
| `--list-replays [--out DIR] [--state-dir DIR] [--json]` | scans/migrates the library (legacy flat → `data\replays\<match-id>\`; lazily creating default `meta.json` only when confirmed missing; runs the guarded map/mode migration, storing `legacy_map`/`legacy_mode`; malformed/unreadable `meta.json` bytes are preserved and skipped by migration with a warning) and lists entries sorted by `happened_at` descending then name. `--state-dir` overrides `<base>\state` for the offline-store presence check, which validates the store file name/existence/non-empty/size match (v1.4.2). Text lines include `tags=[...]`, `live_origin=<status>`, `duration unknown` when unknown, and `meta_warning="..."` for broken metadata; `--json` fields: `out_dir`, `count`, `replays[]` with 1.1.0 metadata (`match_id`, `name`, `happened_at`, `happened_local`, `source`, `duration_s`, `map?`, `mode?`, `updated_utc`, `size`, `partial`) plus `duration_known`, `meta_exists`, `meta_invalid`, `meta_unreadable`, `meta_warning`, `user_tags`, `notes`, `rating`, `collection`, `file`, `prp_path`, `library_dir`, `manifest_path`, `meta`, `offline_ready`, `tags[]` (primary `LIVE`/`IMPORTED`/`LIVE + IMPORTED` + `PARTIAL`/`EXPIRED` only; no store badges), `primary_tag`, `availability {live, imported, offline (legacy alias of imported), partial, expired, offline_ready, offline_present, live_only}`, `live_origin` (object or `null`). Text lines include `tags=[...]` using the same 1.4.0 tag names. Exit 0. |
| `--set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--tags a,b] [--notes TEXT] [--rating 0..5] [--collection NAME] [--clear-tags\|--clear-notes\|--clear-rating\|--clear-collection] [--json]` | folder-aware: accepts a match id, demo folder/relative path, or file name (`<match>.prp`/`.partial.prp`; complete preferred) and sets `--name NAME` (trimmed, non-empty), `--date DATE` (local `YYYY-MM-DD` or `"YYYY-MM-DD HH:MM"`, stored UTC ISO; other ISO forms with `T`/seconds/offset/Z accepted), and v1.5.0 creator metadata `--tags` (comma-separated; trimmed, deduped case-insensitively preserving first casing), `--notes TEXT` (multiline preserved), `--rating 0..5` (integer; 0/blank unsets), `--collection NAME`, plus `--clear-tags/--clear-notes/--clear-rating/--clear-collection`. Partial updates preserve other fields/unknown JSON; invalid rating exits 2 without writing. Rename-only (Date omitted/unchanged) preserves original `happened_at` seconds. Refuses malformed/unreadable `meta.json` without modifying bytes (exit 1; use `--repair-replay-meta` first). Saves atomically (`updated_utc` refreshed), prints `[set-replay-meta] ok ...` or entry JSON with `--json`. Exit 0 ok, 2 bad args/not found/invalid name/date/rating, 1 load/save failure. |
| `--repair-replay-meta <match> [--out DIR] [--json]` | v1.4.2: explicit recovery for a malformed/unreadable `meta.json` (or partial meta) of a library entry. Copies the original bytes to `meta.json.corrupt-<unix>[-n]` beside it (unique suffix on collision; refuses if backup fails), then atomically writes valid defaults rebuilt from the manifest/file mtime and clears the broken flags. Backups are skipped by later library migration/refresh. Prints `[repair-replay-meta] ok ...` / JSON with `--json`; exit 0 on success and non-zero if not found, bad args, or backup/write fails. |
| `--delete-replay <match> [--out DIR] [--state-dir DIR] [--allow-running]` | folder-aware **Delete Library Copy**: removes the library folder for the match (`replay.prp`, `manifest.json`, `meta.json`, `raw\`); deleting a partial removes `replay.partial.prp` + `meta.partial.json` (+ `manifest.partial.json`) only and keeps the complete replay; deleting a complete library entry also removes its Offline Game store entry + unreferenced store `.prp` copy when the server is stopped (refused with exit 3 while a server appears running, unless `--allow-running`/`--server-stopped` for a known-stale `admin.json`; `--state-dir` overrides `<base>\state`). Refusal/skipped messages identify a stale marker; recover with `--clear-stale-marker` (or Settings → Clear Stale Marker…) when no session is active. Prints `[delete-replay] ok ... offline_store_removed=N ...` or `[delete-replay] error=...`. Exit 0 ok, 2 not found/bad args, 3 server running refused, 1 delete error. |
| `--add-demo <file.prp\|folder> [--out DIR] [--name NAME] [--date DATE] [--import] [--account NAME] [--state-dir DIR] [--allow-running] [--json]` | v1.2.0 manual add: accepts a loose `.prp` or a demo folder (`replay.prp` + `meta.json`/`manifest.json`, `<Name>.prp` + `<Name>.meta.json`, or an exported bundle; without `replay.prp` prefers `<foldername>.prp`, else a single `.prp`); strict validation rejects partial/corrupt/truncated files without copying; name override → meta → folder → filename stem → `Replay <id8>`; match id meta/manifest → header `instance_id` → filename (if a match id) → deterministic SHA-256 local id for zero-ID native files; date override → meta → manifest `generated` → file mtime; copies into `data\replays\<match-id>\` (`replay.prp`, `meta.json`, `manifest.json` if present; stale partials removed), `source: "manual"`, tagged `IMPORTED`; complete library demos auto-sync into the offline store before Play Offline / after add while stopped. Identical duplicate is not recopied (name/date override updates existing meta, `live_origin` preserved); different content for an existing match id is refused without overwriting. `--import` (alias `--allow-running`/`--server-stopped` for the import path) runs the native offline importer explicitly (requires `openwatch.exe` stopped; if library add succeeded but import failed, exit 4). Exit 0 ok (incl. identical duplicate), 2 invalid/partial/duplicate conflict/bad args, 1 I/O, 4 import failed. Prints `[add-demo] ok ...` / JSON with `--json`. |
| `--export-bundle <match> --dest DIR [--out DIR] [--on-collision keep-both\|replace\|cancel] [--replace] [--json]` | v1.4.1: preflights collisions after sanitization (existing/case-insensitive/sanitized-identical), then stages/validates and atomically commits a readable bundle `<dest>\<Sanitized Name>\<Sanitized Name>.prp` + `meta.json` for a complete library entry (readable names only in bundles; bundle meta clears `live_origin`/`manifest_path`, sets `partial: false`; sanitizes invalid filename chars/reserved names/caps 120 chars). Default policy `keep-both` adds ` (2)`, ` (3)`… and never overwrites; `cancel` writes nothing and exits 4; `replace` (explicit `--replace` alias) replaces with rollback on failure. `--json` reports `outcome` (`success`/`keep-both`/`replaced`/`cancelled`/`error`), collision details, requested/final bundle dir, prp/meta paths. Partial refused (exit 1); not found/bad args/invalid policy exit 2. |
| `--export-all-bundles --dest DIR [--out DIR] [--on-collision policy] [--json]` | v1.4.1 batch export of complete library entries; within-batch collisions are preflighted too, and per-item results report outcome/destination/error without aborting unrelated items. Same exit-code policy for invalid policy/cancel; cancelling an item writes nothing for it. |
| `--migrate-replay-meta [--out DIR] [--revert] [--json]` | v1.4.1: walks library `meta.json` files and corrects only values whose high 32 bits match the known tagged map/mode ids (e.g. `576460752303423579 → 91`), preserving originals in `legacy_map`/`legacy_mode` + `map_mode_migrated_utc` and all other fields. Idempotent (second run makes no byte change); corrupt JSON is skipped/error-counted and bytes preserved; untagged 32-bit ids untouched. `--revert` restores raw values and removes migration fields, refusing entries where map/mode was user-edited after migration. Exit 0 ok. |
| `--clear-stale-marker [--state-dir DIR] [--json]` | v1.4.1: when `state\local\admin.json` exists with no running `openwatch.exe`/launcher child, moves it aside to `admin.json.stale-<unix>` (reversible) so sync/delete are unblocked; refuses with exit 3 if a session appears active. Second run reports nothing to remove. `--json` reports removed/backup path. |
| `--check-live <match> [--root URL] [--out DIR] [--timeout MS] [--json]` | v1.2.0: probes the recorded `live_origin` manifest (or `--root URL` override) at `GET <root>r/<match>/manifest.json`, default timeout 3000 ms. HTTP 200 → status `live` + refreshed `last_seen_utc`; HTTP 404 → status `expired` (`EXPIRED` tag); updates `meta.json` for library entries. Unreachable/other error → exit 1 and last known status kept; not found/bad args → exit 2. Prints `[check-live] ok ...` / JSON with `--json` (`status`, `expired`, `http_status`, `chunks`, `wire_bytes`, `duration_s`, ...). |
| `--add-to-offline <match> [--state-dir DIR] [--account NAME] [--allow-running] [--replace] [--json]` | imports a complete library entry into the Offline Game store via the native importer (skips partial replays, exit 2; already present reports OK/already; zero-ID headers pass the match id; `--replace` replaces an existing store entry). The GUI has no store add button: the same import runs automatically before Play Offline / after add while stopped, or via Replays → Settings → **Sync Library to Offline Game Now**. Refuses when `admin.json` exists without `--allow-running` (alias `--server-stopped`). Prints `[add-to-offline] ok ...` / JSON with `--json`. |
| `--remove-from-offline <match> [--state-dir DIR] [--allow-running] [--json]` | removes all Offline Game store entries for the exact `<16hex>-<16hex>` match id from `state\local\replays\index.json` and deletes its unreferenced store `.prp` copies (index backup kept); library copy untouched. Used by library deletion when the server is stopped; CLI retained for scripting. Refuses when `admin.json` exists without `--allow-running` (exit 3); not in store/not found exit 2; I/O exit 1. Prints `[remove-from-offline] ok ...` / JSON with `--json`. |
| `--inject-overlay [--pid N] [--game PATH] [--overlay PATH]` | explicit automation: inject the bundled editor overlay (`--overlay` or config `overlay_dll`, default `overlay\ow2_overlay.dll`; relative to `<base>`, exe folder, or repo) into the running game process (`--pid N`, or the resolved game exe / `--game PATH`; refuses if not running). Live use is unsupported/risky (help warns); no risk-ack flag required. Idempotent if the module is already loaded. Logs `cli pid=... dll=... ok=...` to `<base>\logs\overlay-inject.log`; exit 0 on success, 1 on failure. |
| `--inject-full-suite [--pid N] [--game PATH] [--overlay PATH] --accept-injection-risk` | LIVE-GAME iris Full Suite injection (overlay DLL + MSVC runtime preload). **Refuses without `--accept-injection-risk`** (alias `--i-understand-risk`): prints the live-game risk warnings (experimental/unsupported, may crash/destabilize the game, false-positive anti-cheat/automated bans or server-rule violations, own account/risk) and exits **2** without injecting. With the flag prints the warning, logs `full-suite cli requested pid=... dll=... risk=accepted`, then `full-suite cli pid=... dll=... ok=... risk=accepted` (plus `risk note` output on success) to stdout and `<base>\logs\overlay-inject.log`. Exit 0 ok, 1 failure/not running/DLL missing, 2 refused/missing risk flag. |
| `--print-play-command` | JSON with `base_dir`, resolved `openwatch_exe`/`openwatch_present`/`openwatch_dir`, `log_dir`, `state_dir`, `env` (`OPENWATCH_CONFIG_DIR`, `IRIS_LIBRARY_DIR`, `IRIS_HOME`, `IRIS_HOME`), `openwatch_ports`, exact `play_command` (using the resolved game path), current `openwatch_pids` and game pids, and `import_mode: "built-in"`. No Python fields. Accepts global `--game PATH`. |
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
  reads `index.json` + finished `.prp` files from the local replay store and writes the
  library folder `<out>\<match-id>\replay.prp` + `manifest.json` + `meta.json` (defaults:
  state `<base>\state`, out `<base>\data\replays`; legacy flat outputs auto-migrate on
  first library scan). Partial/unfinished files are skipped; `--force` overwrites
  existing outputs.
- **HTTP CLI (strict since 1.1.0):** `iris.exe --harvest-match <matchid>
  [--root URL] [--out DIR]` fetches the manifest + **all** chunks headlessly over HTTP
  from `<root>` (default `replay_root`) and assembles the `.prp` + strict sidecar; any
  failed chunk/cancel aborts and removes partial/temp outputs (see Live Game below).
- **GUI:** **Replays** tab -> **Harvest Local** button and **Auto-harvest** checkbox
  (1.1.0 labels: *Harvest Local Replays* / *Auto-harvest local*); with
  `harvest_local_auto` true (default) finished local replays are harvested automatically
  when the local replay index changes (no memory scans).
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
   SHA-256, decodes raw-block zstd, validates the record stream, and stores the library
   folder `<base>\data\replays\<match-id>\replay.prp` + `manifest.json` + `meta.json`
   (`live_origin`; or `--out DIR` as library root), never overwriting user-edited
   metadata.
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
  assembles the `0xa9` header + record streams + 20-byte terminator into the library
  folder `<out>\<match-id>\replay.prp` + `manifest.json` + `meta.json` (`live_origin`;
  `<out>` is the library root). `--harvest-match` / `--fetch-match` need no game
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
  means the export is not usable. Strict mode leaves only the library demo folder's
  `replay.prp` + `manifest.json` + `meta.json` (no `raw\` wire/decoded workspace),
  unlike `--capture-once` viewer capture.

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
  transfer the file or an **Export Bundle…** out-of-band, stop the recipient's OpenWatch
  server, and import it (Replays → Library → **Add Demo…**, which auto-syncs complete
  demos into the offline store when stopped; or `--import` / `--add-to-offline` /
  **Sync Library to Offline Game Now**), then start the server and open Career →
  Replays. A native harvested `.prp` (from `--harvest-local`) has a zero header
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
- Complete capture: `<out>\<match-id>\replay.prp`; a stale
  `<out>\<match-id>\replay.partial.prp` is deleted only after the complete file is in
  place.
- Partial capture: `<out>\<match-id>\replay.partial.prp` -- never written as
  `replay.prp`; `complete=false`, `state="partial"`, `is_partial_prefix=true` (never
  clobbers a complete replay/meta).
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
  `<match-id>\replay.partial.prp`; complete files are `<match-id>\replay.prp` with a
  `manifest.json` sidecar and raw `raw\` wire/decoded chunks (legacy flat files
  auto-migrate on first library scan).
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
- **Replay Library metadata** (`meta.json` / `meta.partial.json`) is launcher-only
  (OpenWatch ignores it); display name, happened time and optional creator metadata
  (tags/notes/rating/collection) are editable, partial captures are read-only in the
  details pane, and deleted library copies cannot be undone (the dark confirm modal warns
  what will be removed). Undo/redo is session-only (metadata/rename/date/repair/inline
  commits) and refuses when an external change is detected; delete, export, staged import
  and settings/path changes are not undoable. CLI metadata edits do not enter the GUI undo
  stack. Metadata modal prefills from the primary selected replay; mixed multi-selection
  values are not labelled per-field, only fields changed from prefill apply to all
  selected. Hidden selected rows stay selected and are included in batch counts/actions
  and announced in Details. Staged recursive scan uses the Add Demo checkbox (default
  off); non-recursive parent folder shows blocked Invalid "No .prp replay found in
  folder"; review preflight is advisory and commit revalidates strictly. Practice
  Range/training sync refusal is pre-existing offline-store policy (surfaced as warning).
  Modal text fields focus with caret at end (arrow/Home/End/Ctrl+A work); inline Name/Date
  supports click caret placement. Reveal/Open Logs shell windows were not opened in
  automated tests; Copy Name/Path/Activity Copy All and native game/editor/folder pickers
  were automated. Batch export/delete/import performance on real large `.prp` files scales
  with file size/disk speed; measured 400-entry numbers use 189-byte synthetic replays as
  relative UI-overhead evidence, not real capture-size throughput. `shortcuts.h/.cpp` is a
  pure tested mapping module while the live GUI implements equivalent guards inline
  (duplicate logic noted for a later refactor). No live game/OpenWatch/capture/overlay
  integration test was performed for v1.5.0.
- **Replay Library (1.2.1/1.3.3/1.4.0/1.4.1; v1.4.2 reliability)** — live-only entries are **virtual rows from verified
  matches in the current Live Game scan**; they are not written to disk until **Harvest
  Replay** succeeds, and there is no remote disk cache (the server/game keep streams in
  memory only). `EXPIRED` reflects a 404 manifest probe at the last **Check Live**/scan
  sync; probe/network errors keep the last known status. Legacy flat files migrate on
  first library scan (idempotent, no data loss, conflicts left in place + logged to
  `migration.log`); unreadable/unplaceable files are never deleted. Complete library
  demos auto-sync into the offline store before Play Offline starts and after
  add/harvest while the server is stopped (partials skipped; existing store entries not
  in the library preserved); **Sync Library to Offline Game Now** in Replays → Settings
  runs the same sync manually and requires `openwatch.exe` stopped. **Delete Library
  Copy** removes the library folder and, when the server is stopped, the matching
  offline-store entry + unreferenced store `.prp` copy (asks to close Play Offline while
  running); **Delete Partial** keeps the complete sibling and its store entry. The UI
  no longer has Add/Remove Offline Game buttons (CLI `--add-to-offline` /
  `--remove-from-offline` remain). Add Demo duplicates: identical content is not recopied
  (explicit name/date override updates existing meta, `live_origin` preserved); different
  content for an existing match id is refused without overwriting; partial/invalid inputs
  are rejected. Share codes remain same-server only and cannot be resolved by iris;
  **Export Bundle…** bundles (`<Sanitized Name>\<Sanitized Name>.prp` + `meta.json`,
  readable names only in bundles, `live_origin` cleared) are the portable form for
  out-of-band transfer. In 1.4.0 the Replays list has no filter/sort chips and no
  helper line (all rows always shown, cards show only display name + tag pills, metadata
  is in the details pane); pills are colored `LIVE` purple (live server only),
  `IMPORTED` green (saved locally in your iris library, usable offline),
  `LIVE + IMPORTED` purple + green (both), `PARTIAL`/`EXPIRED` warning/red. The overlay's
  **REPLAYS - Demo Library** selector also scans the iris library and lists entries with
  `source = Iris` + `[Iris] <name>` labels and an optional **Iris Library** source
  filter (read-only; partials/missing meta skipped; library root from
  `IRIS_LIBRARY_DIR`, else `IRIS_HOME\data\replays`, else
  `%USERPROFILE%\Documents\Overwatch\iris\data\replays`; old
  `Documents\demos`/`ReplayArchive` scanning remains). v1.4.1 adds: Export Bundle
  collision preflight + staging/atomic commit (Keep Both default / Replace confirmation /
  Cancel; no silent overwrite), key-bound Name/Date drafts preserved across refresh with
  conflict explanation, reversible idempotent map/mode migration (`legacy_map`/
  `legacy_mode` + `--migrate-replay-meta [--revert]`, `duration unknown`/`duration_known`),
  and stale `admin.json` detection with **Clear Stale Marker…**/`--clear-stale-marker`.
  v1.4.2 adds: delete confirmation identity capture + modal import blocking + target
  verification; malformed/unreadable metadata byte preservation + warning + conditional
  **Repair Metadata…** / `--repair-replay-meta`; offline store index health validation and
  re-import (`repaired`); rename preserving exact seconds; cut clipboard-failure keep;
  shared long-name caret geometry; `C_DIM` contrast 4.71:1 minimum; DPI work-area/min
  clamp; custom-install `<exe_dir>\config.json` resolution; schema-2 `config.json` + `ui`
  prefs (window placement/state, last tab/subtab, future sort/filter). v1.5.0 implements
  the library search/filter/sort/map-mode catalog/splitter/date line/empty states,
  multi-select and batch actions, `LauncherJobQueue` with retry, staged import review,
  optional creator metadata, session-only undo/redo, activity drawer, Settings Paths &
  Tools and shortcuts; the Replays list now has toolbar search/filter chips/sort and
  optional Date line instead of the old "no filter chips/all rows only name+pills"
  layout. Demo-only QC round 2 items (#07 257-node path limit, #08 24 fps scheduler, #09
  empty capture, #16 effective FPS echo) were delivered as v1.6.0 isolated demos/gates
  (still no production changes/approval).
- **Known limitation — accessibility (#05, open item):** the launcher is a single
  custom-drawn Win32 window with no per-control UI Automation or MSAA provider; a screen
  reader cannot inspect individual painted controls (names/roles/values/checked states) or
  the modal target. Keyboard navigation and the visible focus cue work, but semantic
  accessibility is not implemented.
- **Overlay 1.4.0/1.4.1/1.4.2/1.5.0** — 1.5.0 rebuilt the bundled DLL only for the
  title/version `1.5.0` (behavior and tests unchanged: CTest 13/13; hash
  `ebd063dc…`; see `docs\OVERLAY.md`); no overlay behavior changed in this launcher
  workflow release. 1.4.0 added the FOV minimum 10° (top Camera
  FOV slider and keyframe/node FOV clamps 10..180), the **H** hotkey hiding/showing the
  bottom seeking bar while transport hotkeys keep working (console `seekbar=0|1`),
  collapsible ReShade-style Visuals groups with always-clickable header checkboxes,
  autofocus position/radius/timing/natural-refocus/exaggeration controls with an
  on-screen AF ring + dot, SSAO **Protect bright FX from AO** (`post_ssao_protect_fx`,
  default ON), per-keyframe **Influence** slider 25–200% default 125% (`"influence"` in
  path JSON, 100% legacy), Dolly completion pose release (default; Preferences **Hold
  last pose after Dolly completes** opt-in OFF; console `dolly_hold_last_pose=0|1`), and
  the five-tab **WORLD** (`WORLD / Environment`) tab (Sun, Sky / Ambient colour,
  Lighting / Exposure, Fog, Reset Sun/Reset World; async `LIGHTINGDATA` attach/apply/
  restore; no OW 1.74 weather table). v1.4.1 fixes WORLD as a single writer (bits 0..8;
  unset fields never touch fog), **Reset World** preserves Visuals fog and adds **Reset
  Fog**, the WORLD header shows a short status, overlay paths/strings are centralized
  under `IRIS_HOME`/`app_paths` (legacy looks copied, `IRIS_*` env vars), non-reserved
  hotkeys are consumed without touching reserved seeking/timeline/keyframe/capture keys,
  and an unavailable FOV/roll view hook shows a warning. v1.4.2 makes autofocus and film
  grain replay-time deterministic (canonical 60 Hz grid, seeded, no wall clock; paused/
  repeated frames freeze; 30/60/120 fps and 0.5/1/1.5/2x procedural match; jumps/restarts
  reconstruct), adds versioned `<home>\settings.json` prefs (UI/sections/capture; WORLD map
  values deliberately not persisted; validation/clamps/atomic/corrupt/future backup/legacy
  copy-only migration), separates Looks/view flags, and makes `looks.json` load/save safe
  with corrupt backups, Reload and explicit Backup & Reset recovery (QC2 #03). Capture
  pipeline files were not changed (capture prefs are settings I/O only). No live
  game/overlay session was run for v1.4.2 (or v1.5.0): verification used the permanent
  CTest suite (13/13), isolated harnesses, fake-memory WORLD tests and `ui_preview`
  screenshots; full overlay attach/apply in a live game remains not exercised. See
  `docs\OVERLAY.md`.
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
  that is a hard termination, `state\local\admin.json` may remain stale. v1.4.1+ detects a
  stale marker (no launcher child and no `openwatch.exe`) and offers Settings → **Clear
  Stale Marker…** / `--clear-stale-marker`, which moves it aside reversibly and refuses if
  a session is active. The GUI import passes `allow_running` only after verifying no
  `openwatch.exe` is running; CLI import requires explicit `--allow-running`.
- Import requires the OpenWatch server stopped, and the server must be restarted afterward
  to see the new entry.
- First-run preparation needs a readable game install and takes minutes (~1 GB of state).
- Missing bundled OpenWatch binary cannot be auto-repaired; reinstall iris.

## Verification Summary

- **Tests / builds (v1.5.0, CONFIRMED local)** — launcher offline selftest **197/197
  PASS** clean (`--selftest --fixture <ReplayArchive>` with isolated temp homes and
  injected OpenWatch probe doubles; 181 prior preserved + 16 new v1.5 checks detailed in
  the CLI table above); parallel engine CTest **13/13** (overlay title-only rebuild;
  counts unchanged: `camera_test` 242/242, `adapter_test` 42/42, `v141_engine_test` 151,
  `world_runtime_test` 109, `dof_test` 81, `settings_test` 124,
  `looks_persistence_test` 93, `ui_headless_test` 80, `logmode_ui_test`,
  `looks_roundtrip_test`, `influence_ui_test`, `dolly_completion_test`,
  `ui_preview_test`). v1.5 GUI suites 1–3 PASS, keys inline test PASS, restart inline
  test PASS, CLI smoke PASS; 400-entry synthetic library performance: startup ready
  45.5 ms, F5 72.1 ms, search 13.5 ms, filter 12.8 ms, sort 12.2 ms, Ctrl+A 5.1 ms;
  background export 400 bundles 4,479 ms (400/400 complete, UI pings avg 0.4 ms / max
  8.3 ms / 0 timeouts); cancel ~0.10 s left 14 complete + 386 cancelled; Retry Failed
  completed all 400 in 3,887 ms. 99 screenshots captured (`%TEMP%\opencode\iris_gui_v150_*.png`);
  selected screenshots plus `V150_launcher.md`, `fingerprints.json`, `summary.txt` copied
  to `outputs\evidence\v1.5.0\` by main. Two clean private temp builds byte-identical and
  `verify_release.py --dist` OK: launcher `bin\iris.exe` **2,721,792 bytes**
  SHA-256 `5226df61446fcb046dc2e982f79a856c89f43c79b9f2229dae6e5b34d3f28254`;
  overlay `overlay\ow2_overlay.dll` **11,457,024 bytes** SHA-256
  `ebd063dc2548452e6ba9ddbb0f88c1b03b4fe993b64696cb1c87637ff8913001`; payload 47 files
  65,259,917 bytes; `payload-manifest.json` 8,236 bytes (dist manifest 48 entries /
  65,268,153 bytes including nested); Portable 28,061,321 bytes SHA-256
  `c6135166a7e0b66ac4cfa6edc764f2fd544b8fd665dcb2e7fbd9ca74fc7b102f`; Setup 29,504,205
  bytes SHA-256 `446f12d695dbe488843956ac8a95fd572a1adb4d8c43e012f78b2338aeefbfb3`.
  **Private pre-final-docs snapshot only:** temp `fingerprints.json` `ef05f314…`,
  `RELEASE_NOTES.md` `7deb6448…`, `SHA256SUMS.txt` `141b29d1…`; finalized 1.5.0 What's-new
  text changes generated notes/fingerprints/checksums — authoritative values come from the
  final release build (`release\dist\fingerprints.json` / generated `RELEASE_NOTES.md`).
  v1.5.0 local builds are finalized locally; export/push/install/release are performed by
  main after docs. With a custom base, pass `--fixture` explicitly.
- **Historical v1.4.2 build (superseded):** launcher 2,137,088 bytes SHA-256
  `be0fa73b…`; overlay 11,457,024 bytes SHA-256 `ca5bc812…`; payload 47 files
  64,675,213 bytes; selftest 181/181; CTest 13/13; local builds not published; evidence
  under `outputs\evidence\v1.4.2\` — not current.
- **Historical v1.4.1 build (superseded):** launcher 1,893,376 bytes SHA-256
  `c5b72e48…`; overlay 11,385,344 bytes SHA-256 `eeb05302…`; payload 47 files
  64,359,821 bytes; selftest 135/135 clean; local builds not published; evidence under
  `outputs\evidence\v1.4.1\` — not current.
- **Tags renamed to IMPORTED + white focus outline (1.4.0, historical, see `docs\LIBRARY.md`)** —
  primary tags `LIVE` (purple = live server only), `IMPORTED` (green = saved locally in
  the iris library / usable offline), and `LIVE + IMPORTED` (split purple `LIVE` + green
  `IMPORTED` = both); `PARTIAL`/`EXPIRED` stay warning/red. No filter chips or helper
  line (unchanged from 1.3.3); list cards show display name + tag pills only; metadata
  is in the Details pane. CLI `--list-replays` `tags[]`/`primary_tag` use the new names;
  `availability` adds `imported` and keeps `offline` as a legacy alias. The sloppy white
  `C_INK` focus-ring strokes on buttons/checkboxes/sidebar tabs are removed; Tab/Enter
  keyboard navigation still works (v1.4.1 restores a subtle 2px purple focus cue instead
  of the old white outline).
- **Overlay 1.4.0 (historical rebuild; see `docs\OVERLAY.md`)** —
  Camera FOV slider minimum lowered 20 → 10 (top slider and keyframe/node FOV clamps
  10..180); **H** toggles/hides the bottom seekbar/timeline while transport hotkeys keep
  working (key hints/controls list updated); Visuals tab reworked into collapsible
  ReShade-style effect menus with always-visible/clickable header checkboxes
  (`post_enabled`, `post_ssao`, `post_ssr`, `post_dof`; Looks presets and Engine render
  options collapsible; per-value reset buttons/looks.json preserved); **LOG MODE (flat
  log-like)** in Looks / Visual Presets (session-only toggle: snapshots current post
  grade + `post_enabled`, enables Post-processing, applies exposure 0.35 EV, contrast
  0.72, saturation 0.55, temperature -0.08, tint 0.04, shadows 0.18, highlights -0.22,
  sharpen/vignette/grain/CA 0; sliders tweakable; unchecking restores exact previous
  post settings incl. `post_enabled`; loading a look/Default/Reset All/Reset Post/
  switching preset clears the flag without restoring; looks.json stores values only;
  stylized SDR grade, not true log dynamic range); autofocus controls
  & visual cue (`post_dof_show_af` default true, `post_dof_af_x/y` 0..1 default 0.5,
  `post_dof_af_radius` 0.01..0.35 default 0.06, `post_dof_af_time` 0.05..2.0 default
  0.35, `post_dof_af_natural` default true, `post_dof_af_exaggeration` 0..100 default
  30); SSAO **Protect bright FX from AO** (`post_ssao_protect_fx` default ON; perceptual
  peak smoothstep 0.65..0.92; off restores exact legacy AO); Dolly completion pose
  release (default pauses + releases external Dolly pose/FOV/roll to the normal player
  camera so the hero/weapon are visible; optional Preferences **Hold last pose after
  Dolly completes** default OFF; console `dolly_hold_last_pose=0|1`); per-keyframe
  **Influence** slider 25–200% default 125% (3-node Bezier auto handles scaled
  1/influence, 4+-node influenced cubic Hermite C1, 100% legacy untouched, path JSON
  `"influence"` default 1.25, clamp 0.25..2.0); new five-tab **WORLD** (`WORLD /
  Environment`) tab (Sun rotation/elevation + Reset Sun; Ambient/sky RGB 0..8;
  Lighting/Exposure behavioural sliders A/B 0.03..0.50/0.03..1.00, Brightness
  0.05..1.00, Exposure boost 0.02..0.50, Tone bias -0.50..0.50, Shade/tint A/B 0..1.5;
  Fog enabled/Compute fog/Local fog detail 1..4 + Reset World; async `LIGHTINGDATA`
  attach ~2.7 s, single-field apply readback + exact restore, auto-restore on overlay
  hide/replay exit; no OW 1.74 weather table). Tests: `camera_test` 242/242,
  `adapter_test` 42/42, DOF/SSAO harness 67/67. Overlay **REPLAYS - Demo Library** iris
  selector (`[Iris] <name>`, `source = Iris`, optional **Iris Library** filter,
  `IRIS_LIBRARY_DIR` roots) preserved from 1.3.3. Historical 1.4.0 overlay hashes/sizes
  were superseded; current v1.5.0 values are in "What's new in 1.5.0" above and in the
  generated `fingerprints.json` / `RELEASE_NOTES.md` (private snapshot caveat applies).
- **Replays declutter + pill colors + overlay iris selector (1.3.3, historical, see
  `docs\LIBRARY.md` and `docs\OVERLAY.md`)** — `OFFLINE` pills green (available/saved
  locally), `LIVE` pills purple (live server), `LIVE + OFFLINE` shows both purple `LIVE`
  + green `OFFLINE`; `PARTIAL`/`EXPIRED` stay warning/red; tag semantics/strings/CLI
  unchanged in 1.3.3 (1.4.0 renamed `OFFLINE` → `IMPORTED`, `LIVE + OFFLINE` →
  `LIVE + IMPORTED`). Filter/sort chips (**All · Live · Offline · Live + Offline**), helper line
  (`Local demos. OFFLINE = saved here; LIVE = on server only; LIVE + OFFLINE = both.`),
  and filter-empty-state text are removed; the list always shows all rows; list cards
  show only display name + tag pills; all metadata (Name, Date, source, duration, size,
  partial, library path, offline status, live origin; live-only duration/chunks) is in
  the Details pane. The overlay's **REPLAYS - Demo Library** selector scans the iris
  Replay Library (`<library>\<match-id>\replay.prp` + `meta.json` `name`) and lists
  entries with `source = Iris` + `[Iris] <name>` labels, with an optional **Iris
  Library** source filter; library root from `IRIS_LIBRARY_DIR` (launcher passes it to
  the Play Offline/game/overlay env), else `IRIS_HOME\data\replays`, else
  `%USERPROFILE%\Documents\Overwatch\iris\data\replays` (fallback iris);
  read-only scan, partials/missing meta skipped gracefully, old
  `Documents\demos`/`ReplayArchive` scanning remains. Historical v1.3.3 overlay
  hashes/sizes were superseded by later builds; see generated `fingerprints.json`.
- **Replays simplification + auto-sync (1.2.1, historical, see `docs\LIBRARY.md`)** — primary tags
  `LIVE` / `OFFLINE` / `LIVE + OFFLINE` plus warnings `PARTIAL` / `EXPIRED`; filters
  **All · Live · Offline · Live + Offline**; sub-tabs **Library** and **Settings**;
  complete library demos auto-sync into `state\local\replays\index.json` before Play
  Offline starts and when the server is stopped after add/harvest (partials skipped,
  existing store entries not in the library preserved); **Sync Library to Offline Game
  Now**; **Delete Library Copy** removes the store entry + unreferenced store `.prp`
  when stopped and asks to close Play Offline otherwise; **Delete Partial** keeps the
  complete sibling; **Add Demo…** and **Export Bundle…** use modern Windows
  Explorer-style Common Item Dialogs (`IFileOpenDialog` / `IFileDialog`, multi-select
  files and `FOS_PICKFOLDERS` folder picker) instead of legacy tree-only pickers; the
  Live Game tab no longer has Open Replays Folder; the Play tab notes the local
  offline vs Live Game remote-server distinction.
- **Replay Library redesign / manual Add Demo / Export Bundle (1.2.0, historical, see
  `docs\LIBRARY.md`)** — one folder per demo under `data\replays\<match-id>\`
  (`replay.prp`, `manifest.json`, `meta.json`, optional `raw\`; partials as
  `replay.partial.prp` / `meta.partial.json` / optional `manifest.partial.json` never
  clobbering complete files); legacy flat layout auto-migrates on first library scan
  (idempotent, no data loss, display name preserved; conflicts left in place + logged to
  `<export_dir>\migration.log`); meta `live_origin: {root, match_id, last_seen_utc,
  status}` (`live` / `expired`); verified live-only virtual scan entries; **Add Demo…**
  + drag/drop with meta → folder → filename stem → `Replay <id8>` name defaults and
  meta/manifest → header → filename → deterministic SHA-256 local id match-id
  resolution; strict validation rejecting partial/invalid inputs; duplicate handling
  (identical content not recopied, explicit name/date override updates existing meta
  with `live_origin` preserved; different content for an existing match id refused
  without overwriting); CLI `--add-demo ... [--import]`, `--add-to-offline`,
  `--export-bundle <match> --dest DIR`, `--check-live [--root URL] [--timeout MS]`,
  `--remove-from-offline`, and folder-aware `--list-replays --json` /
  `--set-replay-meta` / `--delete-replay`. Existing `--harvest-*`, `--import`,
  `--scan-live`, `--inject-full-suite` strict cleanup and timeouts are preserved.
  (The old 1.2.0 store badges, extra filter, and store buttons are superseded by the
  1.2.1 simplification above.)
- **Replay Manager / metadata (1.1.0)** — `--list-replays [--out DIR] [--json]`,
  `--set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--json]`, and
  `--delete-replay <match> [--out DIR]` share the same `replaymeta` module as the Replays
  tab split view (details editor, Save Details, dark Delete Replay confirmation modal,
  partial tag, `Partial capture — editing disabled.`).
- **Headless local harvest (1.0.1)** — `--harvest-local` exports finished local store
  matches into the library folder `<out>\<match-id>\replay.prp` + `manifest.json` +
  `meta.json` without a game process; GUI **Harvest Local** button and **Auto-harvest
  local replays** checkbox in Replays → Settings → Automation & Capture
  (`harvest_local_auto`, default true; 1.1.0 labels were *Harvest Local Replays* /
  *Auto-harvest local*) use the same path.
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
  **Insert** toggles the editor menu; in 1.3.3 its **REPLAYS - Demo Library** selector
  also lists iris library demos as `[Iris] <name>` (with an optional **Iris Library**
  source filter; read-only; see `docs\OVERLAY.md`).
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
  `--harvest-live` and the live harvest measurements. The risk modal/checkbox/Esc flow and
  the Replay Manager inline editing/clipboard/confirm-modal interactions are UI code paths
  not covered by automated selftest.
- Live full-suite injection into a real live/official session (experimental/unsupported;
  risky) — only the refusal/logging/refusal-without-flag behavior is deterministic.
- Interactive v1.3.3/v1.4.0/v1.4.1/v1.4.2/v1.5.0 library UI click-through against a
  real installed app (drag/drop Add Demo, Library/Settings sub-tabs, colored pills,
  details-pane metadata, delete confirmation modal, Add Demo pickers, auto-sync before
  Play Offline, Sync Library to Offline Game Now). v1.5.0 GUI automation used disposable
  temp homes and 99 screenshots covering library/search/filter/sort/splitter/date line/
  multi-select/batch export/rename/date/metadata/delete, staged import review,
  undo/redo, activity drawer, Settings Paths & Tools, shortcuts, restart prefs and
  400-entry performance; underlying operations are covered by `--selftest`/CLI checks
  and isolated fixture tests. Native shell Reveal/Open Logs windows were not opened; a
  real installed-app click-through was not run.
- Live game / live overlay session: no live `mygame.exe`/OpenWatch session was run for
  v1.5.0 (or v1.4.2). Overlay/camera changes were verified with the permanent CTest suite and
  isolated harnesses (`camera_test`, `adapter_test`, `dof_test`, `settings_test`,
  `looks_persistence_test`, `ui_headless_test`, fake-memory WORLD runtime harness) and
  `ui_preview` screenshots only; interactive in-game WORLD attach/apply/restore, fog
  toggles, hotkey policy, deterministic autofocus/grain on a real replay and the FOV/roll
  warning in a live session remain not exercised end-to-end. Real-monitor 125/150/200%
  DPI move-between-monitors was verified by helper calculations and an off-screen-restore
  GUI test, not by changing host display scaling; at 200% on a 1366x768-class display the
  compressed layout can clip lower Details lines. Accessibility (#05) has no automated or
  manual screen-reader test because no semantic provider is implemented.
- Production seeking, timeline editing, keyframe controls/UI/evaluation and the capture
  pipeline were intentionally not changed (approval-gated / deferred to their review
  gates); Dolly/keyframe live behavior is otherwise as documented in `docs\OVERLAY.md`.
