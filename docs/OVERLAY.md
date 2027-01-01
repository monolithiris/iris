# Replay Editor Overlay (`overlay\ow2_overlay.dll`)

iris 1.3.3 bundles the native camera/replay editor overlay as
`overlay\ow2_overlay.dll`. It is prebuilt and shipped byte-for-byte in the
installer/portable zip, and installed next to the launcher. No overlay build step is
required for a iris release. The overlay DLL was rebuilt for 1.3.3 (the
in-overlay `REPLAYS` selector now also scans the iris Replay Library, see below); its
injection behavior, config keys, and notices are unchanged in 1.3.3 (and 1.2.x).
The in-overlay `REPLAYS` tab is no longer strictly separate from the launcher's Replay
Library: its **REPLAYS - Demo Library** selector can list iris library demos with
friendly `[Iris] <name>` labels (see `docs\LIBRARY.md`). The rebuilt DLL is
11,292,672 bytes, SHA-256
`3c0cc2c831a6dfc09fa361a880a7f268256cab910518502acc36bd9cd7ad0989` (see `docs\PAYLOAD.md`).

## What it does

- Injected into the Overwatch 1.74 game process (`mygame.exe`, `Overwatch.exe`, or
  the resolved compatible executable).
- Hooks the Direct3D 11 swap chain and draws a transparent ImGui overlay over the
  game: a slim bottom scorebar/timeline by default, plus editor tabs
  (`REPLAYS`, `CAMERA`, `VISUALS`, `RECORD`) for camera paths/keyframes, dolly
  playback, visuals/FOV/roll, replay library, and recording.

## Replay selector (`REPLAYS - Demo Library`)

The overlay's **REPLAYS - Demo Library** selector merges demo sources. In 1.3.3 it also
scans the iris Replay Library:

- **Library layout scanned:** `<library>\<match-id>\replay.prp` + `meta.json`; the
  display name comes from the `meta.json` top-level `"name"`. Entries appear with
  `source = Iris` and a friendly iris display label (for example `[Iris] <name>`).
- **Source filter:** an optional **Iris Library** source filter lets you show only the
  iris entries.
- **Library root resolution:** environment `IRIS_LIBRARY_DIR` (the launcher passes it to
  the Play Offline/game/overlay environment), else `IRIS_HOME\data\replays`, else
  `%USERPROFILE%\Documents\Overwatch\iris\data\replays` (fallback iris layout).
- **Read-only scan:** partials (e.g. `replay.partial.prp` / missing `replay.prp`) and
  entries with missing/unreadable `meta.json` are skipped gracefully; nothing is written
  to the library.
- The old `Documents\demos` / `ReplayArchive` scanning remains, so existing demos are
  still listed alongside the `[Iris]` entries.
- Press **Insert** in game to open/close the editor controls and free the mouse
  cursor. Other shortcuts include `K` (add dolly node), `L` (clear), `J`
  (dolly play), `Space` (play/pause), arrow keys (keyframe jump/timescale), and
  `1`-`4` (camera modes). Fails safe: hook/init failure leaves rendering
  untouched.

## Injection

Automatic after **Play Offline** (default; **only** into the game launched by Play
Offline — the launcher never auto-injects into an already-running game or a live/official
session):

| Config key | Default | Meaning |
| --- | --- | --- |
| `overlay_enabled` | `true` | Auto-inject the overlay into the game launched by Play Offline. Set `false` to disable automatic injection. |
| `overlay_dll` | `overlay\ow2_overlay.dll` | Overlay DLL path; relative paths resolve against `<base>`, then the exe folder, then the repo. |
| `overlay_wait_ms` | `60000` | How long Play Offline waits for the game process to appear before giving up (1000..600000 ms). |

### Live-game injection warning (experimental / unsupported)

**Injecting into a live OpenWatch / official server session is experimental and
unsupported. It may not work fully, may crash, freeze or destabilize the game (losing the
match in progress or unsaved progress), and may trigger false-positive anti-cheat
detections, automated bans, or violate server rules. Only proceed on your own account and
at your own risk. Prefer Play Offline or a private test environment.**

### Manual injection into an already-running game (GUI)

Open the **Live Game** tab and click the warning-styled
**Inject iris Full Suite (Live Game)** button. It never injects immediately; it opens a
warning modal with:

- heading `LIVE GAME INJECTION — USE AT YOUR OWN RISK` and target line
  (`<game> · PID n · injects overlay\ow2_overlay.dll (+ MSVC runtime preload)`);
