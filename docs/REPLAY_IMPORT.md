# Replay import and the offline OpenWatch replay store

Scope: how OpenWatch v1.0.8 (`vendor\openwatch`) stores replays and lists them in Career >
Replays, and how the **built-in native importer** in `iris.exe` (`src\launcher\import.cpp`)
adds captured `.prp` files to that store. Import is handled entirely by the native C++
launcher with no external runtime dependencies.

Labels: **CONFIRMED** = read in source or verified by executed test; **INFERRED** = follows
from source; **UNVERIFIED** = needs a real game run.

---

## 1. Quick use

Stop the OpenWatch server for the state folder first. The GUI refuses while `openwatch.exe`
is running; the CLI refuses unless `--allow-running` is given.

```powershell
# validate only: prints the planned entry and notes, writes no files
iris.exe --import "C:\path\to\captured.prp" --dry-run

# import into the runtime store (default state dir: <base>\state)
iris.exe --import "C:\path\to\captured.prp" --account Player

# replace an existing entry for the same match, with explicit metadata
iris.exe --import "C:\path\to\captured.prp" --account Player --replace `
  --winner 1 --team 1 --instance 2 --when 2026-12-31T22:00:00Z

# custom runtime home using IRIS_HOME or IRIS_HOME, or an explicit state dir
iris.exe --import "...\captured.prp" --state-dir C:\path\to\state
```

Then start OpenWatch again, sign in as that account, and open **Career Profile > Replays >
VIEW**. In iris 1.5.0 the **Replay Library** auto-syncs complete library demos
into the offline store through the same native importer before **Play Offline** starts
(and after adding/harvesting while the server is stopped); **Replays → Settings → Sync
Library to Offline Game Now** runs the sync on demand. Since v1.4.2, sync validates each
store index entry's file (valid 32-hex+`.prp` name, exists under `state\local\replays`,
non-empty, size matches entry `bytes`) and re-imports unhealthy entries (`repaired`)
instead of counting them as present; healthy and unrelated entries/files stay. There are
no Add/Remove Offline Game buttons in the UI; the CLI retains `--add-to-offline <match>`
and `--remove-from-offline <match>` (`--remove-from-offline` removes all index entries for
the exact match id and its unreferenced store `.prp` copies while keeping the library
copy). Sync/delete require `openwatch.exe` stopped; **Delete Library Copy** also removes
the store entry + unreferenced store `.prp` copy when stopped (asks to close Play
Offline otherwise). The runtime base resolves from `IRIS_HOME`, else `IRIS_HOME`,
else `<exe_dir>\config.json` when present (portable/custom install), else
`%USERPROFILE%\Documents\Overwatch\iris`; child processes receive
`OPENWATCH_CONFIG_DIR`, `IRIS_LIBRARY_DIR`, `IRIS_HOME` and `IRIS_HOME`. A stale
`state\local\admin.json` (no launcher child and no `openwatch.exe`) is detected in
Settings with **Clear Stale Marker…** / `--clear-stale-marker`, which moves it to
`admin.json.stale-<unix>` reversibly and refuses if a session is active. The library
itself lives in per-demo folders `data\replays\<match-id>\` (see `docs\LIBRARY.md`).

### Answers in brief

**(a) Do local/offline matches record themselves, and where do the files land?**

**CONFIRMED: yes, recording is on by default; no flag is needed.**

- `openwatch play` builds `app.DefaultConfig()` and sets `cfg.NoReplays = o.noReplays`
  (default `false`), leaves `cfg.ReplayMB = 0` -> `DefaultReplayMB` = 1024 MB
  (`cmd/openwatch/play.go:128-129, 256-265`; `internal/app/app.go:137-141`;
  `internal/app/replays.go:27-30, 49-54`).
- The server opens a replay listener whenever `!cfg.NoReplays`
  (`internal/app/serve.go:169-174`), then `startReplays` (`serve.go:256-263`) calls
  `replays.Open(p.Replays, maxMB<<20, log)` and serves the View route
  (`internal/app/replays.go:47-116`). `play` also adds loopback:13728 to the game's network
  allow-list unless `--no-replays` (`play.go:220-223`).
- Every match records itself through `match.startReplay`
  (`internal/game/match/replay.go:36-52`) into `match.Deps.ReplaysDir`
  (`internal/game/match/load.go:219`). Recording is off only if `ReplaysDir == ""`,
  `Settings.NoReplays` is set (`OW174_NO_REPLAYS=on`;
  `internal/game/bodyscript/settings.go:34,195`; `replay.go:38`), or `--no-replays` is
  passed to `play`/`serve`/`host` (`cmd/openwatch/serve.go:88-92`).
- Files: while the match runs the writer appends
  `<state>\local\replays\incoming\<match0><match1>.prp.part`
  (`internal/game/reel/replay.go:742-756`; `internal/game/match/history.go:123-126`). At
  match end it renames to `<match0><match1>.prp` in `incoming/` and emits
  `gamehost.ReplaySaved` (`internal/game/match/replay.go:145-183`;
  `internal/gamehost/types.go:724-753`). `handlers.GameReplaySaved`
  (`internal/app/game.go:265-266`) builds the `Entry`, refuses broken recordings, training
  modes (`ModePracticeRange`/`ModeTutorial`) and zero-account recordings, and calls
  `store.File(e, ev.File, now)` (`internal/lobby/handlers/replays.go:566-616, 630-655`).
- `store.File` gives the file a new random name (`32 hex + .prp`), moves it into
  `local\replays\`, applies retention (per player 10 newest + pinned; over `--replays-mb`
  oldest unpinned), and flushes `index.json` (`internal/replays/store.go:221-277,
  312-364, 410-438`).
- `OPENWATCH_CONFIG_DIR`: `paths.New(root)` redirects all writable state to that folder;
  read-only `data/` stays under the OpenWatch root (`internal/paths/paths.go:15-18,
  60-67`). With `OPENWATCH_CONFIG_DIR=<state>`:
  - replays live at `<state>\local\replays\` (`paths.go:110`);
  - in-progress recordings at `<state>\local\replays\incoming\` (`paths.go:86`), swept of
    `*.prp.part` at server start (`internal/app/replays.go:129-142`);
  - profiles at `<state>\profiles\<Name>.json`, template `<state>\profile.json`, default
    account `<state>\default_account.txt`, admin address file `<state>\local\admin.json`
    (`paths.go:90-92, 104`).
- Startup log lines: `[replays] N replays (X MB of Y) in <dir>; the View route at
  http://127.0.0.1:13728/` (`app/replays.go:113-114`) and `[replays] <match> kept: ...
  bytes` (`handlers/replays.go:601-604`).

**(b) How does a captured `.prp` get into Career > Replays?**

**CONFIRMED: a validly named `.prp` in `<state>\local\replays` plus an `index.json` entry
whose `players` includes the signed-in account ID (and whose mode is not training) is
accepted, listed and served.** The built-in importer writes exactly that, while the server
is stopped.

---

## 2. Exact replay store schema and rules

### 2.1 Disk layout

`<state>\local\replays\` contains `index.json`, one `<32 hex>.prp` per entry, optional
backups (`index.json.bak-<UTC stamp>` written by the importer), and a subfolder `incoming/`.
`index.json` top level (`internal/replays/store.go:109-112`):

```json
{ "replays": [ /* Entry, newest End first after a store Flush */ ], "link_reports": [ /* optional */ ] }
```

### 2.2 `Entry` fields (`internal/replays/store.go:52-88`)

| JSON key | Go type | Omitted? | Meaning / importer behaviour |
|---|---|---|---|
| `match` | `[2]uint64` | required | Match id `[0]=seq_hi<<32\|seq_lo`, `[1]=src_hi<<32\|src_lo` from the `.prp` header bytes `0x38..0x47`; names the replay everywhere (lobby UUID, `r/<m0:016x>-<m1:016x>/` View path, store map key). Importer takes it from the header; `--match` only for zero header IDs or as a consistency check. |
| `file` | string | required | File name in the store folder. `randomName()` requires exactly 32 hex chars (`hex.DecodeString`, upper or lower accepted) + `.prp` (`store.go:221-238`); importer generates 128 random bits as lowercase hex. |
| `bytes` | int64 | required | Must equal the file's size exactly or `Open` drops the entry (`store.go:165-168`). Importer uses the source/copied size. |
| `card` | uint64 | omitempty | Queue card GUID; 0 for captures (no card). `cardInstance` only maps a non-zero card; 0 = Custom Game. Importer does not write it. |
| `map` | uint64 | required for display | Map GUID from header `0x08` (e.g. `0x08000000000002AF` Hollywood for the fixture). Used in 51802 `+0xA8` and 51800 summary `+0x10`. |
| `mode` | uint64 | required for display | Mode GUID from header `0x10` (e.g. `0x0230000000000016` Hybrid). `Entry.Training()` checks Practice Range/Tutorial GUIDs (`store.go:95-98`). |
| `instance` | int | 0->1 in handler | Client `InstanceType`: 1 Unranked, 2 Custom Game, 7 VS AI, 9 Ranked, 11 Ruleset (`handlers/replays.go:89-95, 158-163`). Importer default **2** (honest for captures; `cardInstance` maps no-card to Custom: `replays.go:634-637`). |
| `ffa` | bool | omitempty | Free-for-all flag; false. Importer does not write it. |
| `start` | time.Time (RFC3339 string) | required for sane display | Match start; used in 51802 `+0xC0`, 51800 summary `+0x30`/`+0x38` etc. Importer: `end - seconds` (UTC, `Z`, whole seconds). |
| `end` | time.Time | required for sane display | Match end; **sorted newest-first by `End`** (`store.go:367-379`); 51800 summary end `+0x30`; summary expiry = `End + 365 days` (`handlers/replays.go:81-82, 184-190`). Importer default now UTC or `--when`. |
| `seconds` | float64 | required for display | Length in seconds; `wholeSeconds` rounds (`replays.go:122`); importer sums frame `step` floats (falls back to header `stepMS/1000` or 1.0), rounded to the nearest millisecond. |
| `winner` | int | required for result | Winning team `1`/`2`, `0` draw, `-1` mode never ended/undecided (`store.go:76-77`). Result kinds: win `3`, loss `1`, tie `2`, incomplete `4` (`replays.go:97-103, 131-156`). Importer default **-1** (Incomplete; still viewable/shareable per comment `replays.go:131-133`); `--winner 1` with default team 1 shows a Win, `--winner 2` a Loss, `--winner 0` a Tie. |
| `players` | `[]Player` | required for listing | `Player{account uint64, name string, team int, hero uint64 omitempty, bot bool omitempty}` (`store.go:52-59`). **`Has(account)` is true only if a non-bot player has `Account == account`** (`store.go:90-93`). Importer writes one player: local account ID, display name, `team` 1 (default). |
| `code`, `code_by`, `code_at` | string/uint64/time | omitempty/omitzero | Share link code; absent on import. |
| `pinned_by`, `imported_by` | `[]uint64` | omitempty | Accounts that pinned / imported by code; absent. |
| `notes`, `pin_expires` | `map[uint64]string`, `map[uint64]time.Time` | omitempty | Private notes / pin deadlines (JSON object keys are decimal account IDs); absent. |

### 2.3 Example entry (native importer output)

Fixture `ReplayArchive\4cdfed7278cb1579-03f5972c82366131\replay.prp`, account `Player`,
default options:

```json
{
  "match": [
    5539407142597629305,
    285300368826851633
  ],
  "file": "bc50346a1cc02ecfeb930bde779069a0.prp",
  "bytes": 1832830,
  "map": 576460752303424175,
  "mode": 157625986957967382,
  "instance": 2,
  "start": "2026-12-31T22:51:06Z",
  "end": "2026-12-31T22:52:17Z",
  "seconds": 70.56,
  "winner": -1,
  "players": [
    {
      "account": 404322917,
      "name": "Player",
      "team": 1
    }
  ]
}
```

Hex: match `4cdfed7278cb1579-03f5972c82366131`, map `0x08000000000002af`, mode
`0x0230000000000016`; account `0x18197a65` (`Player`). In `index.json` this sits inside
`{"replays":[...]}`; Go writes entries with one-space indent and sorted newest `End` first.
The importer preserves all other entries and top-level keys (such as `link_reports`) in
value and rewrites `index.json` with one-space indent.

### 2.4 Validation / retention at server start (`replays.Open`, `store.go:132-208`)

1. Folder created if missing. `index.json` missing = empty store; **unparseable `index.json`
   makes Open fail** with "the replay index ... is not readable (...): move it away to
   start with no replays" (`store.go:147-156`) -- the importer never overwrites such a
   file.
2. Each entry whose `file` fails `randomName` (not 32 hex + `.prp`) is dropped
   (`store.go:160-164`).
3. Each entry whose file is missing or whose size differs from `bytes` is dropped
   (`store.go:165-168`).
4. Any file in the folder ending `.prp` or `.tmp` that no surviving entry names is
   **deleted** ("Files the index does not name are removed at start") (`store.go:185-201`).
   Subdirectories (e.g. `incoming/`) are skipped. So dropping a `.prp` into the folder
   without an index entry loses it at next start; `index.json.bak-*` is neither `.prp` nor
   `.tmp` and is kept.
5. Pins without expiry get `End + 1 year` (or now + 1 year if past); expired pins are pruned
   (`store.go:173-183, 206, 636-654`).
6. It closes with `s.Flush()`, writing `index.json` atomically (`fileutil.WriteAtomic`: temp
   `index.json.*.tmp` + rename, `internal/fileutil/fileutil.go:12-37`) only if the store
   was marked dirty.

### 2.5 Which replays are listed for an account

- `Store.Recent(account, now)` iterates all entries newest `End` first and returns an entry
  iff `(played && count < 10) || e.Pinned(account)`, where `played = !e.Training() &&
  e.Has(account)` (`store.go:448-465`). It returns the newest 10 non-training matches per
  account plus all pinned replays of that account.
- Therefore:
  - **Empty or unknown `players`: entry survives Open but is NOT listed** for anyone
    (`Has` false; cannot be pinned either because `Pin` needs `Has` or `ImportedBy`, and a
    code can only be made by `Share`, which also needs `Has`: `store.go:528-538, 574-586`).
    Verified: `Recent(account)` empty for an empty-players entry; the View route could
    still serve it by raw UUID (`stream.go:63-88`, `http.go:203-207`) but the client never
    learns that UUID.
  - **Training mode** (`ModePracticeRange`/`ModeTutorial`): excluded from `Recent` unless
    pinned; the importer rejects it by default (`--allow-training` bypasses, with a
    warning).
  - A manual entry with only `match`, `file`, `bytes` and a players entry for the local
    account opens and is listed (zero `map`/`mode`/`start`/`end`/`winner`/`instance`),
    verified; but its R312/51800 displays zeros and its summary expiry is 1971. The
    importer always fills map/mode/times/duration/instance/winner.
- Account identity: local accounts are `profiles\<Name>.json`, where `<Name>` is the login
  name (validated, case key lowercased: `registry.go:30-41, 184-197`).
  `<state>\default_account.txt` names the account `openwatch play/serve` uses unless
  `--account` (`internal/app/app.go:232-245`); the state-root `profile.json` is only the
  new-account template (`paths.go:91`). `Player` -> ID `404322917` (`0x18197a65`); `Alice`
  -> ID `0x178ebc47` (same CRC formula). The ID formula is
  `0x10000000 | (CRC32-IEEE(lowercase(trim(name))) & 0x0FFFFFFF)`
  (`internal/accounts/registry.go:38-41`).

---

## 3. Lobby Replays tab wire requirements

`internal/lobby/handlers/replays.go` header comment (lines 25-40) and builders:

- Login sends `51804` roots: for every region 0..8 and root 0..8, the root URL
  `http://127.0.0.1:13728/` (or `--replays-url`), via `withReplayLists`
  (`replays.go:449-490, 338-349`; root constructed in `app/replays.go:35-45`).
