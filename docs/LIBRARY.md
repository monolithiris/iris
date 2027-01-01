# Replay Library (v1.6.0)

> **v1.6.0 is the authoritative Replay Library behavior.** It keeps the focused pre-v1.5
> launcher: display name + availability pills in the list, all metadata/actions in
> Details, and no v1.5.0 toolbar search/filter/sort, multi-select batch panels, staged
> import review, creator metadata editors, undo/redo, activity drawer, map-name catalog
> or Paths & Tools screen (deliberately removed as feature bloat; existing folders and
> `meta.json` files remain compatible and unknown/older optional fields are preserved).
>
> v1.6.0 additions:
> - **Unified inventory:** the launcher merges the canonical library
>   (`data\replays\<match-id>`) with the Play Offline store
>   (`state\local\replays\index.json` + `<32hex>.prp`) by match id. Healthy store-only
>   recordings appear as amber **`RECORDED`** rows with read-only details and
>   **Extract to Library**; library rows show **Offline: in Play Offline store** /
>   `not in Play Offline store — syncs on next Play Offline (or Sync Now)` /
>   `store copy missing/damaged — sync will repair`, plus **Career: visible** or
>   **Career: hidden — <reason>** (account link, training mode, or older than the newest
>   10 non-training entries for the account, matching OpenWatch `Recent`).
> - **Local roots:** loopback Play Offline roots (`127.0.0.1:23728`/`13728`) are shown
>   as **Local source — recorded via Play Offline store**, not `LIVE`/`EXPIRED`; live
>   scan ignores verified local-root matches.
> - **Safe local harvest / Extract to Library:** validates the store entry's `.prp`
>   header match id against `index.json`; identical existing library copies are skipped
>   completely (no manifest/meta rewrite); differing library copies are never overwritten
>   (reported as conflicts, even with `--force`); new store-only recordings are written as
>   `replay.prp` + `manifest.json` + `meta.json` (`source: "local-store"`).
> - **Legacy accessibility:** on launcher start (and CLI `--list-replays` without
>   `--out`, and before sync), unique `.prp` recordings under `Documents\demos` are
>   copied safely into the library (originals kept; `downloaded\` ReplayArchive mirrors
>   and `exported\` duplicates are skipped; invalid/partial/conflicting files are
>   skipped). Only the standard `<Documents>\Overwatch\<home>` layout resolves the
>   legacy folder.
> - **Canonical overlay list:** the overlay **REPLAYS — Replay Library** panel is
>   read-only and lists the canonical library (`[Iris] <name>`) plus healthy store-only
>   recordings (`[Recording] <id> — Career only (not in library)`); it no longer scans
>   `Documents\demos`/`ReplayArchive` or offers Import/Export. Loading requires a healthy
>   Play Offline store entry (`Offline ready`); not-synced entries show an explanation and
>   are refused rather than falling back to the direct-file mode.
> - **CLI JSON additions:** `in_library`, `store_index_present`, `store_healthy`,
>   `offline_healthy`, `career_visible`, `career_hidden_reason`, `recorded`,
>   `live_origin_local` and top-level `store_recordings`.
>
> The v1.4.1 sections below remain as historical detail for layout, migration, metadata
> and CLI behavior that is still present unless superseded above.

iris 1.4.1 keeps the Replays tab as two sub-tabs — **Library** and **Settings** —
and keeps the 1.4.0 primary tags **`LIVE`**, **`IMPORTED`**, and **`LIVE + IMPORTED`**
(plus warnings `PARTIAL` / `EXPIRED`). `IMPORTED` means saved locally in your iris
library / usable offline; `LIVE` means live server only; `LIVE + IMPORTED` means both.
There are no filter chips or helper line, every list card shows only the **display name +
tag pills**, and all metadata lives in the **Details pane**. Pills are color-coded:
`IMPORTED` is green (saved locally in your iris library), `LIVE` is purple (live server),
`LIVE + IMPORTED` shows both a purple `LIVE` and a green `IMPORTED` pill, and `PARTIAL` /
`EXPIRED` stay warning/red. CLI `--list-replays` tags/JSON use the same names. The
Replays list still merges your per-demo library with verified live-only rows from the
current Live Game scan, the Replays tab / CLI still use one folder per demo, and the
overlay's **REPLAYS - Demo Library** selector can also list iris library demos with
`[Iris] <name>` labels (see below). (Historical: 1.3.3 and earlier called these tags
`OFFLINE` and `LIVE + OFFLINE`.)

v1.4.1 stability additions:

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

- **Save Details** — commits Name/Date edits. The inline draft is bound to the replay row
  key (`<match>\replay.prp`): refresh/sorting/background imports keep the edited row
  selected and preserve text, caret, selection and validation errors; if the original
  disappears the draft is retained under its original key with a conflict message rather
  than being rebound to another row; commit rechecks key, match id and base metadata.
  Esc/revert erases the draft and reloads the original state. Loose native-reel entries
  without a known duration show `duration unknown` (JSON `duration_known: false`).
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
- **Stale marker recovery (v1.4.1):** when `state\local\admin.json` exists but no launcher
  child and no `openwatch.exe` is running, Settings shows a warning and **Clear Stale
  Marker…**; clearing moves the file to `admin.json.stale-<unix>` (reversible), auto-retries
  sync, and unblocks delete. An active session is refused, never interrupted.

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
`live_origin` for replays sourced from live HTTP (unchanged in 1.2.1/1.3.3/1.4.0). v1.4.1
adds optional `legacy_map` / `legacy_mode` + `map_mode_migrated_utc` only on records
corrected by the map/mode migration (raw originals kept for `--revert`), and a
`duration_known` JSON field in `--list-replays --json` (plain text shows
`duration unknown` when the duration is not known):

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

## CLI (v1.4.1)

Existing flags keep working and are folder-aware. v1.4.1 adds export collision policies and
batch export, reversible map/mode migration, stale-marker recovery and `duration_known`:

```powershell
iris.exe --list-replays [--out DIR] [--state-dir DIR] [--json]
iris.exe --set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--json]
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
runs **135 checks** on the v1.4.1 launcher and passed **135/135** clean with no OpenWatch
running (1.2.0 library checks: migration + `migration.log`, tags, Add Demo
defaults/validation/duplicates/bundle re-import, Export Bundle, offline add/remove +
`admin.json` refusal, Check Live 200/404/timeout, plus auto-sync, delete-demo, 1.3.3
pill-color/list/overlay-selector checks, 1.4.0 `IMPORTED` / `LIVE + IMPORTED` tag checks,
all 1.1.0 checks, and 1.4.1 checks for export collision/staging/batch, edit drafts,
map/mode migration/revert, runtime paths and stale-marker recovery). The 8 sync/delete
checks are process-gated on no running OpenWatch; run with Play Offline/OpenWatch stopped
for the full pass. Historical: v1.4.0 had 104 checks (clean run passed 104/104).