- the risk bullets above (experimental/unsupported, crash/destabilize/lose progress,
  false-positive anti-cheat/automated bans/server rules, own account/risk);
- `You accept full responsibility for any consequences.` and a required checkbox
  **I understand the risks and accept full responsibility**;
- **Inject Anyway** (danger-styled, enabled only when the checkbox is ticked) and
  **Cancel**; Esc also closes the modal without injecting.

After confirming, injection runs on a background thread; the Live Game tab shows
`Injecting iris Full Suite…`, then the result in the Overlay status row (plus a persistent
**Risk** row/note: "Live injection used — experimental, unsupported; you accepted full
responsibility."). Every confirmed attempt is logged to `logs\overlay-inject.log` with
`risk=accepted` (`full-suite live inject requested ... risk=accepted`, then
`full-suite live ok|failed ... risk=accepted`; a missing DLL logs
`full-suite live skip ... risk=accepted`).

### CLI injection

`--inject-overlay` remains explicit automation for scripted use (live use is
unsupported/risky; the help text warns):

```powershell
iris.exe --inject-overlay [--pid N] [--game PATH] [--overlay PATH]
```

Full-suite live injection requires the explicit risk acknowledgment flag:

```powershell
iris.exe --inject-full-suite [--pid N] [--game PATH] [--overlay PATH] --accept-injection-risk
```

- Without `--accept-injection-risk` (alias accepted: `--i-understand-risk`),
  `--inject-full-suite` prints the warning text and **refuses** (exit 2, nothing injected).
- With the flag it prints a warning, logs `full-suite cli requested ... risk=accepted`,
  injects, and logs `full-suite cli pid=... dll=... ok=... risk=accepted` (plus the risk
  note output on success).
- `--pid N` targets a specific game PID; otherwise the resolved game executable
  (`--game PATH` or `game_path`) is located; if it is not running the command fails
  (exit 1).
- `--overlay PATH` overrides `overlay_dll`.
- Injection is skipped as `already_loaded` when `ow2_overlay.dll` is already loaded in
  the target process. Failures (DLL not found, access denied, LoadLibraryW returning
  NULL / missing dependency) are reported and logged.

## Payload and validation

- `src\release\prepare_payload.py` requires `overlay\ow2_overlay.dll` in the repo,
  copies it to `overlay\ow2_overlay.dll`, copies `overlay\NOTICE.txt` and the app-local
  MSVC runtime DLLs (`msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll`), includes
  all five in `payload-manifest.json`, and fails clearly if any required file is missing.
- Only `ow2_overlay.dll`, `NOTICE.txt`, `msvcp140.dll`, `vcruntime140.dll`, and
  `vcruntime140_1.dll` are allowed under `overlay\` in the payload;
  `release\build_installer.py` validates the same set.
- The overlay DLL is never brand-transformed and is excluded from the exporter's
  text/brand byte scan (binaries are copied as-is). The 1.3.3 rebuild changes
  `ow2_overlay.dll` (11,292,672 bytes, SHA-256
  `3c0cc2c831a6dfc09fa361a880a7f268256cab910518502acc36bd9cd7ad0989`; OpenWatch runtime,
  MSVC runtime DLLs, and `overlay\NOTICE.txt` are unchanged).

## Dependencies and licenses

`ow2_overlay.dll` imports standard Windows components and the Visual C++ runtime:
`d3d11.dll` (and Direct3D 11's `dxgi.dll`), `D3DCOMPILER_47.dll`, `WINMM.dll`,
`IMM32.dll`, `SHELL32.dll`, `KERNEL32.dll`, `USER32.dll`, `MSVCP140.dll`,
`VCRUNTIME140.dll`, `VCRUNTIME140_1.dll`, and the UCRT. Windows 10 x64+ normally provides Direct3D 11
/ D3DCompiler_47; the Microsoft Visual C++ 2015-2022 x64 runtime is normally
present with the game/Windows. If injection fails, check `logs\overlay-inject.log`
and install the VC++ x64 redistributable.

Third-party components inside the DLL: **Dear ImGui** (MIT License, Copyright (c)
2014-2025 Omar Cornut) and **MinHook / Hacker Disassembler Engine** (BSD 2-Clause).
The full notices are installed as `overlay\NOTICE.txt` and shown on the installer
license page.
