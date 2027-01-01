
![iris](assets/Iris-GitHub.png)

# iris

**iris** is a focused, standalone, purple-themed launcher built on [OpenWatch](https://git.bore.rip/OpenWatch/OpenWatch) for **Overwatch 1.74**. Play offline or custom games with bots, harvest replays from live OpenWatch servers, and keep one clear replay library that stays in sync with the offline Career replay store — all in one small app.

Current version: **1.6.0**. Release notes are on the [Releases](../../releases) page.

## What's new in v1.6.0

### A deliberate refinement
iris v1.6.0 returns to a simpler, focused launcher. The extra v1.5.0 layers (search/filter/sort toolbar, multi-select batch panels, staged-import review, creator metadata editors, session undo/redo, activity drawer, map-name catalog and Paths & Tools screen) were intentionally removed to keep replay management reliable and easy to understand. **Nothing in your library is deleted or downgraded:** existing folders, `meta.json` files, unknown metadata fields, captures, exports, settings and OpenWatch profiles remain compatible.

### Unified replay management
- **Launcher and overlay now agree on what replays exist.** Both read the canonical Iris library (`data\replays`) and the Play Offline/Career store (`state\local\replays`) and merge them by match id.
- **Store-only recordings are visible.** Matches recorded by OpenWatch that were never extracted now appear in the launcher as amber **`RECORDED`** rows with read-only details and an **Extract to Library** action.
- **Clear availability answers.** Library rows show **Offline: in Play Offline store** (or not synced / store copy damaged) and **Career: visible** — or why a recording is hidden (not linked to your account, training mode, or older than the newest 10 for that account). Local Play Offline roots are no longer mislabelled `LIVE`.
- **Safer harvests.** Local-store extraction validates the `.prp` header against the store entry, never overwrites a different library copy, and does not add sidecars to identical existing copies.
- **Legacy recordings are recovered.** Unique recordings left in the old `Documents\demos` folders are copied safely into the Iris library on launcher start (originals kept; `downloaded\` mirrors and `exported\` duplicates are skipped).

### Cleaner, more reliable overlay replay library
- The in-game **REPLAYS — Replay Library** panel lists only the canonical Iris library plus healthy store-only recordings (`[Recording] ... — Career only`). Duplicate `Documents\demos` mirrors are gone.
- Each row shows **Offline ready** / **Not synced** / **Career only**. Loading is gated on a healthy Play Offline store entry, so replay-seeking no longer silently falls back to the broken direct-file mode. Not-synced rows explain exactly how to sync them.
- The old overlay Import/Export buttons were removed; manage the library in the iris launcher.
- Mode-3 HTTP loading now works inside the game process (WinHTTP is denied there; iris falls back to a direct loopback probe). Load, playback and dolly seek through the local OpenWatch manifest route were re-verified live.
- The overlay and launcher accept **`Overwatch.exe`** as the game host module alongside the legacy `mygame.exe` name.

## What you need

- [ ] Windows 10 or 11 (64-bit)
- [ ] Overwatch 1.74 installed (build 104319)
- [ ] One download: `iris-Setup-<version>.exe` from **Releases**

No Python, Go, Git, Visual Studio, or separate OpenWatch build is required. The bundled OpenWatch runtime and replay editor overlay are included.

## Install

### Option A: Installer (recommended)

1. Download `iris-Setup-<version>.exe` from the [Releases](../../releases) page and run it — per-user, no admin needed. Default folder: `Documents\Overwatch\iris` (changeable).
2. Launch **iris** from the Start Menu, the optional Desktop shortcut, or the install folder.
3. Your existing game executable is detected automatically (`Overwatch.exe` preferred, `mygame.exe` still accepted). If needed, run `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"`.
4. On the **Play** tab, click **Play Offline**. First run only: wait while iris builds the game data cache from your Overwatch install (a few minutes, about 1 GB).
5. Press **Insert** in game to open or close the editor overlay. The overlay is auto-injected for Play Offline only.

### Option B: Portable zip

- [ ] Download `iris-Portable-<version>.zip` from [Releases](../../releases)
- [ ] Unzip it anywhere and run `iris.exe`

Same app and features. Runtime data defaults to `Documents\Overwatch\iris`; set `IRIS_HOME` to keep everything next to the exe. Use this if the installer gives you trouble.

### Silent install (optional)

```powershell
iris-Setup-<version>.exe /VERYSILENT /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"
```

`/GAMEEXE=` only writes `game_path` into `config.json` when no config exists yet; an existing config is never overwritten. Upgrades keep your config, library, offline store and settings.

### Is this safe for my Overwatch install?

Yes. iris lives in its own folder and does not touch, patch or replace your Overwatch install or any other OpenWatch launcher. Uninstalling removes only the app files; your replays, config and state are kept.

## Quick tour (3 tabs)

| Tab | What it's for |
| --- | --- |
| **Play** | Play offline with bots and custom games |
| **Live Game** | Scan a running live-server game and harvest its replays |
| **Replays** | Your Replay Library: view, add, extract, export, delete; Settings for automation, sync and tools |

## Replay locations and availability

Replays live in three places, and iris keeps their distinction visible:

| Location | On disk | What it means |
| --- | --- | --- |
| **Live server** | Remote server only (no local disk copy) | A match available from a live OpenWatch server. Scan + Harvest copies it into your library. |
| **Iris library** | `data\replays\<match-id>\` (`replay.prp`, optional `manifest.json`, `meta.json`, optional `raw\`) | Extracted locally, editable, exportable, and usable offline. |
| **Play Offline store (Career)** | `state\local\replays\index.json` + `<32hex>.prp` | Registered for offline playback in the game's **Career → Replays**. Complete library entries sync here automatically; OpenWatch also records matches here directly. |

Pills in the Replays list:

| Tag | Color | Meaning |
| --- | --- | --- |
| `LIVE` | Purple | Live server only — a live-only scan row, not saved yet until **Harvest Replay** |
| `IMPORTED` | Green | Saved locally in your Iris library — usable offline |
| `LIVE + IMPORTED` | Purple + Green | In your library and the live server link still works |
| `RECORDED` | Amber | Recorded by OpenWatch in the Play Offline store (Career only); not extracted into the library yet |
| `PARTIAL` | Warning | Incomplete capture (read-only; your complete copy is safe) |
| `EXPIRED` | Warning | Live link is gone (404 on **Check Live**) |

The **Details** pane explains availability explicitly:
- **Offline:** `in Play Offline store`, `not in Play Offline store — syncs on next Play Offline (or Sync Now)`, or `store copy missing/damaged — sync will repair`.
- **Career:** `visible`, or `hidden — <reason>` (not linked to your account, training mode, or older than the newest 10 replays for that account). Career visibility is the same rule OpenWatch uses.
- A local Play Offline source is shown as **Local source — recorded via Play Offline store** (not `LIVE`).

## Play Offline

- **Play** tab → **Play Offline** starts the bundled OpenWatch server and your game on their own ports.
- Custom games, bots, and automatic match recording.
- Before the server starts, complete library replays are synced into the Play Offline store so they appear in **Career → Replays** and in the overlay library.
- The editor overlay is auto-injected for Play Offline only. Press **Insert** in game for the menu.
- Stop everything with **Stop OpenWatch Server**, or close the launcher.

## Live Game (replays from live servers)

1. Play on an OpenWatch server as usual (for example through the OpenWatch launcher).
2. In game, open **Career → Replays** and select/view the match so the replay row loads.
3. In iris: **Live Game** tab → **Scan Live Game**. The scan is read-only, user-triggered, and finds the replay root and match id in the running game.
4. Pick the verified replay → **Harvest Replay**. iris downloads the manifest and every chunk, verifies sizes and SHA-256, validates the stream, writes the library folder with `live_origin`, and syncs it to the Play Offline store. Partial files are never left behind if anything fails or you cancel.

Verified in v1.6.0: a custom match recorded on a live server was scanned, harvested (23 chunks, 21.16 MB), synced to the Play Offline store, and loaded back offline through mode-3 HTTP rendering and seeking correctly.

> **Inject iris Full Suite (Live Game)** is experimental and unsupported. It may crash or destabilize the game and may trigger false-positive anti-cheat, automated bans, or server-rule violations. Use only on your own account and at your own risk — prefer Play Offline. You must tick the risk checkbox and click **Inject Anyway**; Cancel/Esc does nothing.

Share codes only work on the **same server**; iris cannot look them up across servers.

## Replay Library (Replays tab)

The **Replays** tab has two sub-tabs: **Library** and **Settings**. Each demo lives in its own folder `data\replays\<match-id>\` (`replay.prp` + `meta.json` + optional `manifest.json` + optional `raw\`); partials use `replay.partial.prp` / `meta.partial.json` and never overwrite the complete replay. Old flat library files auto-upgrade on first scan, with conflicts left in place and logged.

**Library actions**

- **Details / rename / change date:** select a row and edit **Name** or **Date** → **Save Details**. Unknown `meta.json` fields are preserved.
- **Store recording (`RECORDED`):** read-only details with **Extract to Library** — validates and copies the recording into the canonical library (then it is a normal `IMPORTED` entry, already registered in the offline store).
- **Add Demo…** (or drag/drop a `.prp` or demo folder): copies into your library (tagged `IMPORTED`), skips identical duplicates, refuses different content for the same match id, and auto-syncs complete demos to the offline store. Legacy recordings in `Documents\demos` are also adopted automatically on start.
- **Export Bundle…:** creates `<Name>\<Name>.prp` + `meta.json` for complete library replays. Collisions offer **Keep Both** (default), **Replace…** (with confirmation) or **Cancel**; bundles are staged and validated atomically.
- **Check Live:** re-checks a live-origin replay (marks `EXPIRED` on 404; network errors keep the last state).
- **Delete Library Copy:** removes the library copy and its offline-store copy when Play Offline is stopped (otherwise asks you to close Play Offline first). Partials use **Delete Partial**, which keeps the complete copy.
- **Harvest Replay:** for live rows, performs the strict all-or-nothing HTTP harvest.
- **Play in Editor:** opens a complete library replay in your configured editor (`editor_exe` in `config.json`).

**Settings sub-tab**

- **Automation & Capture:** Auto-harvest local replays, Auto-monitor live capture, Capture Replay, Harvest Local.
- **Play & Tools:** Open Replays Folder, Play in Editor, **Sync Library to Offline Game Now** (close Play Offline first).
- **Status & Log:** last harvest/capture/sync results and log paths.
- Complete library demos sync automatically before **Play Offline** starts and after adding/harvesting while the server is stopped; partials are skipped and store entries outside the library are kept. **Career → Replays** shows the newest 10 non-training entries per account; older synced entries remain loadable in the overlay through the local HTTP route, and Details tells you when a replay is outside that Career window.

**Metadata compatibility:** existing `meta.json` files (including optional fields from older releases such as creator tags/notes/ratings/collections) are read and preserved on save; iris does not delete them. CLI `--list-replays --json` adds `in_library`, `store_index_present`, `store_healthy`, `career_visible`, `career_hidden_reason`, `live_origin_local` and a top-level `store_recordings` list. Run `iris.exe --help` for all commands.

## In-game overlay

Press **Insert** in game to open the editor panel; **F1** hides/shows the whole overlay. The panel has five top tabs:

| Tab | What's inside |
| --- | --- |
| **REPLAYS** | **Replay Library**: `[Iris] <name>` entries from your library plus `[Recording] <id>` Career-only store recordings; availability shown per row |
| **CAMERA** | Camera mode, FOV slider (10–180°), roll, keyframes/dolly path, per-keyframe **Influence** |
| **VISUALS** | Collapsible ReShade-style effect groups, Looks presets, LOG MODE, autofocus, SSAO/SSR |
| **WORLD** | Map lighting controls: sun, ambient/sky colour, lighting/exposure, fog |
| **RECORD** | Recording and capture options |

**Replay panel rules:**
- **Load Replay** is enabled only when the selected recording is complete and present in the Play Offline store (`Offline ready`). Otherwise the panel says **Not synced** and explains: open the launcher and use Play Offline / Sync Library to Offline Game Now.
- Store-only recordings show as `[Recording] ... — Career only (not in library)`; they load through the local store route. Extract them in the launcher to edit/export them.
- The panel is read-only: it never creates, copies or deletes files. Legacy `Documents\demos`/`ReplayArchive` scanning and the old Import/Export buttons were removed in v1.6.0.

Handy keys: **H** hides/shows the bottom seek/timeline bar; **Space** play/pause, **K** add keyframe, **L** clear, **J** dolly play, **1–4** camera modes; **F1** hides/shows the whole overlay; **Insert** opens/closes the editor panel.

**Camera tab**
- **FOV** ranges from 10° to 180° for the live camera and per-keyframe values.
- **Influence** (selected keyframe, 25–200%, default **125%**): higher holds/turns tighter around the keyframe with less overshoot; lower gives a looser, wider curve; **100%** is the original behaviour.
- When a Dolly finishes it pauses at the last node and releases the pose, returning to the normal player camera. Enable **Preferences → Hold last pose after Dolly completes** to keep the pinned last-pose view (off by default).

**Visuals tab**
- Effect groups (**Post-processing**, **SSAO**, **SSR / Ray Tracing**, **Depth of Field**) are collapsible, with header enable checkboxes kept visible and clickable. **Looks / Visual Presets** and **Engine render options** are collapsible too; per-value `x` resets and `looks.json` still work.
- **LOG MODE (flat log-like)** in Looks / Visual Presets: session-only toggle that snapshots current post settings, enables Post-processing, and applies a flat LOG-like grade (exposure 0.35 EV, contrast 0.72, saturation 0.55, temperature -0.08, tint 0.04, shadows 0.18, highlights -0.22, sharpen/vignette/grain/CA 0). Unchecking restores the previous post settings. It is a stylized grade on the 8-bit SDR backbuffer, not true log dynamic range.
- **SSAO → Protect bright FX from AO** (on by default) keeps muzzle flashes and bright gun glows from being darkened by overlay AO.
- **Autofocus** (Depth of Field): **Show autofocus point** draws a ring + center dot at the AF point; adjust **Auto-focus point X/Y**, **AF circle radius**, **Focus change time (s)**, **Natural refocus**, and **Autofocus exaggeration** (0–100%: 0% steady, 30% default, 100% exaggerated hunting). Autofocus and film-grain timing follow replay time and a fixed seed.

**WORLD tab (`WORLD / Environment`)**
- Confirmed OW 1.74 map lighting controls: **Sun** (rotation/elevation deltas and **Reset Sun**), **Sky / Ambient colour** (RGB 0–8), **Lighting / Exposure** (Exposure/lighting A/B, Brightness, Exposure boost, Tone bias, Shade/tint A/B), **Fog** (Fog enabled, Compute fog, Local fog detail 1–4, **Reset Fog**) and **Reset World**. Fog has a single writer so WORLD never overwrites Visuals fog, and **Reset World** preserves independently configured Visuals fog. Map-specific WORLD values are not persisted.
- Changes restore automatically when the overlay hides or the replay exits; lighting settles in about 1–2 seconds.

## FAQ / Troubleshooting

**My replay isn't showing up in game?**
Open **Career → Replays**. Complete library demos sync into the Play Offline store when Play Offline starts; restart Play Offline if it is already running. For live replays, run **Scan Live Game** again. If Details says **Career: hidden**, check the reason shown (account link, training mode, or older than the newest 10 for that account) — the replay still loads in the overlay through the local route.

**A library replay says "Not synced" in the overlay?**
It is not in the Play Offline store yet (or its store copy is damaged). Open the iris launcher and press **Play Offline** (or **Replays → Settings → Sync Library to Offline Game Now** while Play Offline is stopped).

**I had replays in the old Documents\demos folder?**
iris v1.6.0 copies unique recordings from `Documents\demos` (excluding `downloaded\` mirrors and `exported\` duplicates) into your library on launcher start; originals are kept. The old duplicate list and overlay Import/Export buttons were intentionally removed.

**The game feels laggy or weird?**
Close the game before updating or changing files. iris only scans game memory when you click **Scan Live Game**.

**My overlay seek bar disappeared?**
Press **H** to bring the bottom seek bar back. Transport hotkeys (Space, arrows, K/L/J) keep working either way.

**Dolly finished and my hero/gun disappeared?**
Dolly releases its pose on completion and returns to the normal player camera. If **Preferences → Hold last pose after Dolly completes** is enabled, untick it.

**The WORLD tab says "not attached" or sliders are greyed out?**
Give it a second after loading a replay — map lighting scans in the background (~2–3 s). If it still says not attached, the map did not expose the lighting object; changes restore automatically when you hide the overlay or exit the replay.

**Installer didn't work?**
Use the portable zip instead — same app, no installer.

**iris can't find my game?**
It auto-detects `Overwatch.exe` (preferred) or `mygame.exe`. Otherwise run `iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"`.

**Where are my files?**
`Documents\Overwatch\iris`: `config.json`, `state\`, `data\replays\`, `logs\` (override the base with `IRIS_HOME`). These are kept across updates and uninstalls. If Play Offline was closed abruptly and sync or delete reports a stale marker, use **Settings → Clear Stale Marker…** (or `iris.exe --clear-stale-marker`); it moves the stale marker aside without touching an active session. Run `iris.exe --help` or see [docs/LAUNCHER.md](docs/LAUNCHER.md) for the CLI.

## More docs

| Doc | What's inside |
| --- | --- |
| [docs/INSTALL.md](docs/INSTALL.md) | Install, portable use, build-from-source and isolation notes |
| [docs/LIBRARY.md](docs/LIBRARY.md) | Replay Library, unified inventory, tags, offline/Career visibility, CLI |
| [docs/LAUNCHER.md](docs/LAUNCHER.md) | Tabs, buttons, config keys and CLI flags |
| [docs/OVERLAY.md](docs/OVERLAY.md) | In-game editor overlay: Replay Library panel, hotkeys, Visuals, WORLD |
| [docs/REPLAY_IMPORT.md](docs/REPLAY_IMPORT.md) | Offline OpenWatch store and importer details |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | How iris v1.6.0 works under the hood |
| [docs/PAYLOAD.md](docs/PAYLOAD.md) | What's inside the release payload |

## Built on OpenWatch

iris wraps a vendored, patched **OpenWatch v1.0.8** snapshot (`vendor/openwatch/`) and ships the compiled OpenWatch runtime inside the installer. OpenWatch provides sign-in, lobby, match simulation, the game client DLL, and the replay store/streaming protocol. All OpenWatch source and license notices are included under `vendor/openwatch/` (OpenWatch Snapshot License 1.0; non-commercial).

## Contributors

See [CONTRIBUTORS.md](CONTRIBUTORS.md). Built with contributions from **DeepSeek V4.1 Flash 1214** (OpenRouter model `deepseek/deepseek-v4.1-flash-1214`).

## License and Notices

- **iris** own code: see [LICENSE](LICENSE) (`src\`, `docs\`, `release\`, overlay).
- **Bundled replay editor overlay** (`overlay\ow2_overlay.dll`) includes **Dear ImGui** (MIT License) and **MinHook / Hacker Disassembler Engine** (BSD 2-Clause); full notices are in `overlay\NOTICE.txt`.
- **Vendored OpenWatch** (`vendor\openwatch\`) is under the **OpenWatch Snapshot License 1.0** - see `vendor/openwatch/LICENSE`, `NOTICE`, and `LICENSES\`. Keep them intact when building or redistributing.
- Overwatch is a trademark of Blizzard Entertainment. This is an independent community tool and is not affiliated with or endorsed by Blizzard.
