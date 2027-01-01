# Replay Library (v1.2.0)

iris 1.2.0 replaces the flat `data\replays` export list with a per-replay
**Library**. The Replays tab shows one list of demos with availability tags, filter
chips/counters, and detail-pane location cards for the three places a replay can live:

| Location | What it is | On disk |
| --- | --- | --- |
| **Live origin** (official/remote OpenWatch server, or a live scan row) | A replay available from a live OpenWatch server's View HTTP route, discovered from the running game. A verified scan row that is not in the library is a **live-only** virtual entry tagged `LIVE` until harvested. | Nothing on disk for live-only entries. There is no remote disk cache; the game/server keep the stream in memory. |
| **Offline Game store** | OpenWatch's local offline replay store used by Career → Replays (Play Offline). A replay is **IN GAME** when its match id exists in `state\local\replays\index.json`. | `state\local\replays\index.json` + `<32hex>.prp` + `incoming\` |
| **Library** | iris's own durable replay library under `data\replays` (harvested, captured, locally harvested, imported or manually added demos). A library entry with no live origin is **LIBRARY ONLY** until added to the Offline Game store. | `data\replays\<match-id>\` |

A single replay can exist in more than one location at the same time; the location
cards in the details pane show and act on each location independently. In-game Share
codes are only resolvable on the **same server** (they have no HTTP lookup and are not
cross-server), so iris cannot resolve a Share code; use **Harvest Replay** / a scan row
or transfer a `.prp`/bundle out-of-band.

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
per-demo folder layout:

- flat complete files move into `<match-id>\replay.prp`, `manifest.json`, `meta.json`,
  and raw chunks into `<match-id>\raw\`; partial files become `replay.partial.prp` /
  `meta.partial.json` / `manifest.partial.json`;
- the display name and other metadata in `meta.json` are preserved;
- migration is idempotent (re-running a scan is a no-op) and never deletes data it
  cannot place — conflicting destinations are never overwritten and are left in place,
  with the problem recorded; moved entries are logged to `<export_dir>\migration.log`.

## Availability tags

Each list row shows tag pills on the title line (the primary tag + `PARTIAL` +
`EXPIRED`) and a right-aligned secondary badge (`IN GAME` / `LIBRARY ONLY`):

| Tag | Meaning |
| --- | --- |
| `LIVE` | Live origin with last known status `live` and no library file — a verified live-only virtual scan row (library entries with a live origin also have a library file, so they show `LIVE + OFFLINE`). |
| `OFFLINE` | Library entry (file present in `data\replays`) without a live/available live origin — this includes expired live-origin entries and partials. |
| `LIVE + OFFLINE` | Library entry with a live origin whose last known status is `live` (harvested from live HTTP and still available). |
| `PARTIAL` | Partial capture (`replay.partial.prp` / `meta.partial.json`); editing disabled, complete sibling kept. |
| `EXPIRED` | Live origin returned HTTP 404 on **Check Live** / scan sync (`status: "expired"`); shown alongside `OFFLINE`. |
| `IN GAME` | Secondary badge: the match id exists in the offline OpenWatch store (`state\local\replays\index.json`). |
| `LIBRARY ONLY` | Secondary badge: library entry whose match id is not in the offline OpenWatch store. |

Note on `LIVE` vs `OFFLINE`: the primary tag is `LIVE + OFFLINE` when a library entry
has an available live origin, `OFFLINE` when it is a library entry without one (including
expired/partial), and `LIVE` for a verified live-only virtual row from the current Live
Game scan (nothing on disk until **Harvest Replay** succeeds). A live-origin entry whose
probe failed keeps its last known status; only HTTP 200 (`live`) / 404 (`expired`) update
it. The scan also syncs verified/expired live origins into matching library `meta.json`
files (name/date/unknown fields preserved).

The Replays tab list merges library entries with **verified live-only rows from the
current Live Game scan**. Filter chips with counters at the top of the list:

| Filter | Shows |
| --- | --- |
| **All** | Library entries + verified live-only rows |
| **Live** | Rows with an available live origin (`LIVE` + `LIVE + OFFLINE`) |
| **Live + Offline** | Library entries with an available live origin (`LIVE + OFFLINE`) |
| **Offline** | All library entries (including `LIVE + OFFLINE`, `EXPIRED`, `PARTIAL`) |
| **In Game** | Rows whose match id exists in the offline OpenWatch store (`IN GAME`) |

## Meta (`meta.json`)

`meta.json` keeps the 1.1.0 metadata fields (`version`, `match_id`, `name`,
`happened_at` UTC, `source`, `duration_s`, optional `map`/`mode`, `updated_utc`) and adds
`live_origin` for replays sourced from live HTTP:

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

## Detail pane location cards

Selecting a row opens the details pane with the editable **Name** and **Happened (local
time)** fields (unchanged inline editor: Enter/Tab/click-elsewhere/Save Details commits,
Esc reverts, validation rejects empty names/invalid dates; partials read-only; live-only
rows show their name with `(live-only)` and cannot be edited). Below it:

- **Library card**: shows `LIBRARY · <size> [· PARTIAL]` + path, or
  `LIBRARY · not saved yet` for a live-only row. Buttons: **Save Details**,
  **Delete Library Copy** (for partials: **Delete Partial**; confirmation modal; removes
  the library folder/partial only — it does not remove an Offline Game copy), **Open
  Folder** (opens the selected demo folder, or the library root; live-only opens the
  library root), **Play in Editor** (`editor_exe "<replay.prp>"`; complete library entry
  only; disabled when `editor_exe` is empty/missing or a task is running).
- **Offline Game store card**: shows `IN GAME` or `LIBRARY ONLY` (live-only:
  `not in library` with a disabled **Add to Offline Game**). **Add to Offline Game** is
  enabled only for a complete library entry when no iris child server and no external
  `openwatch.exe` is running (refused otherwise); it imports via the native importer
  (already in the store → reported as already present). **Remove from Offline Game**
  opens its own confirmation modal (`Remove from Offline Game?`, explains `index.json`
  is updated and the store `.prp` copy deleted while the library folder is kept) and is
  disabled/refused while `openwatch.exe` runs. Neither action deletes the library copy.
- **Live origin / live-only card** (shown for library entries with `live_origin` and
  for live-only rows): status title (`LIVE ORIGIN · LIVE` / `EXPIRED` / status), last
  seen time, root, match id. **Check Live** probes
  `GET <root>r/<match>/manifest.json` — HTTP 200 sets `live_origin.status = live` and
  refreshes `last_seen_utc`; HTTP 404 sets `status = expired` and tags the row `EXPIRED`
  (library meta is updated; live-only rows update in place); other errors show the error
  and keep the last known status. **Harvest Replay** runs the strict all-or-nothing HTTP
  harvest into the library (creating/updating the folder, `manifest.json`, `meta.json`
  with `live_origin`, and strict cleanup on failure/cancel); for a library entry it uses
  the recorded `live_origin.root`.
- **Actions row**: **Export Bundle…** | **Open Folder** | **Play in Editor**.
  **Export Bundle…** asks for a destination folder and writes a readable, shareable demo
  bundle `<dest>\<Sanitized Name>\<Sanitized Name>.prp` + `meta.json` (readable names are
  used only in bundles; the library stays keyed by match id). It is disabled/refused for
  live-only rows and partials. The bundle `meta.json` keeps name/date/source/duration/map/
  mode but clears `live_origin`/`manifest_path` and sets `partial: false`, `updated_utc`
  refreshed. Sanitization replaces `<>:"/\|?*`/control chars with `_`, strips trailing
  dots/spaces, appends `_` to reserved device names (`CON`, `NUL`, `COM1`, ...), caps at
  120 chars, and falls back to `Replay`.

## Add Demo (manual import into the library)

**Add Demo…** (Replays tab) — or dragging `.prp` files/folders onto the window — copies
existing demos into the library. The **Add Demo to Library** modal offers **Add .prp
Files…** (one or more), **Add Demo Folder…**, a checkbox **Also add to Offline Game
(native import; OpenWatch must be stopped)**, and **Cancel**. CLI `--add-demo` takes a
single path.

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
  `source: "manual"` and availability `OFFLINE` / `LIBRARY ONLY` (or `IN GAME` if already
  in the offline store). Duration comes from meta/manifest/records, map/mode from meta or
  the header.
- Optional **Also add to Offline Game** / `--import` runs the native offline importer
  after adding to the library (requires `openwatch.exe` stopped; if the import fails the
  demo stays in the library and CLI exits 4).
- Duplicates: if the match id already exists in the library, identical content (same
  SHA-256) is not copied again — explicit name/date overrides are applied to the existing
  `meta.json` (`live_origin` and unknown fields preserved; `updated_utc` refreshed);
  different content for the same match id is refused (exit 2) without overwriting the
  existing library demo.

## Offline Game store add/remove/delete semantics