- For each `Entry` from `Recent(account)` the server sends before `51807`:
  - **`51800` row** built by `replayRowOf` (`replays.go:234-287`): M96 summary at `+0x78`
    (`matchSummary`, `replays.go:212-232`): match UUID (`+0x0`), map (`+0x10`), card
    (`+0x18`), mode (`+0x20`), duration ms (`+0x28`), end Unix (`+0x30`), seconds
    (`+0x38`), viewer team (`+0x3C`, from the players match), outcome (`+0x40`: 1 win, 2
    loss, 3 draw, 0 none via `viewerOutcome`, `replays.go:192-210`), branch 358, build
    104319, `+0x59` ffa; player cards at `+0xD8` (account/hero/team; own account gets the
    viewer's own profile card, unknown peers fall back to the entry's `name` card), `+0xF0`
    "match still open to endorse" false when not the live finished match.
  - **`51802` record** R312 via `replayRecordOf` (`replays.go:165-180`): K128 key
    (`replayKey`, `replays.go:124-129`: build 104319, root 0, format 1, flags 1, 32 zero
    bytes, base path `r/<m0:016x>-<m1:016x>/`, link code), players at `+0x80` (`{account
    id16, hero id16, team, team, 0}`), match UUID at `+0x98`, team results at `+0xE8`
    (`teamResults` from `winner` and each player's `team`: 3 win / 1 loss / 2 tie / 4
    incomplete; `replays.go:131-156`), InstanceType at `+0x100` (`instanceOf`: 0->1), branch
    at `+0x104`, build at `+0x108`, code at `+0x110`, map/mode/card/start/length/start/
    length/0 at `+0xA8..+0xE0`.
  - **`51807`** saved list contains only entries the account pinned `{uuid, expiry}`
    (`savedList`, `replays.go:378-390`); an imported replay does not need to be pinned to
    have a 51800 row.
