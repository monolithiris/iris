# Replay Library (v1.4.0)

iris 1.4.0 keeps the Replays tab as two sub-tabs — **Library** and **Settings** —
and renames the primary tags to **`LIVE`**, **`IMPORTED`**, and **`LIVE + IMPORTED`** (plus
warnings `PARTIAL` / `EXPIRED`). `IMPORTED` means saved locally in your iris library /
usable offline; `LIVE` means live server only; `LIVE + IMPORTED` means both. There are no
filter chips or helper line, every list card shows only the **display name + tag pills**,
and all metadata lives in the **Details pane**. Pills are color-coded: `IMPORTED` is
green (saved locally in your iris library), `LIVE` is purple (live server), `LIVE +
IMPORTED` shows both a purple `LIVE` and a green `IMPORTED` pill, and `PARTIAL` /
`EXPIRED` stay warning/red. CLI `--list-replays` tags/JSON use the same new names. The
Replays list still merges your per-demo library with verified live-only rows from the
current Live Game scan, the Replays tab / CLI still use one folder per demo, and the
overlay's **REPLAYS - Demo Library** selector can also list iris library demos with
`[Iris] <name>` labels (see below). (Historical: 1.3.3 and earlier called these tags
`OFFLINE` and `LIVE + OFFLINE`.)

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
current Live Game scan**. There are no filter chips or sort chips anymore — the list
always shows all rows (and there is no filter-empty-state text).

## Replays tab: Library and Settings

The **Replays** tab has two sub-tabs:

### Library sub-tab

- the title/Replays + **Library** / **Settings** sub-tabs header with right-aligned
  **Add Demo…** (also drag/drop `.prp` files or demo folders onto the window);
- the list (left) and details pane (right).

There are **no filter chips, no sort chips, and no helper line** — the list always shows
all rows (library + verified live-only rows). **List cards show only the display name +
tag pills** (no date/duration/size/match-id/metadata sub-line). Every row is sorted by
`happened_at` descending (fallback mtime), then name.

