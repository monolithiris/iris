
![iris](assets/Iris-GitHub.png)

# iris

**iris** is a standalone, purple-themed launcher built on [OpenWatch](https://git.bore.rip/OpenWatch/OpenWatch) for **Overwatch 1.74**. Play offline or custom games with bots, capture and harvest replays from live OpenWatch servers, and manage, import, and share your replays in one small app.

## What you need

- [ ] Windows 10 or 11 (64-bit)
- [ ] Overwatch 1.74 installed
- [ ] One download: `iris-Setup-<version>.exe` from **Releases**

No Python, Go, Git, Visual Studio, or separate OpenWatch build is required. Release notes are on the [Releases](../../releases) page. Current version: **1.5.0**.

## 📥 Install

### Option A: Installer (recommended)

1. Download `iris-Setup-<version>.exe` from the [Releases](../../releases) page and run it — per-user, no admin needed. Default folder: `Documents\Overwatch\iris` (changeable).
2. Launch **iris** from the Start Menu, the optional Desktop shortcut, or the install folder.
3. On the **Play** tab, click **Play Offline**.
4. First run only: wait while iris builds the game data cache from your Overwatch install (a few minutes, about 1 GB).
5. Press **Insert** in game to open or close the editor overlay.

### Option B: Portable zip

- [ ] Download `iris-Portable-<version>.zip` from [Releases](../../releases)
- [ ] Unzip it anywhere and run `iris.exe`

Same app and features. Saves/config default to `Documents\Overwatch\iris`; set `IRIS_HOME` to keep everything next to the exe, or keep a `config.json` next to `iris.exe` (used when no home override is set). Use this if the installer gives you trouble.

### Silent install (optional)

```powershell
iris-Setup-<version>.exe /VERYSILENT /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"
```

`/GAMEEXE=` only writes `game_path` into `config.json` when no config exists yet; an existing config is never overwritten. The config lands at `<install dir>\config.json` beside `iris.exe` (including custom `/DIR=` installs) and is read when no `IRIS_HOME` override is set.

### Is this safe for my Overwatch install?

Yes. iris lives in its own folder (`Documents\Overwatch\iris`) and does not touch, patch, or replace your Overwatch install or any other OpenWatch launcher. Uninstalling removes only the app files; your replays, config, and state are kept.

## 🧭 Quick tour (3 tabs)

| Tab | What it's for |
| --- | --- |
| **Play** | Play offline with bots and custom games |
| **Live Game** | Find and harvest replays from live OpenWatch servers |
| **Replays** | Your Replay Library: view, add, export, delete; Settings for automation & tools |

## 🎮 Play Offline

- **Play** tab → **Play Offline** starts the bundled OpenWatch server and your game on their own ports.
- Custom games, bots, and automatic match recording.
- The editor overlay is auto-injected for Play Offline only. Press **Insert** in game for the menu.
- Stop everything with **Stop OpenWatch Server**, or close the launcher.

## 🎥 In-game overlay

Press **Insert** in game to open the editor panel; **F1** hides/shows the whole overlay. The panel has five top tabs:

| Tab | What's inside |
| --- | --- |
| **REPLAYS** | Demo library picker (also lists your iris library demos as `[Iris] <name>`) |
| **CAMERA** | Camera mode, FOV slider (10–180°), roll, keyframes/dolly path, per-keyframe **Influence** |
| **VISUALS** | Collapsible ReShade-style effect groups, Looks presets, LOG MODE |
| **WORLD** | Map lighting controls: sun, ambient/sky colour, lighting/exposure, fog |
| **RECORD** | Recording and capture options |

Handy keys:

- **H** hides/shows the bottom seek/timeline bar; transport keys keep working while hidden.
- **Space** play/pause, **K** add keyframe, **L** clear, **J** dolly play, **1–4** camera modes.
- **F1** hides/shows the whole overlay; **Insert** opens/closes the editor panel.

**Camera tab**

- **FOV** ranges from 10° to 180° for the live camera and per-keyframe values.
- **Influence** (selected keyframe, 25–200%, default **125%**): higher holds/turns tighter around the keyframe with less overshoot; lower gives a looser, wider curve; **100%** is the original behaviour.
- When a Dolly finishes it pauses at the last node and **releases the pose**, returning to the normal player camera so your hero and weapon are visible. To keep the old pinned last-pose view, enable **Preferences → Hold last pose after Dolly completes** (off by default).

**Visuals tab**

- Effect groups (**Post-processing**, **SSAO**, **SSR / Ray Tracing**, **Depth of Field**) are collapsible, and each header checkbox stays visible and clickable when collapsed. **Looks / Visual Presets** and **Engine render options** are collapsible too; per-value `x` resets and `looks.json` still work.
- **LOG MODE (flat log-like)** in Looks / Visual Presets: session-only toggle that snapshots your current post settings, enables Post-processing, and applies a flat LOG-like grade (exposure 0.35 EV, contrast 0.72, saturation 0.55, temperature -0.08, tint 0.04, shadows 0.18, highlights -0.22, sharpen/vignette/grain/CA 0). Sliders stay tweakable; unchecking restores the exact previous post settings including `post_enabled`. Loading a look, **Default**, **Reset All**, **Reset Post**, or switching preset clears the Log Mode flag without restoring the snapshot; `looks.json` stores the values normally. It is a stylized grade on the 8-bit SDR backbuffer, not true log dynamic range.
- **SSAO → Protect bright FX from AO** (on by default): keeps muzzle flashes and bright gun glows from being darkened by overlay AO; turn it off for the old AO look.
- **Autofocus** (inside Depth of Field): **Show autofocus point** draws a ring + center dot at the AF point; adjust **Auto-focus point X/Y**, **AF circle radius**, **Focus change time (s)**, **Natural refocus**, and **Autofocus exaggeration** (0-100%: 0% steady, 30% default, 100% exaggerated hunting). Autofocus and film-grain procedural timing follow replay time and a fixed seed, so paused frames freeze, jumps/restarts reproduce the same look, and 30/60/120 fps or slower/faster playback match at the same replay timestamp. Overlay preferences (section open states, UI/camera/capture settings) persist in `settings.json`; map-specific WORLD values are not saved.

**WORLD tab (`WORLD / Environment`)**

- OW 1.74 has no weather table; the WORLD tab exposes confirmed map lighting controls: **Sun** (rotation/elevation deltas and **Reset Sun**), **Sky / Ambient colour** (RGB 0-8), **Lighting / Exposure** (behavioural sliders: Exposure / lighting A/B, Brightness, Exposure boost, Tone bias, Shade / tint A/B), **Fog** (Fog enabled, Compute fog, Local fog detail 1-4, **Reset Fog**) and **Reset World**. Shared fog settings have a single writer so WORLD never overwrites your Visuals fog settings, and **Reset World** keeps independently configured Visuals fog. Map-specific WORLD values are deliberately not persisted across restarts.
- The WORLD header shows a short status (attached with scan time, not attached, or applying fields). It attaches in the background when a replay loads. Every change restores automatically when the overlay hides or the replay exits; lighting takes about 1–2 seconds to settle.

## 📡 Live Game (replays from live servers)

1. Play on an OpenWatch server as usual.
2. In game, open **Career → Replays** so the match row loads (pressing **Share** is optional).
3. In iris: **Live Game** tab → **Scan Live Game**. The scan is read-only and only runs when you click it or enter the tab; no background scanning while you play.
4. Pick a replay → **Harvest Replay**.

Every chunk must download and verify. If anything fails or you cancel, iris deletes the temp/partial files and shows a clear error.

> ⚠️ **Inject iris Full Suite (Live Game)** is experimental and unsupported. It may crash or destabilize the game and may trigger false-positive anti-cheat, automated bans, or server-rule violations. Use only on your own account and at your own risk — prefer Play Offline. You must tick the risk checkbox and click **Inject Anyway**; Cancel/Esc does nothing.

Share codes only work on the **same server**; iris cannot look them up across servers.

## 📚 Replay Library (Replays tab)

The **Replays** tab has two sub-tabs: **Library** and **Settings**. Each demo lives in its own folder `data\replays\<match-id>\` (`replay.prp` + `meta.json` + `manifest.json` when available + optional `raw\`); partials use `replay.partial.prp` / `meta.partial.json` and never overwrite the complete replay. Old flat files auto-upgrade on first scan, with conflicts left in place and logged.

| Tag | Color | Meaning |
| --- | --- | --- |
| `LIVE` | Purple | Live server only (a live-only row is a preview until you **Harvest Replay**) |
| `IMPORTED` | Green | Saved locally in your iris library — usable offline (includes `PARTIAL`/`EXPIRED`) |
| `LIVE + IMPORTED` | Purple + Green | Saved in your library and the live server link still works |
| `PARTIAL` | Warning | Incomplete capture (read-only; your complete copy is safe) |
| `EXPIRED` | Warning | Live link is gone (404 on **Check Live**) |

The Library toolbar has a **search** box (also **Ctrl+F**) matching names, match IDs, maps/modes, tags, notes, ratings, collections, source and dates; **filter chips** with live counts (**All**, **Live**, **Imported**, **Live+Imported**, **Partial**, **Expired**); a **Sort** menu (Date newest/oldest, Name A-Z/Z-A, Duration, Size, Recently modified); and **Add Demo**. Map and mode names are shown reliably with their IDs (e.g. `Temple of Anubis (91) · Mode: Assault (20)`), with a built-in fallback if the catalog file is unavailable. Drag the splitter between the list and Details to resize them. An optional **Date line** shows each row's date/duration (and compact `#tag` chips). Empty searches/filters explain how to clear them. Search text, filter, sort, splitter position, Date line toggle and the last export/import folders are remembered across restarts.

Behind the scenes replays still have three locations (live server, iris library, offline OpenWatch store), but the tags are **LIVE** (live server only), **IMPORTED** (saved in your iris library — usable offline), and **LIVE + IMPORTED** (both). Complete library demos are copied into the Play Offline store automatically, so they appear in **Career → Replays** in game.

**Library actions**

- **Details / rename / change date:** select a row, edit **Name** or **Date** in the Details pane → **Save Details**. Your draft stays bound to that replay across automatic refreshes and background imports; if the replay disappears, the draft is kept and the conflict is explained instead of saving to another row. Renaming without changing the date preserves the replay's exact timestamp seconds. If `meta.json` is unreadable or malformed, its bytes are preserved, Details shows a warning, and **Repair Metadata** (or `--repair-replay-meta`) backs it up before writing valid metadata.
- **Creator metadata:** optional **tags**, **notes**, **rating** (0-5) and **collection** appear in Details and travel with the replay in `meta.json`, the CLI, `--list-replays --json` and Export Bundles. Use **Metadata…** on a single replay or a selection to edit them; clearing a field removes it, and unknown metadata fields are preserved.
- **Multi-select and batch actions:** click rows with **Ctrl** to toggle, **Shift** to select a range, or **Ctrl+A** to select all visible rows; arrow/Home/End/PageUp/PageDown also navigate. The bulk bar shows the selection count and offers **Export…**, **Rename…**, **Date…**, **Metadata…**, **Delete…**, **Check Live** and **Clear**. Export/Rename/Date/Metadata show a preview before applying; hidden selected rows stay selected across searches/filters and are counted and announced in Details. Delete is permanent and cannot be undone.
- **Add Demo…** (or drag/drop a `.prp` or demo folder): stages the selection and opens **Review staged imports** before anything is copied. Each row shows **Ready**, **In library (skip)** (identical), **Batch duplicate**, **Conflict** (same match ID, different content), **Partial** or **Invalid**; you can edit the name/date, include/exclude or remove rows, and use **Include subfolders (recursive scan)** in the Add Demo dialog (default off). **Add Selected** performs a strict commit; source files are never modified. Complete demos then auto-sync to the offline store.
- **Export Bundle…**: creates `<Name>\<Name>.prp` + `meta.json` (including creator metadata) for complete library replays (live-only/partial rows cannot be exported). If the destination already exists, choose **Keep Both** (default, adds ` (2)`, ` (3)`…), **Replace…** (with confirmation), or **Cancel**; bundles are staged and validated before committing, so an existing bundle is never silently overwritten or left half-written. Batch Export lists the target count/destination/bundle names first; **Keep Both & Export** is the safe default.
- **Check Live:** re-checks a live replay (marks it `EXPIRED` if gone; network errors keep the last state).
- **Delete Library Copy:** removes your library copy and its offline-store copy when Play Offline is stopped (otherwise it asks you to close Play Offline first). Deletion is bound to the replay named in the confirmation prompt; imports/drops are blocked while a modal dialog is open, and a replay that changes or disappears before confirmation cancels safely. Partials use **Delete Partial**, which keeps your complete copy.
- **Reveal / Copy Name / Copy Path / Editor / Export Bundle / Metadata / Delete** are available from the Details pane and right-click context menu. **Play in Editor** opens the replay in your editor (configure it under **Settings → Paths & Tools**).
- **Undo / Redo:** **Ctrl+Z** / **Ctrl+Y** (or the toolbar buttons) undo/redo metadata, batch rename/date, repair and inline Name/Date commits during the current session. If a file changed externally, undo refuses safely rather than overwriting it. Undo history is not saved across restarts; deletes, exports, staged imports and settings changes are not undoable.
- **Background jobs:** refresh, staged import, export, delete, metadata/rename/date/repair, sync and Check Live run in the background with progress in the Library footer, cancellation between items (**Esc**) and per-item results. **Retry Failed** appears after a failed/cancelled job and retries only the failed/cancelled items; it stays available after an automatic refresh/sync.

**Settings sub-tab**

- **Automation & Capture:** Auto-harvest local replays, Auto-monitor live capture, Capture Replay, Harvest Local.
- **Paths & Tools:** edit or **Browse…**/**Verify** the game executable and editor paths, **Open Replays Folder**, **Play in Editor**, and **Sync Library to Offline Game Now** (runs the automatic library → Play Offline sync on demand; close Play Offline first).
- **Status & Log:** last harvest/capture/sync results and log paths. The sidebar **Activity** button (with entry count) opens an activity-history drawer with time-stamped job, metadata, undo/redo and path events, plus **Copy All**, **Open Logs** and **Clear**.
- Complete demos sync automatically before **Play Offline** starts and after adding/harvesting while the server is stopped; partials are skipped and store entries outside the library are kept. Training/Practice Range entries are still refused by the offline store importer (a pre-existing OpenWatch rule, surfaced as a warning).
- **Shortcuts:** **Ctrl+F** search, **F2** rename (single row or batch rename for a selection), **Delete** deletion request, **F5** refresh, **Ctrl+A** select all visible rows, **Esc** closes dialogs/cancels a job/clears selection or search, **Enter** commits, **Tab**/**Space** navigate/activate, and **Ctrl+Z**/**Ctrl+Y** undo/redo.

Live-only rows are previews from verified scan results; nothing is saved to disk until **Harvest Replay** succeeds. The overlay's **REPLAYS — Demo Library** list also lists your iris library demos with friendly `[Iris] <name>` labels (read-only scan of the same library; partials skipped).

## FAQ / Troubleshooting

**My replay isn't showing up in game?**
Open **Career → Replays**. Complete library demos sync into the Play Offline store when Play Offline starts; restart Play Offline if it is already running. For live replays, run **Scan Live Game** again.

**The game feels laggy or weird?**
Close the game before updating or changing files. iris only scans game memory when you click **Scan Live Game**.

**My overlay seek bar disappeared?**
Press **H** to bring the bottom seek bar back. Transport hotkeys (Space, arrows, K/L/J) keep working either way.

**Dolly finished and my hero/gun disappeared?**
Dolly now releases its pose on completion and returns to the normal player camera. If **Preferences → Hold last pose after Dolly completes** is enabled, untick it.

**The WORLD tab says "not attached" or sliders are greyed out?**
Give it a second after loading a replay — map lighting scans in the background (~2–3 s). If it still says not attached, the map did not expose the lighting object; changes restore automatically when you hide the overlay or exit the replay.

**Undo or delete questions?**
Undo/redo covers metadata, renames, dates, repair and inline Name/Date edits only during the current session. Deleting a library copy is permanent and is not undoable; the confirmation dialog lists exactly what will be removed.

**Installer didn't work?**
Use the portable zip instead — same app, no installer.

**iris can't find my game?**
It auto-detects `mygame.exe` / `Overwatch.exe`. Otherwise run `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"`.

**Where are my files?**
`Documents\Overwatch\iris`: `config.json`, `state\`, `data\replays\`, `logs\` (override the base with `IRIS_HOME`; a `config.json` next to `iris.exe` is used when no override is set). These are kept across updates and uninstalls. Overlay files (`looks.json`, `settings.json`, logs, streams) live under `Documents\Overwatch\iris` (or `IRIS_HOME`). If Play Offline was closed abruptly and sync or delete reports a stale marker, use **Settings → Clear Stale Marker…** (or `iris.exe --clear-stale-marker`); it moves the stale marker aside without touching an active session. Run `iris.exe --help` or see [docs/LAUNCHER.md](docs/LAUNCHER.md) for the CLI.

## 📖 More docs

| Doc | What's inside |
| --- | --- |
| [docs/INSTALL.md](docs/INSTALL.md) | Full install, portable, build steps, isolation checklist |
| [docs/LIBRARY.md](docs/LIBRARY.md) | Replay Library: tags/colors, details pane, auto-sync, Settings, Add Demo, Export Bundle, CLI, overlay selector |
| [docs/LAUNCHER.md](docs/LAUNCHER.md) | Every tab, button, config key, and CLI flag |
| [docs/OVERLAY.md](docs/OVERLAY.md) | In-game editor overlay: menu, hotkeys, Visuals, LOG MODE, Autofocus, WORLD |
| [docs/REPLAY_IMPORT.md](docs/REPLAY_IMPORT.md) | Offline replay store + importer details |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | How iris works under the hood |
| [docs/PAYLOAD.md](docs/PAYLOAD.md) | What's inside the release payload |

## Built on OpenWatch

iris wraps a vendored, patched **OpenWatch v1.0.8** snapshot (`vendor/openwatch/`) and ships the compiled OpenWatch runtime inside the installer. OpenWatch provides sign-in, lobby, match simulation, the game client DLL, and the replay store/streaming protocol. All OpenWatch source and license notices are included under `vendor/openwatch/` (OpenWatch Snapshot License 1.0; non-commercial).

## Contributors

See [CONTRIBUTORS.md](CONTRIBUTORS.md). Built with contributions from **DeepSeek V4.1 Flash 1214** (OpenRouter model `deepseek/deepseek-v4.1-flash-1214`).

## 📄 License and Notices

- **iris** own code: see [LICENSE](LICENSE) (`src\`, `docs\`, `release\`, overlay).
- **Bundled replay editor overlay** (`overlay\ow2_overlay.dll`) includes **Dear ImGui** (MIT License) and **MinHook / Hacker Disassembler Engine** (BSD 2-Clause); full notices are in `overlay\NOTICE.txt`.
- **Vendored OpenWatch** (`vendor\openwatch\`) is under the **OpenWatch Snapshot License 1.0** — see `vendor/openwatch/LICENSE`, `NOTICE`, and `LICENSES\`. Keep them intact when building or redistributing.
- Overwatch is a trademark of Blizzard Entertainment. This is an independent community tool and is not affiliated with or endorsed by Blizzard.
