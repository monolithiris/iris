
![iris](assets/Iris-GitHub.png)

# iris

**iris** is a small Windows launcher that makes **Overwatch 1.74** replays easy to keep, edit and watch again.

It does two jobs:

1. **Play offline** — runs a local OpenWatch server so you can play custom games with bots and record replays on your own PC.
2. **Harvest live replays** — copies replays from a live OpenWatch server into your own library, ready for offline play and the in-game camera editor.

Everything is local, lightweight and keeps your replays in one clear place.

## Chapters

- [1. Setup (do this first)](#1-setup-do-this-first)
- [2. Harvesting a replay from a live OpenWatch server](#2-harvesting-a-replay-from-a-live-openwatch-server)
- [3. The Replays tab (your library)](#3-the-replays-tab-your-library)
- [4. Using the replay tool](#4-using-the-replay-tool)
- [5. Quick troubleshooting](#5-quick-troubleshooting)
- [6. How replays move: live server to offline client](#6-how-replays-move-live-server-to-offline-client)

---

## 1. Setup (do this first)

### What you need

- Windows 10 or 11 (64-bit)
- Overwatch **1.74** installed (build 104319)
- The game executable should be named **`Overwatch.exe`** (required by the current OpenWatch launcher)
- For harvesting: a live OpenWatch server and the **OpenWatch launcher** you normally use to play on it

> **You do not need** Python, Go, Git, Visual Studio or a separate OpenWatch install for normal use. Everything iris needs is included.

### Install iris

1. Download **`iris-Setup-<version>.exe`** from the **Releases** page.
2. Run it. It installs for your user only — no admin rights needed.
3. The default install folder is `Documents\Overwatch\iris`. You can keep it or choose another folder.
4. Launch **iris** from the Start Menu, Desktop shortcut or install folder.

Prefer no installer? Download **`iris-Portable-<version>.zip`**, unzip it anywhere and run `iris.exe`.

### First launch

iris finds `Overwatch.exe` automatically.

If it cannot find your game, run:

```powershell
iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"
```

or edit `game_path` in `Documents\Overwatch\iris\config.json`.

### Your first offline game

1. Open iris and stay on the **Play** tab.
2. Click **Play Offline**.
3. **First time only:** iris prepares a local OpenWatch data cache from your Overwatch install. This takes a few minutes and about 1 GB. Let it finish.
4. The local server starts and your game launches automatically.
5. In game, press **Insert** to open the iris overlay menu.

> Play Offline uses its own local server and ports. Close any other running Overwatch game or `openwatch.exe` server before starting Play Offline.

---

## 2. Harvesting a replay from a live OpenWatch server

Follow these steps in order.

### Step 1 — Play a match on the live server

1. Open your normal **OpenWatch launcher** and connect to the live server.
2. Play a match (custom game or server match) as usual.
3. Finish the match so the server records it.

### Step 2 — Let the game load the replay row

1. In game, open **Career Profile → Replays**.
2. Find the match you just played and select it (opening **VIEW** once is fine).
3. Leave the game running. You can now alt-tab to iris.

### Step 3 — Scan with iris

1. In iris, open the **Live Game** tab.
2. Click **Scan Live Game**.
3. iris reads the running game memory (read-only, only when you click it) and checks the server's replay link.
4. When it finishes, your replay appears under **Live replays** with its map and mode (for example **Oasis · Control**), a short match id, duration, chunk count, size and server address.
   - If nothing appears, make sure the match is actually loaded in **Career → Replays** in the still-running game and scan again.

### Step 4 — Harvest it

1. Click the replay in the list so it is highlighted.
2. Click **Harvest Replay**.
3. iris downloads the replay manifest and every chunk, checks the size and SHA-256 of each one, and assembles the local `.prp` file.
4. Wait for **Harvest complete**. Your replay is now:
   - saved in your library at `data\replays\<match-id>\`
   - automatically registered in the **Play Offline store**
   - tagged **LIVE + IMPORTED** in the Replays tab

Harvest is all-or-nothing: if a chunk fails or you cancel, the temporary files are deleted and you get a clear error instead of a broken replay.

> Remote replays can expire or be removed from the server, so harvest the ones you want to keep while they are available. If the server supports pinning, pin important matches. Share codes only work on the same server — iris cannot look them up across servers.

### Step 5 — Close the live game

When you are done harvesting, close the live game (and any live server if you started one). iris' **Play Offline** needs the game closed before it can launch its own offline game.

### Step 6 — Play the harvested replay offline

1. In iris, open the **Play** tab and click **Play Offline**.
2. The local server starts and the game launches.
3. In game, open **Career Profile → Replays** — the harvested replay should be listed there — and click **VIEW**.
   - Or press **Insert** to open the iris overlay, open the **REPLAYS** tab, select your replay and click **Load Replay**.
4. Loaded! You can now use the overlay camera tools while the replay plays.

---

## 3. The Replays tab (your library)

The **Replays** tab has two sub-tabs: **Library** and **Settings**.

- The list shows your library replays and any recordings that exist only in the Play Offline store.
- **Details** on the right shows everything about the selected replay: name, date, source, duration, size, library path, offline status, Career status and live origin.

### Tags you will see

| Tag | Meaning |
| --- | --- |
| **`LIVE`** | Available on a live server only — not saved on your PC yet. Use **Harvest Replay** to keep it. |
| **`IMPORTED`** | Saved in your Iris Library and usable offline. |
| **`LIVE + IMPORTED`** | Saved in your library and the live server link still works. |
| **`RECORDED`** | A recording that exists only in the Play Offline store (Career), not extracted into your library yet. |
| **`PARTIAL`** | An incomplete capture (read-only; a complete copy is kept safe). |
| **`EXPIRED`** | The live server link is gone (404). The local copy is unaffected. |

### Offline and Career status

In **Details** you will see lines like:

- `Offline: in Play Offline store` — ready for the offline game and overlay.
- `Offline: not in Play Offline store — syncs on next Play Offline (or Sync Now)` — press **Play Offline** or **Sync Library to Offline Game Now** in Settings while Play Offline is closed.
- `Offline: store copy missing/damaged — sync will repair` — the next sync restores the store copy from your library file.
- `Career: visible` — it will appear in the offline game's **Career → Replays**.
- `Career: hidden — …` — it is in the store but won't be listed in Career for your account. Common reasons: it is not linked to your account, it is a training mode, or it is older than the newest 10 replays for that account. **The overlay can still load it** through the local route.

### Common library actions

- **Add Demo…** — import a `.prp` file or demo folder from your PC into the library. Duplicates are skipped; a different file with the same match id is refused.
- **Extract to Library** — for a **`RECORDED`** row. Copies the Career-only recording into your library so you can edit/export it. It is already synced to the offline store.
- **Export Bundle…** — save `<Name>\<Name>.prp` + `meta.json` to share or back up a complete library replay. Existing folders get **Keep Both / Replace / Cancel** choices.
- **Delete Library Copy** — removes the library copy and its offline-store copy. Close Play Offline first.
- **Check Live** — rechecks a live-origin replay.
- **Harvest Replay** — for live-only rows, downloads the replay from the server.
- **Play in Editor** — opens the selected library replay in your configured editor (`editor_exe` in `config.json`).

### Settings sub-tab

- **Automation & Capture:** Auto-harvest local replays, Auto-monitor live capture, Capture Replay, Harvest Local.
- **Play & Tools:** Open Replays Folder, Play in Editor, **Sync Library to Offline Game Now**.
- **Status & Log:** latest results and log paths, plus **Clear Stale Marker…** if Play Offline was closed abruptly.

---

## 4. Using the replay tool

Press **Insert** in game to open the iris overlay. Press **F1** (or **H**) to hide/show only the bottom seek bar; transport keys keep working while it is hidden. The overlay works with the game running in Play Offline (and is injected automatically after Play Offline starts).

### REPLAYS — your in-game replay list

This is the read-only version of your library inside the game:

- **`[Iris] Name`** — a replay from your library. It shows **Offline ready** when the Play Offline store has a healthy copy, or **Not synced** if not.
- **`[Recording] id`** — a Career-only recording in the Play Offline store that has not been extracted to your library yet.
- Use the source filter to show **All replays**, **Iris Library**, or **Career recordings**, and the search box to find one by name.
- Select a replay and click **Load Replay** (or double-click it). Loading only works for **Offline ready** entries; if one says **Not synced**, open the launcher and press **Play Offline** or **Sync Library to Offline Game Now** first.
- The overlay list is managed from the iris launcher — Add Demo, Export and Sync live in the launcher, so the in-game panel stays simple and safe.

### CAMERA — move and animate the camera

- Choose a camera mode (**1–4**): first person, free camera, orbit or dolly.
- Adjust **FOV** (10°–180°), roll and camera movement while the replay is paused or playing.
- Press **K** to add a keyframe at the current view, **L** to clear the path, and **J** to play the dolly path. **Space** pauses/resumes the replay.
- Select a keyframe to adjust its properties, including **Node FOV**, roll and **Influence** (how tightly the path follows that keyframe; 100% is the old behaviour, 125% is the default).
- When a dolly finishes it returns to your normal player camera. You can optionally enable **Hold last pose after Dolly completes** in Preferences.

### Playing and seeking a replay

- Press **F1** or **H** to hide or show the bottom seek/timeline bar. Transport keys keep working while it is hidden.
- **Space** = play/pause, **Left/Right** = jump between keyframes, **Up/Down** = playback speed.
- While iris is injected, **F1** and **Space** are consumed by the overlay before the game sees them (F1 toggles only the seek bar, Space controls iris playback and paused recordings). The game's own Space POV toggle and F1 player-1 shortcut are suppressed; switch the spectated player from the game's on-screen player list instead.
- The bottom bar shows replay time and keyframes; the replay stream is loaded through the local OpenWatch server, so seeking works correctly.

### VISUALS - colour, lighting effects and depth of field

- Collapsible groups for **Post-processing (Lightroom)**, **Bloom**, **Deband**, **Sharpen**, **MXAO**, **SSR**, **RTGI Diffuse**, **Depth of Field (ADoF)** and **Engine render options**, with checkboxes to enable each group.
- **Looks / Visual Presets** saves and loads your colour grades and effect toggles; **LOG MODE** gives a quick flat log-style grade for previewing.
- **Bright FX protection** keeps in-engine muzzle-flash/light-FX sprites above MXAO/SSR/RTGI/Sharp while ADoF stays the final layer; **Autofocus** inside Depth of Field can show an on-screen AF ring/dot and focus automatically while the replay plays.
- Sliders have small `x` resets; settings and toggles are remembered in `looks.json`.

### WORLD — map lighting

- Controls the map's **Sun**, **Sky / Ambient colour**, **Lighting / Exposure** and **Fog**.
- Changes restore automatically when you hide the overlay or leave the replay. Map-specific WORLD values are not saved between sessions.

### RECORD - capture the shot

- Recording and capture controls live in the **RECORD** tab, split into **Recorder** (status, progress, Start/Stop/Resume/Cancel, Open session folder) and **Record Settings** (output root, session name, desired FPS up to 600, passes, thresholds, camera export). Timeline capture range markers sit at the top of Record Settings.
- **Desired FPS** offers presets up to **600** and **Accurate FPS** tick-stepped capture, which pauses/steps the replay deterministically so high-frame-rate recordings stay duplicate-free.
- **Passes** are listed line-by-line: **Main**, **No post processing**, **Greenscreen sky**, **Greenscreen gun POV (POV only)**, **Normals** and **Depth**. Enable **Hover preview** to preview a pass live in the main view while hovering it; descriptions are in tooltips. Each enabled pass writes its own folder (`main\`, `nopost\`, `sky\`, `gun\`, `normals\`, `depth\`) next to `session.json` and optional camera export files.
- Derived passes align with the game's configured Video aspect ratio at any resolution (pillarbox or letterbox).

> **Live-game injection warning:** the **Inject iris Full Suite (Live Game)** button is experimental and unsupported. It can crash or destabilize the game and may violate server rules or trigger anti-cheat. Use it only on your own account and at your own risk — **Play Offline** is the safe way to use the editor overlay.

---

## 5. Quick troubleshooting

**My replay is not listed in Career → Replays.**
Complete library replays sync into the Play Offline store when **Play Offline** starts. Close Play Offline and start it again after adding or harvesting a replay. If the replay is older than the newest 10 for your account, Career will hide it — check **Career:** in the launcher Details; the overlay can still load it from the local store.

**The overlay says a replay is "Not synced".**
The Play Offline store does not have a healthy copy yet. Open iris → **Play Offline**, or **Replays → Settings → Sync Library to Offline Game Now** while Play Offline is closed.

**The replay is in the Play Offline store but not in my library (tag `RECORDED`).**
Open the **Replays** tab, select it and click **Extract to Library**. It becomes a normal **IMPORTED** replay.

**Play Offline refuses to start.**
Close the game and any `openwatch.exe` server first. Also check **Render Scale** is 100% and, if you use 21:9 mode, that your aspect settings are correct — the launcher checks these before launch.

**Sync or delete says there is a stale marker.**
Play Offline was probably closed abruptly. Open **Replays → Settings** and click **Clear Stale Marker…** (or run `iris.exe --clear-stale-marker`).

**Where are my files?**
Everything lives under `Documents\Overwatch\iris` by default:

- `config.json` — settings and game path
- `data\replays\` — your Iris Library
- `state\local\replays\` — the Play Offline (Career) store
- `logs\` — launcher/OpenWatch logs

Updating or uninstalling iris keeps these files. You can set `IRIS_HOME` to use a different home folder.

---

## 6. How replays move: live server to offline client

Here is the whole journey a replay takes:

```text
Live OpenWatch server
  │  you finish a match on a live server
  ▼
Game: Career Profile → Replays
  │  the server lists the match for your account
  ▼
iris: Live Game → Scan Live Game
  │  reads the running game (read-only) and finds the replay
  ▼
iris: Harvest Replay
  │  downloads every chunk, verifies it, and saves it to your Iris Library
  ▼
Iris Library  (data\replays\<match-id>\)
  │  automatically synced to the local Play Offline store
  ▼
Play Offline store  (state\local\replays\)
  │  the offline client's Career → Replays and the overlay read from here
  ▼
Play Offline → Career → Replays  or  Insert → REPLAYS in the overlay
```

There are three places a replay can live, and iris shows which is which:

| Where | What it means |
| --- | --- |
| **Live server** | A replay on a remote OpenWatch server. It is not on your PC until you harvest it. |
| **Iris Library** | Your local copy in `data\replays\`. You can rename it, export it, edit it and play it offline. |
| **Play Offline store** | The local Career store in `state\local\replays\`. This is what the offline game's **Career → Replays** lists and what the overlay loads. |

---

## Built on OpenWatch

iris wraps a vendored, patched **OpenWatch v1.0.8** snapshot and ships the compiled OpenWatch runtime with the installer. OpenWatch provides the local server, lobby, match simulation, game client DLL and replay streaming. OpenWatch source and license notices are included under `vendor/openwatch/`.

## Contributors

See [CONTRIBUTORS.md](CONTRIBUTORS.md). Built with contributions from **DeepSeek V4.1 Flash 1214** (OpenRouter model `deepseek/deepseek-v4.1-flash-1214`).

## License and notices

- **iris** own code: see [LICENSE](LICENSE).
- **Bundled overlay** (`overlay\ow2_overlay.dll`) includes Dear ImGui (MIT) and MinHook / Hacker Disassembler Engine (BSD 2-Clause); see `overlay\NOTICE.txt`.
- **Vendored OpenWatch** (`vendor\openwatch\`) is under the OpenWatch Snapshot License 1.0 — see its `LICENSE`, `NOTICE` and `LICENSES\` files.
- Overwatch is a trademark of Blizzard Entertainment. iris is an independent community tool, not affiliated with or endorsed by Blizzard.

