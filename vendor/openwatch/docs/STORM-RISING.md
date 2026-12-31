# Storm Rising (Archives)

The PvE mission Storm Rising: four players (Tracer, Winston, Mercy, Genji) against Talon on Havana in a storm. What the game data
holds, what the server plays and what is missing, as a timeline from the entry to the end board. DATA = read in the install or the
repository's data; INFERRED = the server's own rule; VIDEO = the
reference video of one retail playthrough (mm:ss), evidence for order and timing only, never for numbers; OPEN = not done.

## How the mission is built (DATA)

- Mode `0x0230000000000043` (graph `0x19A3`, controller `0x194E` = the PvP controller `0xC90`, body script `0x194F`), map
  `0x0800000000000AFE` Havana (Storm Rising). Story cards `0x8A..0x8D` (ruleset `0xB0`: Mercy, Genji, Tracer, Winston in their
  forced skins `0x15DB`, `0x16D7`, `0x170F`, `0x16D3`), All Heroes `0x8E..0x91` (ruleset `0xB4`). Challenge cards `0x111`, `0x11B`,
  `0x1AB` are OPEN (their difficulty is in no record read).
- The map's loader (placeable 1750, definition `0x2B55`, graph `0x1908`) sets `#17995` to the AI mission record `0x0308000000000001`
  (STUAIMission) and sends `0xC50` to the mode; `0x19A3` keeps the sender's record and plays its three scripts with
  STUConfigVarGetMissionCommonScriptFromAIMission / ...Specific... / ...Flow... (server-side mission script resolvers;
  INFERRED that each gives its field): `0x197B` (stage #59: 1 to 4, result #8617, the end
  sequencer `0xCBB -> 0x180A`), `0x194D` (services `0x1950..0x1952`, the ecology `0x0AB0000000000008`), `0x1954` (the flow, seven
  cards).
- The cards and their task lists (`0x1954` n1, the record's `0x467F..0x4E21`): each card plays an objective wrapper whose objective
  `0x19C7` runs a list of tasks; the encounters are scripts the cards name (`0x4EC8`): `0x1B31` (street), `0x1B54` (survival),
  `0x1B61` (escort), `0x1D17` (sea fort). Their units come from STUStatescriptStateRegisterSpawnRequest (75 requests) over the
  ecology's makeups (`0x0EF...51`: Troopers and Enforcers; `0x0EF...53`: Sniper, Assassin, Heavy Assault) and bundles (`0x06B...31..35`,
  gunship `...17`, boat `...18`).

## Timeline

