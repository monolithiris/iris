# Random skins for OpenWatch hero bots — plan & patch notes

Status: patch applied in `vendor\openwatch` and built into the bundled OpenWatch runtime;
unit test and `go vet` passed on the patched tree (live in-game visual confirmation remains
UNVERIFIED; see Section 6). Original inspection used the upstream OpenWatch v1.0.8 snapshot,
and the five files this patch touches were hash-identical between that snapshot and
`vendor\openwatch` before patching.

Deliverables:
- `docs/BOT_SKINS_PLAN.md` (this file)
- `docs/patches/bot_random_skin.patch` (unified diff, paths `vendor/openwatch/...`)
- `docs/patches/apply_bot_random_skin.py` (idempotent fallback; targets `vendor\openwatch` by default)

## 1. Bot spawn path and where appearance is chosen

Chat commands (`internal/lobby/handlers/chat.go`):
- `.bot` handler `botCommand` lines 659-676; `.pocket` `pocketCommand` 680-686; `.ally` `allyCommand` 689-694.
- `spawnBot` lines 698-737 resolves the hero and calls `s.Game.SpawnBot(ctx, sess.Account().ID, hero.GUID, options)` at line 710.
- All three therefore use the same game-host call.

Game host -> match:
- `internal/gamehost/host.go:207-211` defines `SpawnBot`; `internal/game/server/host.go:774-783` delegates to the match's `Tester` interface (`SpawnBot` at server.go:154-162).
- `internal/game/match/testcommands.go:710-794` `Match.SpawnBot`: validates team/options, gets the spawnable hero/npc (`spawnable().Get(hero)` line 734), picks a slot (743), team (754-760), spot/yaw (761-767), builds `heroBot{...}` (771-774), then calls `m.addBot(owner, data, spot, yaw, slot, team, kind)` line 775. `.pocket`/`.ally` are marked via `companion := option.Pocket || option.Ally` (724) and `Follow`/`Pocket`/`roams` flags (725-727, 771).
- `internal/game/match/herobot.go:189-217` `Match.addBot` creates the bot as a normal `Player`: `newPlayer(m, slot, gamehost.PlayerSpec{Account, Name, Hero, Team}, hero, ...)` line 193. **No `Skins` are passed**, so `p.skins` is nil. It sets `p.bot` (195), spawn point (201), appends to `m.players` (208), `EnteredWorld` (211), starts the controller (212), and if it has no body calls `m.switchHero(p, hero)` (213-215).
- `newPlayer` (`internal/game/match/player.go:438-479`) puts `spec.Skins` into `identity.skins` line 442 (type at player.go:235; current body skin at player.go:282).
- `switchHeroAt` (`internal/game/match/select.go:966-1107`) sets `p.skin = p.skinFor(hero.GUID)` at line 1035. `skinFor` (`select.go:388-401`) returns, in order: a premade team ruleset's forced theme (`rule.Skins[hero]`), a mission's forced skin (`waves.host.Skin`), else **`p.skins[hero]`**. Bots had no map entry, so `p.skin` was always zero -> default look.
- Other bot kinds using the same `addBot` path: queue fillers (`fill.go:171`, can change hero through `stepHeroBots` herobot.go:259-260 and `fillerHeroAt` fill.go:346-356), custom-game AI players (`customai.go:111`), Workshop dummy bots (`dummybots.go:81`). They are all `*Player` hero bots.
- Training bots / map AI spawners (`internal/game/bots`, e.g. Practice Range `16B`) are NOT `Player`s: their body create is `Match.botCreate` (`entities.go:218-236`) and passes `gamehost.Skin{}` at line 235 with `m.botComponents(viewer, b)` (entities.go:334-339). They are NPC robot bodies with no catalog skins; left unchanged. `.bot <npc>` also lands in `addBot`, but the hero GUID has no catalog skins, so it stays default.