- `51810` notes, `51812` imported codes, `51817` shared codes follow (`replays.go:426-447`).
- 51900/51902 refresh requests send any new `Recent` rows (`replays.go:503-559`).
- Training entries (`e.Training()`) are sent only as 51802 records after the saved list,
  never as a 51800 row (`rowsOf`, `replays.go:392-424`).
- Share/Pin/Unpin/Import handlers (`replayshare.go:53-136, 140-176`) rely on the same
  `Has`/`Imported`/`Pinned` rules.

Because the importer attaches the local account with `team: 1`, `winner: -1` gives team
result "Incomplete" (row still viewable); `--winner 1` gives Win, `--winner 2` Loss,
`--winner 0` Tie.

---

## 4. How VIEW plays the imported `.prp` (and the one real caveat)

- VIEW requests `<51804 root>r/<m0:016x>-<m1:016x>/manifest.json` and then `<chunk hash>`
  from the server's View route (`internal/replays/http.go:43-49, 108-198`;
  `internal/replays/stream.go:6-18`).
- `Store.Handler` looks up the entry by match (`http.go:203-207`), reads `store.Path(e)`
  (`http.go:242-273`), and calls `BuildStream(file, match)` (`stream.go:196-210`). It parses
  the reel (`readReel`, `stream.go:115-154`):
  - requires `len >= 0xa9`, magic `prp\x09`, header flags byte `+0x48` without bit 0
    (compressed body rejected), optional section flag bit 1 (`0x02`: `[u32 len][len bytes]`
    skipped), 20-byte frame headers (`snapshot bit 31 | frame no`, tick, payload len <=
    `0x40000-20`, records, step f32), first frame must be a snapshot;
  - **`firstPlayerKeyframe`** (`stream.go:156-175`) picks the first snapshot after frame 0
    whose `records` count exceeds frame 0's, and `renumber(frames[firstPlayerKeyframe:])`
    renumbers from 1 and starts time at 0;
  - chunks (`cutChunks`, `stream.go:212-246`) start at a snapshot and hold >= 10 s; each is
    one raw-block zstd frame of frame records; `manifest.json` v1 is written by hand
    (`stream.go:305-341`) with header fields from the file (map/mode low 32 bits, flags
    with section bit cleared, build filled 104319 if 0) and `instance_id` from the entry's
    match.
  - Caches up to 8 streams / 512 MB, 2 builds at once (`http.go:35-41, 242-273`).
