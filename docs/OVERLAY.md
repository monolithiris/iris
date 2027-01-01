# Replay Editor Overlay (`overlay\ow2_overlay.dll`)

iris 1.0.1 bundles the native camera/replay editor overlay as
`overlay\ow2_overlay.dll`. It is copied byte-for-byte from the prebuilt OW2 camera
editor overlay, shipped in the installer/portable zip, and installed next to the
launcher. No overlay build step is required for a iris release.

## What it does

- Injected into the Overwatch 1.74 game process (`mygame.exe`, `Overwatch.exe`, or
  the resolved compatible executable).
- Hooks the Direct3D 11 swap chain and draws a transparent ImGui overlay over the
  game: a slim bottom scorebar/timeline by default, plus editor tabs
  (`REPLAYS`, `CAMERA`, `VISUALS`, `RECORD`) for camera paths/keyframes, dolly
  playback, visuals/FOV/roll, replay library, and recording.
- Press **Insert** in game to open/close the editor controls and free the mouse
  cursor. Other shortcuts include `K` (add dolly node), `L` (clear), `J`
  (dolly play), `Space` (play/pause), arrow keys (keyframe jump/timescale), and
  `1`-`4` (camera modes). Fails safe: hook/init failure leaves rendering
  untouched.

## Injection

Automatic after **Play Offline** (default):

| Config key | Default | Meaning |
| --- | --- | --- |
| `overlay_enabled` | `true` | Auto-inject the overlay into the game launched by Play Offline. Set `false` to disable automatic injection. |
| `overlay_dll` | `overlay\ow2_overlay.dll` | Overlay DLL path; relative paths resolve against `<base>`, then the exe folder, then the repo. |
| `overlay_wait_ms` | `60000` | How long Play Offline waits for the game process to appear before giving up (1000..600000 ms). |

Manual CLI injection (works with a game started by any launcher/server):

```powershell
iris.exe --inject-overlay [--pid N] [--game PATH] [--overlay PATH]
```

- `--pid N` targets a specific game PID; otherwise the resolved game executable
  (`--game PATH` or `game_path`) is located; if it is not running the command fails.
- `--overlay PATH` overrides `overlay_dll`.
- Injection is skipped as `already_loaded` when `ow2_overlay.dll` is already loaded in
  the target process. Failures (DLL not found, access denied, LoadLibraryW returning
  NULL / missing dependency) are reported and logged.
- The launcher records the injection result in `logs\overlay-inject.log` (GUI auto-inject,
  GUI footer status, and CLI `--inject-overlay`).

## Payload and validation

- `src\release\prepare_payload.py` requires `overlay\ow2_overlay.dll` in the repo,
  copies it to `overlay\ow2_overlay.dll`, copies `overlay\NOTICE.txt` when present,
  includes both in `payload-manifest.json`, and fails clearly if the DLL is missing.
- Only `overlay\ow2_overlay.dll` and `overlay\NOTICE.txt` are allowed under
  `overlay\` in the payload; `release\build_installer.py` validates the same set.
- The overlay DLL is never brand-transformed and is excluded from the exporter's
  text/brand byte scan (binaries are copied as-is).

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