**Details pane** (for the selected entry): all metadata lives here — **Name**, **Date**
(local time, stored as `happened_at` UTC), source, duration, size, partial flag, library
path, offline status and live origin (live-only rows show their duration/chunks in the
details pane too). The Name and Date fields keep the unchanged inline editor:
Enter/Tab/click-elsewhere/**Save Details** commits, Esc reverts, validation rejects empty
names/invalid dates; partials read-only; live-only rows show their name with
`(live-only)` and cannot be edited. Compact info lines (Library file/size, Offline sync
state such as `Offline: synced to Play Offline` / `will sync on next Play Offline` /
`partial capture (not synced)`, source/duration), live-origin lines when present, and:

- **Save Details** — commits Name/Date edits.
- **Delete Library Copy** — confirmation modal; removes the library folder **and** the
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
- **Play & Tools:** **Open Replays Folder** (opens the library root), **Play in Editor**
  (`editor_exe "<replay.prp>"`; uses the selected complete library replay; disabled when
  `editor_exe` is empty/missing or a task is running), **Sync Library to Offline Game
  Now** (manually re-runs the library → offline OpenWatch store sync; disabled/refused
  while Play Offline / `openwatch.exe` is running with `Sync skipped: Play Offline/
  OpenWatch is running - close it first.`).
- a **sync note** (`Library demos sync automatically into Play Offline → Career →
  Replays.`) plus sync state lines, and a **Status & Log** card showing harvest/capture/
  sync results, overlay log tail, and `logs\library-offline-sync.log` /
  `logs\overlay-inject.log`.

## Offline store auto-sync, delete semantics

You no longer need to add or remove Offline Game copies by hand — there are no store
add/remove buttons in the UI; sync and delete handle the offline store automatically.

| Action | Effect on Library | Effect on Offline OpenWatch store | Requires Play Offline / `openwatch.exe` stopped |
| --- | --- | --- | --- |
| **Auto-sync** (before Play Offline starts, and when the server is stopped after Add Demo / harvest) | Read-only | Complete library demos are imported via the native importer into `state\local\replays\<32hex>.prp` + `index.json` (backup kept); partials are skipped; existing store entries not in the library are preserved; already-present entries are a no-op | Runs automatically when stopped |
| **Sync Library to Offline Game Now** (Settings) | Read-only | Same sync, run on demand; refused while Play Offline / `openwatch.exe` is running | Yes — close Play Offline first |
| **Delete Library Copy** / `--delete-replay` | Removes `data\replays\<match-id>\` | Removes the store entry for that match + its unreferenced store `.prp` copy when the server is stopped; if the server is running, refuses and asks to close Play Offline first | Yes for the store part |
| **Delete Partial** | Removes only the partial files; complete sibling kept | Complete sibling and its store entry untouched | No |
| **Export Bundle…** / `--export-bundle` | Read-only (no change) | No change | No |

- Sync imports through the native importer (`run_import_native`): the library copy is
  kept, the store copy is placed in `state\local\replays\`, and `index.json` is updated
  atomically with a backup. Partial captures are never imported.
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
`live_origin` for replays sourced from live HTTP (unchanged in 1.2.1/1.3.3/1.4.0):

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
- `meta.partial.json` is separate from `meta.json`; deleting a partial never removes the
  complete metadata.

## Add Demo (modern dialog, manual import into the library)

**Add Demo…** (Library sub-tab) — or dragging `.prp` files/folders onto the window —
opens the **Add Demo to Library** modal (**Add .prp Files…**, **Add Demo Folder…**,
**Cancel**; note `Library demos sync automatically into Play Offline when the server is
stopped.`) and copies existing demos into the library. The file/folder pickers use
modern Windows Explorer-style Common Item Dialogs (`IFileOpenDialog` / `IFileDialog`):
multi-select `.prp` files (`Choose replay .prp files`) and a folder picker
(`FOS_PICKFOLDERS`, `Choose demo folder`), instead of the legacy tree-only pickers.
Because complete library demos auto-sync into the offline store, there is no separate
add-to-offline-store checkbox in the UI. CLI `--add-demo` takes a single path (and
`--import` still runs the native offline importer explicitly).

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

## CLI (v1.4.0)

Existing flags keep working and are folder-aware; the library CLI is unchanged from
1.2.0 apart from the 1.4.0 tag rename (`IMPORTED` / `LIVE + IMPORTED`):

```powershell
iris.exe --list-replays [--out DIR] [--state-dir DIR] [--json]
iris.exe --set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--json]
iris.exe --delete-replay <match> [--out DIR] [--state-dir DIR] [--allow-running]
iris.exe --add-demo <file.prp|folder> [--out DIR] [--name NAME] [--date DATE] [--import] [--account NAME] [--state-dir DIR] [--allow-running] [--json]
iris.exe --export-bundle <match> --dest DIR [--out DIR] [--json]
iris.exe --check-live <match> [--root URL] [--out DIR] [--timeout MS] [--json]
iris.exe --add-to-offline <match> [--state-dir DIR] [--account NAME] [--allow-running] [--replace] [--json]
iris.exe --remove-from-offline <match> [--state-dir DIR] [--allow-running] [--json]
```

- `--list-replays --json` fields: `out_dir`, `count`, `replays[]` with 1.1.0 metadata
  (`match_id`, `name`, `happened_at`, `happened_local`, `source`, `duration_s`, optional
  `map`/`mode`, `updated_utc`, `size`, `partial`) plus `file`, `prp_path`, `library_dir`,
  `manifest_path`, `meta`, `meta_exists`, `offline_ready` (boolean: present in the
  offline store; not a tag/badge), `tags[]` (primary `LIVE`/`IMPORTED`/`LIVE + IMPORTED`
  + `PARTIAL`/`EXPIRED` only), `primary_tag`, `availability {live, imported, offline
  (legacy alias of imported), partial, expired, offline_ready, offline_present,
  live_only}`, `live_origin` (object or `null`). Text output `tags=[...]` uses the same
  names. `--state-dir` overrides `<base>\state` for the offline-store presence check;
  legacy flat exports are migrated on first scan and missing `meta.json` files are
  created lazily.
- `--set-replay-meta` / `--delete-replay` resolve a match id, demo folder/relative path,
  complete or partial file into the per-demo folder (delete is library-folder aware;
  deleting a partial keeps the complete sibling; deleting a complete library entry also
  removes its offline-store entry + unreferenced store `.prp` copy when the server is
  stopped; `--delete-replay` gains `[--state-dir DIR] [--allow-running]` and exits 3 if
  refused because a server appears to be running).
- `--add-demo` performs the same strict validation/name/match-id/default-date/copy as the
  **Add Demo…** button; `--import` additionally runs the native offline importer (exit 4
  if the library add succeeded but the import failed); `--allow-running` is accepted for
  the import path. Exit 0 ok (including identical duplicate), 2 invalid/partial/duplicate
  conflict/not found/bad args, 1 I/O.
- `--export-bundle <match> --dest DIR [--json]` writes
  `<dest>\<Sanitized Name>\<Sanitized Name>.prp` + `meta.json`; refuses partials (exit 1);
  not found = exit 2.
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

`iris.exe --help` is authoritative for the exact option list. The offline selftest runs **104 checks** on the rebuilt 1.4.0 launcher
(1.2.0 library checks: migration + `migration.log`, tags, Add Demo
defaults/validation/duplicates/bundle re-import, Export Bundle, offline add/remove +
`admin.json` refusal, Check Live 200/404/timeout, plus auto-sync, delete-demo, 1.3.3
pill-color/list/overlay-selector checks, 1.4.0 `IMPORTED` / `LIVE + IMPORTED` tag
checks, and all 1.1.0 checks). The final dev run passed **96/104** while the user's live
`openwatch.exe` was running — the 8 sync/delete checks are process-gated on no running
OpenWatch; run with Play Offline/OpenWatch stopped for the full pass. Historical: the
1.3.3 launcher passed 104/104 checks.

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

- Library root: `export_dir` (default `<base>\data\replays` → `data\replays`). No new
  required config keys; `harvest_local_auto`, `live_harvest_timeout_s`, `auto_monitor`,
  `editor_exe`, and `overlay_*` behave as in 1.1.0, and existing/minimal `config.json`
  files still auto-upgrade in place on load.
- Offline OpenWatch store: `<base>\state\local\replays\index.json` + `<32hex>.prp`.
- Migration log: `<export_dir>\migration.log` (appended when legacy files are moved).
- Auto-sync log: `<base>\logs\library-offline-sync.log` (written by the library →
  offline-store sync when demos are added or an entry fails).
- Live scan data is ephemeral (from the current Live Game scan); nothing is cached on
  disk until **Harvest Replay** / `--harvest-*` writes a library folder.