- The sidecar `manifest.json` from the capture is **not used** by OpenWatch; it rebuilds
  its own manifest and zstd chunks from the `.prp`.

### Measured `firstPlayerKeyframe` caveat (**CONFIRMED** offline)

| File | Header/frames | Frame 0 snapshot `records` | First later snapshot with more | Effect on served stream |
|---|---|---|---|---|
| `ReplayArchive\4cdf...\replay.prp` (1,832,830 B, flags `0x00`, assembled from manifest chunks 0-6 + terminator, 4475 frames, 70 snapshots, 70.56 s) | as captured | 463 (hero select/pre-body) | index **127** (frame 128, tick 1644802, records 464) -> +2.016 s | Skips pre-body 2.016 s; serves 4348 frames / **7 chunks / 68.544 s** (desirable) |
| Synthesized already-trimmed + `0x02` section capture (1,779,533 B, frames 128..4474 renumbered, 4347 frames, 68.544 s, starts at first body snapshot with 464 records) | section 40 B, flags `0x02` | 464 (already has body) | index **256** (original snapshot 384, records 465) -> +4.032 s | OpenWatch trims **another 4.032 s**; serves 4091 frames / 7 chunks / **64.512 s** |

So: a capture that still begins before the first player body (like the ReplayArchive
`.prp`) works as intended. A capture that an assembler already trimmed to the first
player-body snapshot and renumbered from 1 can lose its leading seconds whenever a later
snapshot has more records (new bodies/entities appear). OpenWatch cannot be told the file
is already trimmed; `BuildStream` always applies the heuristic. The native importer prints
a `note:` for every file whose `firstPlayerKeyframe > 0`; it does not alter the file.
Options if this matters:

1. assemble the `.prp` from the original manifest chunks without pre-trimming (the
   heuristic then removes only the pre-body hero-select part), or
2. accept the leading loss, or
3. make OpenWatch's `firstPlayerKeyframe` return 0 when the file is already known to be
   trimmed (e.g. section flag `0x02` with header times from the stream), or add an `Entry`
   field/import option. Do not fake frame `records` counts in the `.prp`: the client uses
   them to parse payloads.

---

## 5. Native importer (`iris.exe --import`)

Implementation: `src\launcher\import.cpp` (`run_import_native`), in-process, no child
process. It reads the `.prp` (never modifies it) and updates the store under
`<state>\local\replays`.

### 5.1 Options

| Option | Default | Meaning |
|---|---|---|
| `<file.prp>` after `--import` | required | Source `.prp`; copied, never moved. |
| `--state-dir DIR` | `<base>\state` | State folder; store is `<state>\local\replays`. |
| `--account NAME` | `config.account` (default `Player`) | Local OpenWatch login to attach the replay to. Pass an empty value only if you want the fallback chain (below). |
| `--account-id N` | derived | Override numeric ID (decimal or `0x...`, non-zero uint64). |
| `--name NAME` | profile `player_name` or login | Display name in `players[0].name`. |
| `--match lo-hi` | header `0x38..0x47` | `<16 hex>-<16 hex>` (optional `r/` prefix / trailing slash accepted). Only for zero header instance ID; mismatch with a non-zero header is an error. |
| `--instance N` | `2` (Custom Game) | 1, 2, 7, 9 or 11. |
| `--team N` | `1` | 1 or 2. |
| `--winner N` | `-1` | -1, 0, 1 or 2. |
| `--when ISO` | now UTC | Sets `end` (ISO-8601 date/time, optional seconds/fraction, `Z` or `+/-HH:MM` offset); `start = end - seconds`; summary expiry `end + 1 year`. |
| `--replace` | off | Replace an existing entry with the same match id (removes old unreferenced store file after index swap). |
| `--dry-run` | off | Validate + print planned entry; no writes, no directory creation. |
| `--allow-running` | off | Continue despite `<state>\local\admin.json` (restart required afterwards). |
| `--allow-training` | off | Import Practice Range/Tutorial mode anyway (will likely stay hidden). |

Invalid ranges (`--instance`, `--team`, `--winner`), unreadable files, bad `--match` or
`--when`, malformed `index.json` etc. exit 2.

### 5.2 Behaviour

1. **Parse `.prp`** (`read_reel`, mirrors OpenWatch `readReel` / `firstPlayerKeyframe` /
   `cutChunks`): requires size >= `0xa9`, magic `prp\x09`, rejects compressed-body flag
   (bit 0), skips a valid optional section (`0x02` flag, `[u32 len][len bytes]`), parses
   20-byte frame headers (`payload_len <= 0x40000-20`, first frame must be a snapshot),
   extracts match UUID, map/mode GUIDs, build/tick/step, duration (sum of frame `step`,
   fallback `stepMS/1000` or 1.0), snapshot count, and the `BuildStream` preview (first
   player keyframe, skipped time, served chunks/frames/seconds). A nearby sidecar
   (`manifest.json` or `<stem>.manifest.json` in the same folder) is inspected only to
   print a note when unreadable or when its `header.instance_id` disagrees with the `.prp`
   header; the `.prp` header always wins.
2. **Validate match id**: if header `instance_id` is zero, `--match` is required; if
   non-zero and `--match` is given, it must match. Output uses `<m0:016x>-<m1:016x>`.
3. **Reject training modes**: mode GUIDs `0x0230000000000018` (Practice Range) and
   `0x0230000000000019` (Tutorial) fail unless `--allow-training`; with it, a note warns the
   row will likely stay hidden (`handlers/replays.go:577-580`, `store.go:448-465`).
4. **Note the trim preview** when `firstPlayerKeyframe > 0` (Section 4).
5. **Resolve the account**:
   - login: `--account` if non-empty, else `<state>\default_account.txt`, else
     `<state>\profiles\*.json` (prefer `Player.json`, else the only profile, else newest by
     mtime with a note), else `Player` with a note. (The CLI and GUI pass
     `config.account`, which defaults to `Player`, so the fallback chain is normally reached
     only when the config value is empty or a caller passes empty.)
   - display name: `--name`, else profile `player_name`, else the login.
   - ID: `--account-id` (decimal or `0x...`) else
     `0x10000000 | (CRC32-IEEE(lowercase(trim(login))) & 0x0FFFFFFF)`; non-ASCII logins get
     a note suggesting `--account-id` if the account does not see the replay.
6. **Check running marker**: if `<state>\local\admin.json` exists, refuse with exit 3
   unless `--allow-running`; with it, add a warning note to restart the server after
   importing.
7. **Load `index.json`**: missing file = empty store; malformed JSON, non-object top level,
   or non-array `replays` (unless absent/null) fails with exit 2 and leaves the file
   untouched. Existing entries and extra top-level keys are preserved. Duplicate match id
   fails with exit 2 unless `--replace` (message names the old file).
8. **Plan the entry**: random file name = 32 lowercase hex + `.prp` (128 random bits,
   avoids names used by entries and existing files in the store), `bytes` = source size,
   `map`/`mode`/`instance`/`start`/`end`/`seconds`/`winner`/`players` as above. `--dry-run`
   prints the summary + `index entry (planned, not written):` + JSON + `dry-run: no files
   were written`, exit 0, no directories created.
