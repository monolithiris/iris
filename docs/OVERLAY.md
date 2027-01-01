# Replay Editor Overlay (`overlay\ow2_overlay.dll`)

iris 1.4.0 bundles the native camera/replay editor overlay as
`overlay\ow2_overlay.dll`. It is prebuilt and shipped byte-for-byte in the
installer/portable zip, and installed next to the launcher. No overlay build step is
required for a iris release. The overlay DLL was rebuilt for 1.4.0 (FOV minimum
10°, **H** seek-bar toggle, reworked collapsible Visuals tab, LOG MODE, autofocus
controls + visual cue, SSAO bright-FX protection, per-keyframe camera influence, Dolly
completion pose release, and the **WORLD** environment tab — see below); its injection
behavior, config keys, and notices are unchanged in 1.4.0 (and 1.2.x/1.3.3). The
overlay's **REPLAYS - Demo Library** selector still lists iris library demos with
friendly `[Iris] <name>` labels (unchanged from 1.3.3; see `docs\LIBRARY.md`). The
rebuilt 1.4.0 DLL is **11,356,160 bytes** (10.83 MiB), SHA-256
`5b3cfafcce39538284bb1022c7c3b8ca30335ad8f81d0b0b90cc344d05f44a77` (see `docs\PAYLOAD.md`).
Historical: the 1.3.3 rebuild was 11,292,672 bytes, SHA-256
`3c0cc2c831a6dfc09fa361a880a7f268256cab910518502acc36bd9cd7ad0989`.

## What it does

- Injected into the Overwatch 1.74 game process (`mygame.exe`, `Overwatch.exe`, or
  the resolved compatible executable).
- Hooks the Direct3D 11 swap chain and draws a transparent ImGui overlay over the
  game: a slim bottom scorebar/timeline by default, plus five top tabs in 1.4.0 —
  `REPLAYS`, `CAMERA`, `VISUALS`, **`WORLD`**, `RECORD` (they fit at 1024x576 with
  automatic label-font shrink only when needed) — for camera paths/keyframes, dolly
  playback, visuals/FOV/roll, replay library, map lighting/sun/ambient/fog environment
  controls, and recording.

## Controls and hotkeys

Press **Insert** in game to open/close the editor controls and free the mouse cursor
(**F1** hides/shows the whole overlay). The bottom scorebar/timeline is the seeking bar.
The on-screen key-hint row and the **File → Controls** list are updated for 1.4.0.

| Key | Action |
| --- | --- |
| **Insert** | Open/close the editor panel (menu bar, HUD, right-hand tab panel) |
| **F1** | Toggle the whole overlay visible/hidden |
| **H** | Toggle the bottom seeking bar (scorebar/timeline) hidden/shown; a notification shows `Seek bar hidden (press H to show)` / `Seek bar shown`. Transport hotkeys keep working while it is hidden. |
| **K** | Add a dolly node/keyframe at the current live camera |
| **L** | Clear the path/nodes |
| **J** | Toggle dolly playback |
| **Space** | Play/pause |
| **Left/Right** | Jump keyframes |
| **Up/Down** | Change playback rate |
| **1–4** | Camera modes (First Person / Free Camera / Orbit Camera / Dolly Camera) |
| **Shift+Wheel** | Live camera roll |
| **`** (backtick) / **F2** | Console (also opens the editor) |
| **F3 / F4** | ImGui demo / debug windows |
| **Delete** | Delete the selected timeline node (editor open) |

When the seeking bar is hidden, `H` still restores it; `K`, `L`, `J`, `Space`, arrows,
and the rest of the transport keys still work (the hidden bar is not drawn and does not
hit-test). **File → Controls** lists the same shortcuts, and **Debug → Toggle Seek Bar
(H)** mirrors the toggle. Console commands: `seekbar=0|1` and `tab=world` (plus the
existing commands).

### Dolly completion: pose release (default) vs opt-in hold

When a Dolly path completes, the replay pauses at the last node and — by default in
1.4.0 — the external Dolly pose/FOV/roll hold is **released** so the game returns to the
normal replay/player camera (first-person hero model and weapon visible). Status message:
`Dolly complete: paused at last node %.2f s (pose released - normal camera)`. This fixes
the "missing gun/hero after Dolly" cause: the old behaviour kept the external Dolly
camera pinned outside the hero (the replay data still had weapons; the normal
first-person rifle is visible once the pose is released).

- **Preferences → `Hold last pose after Dolly completes`** is an optional checkbox,
  default **OFF**, that restores the legacy pinned last-pose/FOV/roll hold (status:
  `(holding last pose - opt-in)`); resuming playback, hiding the overlay, or exiting the
  replay releases it.
- Console: `dolly_hold_last_pose=0|1` (alias `dolly_hold=0|1`). Active-Dolly hold on
  pause (before completion), seek/play/exit, keyframe arrow-navigation holds, and
  hide/replay-exit release paths are unchanged.
- Log line: `dolly complete: released last pose (normal camera/player view)` (or the
  opt-in hold log when enabled).

### Per-keyframe camera influence (Camera tab)

The Camera tab's selected-node block adds a per-keyframe **Influence** slider
(`Influence##node_influence`, with **Reset 125%**): **25–200%**, default **125%**.
Higher = tighter hold/turn around that keyframe with less overshoot/straighter segments
between nodes; lower = looser, wider sweeping curve; **100% = legacy IWXMVM/Bezier
behaviour exactly**.