| # | Event | Trigger (data) | What happens | Video | State |
|---|---|---|---|---|---|
| 1 | Mode and map load, loading gate | catalog hosts 0x43 (no longer a scripted-loading refusal); 0x19A3 runs | the mission scripts launch from the loader's `0xC50` | 0:00 | implemented, tested: TestStormRisingIsHostedAndPlaysItsMissionScripts |
| 2 | Opening cinematic | the record names no movie graph the server plays; 0x197B stage 1 | OPEN: whether the server holds the mode for the cinematic (2:36 in retail) is not read | 0:04-2:36 | open |
| 3 | Hero select: title only, no score panel | 0x197B stage 2 (n260: #1303 = 5, n27 waits 0x68E) | the story's four heroes only, their skins | 2:41-3:01 (STRIKE TEAM, READY, STARTING IN 3) | implemented, tested: TestStormRisingPlaysOnceItsPlayersPicked; the skins at the select: the mode entity's component 114 field 2 is the setup's story ruleset 0xB0, whose team 0 forces the four skins (`TestEveryMissionsHeroSelectNamesTheRulesetThatForcesItsSkins`), to be seen by the owner: the story's appearances, no skin picker; score panel at hero select: open (board, Retribution's finding; not checked live here) |
| 4 | Start rule | 0x197B n28: four picks (#8449) or #8613 | the server sets #8613 on the stage's instance once the team picked (INFERRED, as Retribution's) | 3:01 countdown | implemented, tested: TestStormRisingPlaysOnceItsPlayersPicked |
| 5 | Play: score panel appears | 0x197B stage 3 | | 3:04 TEAM SCORE 0 | implemented (stage); panel not checked live |
| 6 | Card 1 "Exit the Garage" | 0x1954 begins itself on #8892 (n4 -> n2 -> n1); 0x85A is not sent (Host.StartMessage) | 0x1279 -> 0x19C7 -> go-to task 0x127A on the garage door; the prompt 0x1BAB on players near it; interact (button 30) sends 0xD35 | 3:14 banner, 3:19 "PRESS Y TO OPEN DOOR", 3:21 complete | implemented, tested: TestStormRisingsGarageDoorEndsTheFirstCard; driven run 20 s |
| 7 | First Talon on the street | 0x1B31 n1 (0x472D: 2 Troopers, Enforcer at client points 0x6F1), n2 (0x472E: 4 Troopers, 2 Enforcers at 0x6F2) | spawn requests within 10-55 m of the nearest player (flow read as a straight distance: INFERRED) | 3:25 "about 4-5 standing at the far end" | implemented, tested: TestStormRisingsStreetEncounterBringsItsUnits |
| 8 | Card 2 "Get to the Distillery" | 0x100E, task 0xFE9 ends on 0xC86 from 0x1B31 n47 | street waves (n72, n40, n45, n224, n59, n60), the gunship request n5 at the client-made spawner 0x6FF | 3:23-4:32 | implemented (scenario), tested: TestStormRisingsStreetLeadsToTheDistillery; command-driven run: see below |
| 9 | Gunship over the street | 0x1B31 n5 (vehicle slice, m_targetSpawner #19011 = 0x6FF) | units appear at the spawner; the craft's flight on its splines is OPEN | 3:49 a craft flies in low and hovers | inferred (units), open (craft) |
| 10 | Sniper on the street | makeup 0x53 0x0D91 (n40, n174) | | 4:20 | implemented (spawn) |
| 11 | Card 3 "Secure the Distillery" | 0x19A6 -> task 0x19BA ends on 0xD13 from 0x1B31 n70 (n69: n59, n60, #19022 empty) | the last street wave n60 when the players are within 60 m of 0x702 (tracker n66) | 4:39-5:03 | implemented, tested: TestStormRisingsDistilleryIsSecured |
| 12 | Bonuses | "OBJECTIVE BONUS", "SURVIVAL BONUS", "TIME BONUS" | 0x1462-like score graph of 0x197B; not checked | 5:18, 5:21, 7:50 | open |
| 13 | Card 4 "Survive the Incoming Talon Forces" | 0x196E -> task 0x1972 ends on 0x9EA from 0x1954 n69 on 0xCDE from 0x1B54 n44 | family 0x4AF8 capped by difficulty (n100, STUConfigVarDifficultyNum), waves through the hall's doors, the Assassin, Snipers, the Heavy Assault last (n41) | 5:23-7:32 | implemented, tested: TestStormRisingsSurvivalEnds |
| 14 | Card 5 "Take the Truck to the Sea Fort" | 0x0FF9 -> task 0xFEF sends 0x714 to the truck (placeable 325, 0x1A52 on its parametric route), ends on its arrival | escort waves 0x1B61 (several requests restrict to volumes tagged 0x770, which no placeable carries: OPEN) | 7:44-9:50, storm from 7:56, CONTESTED | implemented (truck, card), tested: TestStormRisingsTruckReachesTheSeaFort; escort waves partly open |
| 15 | Card 6 "Clear the Sea Fort" | 0x196E (0x4D00) ends on 0xCE1 from 0x1D17 n45 | the fort's waves, a dropship into the yard (vehicle request) | 9:59-11:14 | implemented (scenario), tested: TestStormRisingsArmedTruckWinsTheMission (on its way) |
| 16 | Card 7 "Arm the Truck" | 0x196D -> task 0x1971: its search n7 4 m round the truck (#13628) prompts 0x1BAB; interact ends it | Heavy Assault in the yard | 11:17-11:29 | implemented, tested: TestStormRisingsArmedTruckWinsTheMission |
| 17 | Victory | 0x1954 n1 m_onObjectivesFinishedPlug -> n41 -> n3: 0x71B success; 0x197B #8617 | the match names team 0 the winner (read from the stage's instance) | 11:35 explosion, 13:06 MISSION COMPLETE | implemented, tested: TestStormRisingsArmedTruckWinsTheMission |
| 18 | Defeat | 0x197B counts the living players (as Retribution's 0x100B); 0x1954 n43 0x71B failure | | not seen | inferred from data, not tested |
| 19 | Ending cinematic | 0x197B stage 4, 0xCBB -> 0x180A | | 11:38-13:03 | not checked |
| 20 | End board, return to the lobby | 0x180A n22 EndMatch | | 13:09 VICTORY, MATCH TIME 8:31, stats | not checked |
| 21 | Doors on the units' way | 0xF65, 0x1CB7, `match/pathcuts.go` | The arrival doors 0x301A (graph 0xF65) hold no walkable voxel: no way leads through them shut or kicked, the units leave by their arrival clips; the gates 0x2F73 (graph 0x1CB7) carry no mark and are not cut; the 0xD32 doors and the Idle statics (cars 0x30AE, 0x30B3, 0x30B7 and others) cut where their hulls stand | | inferred (KNOWN-GAPS gap-navigation-recut); `TestStormRisingsArrivalDoorsHoldNoWalkableVoxel` |
| 22 | Music and stingers, the client's own | 0x197B n218 -> n219 SubScript 0x1CA4 (client-only entry) | 0x1CA4 runs on the client's copy of the mode entity; the server runs none of it (no snapshot moment has it) and adds no music message | | done: the senders below |
| 23 | Music at the movie's end | 0x1CA4 n103 (state 32) idle while 0xE18 is held (0x13A6 n25, client-only, up to the movie's last second) -> n61 (#18968) -> n4 / n64 | the mission's music | | done (client side, fed by 0x13A6, which the server sends); to be heard by the owner |
| 24 | Music by the director | 0x1CA4 n38 / n39 / n40 -> n9 / n10 / n11 (#18968) on 0xDC6 / 0xDC7 / 0xDC8 | 0x1B31 n214 (a spawn request), 0x1B54 n128 / n131, 0x1B61 n107 | | open: not checked moment by moment |
| 25 | Stingers | 0x1CA4 n26 -> n48 Wait 2 -> n27; n29 -> n47 Wait 10 -> n28; n0 -> n96 -> n30; n2 -> n5; n3 -> n31; n99 -> n100 -> n97 / n98 (#8617), on 0xDC2, 0xDC3, 0xDC4, 0xDF5, 0xDC5, 0xE82 | 0x194F n168 (client-only), 0x11E0 n107 / 0x142C n121, 0x197B n240 / n241, 0x19C7 n77-n79, 0x197B n264 / n265 | | done where the server runs the node (remote actions go as RM items); to be heard by the owner |

## Units (stage 2 rows)

The units are the Talon heroes of Retribution with the same bodies, AI controllers and graphs (docs/RETRIBUTION.md: Trooper 0x1AC AI
0x102F, Sniper 0x1B8 AI 0x1127, Heavy Assault 0x1BA AI 0x1150, Assassin 0x1BB AI 0x1158, Enforcer 0x1CE AI 0x13EA). The spawn
jobs (match/pve_spawning.go) make each by the one maker (`makeSpawnUnit` -> match/rostermaker.go): the roster entry of the
active ecology whose bundle the spawn table names, made as its made body on its made controller (team 1, the request's job, the
ecology-wide body script 0x11A0), driven by the made world: its controller's graphs on the AI engine, its walk and its volleys
(made_ai_move.go, madefire.go), its shots on a player through its DPS family (unit_dps.go). The request's extra controller and
body scripts (0x162B, 0x193E, 0x19BD) run on that controller and body. The hand path (match/unitai.go, match/pvespawn.go) and the
AI-player command path of the authored controller (the deleted match/unit_controller.go) are no path of Storm Rising. A dead unit lies until its body's 0x0E62 takes it away, 8 s after
its death or 4 s while the mode's #14603 is at least 9 (0x197B n187 stacks the AI bot count onto it), then its controller
(n6, n92; `TestADeadUnitIsTakenAwayByItsBodyGraphAfterEightSeconds`); to be seen by the owner: the body in the client's ragdoll
until then.

| Unit | Comes by | Its extra scripts the request names | Server today | State |
|---|---|---|---|---|
| Trooper, Enforcer | naked requests at tagged points; vehicle requests | 0x162B (ambush hold on entity #20971 while the garage card runs), 0x193E (tag 0x43D), 0x19BD | pve_spawning.go spawn jobs by the one maker; made body on its made controller; the dispatches run on it | spawn implemented; 0x193E reads no fountain (WAITING, KNOWN-GAPS gap-storm-rising) |
| Sniper, Assassin, Heavy Assault | makeup 0x53 tables (0x0D91, 0x4532, 0x4691) | | pve_spawning.go spawn jobs by the one maker; made body on its made controller, whose create carries 75 and 92 and whose 44 comes by an update, which the kill feed's victim reads (`TestAStormRisingSpecialsDeathFindsItsMadeControllerOnTheClient`) | spawn implemented; to be seen by the owner: the feed line with the special's name and portrait, every unit still visible |
| Gunship (0x1C7), boat (0x1F9) | ecology vehicles (STUAIVehicleSpawnerSystemInstanceData, splines) | | units only, at the spawner | OPEN (the craft) |

Names and bars over the units: each unit's plate is 0x0D24 on its body, named by GetEntityName of its body's AI controller (from the controller's component 92 hero record's m_externalName), which the controller's create carries (`TestEveryUnitsPlateNameIsInWhatItsClientIsSent`); its visibility rests on the server's 0xC3C (INFERRED, KNOWN-GAPS gap-unit-names-and-plates). To be seen by the owner: TROOPER, ENFORCER, SNIPER, ASSASSIN, HEAVY ASSAULT over each unit, its bar after a hit.

## Inferred rules (the spawning system, match/pve_spawning.go)

The client has no code for the spawning system: every rule below is the server's, read from the data's shape. Storm Rising is
played by the earlier restoration's service (`pve_spawning.go`, with `spawn_flight.go` for the vehicle slices); the hand path's
service (`pvespawn.go`), whose rules this section listed before, now serves only Retribution's states. Each rule's verdict is
in the spawn service's study (its table of hand-written items).

- A request's slice takes, of the active ecology's makeups that carry the slice's required tags, the highest-cost table its
  activation admits (its identifier, or its cost window) within the budget its family and lifetime leave.
- A family's m_familyMaxAliveCost bounds the living cost of its units; a punch-through slice passes it.
- The places: the slice's points and tagged entities, the flow window read as the nearest living player's straight distance
  (capped at 80 m), the restricting volumes; black doors play their spawner's performance and the arrival 0x817 to the body's
  0x0F68.
- A job is tried again every 0.1 s; a request ends with its lifetime, and the scripts go on from its end (0x1B54 n25 -> n26).
- The A-to-B tracker is the nearest living player's distance to B (`updatePvEFlow`); the flow-progress tracker is a plain
  state.

## Open

- Vehicles' flights (gunship, boat: splines of STUAIVehicleSpawnerSystemInstanceData), the spawn performances (0x13B4 drop
  graphs), the black doors (STUStatescriptActionManuallyActivateBlackDoors), the requests' extra controller and body scripts.
- Volume-restricted requests whose volume tag (0x770, 0x70C) no placeable carries: they spawn nothing.
- Opening and ending cinematics, bonuses and score, the end board: not checked.
- Challenge cards.
- Live runs (autotest): not done.