How a normal player's skin reaches records (the path bots can reuse):
- Lobby: `Server.PlayerSkins` (`internal/lobby/notify.go:211-221`) calls `Collection.Skin(profile, hero)` (`internal/content/loadout.go:52-66`): equipped item in loadout slot `+0x38` -> `catalog.Unlock.SkinTheme` -> `gamehost.Skin{Theme: int(SkinTheme)}`; weapon slot `+0x50` -> `Golden`.
- Matchmaker puts that map into `gamehost.PlayerSpec.Skins` (`internal/lobby/matchmaker/start.go:274`; field defined `internal/gamehost/types.go:186-188`), then `AddPlayer` -> `newPlayer` (match.go:528).
- `gamehost.Skin` is `{Theme int; Golden bool}` (`internal/gamehost/types.go:149-153`).
- Body create: `bodyCreate` (`entities.go:44-49`) -> `placedCreateAs` (`entities.go:61-77`) sets `o.SkinTheme, o.GoldenSkin = uint32(skin.Theme), skin.Golden` (line 75); same for own body `ownBodyCreate` (`entities.go:136-155`, line 153).
- Player entity component 75: `possessionOf` (`entities.go:598-622`) calls `p.appearanceOf(p.hero, p.skin)` (`select.go:408-414`): `theme = uint64(skin.Theme)` or `hero.DefaultTheme` if 0; `weapon = Graphs.SkinWeapon(theme, skin.Golden)`. Component 75 fields are `{hero, theme, weapon, hero, rowTheme}` (line 619).
- Other clients: `remoteBodyCreate` (`visibility.go:97-116`) -> `bodyCreate`; `showPossession` (`visibility.go:527-562`) sends component 75 from `other.skin`; lineup/hero-select preview uses `previewOf` (`select.go:403-406`), which calls `skinFor`, so it also reads `p.skins`.
- Voice/gender: `comms.go:611-616` uses `speaker.skin.Theme`; `comms.go:621-627` uses `p.skin.Theme`; `comms/tables.go:345-366` normalises the theme with `guidname.TypeSkinTheme | theme&0xFFFFFFFF` so both full GUID and index work.
- Play of the Game intro message: `potg.go:219` reads `star.skinFor(s.hero).Theme`.

So assigning a `gamehost.Skin` into a bot's `p.skins[hero.GUID]` before/at `switchHeroAt` is sufficient; every existing client record and preview path already reads it.

## 2. Skin fields and where the list comes from

Wire representation (same for players and bots):
- `world.Create` (`internal/game/world/frame.go:56-72`) sets flags `WithSkin|SkinTheme` when `SkinTheme != 0` and writes `uint32(SkinTheme & 0x7FFFFFFF)` (low 32 bits = theme index) plus `GoldenSkin` bit.
- The full 64-bit theme GUID (type `0x0A50000000000000`, `guidname/guidname_gen.go:1248-1251`) is used server-side for component 75's theme, `Graphs.SkinWeapon`, voice sets, and POTG.

Data source:
- `data/lobby_items_174.json` (`catalog.LoadItems`, `internal/catalog/items.go:57-97`; columns at line 54: `guid,type,rarity,hero,source,box,categories,theme,pair,golden`).
- Each unlock of type `"Skin"` has `Hero` (name) and `SkinTheme` (GUID from the `theme` column, parsed at items.go:126-136). `ItemDB.HeroByName` (`items.go:174-181`) maps the hero name to the hero GUID in the same file's `heroes` list.
- Measured in the source data: 55 heroes listed, 7131 unlocks, 2331 `"Skin"` rows across the 32 Overwatch 1.74 playable heroes (61-78 skins each); every skin has a non-empty `0x0A5...` theme; no duplicate theme within a hero; all 32 `game_heroes_174.json` hero GUIDs are present in the items hero list. Category mix: OWL 1551, Base 373, Legacy 200, LegacyOWL 192, Special 100, Limited 84, etc. Sources: OtherUnlocks 1691, LootBoxesUnlocks 608, LevelUnlocks 32.
- `C:\Overwatch\.build.info` reports `1.74.0.0.104319`, matching the `_174` data files.
- Per-hero skin themes are also read from the install's `STUHero.m_skinThemes` into `skinWeapons` in the graph data (`internal/game/stu/graphmap/collect.go:696-725`; consumed by `graph.Store.SkinWeapon`, `internal/game/script/graph/store.go:776-786`). No new data file is needed.