- 3-node Bezier auto handles are scaled by `1/influence` (manual handles untouched).
- 4+ node cubic spline: influenced cubic Hermite with natural-spline tangents scaled by
  `1/influence` (C1 across segments); paths where every node is explicitly 100% use the
  original IWXMVM spline untouched.
- 1/2-node linear paths are unchanged.
- Path JSON includes `"influence": <number>` per node; old paths missing the key default
  to `1.25`; values clamp to `0.25..2.0` (non-finite/`<= 0` falls back to 1.25). New
  nodes default to 125% (so default paths are slightly tighter than legacy 100%).
- Tests: `camera_test` passes **242/242** (including the 5 new influence tests).

## Camera FOV (minimum 10°)

The Camera tab's FOV slider and the keyframe/node FOV controls now range **10..180**
degrees (previously 20..180): the top **Camera FOV** slider, the selected node's
**Node FOV** slider, live-captured FOV clamping, path import/JSON clamping, and dolly
pose clamping all use 10..180. **Reset FOV 70** and the **Release** hold button are
unchanged.

## Replay selector (`REPLAYS - Demo Library`)

The overlay's **REPLAYS - Demo Library** selector merges demo sources. It also scans the
iris Replay Library (unchanged from 1.3.3):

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
- Fails safe: hook/init failure leaves rendering untouched.

## VISUALS tab (collapsible ReShade-style effect menus)

The Visuals tab is reworked into collapsible effect groups. Each effect group header is
a tree row (arrow + label, click to open/collapse) with an **enable checkbox on the same
row** that stays visible and clickable even while the group is collapsed:

| Group header | Enable field | Notes |
| --- | --- | --- |
| **Looks / Visual Presets** | — (collapsible only) | Preset combo (Default + saved looks), name box, **Save**, **Load**, **Delete**, **LOG MODE (flat log-like)**, **Default**, **Reset All Visuals**; `looks.json` is preserved. |
| **Post-processing** | `post_enabled` | Exposure, contrast, saturation, temperature, tint, shadows, highlights, sharpen, vignette, film grain, chromatic aberration, depth mode. |
| **SSAO** | `post_ssao` | Radius, strength, bias, samples, and **Protect bright FX from AO** (`post_ssao_protect_fx`, default **ON**, reset `x`) — requires Post-processing + captured depth. |
| **SSR / Ray Tracing** | `post_ssr` | Master switch for SSR reflections + RT GI; SSR strength, steps, max distance, thickness, RT GI. |
| **Depth of Field** | `post_dof` | CinematicDOF v1.2.10: auto-focus, autofocus point/cue, manual focus plane, aperture, focal length, blur, and collapsible **Cinematic DOF advanced** (per-value reset still available). |
| **Engine render options** | — (collapsible only) | Existing engine render options (fog, compute fog, shadows, anisotropic filtering, quality sliders, gamma/brightness/contrast, **Restore Game Defaults**). |

Per-value `x` reset buttons and the open/collapsed state of each group are preserved
(open state persists across frames/tab switches). Group checkboxes are disabled while
their parent (e.g. Post-processing) is off, but remain visible and clickable when a
group is collapsed. `looks.json` still stores the new autofocus fields too.

### LOG MODE (flat log-like)

The **Looks / Visual Presets** group has a **`LOG MODE (flat log-like)`** checkbox: a
session-only preset-style toggle for a flat LOG-like camera profile.

- **Enabling** snapshots the current post grade and `post_enabled`, turns
  Post-processing on, and sets the post sliders to: exposure **0.35 EV**, contrast
  **0.72**, saturation **0.55**, temperature **-0.08**, tint **0.04**, shadows **0.18**,
  highlights **-0.22**, sharpen/vignette/film grain/chromatic aberration **0**
  (apply note: `Log Mode applied (flat LOG-like grade; tweak sliders freely)`; an
  amber `LOG-like grade active - tweak sliders freely` line shows while active).
  DOF, SSAO, SSR and engine options are untouched.
