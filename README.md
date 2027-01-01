
![iris](assets/Iris-GitHub.png)

# iris

**iris** is a standalone, purple-themed launcher built on [OpenWatch](https://git.bore.rip/OpenWatch/OpenWatch) for **Overwatch 1.74**. Play offline or custom games with bots, capture and harvest replays from live OpenWatch servers, and manage, import, and share your replays — all in one small app.

### ✅ What you need

- [ ] Windows 10 or 11 (64-bit)
- [ ] Overwatch 1.74 installed
- [ ] One download: `iris-Setup-<version>.exe` from **Releases**

That's it! ❌ No Python, Go, Git, Visual Studio, or separate OpenWatch build.

📜 **Looking for changes?** See the [Releases](../../releases) page for version notes.

---

## 📥 Install (takes 2 minutes)

### Option A — Installer (recommended) ⭐

1️⃣ **Download** `iris-Setup-<version>.exe` from the [Releases](../../releases) page.

2️⃣ **Run it.** It's per-user — **no admin needed**. Default folder: `Documents\Overwatch\iris` (you can change it).

3️⃣ **Launch iris** from the Start Menu, the optional Desktop shortcut, or the install folder.

4️⃣ **Click Play Offline** on the **Play** tab.

5️⃣ **Wait once** while iris builds game data from your Overwatch install. ☕ A few minutes and about 1 GB — only the first time.

6️⃣ **Play!** 🎉 Press **Insert** in game to open or close the editor overlay.

### Option B — Portable zip (no installer) 🎒

- [ ] Download `iris-Portable-<version>.zip` from [Releases](../../releases)
- [ ] Unzip it anywhere
- [ ] Run `iris.exe`

Same app, same features. Your saves/config still live in `Documents\Overwatch\iris` by default. Great fallback if setup gives you trouble.

### 🤖 Silent install (optional, for scripts)

```powershell
iris-Setup-<version>.exe /VERYSILENT /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"
```

`/GAMEEXE=` only writes `game_path` into `config.json` when no config exists yet — your existing config is never overwritten.

### 🛡️ Is this safe for my Overwatch install?

**Yes!** iris lives in its own folder (`Documents\Overwatch\iris`) and doesn't touch, patch, or replace your Overwatch install or any other OpenWatch launcher. Uninstalling removes only the app files — your replays, config, and state stay put.

---

## Quick tour (3 tabs)

| Tab | What it's for |
| --- | --- |
| 🎮 **Play** | Play offline with bots and custom games |
| 📡 **Live Game** | Find and harvest replays from live OpenWatch servers |
| 📚 **Replays** | Your Replay Library: view, rename, add, export, delete |

---

## 🎮 Play Offline

- **Play** tab → **Play Offline**
- Starts the bundled OpenWatch server + your game on their own ports.
- Custom games, bots, and automatic match recording.
- The editor overlay is auto-injected (**Play Offline only**). Press **Insert** in game for the menu.
- Stop everything with **Stop OpenWatch Server** (or just close iris).

---

## 📡 Live Game (replays from live servers)

1. Play on an OpenWatch server as usual.
2. In game, open **Career → Replays** so the match row loads (pressing **Share** is optional).
3. In iris: **Live Game** tab → **Scan Live Game** 🔍
   - Read-only, and only runs when you click it or enter the tab. No background scanning while you play.
4. Pick a replay → **Harvest Replay** 💾

✅ **Strict = no broken files.** Every chunk must download and check out. If anything fails or you cancel, iris deletes the temp/partial files and shows a clear error.

> ⚠️ **Inject iris Full Suite (Live Game)** is experimental and unsupported. It may crash or destabilize the game and may trigger false-positive anti-cheat, automated bans, or server-rule violations. Use only on your own account and at your own risk — prefer Play Offline. You must tick the risk checkbox and click **Inject Anyway**; Cancel/Esc does nothing.

💡 Share codes only work on the **same server** — iris can't look them up across servers.

---

## 📚 Replay Library (Replays tab)

- **One folder per demo:** `data\replays\<match-id>\` (`replay.prp` + `meta.json` + `manifest.json` when available + optional `raw\`). Partials live beside the complete replay as `replay.partial.prp` / `meta.partial.json` and never overwrite it.
- Old flat files auto-upgrade on the first scan — nothing is lost, conflicts are left in place and logged. ✅

### 🏷️ Tags you'll see

| Tag | Meaning |
| --- | --- |
| `LIVE` | A verified live scan row not saved yet (virtual until you **Harvest Replay**) |
| `OFFLINE` | In your library, with no available live link (includes `EXPIRED`/`PARTIAL`) |
| `LIVE + OFFLINE` | In your library **and** its live server link still works |
| `IN GAME` | Also in the offline OpenWatch store (shows in Career → Replays) |
| `LIBRARY ONLY` | In your library, not added to the offline game store |
| `PARTIAL` | Incomplete capture (read-only; your complete copy is safe) |
| `EXPIRED` | Live link is gone (404 on **Check Live**) |

Use the filter chips: **All · Live · Live + Offline · Offline · In Game** (In Game = in the offline store; Offline = everything in your library).

### ✏️ Things you can do

- **Rename / change date:** click **Name** or **Happened** in the details pane → **Save Details**
- **Add Demo…** (or drag/drop a `.prp` or demo folder): copies into your library. Tick **Also add to Offline Game** to make it show in game too. Same file again = skipped safely; different file with the same match id = refused (nothing overwritten).
- **Add to Offline Game / Remove from Offline Game:** Remove asks first; both need OpenWatch closed, and a restart to see changes in **Career → Replays**.
- **Export Bundle…**: makes a friendly share folder `<Name>\<Name>.prp` + `meta.json` for complete library replays (live-only/partial rows can't be exported; live link info is cleared from the bundle).
- **Check Live 🔄:** re-checks a live replay (404 → `EXPIRED`; network errors keep the last state)
- **Delete Library Copy 🗑️** (partials: **Delete Partial**): removes only your library copy (offline copies elsewhere are untouched)
- **Play in Editor 🎬:** opens the replay in your editor (set `editor_exe` in `config.json` first; complete library replays only)

💡 Live-only rows are just previews from verified scan results — nothing is saved to disk until **Harvest Replay** succeeds. Old flat `data\replays` files auto-upgrade on first scan; moved entries are logged to `data\replays\migration.log`.

---

## ❓ FAQ / Troubleshooting

**My replay isn't showing up in game?**
Open **Career → Replays**. If you just added/removed an offline copy, restart OpenWatch first. For live replays, run **Scan Live Game** again.

**The game feels laggy or weird?**
Close the game before updating iris or changing files. iris only scans game memory when you click **Scan Live Game**.

**Installer didn't work?**
Grab the **portable zip** instead — same app, no installer.

**iris can't find my game?**
It auto-detects `mygame.exe` / `Overwatch.exe`. Otherwise run:

```powershell
iris.exe --set-game "C:\Overwatch\_retail_\Overwatch.exe"
```

**Where are my files?**
Everything stays in `Documents\Overwatch\iris`: `config.json`, `state\`, `data\replays\`, `logs\`. These are kept across updates and uninstalls.

**Can I use the command line?**
Yep! Run `iris.exe --help`, or see [docs/LAUNCHER.md](docs/LAUNCHER.md).

---

## 📖 More docs

| Doc | What's inside |
| --- | --- |
| [docs/INSTALL.md](docs/INSTALL.md) | Full install, portable, build steps, isolation checklist |
| [docs/LIBRARY.md](docs/LIBRARY.md) | Replay Library: locations, tags, Add Demo, Export Bundle, CLI |
| [docs/LAUNCHER.md](docs/LAUNCHER.md) | Every tab, button, config key, and CLI flag |
| [docs/OVERLAY.md](docs/OVERLAY.md) | The in-game editor overlay (Insert menu) |
| [docs/REPLAY_IMPORT.md](docs/REPLAY_IMPORT.md) | Offline replay store + importer details |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | How iris works under the hood |
| [docs/PAYLOAD.md](docs/PAYLOAD.md) | What's inside the release payload |

---

## 🧱 Built on OpenWatch

iris wraps a vendored, patched **OpenWatch v1.0.8** snapshot (`vendor/openwatch/`) and ships the compiled OpenWatch runtime inside the installer. OpenWatch provides sign-in, lobby, match simulation, the game client DLL, and the replay store/streaming protocol. All OpenWatch source and license notices are included under `vendor/openwatch/` (OpenWatch Snapshot License 1.0; non-commercial).

---

## 👥 Contributors

See [CONTRIBUTORS.md](CONTRIBUTORS.md). Built with contributions from **DeepSeek V4.1 Flash 1214** (OpenRouter model `deepseek/deepseek-v4.1-flash-1214`).

---

## 📄 License and Notices

- **iris** own code: `src\`, `docs\`, `release\`, overlay.
- **Bundled replay editor overlay** (`overlay\ow2_overlay.dll`) includes **Dear ImGui** (MIT License) and **MinHook / Hacker Disassembler Engine** (BSD 2-Clause); full notices are in `overlay\NOTICE.txt`.
- **Vendored OpenWatch** (`vendor\openwatch\`) is under the **OpenWatch Snapshot License 1.0** — see `vendor/openwatch/LICENSE`, `NOTICE`, and `LICENSES\`. Keep them intact when building or redistributing.
- Overwatch is a trademark of Blizzard Entertainment. This is an independent community tool and is not affiliated with or endorsed by Blizzard.