## 3. Patch design (minimal, 4 files + 1 test)

1. `internal/game/match/deps.go`
   - Add `BotSkins map[uint64][]gamehost.Skin` to `Deps` (hero GUID -> candidate skins).
2. `internal/game/match/load.go`
   - In `LoadDeps`, load `catalog.LoadItems(p.Data)` and build `botSkins` from all unlocks where `u.Type == "Skin" && u.SkinTheme != 0 && u.Hero != ""`, keyed by `items.HeroByName(u.Hero)`, value `gamehost.Skin{Theme: int(u.SkinTheme)}`.
   - Put it in `Deps.BotSkins`. Missing `lobby_items_174.json` yields an empty map (LoadItems treats missing file as empty).
3. `internal/game/match/herobot.go`
   - Add `assignBotSkin(p *Player, hero uint64) gamehost.Skin`:
     - returns cached `p.skins[hero]` if non-zero (stable across respawns and repeat bodies of that hero);
     - returns zero `gamehost.Skin{}` when the hero has no catalog skins (NPC/robot);
     - avoids themes already worn by other bots currently playing the same hero (`b != p && b.bot != nil && b.hero.GUID == hero`); falls back to the full list if all are used;
     - picks with `math/rand.NewSource(int64(uint64(m.seed) ^ uint64(p.account)*0x9E3779B97F4A7C15 ^ hero*0xBF58476D1CE4E5B9))` (same style as `fill.go:176-180`; per-match seed random unless `OW174_SEED` / `Settings.VoiceSeed` is set);
     - sets `Golden = true` on 1-in-8 draws only if `m.deps.Graphs.SkinWeapon(uint64(theme), true) != 0` (nil-safe; matches how player golden weapons use the theme's golden weapon);
     - stores the result in `p.skins[hero]`.
   - Call `m.assignBotSkin(p, hero.GUID)` in `addBot` right after `p.bot` is set, so controller/preview sees the skin before the first body.
4. `internal/game/match/select.go`
   - In `switchHeroAt`, before `p.skin = p.skinFor(hero.GUID)` (line 1035), call `m.assignBotSkin(p, hero.GUID)` when `p.bot != nil`. This covers fillers/AI players changing hero (new random skin for the new hero) and is a cheap cached call on every respawn. Premade team-rule and mission forced skins still win because `skinFor` checks them first.
5. `internal/game/match/bot_skin_test.go` (new)
   - Unit test for the picker: valid theme, stable across respawn, two bots of one hero get different skins while three are offered, hero without skins returns zero.

Effects by existing code: body create carries `SkinTheme`/`GoldenSkin`; component 75 carries theme/weapon (hero select preview, team list, end-board row, POTG); voice set/gender follows the skin; bot respawns keep the same skin.

What is NOT changed: lobby/profile storage, human players, NPC/robot `.bot` bodies, training bots (`botCreate` still `gamehost.Skin{}`), replay format/code, game data files. Because `addBot` is shared, hero bots in non-custom matches (fillers, custom AI, dummies) also get random skins; this is a bonus for replays, not gated on `custom.On`.

## 4. Replay recording check

- `startReplay` (`internal/game/match/replay.go:37-52`) calls `reel.Record(m.reels, ...)` on the per-viewer `reel.Views`.
- Every viewer's outbox is wrapped in `reelTap` (`player.go:543`); `reelTap.queueEntities` (`reels.go:28-50`) records the same `world.EntityUpdate`s queued to the client via `m.reels.Add(viewer.reelKey(), tick, ...)`.
- Bot bodies reach viewers through `remoteBodyCreate`/`showPossession`/`showPlayer` (`visibility.go:301-446`, `527-562`) and `spawnUpdates` (`visibility.go:32-77`); `p.shownToOthers()` (`visibility.go:79-84`) is true for a spawn hero bot (`p.inWorld()` includes `p.out != nil || p.bot != nil`). Their `Build` closures call `bodyCreate`/`possessionOf`, which read `p.skin`/`appearanceOf`.
- `reel.Record` (`internal/game/reel/replay.go:195-213`) flushes these updates into frames; `world.AppendRecord`/`writeRecord` (`internal/game/reel/file.go:753`) writes the create record, which includes the skin flag/theme/golden bits from `world/frame.go:61-72`. Therefore recorded create records carry the bot's skin, and replays (and kill cams/POTG, which are cut from the same views) show it. No replay code change needed.

## 5. Uncertainties / caveats

- Not tested against a live game client in this investigation (no game launched). All 2331 themes come from the same 1.74 `lobby_items_174.json` data the client uses; visual validity in the install should be checked live. If a theme lacks an entry in `Deps.Graphs.SkinWeapon`, component 75 omits the weapon GUID while the create still carries the theme index (identical to a player equipping such a skin). Optional hardening: `if graphs.SkinWeapon(u.SkinTheme, false) == 0 { continue }` in `LoadDeps`; not enabled because it would also drop all bot skins in graph-less test environments.
- OWL skins dominate the uniform pool (~66%). If esports jerseys look too common, exclude `Categories` containing `"OWL"` when building `botSkins` (~780 classic skins left, 27-29 per hero).
- 1-in-8 golden weapon is a visual choice; change `rng.Intn(8)` or remove that `if` to disable.
- Duplicate avoidance is among bots currently playing the same hero; a filler that switches away and back reuses its cached skin for that hero.
- `Theme: int(u.SkinTheme)` matches `content/loadout.go:60` and assumes a 64-bit build (same as existing code).
- Hero bots in missions with forced skins keep the forced skin; bots in other modes get random skins.

## 6. How to apply and test

Already applied in `vendor\openwatch`. If re-patching a fresh snapshot:
- From the repo root:
  - `git apply docs/patches/bot_random_skin.patch` (verified with `git apply --check` against the unmodified vendor copy)
  - or `python docs/patches/apply_bot_random_skin.py` (development-only fallback; second run reports unchanged)
- Or from `vendor\openwatch`: `patch -p3 < ..\..\docs\patches\bot_random_skin.patch` / `git apply -p3 ...`.

Automated checks run on the patched tree (Go 1.27.5):
- `go test ./internal/game/match/ -run TestABotKeepsARandomSkinOfItsHero -count=1` -> PASS
- `go vet ./internal/game/match/` -> exit 0
- Apply both ways -> resulting files byte-identical to the tested copy.
- Note: if the portable `tools\go` extraction is missing standard-library packages (`src\slices`, etc.), extract `tools\go1.27.5.windows-amd64.zip` fresh or use Go 1.27.2+ on `PATH`.
- Tests that need real game graph data skip when no install/cache is present (`TestHeroSelectPublishesAnEquippedSkinWithoutRepicking` skipped in temp); run them once graph data is prepared locally in `state\local\cache`.

Live plan (requires authorized running game):
1. Start server, play a Custom Game or skirmish, join as a player.
2. In chat run `.bot tracer`, `.bot reaper self`, `.pocket mercy`, `.ally ana`.
3. Check server log lines from `select.go:1088-1095`: each bot should log `plays <Hero>, skin theme 0x...` with non-zero, distinct themes per hero (and sometimes `+ golden weapon`).
4. Visually confirm on client: body model colors, weapon, team list/hero-select preview, voice lines; confirm `.bots off` removes them and new spawns pick new themes; respawn keeps the same skin.
5. Confirm `.bot 16B` (training bot/NPC) still looks unchanged.
6. Finish the match, open the saved replay from the Replays tab, confirm the bots still have the same skins (recorded creates carry them).
7. Optional: add/execute a replay or `bodyCreate` test asserting `SkinTheme == uint32(theme)` and `GoldenSkin` for a spawned bot once graph data/cache is available.
