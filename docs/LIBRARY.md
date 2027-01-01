# Replay Library (v1.5.0)

iris 1.5.0 keeps the Replays tab as two sub-tabs — **Library** and **Settings** —
and the 1.4.0 primary tags **`LIVE`**, **`IMPORTED`**, and **`LIVE + IMPORTED`** (plus
warnings `PARTIAL` / `EXPIRED`). `IMPORTED` means saved locally in your iris library /
usable offline; `LIVE` means live server only; `LIVE + IMPORTED` means both. Pills are
color-coded: `IMPORTED` green, `LIVE` purple, `LIVE + IMPORTED` split purple + green,
`PARTIAL` / `EXPIRED` warning/red; CLI `--list-replays` tags/JSON use the same names.
The v1.5.0 Library has a search/filter/sort toolbar, multi-select and batch actions,
staged import review, optional creator metadata (tags/notes/rating/collection), session
undo/redo, an activity drawer, Settings **Paths & Tools** and keyboard shortcuts. The
list merges your per-demo library with verified live-only rows from the current Live Game
scan; one folder per demo remains; the overlay's **REPLAYS - Demo Library** selector lists
iris library demos with `[Iris] <name>` labels (unchanged behavior; overlay v1.5.0 is a
title/version-only rebuild). (Historical: 1.3.3 and earlier called these tags `OFFLINE` and
`LIVE + OFFLINE`.)

v1.5.0 workflow additions:

- **Search, filters, sort, map/mode details and layout:** toolbar search field (**Ctrl+F**,
  clear `×`); case-insensitive ALL-token search across display name, match id (hyphenated/
  compact), map/mode names + numeric ids (`map:91`, `mode:20`), source, collection, tags,
  notes, rating (`rating:5`/`5star`), stable key and `happened_at`. Filter chips with live
  counts computed against current search: **All**, **Live**, **Imported**, **Live+Imported**,
  **Partial**, **Expired**. Seven sort modes: Date newest/oldest, Name A-Z/Z-A, Duration,
  Size, Recently modified (Default preserves legacy order). `MapModeCatalog` loads
  `game_maplist_174.json` from repo/exe/base dirs with embedded fallback (file overrides
  fallback); displays `Temple of Anubis (91) · Mode: Assault (20)` / unknown `Map 9999` /
  missing `—`. Resizable list/Details splitter (ratio 0.20–0.75, min list 220 px / Details
  240 px); optional row **Date line** (`ui.library_metadata_line`) shows date/duration and
  `#tag` chips. Empty/no-selection/filter-empty states with **Clear Filters**. Remembered
  `ui.*` prefs: `library_search`, `library_filter`, `library_sort`, `library_split_ratio`,
  `library_metadata_line`, `last_export_dir`, `last_import_dir` (old configs default).
