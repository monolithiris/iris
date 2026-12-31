# Uprising (Archives)

The PvE mission Uprising: four players (Tracer, Mercy, Torbjörn, Reinhardt) against Null Sector on King's Row (Archives). What the game data holds, the mission's timeline as the data defines it, and for each event whether the server plays it.
DATA = read in the game's data (graphs and records); INFERRED = the server's own rule where the client holds no
code (the logic was the game server's); LIVE = seen in a run of the client (none yet for this tree).

Scope of this tree: the story cards (mode 0x0F) and the cards with every hero (mode 0x1A, "All Heroes" below). The tables and the
timeline are the story's; the two modes run the same graphs.

## What the data holds

| What | Ids | Where read |
|---|---|---|
| Game mode | 0C5 `0x023000000000000F`, type PVE, mode graph `0xD28`; body script `0xD29`, controller `0xD2A` (plays the PvP controller `0xC90`); m_masterVars `0x1A5F` (#6751, the difficulty) and `0x3460`; loading gate m_showLoadingScreenUntilScriptIssuesGameModeReady = 1 | the mode record |
| Map | 002 `0x08000000000006FE` King's Row (Archives) | `data/game_maplist_174.json` |
| Queue cards (0C7) | Story Normal `0x29`, Hard `0x24`, Expert `0x2A`, Legendary `0x2B`, all on the ruleset `0x61`, 4 players of team blue | `data/game_queues_174.json` |
| Story ruleset | `0x0FD...61`: m_masterVars `0x2822` = 1; team 0 m_heroes Reinhardt 0x07, Mercy 0x04, Tracer 0x03, Torbjörn 0x06; m_forcedSkins `0x1B66` (Tracer), `0x1B87` (Reinhardt), `0x1B7B` (Mercy), `0x1BAD` (Torbjörn), each by its theme's m_associatedHero (the lists are not in the same order) | the ruleset and the four themes' records |
| Units (hero records) | Nulltrooper `0x179` (body 0x184A), Eradicator `0x173` (0x1775), Slicer `0x178` (0x1842), Detonator `0x17C` (0x187E, health 2000), Bastion `0x15` under the controllers `0x1AA1`/`0x196B` in skin `0x1B93`, OR14 = Orisa `0x13E` under `0x196C` in skin `0x1B61` | graph cache bodies; `0xD1C` n24 |
| Objective director | `0xD47` (its own #59): `0xD48` the hacks, `0xD49` the deployment, `0xD4A` the charge, `0xD4B` the escort, `0xE05` the final yard | graph 0xD47 |
| Waves | `0xD1C`, one subscript per wave: the hero #8398, the count #8397, the AI controller #9318, the place (#1629, or a point found within #6737 of it), the tag it gives #6299 | graph 0xD1C and its callers |

## All Heroes

The All Heroes cards play the mode 0C5 `0x023000000000001A`. Its record is 0x0F's (graphs `0xD28`, `0xD29`, `0xD2A`, map layer `0x2283`,
values, loading gate) but for two fields: m_availableHeroes names every hero with no forced skin, and m_ticketCountPerPlayer is
2.5, not 2.25 (DATA). So the loading gate opens in the same state as the story's (0xD28 n86).

| What | Ids | Where read |
|---|---|---|
| Queue cards | Normal `0x2C`, Hard `0x28`, Expert `0x2D`, Legendary `0x2E`, all on the ruleset `0x64`; the challenges Glass Cannon `0x112` (`0xF9`), Molten Cores `0x119` (`0xFF`), Bulletproof Barriers `0x1A9` (`0x12E`), all Expert (m_difficultyID `0x26DF`) | `data/game_queues_174.json`, the cards' records |
| Ruleset `0x64` | m_masterVars `0x2822` = 1, `0x27CA` = 1 (#10186, every hero), `0x1A5F` = Normal (0xD28 n269 writes the card's difficulty over it) | the ruleset's record |
| What #10186 changes | no opening movie (0xD28 n261); the deployment waits 4 s, not 14 (0xD49 n17); a win counts the stat `0x4AD`, not `0x4AC` (0xD28 n172), and meets no criterion of the story (n163); no line at a pick (0xE6B n7) | the graphs |

Tested: `TestUprisingAllHeroesPlaysTheMissionAtItsCardsDifficulty`, `TestEveryHeroPlaysUprisingAllHeroes`,
`TestUprisingAllHeroesIsWonOnceItsOR14sFall`. Open (LIVE): nothing of it is seen in a run of the client.

## Timeline

Status: **tested** = implemented and covered by the named test on the real data; **inferred** = played, but the rule is the server's
(why); **open** = not played or not verified (what is missing).

| # | Event | Trigger and effect | Source | Status |
|---|---|---|---|---|
| 1 | Match hosted | a story card on map 0x6FE: the catalog finds the map; the server runs 0xD28 | `catalog/gamemaps.go`, `archives/uprising.go` | tested: `TestUprisingIsHostedWithItsGraphAndTheStoryHeroesOnly` |
| 2 | Difficulty | the card's difficulty answers STUConfigVarGetDifficulty; 0xD28 n96 turns #6751 into #9948 (0..3), which the yard's timer and waves index | 0xD28 n96-n100 | tested: `TestUprisingCardsAskForTheirDifficultyAndTheStoryTeam` (the cards); the four difficulties in a route: open |
| 3 | Loading gate | stage 0 (n82): every player loaded and the team full (n81), or 10 s (n87): GameModeReady n86, stage 1 | 0xD28 n81-n91 | tested (one player reaches stage 1) |
| 4 | Opening movie | stage 1 plays the movie graph 0x13A6 (n240) with the skip vote 0x1195 (n238) | 0xD28 n243, n240 | tested: the hero select follows it (`TestUprisingPlaysOnceItsPlayersPicked`); the client's playback: open (LIVE) |
| 5 | Hero select | the story's four heroes only, each in its forced skin; the players pick in the line-up (the mission controller's frame, as the earlier restoration plays every mission) and their bodies come as 0xD28 plays; the picks reach 0xD28 as 0x68E; #8449 >= 4 or #8613: countdown #1303 7 to 5 (n230, n36), stage 2 | 0xD28 n38, n39, n230, n36, n37 | tested: `TestUprisingIsHostedWithItsGraphAndTheStoryHeroesOnly`, `TestUprisingPlaysOnceItsPlayersPicked`. #8613 set once every player picked: inferred (as for Retribution) |
| 6 | Mission start | stage 2 (n12): 0x694 and 0x6DF to everyone, stat tracking, the director 0xD47 | 0xD28 n12 | tested |
| 7 | Squad wipe | 3 s in, 0xD28 n19 counts the living players; none: 0x71B without success (n215), stage 3, Null Sector wins | 0xD28 n19, n20, n215 | tested: `TestUprisingIsLostWhenEveryPlayerIsDead` |
| 8 | Downed and revive | the body script 0xD29 (run on every player body) sets #8837 = 45 and plays 0x125E (n1, n42) | 0xD29 | inferred (the shared downed path, built for Retribution); no Uprising test: open |
| 9 | Hacks 1 to 3 | 0xD48 finds each terminal by its tag (0x3D1, 0x36D, 0x36E: placeables of 0x17B3, a statescript component with no graph) and plays the capture 0xD56 on it; the players in its area count #154 up to #11239 = 60 s; done: 0x711 to 0xD48; after the third, 0x712 to 0xD47 | 0xD48 n15-n27, n61; 0xD56 n0-n5 | tested: `TestUprisingsThreeHacksEndInTheDeployment` (3 terminals, at least 180 s) |
| 10 | Hack waves | 0xD48's subscripts of 0xD1C at the capture's progress (#154 >= 1, 6, 23 ...): Nulltroopers, Eradicators | 0xD48 n43-n93 | tested (units come, the hacks end); the per-wave counts against the data: open |
| 11 | Units made | 0xD1C n13 CreateEntity of the hero #8398 as the AI on team 1 at #8370: the point a finder samples within #6737 of #9465 (n7), or #9465; the body goes to the wave's list #8399 | 0xD1C n7, n13, n14 | tested: `TestUprisingsWavesMakeTheirUnitsAsMadeBodies`. The unit is the hero's made body on its made controller (the body's default, or m_controllerDef: `modeMaker.MakeEntity`, `entities.Set.MakeEntity`), as the earlier restoration makes it; the AI path of the node is the server's: inferred. The point finder's sampling: inferred (the native search is the server's) |
| 12 | Units shown | the unit's body reaches every client, then its AI controller (0x184B for a Nulltrooper) with the body in 44 by an update, which files the client's possessor table (a create files nothing); its body graph 0xE5E mirrors its controller's hide flag #10147, which the controller's graphs hold on the server only (no chunk of it is sent) | 0xE5E n9, n16, n17; 0xD1C n13, n60 | tested on the server: `TestUprisingsUnitsReachTheClientShown`, `TestAMadeUnitsControllerNamesItsBodyByAnUpdate` (the body's create unchanged); to be seen by the owner: every unit still visible, arriving by its clip. MEASURED: the server's copy of every unit body is hidden from its first tenth of a second for its whole life (0xE5E's server-only watch, state 5, SetGameHideState rid 11, by the controller's #10147, which 0xD80 stacks true 0.1 s after its entry), so the server counts the body as no obstacle (`compNotSolid`); open: whether the game's server hid its copy so |
| 13 | Unit AI | each unit's made controller runs its own AI graphs (0xD80, 0xE5C, 0x1AA1, 0x196B, 0x196C ...) on the AI engine | `match/made.go`, `made_ai_move.go`, `madefire.go`; `driver.AIEngine` | inferred: the engine's answers to the AI states, which have no client code (the board's U1 to U4); `TestAnEradicatorEngagesThePlayerInFrontOfIt`, `TestAnOR14PressesAButtonOnItsPawnOnceItHoldsATarget`. The Slicers' beam on the payload, the Detonator's charge, the Eradicators' shields: open |
| 14 | Wave cap | 0xD1C n91, n0: no new unit while 12 AI bodies live | 0xD1C n0, n91 | tested by the flow (the waves wait for kills) |
| 15 | Deployment | 0xD49: the zone at the place tagged 0x3CA (subscript 0x19AD), then 0x7F4 to the payload (tag 0x2A0) and the line 0x794; 14 s (4 with every hero), then 0x712 | 0xD49 | tested: `TestUprisingsPayloadIsDeployedChargedAndEscorted` |
| 16 | Charge | 0xD4A: three stages of 60 s with their waves, then 0x712 | 0xD4A | tested (at least 180 s, ends) |
| 17 | Escort | 0xD4B: the payload 0xD57 (10000 health) moves along its route with the players near it; waves at progress 0.18, 0.3, 0.44, 0.57, 0.78, 0.92; its arrival 0x716, then 0x712 | 0xD4B, 0xD57 | tested (ends at the yard) |
| 18 | Payload damage and destruction | 0xD7E n43/n10 burns the payload; 0xDA4 n48/n49 searches 4 m for the payload's tag and applies blast damage. 0xD57 owns the health pool and sends 0x71B without success on destruction. | 0xD7E, 0xDA4, 0xD57 | `TestUprisingPayloadDamageAcrossApproaches` checks repeated attacks in the charge and component 51 for both players. `TestSightReachesItsTargetMapObjectAtTheHull` checks that a blast's sight ray can reach the payload's own solid (CODE 0xD607F0). Stock HUD rendering and the destruction sequence remain open. |
| 19 | Final yard | 0xE05: the yard's timer #1303 = 600, 360, 360, 330 s by difficulty; OR14s one after another (subscripts n33, n34, n35, n58, each once the one before ended: #9987), Bastions (n36-n43) and waves; n7 counts the OR14s by the tag 0x373 their wave gives (#9961 = 4); #9987 >= #9961: 0x71B with success | 0xE05 | `TestUprisingFinalYardMakesItsFirstBastion` checks the first yard Bastion (controller 0x196B) reaches the client from the 5 m search around the 0x3B2 marker. `TestUprisingsFinalYardIsWonOnceItsOR14sFall` checks the OR14s and the win. `TestUprisingsYardUnitsWalkToTheirPosts` checks that the OR14s walk to their markers and the Bastions to their posts (the marker's 0x24B4), with no player in sight. |
| 20 | Yard time out | #1303 reaches 0: 0x71B without success (n28) | 0xE05 n22-n28 | seen (a loss at 600 s) before the fixes below; no test: open |
| 21 | End | 0x71B sets #8617, stage 3 (n124), the end camera 0xEC5, 0x7EC to every graph (the waves stop, 0xD1C n97), the winner #7525 from #8617 (n16, n14), 0x695, 0x717, 38 s, EndMatch (n15) | 0xD28 n121-n127, n14-n17, n262, n263 | tested: the stage and the winner; the end screen, the board and the return to the lobby: open (LIVE) |
| 22 | Whole mission | from the hero select to the players' win, the players walking and firing by their commands | all of the above | tested: `TestAnUprisingWholeMissionPlays` on the earlier restoration, the units made bodies (Normal, four players on the map's collision: the yard at 774 s, the win; 115 of 153 units killed by the players' fire). Open in it: 38 units outlived 120 s and were taken by the test, and the hands were stuck 45 times and put on their way. The earlier figures (the yard at 706 s, 163 of 173) were the hand path's |
| 23 | Voice lines | the graphs' StateVoiceStimulus (0xD47 n30, 0xD48 n58, n60, 0xD56 n17-n19 ...) | the graphs | the shared voice path; not verified for Uprising: open |
| 24 | Objective UI | the client-only presenters of 0xD48, 0xD49, 0xD4B, 0xE05 read the graphs' synced variables | the graphs | open (LIVE) |
| 25 | Doors, the yard's gates | the map's objects (0x17B6 ...) on their own graphs | map objects | open: not audited |
| 26 | Achievements, rewards | 0xD28 n244 (0x874) | 0xD28 | open |
| 27 | Team score and stars | the HUD's team score and its five stars, two locked at Normal (reference video, 2:00 on) | the scoring settings (`archives.StarThresholds`, shared) | the thresholds are the data's (`expr` tests); the score's sources for Uprising: open |
| 28 | Mission board (Tab) | Eliminations, Damage done, Damage taken, personal stats (reference video, 7:08, 9:20) | `data/game_stats_174.json` | the shared mission stats (`match.missionDamage`); not verified for Uprising: open |
| 30 | No score panel in the hero select | the top-left corner shows the mission's title only while heroes are picked; the team score and stars come with the mission (reference video, 1:02-1:20) | 0xD28 runs 0xEB7 (n105) and 0xCBB (n2), which hold the same pattern as Retribution's 0x1462: a client-only presenter in the idle subgraph of a listener on 0x717, behind STUConfigVarIsModeLiveGame; 0xD28 holds 0x717 only in its end (n262) | open: the cause is being traced in shared code (the board); live: see the live runs below |
| 29 | Victory pose and end board | "Mission complete", the four heroes' pose in the street, the VICTORY board with the next game's countdown (reference video, 14:10-14:35) | 0xD28 stage 3, the end sequencer 0x180A | open (LIVE) |
| 31 | A door or gate on a unit's way | The gate 0x17B6 (graph 0xD58, Scripted mark) cuts the walkable set while its collision holds its shut pose (entry, 0x76D: alias 0x0C80...15) and gives it back on 0x715 (...11) before its clip plays; the door 0x2092 and the statics marked Idle (0x4A0, 0x1ADA, 0x25A1) cut where their hulls stand | 0xD58 entry, n4/n6/n9; `match/pathcuts.go` | inferred: the server's reading of the re-cut (KNOWN-GAPS gap-navigation-recut); `TestUprisingsGateCutsTheWayByThePoseItsGraphPushes` |
| 32 | Music and voice of the client's own | 0x0D28's client-only entry n266 -> n270 -> SubScript n265 starts 0x0E6B on the client's copy of the mode entity; the server runs none of it (no snapshot moment has 0x0E6B) and adds no music message: each cue waits on a message the server's graphs send | 0x0D28 n265, n266, n270; 0x0E6B | done: the senders below |
| 33 | Hero select opens: the commander's line, the tease music | 0x22B (0x288B n72 -> n78, 0.2 s after #25377 rises, which 0x288B n68 holds only while 0x692 is held and 0x6AF is not: the movie graph 0x13A6 n12 holds 0x6AF for its whole life) -> 0x0E6B n3 -> n4 Wait 1 -> n18 VoiceStimulus 0x0EE...826; n40 -> n39 -> n37 -> n41 #18968 = 0x4A1F -> n27 -> n43 (the map's tease, `GetMapTease`) | 0x0E6B n3, n4, n18, n40, n41, n43; 0x288B n68, n72, n78 | done: the earlier path runs 0x288B (state 34 on through the movie); Retribution's hand frame follows the same gate (`TestARetributionHeroSelectWaitsForTheMovieGraphToEnd`); to be heard by the owner: the line and the tease after the movie |
| 34 | Every hero picked | 0x267 -> 0x0E6B n0 -> n1 Wait 0.01 -> n17 VoiceStimulus 0x830; n28 -> n29 #18968 = 0x4A19 -> n26 (0x2957) | 0x0D28 n268 (a remote action, 38) on n230's begin (the countdown #1303 7 -> 5, state 61), under n39 (`count(#8449) >= 4 or #8613`) | done: the server tells 0x68E per pick and sets #8613 once all picked (`pve.go`); state 61 lasts 2 s and is in no snapshot moment; to be heard by the owner |
| 35 | A hero picked | 0x0E6B n6 -> n12 -> n7 (`!#10186`) -> n5 -> n13..n16 VoiceStimulus 0x7D2..0x7D5 by hero, while 0xA98 and 0x692 are held (n10) | 0x0C90 n223 / n249 (client-only, on the pick's Watch n152); 0x692: 0x0D28 n40 (state 19, remote 8) | done on the earlier path (0x0C90 runs; state 19 in 13 snapshot moments); to be heard by the owner |
| 36 | Combat and escort music | 0x0E6B n22 -> n30 -> n27 -> n20 while 0xD1C is held and #10249 is false (n23); n8 -> n31 -> n19 while 0xA95 is held | 0x0E05 n15; 0x0280 n12 | open: not checked moment by moment |

## The units and their AI

Each unit is its hero's made body on its made AI controller, which runs the controller's own graphs on the AI engine and the
game's navigation (`match/made.go`, `made_ai_move.go`, `madefire.go`), as the earlier restoration made them. The units as AI
players under the server's hand rules (`match/aiheroes.go`, `unitai.go`, the switch `Settings.HandUnits`) are no longer a
path of Uprising. The fifth column says what of each unit is not yet played from its graphs or not yet tested.

| Unit | Hero, body | AI controller (its graphs) | Its AI request states (DATA) | Not yet from its graphs, or its test | Status |
|---|---|---|---|---|---|
| Nulltrooper | 0x179, 0x184A | the body's default controller 0x184B (0xD7C, 0xD80, 0xD8F, 0xE5C, 0xC83) | AIBehavior, AIJoinDPSFamily, AIMoveDesire, AIOrientationBasic, AIOrientationMouseSimulation, AIPressButton (0xC83: logical 7, 8, 9), AIUseSingleGroundRay | the AI states the engine does not answer (the spawn spec's B2 lists the kin of the Trooper) | partly open |
| Eradicator | 0x173, 0x1775 | 0x1776 (0xB6F, 0xD80, 0xD9F, 0xDCB, 0xE5C, 0xC83) | AIBehavior, AIFaceAim, AIMoveDesire, AIOrientationBasic, AIOrientationMouseSimulation, AIPressButton, AIUseSingleGroundRay | its barrier from its own graphs (`TestAnEradicatorStartsWithItsAuthoredBarrier`); its volley at a player (`TestAnEradicatorEngagesThePlayerInFrontOfIt`) | partly open |
| Slicer | 0x178, 0x1842 | 0x1843 (0xD79, 0xD7B, 0xD80, 0xC83) | AIBehavior, AIMoveDesire, AIOrientationBasic, AIOrientationMouseSimulation, AIPressButton | its beam 0xD7E (logical 20, a server TrackRay n43 and ModifyHealth n10) at a player and at the payload | open |
| Detonator | 0x17C, 0x187E | 0x1882 (0xD8D, 0xD80, 0xE5C, 0xC83, 0xECF) | AIBehavior, AIFaceVector, AIIgnorePointLocker, AIIgnoreStaticObstacles, AIMoveDesire, AIOrientationBasic, AIOrientationMouseSimulation, AIPressButton | its body (0xBE2, 0x1804) holds no weapon state: its run at the payload and its blast are its AI graphs' | open |
| Bastion | 0x15 in skin 0x1B93 | 0x1AA1 (0xD80, 0xC83, 0xEA0, 0xEA2), 0x196B (0xD80, 0xDF0, 0x6FE, 0xC83), named by the waves (m_controllerDef) | AIAccuracyMod, AIBehavior, AIMoveDesire, AIOrientationMouseSimulation, AIPressButton, AIScaleDesiredDPS; 0x196B also AIFaceVector, AIOverrideMouseAimParams | Bastion's own body graphs and weapons; its configuration changes from its controllers' graphs | open |
| OR14 | Orisa 0x13E in skin 0x1B61 | 0x196C (0xD80, 0xDEE, 0x6FE, 0xC83) | AIBehavior, AIFaceAim, AIFaceVector, AIMoveDesire, AIOrientationMouseSimulation, AIPressButton | Orisa's own body graphs (her barrier, fortify), pressed by its controller (`TestAnOR14PressesAButtonOnItsPawnOnceItHoldsATarget`) | open |
| The waves' own scripts on a unit | 0xD1D on the body (its health pools by the unit's tag, its name, its threat), 0xDF5 and 0xDFB on the controller (a guard behaviour at a place) | launched by 0xD1C n12, n32, n35 | | 0xD1D runs on the body; 0xDF5/0xDFB run where the launch finds a component | inferred; whether every unit's 0xD1D runs: open (the yard's second OR14 kept Orisa's own pools in a scenario) |

## What the server adds, and why

- `archives/uprising.go`: the cards, the story team and the mode graph's play stage (DATA, above), registered as the mission's
  `archives.Host` (`archives/mission.go`, shared with Retribution and Storm Rising).
- A CreateEntity that names a hero (`m_aiHero`) makes the hero's body on its controller (`modeMaker.MakeEntity`,
  `entities.Set.MakeEntity`): the client holds no code for the hero path of the node.
- A static placeable with a statescript component and no graph runs (`mapobjs/table.go`): the terminals receive the capture graph.
- A point finder with no registered places samples the map's walkable set (`nodes/pointfinder.go`, `match.walkableAround`):
  INFERRED.
- A mode's filter sees the tags the graphs gave (`modescript/world.go`): the yard counts its OR14s.

## The earlier attempt's invisible enemies

A playtest of an earlier attempt found the units invisible in the client: it made each
unit as a made body with a made AI controller running the authored controller graphs, whose 0xD80 n20 raised the hide flag #10147 that
the body's 0xE5E mirrors and the client hides the model by. This tree makes each unit so too (the earlier restoration, which the
owner saw drawn), but no statescript chunk of a unit's controller reaches a client, so the client's copy holds no #10147 and its
0xE5E hides nothing (row 12); the server's own copy of the body is hidden by the server-only branch. Whether the client draws
them: to be seen by the owner.

## The reference video, event by event

One playthrough of the story on Normal (the loading screen says "Story (Normal)"), cut at one frame every two seconds and read whole;
full frames at the changes. It is evidence for the order and the moments of events, never for numbers.

| Time | What is seen | Row |
|---|---|---|
| 0:00-0:08 | the loading screen: King's Row, "Story (Normal)" | 3 |
| 0:08-1:00 | the opening movie, "Hold Space to skip" (skipped at about 1:00) | 4 |
| 1:02-1:20 | the hero select in the underground station: only the four story heroes lit, each in its forced skin; "Ready for battle", "Assemble your team" | 5 |
| 1:20 | the players come into the underground tunnel | 6 |
| 1:24 | "Hack the terminals", three locks, the first at 0% | 9 |
| 1:40-2:00 | the first Null Sector units in the tunnel and at its mouth: Nulltroopers | 10, 11 |
| 2:04-2:56 | the first terminal in the street; an Eradicator with its shield; the hack counts to 100% (2:56) | 9, 10, 13 |
| 3:00-4:00 | the second terminal: the square with its area drawn on the ground, Eradicators and Nulltroopers | 9, 10 |
| 4:40-5:46 | the third terminal in the hall, Eradicators' barriers; "Objective complete", three checks (5:46) | 9, 13 |
| 5:52-6:18 | "Rendezvous at the payload", one figure per player lit as each comes | 15 |
| 6:18-10:15 | "Defend the payload", a 4:00 countdown (3:49 at 6:30), waves on the street; Tab board at 7:08 and 8:12 | 16, 28 |
| 9:36 | a player is down and "being revived by" a teammate | 8 |
| 10:15-12:50 | "Escort the payload", its progress bar and its checkpoints; Slicers, Detonators and Bastions on the way; "Objective complete" at 12:50 | 17, 13 |
| 13:12-14:08 | the power station: "Kill the OR14-NS units", a 10:00 countdown (9:44 at 13:16) and "1/4 eliminated"; 3/4 at 14:00 | 19 |
| 14:10 | "Mission complete" | 21 |
| 14:18-14:22 | the four heroes posing in the street | 29 |
| 14:22-14:35 | the VICTORY board (eliminations, damage done, damage taken), "Next game in 30", "Stay as team?" | 21, 29 |

Not seen in the video: the squad wipe (row 7), the payload's loss (row 18), the yard's time-out (row 20). The video agrees with the
data where both give a number: the charge's four minutes (0xD4A's stages), the yard's ten minutes at Normal (0xE05's #1303 = 600).