- **While active**, the Post-processing sliders can be tweaked freely.
- **Unchecking** restores the exact previous post settings, including `post_enabled`
  (`Log Mode off (previous post settings restored)`).
- **Loading a look**, **Default**, **Reset All Visuals**, **Reset Post**, or switching
  the preset combo clears the Log Mode flag and keeps the loaded/reset values — it does
  not restore the old snapshot.
- `looks.json` stores the current values normally; the Log Mode flag itself is not
  persisted.
- It is a **stylized LOG-like grade** for the 8-bit SDR backbuffer, not true log dynamic
  range (the backbuffer cannot capture real log dynamic range).

### SSAO: Protect bright FX from AO

The SSAO group has a **Protect bright FX from AO** checkbox (`post_ssao_protect_fx`,
default **ON**, per-value reset `x`, console `post_ssao_protect_fx=0|1` / alias
`ssao_protect_fx=0|1`). When on, the overlay SSAO shader masks AO on bright/additive gun
FX (muzzle flashes, glows): it derives a per-pixel mask from the pre-AO perceptual scene
colour peak (`smoothstep(0.65, 0.92, peak)`) and blends AO back to 1.0 on bright pixels
so flashes/glows stay bright. Dark and mid-tone geometry (peak below 0.65) is unchanged;
turning it off restores the exact legacy AO output. This approximates AO sitting under
game FX — engine/game FX ordering itself is not changed. (The mask is a brightness gate
with no temporal/depth test: very bright ordinary surfaces are also protected, and
emissive FX dimmer than 0.65 peak still receive AO.)

## Autofocus controls & visual cue (Depth of Field group)

When Post-processing and Depth of Field are enabled, the **Auto-focus** checkbox
(`post_dof_autofocus`, default true) focuses on the AF point instead of the fixed
Manual focus plane. New 1.4.0 controls:

| Control (UI label) | JSON field | Range | Default | Meaning |
| --- | --- | --- | --- | --- |
| **Show autofocus point** | `post_dof_show_af` | bool | `true` | Draws a subtle AF ring + center dot (and corner ticks, plus a small `AF` label when the editor is open) on screen at the autofocus point while DOF autofocus is on. Drawn over the game in both scorebar-only and editor modes. |
| **Auto-focus point X** | `post_dof_af_x` | 0..1 | `0.5` | Normalized horizontal AF point (0 = left, 1 = right). |
| **Auto-focus point Y** | `post_dof_af_y` | 0..1 | `0.5` | Normalized vertical AF point (0 = top, 1 = bottom). |
| **AF circle radius** | `post_dof_af_radius` | 0.01..0.35 | `0.06` | Radius of the AF sampling circle and the on-screen ring cue as a fraction of the shorter screen side. |
| **Focus change time (s)** | `post_dof_af_time` | 0.05..2.0 | `0.35` | How long focus takes to change and settle (seconds). Frame-rate-independent smoothing uses the elapsed frame time (`alpha = 1 - exp(-dt / (time / 3.2))`, so ~96% settled at `time`); lower = snappier pull, higher = slower breathing focus. |
| **Natural refocus** | `post_dof_af_natural` | bool | `true` | Irregular micro focus blips with slight overshoot and settle instead of a clean linear pull, with random/organic timing. |
| **Autofocus exaggeration** | `post_dof_af_exaggeration` | 0..100 (%) | `30` | Autofocus search intensity: 0% = stable/clinical, 25% = barely perceptible, 50% = natural smartphone blips, 75% = pronounced hunting/slight focus breathing, 100% = exaggerated struggling AF with repeated corrections. |

How it behaves:

- The DOF shader samples the AF circle around the configured X/Y/radius (a pixel-space
  circle where radius is a fraction of `min(width, height)`; 13 taps — center + 8 outer
  ring at radius + 4 inner ring at 0.5x radius — trimmed mean), not just the exact
  center pixel; the visual cue uses the same position/radius so the ring matches the
  sampled area.
- Focus smoothing is time-based (quadratic-performance-counter `dt`, clamped 1..200 ms)
  so the settle speed is frame-rate independent.
- DOF backend synthetic harness: 67/67 tests pass (including SSAO-FX checks); natural
  refocus bypass at natural-off/0% is bit-exact (zero bias).
