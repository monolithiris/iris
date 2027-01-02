# Replay Editor Overlay (`overlay\ow2_overlay.dll`)


**v1.7.0 overlay update (authoritative):** the overlay is rebuilt for 1.7.0 with the
qUINT post-processing suite (Lightroom, Bloom, Deband, MXAO, Sharp, SSR, ADoF),
clean-room RTGI Diffuse, bright-FX protection for in-engine muzzle-flash/light-FX
sprites (restored above MXAO/SSR/RTGI/Sharp under ADoF), ADoF depth/focus fixes,
F1 seek-bar-only toggle (H alias), Record Settings capture range markers at the top,
aligned key hints, and full `looks.json` toggle persistence. The canonical
**REPLAYS - Replay Library** panel from 1.6.0 remains: old
`Documents\demos`/`ReplayArchive` scanning, duplicate `[Downloaded]`/`[Exported]` rows
and Import/Export buttons are removed; the panel is a read-only view of the Iris library
via `IRIS_LIBRARY_DIR`/`IRIS_HOME\data\replays` plus healthy Play Offline store
recordings from `<home>\state\local\replays\index.json`. Rows show `Offline ready`,
`Not synced`, or `Career only (not in library)`, and loading is gated on a healthy store
entry. Live modules accept both `Overwatch.exe` and `mygame.exe` as the host module; the
overlay loader's HTTP manifest preflight tries WinHTTP and falls back to a direct
loopback Winsock probe so mode-3 loading works inside the game process. Exact overlay
size/hash for a release are recorded in the generated release notes, fingerprints and
payload manifest (historical v1.4.1 figures below are superseded). The remaining tabs
(CAMERA, VISUALS, WORLD, RECORD) are documented below.

iris 1.4.1 bundles the native camera/replay editor overlay as
`overlay\ow2_overlay.dll`. It is prebuilt and shipped byte-for-byte in the
installer/portable zip, and installed next to the launcher. No overlay build step is
required for a iris release. The overlay DLL was rebuilt for 1.4.1 (WORLD
single-writer fog fix, Reset Fog / Reset World preserving Visuals fog, short WORLD status;
centralized `app_paths`/`IRIS_HOME` paths, neutral strings and `IRIS_*` env vars; key
policy so reserved seeking/timeline/keyframe/capture keys pass through; FOV/roll view-hook
warning; title/About iris 1.4.1 — see below). The 1.4.0 feature set remains: FOV minimum
10°, **H** seek-bar toggle, reworked collapsible Visuals tab, LOG MODE, autofocus
controls + visual cue, SSAO bright-FX protection, per-keyframe camera influence, Dolly
completion pose release, and the **WORLD** environment tab. Its injection behavior,
config keys, and notices are unchanged from 1.4.0 (and 1.2.x/1.3.3). The overlay's
**REPLAYS - Demo Library** selector still lists iris library demos with friendly
`[Iris] <name>` labels (unchanged from 1.3.3; see `docs\LIBRARY.md`). The v1.4.1 DLL is
**11,385,344 bytes**, SHA-256
`eeb05302115f70c6315a27361e5d895dc791f3ead2748dc692d5ccaa14a53d1d`; exact release values are
also generated into `release\dist\fingerprints.json` / `RELEASE_NOTES.md`. Historical
v1.4.0/v1.3.3 overlay sizes and hashes were superseded by v1.4.1 and are recorded in the
historical release assets/notes, not maintained here.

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
(**F1** toggles only the bottom seek bar; **H** is the alternate toggle). The bottom scorebar/timeline is the seeking bar.
The on-screen key-hint row and the **File → Controls** list are updated for 1.4.0.

**Key policy:** while Iris is injected, **F1** and **Space** are consumed before the game
sees them, regardless of whether the overlay is visible. **F1 toggles only the bottom seek
bar** (same effect as H; it does not hide the whole overlay and does not release FOV/roll/
Dolly/visual settings). Space controls Iris playback (or resumes a paused recording); the
game's Space POV toggle and F1 player-1 shortcut are suppressed, so switch players from the
game's on-screen player list instead. The overlay window consumes the other overlay-owned
**non-reserved** keys (F2–F4, Insert, grave) while visible and not typing. Reserved keys —
K/L/J, H, arrows, 1–4, Delete, B/N, O and dolly/keyframe/timeline/capture keys — pass
through unchanged. Hiding the entire overlay is available from the Debug menu (`Toggle
Overlay`), console `toggle`, or the Debug panel `Eject / Hide Overlay` button. The overlay
does not steal keys while typing in a text field.