9. **Copy** the `.prp` to `<replays>\<32hex>.prp.tmp`, `FlushFileBuffers`, verify byte
   count, then `MoveFileExW(MOVEFILE_REPLACE_EXISTING|MOVEFILE_WRITE_THROUGH)` to
   `<32hex>.prp` (I/O failure exits 1).
10. **Write the index atomically**: re-check that `index.json` did not change on disk since
    load (if it did -- is a server running? -- fail with exit 2 and delete the copied file);
    back up an existing `index.json` to `index.json.bak-<YYYYMMDDTHHMMSSZ>` (with `-n` on
    name collision, fsynced, ignored by OpenWatch cleanup); write `index.json.tmp`, fsync,
    atomic replace. Any failure after copying removes the copied `.prp`.
11. **`--replace` cleanup**: after a successful index swap, delete old files referenced only
    by the replaced entry when their name matches `32hex.prp`.
12. **Summary**: prints `replay:`, `header:`, `stream:`, `account:`, `winner=... instance=...
    team=...`, `state:`, `store:`, any `note:`, then `copied:`, `index: ... (new)` or
    `(backup: ...)`, optional `removed old replaced file(s):`, the `index entry:` JSON, and
    `done:` hint. CLI wraps it with `[import] importer: built-in importer` and
    `[import] exit=N ok=true/false`.

### 5.3 GUI behaviour

In 1.5.0 the Replay Library drives the same importer automatically: complete library
demos are synced into the offline store before **Play Offline** starts and after
add/harvest while the server is stopped, and **Replays → Settings → Sync Library to
Offline Game Now** runs the sync on demand (all refused/queued while `openwatch.exe` is
running; partial replays are skipped, exit 2). Existing store entries that are not in the
library are preserved; an entry counts as already present (no-op) only when its store file
passes health validation (valid `32hex.prp` name, exists, non-empty, size matches entry
`bytes`); otherwise it is re-imported with `replace=true` for that match and reported
`repaired` (`SyncOfflineResult.repaired`/`repaired_matches`, logged `repaired=`/
`repaired_ids=`). Zero-ID headers pass the match id to the importer. The importer is given
`state_dir = <base>\state` (paths from `runtime_paths`), `account = config.account`, and
`allow_running = true` only because the sync path first verified no `openwatch.exe`
process is running (so any `admin.json` is stale); CLI import paths require explicit
`--allow-running`/`--server-stopped` for a known-stale `admin.json`. A stale
marker is also surfaced in Settings with a warning and **Clear Stale Marker…**
(`--clear-stale-marker [--state-dir DIR] [--json]`): clearing moves
`state\local\admin.json` to `admin.json.stale-<unix>` (reversible), auto-retries sync,
and refuses (exit 3) if a session appears active. All other options are defaults.
Launcher selftest verification (v1.5.0, 197/197 clean, isolated temp homes with injected
OpenWatch probe doubles) preserves the health-validation cases: a truncated store copy is
not counted present, sync reports `added=1 repaired=1 already=1 failed=0`, a second sync
is a no-op, a missing store file is re-added as repaired, and deleting a library demo
removes an unhealthy matching index entry/file while preserving unrelated entries.
v1.5.0 adds staged import review before library copy/commit: preflight statuses Ready /
In library (skip) / Batch duplicate / Conflict / Partial / Invalid, per-row include,
editable Name/Date (validated, source untouched), Select All/Remove/reselect, recursive
scan checkbox (default off), strict itemized commit summary and Retry Failed for
missing/changed sources; auto-sync runs only after clean completion, and a failed/cancelled
import does not hide its failure behind sync. Creator metadata (`user_tags`, `notes`,
`rating`, `collection`) is preserved in `meta.json` and across import/export/CLI views;
inline/batch/staged name-date edits update the same fields consistently in Library rows,
Details, CLI JSON and Export Bundles. Malformed library `meta.json` preservation/repair
(`--repair-replay-meta`) is covered in `docs\LIBRARY.md`.
Errors are shown in the status/dialog with the native error text; success shows the
output tail (up to 1800 chars) and a stale-`admin.json` note when applicable. There are
no Add/Remove Offline Game buttons in the UI; the CLI retains `--add-to-offline <match>
[--state-dir DIR] [--account NAME] [--allow-running] [--replace] [--json]`,
`--add-demo ... --import` (exit 4 if library add succeeded but import failed), and
`--remove-from-offline <match> [--state-dir DIR] [--allow-running] [--json]` (removes all
index entries for the exact `<16hex>-<16hex>` match id + its unreferenced store `.prp`
copies; index backup kept; library copy kept; exit 3 when `local\admin.json` exists
without `--allow-running`; exit 2 when not in the store). **Delete Library Copy** uses the
same remove path for complete entries when the server is stopped (otherwise asks to
close Play Offline); **Delete Partial** keeps the complete sibling. Library demos are
tagged `IMPORTED` / `LIVE + IMPORTED` (old names `OFFLINE` / `LIVE + OFFLINE` are
historical); the importer/offline-store format itself is unchanged, while library
metadata gains the 1.4.1 reversible map/mode migration (`legacy_map`/`legacy_mode`, see
`docs\LIBRARY.md`), v1.4.2 malformed-metadata preservation/repair and offline-store health
validation, v1.5.0 optional creator metadata and staged-import consistency, and neutral
`iris` runtime naming.

### 5.4 Exit codes