| Action | Effect on Library | Effect on Offline Game store | Requires `openwatch.exe` stopped |
| --- | --- | --- | --- |
| **Add to Offline Game** / **Also add to Offline Game** / `--add-to-offline` | Library copy kept | Native import: copies to `state\local\replays\<32hex>.prp` and updates `index.json` (backup kept); already present = no-op | Yes — disabled/refused while running |
| **Remove from Offline Game** / `--remove-from-offline` | Library copy kept | Removes all `index.json` entries for the match and deletes its unreferenced store `.prp` copies (separate confirmation; `index.json` backup kept) | Yes — disabled/refused while running |
| **Delete Library Copy** / **Delete Partial** / `--delete-replay` | Removes `data\replays\<match-id>\` (partials only their partial files) | Offline Game copy untouched | No |
| **Export Bundle…** / `--export-bundle` | Read-only (no change) | No change | No |

- `--add-to-offline` skips partial replays (exit 2), reports already-present entries as
  OK, accepts `--replace` (re-import replacing an existing store entry) and
  `--allow-running` (alias `--server-stopped`; only use for a known-stale
  `state\local\admin.json`). Native importer exit codes apply (2 validation/index, 3
  `admin.json`, 1 I/O).
- `--remove-from-offline` requires the exact `<16hex>-<16hex>` match id (not a short id
  or partial), refuses if `state\local\admin.json` exists unless `--allow-running`
  (exit 3; alias `--server-stopped`), exits 2 if the match is not in the store.
- Restart the OpenWatch server after adding/removing to see the change in Career →
  Replays. Live-only virtual rows have no Library or Offline actions until harvested; use
  **Harvest Replay** or **Check Live**.

## CLI (v1.2.0)

Existing flags keep working and are folder-aware; new flags cover the library:

```powershell
iris.exe --list-replays [--out DIR] [--state-dir DIR] [--json]
iris.exe --set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--json]
iris.exe --delete-replay <match> [--out DIR]
iris.exe --add-demo <file.prp|folder> [--out DIR] [--name NAME] [--date DATE] [--import] [--account NAME] [--state-dir DIR] [--allow-running] [--json]
iris.exe --export-bundle <match> --dest DIR [--out DIR] [--json]
iris.exe --check-live <match> [--root URL] [--out DIR] [--timeout MS] [--json]
iris.exe --add-to-offline <match> [--state-dir DIR] [--account NAME] [--allow-running] [--replace] [--json]
iris.exe --remove-from-offline <match> [--state-dir DIR] [--allow-running] [--json]
```

- `--list-replays --json` fields: `out_dir`, `count`, `replays[]` with 1.1.0 metadata
  (`match_id`, `name`, `happened_at`, `happened_local`, `source`, `duration_s`, optional
  `map`/`mode`, `updated_utc`, `size`, `partial`) plus `file`, `prp_path`, `library_dir`,
  `manifest_path`, `meta`, `meta_exists`, `offline_present`, `in_game`, `tags[]`,
  `primary_tag`, `availability {live, offline, partial, expired, in_game, library_only,
  offline_present, live_only}`, `live_origin` (object or `null`). `--state-dir` overrides
  `<base>\state` for the offline-store `IN GAME` check; legacy flat exports are migrated
  on first scan and missing `meta.json` files are created lazily.
- `--set-replay-meta` / `--delete-replay` resolve a match id, demo folder/relative path,
  complete or partial file into the per-demo folder (delete is library-folder aware;
  deleting a partial keeps the complete sibling).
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
  above; both accept `--json` and output `ok`, `error`, and detail fields; exit codes 0
  ok, 2 validation/not found/partial, 3 `admin.json` present, 1 I/O.
- Existing `--harvest-local`, `--harvest-match`, `--harvest-live`, `--scan-live`,
  `--import`, `--inject-full-suite ... --accept-injection-risk`, strict all-or-nothing
  cleanup, and adaptive live-harvest timeouts are preserved and write into the
  per-demo folder layout.

`iris.exe --help` is authoritative for the exact option list. The offline selftest
passes **93/93** checks, covering the 1.2.0 library (migration + `migration.log`, tags,
Add Demo defaults/validation/duplicates/bundle re-import, Export Bundle, offline
add/remove + `admin.json` refusal, Check Live 200/404/timeout) in addition to all 1.1.0
checks.

## Config and data paths

- Library root: `export_dir` (default `<base>\data\replays`). No new required config
  keys; `harvest_local_auto`, `live_harvest_timeout_s`, `auto_monitor`, `editor_exe`,
  and `overlay_*` behave as in 1.1.0, and existing/minimal `config.json` files still
  auto-upgrade in place on load.
- Offline Game store: `<base>\state\local\replays\index.json` + `<32hex>.prp`.
- Migration log: `<export_dir>\migration.log` (appended when legacy files are moved).
- Live scan data is ephemeral (from the current Live Game scan); nothing is cached on
  disk until **Harvest Replay** / `--harvest-*` writes a library folder.