| Key | Action |
| --- | --- |
| **Insert** | Open/close the editor panel (menu bar, HUD, right-hand tab panel) |
| **F1** | Toggle ONLY the bottom seeking bar hidden/shown (does not hide the overlay or release FOV/roll/Dolly/visual settings) |
| **H** | Alternate toggle for the bottom seeking bar (scorebar/timeline) hidden/shown; a notification shows `Seek bar hidden (press F1 or H to show)` / `Seek bar shown`. Transport hotkeys keep working while it is hidden. |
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

## Replay selector (`REPLAYS - Replay Library`)

v1.6.0 replaces the old Demo Library selector with a read-only **Replay Library** panel:

- Lists complete entries from the canonical Iris library (`<root>\<match-id>\replay.prp` + `meta.json` name, labeled `[Iris] <name>`) and healthy Play Offline store recordings not present in the library (`[Recording] <id8>`, labeled `Career only (not in library)`).
- Availability: `Offline ready` (healthy matching store entry) or `Not synced`; the launcher shows whether a replay is also visible in Career (`Career: visible` / hidden reason).
- `Load Replay` is enabled only when `store_ready`; loading through mode-3 HTTP was live-verified (including dolly seek). Not-ready entries are refused with an explicit message instead of using the direct-file fallback.
- Removed: legacy `Documents\demos`/`ReplayArchive` scanning, mirroring, `library.json`, and the old Import/Export buttons. Legacy user recordings are adopted by the launcher.
- Library root resolution: `IRIS_LIBRARY_DIR`, else `IRIS_HOME\data\replays`, else `%USERPROFILE%\Documents\Overwatch\iris\data\replays`; store index under `<home>\state\local\replays\index.json`. Nothing is written by this panel.

## VISUALS tab (collapsible ReShade-style effect menus)

The Visuals tab is reworked into collapsible effect groups. Each effect group header is
a tree row (arrow + label, click to open/collapse) with an **enable checkbox on the same
row** that stays visible and clickable even while the group is collapsed:

| Group header | Enable field | Notes |
| --- | --- | --- |
| **Looks / Visual Presets** | — (collapsible only) | Preset combo (Default + saved looks), name box, **Save**, **Load**, **Delete**, **LOG MODE (flat log-like)**, **Default**, **Reset All Visuals**; `looks.json` is preserved. |
| **Post-processing (Lightroom)** | `post_enabled` | qUINT Lightroom: exposure, contrast, saturation, temperature, tint, vibrance, shadows/highlights/blacks/midtones/whites curves, gamma, black/white levels, collapsible 7-band **Color mixer**, collapsible **Vignette** (amount/radii/curve/size/center/color/blend), and depth mode. Legacy film-grain/chromatic-aberration sliders were removed with the qUINT swap. |
| **Bloom (qUINT)** | `post_bloom` | qUINT Bloom: intensity, curve, saturation, adaptation strength/exposure/speed/mode, tonemap compression. Requires Post-processing. |
| **Deband (qUINT)** | `post_deband` | qUINT Deband: search radius, bit depth, auto bit depth, mode (None/Dither/Deband), sky only. |
| **Sharpen (qUINT)** | `post_sharp` | qUINT Sharp: strength, depth mask, RMS mask, mode (Chroma/Luma). |
| **MXAO (SSAO, qUINT)** | `post_ssao` | qUINT MXAO: sample quality preset, radius, normal bias, SSAO amount, render scale, fade start/end, blend type, debug view. Requires Post-processing + captured depth. |
| **SSR (qUINT)** | `post_ssr` | qUINT SSR: reflection intensity, FOV (0 = camera), Fresnel exponent, fade distance, ray increment, accept range, jitter amount, filter size, relief amount/scale. Requires Post-processing + captured depth. |
| **RTGI Diffuse** | `post_rtgi` | Clean-room ray-traced diffuse GI + AO following the iMMERSE Pro RTGI (Diffuse) guide: quality, object thickness (default 0.25), AO intensity, bounce intensity, ambient light (default 1.0), fadeout, smoothed normals/radius, debug view (Off / Diffuse RTGI / Validation Layer). Requires Post-processing + captured depth. |
| **Depth of Field (qUINT ADoF)** | `post_dof` | qUINT ADoF: auto-focus, AF point/radius/speed, manual focus distance (m), near/far blur curves, hyperfocus, render scale, shape radius, smoothening, bokeh intensity/mode, and collapsible **ADoF advanced** (vertices, quality, curvature, rotation, anamorphic, chromatic aberration). |
| **Engine render options** | — (collapsible only) | Existing engine render options (fog, compute fog, shadows, anisotropic filtering, quality sliders, gamma/brightness/contrast, **Restore Game Defaults**). |