- **Multi-select and batch actions:** row checkbox/click, Ctrl-click toggle, Shift-click
  range over visible filtered rows, Ctrl+A select all visible, keyboard
  Up/Down/Home/End/PageUp/PageDown (+Shift range). Selection keyed by stable row key,
  survives search/filter/sort/background refresh, pruned only for removed keys. Hidden
  selected rows remain selected across searches/filters and are counted/announced ("N
  replay(s) selected (hidden by search/filter)"); batch actions act on all selected keys.
  Bulk bar: **Export…** (review count/destination/names, default **Keep Both & Export**,
  explicit **Replace Bundles** confirmation, Cancel/Esc nothing), **Rename…** (prefix/
  suffix/find/replace live preview, collision/invalid warnings, only changed applied),
  **Date…** (set local minute or exact-UTC shift `+30m`/`-2h`/`+1d`/`1d 2h`/`+1.5h`, live
  preview), **Metadata…** (tags/collection/rating/notes; only fields changed from prefill
  apply to all selected; clearing removes field), **Delete…** (captures target names/keys
  at open; missing/changed skipped/cancelled safely; permanent, not undoable), **Check
  Live**, **Clear**. Single-row Details/context actions add **Reveal**, **Copy Name**,
  **Copy Path**, **Editor**, **Metadata…**, **Export Bundle…**, **Delete**, **Clear**.
- **Background `LauncherJobQueue`:** launcher-only FIFO worker thread (capture/overlay
  `JobRunner` unchanged) with typed payload, itemized/custom jobs, footer progress
  (determinate/indeterminate), cancellation between items, per-item `JobItemOutcome`
  (`ok/skipped/cancelled/message`), captured exceptions, UI-thread completion notification.
  Routed: refresh (startup/F5/post-job, coalesced), staged-import staging/commit, single/
  batch export/delete, metadata/rename/date/repair, Play Offline sync, Check Live.
  **Retry Failed** re-enqueues only failed/cancelled non-skipped items (or whole custom
  task) and survives automatic housekeeping follow-ups (refresh/sync/stage); new
  user-initiated job clears/replaces pending retry. Active Name/Date drafts and selection
  survive background refresh even if a job asked to select another row.
- **Staged import review:** Add Demo/drag-drop stages asynchronously into **Add Demo —
  Review staged imports**. Preflight statuses: **Ready**, **In library (skip)** (identical,
  default excluded, can be included to update metadata), **Batch duplicate** (re-staged
  when earlier duplicate excluded/removed), **Conflict** (same match id different content,
  blocked), **Partial** (blocked), **Invalid** (blocked). Per-row include, selection,
  editable Name/Date (`YYYY-MM-DD[ HH:MM]`, invalid rejected), **Select All** (non-blocked),
  **Remove** (re-stages remaining), **Add Selected (N)**, Cancel/Esc unchanged.
  **Include subfolders (recursive scan)** in Add Demo modal (drag/drop uses current value,
  default off; non-recursive parent folder shows blocked Invalid "No .prp replay found in
  folder"). Preflight advisory/read-only; commit itemized job re-runs strict
  `add_demo_to_library` validation, per-item Imported/Already/Metadata updated/error,
  summary `Import complete: X ok, Y skipped, Z failed, W cancelled`, activity log, auto-sync
  only on clean completion, coalesced refresh, Retry Failed for missing/changed sources.
  Sources never modified.
- **Creator metadata:** optional `user_tags` (array trimmed/deduped case-insensitively
  preserving first casing), `notes` (multiline), `rating` (integer 0–5; 0/blank unset),
  `collection` (trimmed) in `meta.json`, absent by default and written only when set;
  existing/unknown fields preserved through edits/save/reload/CLI/migration/Export Bundles.
  Details shows tags/rating/collection and notes summary; list shows `#tag` chips. CLI
  `--set-replay-meta` adds `--tags`, `--notes`, `--rating`, `--collection`,
  `--clear-tags/--clear-notes/--clear-rating/--clear-collection`; invalid rating exits 2
  unchanged; `--list-replays --json` includes `user_tags`, `notes`, `rating`, `collection`.
- **Session undo/redo:** byte-snapshot `UndoStack` capacity 50 for batch rename/date,
  single/batch metadata, repair and inline Name/Date commits; atomic restore; all-or-nothing
  external-change conflict check aborts with message and no partial writes; delete/export/
  staged import/settings changes are not undoable. **Activity drawer:** sidebar **Activity**
  (entry count) opens newest-first entries (UTC time/severity/operation/message/detail),
  **Copy All**, **Open Logs**, **Clear**, Close/backdrop/Esc. **Settings Paths & Tools:**
  Game/Editor path fields with **Browse…**/**Verify**, **Open Replays Folder**, **Play in
  Editor**, **Sync Library to Offline Game Now**; native dialogs, cancel unchanged, paths
  persist/log activity. **Shortcuts:** Ctrl+F search, Ctrl+A select visible, F2 inline/
  batch rename, Delete request, F5 refresh, Esc close/cancel/clear, Enter commit/activate,
  Tab/Space focus, row navigation, Ctrl+Z/Y undo/redo.

v1.4.2 reliability additions (historical, retained):

- **Delete confirmation identity (#01):** the delete modal captures the target replay
  identity (stable row key, match id, display name, partial flag) at open; confirming
  re-resolves that captured key against a fresh library scan and cancels safely with a
  clear message when it disappeared or changed — it never falls back to the current
  selection/row index. All modals block drag/drop imports and background reselection.
- **Malformed metadata preservation and repair (#02):** an existing unreadable or invalid
  `meta.json` never gets defaults written over it. Its bytes stay byte-for-byte identical
  across refresh/list/migration; the Library bottom bar and Details show a warning and
  disable Name/Date editing for that row; Details shows a conditional **Repair Metadata…**
  action only for broken rows. Repair copies the original bytes to
  `meta.json.corrupt-<unix>[-n]` beside it before writing valid defaults from
  manifest/mtime. CLI adds `--repair-replay-meta MATCH [--out DIR] [--json]`;
  `--list-replays --json` adds `meta_invalid`/`meta_unreadable`/`meta_warning`.
- **Offline store index health validation (#04):** sync counts an index entry as present
  only when its store file has a valid `32hex.prp` name, exists, is non-empty, and its
  size matches the entry `bytes`. Unhealthy entries are re-imported through the native
  importer (reported as `repaired`, replacing only that entry via backup/atomic index
  write); healthy entries stay `already`; unrelated entries/files are preserved. Deleting
  a library demo also cleans up an unhealthy matching store entry/file.
- **Rename preserves exact seconds (#12):** saving a Name with an unchanged Date field
  keeps the original `happened_at` instant exactly instead of re-parsing the displayed
  minute text; edited dates still normalize.
- **Clipboard cut safety (#13):** cut erases text/selection only when clipboard transfer
  fully succeeds; a busy/unavailable clipboard keeps text and selection with a status
  message. **Long-name caret (#14):** painting and click hit-testing share one geometry
  calculation (insets, horizontal scroll, end padding). **Contrast (#15):** small
  dim/placeholder text uses `C_DIM` `#96979d`, minimum 4.71:1 WCAG contrast across
  surfaces. **High-DPI clamp (#06):** restored/startup window size and position clamp to
  the nearest monitor work area, including 125–200% scaling (minimum 860x560 logical).
- **Runtime-home resolution (#10):** `IRIS_HOME` → `IRIS_HOME` →
  `<exe_dir>\config.json` when present (portable/custom install) →
  `%USERPROFILE%\Documents\Overwatch\iris` default. The launcher `config.json`
  schema `2` adds persistent `ui` prefs (window placement/state, last tab/subtab, future
  sort/filter); unknown keys are preserved, corrupt configs are backed up with notes in
  `logs\config.log`. (v1.5.0 later implemented the Library search/filter/sort toolbar,
  multi-select/batch actions and activity drawer; see above.) Accessibility (#05) is not
  implemented and remains an open known limitation.

v1.4.1 stability additions (historical, retained):

- **Export Bundle collision safety** — preflight after filename sanitization catches
  existing/case-insensitive/sanitized-identical destinations and within-batch collisions;
  **Keep Both** is the default (` (2)`, ` (3)`…), **Replace…** requires explicit
  confirmation, and **Cancel** writes nothing. Bundles are staged, validated (copy size/
  SHA-256 + meta parse/match_id/name), then atomically committed; failures/cancels leave the
  prior bundle untouched and clean staging. CLI: `--on-collision keep-both|replace|cancel`,
  `--replace`, `--export-all-bundles`.
- **Key-bound Name/Date drafts** — the Details editor draft is tied to the replay row key,
  keeping text/selection/caret/validation errors across refreshes, sorting, imports and
  background updates. If the original replay disappears the draft is retained and a
  conflict is explained; Save rechecks key/match id/base metadata before writing to the
  original row only.
- **Map/mode metadata migration** — tagged 64-bit map/mode values are decoded safely
  (including short/incomplete headers) and library scan/list/add/export auto-corrects
  known tagged values, preserving raw values in `legacy_map`/`legacy_mode` +
  `map_mode_migrated_utc`. The correction is reversible, idempotent and skips corrupt JSON
  untouched (`--migrate-replay-meta [--revert]`).
- **Runtime paths and stale marker** — all paths resolve under the runtime base
  (`IRIS_HOME`, else `IRIS_HOME`, else `%USERPROFILE%\Documents\Overwatch\iris`);
  a stale `state\local\admin.json` is detected with a Settings warning + **Clear Stale
  Marker…** (`--clear-stale-marker`), which moves it aside reversibly and unblocks
  sync/delete without touching an active session.

Three locations still exist internally, but you only see **LIVE** / **IMPORTED** tags:

| Internal location | What it is | On disk |
| --- | --- | --- |
| **Live server** (official/remote OpenWatch server, or a live scan row) | A replay available from a live OpenWatch server's View HTTP route, discovered from the running game. A verified scan row that is not in the library is a **live-only** virtual entry tagged `LIVE` until harvested. | Nothing on disk for live-only entries. There is no remote disk cache; the game/server keep the stream in memory. |
| **iris library** | iris's own durable replay library under `data\replays` (harvested, captured, locally harvested, imported or manually added demos). A library entry with an available live origin is `LIVE + IMPORTED` (saved locally and on the live server); without one it is `IMPORTED` (saved locally, usable offline). | `data\replays\<match-id>\` |
| **Offline OpenWatch store** | OpenWatch's local offline replay store used by **Career → Replays** (Play Offline). Complete library demos are **auto-synced** into it; partials are skipped and existing store entries that are not in the library are preserved. | `state\local\replays\index.json` + `<32hex>.prp` + `incoming\` |

In-game Share codes are only resolvable on the **same server** (they have no HTTP lookup
and are not cross-server), so iris cannot resolve a Share code; use **Harvest Replay** /
a scan row or transfer a `.prp`/bundle out-of-band.

## Library folder layout

One folder per demo, keyed by the stable internal match id:

```text
<base>\data\replays\
  <match-id>\
    replay.prp              complete replay
    manifest.json           server/capture manifest sidecar (when available)
    meta.json               metadata (display name, happened time, source, live_origin, ...)
    raw\                    optional raw chunks (manifest.json, wire\<sha256>.zst, decoded\chunkNN.bin)
```

Partial captures (which never clobber a complete replay):

```text
<base>\data\replays\
  <match-id>\
    replay.prp              existing complete replay (kept)
    replay.partial.prp      partial capture (tagged PARTIAL; editing disabled)
    meta.json               complete metadata (kept)
    meta.partial.json       partial metadata
    manifest.json           sidecar (if available)
    manifest.partial.json   optional partial capture sidecar
```

- The **match id** is the stable internal key (`<16hex>-<16hex>` for standard replays, or
  a deterministic local id for zero-ID native files; see Add Demo). Display names are
  stored in `meta.json` and never used as folder names.
- Complete and partial files coexist in one folder; a partial capture/re-harvest never
  clobbers the complete `replay.prp`, `manifest.json`, `meta.json`, or `raw\` chunks.
- `raw\` is the capture workspace (manifest + `wire\` zst + `decoded\` chunks); strict
  live/local harvests leave no `raw\` workspace behind.

### Legacy flat layout migration

Before 1.2.0 exports were flat files in `data\replays`:
`<match>.prp` / `<match>.partial.prp`, `<match>.manifest.json` /
`<match>.partial.manifest.json`, `<match>.meta.json` / `<match>.partial.meta.json`, and
raw `<match>\` folders. On first library scan (GUI Replays tab, `--list-replays`, or any
library CLI command → `migrate_replay_library`) these are auto-migrated into the
per-demo folder layout (unchanged in 1.2.1):

- flat complete files move into `<match-id>\replay.prp`, `manifest.json`, `meta.json`,
  and raw chunks into `<match-id>\raw\`; partial files become `replay.partial.prp` /
  `meta.partial.json` / `manifest.partial.json`;
- the display name and other metadata in `meta.json` are preserved;
- migration is idempotent (re-running a scan is a no-op) and never deletes data it
  cannot place — conflicting destinations are never overwritten and are left in place,
  with the problem recorded; moved entries are logged to `<export_dir>\migration.log`.
- **1.4.1 map/mode correction:** library scan/list/add/export (`migrate_replay_library`)
  also runs the map/mode migration on `meta.json`. Only values whose high 32 bits match the
  known tagged map/mode ids are corrected (for example `576460752303423579 → 91`); untagged
  32-bit ids are untouched. The raw original is preserved in `legacy_map`/`legacy_mode`
  together with `map_mode_migrated_utc`; all user/unknown fields stay intact. A second run
  is a no-op (no duplicate fields, no byte change); corrupt JSON is skipped/error-counted
  with its bytes preserved. CLI `--migrate-replay-meta [--out DIR] [--revert] [--json]`
  runs it explicitly or reverts to the raw values (revert refuses entries whose map/mode
  was user-edited after migration). A later library scan re-migrates after an explicit
  revert by design.

## Availability tags (colors)

Each list card shows tag pills beside the display name: the primary tag (`LIVE`,
`IMPORTED`, or `LIVE + IMPORTED`) plus warning pills (`PARTIAL`, `EXPIRED`). Colors:
`IMPORTED` is **green** (saved locally in your iris library / usable offline), `LIVE` is
**purple** (live server), `LIVE + IMPORTED` shows both a purple `LIVE` and a green
`IMPORTED` pill, and `PARTIAL` / `EXPIRED` stay warning/red. The old secondary store
badges, the extra store filter, the tag filter/sort chips, and the helper line are gone.

| Tag | Color | Meaning |
| --- | --- | --- |
| `LIVE` | Purple | Live server only: live origin with last known status `live` and no library file — a verified live-only virtual scan row (library entries with a live origin also have a library file, so they show `LIVE + IMPORTED`). |
| `IMPORTED` | Green | Saved locally in the iris library (`data\replays\<match-id>\`) and usable offline, without an available live origin — includes expired live-origin entries and partials. |
| `LIVE + IMPORTED` | Purple `LIVE` + green `IMPORTED` | Both: saved in the iris library with a live origin whose last known status is `live` (harvested from live HTTP and still available). |
| `PARTIAL` | Warning/red | Warning: partial capture (`replay.partial.prp` / `meta.partial.json`); editing disabled, complete sibling kept. |
| `EXPIRED` | Warning/red | Warning: live origin returned HTTP 404 on **Check Live** / scan sync (`status: "expired"`); shown alongside `IMPORTED`. |

Note on `LIVE` vs `IMPORTED`: the primary tag is `LIVE + IMPORTED` when a library entry
has an available live origin, `IMPORTED` when it is a library entry without one (including
expired/partial), and `LIVE` for a verified live-only virtual row from the current Live
Game scan (nothing on disk until **Harvest Replay** succeeds). A live-origin entry whose
probe failed keeps its last known status; only HTTP 200 (`live`) / 404 (`expired`) update
it. The scan also syncs verified/expired live origins into matching library `meta.json`
files (name/date/unknown fields preserved).

The Replays tab list merges library entries with **verified live-only rows from the
current Live Game scan**. v1.5.0 adds toolbar search, filter chips with live counts,
seven sort modes and empty states (Clear Filters; hidden-selection notice when the
primary row is filtered out); legacy 1.3.3–1.4.2 had no filter/sort chips.

## Replays tab: Library and Settings

The **Replays** tab has two sub-tabs:

### Library sub-tab

- Title/Replays + **Library** / **Settings** sub-tabs; toolbar row A with search field
  (**Ctrl+F**, clear `×`), Undo/Redo, Sort dropdown (Default, Date newest/oldest, Name
  A-Z/Z-A, Duration, Size, Recently modified), **Add Demo…**; filter chips with live
  counts (All/Live/Imported/Live+Imported/Partial/Expired); bulk bar when rows selected
  (Export/Rename/Date/Metadata/Delete/Check Live/Clear + count/hidden notice); resizable
  splitter and optional **Date line** toggle.
- Search matches names/ids/maps/modes/tags/notes/ratings/collections/source/date
  (case-insensitive AND of tokens; `map:91`, `mode:20`, `rating:5`/`5star` work). Empty
  search/filter shows "No replays match your search or filter" + **Clear Filters**;
  Details shows "N replay(s) selected (hidden by search/filter)" when primary is filtered.
- The list (left) and details pane (right). List cards show display name + tag pills;
  optional Date line shows date/duration and `#tag` chips. Sort applies to visible rows
  (Default = legacy `happened_at` descending, fallback mtime, then name). Splitter clamps
  ratio 0.20–0.75 with min list 220 px / Details 240 px; persisted with search/filter/sort/
  Date line/last dirs in `config.json` `ui.*`.
- Multi-select: Ctrl-click toggle, Shift-click range, Ctrl+A visible, keyboard
  Up/Down/Home/End/PageUp/PageDown (+Shift range), row checkbox/click; selection keyed by
  stable row key and survives search/filter/sort/refresh; hidden selected rows remain
  selected and are included/announced. Batch actions show previews (Rename/Date/Metadata/
  Export) or explicit confirmations (Delete/Replace); delete is permanent/non-undoable.
- Background jobs (refresh/staged import/export/delete/metadata/rename/date/repair/sync/
  Check Live) show footer progress, support safe cancel between items, per-item outcomes
  and **Retry Failed** (survives automatic refresh/sync/stage; only failed/cancelled
  non-skipped items retried).

**Details pane** (for the selected entry): all metadata lives here — **Name**, **Date**
(local time, stored as `happened_at` UTC), source, duration, size, partial flag, library
path, offline status and live origin (live-only rows show their duration/chunks in the
details pane too). The Name and Date fields keep the unchanged inline editor:
Enter/Tab/click-elsewhere/**Save Details** commits, Esc reverts, validation rejects empty
names/invalid dates; partials read-only; live-only rows show their name with
`(live-only)` and cannot be edited. Compact info lines (Library file/size, Offline sync
state such as `Offline: synced to Play Offline` / `will sync on next Play Offline` /
`partial capture (not synced)`, source/duration), live-origin lines when present, and:

- **Save Details** — commits Name/Date edits. The inline draft is bound to the replay row
  key (`<match>\replay.prp`): refresh/sorting/background imports keep the edited row
  selected and preserve text, caret, selection and validation errors; if the original
  disappears the draft is retained under its original key with a conflict message rather
  than being rebound to another row; commit rechecks key, match id and base metadata.
  Rename-only saves preserve the exact original `happened_at` seconds (timezone/seconds
  intact); edited dates normalize. Esc/revert erases the draft and reloads the original
  state. Loose native-reel entries without a known duration show `duration unknown`
  (JSON `duration_known: false`).
- **Repair Metadata…** — shown instead of **Save Details** only when the selected row's
  `meta.json`/`meta.partial.json` is malformed or unreadable. Name/Date editing is
  disabled and Library/Details show an orange warning until repaired. Repair copies the
  original bytes to `meta.json.corrupt-<unix>[-n]` in the demo folder, then atomically
  writes valid defaults from the manifest/file mtime and reports the outcome; backups
  stay beside the meta file and are skipped by library migration/refresh. Healthy/missing
  metadata never shows the repair action.
- **Creator metadata / actions (v1.5.0)** — Details shows optional `Tags: … · Rating: N/5
  · Collection: …` and a `Notes: …` line (newlines preserved in file/modal, shown as
  spaces in summary); list shows `#tag` chips. **Metadata…** opens the editor modal
  (prefill from primary selected; only fields changed from prefill apply to all selected;
  clearing removes the field). **Reveal**, **Copy Name**, **Copy Path**, **Editor**,
  **Metadata…**, **Export Bundle…**, **Delete**, **Clear** are in Details and the
  right-click context menu. **Undo/Redo** (toolbar/Ctrl+Z/Ctrl+Y) restores metadata,
  batch rename/date, repair and inline Name/Date commits from session byte snapshots
  (capacity 50) with external-change conflict refusal; delete/export/staged import/settings
  are not undoable. Background refresh keeps an active edit draft's row selected and its
  text/caret intact even when a job requested another selection.
- **Delete Library Copy** — confirmation modal bound to the identity captured at open
  (row key, match id, name, partial flag); imports/drops are blocked while the modal is
  open, and if the target disappeared or changed before confirmation the delete cancels
  safely (nothing is deleted, with an explanation). Removes the library folder **and** the
  matching offline-store entry + unreferenced store `.prp` copy **when Play Offline /
  `openwatch.exe` is stopped**. If Play Offline/the server is running, the delete is
  refused and asks you to close Play Offline first (the offline store cannot be edited
  safely under a running server).
- **Delete Partial** — for partial captures: removes only `replay.partial.prp` +
  `meta.partial.json` (+ `manifest.partial.json`) and keeps the complete sibling (and
  its offline-store copy).
- **Export Bundle…** — enabled for complete library entries (disabled/refused for
  live-only rows and partials); asks for a destination folder via the modern Windows
  Explorer-style Common Item Dialog (`IFileOpenDialog`, folder picker) and writes a
  readable, shareable bundle `<dest>\<Sanitized Name>\<Sanitized Name>.prp` +
  `meta.json` (readable names are used only in bundles; the library stays keyed by match
  id). The bundle `meta.json` keeps name/date/source/duration/map/mode but clears
  `live_origin`/`manifest_path` and sets `partial: false`, `updated_utc` refreshed.
  Sanitization replaces `<>:"/\|?*`/control chars with `_`, strips trailing dots/spaces,
  appends `_` to reserved device names (`CON`, `NUL`, `COM1`, ...), caps at 120 chars,
  and falls back to `Replay`.
  **Collision handling (v1.4.1):** preflight runs after sanitization and detects an
  existing destination folder/file, case-insensitive matches, sanitized-identical names
  and within-batch collisions. The collision modal defaults/focuses **Keep Both** (unique
  suffix ` (2)`, ` (3)`… with a 120-char base cap); **Replace…** opens a danger-styled
  confirmation defaulting to Cancel; **Cancel**/Esc leaves the existing bundle untouched.
  The `.prp` + `meta.json` are staged in `<dest>\.iris-export-stage-*`, copy size/SHA-256
  and meta parse/match_id/name are validated, then the staged directory is atomically
  renamed into place. Replace moves the old bundle to `.iris-export-old-*`, renames the
  staged bundle in, rolls back on failure, then deletes the backup. Any failure/cancel
  cleans staging and leaves the prior bundle untouched; the status line reports outcome
  and final destination. Default behaviour never overwrites an existing bundle.
- **Check Live** / **Harvest Replay** — shown for entries with a live origin or live-only
  rows (see below).

Live-origin details: **Check Live** probes `GET <root>r/<match>/manifest.json` — HTTP 200
sets `live_origin.status = live` and refreshes `last_seen_utc`; HTTP 404 sets
`status = expired` and tags the row `EXPIRED` (library meta is updated; live-only rows
update in place); other errors show the error and keep the last known status. **Harvest
Replay** runs the strict all-or-nothing HTTP harvest into the library (creating/updating
the folder, `manifest.json`, `meta.json` with `live_origin`, and strict cleanup on
failure/cancel); for a library entry it uses the recorded `live_origin.root`.

### Settings sub-tab

- **Automation & Capture:** **Auto-harvest local replays** (`harvest_local_auto`,
  default `true`), **Auto-monitor live capture** (`auto_monitor`, default `false`),
  **Capture Replay**, **Harvest Local**.
- **Paths & Tools (v1.5.0):** Game path field + **Browse Game…**/**Verify**
  (`Verify Game: OK — … (mygame.exe)`), Editor path + **Browse Editor…**/**Verify**
  (`not configured` warning or OK), **Open Replays Folder** (opens library root), **Play
  in Editor** (`editor_exe "<replay.prp>"`; selected complete library replay; disabled
  when editor empty/missing or task busy), **Sync Library to Offline Game Now** (manually
  re-runs library → offline store sync; disabled/refused while Play Offline/`openwatch.exe`
  is running). Native open-file dialogs; cancel leaves config unchanged; chosen paths
  persist in `config.json` and log activity; export/import destinations persist via
  `last_export_dir`/`last_import_dir`.
- **Activity drawer:** sidebar **Activity** button (ring entry count, hidden at 0) opens a
  right-side drawer: newest-first time/severity/operation/message/detail entries for
  jobs, undo/redo and config/path updates; **Copy All**, **Open Logs**, **Clear**, Close/
  backdrop/Esc; clicks consume actions and do not fall through.
- a **sync note** (`Library demos sync automatically into Play Offline → Career →
  Replays.`) plus sync state lines, and a **Status & Log** card showing harvest/capture/
  sync results, overlay log tail, and `logs\library-offline-sync.log` /
  `logs\overlay-inject.log`.
- **Stale marker recovery (v1.4.1):** when `state\local\admin.json` exists but no launcher
  child and no `openwatch.exe` is running, Settings shows a warning and **Clear Stale
  Marker…**; clearing moves the file to `admin.json.stale-<unix>` (reversible), auto-retries
  sync, and unblocks delete. An active session is refused, never interrupted.

## Offline store auto-sync, delete semantics

You no longer need to add or remove Offline Game copies by hand — there are no store
add/remove buttons in the UI; sync and delete handle the offline store automatically.

| Action | Effect on Library | Effect on Offline OpenWatch store | Requires Play Offline / `openwatch.exe` stopped |
| --- | --- | --- | --- |
| **Auto-sync** (before Play Offline starts, and when the server is stopped after Add Demo / harvest) | Read-only | Complete library demos are imported via the native importer into `state\local\replays\<32hex>.prp` + `index.json` (backup kept); partials are skipped; existing store entries not in the library are preserved; already-present entries are a no-op only when the store file passes health validation (valid `32hex.prp` name, exists, non-empty, size matches entry `bytes`); unhealthy entries are re-imported and counted `repaired` | Runs automatically when stopped |
| **Sync Library to Offline Game Now** (Settings) | Read-only | Same sync, run on demand; refused while Play Offline / `openwatch.exe` is running | Yes — close Play Offline first |
| **Delete Library Copy** / `--delete-replay` | Removes `data\replays\<match-id>\` | Removes the store entry for that match + its unreferenced store `.prp` copy when the server is stopped; if the server is running, refuses and asks to close Play Offline first | Yes for the store part |
| **Delete Partial** | Removes only the partial files; complete sibling kept | Complete sibling and its store entry untouched | No |
| **Export Bundle…** / `--export-bundle` | Read-only (no change) | No change | No |

- Sync imports through the native importer (`run_import_native`): the library copy is
  kept, the store copy is placed in `state\local\replays\`, and `index.json` is updated
  atomically with a backup. Partial captures are never imported. Since v1.4.2, sync
  validates every matching store index entry's file (valid `32hex.prp` name, exists,
  non-empty, size matches `bytes`); an unhealthy entry is treated as absent and
  re-imported with `replace=true` for that match (`added`/`repaired` counters, logged
  `repaired=`/`repaired_ids=`), while healthy and unrelated entries/files are preserved.
  Library deletion cleans up either a healthy or raw unhealthy matching store entry.
- Restart/start Play Offline (OpenWatch) to see store changes in **Career → Replays**;
  Play Offline runs the sync just before starting the server so library demos are
  normally already present.
- CLI `--add-to-offline <match> [--state-dir DIR] [--account NAME] [--allow-running]
  [--replace] [--json]` and `--remove-from-offline <match> [--state-dir DIR]
  [--allow-running] [--json]` remain available for scripting/maintenance (they are what
  the automatic sync/delete use). They skip partial replays (exit 2), accept
  `--allow-running` (alias `--server-stopped`; only for a known-stale
  `state\local\admin.json`), and native importer exit codes apply (2 validation/index, 3
  `admin.json`, 1 I/O). `--remove-from-offline` requires the exact
  `<16hex>-<16hex>` match id and exits 2 if the match is not in the store.
- Live-only virtual rows have no Library or IMPORTED actions until harvested; use
  **Harvest Replay** or **Check Live**.

## Meta (`meta.json`)

`meta.json` keeps the 1.1.0 metadata fields (`version`, `match_id`, `name`,
`happened_at` UTC, `source`, `duration_s`, optional `map`/`mode`, `updated_utc`) and adds
`live_origin` for replays sourced from live HTTP (unchanged in 1.2.1/1.3.3/1.4.0). v1.4.1
adds optional `legacy_map` / `legacy_mode` + `map_mode_migrated_utc` only on records
corrected by the map/mode migration (raw originals kept for `--revert`), and a
`duration_known` JSON field in `--list-replays --json` (plain text shows
`duration unknown` when the duration is not known). v1.5.0 adds optional creator metadata
fields, absent by default and only written when set: `user_tags` (string array trimmed/
deduped case-insensitively preserving first casing), `notes` (multiline string), `rating`
(integer 0–5; 0/blank means unset/removed), `collection` (trimmed string). They round-trip
through `meta.json`, Details/Metadata modal, batch Metadata, CLI/JSON, migration and
Export Bundles; unknown fields are preserved; legacy clean metadata stays clean:

```json
"live_origin": {
  "root": "http://<server>:13728/",
  "match_id": "<16hex>-<16hex>",
  "last_seen_utc": "2026-12-31T21:13:00Z",
  "status": "live"
}
```

- `live_origin.root` is the normalized replay root URL the replay came from (trailing
  `/`); `match_id` is the live match id; `last_seen_utc` is when the live origin was last
  verified/harvested (UTC ISO-8601); `status` is `live` (HTTP 200 / verified / harvested)
  or `expired` (HTTP 404). Probe/network errors leave the recorded status unchanged and
  return an error; legacy status aliases (`reachable`, `verified`, `ok` = live; `404`,
  `not_found`, `gone` = expired) are recognized when reading. Partial captures also carry
  `live_origin` in `meta.partial.json` when sourced from live HTTP.
- Unknown fields in an existing `meta.json` are preserved on save.
- Defaults, lazy creation, date normalization, sorting, and the never-clobber rule for
  re-harvest/capture are unchanged from 1.1.0 (`Replay <id8>`, happened time from the
  local-store sidecar/mtime, `source` = `local-store` | `http` | `capture` |
  `imported` | `manual` | `unknown`; Add Demo writes `manual`).
- **Broken metadata (v1.4.2):** an existing invalid/non-object or unreadable `meta.json`
  is flagged (`meta_invalid`/`meta_unreadable`, `meta_error`) and never receives defaults;
  load/save/migration/live-origin updates/export refuse it while preserving bytes. Only a
  confirmed missing file auto-creates defaults. Explicit repair (`--repair-replay-meta` or
  Details **Repair Metadata…**) copies original bytes to `<meta>.corrupt-<unix>[-n]`,
  then writes valid defaults from the manifest/file mtime; backups stay beside the meta
  file (migration skips `*.corrupt-*`). `--list-replays --json` reports `meta_exists`,
  `meta_invalid`, `meta_unreadable`, and `meta_warning` (plain text adds
  `meta_warning="..."`).
- `meta.partial.json` is separate from `meta.json`; deleting a partial never removes the
  complete metadata.

## Add Demo — staged import review (v1.5.0)

**Add Demo…** (Library sub-tab) — or dragging `.prp` files/folders onto the window —
opens the **Add Demo to Library** modal (**Add .prp Files…**, **Add Demo Folder…**,
**Cancel**; note `Library demos sync automatically into Play Offline when the server is
stopped.`) with modern Windows Explorer-style Common Item Dialogs (`IFileOpenDialog` /
`IFileDialog`): multi-select `.prp` files (`Choose replay .prp files`), folder picker
(`FOS_PICKFOLDERS`, `Choose demo folder`), and **Include subfolders (recursive scan)**
checkbox (default off; drag/drop uses its current in-memory value). Because complete
library demos auto-sync into the offline store, there is no separate add-to-offline-store
checkbox. CLI `--add-demo` takes a single path (and `--import` runs the native offline
importer explicitly).

Staging runs asynchronously and opens **Add Demo — Review staged imports** instead of
importing immediately:

- **Preflight statuses (advisory, read-only over sources):** each row shows source detail,
  date (local), short match id, map/duration and status **Ready**; **In library (skip)**
  (identical content; default excluded, can be included to update metadata); **Batch
  duplicate** (later duplicate of an earlier row; excluding/removing the first re-stages
  it Ready); **Conflict** (same match id, different content; blocked); **Partial**
  (blocked); **Invalid** (blocked; non-recursive parent folder without an immediate `.prp`
  shows blocked Invalid "No .prp replay found in folder"). Recursive scan count is
  appended to the modal subtitle when enabled.
- **Review controls:** per-row include checkbox, row selection, editable Name/Date
  (`YYYY-MM-DD` or `YYYY-MM-DD HH:MM`; blank/unchanged keeps source timestamp; invalid
  date rejected with modal error), **Select All** (all non-blocked), **Remove** (removes
  row and re-stages remaining duplicates/conflicts), **Add Selected (N)** (disabled when 0),
  Cancel/Esc logs cancellation and leaves library unchanged.
- **Commit:** itemized launcher job; authoritative strict `add_demo_to_library` validation
  runs again; per item Imported / Already in library / Metadata updated / error; completion
  `Import complete: X ok, Y skipped, Z failed, W cancelled`, activity logging, auto-sync
  only after clean completion, coalesced refresh, **Retry Failed** for missing/changed
  sources. Source files are never modified; name/date overrides apply only to the copied
  library replay.

- **Accepted inputs:** a loose `.prp` file, or a demo folder containing `replay.prp` (+
  `meta.json`/`manifest.json`), or `<Name>.prp` + `<Name>.meta.json` (+
  `<Name>.manifest.json`). An exported bundle (`<Name>\<Name>.prp` + `meta.json`) works
  as a demo folder. In a folder without `replay.prp`, iris prefers `<foldername>.prp`,
  else a single `.prp`; several unrelated `.prp` files require passing the file directly.
- **Default display name order:** explicit `--name` override → `meta.json` name → folder
  name → `.prp` filename stem (ignored when it is literally `replay`) → `Replay <id8>`.
- **Match id resolution order:** `meta.json` `match_id` → manifest/sidecar match id
  (including an embedded manifest in `meta.json`) → `.prp` header `instance_id` →
  filename stem if it is a match id → deterministic local id for zero-ID native files
  (SHA-256 of the `.prp` content, first 16 bytes formatted as `<16hex>-<16hex>`).
- **Date resolution order:** explicit `--date` override (local `YYYY-MM-DD` /
  `YYYY-MM-DD HH:MM`, stored UTC) → `meta.json` `happened_at`/`date` → manifest
  `generated`/`start`/`end` → file mtime.
- **Validation:** strict `.prp` header + body validation (native reel or terminated
  record stream); partial inputs (`*.partial.prp`, `replay.partial.prp` folders, partial
  metadata) and invalid/truncated/corrupt files are rejected and nothing is copied. The
  source files are never modified.
- The demo is copied into `data\replays\<match-id>\` (`replay.prp`, `meta.json`,
  `manifest.json` if present; stale partial files in that folder are removed) with
  `source: "manual"`, and is tagged `IMPORTED` (saved locally in your iris library,
  usable offline). Complete library demos then auto-sync into the offline store (or
  use **Sync Library to Offline Game Now**). Duration comes from meta/manifest/records,
  map/mode from meta or the header.
- Duplicates: if the match id already exists in the library, identical content (same
  SHA-256) is not copied again — explicit name/date overrides are applied to the existing
  `meta.json` (`live_origin` and unknown fields preserved; `updated_utc` refreshed);
  different content for the same match id is refused (exit 2) without overwriting the
  existing library demo.

## CLI (v1.5.0)

Existing flags keep working and are folder-aware. v1.4.1 added export collision policies
and batch export, reversible map/mode migration, stale-marker recovery and
`duration_known`; v1.4.2 added explicit malformed-metadata repair, metadata warning
fields, rename-only exact-second preservation, and health-validated offline presence;
v1.5.0 adds optional creator metadata flags/fields and includes them in Export Bundles
(bundle meta carries creator metadata + unknown fields):

```powershell
iris.exe --list-replays [--out DIR] [--state-dir DIR] [--json]
iris.exe --set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--tags a,b] [--notes TEXT] [--rating 0..5] [--collection NAME] [--clear-tags|--clear-notes|--clear-rating|--clear-collection] [--json]
iris.exe --repair-replay-meta <match> [--out DIR] [--json]
iris.exe --delete-replay <match> [--out DIR] [--state-dir DIR] [--allow-running]
iris.exe --add-demo <file.prp|folder> [--out DIR] [--name NAME] [--date DATE] [--import] [--account NAME] [--state-dir DIR] [--allow-running] [--json]
iris.exe --export-bundle <match> --dest DIR [--out DIR] [--on-collision keep-both|replace|cancel] [--replace] [--json]
iris.exe --export-all-bundles --dest DIR [--out DIR] [--on-collision POLICY] [--json]
iris.exe --migrate-replay-meta [--out DIR] [--revert] [--json]
iris.exe --clear-stale-marker [--state-dir DIR] [--json]
iris.exe --check-live <match> [--root URL] [--out DIR] [--timeout MS] [--json]
iris.exe --add-to-offline <match> [--state-dir DIR] [--account NAME] [--allow-running] [--replace] [--json]
iris.exe --remove-from-offline <match> [--state-dir DIR] [--allow-running] [--json]
```

- `--list-replays --json` fields: `out_dir`, `count`, `replays[]` with 1.1.0 metadata
  (`match_id`, `name`, `happened_at`, `happened_local`, `source`, `duration_s`, optional
  `map`/`mode`, `updated_utc`, `size`, `partial`) plus `duration_known`, `meta_exists`,
  `meta_invalid`, `meta_unreadable`, `meta_warning`, `user_tags`, `notes`, `rating`,
  `collection`, `file`, `prp_path`, `library_dir`,
  `manifest_path`, `meta`, `offline_ready` (boolean: present with a healthy store file
  in the offline store; not a tag/badge), `tags[]` (primary `LIVE`/`IMPORTED`/
  `LIVE + IMPORTED` + `PARTIAL`/`EXPIRED` only), `primary_tag`, `availability {live,
  imported, offline (legacy alias of imported), partial, expired, offline_ready,
  offline_present, live_only}`, `live_origin` (object or `null`). Text output
  `tags=[...]` uses the same names and adds `meta_warning="..."` for broken metadata.
  `--state-dir` overrides `<base>\state` for the offline-store presence check (v1.4.2
  validates store file name/existence/non-empty/size); legacy flat exports are migrated
  on first scan and missing `meta.json` files are created lazily (confirmed missing only;
  malformed/unreadable files are preserved and reported).
- `--set-replay-meta` / `--delete-replay` resolve a match id, demo folder/relative path,
  complete or partial file into the per-demo folder (delete is library-folder aware;
  deleting a partial keeps the complete sibling; deleting a complete library entry also
  removes its offline-store entry + unreferenced store `.prp` copy when the server is
  stopped; `--delete-replay` gains `[--state-dir DIR] [--allow-running]` and exits 3 if
  refused because a server appears to be running). Rename-only `--set-replay-meta`
  preserves the exact original `happened_at` seconds; malformed/unreadable metadata is
  refused without modifying bytes. v1.5.0 `--set-replay-meta` accepts `--tags a,b`
  (trimmed/deduped case-insensitively preserving first casing), `--notes TEXT` (multiline),
  `--rating 0..5` (integer; 0/blank unsets; invalid exits 2 without writing),
  `--collection NAME`, and `--clear-tags/--clear-notes/--clear-rating/--clear-collection`;
  partial updates preserve other fields and unknown JSON; CLI edits do not enter the GUI
  session undo stack.
- `--repair-replay-meta <match> [--out DIR] [--json]` (v1.4.2) explicitly repairs a
  malformed/unreadable metadata record: backs up the original bytes to
  `<meta>.corrupt-<unix>[-n]` beside it, writes valid defaults from manifest/file mtime,
  clears the broken flags, and reports the backup path; refuses if backup fails.
- `--add-demo` performs the same strict validation/name/match-id/default-date/copy as the
  **Add Demo…** button; `--import` additionally runs the native offline importer (exit 4
  if the library add succeeded but the import failed); `--allow-running` is accepted for
  the import path. Exit 0 ok (including identical duplicate), 2 invalid/partial/duplicate
  conflict/not found/bad args, 1 I/O.
- `--export-bundle <match> --dest DIR [--json]` writes
  `<dest>\<Sanitized Name>\<Sanitized Name>.prp` + `meta.json`; refuses partials (exit 1);
  not found = exit 2. v1.4.1 adds `[--on-collision keep-both|replace|cancel]` and
  `--replace` (alias for replace policy): default `keep-both` adds a unique suffix and
  never overwrites; `cancel` writes nothing and exits 4; invalid policy exits 2; `--json`
  reports `outcome`, collision reason/target, requested/final bundle dir and prp/meta
  paths. `--export-all-bundles --dest DIR` exports all complete entries with per-item
  results (within-batch collisions included).
- `--migrate-replay-meta [--out DIR] [--revert] [--json]` corrects known tagged map/mode
  values on copies (preserving `legacy_map`/`legacy_mode` + `map_mode_migrated_utc`),
  is idempotent, skips corrupt JSON with bytes preserved, and with `--revert` restores raw
  values (refusing entries edited after migration).
- `--clear-stale-marker [--state-dir DIR] [--json]` moves a stale
  `state\local\admin.json` aside to `admin.json.stale-<unix>` when no session is active
  (refuses exit 3 if active), unblocking sync/delete.
- `--check-live <match> [--root URL] [--out DIR] [--timeout MS] [--json]` probes the
  recorded (or `--root` override) manifest, default 3000 ms timeout; HTTP 200 → status
  `live`, HTTP 404 → status `expired` and `meta.json` updated; unreachable/error → exit 1
  and last known status preserved; not found/bad args → exit 2.
- `--add-to-offline` / `--remove-from-offline` operate on the offline store as described
  above (the automatic sync/delete uses the same operations); both accept `--json` and
  output `ok`, `error`, and detail fields; exit codes 0 ok, 2 validation/not found/partial,
  3 `admin.json` present, 1 I/O.
- Existing `--harvest-local`, `--harvest-match`, `--harvest-live`, `--scan-live`,
  `--import`, `--inject-full-suite ... --accept-injection-risk`, strict all-or-nothing
  cleanup, and adaptive live-harvest timeouts are preserved and write into the
  per-demo folder layout.

`iris.exe --help` is authoritative for the exact option list. The offline selftest
runs **197 checks** on the v1.5.0 launcher and passed **197/197** clean in isolated temp
homes (181 prior preserved + 16 new v1.5 checks: map/mode catalog, tag/meta patch, batch
rename/date, view search/filter counts, multi-select/splitter, staged preflight/duplicate
restage/name-date/commit/source untouched, jobs itemized/retry/cancel/exception/retry
survives follow-ups, undo/redo bytes/conflict/capacity, prefs persistence/defaults/ratio,
shortcut guards, metadata roundtrip/export bundle/legacy clean meta; plus 1.2.0–1.4.2
library/export/migration/QC2 checks). The sync/delete checks use the injected OpenWatch
probe double rather than depending on a host `openwatch.exe`; still run with an isolated
temp home/fixture and Play Offline/OpenWatch stopped. Historical: v1.4.2 had 181 checks
(181/181 clean); v1.4.1 had 135 checks; v1.4.0 had 104 checks.

## In-game overlay Replay selector (`REPLAYS - Demo Library`)

The in-game overlay's **REPLAYS - Demo Library** selector is no longer strictly separate
from the iris Replay Library. It scans the same per-demo library
(`<library>\<match-id>\replay.prp` + `meta.json` top-level `"name"`) and lists entries
with `source = Iris` and a friendly iris display label (for example `[Iris] <name>`),
with an optional **Iris Library** source filter.

- **Library root resolution:** `IRIS_LIBRARY_DIR` (the launcher passes it into the
  Play Offline/game/overlay environment), else `IRIS_HOME\data\replays`, else
  `%USERPROFILE%\Documents\Overwatch\iris\data\replays` (fallback iris layout).
- **Read-only scan:** partials and entries with missing `meta.json` are skipped
  gracefully; nothing is modified.
- The old `Documents\demos` / `ReplayArchive` scanning remains, so existing demo
  sources still appear alongside `[Iris]` entries. See `docs\OVERLAY.md`.

## Config and data paths

- Runtime base `<base>`: `IRIS_HOME`, else `IRIS_HOME`, else `<exe_dir>\config.json`
  when present (portable/custom install, v1.4.2), else
  `%USERPROFILE%\Documents\Overwatch\iris` (launcher paths are centralized in
  `runtime_paths`; child processes also get `IRIS_HOME`, `IRIS_HOME` and
  `IRIS_LIBRARY_DIR`).
- Library root: `export_dir` (default `<base>\data\replays` → `data\replays`). No new
  required config keys; `harvest_local_auto`, `live_harvest_timeout_s`, `auto_monitor`,
  `editor_exe`, and `overlay_*` behave as before. `config.json` is schema `2` with a `ui`
  block; v1.5.0 persists `library_search`, `library_filter`, `library_sort`,
  `library_split_ratio`, `library_metadata_line`, `last_export_dir`, `last_import_dir`
  (old configs without keys load defaults; invalid ratio clamps). Existing/unversioned
  files auto-migrate with a `config.json.v1.bak-*` backup and unknown keys preserved;
  corrupt files are backed up to `config.json.corrupt-*` with notes in `logs\config.log`.
- Offline OpenWatch store: `<base>\state\local\replays\index.json` + `<32hex>.prp`.
- Migration log: `<export_dir>\migration.log` (appended when legacy files are moved);
  map/mode migration state is stored in each record's `legacy_map`/`legacy_mode` and
  `map_mode_migrated_utc`.
- Auto-sync log: `<base>\logs\library-offline-sync.log` (written by the library →
  offline-store sync when demos are added or an entry fails).
- Overlay home (separate from launcher `<base>`, see `docs\OVERLAY.md`): `IRIS_HOME` →
  `%USERPROFILE%\Documents\Overwatch\iris` → `%TEMP%\iris`; `settings.json` (v1.4.2),
  `looks.json` and logs live there. Legacy `looks.json`/`settings.json` are copied (never
  moved/deleted) into the new home with a note in `logs\migration.log`; corrupt/future
  settings/looks produce timestamped backups (`*.corrupt*`, `*.v99.bak`) with notes in
  `logs\settings.log` and are never silently discarded.
- Live scan data is ephemeral (from the current Live Game scan); nothing is cached on
  disk until **Harvest Replay** / `--harvest-*` writes a library folder.