## Regression list from the earlier attempt's playtest

The owner's playtest of an earlier attempt (King's Row, Story Normal) found the items below. Each is to be reproduced or refuted in a
live run of this tree; none is yet.

| Item | Then | Now (headless) | Live |
|---|---|---|---|
| Invisible enemies | units fired and took damage unseen | the earlier cause was a made controller (0x184B) on the client running 0xD80, whose n20 stacks #10147, mirrored by the body's 0xE5E n9 and hidden by its client branch n16 -> n17. Here a unit is a made body on its made controller (the earlier restoration): the body (the hero's 0x184A ...) is created on the clients, accepted by the stock checker; its controller is created with 44 by an update and no statescript chunk of it is sent, so the client's copy holds no #10147 (`TestUprisingsUnitsReachTheClientShown`) | to be seen by the owner |
| Units die in T-pose | some deaths had no pose | the deaths are the bodies' own (as Retribution's units): #478 and 0x3E on the body script; the body lies until its own graph takes it away: 0xE62 n8 -> n7 waits 8 s (n88 -> n89: 4 s while the master's #14603 is at least 9) and destroys the body and its controller (n6, n92), carried out at the frame's end (`TestADeadUnitIsTakenAwayByItsBodyGraphAfterEightSeconds`, `TestADeadMadeUnitIsTakenAwayByItsBodyGraphAfterEightSeconds`; it was 3 s by a hand timer on the AI players and 7.5 s, the health component's m_deathCleanupTime, on the made bodies). What starts the client's ragdoll of an NPC body (its blend sets hold no clip for the dead alias) is not read (the board, static analysis) | removal: done; the pose: open; to be seen by the owner: a unit falls in the client's own ragdoll (the server sends none), lies 8 s (4 s in a crowd of nine or more), then its body and its name go in the same frame |
| Units that do nothing | several kinds idle | a bench of the whole mission: Nulltroopers, Bastions, OR14s dealt damage; the Eradicators none on the hand path (now deleted); on the made path they take a player and fire their volley (`TestAnEradicatorEngagesThePlayerInFrontOfIt`); the Slicers' beam hurts on the map's collision; the Detonators have no weapon state, their attack is their AI graphs' (stage 2) | Detonators: open (stage 2); the rest to be seen by the owner |
| The hack marker on the wrong terminal | the first marker pointed at the second terminal | the terminals' definition 0x17B3 has STUMovementStateComponent (component 28 on the client), and the second and third were sent no movement state, so the client drew them at the origin, beside the second terminal's place; now sent (`TestUprisingsTerminalsReachTheClientAtTheirPlaces`) | to be seen by the owner |
| The objective text not updating | the hack counter stayed | a wave instance gone a chunk after its parent made the stock validator refuse the mode entity's chunk, and the client applied none after it; now the parent waits for its child (observers), and the player's client model follows #8940 and #9451 through the three hacks (`TestUprisingsHackCountAndTerminalReachTheClient`) | to be seen by the owner |
| Hero select in other appearances | Classic skins at the select | cause found: on the mission branch's path the mode entity's component 114 field 2 was 0, and the client's game struct getter replaces the setup's ruleset by it on a difference, so no forced skin was found; field 2 is now the setup's ruleset in every match (`TestTheModeEntityCarriesTheGameSetupsRuleset`). The forced skins are the players' skins from the pick on (tested); at the select the server sends every source the client's GetOverriddenSkinThemeForHero reads (`TestUprisingsHeroSelectSendsEverySourceOfTheStorySkin`, `TestEveryMissionsHeroSelectNamesTheRulesetThatForcesItsSkins`); the story ruleset is loaded only by the front end's queue card package 077:DA (`TestTheStoryRulesetsAreHeldOnlyByTheQueueCardPackage`), which is not released at match set-up; the client's remaining inputs are open (KNOWN-GAPS.md, gap-uprising-mission) | fixed headless; to be seen by the owner: the story's appearances at the select, no skin picker |
| Score panel in the hero select | (seen in Retribution) | not checked | open |
| No names and no health bars over the units | units drawn with neither | the plate is 0x0D24 on the body, named by GetEntityName of the body's controller (from the controller's component 92 hero). The made controllers were created with no component, so 92's hero was 0 and the client named nobody; each now carries its body's hero in 75 and 92 (`TestAMadeUnitsControllerCarriesItsBodysHero`, `TestEveryUnitsPlateNameIsInWhatItsClientIsSent`). Visibility rests on the server's 0xC3C (INFERRED, gap-unit-names-and-plates) | to be seen by the owner: NULLTROOPER, SLICER, ERADICATOR, DETONATOR over each unit, its bar after a hit |