Per-value `x` reset buttons and the open/collapsed state of each group are preserved
(open state persists across frames/tab switches). Group checkboxes are disabled while
their parent (e.g. Post-processing) is off, but remain visible and clickable when a
group is collapsed. `looks.json` stores all visual fields and toggle states, including
effect enable checkboxes, sub-option checkboxes, engine render toggles, autofocus
fields, and the view/preview toggles (`show_path`, `show_nodes`, `show_gizmo`,
`show_hud`, `filmtweak_enabled`).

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

### qUINT post suite + RTGI Diffuse

The overlay post stack (`replay_visual_post.cpp`, embedded shaders in
`replay_quint_shaders.h`) runs standalone D3D11 ports of the qUINT suite plus a
clean-room RTGI Diffuse pass. Pipeline order: scene convert -> Lightroom LUT bake +
apply -> Bloom -> Deband -> (bright-FX snapshot) -> MXAO -> SSR -> RTGI Diffuse ->
Sharp -> bright-FX restore -> ADoF -> backbuffer output. Depth effects require
captured game depth and are skipped (color effects keep running) when depth is
unavailable. All passes are fail-safe and restore full D3D11 state.

- **Legacy compatibility:** `looks.json` keys and console commands for the old
  fields remain accepted. `post_sharpen > 0` maps to qUINT Sharp strength; the old
  SSAO/SSR/DOF fields map to their qUINT counterparts where applicable.
  `post_ssao_protect_fx` (default true) restores bright in-engine muzzle-flash/light-FX
  sprite pixels from a pre-depth snapshot on top of MXAO/SSR/RTGI/Sharp, while ADoF
  still runs last so the sprites remain under the DOF layer. `post_grain`, film-grain
  and legacy CinematicDOF-only fields are kept for looks compatibility but are no-ops.
- **MXAO** runs the standard-quality AO path (High-Quality/IL/two-layer/optional
  smooth-normals preprocessor branches are not enabled); **ADoF** runs without the
  optional optical vignette; **Lightroom** omits the histogram/clipping/curve debug
  overlays and external LUT file loader; **Bloom** uses the default 5-tap kernels and
  persistent adaptation history.
- **RTGI Diffuse:** clean-room implementation of the guide's behavior with no
  proprietary source or Launchpad/texture assets: half-res cosine-hemisphere diffuse
  trace with binary depth refinement + silhouette guard, two edge-aware denoise passes,
  full-res composite (`scene * ambientLight * AO + bounce * AO * indirect * albedo`,
  indirect luminance clamped to the source luminance). Debug view 1 outputs the
  diffuse GI layer; view 2 tiles depth, diffuse, normals, and albedo. Smoothed normals
  approximate the Launchpad normal smoothing feature; no temporal optical flow is used.
- **Attribution:** qUINT Bloom, Deband, Lightroom, MXAO, Sharp, SSR, ADoF by
  Marty McFly / Pascal Gilcher (standalone ports; original notices preserved in the
  shader headers and NOTICE.txt). RTGI Diffuse inspired by the public iMMERSE Pro
  RTGI (Diffuse) documentation at guides.martysmods.com.

## Autofocus controls & visual cue (Depth of Field group)

When Post-processing and Depth of Field are enabled, the **Auto-focus** checkbox
(`post_dof_autofocus`, default true) focuses on the AF point instead of the fixed
Manual focus plane. New 1.4.0 controls:

| Control (UI label) | JSON field | Range | Default | Meaning |
| --- | --- | --- | --- | --- |
| **Show autofocus point** | `post_dof_show_af` | bool | `true` | Draws a subtle AF ring + center dot (and corner ticks, plus a small `AF` label when the editor is open) on screen at the autofocus point while DOF autofocus is on. Drawn over the game in both scorebar-only and editor modes. |
| **Auto-focus point X** | `post_dof_af_x` | 0..1 | `0.5` | Normalized horizontal AF point (0 = left, 1 = right). |
| **Auto-focus point Y** | `post_dof_af_y` | 0..1 | `0.5` | Normalized vertical AF point (0 = top, 1 = bottom). |
| **Auto-focus radius** | `post_dof_af_radius` | 0..1 | `0.6` | qUINT ADoF autofocus sampling radius (10x10 grid around the AF point); the cue ring uses the same center/position. |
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
| | **Reset Fog** button | | v1.4.1: restores only WORLD's fog rows (`Fog enabled`, `Compute fog`, `Local fog detail`) to map originals. |
| **Reset World** button | | | Resets every sun/ambient/lighting field to map natives; since v1.4.1 it **preserves independently configured Visuals fog** (`eng_fog`/`eng_compute_fog`/`eng_local_fog_detail`) instead of resetting the fog mirrors. Use **Reset Fog** for fog. |

Notes:

- The Lighting/Exposure section displays `Behavioural labels (engine parameter names are
  stripped).` The exact engine parameter names for the seven scalars are not present in
  the binary; ranges and effects were live-probed (`CONFIRMED` within probed values,
  exact parameter identity `UNVERIFIED`). Shade A/B values above native 1.0 are
  `UNVERIFIED` (backend clamps to 1.5).
- **Single-writer fog (v1.4.1):** the Fog section uses the same engine Render-options
  fields as Visuals → Engine render options, with one authoritative writer. `WorldRuntime::apply`
  enforces only the fields in its own mask (`params.fields` plus `restore_mask`, bits
  0..8 for the WORLD host), so unset lighting fields never read/restore/write fog;
  disabling WORLD or `restore_all()` still restores all fields including fog. Reset Fog
  and the per-row resets restore map originals; `Reset World` no longer touches Visuals
  fog. Repeated fog toggles persist across lighting applies; hide/replay-exit detach and
  re-attach/map change are covered by the fake-memory WORLD harness (109/0).
- **Short status (v1.4.1):** the WORLD header shows a concise status
  (`Map lighting attached (scan 2.7 s)` / `Not attached: …` / `Applying N fields`);
  the full backend summary remains in the tooltip and Debug panel. Duplicate WORLD
  scanning text was removed.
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
  but no live game session was run for v1.4.1. The WORLD runtime behavior (single writer,
  fog persistence, reset, detach/re-attach/map change) is covered by the fake-memory
  in-process harness (`world_runtime_test` 109/0); verify WORLD controls in-game in a
  future authorized live session.

## Config, paths and environment (v1.4.1)

The overlay resolves all of its runtime files through the centralized `app_paths` module
(`src\ui\app_paths.{h,cpp}`), with no hardcoded user/developer paths or old brand strings:

- **Home resolution order:** `IRIS_HOME` → decoded legacy home environment variable →
  `%USERPROFILE%\Documents\Overwatch\iris` → `%TEMP%\iris`. The launcher sets `IRIS_HOME`
  (and `IRIS_HOME`/`IRIS_LIBRARY_DIR`) in the child environment when it starts Play
  Offline; a standalone/manual injection falls back to the documented default or temp home.