- **Natural refocus + exaggeration** adds a host-side randomized, asymmetric blip to
  the measured auto-focus target (never the manual focus plane): slower focus loss
  (~38–48% of the blip), faster recovery crossing sharp with a slight opposite-sign
  overshoot, then a short settle with a subtle underdamped dip. Timing is randomized
  (mean interval shrinks from ~4.2 s at low values to ~0.75 s at 100%, with jitter and
  occasional longer pauses), repeated hunt chains become likely only at high
  exaggeration (above ~55%), and above ~55% a slow low-pass "breathing" drift adds
  slight focus-plane wander. There is no fixed periodic oscillation.
- **Bypass:** when Natural refocus is unchecked or exaggeration is 0% (or autofocus is
  off), the scheduler resets and contributes exactly zero bias (stable focus). Changing
  these values while enabled starts a fresh randomized schedule.
- Console commands accept the same fields: `post_dof_show_af=0|1`, `post_dof_af_x=0..1`,
  `post_dof_af_y=0..1`, `post_dof_af_radius=0.01..0.35`, `post_dof_af_time=0.05..2`,
  `post_dof_af_natural=0|1`, `post_dof_af_exaggeration=0..100`.

## WORLD tab (`WORLD / Environment`)

1.4.0 adds a fifth top tab **WORLD** (display order `REPLAYS`, `CAMERA`, `VISUALS`,
`WORLD`, `RECORD`; `RECORD` keeps enum value 3 for status/command compatibility).
Its panel heading is `WORLD / Environment`, followed by a status line (live:
`Scanning map lighting...` while attaching, then `Map lighting attached` / the backend
status string, or `World lighting not attached`; the preview app shows a mock
`preview (mock) - map lighting` status) and this note:

> OW 1.74 has no weather table/state. These are confirmed map lighting, sun, ambient
> and fog controls; changes restore automatically when the overlay hides or the replay
> exits. Lighting adaptation settles in about 1-2 s.

Controls are disabled until map lighting attaches. Values initialize from the map's
per-attach originals (not hard-coded; natives vary by map). Collapsible sections, each
value with a per-row `x` reset to the map original:

| Section | Controls (UI label) | Range | What it does |
| --- | --- | --- | --- |
| **Sun** | `Sun rotation (azimuth delta)` | -180..180 deg | Rotates the rendered sun about world up (Z) relative to native azimuth (0 = native). Strongly changes lighting/shadows. |
| | `Sun elevation delta` | -55..55 deg | Tilts the sun up/down from native elevation (backend clamps absolute elevation ≤ 80 deg). |
| | **Reset Sun** button | | Sets both sun deltas back to 0 (map native sun). |
| **Sky / Ambient colour** | `Ambient / sky R`, `Ambient / sky G`, `Ambient / sky B` | 0..8 each | Absolute rendered ambient/sky colour (HDR RGB). Strong effect. |
| **Lighting / Exposure** | `Exposure / lighting A` | 0.03..0.50 | Global lighting/exposure scalar A; very strong (saturates around 0.36). |
| | `Exposure / lighting B` | 0.03..1.00 | Global lighting/exposure scalar B; strong. |
| | `Brightness` | 0.05..1.00 | Global brightness scalar C; strong. |
| | `Exposure boost (strong)` | 0.02..0.50 | Global exposure scalar D; strongest brightness scalar. |
| | `Tone bias` | -0.50..0.50 | Subtle-to-moderate tone bias. |
| | `Shade / tint A`, `Shade / tint B` | 0..1.5 each | Moderate sky/light shade/tint colour scalars. |
| **Fog** | `Fog enabled` | bool | Engine `FogEnabled` (shared with Visuals → Engine render options `eng_fog`; single writer, restored to map original). |
| | `Compute fog` | bool | Engine `ComputeFogEnabled` (shared with Visuals → Engine render options `eng_compute_fog`). |
| | `Local fog detail` | 1..4 | Engine `LocalFogDetail` (native usually 4); visible effect is **UNVERIFIED** (4→1 showed no change in live probes). |
| **Reset World** button | | | Resets every sun/ambient/lighting field to map natives and resets the fog/local-fog mirrors to map originals. |

Notes:

- The Lighting/Exposure section displays `Behavioural labels (engine parameter names are
  stripped).` The exact engine parameter names for the seven scalars are not present in
  the binary; ranges and effects were live-probed (`CONFIRMED` within probed values,
  exact parameter identity `UNVERIFIED`). Shade A/B values above native 1.0 are
  `UNVERIFIED` (backend clamps to 1.5).
- The Fog section uses the engine Render-options fields (same fields as Visuals →
  Engine render options), so there is only one writer; these rows restore to the map's
  original option values.