## Live runs

Scenario up1 (the opening movie skipped by holding jump, the hero select, the first terminal), live run, up1:

| Step | Seen | Against the reference video |
|---|---|---|
| up1_movie | the opening movie ("Turing Green") | as 0:08 |
| up1_after_skip | the hero select, "Ready for battle", Tracer in her Classic skin with the skin picker open | 1:02: the story's appearances, no picker: U-CLIENT-04 reproduced (cause found: component 114 field 2 = 0, now the setup's ruleset; to be seen by the owner) |
| up1_control | the hero in the underground tunnel, "Hack the terminals" with its marker | as 1:20-1:24 |
| up1_terminal (first run) | "You have died": the scenario's teleport put the hero where the map has no ground (-60.5, 14.2); not the mission's placement, run discarded | |

## How to play it (for the owner)

1. Build from this tree: `python tools/build.py` (the server and the DLL land in `build/`).
2. Start the server and the game: `build\openwatch.exe play --account NAME`.
3. In a second console, while it runs:
   - `build\openwatch.exe admin match-set 0x0630000000000029 1`: Uprising (Story): Normal starts a match with one player;
   - `build\openwatch.exe admin switch OW174_GOD_MODE on`: your hero takes no damage and is never downed (units still
     shoot you and die to you; objectives and score run as without it). `... switch OW174_GOD_MODE ""` takes it off.
   - once you have spawned, allies who fight beside you: `build\openwatch.exe admin bot NAME Mercy ally`, then `... Reinhardt
     ally` and `... Torbjorn ally` (each takes a story hero no teammate has: ask for any, a taken or foreign one gives way to a
     free one). They shoot what they see where they stand; they do not walk the objectives and the mission does not count
     them (stand in a terminal's area yourself to hack it).
4. In the game, queue Uprising (Story), Normal, from the Archives cards (or, once in the menu,
   `build\openwatch.exe admin start NAME 0x08000000000006FE 0x023000000000000F 1 0x0630000000000029`).

What you should see first: the loading screen (King's Row, "Story (Normal)"), the opening movie (hold Space for a second to skip
it), then the hero select with the four story heroes (Reinhardt, Mercy, Tracer, Torbjörn). Uprising has no line-up: a pick gives
you the body at once, and the countdown starts the mission. Then the underground tunnel, "Hack the terminals" with three locks,
and the first Nulltroopers at the tunnel's mouth about 20 s later; stand in the first terminal's area in the street to hack it.
The reference video takes 14 minutes: three hacks, the payload's deployment, four minutes defending it, the escort, the OR14s in
the yard, "Mission complete". Known, still open: the team score bar at the hero select (row 30). To be seen: the story's
appearances at the hero select, with no skin picker (row 5; its cause is fixed headless). A fall out of the map leaves a god-mode hero alive where he fell:
`build\openwatch.exe admin teleport NAME X,Y,Z` puts him back.