- **Layout under `<home>`:** `looks.json`, `dolly_path.json`, `streams\`,
  `logs\{overlay,binding,fov,playback,seek,replay_loader,ui_preview,migration}.log`,
  `overlay\{overlay.cfg,overlay_cmd.txt,overlay_status.txt,loader_cmd.txt,loader_status.txt}`,
  `temp\overlay_shot.bmp`. Editor/looks/keyframes/capture output defaults, overlay/live/
  loader logs + command/status/config files, the stream recorder fallback and the preview
  log all use this layout.
- **Environment variables (renamed in 1.4.1):** `IRIS_FOV_LOG`, `IRIS_PLAYBACK_LOG`,
  `IRIS_SEEK_LOG`, `IRIS_PLAYBACK_SEEK_MODE`, `IRIS_LIVE_FORCE_GEOMETRY`. Legacy env names
  are no longer read; update external harnesses/scripts to the `IRIS_*` names and the new
  `<IRIS_HOME>` layout.
- **Legacy settings migration:** if a legacy `looks.json` exists and the new home has none,
  it is **copied** (never moved or deleted) to the new home; the action is logged to
  `logs\migration.log` and noted in VISUALS status. Existing originals stay untouched.
  No other legacy settings files existed beyond `looks.json`.
- **Unavailable camera warning:** when the render-view hook/FOV path is unavailable, the
  CAMERA tab, HUD and Debug show
  `FOV/roll view hook unavailable - FOV/roll controls may not apply`, and `set_fov`
  status/log notes the unavailability. Title/About show **iris 1.4.1**.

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
- The overlay DLL is never brand-transformed; v1.4.1 copies it byte-for-byte and the
  exporter's binary-aware leak scan verifies the built overlay/preview/loader contain no
  old brand, local user paths or dev temp paths (0 hits). The v1.4.1 rebuild changes
  `ow2_overlay.dll` (**11,385,344 bytes**, SHA-256
  `eeb05302115f70c6315a27361e5d895dc791f3ead2748dc692d5ccaa14a53d1d`; overlay group
  5 files / 12,122,771 bytes; OpenWatch runtime group 41 files / 50,344,412 bytes; MSVC
  runtime DLLs unchanged; payload 47 files / 64,359,821 bytes).
- Historical v1.4.0/v1.3.3 overlay sizes and hashes were superseded by the v1.4.1 build
  and are not maintained in these docs; see the generated `release\dist\fingerprints.json`
  and `RELEASE_NOTES.md` for current values.

## Verification

- Engine/core tests (v1.4.1): `camera_test` **242/242 PASS**; `adapter_test` **42/42 PASS**;
  `v141_engine_test` **151 passed / 0 failed** (path resolver `IRIS_HOME`, alternate
  `USERPROFILE`, temp fallback, legacy looks copy migration original kept/no-overwrite +
  migration log, Editor defaults, Reset World preserving Visuals fog, short status, hotkey
  policy); `world_runtime_test` **109 passed / 0 failed** (fake in-process LIGHTINGDATA/
  Render-option memory: WORLD bits 0..8 never touch fog while fog differs; fog toggles
  persist across repeated applies; `enabled=false`/`restore_mask`/`restore_all`;
  hide/replay-exit detach + re-attach/map change restore behavior).
- Historical 1.4.0 harnesses (not re-run for 1.4.1): DOF/autofocus + SSAO-FX synthetic
  harness 67/67 (shader compile PS 15/15 + VS 3/3); Dolly completion harness PASS; looks/
  world round-trip harness PASS.
- Launcher offline selftest (v1.4.1): **135/135 PASS** clean with no OpenWatch running
  (104 previous checks + 31 new: export collision/staging, edit drafts, map/mode
  migration, paths, stale marker). The 8 sync/delete checks remain process-gated on Play
  Offline/OpenWatch stopped; v1.4.0's 104-check baseline cleanly passed 104/104.
- Live game/overlay session: **not run** for v1.4.1. WORLD behavior is covered by the
  fake-memory harness above and isolated `ui_preview` screenshots
  (`iris_overlay_v141_{world,world_detached,camera_warning,visuals}.png` in temp evidence);
  the full overlay attach/apply/restore path in a live game remains unexercised (see
  caveat above). UI screenshots verified 5 tabs fit at 1024x576.

## 21:9 mode (automatic Hor+)

OW 1.74's native 21:9 mode is Vert-: horizontal FOV is capped at ~103 deg and the
vertical FOV shrinks (70 -> ~55.5 deg at 2.389 aspect), cropping the view and the
viewmodel/gun. While Iris is injected and a replay is active in 21:9 content
(live render-view viewport aspect > 1.95), the render-view hook automatically forces
the projection to the live vertical FOV (camera FOV, 70 deg default), producing true
Hor+ ultrawide (~118 deg horizontal at 2.389 aspect) with the gun and full vertical
framing visible. It stays active with the overlay hidden; manual POV/Dolly FOV
overrides still take precedence; 16:9/16:10 projection is untouched. Status/log
fields: `hor_plus=1 view_fov=70 view_aspect=2.389 view_hfov=118.26`.

The first-person **viewmodel** is a separate render-view object (derived replay
RVO, near 0.01 / far 200). OW 1.74 also renders it Vert- (16:9 vertical FOV 60
deg shrinks to ~46 deg at 21:9), so even with the world fixed the gun appeared
~1.35x too large and cropped. Iris discovers that auxiliary view (same viewport,
near/far, vertical FOV path, shared context) and hooks it with an independent
FOV override: in 21:9 mode its vertical FOV is restored to the 16:9 60 deg
(horizontal ~108 deg), giving the same gun size/position relative to screen
height as 16:9 without clipping; 16:9 mode leaves it untouched. Status/log:
`vm_hook=1 vm_vfov=60.00 vm_hfov=108.11`.

The launcher's 21:9 mode uses the game's actual 21:9 content aspect (3440/1440 =
2.389) and sizes the window so the content fills it without bars: on a 1920x1080
desktop it writes `WindowedWidth=1920, WindowedHeight=797`, giving a 1904x797 client
that matches the 21:9 viewport exactly. `LimitAspectRatio` must stay `1` (setting it
to `0` makes the game pillarbox 16:9 instead).

**Render Scale:** before every Play Offline launch (21:9 or 16:9 mode) the launcher
snapshots the original `[GPU.6] GPUScaler` value from both `Settings\ow1Settings.ini`
and `ReplaySettings\ow1Settings.ini`, writes `GPUScaler = "2.000000"` (200%), and
stores the snapshot in `state\render-scale-200-backup.json`. When the game process
exits, only `GPUScaler` is restored to the original values (other in-game edits are
kept), the backup is deleted, and crash recovery restores a leftover backup on the
next launcher start when no game is running. This keeps the depth buffer working
(verified all six passes + visual post at 200%).

## RECORD tab (`Recorder` / `Record Settings`)

The RECORD tab has two sub-views:

- **Recorder** - live status, progress, frame/error counts, Accurate FPS state and
  replay-tick diagnostics; **Start Recording**, **Stop Recording**, **Resume** /
  **Cancel (keep frames)** while paused, and **Open session folder**.
- **Record Settings** - output root folder, session name (blank = auto
  `stream_YYYYMMDD_HHMMSS`, persisted in `settings.json`), desired FPS including
  accurate tick-stepped capture up to 600 fps, pass selection, gun/depth thresholds
  and 3D camera export (`camera.cam`, `camera.json`, `import_camera_ae.jsx`). The
  timeline capture range markers are shown at the top of the Record Settings stack.

Passes are listed line-by-line (Main, No post processing, Greenscreen sky,
Greenscreen gun POV (POV only), Normals, Depth); descriptions are in tooltips, and
**Hover preview** shows a pass live in the main view without changing recording
output. Each session writes `session.json` plus one folder per enabled pass
(`main\`, `nopost\`, `sky\`, `gun\`, `normals\`, `depth\`). Accurate FPS steps the
replay through the paused tick gate (~250 us clock polling) and freezes the replay
tick while paused; derived passes map the depth scene rectangle through the live
projection aspect ratio (configured Video aspect), so pillarboxed and letterboxed
scenes align at any resolution. Open-folder buttons from the injected game queue a
request that the launcher opens on the desktop.

## Dependencies and licenses

`ow2_overlay.dll` imports standard Windows components and the Visual C++ runtime:
`d3d11.dll` (and Direct3D 11's `dxgi.dll`), `D3DCOMPILER_47.dll`, `WINMM.dll`,
`IMM32.dll`, `SHELL32.dll`, `KERNEL32.dll`, `USER32.dll`, `MSVCP140.dll`,
`VCRUNTIME140.dll`, `VCRUNTIME140_1.dll`, and the UCRT. Windows 10 x64+ normally provides Direct3D 11
/ D3DCompiler_47; the Microsoft Visual C++ 2015-2022 x64 runtime is normally
present with the game/Windows. If injection fails, check `logs\overlay-inject.log`
and install the VC++ x64 redistributable.

Third-party components inside the DLL: **Dear ImGui** (MIT License, Copyright (c)
2014-2025 Omar Cornut), **MinHook / Hacker Disassembler Engine** (BSD 2-Clause), and
standalone D3D11 ports of the **qUINT** shader suite (Bloom, Deband, Lightroom, MXAO,
Sharp, SSR, ADoF; Copyright (c) Pascal Gilcher / Marty McFly, All rights reserved).
The full notices are installed as `overlay\NOTICE.txt` and shown on the installer
license page.