- `looks.json` also persists the local-fog-detail mirror (`eng_local_fog_detail`,
  clamped 1..4, missing key defaults to 4); the World settings themselves are
  session/map state initialized from map originals on each attach.

### Live backend (OW 1.74 map lighting)

- **What was actually found:** OW 1.74 has **no weather table, weather state, or weather
  option** (no `weather`/`Weather`, `Exposure`, `Tonemap`, `TIME_OF_DAY`, `CLOUD`,
  `Lightning` engine strings). `MAP_PLACEABLE_FOG` / `MAP_PLACEABLE_POSTPROCESSING` /
  `MAP_PLACEABLE_LIGHT` exist only as CASC map-placeable type-name strings with no
  editable runtime table. "Fog", "Fog Density", "Fog Density Particles" are render-pass/
  label names only. The WORLD tab therefore exposes confirmed map lighting, sun,
  ambient and fog controls rather than a weather system.
- **Lighting object:** a unique `LIGHTINGDATA` chunk object found by its vtable RVA
  `0x27a7e70`. `obj+0x60` is the unit sun direction actually consumed by the renderer
  (Z-up; rotation about Z and elevation change the frame and restore exactly);
  `obj+0x34` is the derived rendered ambient/sky RGB; seven effective lighting/exposure
  scalars live at `+0x90`, `+0x94`, `+0xcc`, `+0xd0`, `+0xf0`, `+0x100`, `+0x104`
  (single-field writes read back and exact originals are restored).
- **Engine options:** `FogEnabled` (object RVA `0x3228930`, value `0x3228968`),
  `ComputeFogEnabled` (`0x32282a0` / `0x32282d8`), and `LocalFogDetail`
  (`0x3228f10`, value RVA `0x3228f48`, 1..4) — value + pending bytes written and
  restored. The lighting env record and holder copies are derived/transient and are
  never written.
- **Attach/apply/restore model:** attach scans committed writable memory for the
  `LIGHTINGDATA` vtable on a background thread (~2.7 s without ref diagnostics) so it
  never blocks Present; the host applies one changed field per frame with immediate
  readback (rollback on mismatch) and restores one field at a time; **all changes
  restore automatically when the overlay hides or the replay exits** (and on DLL
  unload best-effort). Lighting adaptation in the engine takes about 1-2 s to settle
  visually even though bytes restore immediately.
- **Caveat:** the live host path (async worker attach / apply / restore inside the
  overlay DLL) is **compile-verified** and the backend was live-probed separately with
  an external-PID harness (single-field and multi-field apply/readback/exact restore),
  but the full overlay attach → apply cycle in a live game has **not yet been
  exercised** end-to-end. Overlay/engine tests (`camera_test` 242/242, `adapter_test`
  42/42) and the DOF/SSAO harness pass; verify WORLD controls in-game before release.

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
  text/brand byte scan (binaries are copied as-is). The 1.4.0 rebuild changes
  `ow2_overlay.dll` (**11,356,160 bytes / 10.83 MiB**, SHA-256
  `5b3cfafcce39538284bb1022c7c3b8ca30335ad8f81d0b0b90cc344d05f44a77`; the overlay
  group is 5 files / 12,093,213 bytes / 11.53 MiB; OpenWatch runtime, MSVC runtime DLLs,
  and `overlay\NOTICE.txt` are unchanged from 1.2.x/1.3.3).
- Historical: the 1.3.3 rebuild was 11,292,672 bytes, SHA-256
  `3c0cc2c831a6dfc09fa361a880a7f268256cab910518502acc36bd9cd7ad0989`.

## Verification

- Engine/core tests: `camera_test` **242/242 PASS** (includes the 5 new per-keyframe
  influence tests); `adapter_test` **42/42 PASS**.
- DOF/autofocus + SSAO-FX synthetic harness: **67/67 PASS** (AF sampling/gradient/radius/
  time/natural bypass, SSAO protect-on/off pixel checks, shader compile PS 15/15 + VS
  3/3); Dolly completion harness PASS (default release + opt-in hold); looks/world
  round-trip harness PASS (`eng_local_fog_detail`, `post_ssao_protect_fx`, AF fields).
- Launcher offline selftest: **104 checks** total; observed **96/104** on the final
  launcher while the user's live `openwatch.exe` was running because the 8 sync/delete
  checks are process-gated on no running OpenWatch — run with Play Offline/OpenWatch
  stopped for the full pass.
- WORLD live backend: external-PID harness single-field and multi-field apply/readback/
  exact restore PASS; full overlay attach/apply live path compile-verified only (see
  caveat above). UI screenshots verified 5 tabs fit at 1024x576.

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
