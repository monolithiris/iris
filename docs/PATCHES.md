# iris patches to vendored OpenWatch

Source: vendored OpenWatch v1.0.8 snapshot in `vendor\openwatch` (license files included).
The patches below are applied in the vendored tree and are built by
`src\build\build_openwatch_win.py` into `vendor\openwatch\build\`.

## 1. Random hero-bot skins

Files: `internal/game/match/{deps.go,load.go,herobot.go,select.go,bot_skin_test.go}`.

- `Deps.BotSkins` is loaded from `data/lobby_items_174.json` (2,331 Skin unlocks across
  the 32 OW1 heroes).
- `addBot` and `switchHeroAt` assign a per-bot RNG-seeded random skin, avoid duplicates
  among active bots of the same hero, cache per `(bot, hero)`, and add a 1-in-8 golden
  weapon when graph data has it.
- Training-bot NPCs / `.bot <npc>` are unchanged (no catalog skins).
- Player skin paths, create records and replay recording are unchanged, so the recorded
  replay carries the bot's skin automatically.

Apply (development only, if re-patching a fresh snapshot):
`python docs\patches\apply_bot_random_skin.py` (idempotent) or
`git apply docs\patches\bot_random_skin.patch` from the repository root (the patch paths include `vendor/openwatch/`).
Details: `docs\BOT_SKINS_PLAN.md`.

## 2. `--signon-port` for `openwatch play`

File: `cmd\openwatch\play.go`.

Adds `--signon-port N` (default `app.DefaultSignOnPort` = 13726), validates it with the
other ports, and sets `cfg.SignOnPort = o.signonPort` in `serverConfig`. Needed because
the live OpenWatchLauncher SSH tunnel occupies 127.0.0.1:13726; iris passes 23726
so offline play works alongside it (or with defaults if free).

## 3. Fast local replay chunks (1.0.1)

File: `internal\replays\http.go`.

The remote-download pacer (`downloads = sendpace.New(2 << 20)`, shared across
non-loopback sends) is skipped for loopback clients (`if !loopback { downloads.Wait(...) }`).
Local Play Offline replay chunks (127.0.0.1) are not throttled to 2 MiB/s and load
near-instantly; remote downloads keep the shared 2 MiB/s pacer.

## 4. Replay list refresh (1.0.1)

File: `internal\lobby\handlers\replays.go`.

`51900`/`51902` refresh resends complete rows + records: an explicit refresh confirms
held rows and resends match-end rows the client may have ignored; `51802` records are
re-sent for held rows and new/unconfirmed entries get complete `51800` + `51802` + `51807`.
Replay rows therefore refresh when returning to the menu or opening Career > Replays
without creating another custom game.

## Rebuild

```powershell
# from the repo root (ensure Go 1.27.2+ and Git are on PATH)
$env:PATH = "<path-to-go>\bin;<path-to-git>\cmd;$env:PATH"
python src\build\build_openwatch_win.py
```

Outputs: `vendor\openwatch\build\{OpenWatchServer.exe,openwatch.exe,openwatch.dll}`
(gitignored). `openwatch.exe` is a copy of `OpenWatchServer.exe`. To refresh the
installable runtime payload and installer after rebuilding:

```powershell
python src\release\prepare_payload.py --repo . --out release\staging\payload --force
python release\build_installer.py
```

See `docs\INSTALL.md` for the build prerequisites/toolchain, `docs\PAYLOAD.md` for the bundled
layout, and `release\README.md` for release/CI details.

## Verification (this build)

- Bot skin unit test `TestABotKeepsARandomSkinOfItsHero` passed; `go vet` clean.
- `openwatch.exe serve` with the isolated port set and `OPENWATCH_CONFIG_DIR=state` started
  cleanly (bound 1119, 21119, 23724, 23726, 23727, 23728 TCP and 23730 UDP; replay route
  `http://127.0.0.1:23728/`) and was stopped.
- The bundled payload layout (`openwatch.exe`, `openwatch.dll`, `data\`, licenses) starts
  and discovers its root from the exe folder; see `docs\PAYLOAD.md`.
- 1.0.1: loopback replay HTTP chunks measured at ~85.5 MiB/s (30 MB in 0.34 s) vs the
  shared 2 MiB/s remote pacer; replay rows refresh on menu return / Career > Replays open
  (`51902` resends complete rows + records).
- Live end-to-end game launch (Play Offline) and in-game bot skin/replay view remain
  UNVERIFIED until a game session is started with the live game closed.