| code | meaning |
|---:|---|
| 0 | imported (or dry-run validated) |
| 1 | I/O failure (cannot create store folder, copy/write failure) |
| 2 | validation error (bad options/`.prp`/match/`--when`, training mode without override, malformed/changed `index.json`, duplicate without `--replace`, missing file) |
| 3 | `<state>\local\admin.json` exists without `--allow-running` |

### 5.5 Running vs stopped server

- **Stopped** (no `<state>\local\admin.json`): safe; next server start reads the new index,
  keeps the named file, and the Replays tab lists it. The server process must be restarted
  after any import.
- **Running**: the importer detects `local\admin.json` and refuses (exit 3). Editing
  `index.json` under a running server is unsafe: the store keeps entries in memory and
  `Flush` rewrites `index.json` from memory on the next change (match end, share/pin/unpin/
  note), which would erase the external entry; the running server also never sees the new
  entry until restart, and after the erased index the next `Open` would delete the
  now-unreferenced `.prp` as a stray file. `--allow-running` exists only for a stale
  `admin.json` after a crash; it cannot make a running server see the entry.

---

## 6. Alternatives for playing an arbitrary local `.prp`

1. **Store import (this importer) -- most robust for local/offline Career > Replays.** No
   game memory writes, no injection, no game binary dependence; uses OpenWatch's native
   list + View route. Costs: server must be stopped during import and restarted; `.prp`
   must pass `readReel`/`BuildStream` and the `firstPlayerKeyframe` caveat above; consumes
   one of the account's 10 recent slots (and older unpinned entries can be pruned on the
   next match end once >10 or over the cap). **CONFIRMED** by actual
   `replays.Open`/`Recent`/`BuildStream`/`Handler` tests on temp state (Section 7).
2. **`openwatch play --game-arg=--replayFile=<abs path>` -- no store edits, launch-time
   local load.** `play` accepts repeatable `--game-arg` (`cmd/openwatch/play.go:67, 136,
   150, 248`; `join` also has it: `join.go:82, 135, 267`) and appends `Extra` to the game's
   command line (`internal/launcher/launch.go:43, 56-73`). The client parses
   `--replayFile=<path>` at startup (`--replayViewerMode` is best omitted); this path was
   PROPOSED and is UNVERIFIED end-to-end for auto-entering the viewer. Wrapper:
   `openwatch play --game-arg="--replayFile=C:\...\file.prp"` (repeatable; keep path ASCII
   <256 chars). No Career row; only the launched game plays the file.
3. **Direct `<game executable> --BNetServer=... --replayFile=...` outside `play`** -- same client
   path as (2) but loses OpenWatch's DLL/allow-list/account registration; not recommended.
4. **Data-only in-session trigger (external DLL injection)** -- writes the local path into
   the game's `replayFile` buffer and clears the controller's one-shot consumed byte; most
   brittle (DLL injection, hard-coded RVAs for build 1.74, must re-derive PID/base per
   launch, no Replays row, not a stable product path). Not part of iris.