## In-game overlay Replay Library (`REPLAYS - Replay Library`)

The overlay's **REPLAYS - Replay Library** panel is read-only and uses the canonical sources:

- **Iris library:** `<root>\<match-id>\replay.prp` + `meta.json` top-level `"name"` (complete entries only; partial-only folders skipped). Root resolution: `IRIS_LIBRARY_DIR` (passed by the launcher), else `IRIS_HOME\data\replays`, else `%USERPROFILE%\Documents\Overwatch\iris\data\replays`.
- **Play Offline store:** `<home>\state\local\replays\index.json` (exact 64-bit match ids); healthy entries are those whose store `.prp` exists, is non-empty and matches `bytes`. Library wins on match-id dedupe; healthy store-only entries appear as `[Recording] <id8>` with status `Career only (not in library)`.
- **Rows:** `[Iris] <name>` shows `Offline ready` when a healthy store entry exists, otherwise `Not synced`. `Load Replay` is enabled only for `store_ready` entries; otherwise it explains: `Not in Play Offline store - open the iris launcher and use Play Offline or Sync Library to Offline Game Now.`
- **Removed in v1.6.0:** legacy `Documents\demos` creation/mirroring/scanning, `library.json` writing, `ReplayArchive` fallback, and the overlay Import/Export buttons (legacy files on disk are preserved and unique `Documents\demos` recordings are adopted by the launcher).
- Filters: `All replays`, `Iris Library`, `Career recordings`. The panel never writes library/store/meta files.

## Config and data paths

- Runtime base `<base>`: `IRIS_HOME`, else `IRIS_HOME`, else
  `%USERPROFILE%\Documents\Overwatch\iris` (launcher paths are centralized in
  `runtime_paths`; child processes also get `IRIS_HOME`, `IRIS_HOME` and
  `IRIS_LIBRARY_DIR`).
- Library root: `export_dir` (default `<base>\data\replays` → `data\replays`). No new
  required config keys; `harvest_local_auto`, `live_harvest_timeout_s`, `auto_monitor`,
  `editor_exe`, and `overlay_*` behave as before, and existing/minimal `config.json`
  files still auto-upgrade in place on load.
- Offline OpenWatch store: `<base>\state\local\replays\index.json` + `<32hex>.prp`.
- Migration log: `<export_dir>\migration.log` (appended when legacy files are moved);
  map/mode migration state is stored in each record's `legacy_map`/`legacy_mode` and
  `map_mode_migrated_utc`.
- Auto-sync log: `<base>\logs\library-offline-sync.log` (written by the library →
  offline-store sync when demos are added or an entry fails).
- Overlay home (separate from launcher `<base>`, see `docs\OVERLAY.md`): `IRIS_HOME` →
  `%USERPROFILE%\Documents\Overwatch\iris` → `%TEMP%\iris`; legacy `looks.json` is copied
  (never moved/deleted) into the new home with a note in `logs\migration.log`.
- Live scan data is ephemeral (from the current Live Game scan); nothing is cached on
  disk until **Harvest Replay** / `--harvest-*` writes a library folder.