5. **Not viable without OpenWatch/game changes:** seeding the client's mode-5 cache under
   `%LOCALAPPDATA%\Blizzard Entertainment\Overwatch\104319\ReplayStreaming\` or editing
   lobby 51804 roots -- a normal Career Profile click builds a mode-2 HTTP request
   hard-coded in the client. OpenWatch has **no** replay import/play CLI command
   (`cmd/openwatch/main.go:20-36`: play, serve, host, join, admin, friend-bot, account,
   addons, client, data, policy, license, version); `serve`/`host` only expose
   `--replays-port`, `--no-replays`, `--replays-scheme`, `--replays-url`, `--replays-mb`
   (`cmd/openwatch/serve.go:88-92`).

---

## 7. Tests performed and results

Native importer on `bin\iris.exe` (2026-12-31 baseline run, temp `IRIS_HOME`,
fixture `ReplayArchive\4cdfed7278cb1579-03f5972c82366131\replay.prp`; the importer format
is unchanged through v1.5.0, whose isolated fixtures also cover store health validation/
re-import, staged import review/preflight/source-untouched commit, creator metadata
roundtrip, stale-marker recovery and install/upgrade/uninstall fixture preservation with
custom-install config placement) -- **CONFIRMED**:

- `--dry-run`: exit 0; summary shows `frames=4475, snapshots=70, duration=70.560 s,
  flags=0x00`, match `4cdfed72...6131`, `stream: BuildStream serves from frame index 127 ->
  4348 frames, 7 chunks, 68.544 s`, account `Player` `404322917`, planned entry printed;
  no store files created.
- Real import: exit 0; `copied: ...\local\replays\<32hex>.prp` (1,832,830 bytes),
  `index: ...\index.json (new)`, entry matches Section 2.3.
- Duplicate import without `--replace`: exit 2, `the store already has an entry for match
  4cdfed7278cb1579-03f5972c82366131 (file ...); pass --replace to replace it`; index
  untouched.
- `--replace --winner 1`: exit 0, new random file, `index.json` backed up to
  `index.json.bak-20261231T225245Z`, old unreferenced file removed; store contains the new
  `.prp`, `index.json`, and the backup.
- Current-build source review covers the remaining validation branches (bad magic/flags/
  frames, zero/mismatched `--match`, training rejection/`--allow-training`, malformed
  index, `admin.json` exit 3/`--allow-running`, account fallbacks, `--when`, `--account-id`).

OpenWatch store behavior (offline Go probe on a temp state against the `vendor\openwatch`
source) -- **CONFIRMED**:

- Fresh temp state imported with an equivalent index entry: stray `.prp` placed in the store
  was removed by `Open`; imported entry survived (`Usage` count 1, bytes 1,832,830);
  `Recent(404322917)` returned the entry with decoded fields (`Winner:-1 Instance:2
  Players:[{Account:404322917 Name:Player Team:1}]`); `BuildStream` returned 7 chunks;
  manifest parsed (`version 1`, `build 104319`, `flags 0`, last chunk end ~68.5 s);
  `httptest` over `store.Handler()` returned 200 for `manifest.json` matching
  `st.Manifest` and 200 + matching SHA-256 for a chunk.
- Empty-players entry (valid file): survives `Open`, `All()` contains it, `Recent(account)`
  is empty.
- Minimal entry (`match`, `file`, `bytes`, `players` only): opens, listed, zero-valued
  fields, `BuildStream` works.
- Non-random file name (`notrandom.prp`): entry dropped at `Open` and file removed.
- Seeded-state run: count 2, `Recent(account)` returned only the imported entry, existing
  entry preserved, same BuildStream/HTTP results.

**Not tested (UNVERIFIED):** actual in-game playback of an imported replay end-to-end;
`--replayFile` launch arg through OpenWatch `play` in a live session; non-ASCII account
names' ID matching Go's `strings.ToLower`; behavior with >10 imports per account under
retention; GUI import click against a real store in this pass.

---

## 8. Risks and caveats

- **Server must be stopped** for import (Section 5.5). Restart afterwards; a running server
  never reloads `index.json`.
- **Malformed `index.json`** prevents the OpenWatch server from starting (`store.go:153-155`);
  the importer refuses to write one and backs up the previous file before replacing.
- **Stray `.prp` without index entry is deleted at startup** (`store.go:185-201`); import
  is file-first then atomic index, and removes the copied file on index failure.
- **Retention:** importing more than 10 non-training replays for one account (or exceeding
  `--replays-mb`, default 1024 MB) means older unpinned entries are dropped at the next
  `store.File`/pin-expiry prune (`store.go:312-364`). `--replays-mb` is only a flag of
  `serve`/`host`; `play` uses the 1024 MB default.
- **`bytes` exactness:** the store drops entries whose file size differs from `bytes`; do
  not edit the copied file after import.
- **`firstPlayerKeyframe` re-trim:** already-trimmed captures can lose leading seconds
  (Section 4, measured 4.032 s on the fixture when pre-trimmed). Prefer assembling from the
  original manifest without pre-trimming, or coordinate an OpenWatch-side change.
- **Training modes** cannot be shown as recent rows (`handlers/replays.go:577-580`;
  `store.go:448-465`); importer refuses unless `--allow-training`.
- **Capture validity vs client build:** `BuildStream` fills build 104319 when the header
  build is 0; the manifest's `instance_id` is always the entry's match. A `.prp` whose
  header map/mode/records are from a different game build may still fail inside the client
  (`Replay contains incompatible assets` etc.); not testable offline here.
- **Sidecar manifest ignored:** only the `.prp` bytes matter; a missing/other manifest
  sidecar does not affect import (importer only notes sidecar match mismatch).

---

## 9. File reference index (OpenWatch v1.0.8 paths relative to `vendor\openwatch`)

- Store/schema: `internal/replays/store.go:52-112` (Player/Entry/index), `132-208` (Open/
  cleanup), `221-238` (file naming), `246-277` (File), `312-379` (retention/sort), `390-438`
  (Run/Flush), `448-465` (Recent), `528-603` (Share/Pin), `636-654` (pin expiry).
- View route/stream: `internal/replays/http.go:24-52, 108-273`;
  `internal/replays/stream.go:6-88, 115-175, 177-246, 305-341`.
- Lobby Replays tab: `internal/lobby/handlers/replays.go:25-103, 111-287, 338-490,
  503-559, 563-655`; `internal/lobby/handlers/replayshare.go:53-136, 140-176`.
- App wiring: `internal/app/replays.go:26-142`; `internal/app/serve.go:169-174, 256-263,
  306, 338-345`; `internal/app/game.go:265-266`; `internal/app/app.go:137-158, 232-245`;
  `internal/paths/paths.go:15-18, 60-112`; `cmd/openwatch/play.go:42-73, 109-265, 332`;
  `cmd/openwatch/serve.go:88-92`; `cmd/openwatch/main.go:20-36`; `cmd/openwatch/join.go:82,
  135, 267`; `internal/launcher/launch.go:43, 56-73`.
- Accounts: `internal/accounts/registry.go:30-41, 184-197, 390-403`;
  `internal/accounts/profile.go:57-60`.
- Match recording: `internal/game/match/replay.go:14-52, 145-217`;
  `internal/game/match/load.go:219`; `internal/game/match/history.go:123-126`;
  `internal/game/reel/replay.go:215-216, 430-557, 580-649, 742-799`;
  `internal/game/reel/file.go:25-43, 169-196`; `internal/gamehost/types.go:724-753`;
  `internal/game/bodyscript/settings.go:34, 195`; `docs/DESIGN.md:307-395`.
- Admin/running marker: `internal/admin/admin.go:24-25`;
  `internal/admin/server.go:128-152`.
- iris native importer: `src\launcher\import.cpp` (`read_reel`, `resolve_account`,
  `load_index`, `write_index_atomic`, `run_import_native`), `src\launcher\main.cpp`
  (`cli_import`), `src\launcher\gui.cpp` (`on_import_clicked`, `start_import_worker`,
  `on_worker_done`).
