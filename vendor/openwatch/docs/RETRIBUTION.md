# Retribution (Overwatch Archives)

The 1.74 PvE mission Retribution: four players of Blackwatch (Reaper, Cassidy, Moira, Genji) against Talon on Rialto at night.
What the game data holds, what the server plays, and what is missing. DATA = read in the install or the repository's data;
INFERRED = the server's own rule or a reading not checked in the game; LIVE = seen in a run of the client (none yet).

## What the data holds

| What | Ids | Where read |
| --- | --- | --- |
| Game mode | 0C5 `0x0230000000000025` "Retribution", type PVE, schemas 0x0C6 6 and 8; loading gate m_showLoadingScreenUntilScriptIssuesGameModeReady = 1 (the mode's script must run) | local statescript graph data/reference/gamemodes.json`, `internal/catalog/gamemaps.go` |
| Map | 002 `0x080000000000079F` "Rialto" (Retribution), status Disabled, type PVE; menu maps 0x8B4, 0x8BE | `data/game_maps_174.json`, `game_maplist_174.json` |
| Mode graph | `0x100B` (293 nodes, stage switch at pos 9 on variable 0x3B, five cases) and 46 graphs it plays (0x105C "Place Breaching Device", 0x1462 "Kill Score", 0x180A the end sequencer, 0x14D5, 0x1412, 0x121D...); all 47 are in `data/game_graphs_174.json.gz`, none with an unknown node | local asset inspection |
| Queue cards (0C7) | Story: Normal `0x58`, Hard `0x3A`, Expert `0x59`, Legendary `0x5A` (ruleset `0x8D`); All Heroes: `0x66` to `0x69` (ruleset `0x9C`); challenge missions: Surgical Strike `0x116` (ruleset `0xFD`, crits only), Close Quarters `0x127` (`0x103`), Sympathy Gains `0x1AA` (`0x12F`); all 4 players, team "blue" | `data/game_queues_174.json`, `reference/brawls.json` |
| Arcade placement | the Archives event's card group (`internal/content/arcade.go`, `missionArchives`, `challengeMissions`) | already on main |
| Hero rule | ruleset 0x8D: Defending team, 4 players, Moira 0x1A2, Cassidy 0x42, Genji 0x29, Reaper 0x2; the others list none | `reference/brawls.json` |
| Talon units (075 hero records, not playable) | Trooper `0x1AC` (body 0x1D40), Sniper `0x1B8` (0x1E7D), Heavy Assault `0x1BA` (0x1EBB), Assassin `0x1BB` (0x1EBD), Gunship `0x1C7` (0x1FDA, a vehicle), Enforcer `0x1CE` (0x2279), Boat `0x1F9` (0x22D7, a vehicle) | local asset inspection |
| Their bodies | a statescript component (Trooper: 0xE62 with health 200, 0xC18, 0x1436, 0x143A, 0x102E, 0x1034, 0x1422), a mover component, health, weapon component with no weapon script; the parent definition (0x1D41...) holds `STUAIBehaviorComponent` with four `STUAIDifficultyProfile`s (identifiers 0x195F, 0x195E, 0x1960, 0x26DF to 0B5 assets 0x68, 0x6C, 0x6E, 0x6D: the difficulties) and a fire-control list (`STUAIWeaponFireControlInfo`) | the install, through `graphmap.Components` |
| Achievements | Into the Shadows (Hard), A Quiet Night (Expert), Plausible Deniability (Legendary), Clean Getaway (Expert, no incapacitations), The Venice Incident (each of the 4 heroes), Redacted (All Heroes, 8 heroes), and one per challenge | `reference/brawls.json` |

Round 23 found the encounter script in the map ("Round 23" below); the next paragraph is what rounds 1-22 read as absent.

What rounds 1-22 read as absent: who the enemies are, when and where they come. No graph of the mode makes a Talon unit but one
Assassin (0x100B n207, `STUStatescriptActionCreateEntity` of hero 0x1BB); no graph of the install activates an AI spawner
(`STUStatescriptActionStrobeAISpawners`) but the tutorial's; the map's entity chunk (`0x0DD0000B0000079F`, 2,464 placeables) has no AI spawner component
and names none of the Talon heroes; it has no spawn point placeable (definition 0x183C) either. The mission's encounters were the
game's own server code (DATA for the absence; INFERRED that it was server code). The AI's behaviour too: the 0B5 difficulty assets
dump as an empty map with the tree's reader, and the client's AI states are stubs (package bots).

## What the server plays now

- The cards are in the Arcade (main) and the matchmaker can now host them: Retribution is no longer refused as a scripted-loading
  mode, the map has the four story heroes for the mode and one start point (its 0x7A4 placeable, -13.36, -1.25, -34.41, facing
  -90: INFERRED, the map has no spawn point).
- The mode graph 0x100B runs with five stages (waiting, assemble, setup, play, over; modescript), and the match plays from its
  start as the tutorial does (until round 6: now it opens on its hero select, stage 2, after the opening movie). Round 2 (bench-proven): the graph leaves its setup when the team's picks reach it, the PvP
  controller's broadcast 0x68E (0xC90 n11; Menkai's reading: a teammate's pick), which the mission's controller 0xF44 does not
  send, so the server sends it per player with a hero, and when four picked or #8613 is set (the server sets it: INFERRED). Its
  5 s countdown (n142, n29) then gives stage 3, where it plays the objective graph 0x105C (Place Breaching Device) and counts the
  living players with FindEntities (STUStatescriptStateFindEntities, now modelled, generic: `script/nodes/findentities.go`): all dead is its own
  defeat (n19, 0x71B, stage 4). The waves wait for stage 3.
- The hero select greys the other heroes on a story card: the team's roster (game setup with), as a custom
  game's hero roster is sent. Round 1 enforced the pick on the server only; the client showed every hero (live).
- A mission unit is shown to the clients as its body alone (as a training bot), with no player entity, card, team list entry or
  possession (round 1 gave it those of a player: live, no unit was drawn on either client).
- A player starts as the hero picked in the menu when the card offers it, else the first it offers (INFERRED: retail's mission start is not read); a pick changes it.
- The story cards offer only their four heroes (the pick and the start hero, `heroAllowed`); All Heroes and the challenges offer every hero.
- The five foot units are bodies the server can make (extra bodies; their graph records, voice sets and mover values from the install), after pull
  request #79's NPC bots (Xref; commit eebc8d78 by ErikTheBorn) and LeSqueed's port of it (pack-vm-port 69859c0e, `Deps.Spawnable`).
  The vehicles (Gunship, Boat) have no mover; since round 35 the server flies them along their spots' waypoint ways (made
  entities with movement records); since round 36 their passengers ride them from the start and come off at the stop.
- Units come from the map's encounter directors since round 23 (`archives/encounter.go`, `match/encounter.go`); the made-up
  areas and waves of rounds 1-22 are gone. A dead unit is taken away by its body's graph 0x0E62 (8 s after its death, 4 s while the mode's #14603 is at least 9); the dropship's phase is won when every living player is aboard (round 30).
  Since round 25 the specials too (a spot's unit is its definition's group) and their cut-scenes are the three spots' that run
  0x13FB; the server's own specials of rounds 22-24 are gone.
  On the bench (`match/retribution_test.go`) the units are made with their own bodies and scripts on team 1 at 25 m or more, aim
  at the player, hold their fire and hurt him through their bodies' graphs (3 troopers: 60 of 210 health in 4.8 s).

## The second run of the dropship, the ending and the riders (on bd7a861a)

Live `live_main6`. Tests in `match/retribution_ending_test.go`. Old against new: the same end of a match dumped per client on 8a0ca2a5 and here.

- Boarding. DATA: 0x1457 counts #11103, marker 1712's area (`InsideAreaOf`), 5 m across; the ship at 211.5 7.5 -22 is 5.02 m off, so a player aboard stood outside it. The box of the flown ship's shapes counts too (`insideDropship`). INFERRED: the box as the cabin.
- The ending's skip. DATA: `stepWaves` returned once the match was over, before `stepSkipVote`, and the comic plays after that. Counted first now. Bench: 0x1194 reaches the client, one hold is a vote, two end the comic.
- End rows. DATA (the dump): components 29, 44, 64 and 75 of both players agree with the old tree but for the slots (more here); here each client also got 25800, 25801 and 25802 at the end, which the old tree never sent (round 29: only the PvP cards step reads 25800). A mission sends none now. INFERRED that this was the cause; other differences the dump shows: the mode's array variables (now sendable) and the bodies' 0xBF8/0x8B6, gone here.
- Team cards. DATA: the port lost the call of `missionCardAgain` (round 29), so no card went after the possession. Back, and the own card too (`possessionUpdate`). INFERRED: the redraw draws the portrait.
- Riders. DATA: `heldUntil` at infinity made a passenger `introHeld`, which `missionDamage` reads as unhurt. A passenger is held, not unhurt. Records follow the seat in flight (bench). The kill-volume rule is unchanged. Not benched: a beam from the air at a flying one (the bench's teleported shooter does not lock).

## The dropship and the end rows (on 8ff91c29)

Live `live_main5` (RIALTO, 11:19). Tests in `match/retribution_dropship_test.go`.

- The marker. DATA (bench, the client's copy of 0x146E): #16228, the world marker of 0x146E's presenter (n37 under the stack n36: STUConfigVarGetEntityHardPointPosition
  of the ship's hard point 0x00F), reached the client as 161.95 0.14 35.88: the placement, where `Runner.Position` stayed while
  round 46 moved the records. It follows the runner now, every frame.
- The collision. DATA: the solid kept its copy at the placement (round 46's note). A flown runner (`mapobjs.Runner.Flown`) poses as a
  routed one: records every frame, the solid's trail and shapes with them.
- The fly-in. DATA (bench): the create at the start, then frames with state 2's clip and its time from 7 ms, so the clip does reach
  the client; the placement-to-marker snap came with the first frame. DATA (local asset inspection of set 0x8C7, now in
  `data/retribution_arrival_roots_174.json`): the landing's root from -114.7 30.3 -2.1 to zero, the lift-off's to -25.8 11 16.3.
  INFERRED: the records must carry that motion (live, the clip played and the ship stood still). `stepDropship` now sets the
  runner along the roots from the marker 211.5 7.5 -22. If the client does draw the root too, the flight looks doubled but the
  landing still ends at the marker.
- End rows. DATA (bench): each client has 29, 44 with a body it holds, and 64 with the slots, values and medals (5.., 21.., 37..);
  only fields 0-4 were gone, with round 48's `endRows`/`sendEndRows`, which the port dropped. They are back in `Match.board` (so the
  own board and `sharedBoard` carry them). INFERRED: they are what the rows lacked; round 49 read that the cells do not use them.
- Biotic Grasp. DATA (bench): held at a Trooper and an Enforcer 8 m off, 0xF76's #375 holds the unit and it drains; the server's side
  is sound, so nothing changed. Not looked at: what the client predicts against a unit (its filter word, its hit volumes).

## The wave audit (branch retribution-waves, on 094e8ce1)

A later log (build 79eaa8d8, match 71C2) holds only that match's last 23 s (a server log cut short), no director or spawn line and no launch: no evidence for this audit either way.

Sources: `data/retribution_encounter_174.json`, the map chunk it was made from (a saved local asset inspection of 0x0DD0000B0000079F, its raw file searched for each spawner's UUID), graphs 0x128A, 0x1289, 0x105C, the latest live log (matches 3D8C, A2C3, 3626: lost in the breach; FC15: lost at 1606), and observed gameplay reference timings. Every claim is marked DATA or INFERRED. The node that spawns (STUStatescriptStateRegisterSpawnRequest) and the director's choice among entries are native: what they do with these fields is never DATA.

### What the data has for the upper floors

- DATA: the breach room (618's start box -109 5 -101, half 40 12 30) has floors at -0.25, 1.75, 3.75 and 5.75. Spawners at 5.75: doors 162, 1949, 1221, 2222, each with the keep-open flag (m_restrictToAISpawnRequests), slots 0x3696 (1 Enforcer, 2 Troopers) and 0x37E3 (3 Troopers). At 3.75: boat prop 1456 and zip lines 734, 1878. At 1.75: side doors 82, 1852 and door 495 (keep-open too).
- DATA: no entry of any director names 162, 1949, 1221, 2222, 495, 734 or 1878. Their UUIDs occur once in the map's entity chunk (their own record), in no other chunk of the map and no graph of the dump. The group 0x37E3 is named only by these doors. So the user is right that nothing came from the upper floor, and the data gives no rule for when they do. 13 of the 39 spawners are like this: those seven, 2051 and 929 (street), 1896, 1992, 755 (rotunda), 2045 (terrace).
- DATA: the entries' only sources in that room: 82/1852 (1.75), 1456 (3.75), ceiling rig 617 (30.67), 1128, 924, 2183 (-0.25). Live, 1456 did bring units (60 in the log) at 3.75. Nothing at 5.75 ever did.
- DATA: the placement rules were not the cause: `stepPending`'s ground search, `settle`, round 35's one-floor walk (`joined`, a walk's rule, no filter of places) and round 42's window (tag spots only, `arrivals`) never touch a spawner of an entry; a spawner has only its difficulty window. These doors were never asked. With them added to the arrival sweep over the map's collision, see "Tests".
- Retail: the sheets (02:47-04:11) show a balcony level and doors above the floor, but no frame shows a unit coming out of one: not proof either way. The description lists "maintenance doors" at 02:38, 03:00, 03:13, 03:44, 04:09, 04:36 without floors.

### What was missing, and why

1. DATA, a fixed pick: `Steps` took the k-th entry of an identifier for its k-th naming, and a chain the first not begun. 2195's order names 0x36B7 twice and the data has five, each its own chain, plus two 0x3652 no order names; 1105's names 0x31ED once of two. So every mission ran the same two terrace chains and no boat of the terrace ever came: 890, 889, 2125, 1448, 1735, 112, and gunships 556, 1784, 209, 938 were out of reach by this rule alone, as were 1105's second chain (boats 1116), 1171, 1504, 1983. DATA: m_fightWeight is 0.5 on one such entry (a weight, INFERRED) and m_useOnlyOnce marks the alternates. The video's terrace (gunship 09:47, boats 10:02-10:12, sniper 10:31) fits the chain 0x54D -> 0x359B -> 0x35A1 -> 0x35B6, the fourth in the data, which the server never played. Now a weighted draw without repeats (`Director.Pick`, INFERRED), seeded per mission; the unnamed 0x3652 join the draw (INFERRED).
2. DATA, one spot for a whole group: a tag source of count 1 (m_num) took one spot. Point groups hold clusters: 1425's six units on the street (live FC15: 1422's first wave was one Enforcer of them), 891's two boats, 2046's three, 415's four. Now the count takes the group, a special's spot alone (719's 89 and 165 are the story's and All Heroes' for one place). INFERRED that the count means the group.
3. Vehicles out: round 37's skip of a spot whose vehicle is out cost a no-budget entry its only round, so the wave was lost for good (461 after 1668's 1670, 2195's two 0x3595). Round 40's once an entry was not the fault and stays. Now only that stays. In the log every launch had its riders made at launch and off at the stop (DATA: FC15's five).
4. DATA, bot slots: a unit whose delay ended with all 28 bot slots held was dropped. None in this log (no such warning); a run with many alive could. It now waits.
5. Budget overshoot: `spawned < total` let one more group past the budget: 0x3530's 600 brought 10 from 1456 for a group of 500. Stopped once one came (INFERRED). The breach's single pass is now 22 Troopers and 3 Enforcers at Normal, DATA by count; retail estimate ~18-22 and ~4.
6. Round 45's loop: removed. DATA: 0x3382 is 1 for all six steps and the breach has no filler of its own; the loop brought 54 units in FC15 with 25 in the data. The real gap is about 50 s between the order's end and the charge (DATA: FC15's order 109 s, the breach 162 s). In its place, INFERRED: the 13 spawners no entry names fall to the director whose area holds them (`Encounter.Reserve`) and come one every 20 s, highest first, once a mission, while its phase lasts, past its order's end (`stepReserve`), so the upper floor doors come at about 20, 40, 60 and 80 s and the room is not dry at the end.

Not changed, DATA, for the user to decide: the breach's Expert-up specials (tags 0x567, 0x568, 0x569) carry the flag 0x27CA (m_requiredRulesetIdentifiers, on the tag source; the extractor does not read it), the All Heroes rule's flag as on the entries. Read as on entries, the story's Expert and Legendary would have no assassin or sniper in the breach; round 31 added them at the user's word ("no assassin on Legendary"), so they stay. Also `0x3576`/`0x3503` name an AI hint volume per entry (0xCCB: 1706, 1451, 221 in the room; DATA), which the units do not walk to: they go to the area's centre. Movement, left out. Point group 186 (four assassins, tag 0x585) and 1552 (eight units, tag 0x539) are named by no entry: no rule added, none was asked for spots.

The Assassin (DATA, bench): her chain ran and found points, but no blink moved her: the search's point is a marker, and `BodyWorld.Stands` knew only made entities, so `teleportTo` had no place (main's rewrite of round 38's node). `Stands` now knows the map's markers: 8 blinks where the bench had 1, each 10-20 m.

### Spawners, by director, highest first

Floor is the data's height of the prop (m). Units per group at the slot (T Trooper, En Enforcer, Sn Sniper, As Assassin, HA Heavy Assault). "Live" counts units in the four matches of the latest log (3D8C, A2C3 and 3626 ended in the breach; FC15 ended at 1606, so nothing past there was seen). "Before" says what kept the spawner unused before this audit; DATA unless marked.

| spawner | at x y z | floor | arrival | window | stay/hold | groups | director, entry | live | before this audit | now |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 769 | 2.0 5.7 -72.5 | 5.72 | zip line | all | - | 0x3593 1T | 472 0x31ED | 0 | reached, but passed over by the one-place round before the budget ended, or not reached live | as before, least used first |
| 1713 | 2.0 5.7 -54.5 | 5.70 | zip line | all | - | 0x3593 1T | 472 0x31ED | 1 | reached | as before, least used first |
| 815 | 2.0 -0.0 -71.0 | -0.04 | zip line | all | - | 0x3593 1T | 472 0x31ED | 1 | reached | as before, least used first |
| 823 | 2.0 -0.0 -53.0 | -0.04 | zip line | all | - | 0x3593 1T | 472 0x31ED | 1 | reached | as before, least used first |
| 909 | 1.9 -0.2 -62.0 | -0.25 | door | all | - | 0x35B7 1T | 472 0x31ED | 0 | reached, but passed over by the one-place round before the budget ended, or not reached live | as before, least used first |
| 617 | -104.0 30.7 -100.5 | 30.67 | ceiling rig | all | - | 0x3721 5T+1En | 618 0x3236 | 30 | reached | as before, least used first |
| 162 | -121.0 5.8 -134.5 | 5.75 | door | all | stays open | 0x3696 1En+2T, 0x37E3 3T | no entry names it; falls to 618 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 618's phase lasts (INFERRED) |
| 1221 | -85.0 5.8 -90.5 | 5.75 | door | all | stays open | 0x3696 1En+2T, 0x37E3 3T | no entry names it; falls to 618 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 618's phase lasts (INFERRED) |
| 1949 | -108.0 5.8 -134.5 | 5.75 | door | all | stays open | 0x3696 1En+2T, 0x37E3 3T | no entry names it; falls to 618 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 618's phase lasts (INFERRED) |
| 2222 | -90.0 5.8 -74.5 | 5.75 | door | all | stays open | 0x3696 1En+2T, 0x37E3 3T | no entry names it; falls to 618 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 618's phase lasts (INFERRED) |
| 734 | -140.0 3.8 -104.2 | 3.75 | zip line | all | - | 0x3593 1T | no entry names it; falls to 618 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 618's phase lasts (INFERRED) |
| 1456 | -126.0 3.8 -120.5 | 3.75 | boat prop | all | - | 0x33EE 5T | 618 0x3530 | 60 | reached | as before, least used first |
| 1878 | -140.0 3.8 -96.8 | 3.75 | zip line | all | - | 0x3593 1T | no entry names it; falls to 618 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 618's phase lasts (INFERRED) |
| 82 | -106.0 1.8 -120.5 | 1.75 | side door | all | - | 0x3438 3T, 0x371E 1En+2T | 618 0x3236 | 12 | reached | as before, least used first |
| 495 | -86.0 1.8 -116.5 | 1.75 | door | all | stays open | 0x3696 1En+2T, 0x37E3 3T | no entry names it; falls to 618 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 618's phase lasts (INFERRED) |
| 1852 | -102.0 1.8 -120.5 | 1.75 | side door | all | - | 0x3438 3T, 0x371E 1En+2T | 618 0x3236 | 6 | reached | as before, least used first |
| 924 | -92.0 -0.2 -74.5 | -0.25 | door | all | - | 0x3696 1En+2T | 618 0x3536 | 6 | reached | as before, least used first |
| 1128 | -104.0 -0.2 -70.5 | -0.25 | boat prop | all | - | 0x33EE 5T | 618 0x3236 | 25 | reached | as before, least used first |
| 2183 | -118.0 -0.2 -74.5 | -0.25 | door | all | - | 0x3696 1En+2T | 618 0x3536 | 6 | reached | as before, least used first |
| 1810 | 144.0 30.7 -21.0 | 30.71 | ceiling rig | all | - | 0x3721 5T+1En | 834 0x31ED | 0 | reached, but passed over by the one-place round before the budget ended, or not reached live | as before, least used first |
| 755 | 170.0 3.8 -8.0 | 3.76 | side door | all | - | 0x371E 1En+2T | no entry names it; falls to 834 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 834's phase lasts (INFERRED) |
| 1896 | 169.5 -1.2 -6.0 | -1.24 | door | all | - | 0x3696 1En+2T | no entry names it; falls to 834 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 834's phase lasts (INFERRED) |
| 1992 | 169.5 -1.2 -38.0 | -1.24 | door | all | - | 0x3696 1En+2T | no entry names it; falls to 834 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 834's phase lasts (INFERRED) |
| 5 | -7.0 -0.2 -48.2 | -0.25 | door | all | - | 0x3696 1En+2T | 1105 0x31EE | 3 | reached | as before, least used first |
| 261 | -16.1 -1.2 -27.3 | -1.23 | door | all | hold 5 s | 0x3696 1En+2T | 1105 0x31ED; 1105 0x31ED | 3 | reached | as before, least used first |
| 574 | -23.0 1.8 -100.5 | 1.75 | door | E-L | - | 0x3696 1En+2T | 1422 0x3242 (All Heroes); 1422 0x323F | 0 | reached, but passed over by the one-place round before the budget ended, or not reached live; its window is Expert up (DATA), so never at Normal | as before, least used first |
| 2051 | -41.1 1.7 -113.2 | 1.72 | door | all | - | 0x3696 1En+2T | no entry names it; falls to 1422 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 1422's phase lasts (INFERRED) |
| 929 | -31.8 1.0 -92.2 | 0.99 | plain point | all | - | 0x2EC6 1T, 0x2EC7 - | no entry names it; falls to 1422 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 1422's phase lasts (INFERRED) |
| 2159 | 79.1 3.8 -27.2 | 3.75 | door | all | - | 0x35B7 1T | 1606 0x31EE | 0 | reached, but passed over by the one-place round before the budget ended, or not reached live | as before, least used first |
| 695 | 71.3 -0.2 -42.5 | -0.16 | door | all | - | 0x3696 1En+2T | 1606 0x31EE | 0 | reached, but passed over by the one-place round before the budget ended, or not reached live | as before, least used first |
| 493 | 68.0 -0.2 -74.1 | -0.17 | door | all | hold 7 s | 0x371F 3En | 1606 0x31ED (All Heroes) | 0 | All Heroes rule only (DATA: 0x27CA) | same, not in the story |
| 1458 | 69.3 -0.2 -57.2 | -0.19 | door | all | hold 11 s | 0x371F 3En | 1606 0x31ED (All Heroes) | 0 | All Heroes rule only (DATA: 0x27CA) | same, not in the story |
| 2045 | 209.0 0.8 -53.4 | 0.77 | side door | all | - | 0x3438 3T | no entry names it; falls to 2195 | 0 | named by no entry, so no code path reached it | comes once a mission, one every 20 s while 2195's phase lasts (INFERRED) |
| 729 | 179.0 -0.2 17.0 | -0.24 | boat prop | all | - | 0x33EE 5T, 0x371A 5En | 2195 0x358C; 2195 0x3660 | 0 | reached, but passed over by the one-place round before the budget ended, or not reached live | as before, least used first |
| 1611 | 191.0 -0.2 15.5 | -0.24 | side door | all | - | 0x3438 3T | 2195 0x36B7 | 0 | reached, but passed over by the one-place round before the budget ended, or not reached live | as before, least used first |
| 1983 | 187.0 -0.2 19.5 | -0.24 | side door | all | - | 0x3438 3T | 2195 0x3652 | 0 | on an entry the fixed first-of-its-name rule never began | drawn among its alternatives (INFERRED) |
| 1171 | 193.5 -1.2 -41.0 | -1.24 | side door | all | - | 0x3438 3T | 2195 0x3652; 2195 0x36B7 | 0 | on an entry the fixed first-of-its-name rule never began | drawn among its alternatives (INFERRED) |
| 1504 | 187.6 -1.2 -55.9 | -1.24 | boat prop | all | - | 0x33EE 5T | 2195 0x365E | 0 | on an entry the fixed first-of-its-name rule never began | drawn among its alternatives (INFERRED) |
| 1515 | 201.0 -2.2 5.0 | -2.24 | door | all | - | 0x3696 1En+2T | 2195 0x3660; 2195 0x36B7 | 0 | reached, but passed over by the one-place round before the budget ended, or not reached live | as before, least used first |

### Vehicle spots (every launch the data has)

Riders are the spot's passengers by difficulty (DATA). "Live" is launches in the latest log. Every launch in it had its riders made as it set out and off at the stop (FC15: 1111, 1110, 892, 1670, 1672).

| spot | kind | stop x y z | speed | riders N / L | point group, tag | director, entry | live | before this audit |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 45 | gunship | 181.6 6.0 -9.7 | 30 | 4/4 | 46, 0x51B | 2195 0x36B8 | 0 | reached |
| 174 | gunship | 181.3 6.2 3.8 | 30 | 4/4 | 175, 0x51A | 2195 0x369F | 0 | reached |
| 556 | gunship | 179.7 7.8 -30.1 | 30 | 4/4 | 557, 0x51C | 2195 0x3595 (never begun); 2195 0x3595 (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 890 | boat | 219.5 -2.9 -39.7 | 20 | 3/3 | 891, 0x52B | 2195 0x35A1 (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 889 | boat | 214.7 -2.9 -24.6 | 20 | 2/2 | 891, 0x52B | 2195 0x35A1 (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 892 | gunship | -23.8 5.6 -42.6 | 30 | 4/4 | 1106, 0x4A3 | 834 0x320B; 1105 0x38FC; 1105 0x38FC; 1422 0x3242 | 1 | reached |
| 282 | gunship | -26.7 7.2 -62.9 | 25 | 4/4 | 1107, 0x4A3 | 834 0x320B; 1105 0x38FC; 1105 0x38FC; 1422 0x3242 | 0 | reached |
| 209 | gunship | -23.8 5.6 -42.6 | 35 | 4/4 | 1108, 0x4D8 | 1105 0x31ED (never begun); 1422 0x3242 (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 1111 | boat | -30.7 -3.3 -46.9 | 27 | 3/3 | 1109, 0x4CB | 461 0x31ED; 1105 0x31ED; 1422 0x31ED; 1606 0x31ED; 1606 0x3901 (never begun); 1668 0x31ED | 1 | reached |
| 1110 | boat | -30.6 -3.2 -54.7 | 25 | 2/2 | 1112, 0x57A | 1105 0x38FE (never begun) | 1 | every entry naming it was one the fixed rule never began |
| 1111 | boat | -30.7 -3.3 -46.9 | 27 | 3/3 | 1112, 0x57A | 1105 0x38FE (never begun) | 1 | every entry naming it was one the fixed rule never began |
| 1116 | boat | -46.4 -2.3 -55.3 | 25 | 2/2 | 1117, 0x57B | 1105 0x38FE (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 1110 | boat | -30.6 -3.2 -54.7 | 25 | 2/2 | 1118, 0x583 | 1105 0x31ED | 1 | reached |
| 1308 | gunship | 199.1 13.6 -19.3 | 30 | 3/4 | 1317, 0x54B | 2195 0x36B7 | 0 | reached |
| 938 | gunship | -40.4 12.7 -96.5 | 30 | 4/4 | 1428, 0x4D8 | 1105 0x31ED (never begun); 1422 0x3242 (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 1476 | gunship | 210.3 9.0 -10.2 | 30 | 2/4 | 1477, 0x55A | 2195 0x369F | 0 | reached |
| 1670 | gunship | 21.0 7.0 -68.4 | 40 | 4/4 | 1669, 0x4CB 0x4D4 | 461 0x31ED; 1105 0x31ED; 1422 0x31ED; 1606 0x31ED; 1606 0x3901 (never begun); 1668 0x31ED | 1 | reached |
| 1672 | gunship | 51.1 6.2 -66.6 | 25 | 4/4 | 1671, 0x4CF | 461 0x31EE; 1422 0x323F; 1668 0x31EE | 1 | reached |
| 368 | gunship | 51.1 6.2 -66.6 | 30 | 4/4 | 1673, 0x561 | 1606 0x31ED; 1606 0x3901 (never begun) | 0 | reached |
| 1784 | gunship | 209.8 8.7 -33.9 | 30 | 4/4 | 1785, 0x54D | 2195 0x36B7 (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 1448 | boat | 218.2 -3.0 -3.5 | 20 | 2/2 | 2046, 0x54A | 2195 0x369C (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 1735 | boat | 218.4 -3.0 -10.7 | 20 | 2/2 | 2046, 0x54A | 2195 0x369C (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 112 | boat | 216.2 -3.0 -17.4 | 20 | 2/2 | 2046, 0x54A | 2195 0x369C (never begun) | 0 | every entry naming it was one the fixed rule never began |
| 2125 | boat | 218.7 -2.9 -30.9 | 20 | 3/3 | 2126, 0x524 | 2195 0x359B (never begun) | 0 | every entry naming it was one the fixed rule never began |

### Directors and entries, as the data has them

Budget is 0x3174 (score, trooper or enforcer 100, sniper or assassin 200, heavy assault 300), alive 0x3191, every 0x3171 + 1.01 s, longest and shortest 0x3247 and 0x3248. Hold: waits all dead (0x34FC), counts alive under n (0x3538, 0x3544). "alt" is m_useOnlyOnce; "w" m_fightWeight where not 1. "old" marks the entries the fixed rule began.

| director | start, area centre | phase off | entry | sources | window | budget/alive | every | shortest/longest | hold | next | alt | old |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 410 | 168 6 -22, 190 2 -21 | rendezvous | order: (every entry); first delay 0 | | | | | | | | | |
| | | | 0x31ED | tag 0x4D0 | all | 600/500 | 2 | 15/15 | - | - | | old |
| 461 | 87 1 -12, 89 -1 -20 | rendezvous | order: 0x33C2 0x31ED 0x31EE; first delay 0 | | | | | | | | | |
| | | | 0x33C2 | none (a line) | all | 0/0 | 3 | 2/2 | - | - | | old |
| | | | 0x31ED | tag 0x4CB | all | 9999/600 | 10 | 0/0 | all dead | - | | old |
| | | | 0x31EE | tag 0x4CF | all | 0/0 | 0 | 0/1 | all dead | - | | old |
| 472 | -5 1 -67, -5 6 -63 | rendezvous | order: 0x31ED; first delay 2.5 | | | | | | | | | |
| | | | 0x31ED | spawners 823 1713 815 769 909 | all | 300/300 | 0 | 10/15 | all dead | - | | old |
| 618 | -109 5 -101, -111 5 -101 | breach | order: 0x3236 0x33C2 0x3236 0x3731 0x3236 0x3541; first delay 10 | | | | | | | | | |
| | | | 0x33C2 | none (a line) | all | 0/0 | 3 | 4/4 | - | - | | old |
| | | | 0x3731 | none (a line) | all | 0/0 | 3 | 4/4 | - | - | | old |
| | | | 0x3236 | spawners 82 1852 | all | 300/800 | 5 | 8/30 | <=2 alive, stop at longest | 0x3530 | alt | old |
| | | | 0x3530 | spawners 1456; tag 0x567 E-L | all | 600/700 | 5 | 8/40 | all dead, <=0 alive, stop at longest | - | | old |
| | | | 0x3236 | spawners 617; tag 0x568 E-L | all | 600/800 | 5 | 4/40 | all dead, <=2 alive, stop at longest | - | alt | old |
| | | | 0x3236 | spawners 1128 | all | 300/700 | 5 | 8/24 | <=2 alive, stop at longest | 0x3536 | alt | old |
| | | | 0x3536 | spawners 924 2183; tag 0x569 E-L | all | 600/800 | 3 | 8/40 | all dead, <=0 alive, stop at longest | - | | old |
| | | | 0x3541 | none (a line) | all | 0/0 | 5 | 4/3 | - | - | | old |
| 834 | 159 8 -22, 152 3 -22 | rendezvous | order: 0x31ED 0x320B; first delay 0 | | | | | | | | | |
| | | | 0x31ED | spawners 1810 | all | 0/0 | 5 | 1/1 | all dead | - | | old |
| | | | 0x320B | tag 0x4A3 | all | 0/0 | 5 | 4/30 | all dead, <=0 alive | - | | old |
| 1105 | -29 3 -47, -25 5 -55 | rendezvous | order: 0x31ED; first delay 0 | | | | | | | | | |
| | | | 0x31ED | spawners 261; tag 0x4CB; tag 0x583 | all | 0/0 | 0 | 5/0 | all dead, <=4 alive | 0x38FC | | old |
| | | | 0x38FC | tag 0x4A3; tag 0x4A3 | all | 0/0 | 0 | 5/0 | all dead, <=1 alive | 0x31EE | | old |
| | | | 0x31ED | spawners 261; tag 0x4D8 | all | 0/0 | 0 | 4/0 | all dead, <=3 alive | 0x38FE | | NEVER |
| | | | 0x38FE | tag 0x57A; tag 0x57B L-L | all | 0/0 | 0 | 5/0 | all dead, <=5 alive | 0x3900 | | NEVER |
| | | | 0x3900 | tag 0x4D5; tag 0x4D6 L-L | all | 0/0 | 0 | 5/0 | all dead, <=1 alive | 0x31EE | | NEVER |
| | | | 0x31EE | spawners 5 | all | 0/0 | 0 | 0/1 | all dead | - | | old |
| 1422 | -48 2 -102, -44 2 -97 | rendezvous | order: 0x31ED 0x3242; first delay 0 | | | | | | | | | |
| | | | 0x31ED | tag 0x4CB | all | 0/0 | 0 | 0/30 | all dead | - | | old |
| | | | 0x3242 | tag 0x4A3 | story | 0/0 | 0 | 0/999 | all dead, <=0 alive | 0x323F | | old |
| | | | 0x3242 | tag 0x4D8; tag 0x4D6; tag 0x54C L-L | All Heroes | 900/400 | 11 | 15/999 | - | - | | NEVER |
| | | | 0x3242 | spawners 574; tag 0x4E2 | All Heroes | 900/500 | 6 | 15/999 | - | - | w0.5 | NEVER |
| | | | 0x3242 | tag 0x4D5; tag 0x559 L-L | All Heroes | 1200/500 | 0 | 15/999 | - | - | | NEVER |
| | | | 0x323F | spawners 574; tag 0x4CF | all | 300/300 | 0 | 0/30 | all dead | - | | old |
| 1606 | 66 2 -45, 66 9 -46 | rendezvous | order: 0x31ED; first delay 0 | | | | | | | | | |
| | | | 0x31ED | tag 0x4CB; tag 0x561 | all | 600/500 | 5 | 0/0 | all dead, <=3 alive | 0x31EE | | old |
| | | | 0x31ED | spawners 1458 493 | All Heroes | 0/0 | 5 | 5/25 | all dead, <=4 alive | 0x3901 | | NEVER |
| | | | 0x3901 | tag 0x4CB; tag 0x561 L-L | all | 900/700 | 6 | 5/0 | all dead, <=3 alive | 0x31EE | | NEVER |
| | | | 0x31EE | spawners 695 2159 | all | 600/300 | 0 | 3/3 | - | - | | old |
| 1668 | 22 2 -58, 22 -1 -68 | rendezvous | order: 0x31ED 0x31EE; first delay 0 | | | | | | | | | |
| | | | 0x31ED | tag 0x4CB; tag 0x55F | all | 0/0 | 0 | 0/0.1 | - | - | | old |
| | | | 0x31EE | tag 0x4CF | all | 0/0 | 0 | 5/10 | - | - | | old |
| 2195 | 187 3 -21, 194 2 -24 | hold | order: 0x3820 0x36B7 0x33C2 0x36B7 0x3731 0x36B8 0x3541; first delay 5 | | | | | | | | | |
| | | | 0x3820 | none (a line) | all | 0/0 | 0 | 3/3 | - | - | | old |
| | | | 0x33C2 | none (a line) | all | 0/0 | 0 | 4/4 | - | - | | old |
| | | | 0x3731 | none (a line) | all | 0/0 | 0 | 4/4 | - | - | | old |
| | | | 0x3652 | spawners 1171 | all | 0/0 | 5 | 4/99999 | <=1 alive | 0x365E | alt | NEVER |
| | | | 0x365E | spawners 1504 | all | 600/600 | 3 | 4/99999 | <=1 alive | - | | NEVER |
| | | | 0x3652 | spawners 1983 | all | 0/0 | 5 | 4/99999 | <=2 alive | 0x358C | alt | NEVER |
| | | | 0x358C | spawners 729 | all | 600/600 | 3 | 4/99999 | <=1 alive | - | | NEVER |
| | | | 0x36B7 | tag 0x54B | all | 0/0 | 5 | 1/1 | - | 0x369F | alt | old |
| | | | 0x369F | tag 0x51A; tag 0x55A | all | 300/700 | 4 | 10/40 | <=4 alive, stop at longest | 0x36A2 | | old |
| | | | 0x36A2 | tag 0x54C; tag 0x531 L-L | all | 99999/900 | 3 | 4/120 | all dead, <=2 alive | - | | old |
| | | | 0x36B7 | spawners 1611 | all | 0/0 | 0 | 4/30 | <=2 alive | 0x3660 | alt | old |
| | | | 0x3660 | spawners 729 1515; groups 0x371A 0x3438 | all | 300/800 | 3 | 8/30 | <=6 alive | 0x3661 | | old |
| | | | 0x3661 | tag 0x544 | all | 99999/700 | 3 | 4/120 | all dead, <=2 alive | - | | old |
| | | | 0x36B7 | spawners 1171 | all | 0/0 | 0 | 2/10 | <=2 alive | 0x3595 | alt | NEVER |
| | | | 0x3595 | tag 0x520; tag 0x551 E-L; tag 0x51C | all | 99999/900 | 15 | 4/120 | all dead, <=1 alive | - | alt | NEVER |
| | | | 0x3595 | tag 0x51C | all | 300/700 | 15 | 14/30 | <=6 alive | 0x3596 | | NEVER |
| | | | 0x36B7 | tag 0x54D | all | 0/0 | 0 | 4/15 | <=3 alive | 0x359B | alt | NEVER |
| | | | 0x359B | tag 0x524 | all | 0/0 | 4 | 3.5/3.5 | - | 0x35A1 | | NEVER |
| | | | 0x35A1 | tag 0x52B | all | 600/700 | 8 | 4/30 | <=3 alive | 0x35B6 | | NEVER |
| | | | 0x35B6 | tag 0x528; tag 0x552 E-L | all | 99999/800 | 5 | 4/120 | all dead, <=2 alive | - | | NEVER |
| | | | 0x36B7 | spawners 1515 | all | 0/0 | 5 | 5/5 | <=2 alive | 0x369C | alt | NEVER |
| | | | 0x369C | tag 0x54A | all | 600/600 | 8 | 4/30 | <=1 alive | - | | NEVER |
| | | | 0x36B8 | tag 0x51B | all | 300/800 | 12 | 12/30 | <=4 alive | 0x35A5 | | old |
| | | | 0x35A5 | tag 0x52C; tag 0x530 | N-E | 9999/400 | 4 | 15/0 | all dead | - | | old |
| | | | 0x35A5 | tag 0x581; tag 0x52D | L-L | 9999/300 | 4 | 15/0 | all dead | - | | NEVER |
| | | | 0x3541 | none (a line) | all | 0/0 | 5 | 4/7 | - | - | | old |
| 2196 | 187 3 -21, 194 2 -24 | dropship | order: 0x3615; first delay 0 | | | | | | | | | |
| | | | 0x3615 | tag 0x53B | all | 9999/600 | 0 | 2/50 | all dead | 0x3983 | alt | old |
| | | | 0x3983 | none (a line) | all | 99999/300 | 0 | 6/99999 | - | - | | old |

### Unit counts per wave, against the data's budgets and the retail estimates


Counts at Normal: the breach's single pass is DATA by the budgets and groups above with the no-overshoot rule (INFERRED); the reserve's are its groups, taken in turn. The other rows' retail estimates come from the description, whose sections cut the mission differently from the directors.

| section | data's entries | reserve (INFERRED) | retail estimate | old server, live FC15 |
| --- | --- | --- | --- | --- |
| breach, 618 | 22 Troopers, 3 Enforcers | 14 Troopers, 3 Enforcers | ~18-22, ~4 | 50, 4 (the loop) |
| street, 1422 | group 1425: 4 Troopers, 2 Enforcers; 2 Snipers (one the cut-scene's) | 2051: 2, 1; 929: 1 | streets in all ~24, ~8, 1 Sniper | 1 Enforcer, 2 Snipers |
| canal, 1105 | one of two chains by draw (boats, gunship, doors) | - | with the above | 9, 5, 1 Sniper |

Bench, the whole mission over the map's collision at Normal, one draw, units by section (players fighting, DATA): 618: 39; 1422: 7; 1105: 16; 472: 6; 1668: 8; 1606: 1; 461: 8; 834: 7; 2195: 31; extraction: 1. Total 124 (round 35's table: 106). All arrived, none stuck; 35 of 618's 39 attacked a player.

The reserve puts the breach at about 1.6 times the retail estimate: it is INFERRED and `reserveEvery`, or the groups the doors take, is where to turn it down.

### Tests

Each fails without its fix. `match/retribution_waves_test.go`: `TestARetributionEveryEntryOfTheDataCanRun`, `...ADrawTakesAnEntryOnceAndByItsWeight`, `...BreachUpperFloorDoorsBringUnits` (fails if the data's four doors at 5.75 m stop bringing units), `...EverySpawnerFallsToADirector`, `...ATagSourceBringsItsWholePointGroup`, `...ARoundDoesNotPassItsBudget`, `...AVehicleOutDoesNotCostAnotherEntryItsLaunch`, `...AUnitWaitsForABotSlot`, `...BreachDirectorPlaysItsOrderOnce` (replaces round 45's). `TestARetributionAssassinBlinksAroundAndReturns` for the blink. `TestARetributionSnipersStayOnTheirHighGround` now stops the directors it walks through (its nil unit was the 28 slots). `arrivalSources` now sweeps the 13 unnamed spawners too: at Normal, over the map's collision, all of them reach walkable ground. Two runs of this tree: 0 failures, and 2 (two Troopers of spawner 1456, which this audit does not touch; one run of the base had 0). The other three cards were not finished within a run's 9 minutes.

The whole-mission check still fails (it did before this audit): 8 units that hurt nobody (most 6) and two single ticks over 60 ms (106 ms at 1105, 104 ms at 1668, with the bench's machine shared). Not checked live: anything of this audit. Bench only: the draw, the reserve's rate and whether the upper floor units walk down to the players on the live map's nav.

## Round 47

Base: round 46's tree `6e9f67a2ccea35cefa33eddddf28f7c9f9d3fbd1`. Bench-proven unless marked; tests in
`match/retribution_round47_test.go`, each failing without its fix (checked by taking each out). Nothing checked live.

- The pose held till the last lands (item 2), DATA (the bench, the atrium rig 617's six units, each unit's client copy decoded
  from the chunks it is sent): the unit body's arrival state 0xE62 n63 (state 24) is on from the unit's making until 1.5-2.1 s
  after the LAST unit landed. Its fall loop (0x553, looping) and its landing clip (the group's 0x54C, 1.03 s) are both played
  in that one state, the landing by a second 0x7C8 in the tick the unit lands, which takes n63 again on the server in the same
  tick: no frame ever carries n63 off, and the state is no remote-synced node (no RM item), so the client never began the
  landing and played the fall loop on until n63 ended (the landing's length plus round 33's 1 s grace). The drop graph 0x13B4
  has them as two states (n4 the loop, n8 the landing). Now a unit's fall loop ends as it lands and its landing comes
  landingGap (0.05 s, past the next frame) later as the state taken anew (`stepArrivals`, `aiBrain.landAt`): on each unit's
  client n63 goes off at its own landing and its 1.03 s landing clip follows. Test
  `TestARetributionEachRopedUnitEndsItsOwnFallPose`. Not a group variable, a shared entity or a message to the group: the
  data's 0x13B4 is per unit, and so is the server.
- The ropes (item 1). DATA: the atrium and rotunda rigs' ropes are the rig model's own bones (0x22EF, model 0x5B06: 35 bones;
  round 25's clip 0x4F43 drops bones 0xB1B..0xB2A 30 m), moved by its arrival clip, which its 0xF65 plays in state 4; the bench
  shows the client gets the rig's 0xF65 frames with state 4 on from the units' coming for 3.0 s (0.21 to 3.20 s; its kick,
  state 13, at 0.30 s). The units slid at round 27's 8 m/s (INFERRED from the video), so the last two of the six (delays 0.5-0.8
  s, data's group 0x3721) were 1.2 s past the rig's clip on their ropes. 0x13B4 holds no unit up (no movement mod): they fall
  as their mover falls, at 1.75 x 10 m/s/s up to 30 m/s (the Trooper's mover data), and are now all down 2.05-2.64 s in, inside
  the rig's 3 s (`stepRope`; a vehicle passenger's way from its seat falls the same, a boat's hop of under a metre takes
  ropeLeast). Test `TestARetributionRopedUnitsAreDownWhileTheRopesAreOut`. INFERRED: that the ropes are drawn while state 4
  plays (the client was not seen).
- The gunship's ropes (item 1): closed, no change. The coordinator's reading of the retail video (Og1vJQyGdaM, 05:46, 06:15,
  09:47-09:51, 11:08-11:10): the gunships hover with an open, lit belly bay, the troopers visible inside, and drop out with no
  rope in any frame; retail has no gunship ropes, and the free fall from the seat matches. What was searched before that:
  - 0x11E0's eight effects (0x2249, 0x224A, 0x2330, 0x2331, 0x233F, 0x2340, 0x235F, 0x21AB): 384-byte EFCT files naming a 02C
    sound and a hard point each (0x0E, 0xA4, 0x1AB): sounds, no model.
  - 0x11E0's create step: m_spawnJobID is not the definition (local asset inspection: m_entityDef is, m_spawnJobID); its
    #11035 is 0xAF1's parameter 0x483, a message no graph sends (native; its GUID 0xAF1 is named only by 0x11E0 and 0x1547). The
    made entity gets 0x1433 (#14030e = 0, #14541e = 1) and 0x1217, which attaches it at the hard point (STUStatescriptStateAttach, the
    parameter 0x408), gives it a combat-mod filter and the stacks #14205e, #14179e, #9455e, plays 0x1432 and 0x144D on it
    (STUStatescriptStatePlayScript) and lets it go on 0xA44 / 0xA45 / 0xA2A. 0x144D and 0x1432 are AI behaviours (STUStatescriptStateAIBehavior, the face
    STUStatescriptStateAIFaceVector: menkai-pro-server-174 docs/game/systems/training-bots.md), and #14541e is read by the units' 0x1254 to choose
    their arrival bark (n18). So the made entities are the passengers (a spawn kind the native spawn passes), not ropes.
  - The gunship model 0x5EC6: 14 bones, no rope chain; its 11E0 anims (states 27 and 30 at the stop) reach the client (bench).
  - The passengers' clips: the Trooper's 0x553 (0.2 s loop) and 0x554 / 0x54C (0.37 s, 1.03 s) are played; no rope effect or
    CosmeticEntity in 0x13B4, 0x1254, 0x1217, 0x1432, 0x144D, 0x1433, 0x102F, 0x13AA, 0x1034, 0x1127, 0x0C83, 0x0F68 (the only
    CosmeticEntity of the units' graphs is the Sniper's grapple, 0x142C).
  - The zip-line props 0x23D7 (model 0x5BF4, breakable, one zone) play their clip 0x56B the same way (state 4 on the client,
    bench).
  - Not searched: client reference (no rope class or name to look for: no runtime type names), public format references (it reads the same
    assets), the retail sheets for the gunship drops (timing observed from gameplay reference).

## Round 46

Base: round 45's tree `27da4528d5373f692263c867ab5c4858c66ea568`. Bench-proven unless marked; test in
`match/retribution_round46_test.go`, failing without its fix. Nothing checked live this round.

- The ropes (item 4a): not made, because 0x11E0's four creates are not ropes. DATA (local statescript graph data; local asset inspection
  STUStatescriptActionCreateEntity`): the class has its definition field m_entityDef and a hero field m_aiHero; 0x11E0
  n33-n37 (and the boat's 0x1547 n30-n34) leave both empty and set m_spawnJobID to #11035, which the graph takes only
  from 0xAF1's parameter 0x483 (0x11E0's entry; no graph of the install sends 0xAF1: native), with team 1 (m_explicitSpawnTeam), the
  mode's #6751 (the difficulty, round 39) in m_aiDifficulty and the hard point in m_aiHeroBundle. Each made entity (#11210) then gets
  0x1433 (#14030e = 0, #14541e = 1, #14071e) and 0x1217 (STUStatescriptStateAttach attaching it to the sender at the hard point 0x408,
  a combat-mod filter, #14205e, #14179e, #9455e, let go on a message), whose variables only the units' own graphs read
  (0x1436, 0x1254, 0x142C, 0x1127, 0x1034, 0x102F). So the vehicle makes its passengers at its hard points (round 44's seats),
  of a kind the native spawn passes; no rope entity is in the vehicle's data. INFERRED: #11035 is the passengers' spawn kind.
  The server makes the passengers itself (rounds 36, 44, 45), so createEntity was not changed: with no definition the creates
  stay empty. Where the retail rope is drawn from (one of 0x11E0's eight effects 0x21AB... 0x235F, the gunship's hover
  clips, or the passengers' own clips) was not found.
- The pose till the last lands (item 4b). DATA: the drop graph 0x13B4 (the dropships' units, the spawn table's
  m_extraBodyScripts) runs per unit: on 0x9BE (sent by the unit's spawn graph 0xF68) it casts 100 m down, loops 0x553 while over
  4.9 m and plays its landing (n14 -> n8) for itself; nothing in it waits for the group or a rope. The server mirrors that per
  unit (stepArrivals). Not found what holds the pose on the client.
- The dropship (item 5). DATA (the map's entity chunk): placeable 1802's 0x146E override 0x37EE (#14318) is an entity
  reference (uuid aba2d397cdfdfb49bacf75626b8bf42c) to the marker of definition 0x176 at 211.5 7.5 -22, 5 m from the boarding
  marker 1712 (206.74 5.34 -20.38), and the landing's Anim state (0x146E state 2) names #14318 in m_scriptAnimatedMoverAnchor. The shipped
  map objects keep 1802's graph without that override, so the server and its records kept the ship at its own placement
  (160.25 1.14 35.88), 73 m off and 4 m under the terrace; retail's ship hovers at the terrace (video 12:10, from inside it).
  The create (the placeable's own model, 0x229B's STUModelComponent) and the records reach a client 200 m off (bench), so
  neither distance nor the model was the fault; no show state of 0x1457 or 0x1467 is needed (none names the ship). Now, once
  its landing begins, the ship stands (and is recorded) at the clip's origin (`stepDropship`, `archives.DropshipOrigin`).
  Test `TestARetributionDropshipLandsAtItsClipsOrigin`. INFERRED: that m_scriptAnimatedMoverAnchor is the entity the clip's root is relative to,
  and that the client did not resolve #14318 itself (it showed nothing at the terrace live).

## Round 45

Base: round 44's tree `abe4cc452a7c34126d67d197cca50d839ae0ecf7`. The user's first won run (exe 7ffcc1eb, match 1880, "team 1
wins" at 11:06:54; `live_r44`). Bench-proven unless marked; tests in `match/retribution_round45_test.go`, each failing without its
fix (checked by taking each fix out). Nothing checked live this round.

- Breach waves dry up (item 1). DATA (the log): the breach director 618 started 10:55:54, 10 s before the press,
  ran its six steps (0x3236, 0x33C2, 0x3236, 0x3731, 0x3236 -> 0x3536, 0x3541) in 98 s and was "done" at 10:57:32. The charge
  blew at 10:58:34 ("mission phase 1 done"), so the last 62 s brought no unit. It was neither the budgets nor the one-special
  rule nor the spawners: the director simply ran out of steps. DATA (the map's director 618, local asset inspection of the entity
  chunk): its 0x3382 (1289's #13186, each step's repeat count: n21/n22 into #13188, the repeat test n20) is 1 for all six, and
  1289 sets #59 = 2 after the last step (n26 -> n27): the data's director runs its order once. 0x105C's own endless filler
  spawn (n148/n158, STUStatescriptStateRegisterSpawnRequest with 9999 and randomInt*100 alive, 45-70 m, on #13973 which a director's 0xA14 sets) is
  under the rendezvous phase (n46, 0x9E4), not the breach's (n45, 0x9E3). The breach's length is the data's (0x105C n121's
  0.5 s restarted chase of #154 over #13904, 105 -> 20 s: about 145 s, as live). Changed (removed by the wave audit; INFERRED, the user's account of
  retail): the breach director begins its order again when its last step ends while the breach is still to be placed or
  charging (`nextStep`). Test `TestARetributionBreachDirectorKeepsSendingWavesTillTheBreach`.
- The Heavy Assault after the wall (item 2). DATA (0x1408, local statescript graph data): the front contact sets #559 = 1 and #59 = 2
  (its n120/n121); the switch on #559 (state 54) drops the pinned #536 (STUStatescriptActionTeleportTo) and plays the 2 s recovery (state 55).
  The wall (round 37) ended the charge state alone, so the graph took the no-hit end and the unit's AI walked straight on.
  Now the wall writes #559 = 1 as the hit does and the unit stands for the recovery (`chargeIntoWall`, chargeRecovery 2 s).
  Test `TestARetributionHeavyAssaultRecoversAfterTheWall` (he moves under 0.5 m in the 2 s, state 55 runs, the player is let
  go). INFERRED: that the wall's end is the hit's.
- Vehicle dismount (item 3). DATA (the log, 11:00:43): gunship 1670's passengers came "at 18.9 6.8 -67.3" at once (2-4 m from
  their seats) and were stood on walkable ground up to 11 m off ("lands at 34.3 5.7 -67.4, not 23.4 6.2 -68.7"): a snap.
  Now a passenger leaves from its seat (`alight`): a gunship's down the line under its hard point to the first ground, a
  boat's off the deck to its quay place, each to the ground it can walk from (as settle picks), carried there by the rope's
  slide (`stepRope`, now along the straight way at ropeSpeed, 0.6 s at least) with the fall loop, then its landing. Test
  `TestARetributionVehiclePassengersComeOffSmoothly` (gunship 1670, boat 890: no step over 0.5 m in a tick; 3.2 m before).
  INFERRED: the boat's hop (no clip of the boat group; data/retribution_encounter_174.json has none) and the line straight
  down from the hard point. Not done: the rope entities 0x11E0 n33-n37 make (their CreateEntity names its definition through
  #11035, which 0x11E0 takes from a message's 0x483, and its place through the hard point m_aiHeroBundle, neither read by the
  server's CreateEntity: no rope is made, item 4a).
- Rope arrivals (item 4): not done. 4a as above; the ceiling rigs' ropes are the prop 0x22EF's own clip (0x4F43), not traced on
  the client this round. 4b: on the server each unit ends its own slide (stepArrivals per unit; live 10:56:59-10:57:00 the
  ceiling's six landing clips ended within a second of each other); what holds the pose on the client was not found.
- The extraction (item 5). DATA (the log): phase 4 began 11:06:20, the ship object 1802 (entity 8000070A) began its landing
  0xA1A that second, and at 11:06:54 0x100B ended the match won (director 2196 "ends with its phase"): the players were in the
  zone of marker 1712 (0x1457's count). DATA (bench, the player at 1712): the client gets the ship's create and its movement
  records, at its placeable's 160.25 1.14 35.88, 73 m from 1712 (206.74 5.34 -20.38) and 4 m lower. The map has one 0x229B
  placeable (DATA, the entity chunk), and the landing clip's root ends at the object's own place (round 38). Not changed: no
  data puts the ship nearer 1712; why the players do not see it there is open (the client's draw of the clip's root).
- `TestARetributionSpecialsPlateWaitsForItsIntro` and `...TroopersVolleyIsOffBetweenBursts` (the presentation agent's
  `retribution_present45_test.go`, in the working tree, not in this round's files) fail in the shared tree; not touched.
## Round 48 (presentation)

Base tree `3ddc51c2a4bd372118f317447cad58b4c34df9d6` (round 47, presentation). Tests in `match/retribution_present48_test.go` and
`heroselect/pose_test.go`, each failing without its fix (checked by taking each out). Nothing checked live this round.

- End board rows (item 1). DATA: 0x14CC's presenter STUStatescriptStateUXEndOfMatchLeaderboard has m_populateHeroStats and m_useSavedEndOfMatchStats; its update uses the live builder when
  m_useSavedEndOfMatchStats is false (0x14CC: 0). The live builder walks the world's component-44 list; an entity is a row when it has
  components 29 and 64 and resolves to a possessed body with component 43. The row copies component 64 and the player's id and inserts it under the column. Component 64's fields 0-4 are nested stat pairs (u64 packed, f32), 35 (u16) and 36 (the On Fire
  flag) have flags 0; 5-34 and 37-44 are owner-only (flag 0x10). A nested struct encodes its fields one after another with no
  mask, matching `world.StatPair`'s writing. Per player on the bench (two players): the own
  entity's create carries 26, 29, 74 and 64 (fields 5-44), its 44/75/65 come once it has a body; another player's create
  carried 26, 29, 74 only, 44/75/65 by showPossession, 64 only in round 32's end update. Now every player entity's create in a
  mission carries 64 fields 0-4 (the mode's player stats with his numbers, `endRows`): another player's alone (no owner-only
  field), the own one beside its board (`board`). The end update still sends the final numbers. Test
  `TestARetributionEveryPlayerHasAnEndRowOnEveryClient` reads every record each client gets of each player's entity, component
  64 by the field table: each client has 29, 64 and a 44 naming a body it has for both players, with the right
  row values. Why the own row was missing live is not found: the own entity had all of that before this round on the bench
  too. Not read: what the rows bind to on screen.
- Line-up pose (item 2). DATA (graphs XML 0xF44, 0x1465; `data/game_graphs_174.json.gz` m_syncVars): 0xF44's client-only n17
  (state 9, under n30 state 19) holds 0xA12 to everyone with param 0x5D = the instance's #940 (STUParamOut); the actors'
  client-only n3 (state 2, m_paramBehavior xD423A783, under the shared BD02E168 state 33) takes 0x5D into #13964 and n2 sets #1344 =
  contains(#13964, the actor's #940, a STUConfigVarHero of the placeable). #940 is an instance-scope synced variable of 0xF44
  (m_syncVars #12164, #940, #9102: presence bit 1), which retail's server sets in the stack n29 (#940 = #13161e). Our frames
  carried #940 and #13161 as entity variables only, so the client's 0xF44 instance had no #940 and n17 sent no hero (the
  decoded frames: #940 nil). Now the own controller frame (FrameOptions.Pick) and a teammate's line-up frame carry the pick as
  0xF44's #940. Test `TestTheLineupPickFramesCarryTheControllersHero`. The actor entities run on the server (shownKinds 0x1465)
  and drew live (rounds 10-13), so they exist; the hero's form: both sides are hero GUIDs. INFERRED: that the client's
  shared stack n29 did not set #940 itself and that this was the missing piece; the actors need no server variable for it.
- Loading screen (item 3). DATA: STUConfigVarGetGameModeRulesetLoadingScreen (STUConfigVarResource, field m_gameModeRuleset) evaluates m_gameModeRuleset when set (0x147's is null), else reads the active game setup's STUGameRuleset (hash 0x43F40C0F) and returns `m_gamemode.m_loadingScreen`. Story ruleset 0x0FD...8D sets m_loadingScreen 0x09A...63F; 0x9C, 0xFD, 0x103, 0x12F name none (their generic screen is then retail's too).
  Our 20300's game setup omitted the ruleset field (a custom room's mode entry holds its ruleset there). With OPENWATCH_EXP_RULESET=1 a mission's 20300 now names its card's ruleset there
  (`setupRuleset`, archives.Mission.Ruleset). Test `TestARetributionGameSetupNamesItsRulesetOnTheSwitch` (the encoded 20300
  holds it). INFERRED: that the system object read is this game setup; hence a switch, off by default. Live: start the server
  with the switch set, queue a story card: the loading screen should be the Blackwatch one (0x63F) and the mission should load
  as before; without it, the generic one. A failed load (an error on 20300) means the setup is not that object: run without it.

## Round 47 (presentation)

Base tree `2bf9894f9543b72cc8f403c62d78517cb5061d93` (round 46, presentation). Bench-proven unless marked; tests in
`match/retribution_present47_test.go` and `heroselect/skip_test.go`, each failing without its fix. Nothing checked live this round.

- Skip-cinematic UI (item 2), built. DATA (local asset inspection, `1195`, `13A6`, `F44`; owner slots and presence from the graphs'
  data): 0xF44's state 6 (STUStatescriptStateSubScript, owner slot 6) plays 0x1194. 0x1194 has 12 owner states (0, 1, 3, 4, 5, 18, 19, 21, 25-28 at
  slots 0-11) and 7 presence variables (#12164, #13252, #9830, #9831, #154, #7566, #14319). While a movie holds 0x6AF (13A6 n12,
  server-only) 0x1194's n7 (state 5) has it, n3 (state 3) switches on #12164 and n4 (state 4) on #9831 (the vote); under n4 always
  n0 (state 0) holds 0x79C to the mode, n50 (state 25) starts the client's n33, which takes the movie's own client-only 0xA36
  (13A6 n3) into the panel n2, and n1 (state 1) waits for 0x1195's 0x8C8, whose n51 (state 26) runs the client's voters (n15
  FindEntities into #7566/#12989, n17 an icon a voter, n27 the all-voted effect). Our controller frame had no 0x1194. Now, while
  a movie plays and its vote is not over, the mission controller frame plays 0x1194 with those states and #12164, #9830 = 1, #9831
  (the player's vote), #154 and #7566 (the team's player entities; INFERRED: the list n15 filters); a new frame goes when the vote
  changes (`controllerSig`) and none once the movie ends. The vote resets per movie instance, so the ending comic (0x100B n169
  plays 0x13A6 again) is votable too. Writing #7566 needed an entity array value (`statescript.Entities`). The frame reads back
  through the client's tables. Tests `heroselect.TestTheMissionControllerFrameCarriesTheSkipPanel`,
  `TestARetributionMovieShowsTheSkipPanelAndTheVote`. Not done: teammates' controller entities carry no 0x1194, so whether the
  other players' icons light depends on what n15 filters (INFERRED; not read). The key: logical button 11 (command bit 0x40), as
  round 7 measured; the skip itself is the server's count (`stepSkipVote`).
- End screen rows (item 1), found, not fixed. DATA (the dump): the leaderboard view model 0x0A88...032 (local asset inspection: members
  0x5912 nested 0x033, 0x41A4/0x41A5, 0x62D2 nested 0x175) is filled by native code at - (it checks the type at). fills the columns (0x033: title 0x67AA, sort 0x677C) from a per-mode list. builds the rows: for each
  column (0x5912 list), into its 0x1D8E (0x020), it walks the world's list of component 0x2C (44, possessor) entities
  (returns 0x2C) and keeps an entity only if it has component 0x1D (29: mask 0x20000000 word 0) and
  component 0x40 (64: mask 1 word 1); then it resolves the possessed entity, asks of it, reads the
  column's stat from component 64 and adds the row; fills a row's name (0x48F) and
  the player info (0x65AD, 0x62D2 of type 0x0C3). So a row is a player entity with 44, 29 and 64 whose possessed body resolves. Ours:
  the own entity has all three; another player's entity has 44 and 29 but gets 64 only as round 32's end update (never in its
  create). Why the own row is missing too was not found (is partly still encrypted in the dump). Next: send component 64 in
  every player entity's create on every client, live-checked (a create the client rejects drops the whole frame: not sent blind).
- Hero-select pose (item 3), found, not changed. DATA (local asset inspection, `F44`): 0x1465's n3 (state 2, client-only, m_paramBehavior =
  1) takes every holder's 0xA12 into the array #13964, and n2 sets #1344 = contains(#13964, the actor's #940) (STUConfigVarArrayContains), whose
  data flow n4 (state 3) selects the pose. Each holder is a controller's client-only n17 (state 9) under F44 state 19, its param
  the instance #940 that F44's stack n29 (state 18) sets from #13161e. So the data addresses every picked hero at once (not one); our
  frames turn states 18-20 on and carry #13161 for the own and the teammates' controllers. What keeps the poses off live was not
  found statically.
- Loading screen (item 4), found, not fixed. DATA: the client's loading graph 0x147 presents its screen through
  STUStatescriptStateUXLoading (n33 state 18; its second one, unique id 275, state 61), whose screen is the expression
  `#14575 or 0x0C0.05A`; #14575 is set only by a stack (dragon id 957) to STUConfigVarGetGameModeRulesetLoadingScreen, a native config var (type info,
  ctor); its evaluator was not found (the evaluators are runtime classes registered through tables like ->
  by no immediate hash). No constant of 0x09A...63F (or of any screen) is in the dump; round 8's raw scan of every asset
  found no reference. The Archives celebration 0x0430...A8 is not in the manifests local asset inspection. Not changed.
## Round 46 (presentation)

Base tree `fca763f3cc363339c30e2046d5ae9ea48e273274` (round 45, presentation). Bench-proven unless marked; tests in
`match/retribution_present46_test.go`, each failing without its fix (checked by reverting each); code in `match/retribution46.go`.
Nothing checked live this round.

- Kill feed (item 1). DATA (retail s11, 07:18-07:23): a top-right line "WAMO -> HEAVY ASSAULT" for the Heavy Assault's kill and
  none for the three troopers killed in the same seconds (centre "ELIMINATED TROOPER" x3 only). The bench agrees on the server's
  side: 0xC18 n16 reads #10155 (0x27AB), true in the Trooper's and the Enforcer's records and false in the Sniper's, Heavy
  Assault's and Assassin's, and only the specials' deaths begin the remote pulser n23 (state 8). The client's n22 then asks
  STUConfigVarGetEntityName (GetEntityName) of the body before n12/n13 post 0x765 to the feed 0xDEA; the client names an entity by its owner (the
  entity whose 44 = 0x2C links to it) and an owner with component 92 (0x5C, STUAIBot) by the hero GUID in its first field
  (menkai-pro-server-174 `docs/game/systems/kill-feed.md` sections 13-15, MIT:, live-proven for its training bots'
  controllers). Each unit's parent definition is such an AI controller (DATA, local asset inspection: 0x1D41, 0x1E7E, 0x1EBC, 0x1EBE,
  0x227A hold STUAIBehaviorComponent and STUAIBot); a unit's notice entity was a name-only player entity with no link. It is
  now made as the unit's controller: that definition, the team word, 44 naming the body in its three slots and 92 its hero
  (`unitNoticeCreate`; component 92's fields u64 + u32 in `world/components.go`). The 25005 notice names it as before. Test
  `TestARetributionUnitsControllerNamesItForTheKillFeed` (the create carries the hero; a special's death pulses 0xC18 state 8 on
  the client's copy). RISK, INFERRED: round 1 gave units a possessing player entity and no unit was drawn live; this one is the
  data's controller definition, not a player's, but it is not live-checked. To undo: `visibility.go` back to `nameOnlyCreate`.
  The feed's victim icon is the client's (from the hero; not read).
- Windows (item 5). DATA (bench, spawner 815): the window's 0xF65 kick (state 13) came 1.42 s before its unit's 1.47 s slide
  (0x569) ended. A zip-line window (definition 0x23D7) now keeps its kick while a unit within 3 m of it is still on its arrival clip,
  and breaks as the clip ends (`windowWaits`; INFERRED that the clip's end is where the unit comes through); state 13 stays on that
  long. Test `TestARetributionZipWindowBreaksWhenItsUnitComesThrough` (needs OPENWATCH_GAME). The window missing on one client:
  not found. A late joiner gets a broken server-made prop broken in its create (`objectCreate`, component 118) and the field's
  broken bytes again (`server.breaksAgain`), and every arrival prop is in every client's spawn frame (`objectUpdates`), so the
  code gives no client a different state; open, needs a client-side look.
- Loading screen (item 6). DATA (local asset inspection): the Rialto night header 0x079...79F has m_loadingScreen 0x0C0...13E39 (the
  night picture) and m_mapType 2; the menu headers 0x8B4/0x8BE have none; the mode record 0x0C5 0x25 and the queue card 0x0C7 0x58
  hold no screen or texture field. 0x63F (the Blackwatch screen) stays referenced by no data read (round 8). Not changed.
- Hero-select stance (item 4). DATA (0xF44, 0x1465): the hold of 0xA12 is 0xF44 n14 (state 9, client-only) under state 19,
  parameter 0x5D = the controller's #940, its target STUStatescriptGameMessageTargetBroadcast (everyone); each actor's 0x1465 n2 (client-only) keeps the last
  0x5D in #13964 and n1 sets #1344 = (#13964 == its #940). INFERRED: with two players' controllers holding 0xA12, an actor keeps
  one of the two picks, so at most one actor poses. Not changed; needs the client's order of the holds.
- End screen rows (item 2) and the skip UI (item 3): not worked this round.

## Round 45 (presentation)

Base tree `abe4cc452a7c34126d67d197cca50d839ae0ecf7`. The user's live win (match 1880, 10:55-11:08, `live_r44`) and the retail
frames (observed gameplay reference frames). Bench-proven unless marked; tests in `match/retribution_present45_test.go`, each failing
without its fix (checked by reverting each). Nothing checked live this round.

- Trooper weapon effects (item 2). DATA (bench, the client's copy of the unit decoded from its chunks): a mission unit is a hero
  bot, so `Player.HoldVolleys` named its volley (0x102E state 23) on in every snapshot, the training bots' rule for a volley that is
  on and off in one frame. The client's copy had state 23 on in 551 of 551 samples over 10 s, between bursts too: the muzzle
  "firework" never stopped and the client saw no new volley to draw. A unit's volley is on for a burst's 0.1-0.2 s, which the
  snapshots see, so a mission unit's volleys are no longer held (`accessors.go`); its copy now has state 23 on 37 samples, off 514,
  and the shot records still go (18 in 10 s with or without the fix). INFERRED: that the tracers draw once the volley turns on and
  off (the client's volley code not read). Test `TestARetributionTroopersVolleyIsOffBetweenBursts`.
- Intro nameplates (item 3). DATA: `plateUnits` sent PlateForced (0D24 n67 -> n68, state 57) to every unit from its first tick, a
  special in its cut-scene too (bench: the Heavy Assault's plate up 7.6 s before his intro ended). A unit held for its intro
  (`introHeld`: 0x13FB's wait, fade and clip) is no longer plated; the plate comes once the intro is over. Test
  `TestARetributionSpecialsPlateWaitsForItsIntro`.
- Revive drone (item 4). DATA (graphs XML 0xF45, 0x125E, 0xE9F): 0xF45's entry n2 -> n22 sets #9941e to the entity definition
  0x1AA5; 0x125E's switch on #9941e (state 21) waits 0.1 s, makes that entity (CreateEntity, n31 and the server-only n64) and plays
  0xE9F on it (an attach to bone 0x1369, effects 0x1D31/0x1D32, until 0x7C1). The server runs only round 22's slice of 0xF45, so
  #9941e was never set and no drone was made. The server now sets it with 0x125E (`startDowned`); on the bench a down and a
  teammate's revive make the 0x1AA5 entity and both clients are sent it. INFERRED: that 0x1AA5 is the respawn drone retail shows.
  Test `TestARetributionReviveMakesTheDrone`.
- Kill feed (item 1): not changed. DATA (retail frames 02:26, 02:47, 02:53, 04:16): retail shows unit kills only as the centre
  "ELIMINATED TROOPER" stack (25005, graph 1FC0); its top-right feed shows no line for a unit. Our round-37 recording (04:15-04:46)
  shows the same centre text, and `TestARetributionUnitsKillNoticeNamesTheUnit` passes. A top-right line would need 0xC18's
  client-only n22 (STUConfigVarGetEntityName: the body's controller) to be true, which a unit (no possession) is not. Not reproduced from the
  log (66 "the first player killed Trooper" in 1880, no warning).
- Windows (item 5): not fixed. DATA (1880's log): the zip-line windows (0x23D7 arrival props 1242, 2132, 1234) are kicked down by
  0xF65's PhysicsExplosion (state 13) in the same second their units "come", before the unit's 1.47 s slide (0x569) reaches them;
  every arrival prop is created for every client in its spawn frame (`objectUpdates`) and its break goes to every client that has
  it (`tellBroken`). Which windows are missing on which client was not identified; the 0x1F2F/0x1F30 panes are client-made slots
  of the shared field. Open: a client-side look at which placeables are missing.
- End screen rows (item 6): not fixed. DATA (graphs XML): the end board 0x14CC's presenter STUStatescriptStateUXEndOfMatchLeaderboard has m_populateHeroStats = 0 and no
  m_useSavedEndOfMatchStats, where the in-game boards (0x1272, 0xE95, 0x1950) have m_populateHeroStats = 1 and m_useSavedEndOfMatchStats = #2932; all four carry
  m_tuxViewModel -> STUTuxViewModelInstance m_schema = 0x032.116 (STUTuxViewModelSchema). INFERRED: 0 makes it read a final list rather than the live
  entities, and 0x032.116 names what each row binds; neither the 0x116 asset nor the presenter's code was read.
- Hero select stance (item 7): not changed. DATA (0x1465): the pick's pose is wholly client-side: n2 (state 2, client-only) takes
  0xA12 with parameter 0x5D into #13964, n1 (client-only) sets #1344 = (#13964 == #940), and the client-only switches on #1344 pick
  the clips (0x3670, 0x3671, 0x3674, 0x3675, 0x3780 in the remote vars); 0xA12 is held by 0xF44's client-only n17, which the
  controller frame already turns on (round 14). What keeps the client from it is not found.
- Loading screen (item 8): not changed. DATA: 0x147C is 0x147's tips for mode 0x25 (STUStatescriptStatePopulateTips, texts 0x8151-0x8153); 0x147
  presents 0x65E, 0x501, 0x6B2, 0x0C0, 0x50A, 0x5A3 and never 0x63F "Lobby_Loading_Retribution" (round 8's finding stands).
- Skip-cinematic UI (item 9): not built (round 8's reading stands: 0x1194 under 0xF44 state 6 with its voters list #7566, an
  entity array the controller frame cannot write yet).

## Round 44

Base: round 43's tree `adefebbaf98a8cbcbcc82db37e139b71d0a8f9dd`. Bench-proven unless marked; tests in
`match/retribution_round44_test.go`, each failing without its fix. Nothing checked live this round.

- Vehicle seats (item 1, the user's focus). DATA (the models, read with local asset inspection...`, which now writes a 00C
  model as its hard points' frames: `props.ModelHardPoints`, the hard point instances STUModelHardPoint of the model's MSTU, keyed by
  the 03C index in m_nameId, their parent bones applied): the gunship 0x1FDA's model 0x0D00000000005EC6 and the boat 0x22D7's
  0x0D00000000005F07 both have hard points 0x29, 0x2A, 0x32, 0x33, the four 0x11E0 makes its ropes at (#14047, n33-n37; the graph names
  0x29, 0x32, 0x2A, 0x33 in that order) and the boat's 0x1547 hands each of its passengers to 0x1217, whose STUStatescriptStateAttach attaches him
  there. Gunship: (-0.35, -1.31, 0.45), (0.50, -1.34, 0.46), (-0.44, -1.35, -0.87), (0.59, -1.33, -0.76) (x left, y up, z
  ahead), 4 cm over the cabin floor (the model's floor mesh at -1.37 under all four, its roof at 0.84). Boat: (1.60, 1.62, 1.49),
  (-0.79, 2.19, 2.15), (0.43, 2.22, -0.22), (-0.20, 2.19, -2.32); its hull's top is 1.86 under each. No spot has more than four
  passengers. The seats were the place a passenger ropes down from (the gunship's: on the bench 2.1 m aside and 1.15 m over the
  cabin floor, outside the cabin, whose hard points are within 0.6 m of the keel) and 1 m over a boat's water line (under its 1.86 m deck). A passenger now rides at its vehicle's n-th hard point
  (`archives.Seats`, `seatOf`; INFERRED: that a passenger's feet are at the hard point, and the order of the four). Test
  `TestARetributionVehiclePassengersRideAtTheirModelsHardPoints` (gunship 1670 and boat 890, the passengers' records against the
  vehicle's as the client gets them). Not done: a seat's facing (the gunship's hard points face out of its doors, +-90 degrees;
  the passengers still face ahead).
- The false loss (item 2). DATA (live_r41, match 3D2F): "Enforcer killed Test" at 04:55:01, no revive after it, and the loss at
  04:55:46, 45 s later: 0xF45's #8837 = 45, the down countdown of 0x125E (n18, #8836e), whose end (n16) sends 0x709 to the mode;
  0x100B n24 takes it into n25 (STUStatescriptStateBridge) and sends 0x71B with reason 0x450 = 2. the first player was alive; the second player was down, not alive.
  Round 42's reading was wrong: 0x100B's FindEntities n18 tries its transition (n19, count of #8892e = 0, reason 1) only when
  its list changes, and with the first player alive it held him. The bench's log of a down run out (`TestARetributionDownThatRunsOutLoses
  TheMission`, round 5) has the same lines as the live one at 04:55:46 (n206, the match over, n53, n321, n109). So the loss is the
  mission's own rule, not a fault; nothing in the server emptied the list. Changed: the log now names the down that ran out when a
  mission ends (`logBledOut`), so such a loss is told from the all-down one. Test `TestARetributionLossByADownThatRanOutIsLogged`.
- The end screen's columns (item 3): not done. DATA: the user's account has no rows (no portraits), so the leaderboard's
  `Items` list is empty, not only its numbers; round 32's fields 0-4 of component 64 (each player's three board stats, to every
  client at the end) give no row. In client reference the presenter STUStatescriptStateUXEndOfMatchLeaderboard and view model STUStatescriptUXView appear only in
  their STU type registration (size 0x158) and the STU type switches (...); the presenter's own
  code, where its rows come from, was not reached.
- The clear-line misses (item 4): not worked.

## Round 43

Base: round 42's tree `c7393c25a5a6e3973d6d0795b236ce4c11398af6`. Bench-proven unless marked; test in
`match/retribution_round43_test.go`, failing without its fix. Nothing checked live this round.

- Doors (A). DATA (data/retribution_encounter_174.json): an entry's spawner records hold only their place, facing, difficulty
  window (min/max), groups and stay/hold; no weight, count, cooldown or order is in the entry or the spawner, so the choice
  between an entry's spawners is not in the data read. What kept doors unused: each run of an entry began its turn at its first
  spawner (618's 0x3236 ran three times, each at the lobby double door's 82; its other leaf 1852 never came). An entry's
  spawners now go least used first, by the uses as its run began (`match/encounter.go`, encounterRun.spawned; INFERRED), so
  its runs take the doors in turn. Spawner 574 stays Expert and Legendary only (its min 3). Test
  `TestARetributionAnEntrysRunsUseEachOfItsDoors`. The kick of a door a unit comes out of was already played live (8 "arrival
  prop... is kicked down" in match 3D2F).
- Vehicle seats (B): not done. No reader of a model's hard points exists in the tree (the gunship's rope hard points are its
  0x11E0 n33-n37's #14047); one is needed before the seats can be taken from the models.
- The false loss (C): not reproduced. On the bench, two players by 2196's start, the hold phase survived, phase 4 with its
  director (the heavy assault) and DROPSHIP INCOMING, then 0x1457: 0x100B's #8892e (the living players) holds both throughout
  and no loss comes in 40 s (round 42 also with one player dead and respawning). Match D6A8 (round 38) was a true loss: both
  players were killed. Open: what emptied the list in 3D2F at 04:55:46.
- The end screen's columns (D), the clear-line misses (E): not worked. The whole-mission check failed once again this round
  with one trooper seeing a player 9 s without a hit, the other card passing.

## Round 42

Base: round 41's tree `0306cac25f47bb9094dabd2a727b259f12684d35`. The user's live run of the combined build (exe 4a010acc,
2026-11-03 04:42-04:56, match 3D2F; `live_r41`). Bench-proven unless marked; tests in `match/retribution_round42_test.go`,
each failing without its fix. Nothing checked live this round.

- The vehicles' ways (focus: "boats and ships too fast", "freak out going back and forth"), DATA (data/retribution_encounter_
  174.json, all 99 stretches of the vehicle spots): a stretch was read as At + C t + B t^2 + A t^3. That curve meets both ends
  but runs up to twice the stretch's Length (spot 45's first: 75.8 m for 34.1 m) and doubles back. Read as
  At + B t + A t^2 + C t^3, every stretch is its Length within 6% (`archives.Segment.point`). The ways are now about half as
  long, without their loops, still paced along the curve at the spot's #1002 (20-40 m/s, the path node's m_speed; DATA, its
  unit not otherwise checked). Test `TestARetributionVehicleWaysAreTheirStretchesLength`.
- Units firing through walls (the whole-mission check, round 41 item), DATA (a probe of every missed shot in the whole-mission
  run): most misses were aimed straight at targets a wall hid from the shooter, which keeps its target targetMemory after
  its last sight. A unit now fires only along a clear line to its target (`match/ai.go`; behind cover it closes in, round 36's
  missing/closeIn). Test `TestARetributionUnitDoesNotFireThroughAWall`. `TestARetributionWholeMissionPlays` passes on both
  cards in an isolated tree of this round.
- The mission's end (item 1), DATA (the log and 0x100B): phase 4 began at 04:55:30, and at 04:55:46, as "DROPSHIP INCOMING"
  (0x1467, 15 s) ended, 0x100B's n109 sent 0x71B with success false: its every-3-s check (STUStatescriptStateFindEntities into #8892e, count 0, a
  filter of the living players) found none. Both players were connected and the first player killed an Enforcer that second. On the bench
  the same filter finds every living player (one dead: the other), and phase 4 runs on to 0x1457 without a loss (two
  players, natural hand-over from phase 3). Not found what emptied the filter live; open.
- The end screen's empty columns (item 1): not worked.
- The Heavy Assault's wall impact (item 3), DATA (the log): it fired live ("unit Heavy Assault's charge meets a wall: the first player
  takes 57.8", 04:55:33). The carry's sync on the victim's screen is the smoothness agent's.
- The Heavy Assault's wave (461; live round 41, match 3D2F), DATA (the log): its entry 0x31ED (tag 0x4CB) brought an assassin
  from spot 711 and the heavy assault never came from it (he came later from 2195). The tag names spots all over the
  map; his story spot 89 lies in 461's own fight area but was dropped as past the entry's window (0x32DA, 50 m) from the
  players' centre, so the nearest spot left, 711, came. A spot in the director's fight area is no longer dropped by the window
  (`match/encounter.go`; INFERRED that the native node keeps its area's spots). Test `TestARetributionHeavyAssaultsWaveBringsHim`
  (the players 62 m from 89: he comes, with his intro). Round 37's once-a-special and round 40's once-a-vehicle were not the
  cause (the entry's fresh run).
- The whole-mission check: passed on both cards twice in this round's tree, and failed once with one 1105 trooper that fired 5
  volleys along a clear line 7.6 m from a player and hit nothing (open: the clear-line misses the probe also saw, 5 of 17).
- Door arrivals (focus A), DATA (the encounter data against the log; difficulty 1): 8 of the 26 door spawners brought units.
  Spawner 574 (1422's 0x323F and 0x3242) serves Expert and Legendary only (min 3), so never at Normal; the others the entries
  name were passed over by the one-place-a-round turn before each entry's budget ended (e.g.
  1422's 0x323F: its sniper's 300 of a 300 budget). The lobby's double door is spawners 82 and 1852 (definition 0x2314): 82
  came three times, 1852 never. Not changed (INFERRED that the native director's choice differs; no data names it).
- Vehicle seats (focus B): not worked (the models' hard points are not read).

## Round 41

Base: round 40's tree `5a314cef7ce70ab600ee18cae4a04367f2790a5d`. Bench-proven unless marked; test in
`match/retribution_round41_test.go`, failing without its fix. Nothing checked live this round.

- The Assassin's pin camera (item 3). DATA (graphs XML): the victim's pin graph 0x1177 waits in n17 (a GameMessageEntry, state
  13) for 0x8FE, which her 0x1157 n18 (STUStatescriptStateSendGameMessage) holds up to her victim #536 while she pins him; n17 then runs n46
  (STUStatescriptStateClientOnlyController, state 36: under it the local player's switch n35 and its camera n22, STUStatescriptStateCameraLookAt on #27's hard point 0x12,
  her own entity) and the pin clips n2/n3 (states 2, 3). A unit body's world had no held messenger, so n18 sent 0x8FE once as
  it began, before 0x1177 ran: n17 never took it, and states 36, 2 and 3 were never on, on the server or the victim's client.
  A mission unit's body now holds its messages up through the match (`driver.BodyWorld.Held`, set for units in
  `match/bodyscript.go`): on the bench states 36 and 2/3 are on on both. Test
  `TestARetributionPinnedPlayerTakesTheAssassinsHold`. INFERRED (not live) that n22 is the close camera retail shows.
- The Heavy Assault's carry on the victim's own client (item 4), DATA (bench, the victim's client copy): 0x1407 reaches it with
  its attach n1 (STUStatescriptStateAttach, state 0) on and its owner the Heavy Assault, the same states as the server's. What moves the
  local player along the attach is the client's own mover and the server's movement corrections, the movement path the
  smoothness agent owns; not changed here.
- The vehicle frozen 53.5 m out (item 5), DATA (bench): the bench's player was killed (not healed), the mission was lost, and
  stepWaves stops with the match: a leaving vehicle stops where it is once the match is over. Not a fault of the way out.
- Not worked this round: the door arrivals (item 1), the vehicle seats from the models' hard points (item 2).
- Every mission test of the match package (123, the whole-mission and arrival sweeps aside) passes with the held messages.

## Round 40

Base: round 39's tree `356da7aedeb4e865bf837b56b148a020f015bf1a`. The user's live run of round 38 (2026-11-03 01:39-01:50, match
D6A8; `live_r38`). Bench-proven unless marked; tests in `match/retribution_round40_test.go`, each failing without its fix.
Nothing checked live this round.

- The live run's end (items 3, 4), DATA (the log): the mission was lost, not won. Phase 3 began at 01:49:08; an Enforcer killed
  the second player at 01:49:44 and a Trooper the first player at 01:49:50, and 0x100B ended it ("team 2 wins"). So phase 4, the dropship, never began
  (round 39's extraction is still not live-checked), and the units fought on through the end screen. Changed: a mission's
  units hold no target and drop their aim line once the match is over (`match/ai.go` thinkAI; INFERRED that retail stops
  them). Test `TestARetributionUnitsStandDownWhenTheMissionIsOver`. The run's ticks were slow then (15.8 ms, 138 over a tick):
  a test run of mine overlapped it.
- Vehicle speed (item 2), DATA (data/retribution_encounter_174.json, the 0x122 waypoints): a stretch's Length is up to half
  its curve (spot 45's first: 34 m of a 76 m curve) and its t runs 0.1 to 4.5 times its mean pace, so a gunship paced by
  Length and t raced (up to 4.5 times its #1002) and jerked. The ways are now paced along the curve (`archives.WayAt`,
  `WayLength`: arcSteps chords a stretch). Test `TestARetributionVehiclesKeepTheirSpeedAlongTheirWays`. The speeds are the
  data's (#1002: 20-40 m/s). Not done: the seats (riders under the boat, on top of the gunship): their places are the models'
  hard points (0x11E0 n33-n37's #14047), not read this round.
- Vehicle count (item 8), DATA (the log): 461's entry 0x31ED sent spot 1670's gunship at 01:47-01:48 one after another, each
  as the last left (round 37's wait only kept two from flying at once). Each vehicle spot now comes once an entry, its units'
  score counted as served (`match/encounter.go`; INFERRED, as round 37's specials). Test
  `TestARetributionAnEntrySendsEachVehicleOnce`. Seen on the bench: a vehicle leaving stays at its way out's 53.5 m while the
  bench runs no director (not followed).
- The Assassin's jitter (item 6, from the smoothness agent's measurements): `unwedge` put a unit 4-7 m away without a break,
  most often while she was still in the air after a blink or leap. A unit moving up or down faster than airborneSpeed is not
  wedged (INFERRED), and a put-down raises mover.Break so the clients cut to the new place. Test
  `TestARetributionAnAirborneUnitIsNotPutDown`. Not changed: her records' velocity against a wall (the shared mover's).
- Not worked this round: the door arrivals (item 1), the pin's victim camera (item 5), the charge's carried body on the
  victim's own client (item 7). Item 9 (the stars) is round 39's #8650e fix.
- Round 39's aim-line test allows a third line for a sample now and then (a burst's end restarts the line in the rifle
  graph's own tick).

## Round 39

Base: the shared index's tree `be693a81933ce1c2ad7311970e3769d77cc0611b` (round 38). From the coordinator's comparison of the
user's round-37 recording with the retail video (gameplay reference). Bench-proven unless marked; tests in
`match/retribution_round39_test.go`, each failing without its fix. Nothing checked live this round.

- The star bar (item 1). DATA: 0x1462 n71 sets #8650e (the thresholds, STUConfigVarGetCurrentGameModeScoreArray of #6751e) and its client-only n45 lights a
  star when the chased score #8651 (n55/ChaseVar, client-only, toward #2499e at 500/s) reaches #8650[#39]; n47 caps the stars by
  #6751e (0x195E -> 2, 0x195F -> 3, else 4: Normal three and two locks). #8651e is the client's own (nil on the server by design).
  The mode entity's frames dropped every list (`modeEntity.Adjust`), so the client had no thresholds: no fill and no locks. The
  entity's own lists of at most ten numbers are now sent (`match/mode.go`). Test `TestARetributionStarThresholdsReachTheClient`.
- DROPSHIP INCOMING (item 2a). DATA: 0x1458's client-only switch n19 shows #13931 ("Dropship Incoming") while #13939e equals
  the graph 0x1467 (STUConfigVarStatescriptGraph), else #13932 ("Get in the Dropship"); no graph writes #13939e. An objective part
  (STUStatescriptStateAITask) now writes its graph to #13939e as it begins (`script/nodes/objective.go`; INFERRED that the part's native code
  did). Bench: 0x1467 (15 s timer, #11057e its bar) then 0x1457, the landing 0xA1A (16.67 s) at the phase start, all aboard ->
  0xA18 and the win. Test `TestARetributionDropshipIncomingShowsFirst`. Not built: the boarding camera inside the ship; the
  waypoint marker was not traced (the zone #11103 is the marker placeable 1712; whether the client has it as an entity is open).
  The ending (0x100B n202 -> n212 -> n222 -> n169/n139: the movie 0x14A with the skip panel), the end rows and the return are
  rounds 24-31's and were never reached live because the ship never came; expected to follow now (not live-checked).
- OBJECTIVE COMPLETE (item 3). DATA: 0x1428 n3 (completion) -> n8 sets #6723; the client's n12 switch on it plays n20 (0xFCE with
  0x7F7A "Objective Complete") and the effect 0x2349. The part's graph was destroyed in the same tick, so no frame carried #6723.
  The step now ends 0.5 s after its part completes (`completionHold`; INFERRED, the length). Test
  `TestARetributionObjectiveCompleteReachesTheClient` (0x1458's #6723 also reached the client on the bench).
- Title cards (item 4): INFERRED from the retail frames (s07 03:57): the dimmed screen with the logo top-centre and the HUD under it
  is the client's own overlay (the Tab/Esc screen a player opened), not a mission event; no graph or text names it. Not changed;
  live check: does Tab show it in ours.
- Team cards (item 5): unchanged (rounds 22-27: the card class 0x6D04FAC1 (STUStatescriptStateUXOverrideHeroInfo) is client code; no server field found).
- Aim lines (item 6, INFERRED): the rifle graph restarts its line after every burst (0x102E n54 -> n15), and round 29 held it on for
  every unit with a target. Now only the two units nearest the players they aim at draw it (`aimLines`, `aimsFirst`), applied each
  tick. Test `TestARetributionOnlyAFewUnitsDrawTheirAimLine` (six troopers: at most two lines).
- Trooper on furniture (item 7): not changed. A walking unit steps onto any surface up to `bots.StepUp` (0.6 m), which a sofa seat
  is under; no nav data of the install excludes furniture for the units, and lowering the shared step changes the hero bots.
- 0x1429, the zip-line slide and the desyncs (item 8): not worked this round.

## Round 38

Base: the shared index's tree `ca7b119641c56130d9d601d501c5dca73bd8e3a0` (round 37, heroes37, the hero bots, the complete
1,587-graph file). The user's live run of round 37 (2026-11-02 23:03-23:20, match 09E7). Bench-proven unless marked; tests in
`match/retribution_round38_test.go` and `observers/activity_test.go`. Nothing checked live this round.

- The live profile (`openwatch-slow-20261102-230603.prof`, 30 s from 23:06:03, the first round with the trigger): 44% of the
  process in the collector (`gcDrain`), and of the match's own time 90% in `observers.Update` (the statescript frames of every
  body for every viewer); `observers.activity` made a text of every body's instances and states for every viewer each tick
  (`fmt.Sprint`). It is now a hash of the same parts. Test `TestActivityAllocatesLittleAndSeesAChange` (219 allocations for a
  body of 20 instances and 60 states before, a handful after). The observers' golden byte tests pass unchanged.
- Item 6, the Assassin's blink (the user's focus). DATA (0x13C3): her blink chain begins with the graph (n35 -> n36 0.25 s ->
  n38: #13401e = 1 and the step #13605e) and at each 0x9DA; a step finds a point within 40 m of her target (n53), blinks her
  there (n31) with her effects and clips (n12, n26, n28, n30, n33, n34, n66, n69, n73, n90, n105) and halves #13605e; a search
  with no point ends it with 0x9C6 to herself (n44 -> n49 -> n84), whose entry (n1 -> n67 -> n17 -> n45, the landing search n87,
  the landing clip n105, 0.5 s n155) sets #13401e = 0 (n16) and gives her AI 0x1158 back its behaviour.
  - The search found no point on the server: its second filter names no tags, and the query refused every marker to such a
    filter (round 36). Now a marker found by the first filter's tags passes a tagless second filter (`query.SearchWith`).
    Round 36's try of the same blinked her without end: the step's own end (n15: #13605e > 0.1) leads to no 0x9C6 in the data
    the server runs (n85's false side is the native STUStatescriptActionMovementMod), so her chain stayed on (#13401e = 1). The server now sends
    0x9C6 once #13605e is down to 0.1 (`stepBlinkEnd`, INFERRED), and the graph's own end runs.
  - Bench: she blinks 4-6 times in about 8 s from her coming (3.5, 1.75, 0.875... s apart), the blink effect (n12, state 2)
    and the blink clip (n73, state 28) reach both clients, the chain ends and she pounces. Test
    `TestARetributionAssassinBlinksAroundAndReturns` (fails without either change). The older assassin tests now start once
    her blink-in is over (`unitAt`).
  - The pin and its release reach both clients (her pounce states 0x1157 16 and 26, the victim's 0x1177 5, her pin's end clip
    0x1157 n31 state 23): `TestARetributionPinAndReleaseReachBothClients` (a guard: it passes on round 37's code with
    round 36's let-go).
  - 0x13CE is not her blink's parent: DATA, it takes 0x862 and makes entities of #6751e at #11230 (as 0x113F does); no asset
    of the install names it (the scan below). Not wired.
- The extraction dropship (live round 37: "the ship we're supposed to get on to end the mission doesn't appear"). DATA: it is
  the map object 1802 (definition 0x229B, graph 0x146E), made for the clients from the start; 0x105C's 0xA1A (23:16:02 in the
  log) began its landing clip (n10, alias 0x58A, remote-synced). The landing clip is 16.67 s, its root from 114.7 m off and 30.3
  m up to the object's own place, 160.25 1.14 35.88 (local asset inspection); the lift-off (0x597) 8 s. The
  server's clip table has no row for that set, so n10 never ended on the server and the landed states (n2 #13043 = 0x32F7, n17)
  never began. Now the landing ends at its length (`stepDropship`, `archives.DropshipLanding`). Test
  `TestARetributionDropshipLandsAndLeavesForTheClients` (the create, the landing clip and the lift-off on the client's copy,
  the landed state on the server). Not found: why the clients did not see it. The ship lands 70 m from the boarding marker
  1712 at the terrace, which 0x1457 counts the players in (round 30); whether retail's ship lands at 1712 (another placement)
  or the clients drew it at 1802 out of the players' sight is open.
- Item 5, the units' health. DATA (definition_graphs, the unit bodies' 0x0E62 overrides; 0x0E62 n1 is a HealthPool of #199,
  n40 one of #221 of type 2): Trooper 200, Sniper 300, Heavy Assault 4000, Assassin 400 health and 100 shields, Enforcer 250 and
  100. The server took a unit's pools from 0033, which no unit body runs, so every unit started from a flat 200. Now
  `pools.Of` reads 0x0E62 where there is no 0033. Bench, the starting pools (health, armour, shields):

  | unit | data (0x0E62) | Normal before | Normal after | Legendary before | Legendary after |
  |---|---|---|---|---|---|
  | Trooper | 200 | 200 | 200 | 200 | 200 |
  | Sniper | 300 | 200 | 300 | 300 / 400 sh. | 400 / 400 sh. |
  | Heavy Assault | 4000 | 2200 | 6000 | 7200 | 11000 |
  | Assassin | 400 / 100 sh. | 200 | 400 / 100 sh. | 600 / 300 sh. | 800 / 400 sh. |
  | Enforcer | 250 / 100 sh. | 200 | 250 / 100 sh. | 450 / 200 sh. | 500 / 300 sh. |

  The difference above the base (the Heavy Assault's +2000 at Normal, +7000 at Legendary; the Legendary shields) is added by
  other graphs' pool states, as before; the ruleset's Health setting is 1 for every unit. Not checked against the video.
  Test `TestARetributionUnitsHaveTheirBodysPools`; round 24's `TestARetributionUnitsHealthIsTheirDifficultys` now expects the
  difficulty pools over the body's (6,000 and 11,000 for the Heavy Assault, 300 and 400 for the Sniper).
- Item 1, attacked during the cut-scenes. DATA: a special's cut-scene 0x13FB holds 0x6A2 to the players (n37, state 29) while
  its clip plays; each player's 0xF45 takes it (n134 -> n129): #33e (no weapon), #7605e, and STUStatescriptStateAIUntargetable on the body (n133),
  the state that makes its entity no target of others. The server takes only that state's form with a team, and the message's
  target STUStatescriptGameMessageTargetBroadcast is not computed. Now no mission unit has a target while a 0x13FB holds 0x6A2 (`cutScenePlaying`,
  INFERRED application). Test `TestARetributionNoUnitTargetsThePlayersInACutScene`.
- Item 3, continue markers by several players. DATA, the log: each phase was done once; the
  server's phase end is once a phase (`w.survived`). Not reproduced; not changed.
- Item 4, the zip-line slide. DATA: the clip 0x569 is 1.47 s and the server ends the unit's arrival there; a bench check of
  the slide's state (0xE62 n63) ended within 1.5 s with or without round 33's grace. Not reproduced; not changed.
- Item 2, desyncs. The server logs no corrections; nothing in the log points to an object. Not found.
- The graph list. DATA: a scan of every asset of the install for the GUIDs of the listed graphs found only two
  outside the graphs: 0x1429 in the Rialto night map's entity chunk (0x0DD0000B0000079F), and 0x11A0 in one 0C0-type asset.
  No entity definition names any of them (definition_graphs) but 0xF95 (0x3F29). By the graphs' own references:
  - 0x1951 is played by 0x194D alone, which nothing plays: a score graph like 0x1462 (the same variables: #10011, #10010e,
    #2499e, #176, #8650e, #8651), INFERRED of another mission; Retribution's own score graph 0x1462 runs. Not wired. The stars
    and bonuses depended on round 37's fix (the mode entity's copy reset on the clients).
  - 0x147C is played by the loading screen 0x147 (client-side). Not wired.
  - 0x19C7 is played by Uprising's self-destruct 0xB2F and by 0xFF9, 0x100E, 0x1279, 0x196D, 0x196E, 0x19A6, which nothing
    plays; 0x1971, 0x198D, 0x1C60, 0x1BAB, 0x127A, 0x197B, 0x1C25, 0x1CA4 hang from those. INFERRED of other modes; not wired.
  - 0x1429 is a placed graph of Rialto night (DATA): after a wait it says a stimulus among the mission's speakers (#14247e) and
    sends #14221 to the mode. Not wired: map_objects_174.json was made with the old graph set, which lacks it; making it again
    from the install (`cmd/extract-objects`) and running 0x1429 is the next step.
  - The catalog's 0x13A8, 0x13B4 and 0x13FB already run (the boat, the rope fall, the specials' cut-scenes).

## Round 37

Base: the shared index's tree `c4c4123e9b14a1824b54f268b2d0bc599d8f1643` (round 36 and the heroes agent's staged files).
The user's live run of round 36 (2026-11-02 20:23-20:46, match 7789 the full one). Bench-proven unless marked; tests in
`match/retribution_round37_test.go` and `server/slowprofile_test.go`. Nothing checked live this round.

- Item 1, waves that repeat (DATA, the log): 461's entry 0x31ED (one tag) took its two places in turn, gunship spot 1670 and the
  heavy assault's spot, and refilled whenever its units died: gunship 1670 set out at 20:37:39, 20:38:01, 20:38:12, 20:38:23,
  20:38:34 and 20:38:45, the one of 20:38:12 while the last was still on its way out. Now a vehicle spot whose vehicle is
  still out is passed over (`vehicleOut`). Test `TestARetributionGunshipSpotWaitsForItsVehicle` (8 out at once before, 1 after).
  "Waves that don't appear": no director of match 7789 failed to start; 1105 and 472 started 40 s and 60 s after the last one
  ended (the players' walk); not found otherwise.
- Item 3, the heavy assault that respawned (DATA, the log: 461 brought it at 20:39:13, again at 20:39:42 and 20:40:07, each time
  it was killed, from the entry's other spot 94.2 -1.1 -20.2). DATA, the code: `arrivals` asks a tag's special spots again once
  each brought its special (round 31, for the Legendary assassin). Now an entry brings each special once (`entryRun.specials`;
  a round left with only such places counts their score as served, so the entry's budget still ends it; INFERRED: the native
  director). Test `TestARetributionEntryBringsItsSpecialOnce` (6 of 6 rounds before, 1 after).
- Item 5, gunships going back and forth with loud noise: INFERRED the same overlap (two gunships of one spot on one path, one in,
  one out, each with its engine). Fixed by item 1's rule; the way itself was not found at fault.
- Item 4, the heavy assault's charge into walls. DATA (0x1408): while it carries, its own casts look 1 m ahead at the feet and 2 m
  at the chest (n168/n171, #2824/#13757); its end drops the pinned #536 just ahead, at the hit point of two casts 1 m and 2 m up
  (n104 -> n106/n107 -> n103/n110/n111), never past a wall; its front contact (n100, a 0.5 m track at the chest) deals #9908
  (57.75 at Normal, n102); its end without a hit (n90 -> n86 -> n88) is a knockback of amount 0. The server's carry (round 32)
  held the body 1.2 m ahead at the carrier's own height and tested only the carrier's 0.26 m step: the body went through walls
  and into stairs (the bench: behind geometry from the carrier, feet 0.9 m under a floor). Now the way must be clear past the
  carried body, the body is put on the ground under its place and never past a wall or a riser higher than a step, and a wall
  ends the charge with the body taking #9908 (`chargeIntoWall`, INFERRED: that the wall's impact is n102's amount). Test
  `TestARetributionHeavyAssaultChargeStopsAtAWall` (fails before in 2 of 2: the carried player behind geometry).
  Live 20:45:02: "kill volume 966: the second player dies at (184.7, -3.1, -57.1)", which ended match 7789: INFERRED this clipping.
- Item 2, no objective bonuses and stars that do not fill. DATA (the bench, the client's copy of the game mode entity decoded
  from the chunks sent): when the play began (`endSetup`), every client was sent a full frame of the mode's UI graph alone
  (0xF4A) for the game mode entity, whose statescript the mode graph's own stream was sending; the client's copy was reset to
  that one instance and 40 of the following chunks were unreadable ("instance 2 is named without a descriptor"), so the score
  graph 0x1462, which lights the stars and shows the bonus banners, never ran on the client. `sendCountdown` and combat's
  `Spawned` already left that frame out when the mode graph streams; now `endSetup` does too. After: every chunk reads, and the
  copy holds 0x100B, 0x105C, 0x1462 and the rest, with #176, #8641 and the other score values. Test
  `TestARetributionClientKeepsTheModeEntitysScoreGraph`. INFERRED: that the client drops such chunks as the decoder does.
- Item 7, the "continue markers" (DATA, the log: 410 was done at 20:41:40, the rendezvous phase only at 20:43:30). The phase "Head
  to the Extraction Point" ended only within 2 m of the marker (round 33, for director 410). Now it also ends in the zone
  (`archives.RendezvousZone`, 10 m: the zone 0x14D4's area begins 11.3 m west of the marker, DATA; the radius INFERRED) once
  every director of the phase has started. Test `TestARetributionRendezvousZoneEndsThePhase`.
- Item 6, the lag at the end (DATA, the log): 20:43:45-20:45:05 the mean went 7.7-13.8 ms, 20:44:55 81 of 597 ticks slow (62 ms
  the slowest), while 2195's entries and gunship 45 brought units onto the terrace; no profile was written (under round 36's
  25% trigger). Cause not found. The trigger is now more than 5% slow ticks in a window or a tick over 100 ms.

Tests: one full run (`go test./... -count=1 -timeout 120m -p 1`, OPENWATCH_GAME set, game closed) on the base plus this round's
files; see the report.

## Round 36

Base tree `625901e34801c81fe79ce18f4b8ee2e8330f93de` (round 35). Bench-proven unless marked; tests in
`match/retribution_round36_test.go`, the updated vehicle tests in `match/retribution_round35_test.go`, the whole-mission check
and `server/slowprofile_test.go` (code in `match/retribution36.go`, `match/solidindex.go`, `match/botways.go`, `match/ai.go`,
`match/retribution27.go`, `match/retribution31.go`, `match/retribution35.go`, `match/encounter.go`, `match/killvolumes.go`,
`match/layer.go`, `match/objects.go`, `archives/retribution.go`, `bots/path.go`, `server/slowprofile.go`). Nothing checked
live this round.

- Item 1, latency (live round 35: 11.7 ms a tick at 15:21:36, 23-27 ms from 15:21:56 to 15:22:56 with 260-293 of about 400
  ticks over budget, slowest 233 ms; the breach). The whole mission profiled on the bench (pprof, the map's collision). DATA,
  the profile: 55% of the process's CPU was `collision.World.RayHit`, 97% of that `floor.Wall` of the way search's one worker
  (`bots.FindPathWide`, 36% of all) and of the units' field (`unitFields.flood`, 19%); a third of each ray went to the overlay
  of the standing objects (`standingLayer.Ray`), which tested the box of every standing object of the map for every ray. The
  match's own view did the same for every mover probe, sight line and shot (`objectLayer.Ray`, `obstaclesNear`). Changes:
  - The standing objects are indexed by 8 m cells of the ground (`standingLayer`, `solidIndex`); a ray or a body's reach tests
    only the cells it meets (a ray over 64 cells, the moving objects and boxes over 64 cells: every time). Test
    `TestStandingLayerIndexAnswersAsTheScan` (20,000 rays of three kinds over the breach's objects: the same answers).
  - A mission unit that sees its target and closes on it walks down the players' field when it stands on it (`closeIn`);
    before, every closing enforcer and assassin asked the one worker for a new leg each time its target moved 4 m.
  - A mission's legs search the narrow corridor and the first wide one only (`bots.FindPathNear`: 0.25 M points, not 1.45 M),
    and a unit does not ask again for a leg like one that found no way (`steer`'s `noWay`). Test
    `TestARetributionUnitAsksAHopelessLegOnce` (asked 3 times in 20 s before, once after).
  - Gunship passengers are made one a tick (INFERRED: a breach tick of 68-81 ms in the check after they were made at once).
  Measured (Normal, beside a second copy): the process's CPU a tick at the breach 5.4 -> 4.2 ms, at 2195 7.3 -> 4.4 ms; the
  way search's share 36% -> 23%. INFERRED that this was the live cause: the bench's mean tick stays 2-5 ms with or without
  the change, so the live 20+ ms was not reproduced (live also has two clients on the same machine, real shooting and the
  frames to the clients). For the next live run: with `OPENWATCH_CPUPROFILE` naming a folder the server writes a 30 s CPU
  profile of the process the first time a quarter of a 10 s window's ticks are slow (`server/slowprofile.go`, test
  `TestSlowTicksStartAProfileWhenAsked`). The whole-mission check now also fails a section whose process CPU is over 14 ms
  a tick (every goroutine counted: GetProcessTimes), or whose ticks' 99th percentile is over 25 ms; a tick's cost (its mean,
  99th percentile and worst) is now the CPU time of the thread that ran it (QueryThreadCycleTime; the wall time off Windows),
  which neither another process's load nor the match's background goroutines change.
- Item 2, gunship riders (live: "the bots spawn in once the ship 'lands' when they're supposed to be riding inside the ship").
  A gunship's or boat's passengers are made when it sets out and ride it at their seats (`retribution36.go`): a seat is the
  place the passenger ropes down or steps off from, in the vehicle's frame at its stop; a boat's spot is its run's start, so
  its riders stand on its deck, 1 m over its way, 0.9 m apart along the keel (INFERRED). Held (no thought, no fire), kept at
  the seat every tick and out of the kill volumes while aboard, they come off at the stop after their delays as before. DATA:
  the gunship's path node 0x11E0 n15 (native) leads its plug m_onFinishedApproach to n7 (#13043e = 0x32F7, the identifier n5 and n16
  take as "at the stop"); the server now follows it when the vehicle stops, so the gunship's graph leaves its flight state
  n17 (anim n50) for its hover n18 (anims n53, n59, effect n9). INFERRED: the plug's meaning, from where it leads. Tests
  `TestARetributionsGunshipFliesInHoldsAndLeaves` (passengers aboard before the stop, within 5 m of it, the first carried over
  50 m; the hover state on) and `TestARetributionsBoatRunsToTheQuayAndLeaves` (the same for boat 890); round 35's assertion
  that no passenger existed before the stop is replaced.
- Item 3, boats. DATA, the live log: boats did come (spot 1110 at 15:27:37 from -18.3 0.7 64.1, 179 m at 25 m/s; spot 1111
  at 15:30:13 and 15:30:56); each held its stop 1 s (its passengers stepped off at once) and left. Their passengers now ride
  them (item 2). Whether the boat's model shows on the clients: not checked.
- Item 4, the Assassin's blink. DATA (0x1158, 0x1157, 0x13C3, the XML dump):
  - Her AI 0x1158 n21 sets #13565 = her health - 0.4 x her most health (opcodes 14 0, 14 1, 6 0, 25, 24 over STUConfigVarGetEntityCombinedHealth and
    STUConfigVarGetEntityCombinedMaxHealth), and n12's subgraph n20 lets go of button 36 once her health is down to it (n85 #14004, n97 #59 = 3); her
    behaviour n1 runs only while #13401 is 0. The server held button 36 whenever her target was near: the pin (0x1157 n23)
    never ended, so 0x9DA was never sent. Now `holdsPounce` (archives.PinLetGo, BlinkVar). Unhurt she holds the pin (n23's own
    end is its victim's death: n41 `#536.#478 ||...`, #478 the dead flag, then n42's 1.5 s). Test
    `TestARetributionAssassinLetsGoAndBlinksWhenHurt` (pinned 3 s unhurt; hurt to half, the pin ends and her blink takes
    0x9DA: 0x13C3 n24 on).
  - The next link, found, not wired: 0x13C3 n21 sets #13401e = 3 (n97), but 0x1157's pin-end clip n31 (4.26 s; a top-level
    state, so it outlives the pounce) stacks #13401e = 0 over it (n49); after it n95 begins the blink's destination search n68
    (TrackTargets, radius 40 round her target: the first filter by tags, the second, m_lineOfSightFilter, naming class 0x069...A1),
    which finds nothing on the server: the query refuses every marker to a filter that names no tags (`query.Passes`), so
    n2 -> n48 -> n75 sets #13401e = 0 and she does not move. Tried: letting markers pass the tagless second filter. She
    blinked (15 m to a point and back) but kept #13401e = 1 for good, blinked without end and never pounced again (the
    search's fields m_useLineOfSightOverrideEndPos, m_lineOfSightOverrideEndPos and STUStatescriptTrackTargetsSortRuleDistanceFromPosition's m_maxDistance = 40, which must bound it, are not read). Reverted.
    `holdsPounce` lets a blink state left on hold her at most 6 s (at 1606, Legendary, #13401e stayed 1: n95's #1938, her
    controller's target, stayed unset; INFERRED guard).
  - Her leap (round 27) starts its watch again when she is put farther off (`leapAway`), so it does not undo a blink.
  - "Assassin pins down but no animation happens": INFERRED the same never-ending pounce (the pin-end clip n31 and the blink's
    clips play only once the pounce ends); not checked live.
- Item 5, the whole-mission flakes. DATA, the bench: the units "that saw a player 18-22 s and never hurt one" were enforcers
  with "volleys begun 0": with the check's two players 1 m apart the nearest changed with every strafe step, each change
  began the unit's reaction time again and released its fire, and the enforcer's shotgun 0x13EB, which charges a second
  before its volley, never fired. A mission unit now keeps its target unless another is 3 m nearer (`targetKeep`) and
  through a 1 s loss of sight (`targetMemory`). Test `TestARetributionEnforcerKeepsItsTargetBetweenTwoPlayers` (8 target
  changes and no shot before; none after, and it hurts). A unit with a target that has hurt nobody for 6 s closes in down the
  field (`missing`; item "quay units that fire and miss", INFERRED); `TestARetributionEnforcerUnderALedgeHurtsThePlayer`
  guards the breach enforcer under the landing (it passes without the change too). The 834 trooper 3.7 m over the ground
  and the mission that did not end: not seen in this round's runs; not found why.
- Not worked: team cards, the sniper's grapple, the wall-climb arrival, loading screen, office windows, title cards. The
  boat's graph 0x1547 has no path node the server follows; its anim states were not checked.

The whole-mission check (`TestARetributionWholeMissionPlays`, a verbose run of base plus this round alone, after the last
change; Normal, then Legendary). Units (snipers apart) that hurt nobody: 4 and 1. A tick's cost (mean, 99th percentile, worst)
is now the CPU time of the thread that ran it; "cpu" is the whole process's CPU a tick, every goroutine counted:

| difficulty | section | units | arrived | hurt a player | stuck | sniper hits | mean ms | p99 ms | worst ms | cpu ms |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Normal | 618 | 30 | 30 | 30 | 0 | 0 | 0.91 | 3.5 | 9.5 | 2.53 |
| Normal | 1422 | 2 | 2 | 2 | 0 | 1 | 0.68 | 2.0 | 6.3 | 2.51 |
| Normal | 1105 | 13 | 13 | 10 | 0 | 1 | 1.68 | 4.6 | 16.8 | 4.60 |
| Normal | 472 | 6 | 6 | 6 | 0 | 0 | 2.30 | 8.6 | 9.7 | 7.39 |
| Normal | 1668 | 8 | 8 | 8 | 0 | 0 | 2.47 | 5.6 | 8.2 | 6.92 |
| Normal | 1606 | 1 | 1 | 1 | 0 | 0 | 0.67 | 1.7 | 3.7 | 2.94 |
| Normal | 461 | 9 | 9 | 8 | 0 | 0 | 1.28 | 5.3 | 8.9 | 3.28 |
| Normal | 410 | 2 | 2 | 2 | 0 | 0 | 2.77 | 5.5 | 7.7 | 5.43 |
| Normal | 834 | 10 | 10 | 10 | 0 | 0 | 3.11 | 6.7 | 8.0 | 8.96 |
| Normal | 2195 | 24 | 24 | 24 | 0 | 1 | 1.26 | 4.3 | 8.9 | 2.70 |
| Normal | extraction | 1 | 1 | 1 | 0 | 0 | 0.86 | 2.2 | 6.6 | 3.38 |
| Legendary | 618 | 28 | 28 | 26 | 0 | 0 | 1.02 | 3.8 | 8.9 | 2.83 |
| Legendary | 1422 | 5 | 5 | 5 | 0 | 1 | 0.75 | 2.5 | 4.2 | 2.38 |
| Legendary | 1105 | 14 | 14 | 13 | 0 | 0 | 1.79 | 6.1 | 16.7 | 4.40 |
| Legendary | 472 | 6 | 6 | 6 | 0 | 0 | 1.98 | 7.1 | 10.8 | 6.29 |
| Legendary | 1668 | 10 | 10 | 8 | 0 | 0 | 2.21 | 6.1 | 10.6 | 6.29 |
| Legendary | 1606 | 5 | 5 | 5 | 0 | 0 | 1.15 | 3.6 | 6.9 | 2.17 |
| Legendary | 461 | 9 | 9 | 9 | 0 | 0 | 1.23 | 5.1 | 7.8 | 3.60 |
| Legendary | 410 | 2 | 2 | 2 | 0 | 0 | 1.90 | 5.4 | 8.2 | 4.25 |
| Legendary | 834 | 10 | 10 | 10 | 0 | 0 | 2.86 | 6.7 | 11.1 | 8.24 |
| Legendary | 2195 | 27 | 27 | 27 | 0 | 1 | 1.40 | 6.0 | 12.2 | 3.06 |
| Legendary | extraction | 1 | 1 | 0 | 0 | 0 | 0.82 | 2.1 | 3.1 | 3.26 |

Tests (`go test ./... -count=1 -timeout 120m`, OPENWATCH_GAME set to the install folder, game closed), three full runs after
the last code change, on base plus this round's files alone (another agent's unstaged hero work was in the shared tree; its
offline key-replay pin failure there passes on this round's files alone). Every package passes
but `cmd/extract-objects`, `internal/casc` (8 and a panic) and in `internal/game/match` `TestAnAIPlayersWayCrossesTheMap`
(Retribution) and `TestAPlayerOfEachTeamGetsOutOfItsSpawnInEveryHostedMode`, all failing on round 35 too.
`TestARetributionWholeMissionPlays` passed in runs 1 and 3 and failed in run 2 (Normal: one of 461's troopers "wedged" at
81.3 -0.3 -32.8, 0.37 m over the floor under it, which has room there: open, not found why; new this round in kind, round 35's
enforcer, 834 and mission-end failures were not seen in any of the three). `internal/lobby/handlers`
`TestAClientThatDoesNotReadIsDroppedAtTheBoundAndTheOthersGoOn` failed once (run 1) and passed in runs 2 and 3; round 35 had
another of that package's tests fail once under load. With the earlier wall-time measure (before `threadTime`), one full run
failed the check on its tick budgets alone (a 99th percentile of 47 ms at 1105 beside other packages): the reason for the
change.

## Round 35

Base tree `2b0ad59eae4c03e2d65d4472f3f0ac76627216ca` (round 34). Bench-proven unless marked; tests in
`match/retribution_round35_test.go` and the whole-mission check (code in `match/retribution35.go`, `match/unitfield.go`,
`match/retribution31.go`, `match/encounter.go`, `match/made.go`, `archives/encounter.go`). Nothing checked live this round.

- Item 1, the arrival sweep's flake (round 34: one unit "0.8 m over the ground" in two of three full runs). Not reproduced:
  the sweep alone (round 34's tree) passed, and four copies at once beside eight busy cores passed 13 of 13 difficulties
  before they were stopped. Two causes found in the code that leave a unit off the floor or held where the field leads it,
  both fixed:
  - DATA, the code: the field keeps one level a point (the first the flood reached), so a street point beside a terrace's
    or a kerb's edge has a neighbour of the upper floor, reached the long way round and nearer the players; `ahead` walked
    down to it (no height check) and `straight` passed a line across the riser, so the unit was driven into the riser (on
    its lip, its centre over the street: `aboveGround` reads the riser's height). Now a step of the walk and each point of a
    straight line must be joined to the last as the flood joins them (`joined`, fieldStep). Test
    `TestARetributionUnitsWalkTheFieldOnOneFloor` (a platform 0.6 m high with a stair at its end: the walk from the street at
    its edge went over the riser before, goes round by the stair after).
  - `keepOffEdges` (round 31) stopped every step onto ground with a kill volume within 2 m under it (`safeGround`): the low
    quays (-1.2, the canal under them) are all such ground, so a unit on them, or at their edge, stood for good (item 2).
  INFERRED that these were the flake (a unit held on a lip or an edge is put down by `unwedge` and walked back); proven only
  by the full runs below (three runs of the whole suite after the last change).
- Item 2, units that hurt nobody. Bench, the map's collision:
  - 2195's dropped units at 191.5 -1.2 -20, 3.3-4 m from a player on the same quay, never moved: DATA, the quay is 1.2 m over
    the water, `safeGround` is false on all of it, and `keepOffEdges` held every step. Now a unit keeps off unsafe ground
    only where it is a drop (`edgeDrop`, 0.7 m under its feet) and never steps into a kill volume (`lethalAt`). Test
    `TestARetributionUnitsWalkTheLowQuay` (moved 0.0 m before; hurts the player after).
  - 461's east units at 121 -0.9 -30: DATA, on the players' field (35 m, a way of 26 points) and held at the low quay's edge
    by the same rule. Test `TestARetributionUnitsWalkOntoTheLowQuay` (0.5 m before; hurts the player after).
  - 472's group: hurt the players in this round's checks (6 of 6 at both difficulties); not changed.
  - 834's six rope units: the rotunda's floor is such low ground too (the canal within 2 m under it): with the rule above
    they hurt the players (10 of 10 at both difficulties in the first check, 9 or 10 of 10 in the full runs). Found on the way (DATA): the bench puts the players on the gallery at
    164.0 3.76 -20.0 (`walkableIn`), 5 m over the
    rotunda's floor; the field from the gallery (8,913 points) never reaches the floor and the floor's (17,390 points)
    reaches only under the gallery; `FindPathWide`'s way of 6 points climbs the wall straight up (163.5 -1.2 -20.5 to
    164.0 3.8 -20.0), no way. No AI point (0x508) is on the floor within 25 m, and no floor point within 25 m sees a player on
    the gallery (the nearest that does is 40 m east, off the floor). Tried and reverted: a firing place on the unit's own
    level that sees the players (none reachable); not needed once the units could walk the floor.
  - The quay units that fire and miss: not reached this round (1422's enforcer fired 103 ticks at 24 m in one run).
  - Snipers with no line: DATA, the three sniper spots within 60 m of the breach's have no line to a player
    at the device's place; a second grapple to a spot that sees him was tried and reverted (no such spot). Open.
  The whole-mission check now fails a run with more than 6 units (snipers apart) that hurt nobody (round 34: 24).
- Item 3, the gunships and boats. DATA: the map's 168 waypoints (definition 0x122, `STUWaypointInstanceData`) are 39 chains (129 stretches; each stretch's P lands on the next waypoint within 0.0001 m):
  each names the next (m_nextWaypoint) and the previous (m_prevWaypoint) and holds the cubic to the next, P(t) = at + c t + b t^2 + a
  t^3 (m_coeffD, m_coeffA, m_coeffC, m_coeffB) and its length (m_distanceToNextPoint). A
  gunship spot's 0x1412 names its flight in (0x35D1, the chain that ends at its hover) and out (0x35D2, the chain that begins
  there) and its speed #1002 (0x3EA: 25-40 on the map's spots, 10 the graph's default); a boat spot's 0x13A8 names its run
  (0x33C7: from the old "mooring" in the lagoon to the quay, 62-179 m) and #1002 (25/27 on the breach's boats, 20 the
  default). Their bodies' path node is STUStatescriptStateDropshipMover (0x11E0 n15, 0x13A8; m_approachSpline/m_retreatSpline the two waypoints, m_speed),
  native. So the paths are DATA, not INFERRED: round 34's "no flight path" was the clips', not the map's.
  Now (`retribution35.go`) a gunship or boat spot makes its vehicle's body (0x1FDA, 0x22D7) as a made entity at its way's
  start; the server moves it along the way at its speed (slowing into its stop at 10 m/s/s, the node's m_onNearDestinationDistance: INFERRED
  reading) and the clients get its movement record in every frame while it moves (`madeMovements`, as a route's object). Its
  passengers come once it stops (their group delays after the stop): a gunship's rope down from the hover as before, a
  boat's step off at the quay end of its run (not at its start in open water). It holds until its passengers are down
  (at most 20 s), then a gunship flies its way out and a boat backs out its run (INFERRED: no waypoint leaves the quay), and
  it is destroyed at the end. The boat's body is in no graph the file was made from: its entity record (components and child
  as local asset inspection reads them, no graph: 0x1547 is not in the dump) is added to `data/game_graphs_174.json.gz`, and
  `tools/extract_game_graphs.py` roots both bodies. `tools/extract_retribution_encounter.py` writes each vehicle spot's
  `path`, `leave` and `speed` (it makes the data file again byte for byte otherwise). Tests
  `TestARetributionsGunshipFliesInHoldsAndLeaves` (spot 1670: the client gets the create and over 20 records from the way's
  start to the hover, the passengers come after the stop, the client gets the destroy) and
  `TestARetributionsBoatRunsToTheQuayAndLeaves` (boat 890: passengers at the run's end, the destroy).
  The sweep then found boat 1735's passengers (its run ends at the terrace quay's corner, 218.4 -3.0 -10.7) wedged on an
  object's deck at 211.2 -0.3 -14.4: it had room with the map's objects and none on the map's own floor (the sweep's measure),
  and `unwedge` put them back on it. `towardGround` and `standing` now also ask for room on the map's own floor (walkRoom
  over `baseWorld`). Proven by the sweep (Normal: 1 failure before, 0 after).
  `TestARetributionsGunshipGoneEarlyStillBringsItsPassengers`: a vehicle gone before its stop lets its passengers come.
  Video times (05:46, 06:15,
  07:14, 09:47, 11:08; boats 10:02-10:12) not compared frame by frame this round.
- Item 4, the team cards. DATA: the registration at is client check with the class's handlers taken from
  rip-relative `lea`s; read from the next instruction they are (allocates 0x100 bytes),
   and (the m_assertIf enum's default and check), (`jmp) and (the
  destructor); round 34's, were 7 bytes off. They are the STU type's generic
  handlers, and STUStatescriptStateUXOverrideHeroInfo is the client-only statescript state of the mode's HUD graph 0x1272 (n29-n32: a hero
  m_heroGuid, a texture m_smallIcon, a display name m_name): a portrait override for the four story heroes, not the card's
  reader of a teammate's hero or ultimate. That reader was not reached. Not changed.
- Item 5, the Assassin's blink. DATA (0x13C3, 0x1157, 0x1158): the blink's n11 (`#13401e == 1 && #14465`) follows game
  message 0x9DA: its entry n21 sets #13401e = 3 (n97), then, with no arrival clip stacked (#888, n40), 0.15 s on (n24) a
  ModifyHealth of #14584 (n111/n112) and #13401e = 1 (n113). 0x9DA comes from her pounce 0x1157 n29 (to herself), when the
  hold of her pounce button (n3 button 36 -> n12 #33e -> n19 #699, whose end plays n29) ends or n17's #536 clears (n50, after
  the pin clip n31), and from her AI 0x1158 (n23 0.1 s after a pounce that pinned nobody, n60 2 s after 0x7C8). On the bench
  0x1157's n12/n17/n19 stay on after the pin (the server holds button 36 while she stands within PinReach of her target),
  so 0x9DA is never sent and #13401e stays 0. Found, not wired: releasing the button ends the pounce's own states and needs
  the blink's move (n13, STUStatescriptStateLaunchVelocity toward #14467) too. Wall-climb arrival and the sniper's grapple line: not worked.
- Item 6 (loading screen, office windows, title cards): not worked.

The whole-mission check (`TestARetributionWholeMissionPlays`, full run 2 of the three below; Normal, then Legendary). Units
(snipers apart) that hurt nobody: 5 and 1 (run 1: 3 and 2; run 3: 5 and 3; round 34: 14 and 11); `strandedMost` is now 6:

| difficulty | section | units | arrived | hurt a player | stuck | sniper hits | mean ms | worst ms |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Normal | 618 | 30 | 30 | 30 | 0 | 0 | 1.44 | 40.9 |
| Normal | 1422 | 2 | 2 | 1 | 0 | 1 | 0.86 | 19.6 |
| Normal | 1105 | 13 | 13 | 10 | 0 | 1 | 1.95 | 28.7 |
| Normal | 472 | 6 | 6 | 6 | 0 | 0 | 2.77 | 41.9 |
| Normal | 1668 | 8 | 8 | 8 | 0 | 0 | 2.47 | 23.0 |
| Normal | 1606 | 1 | 1 | 1 | 0 | 0 | 0.99 | 4.6 |
| Normal | 461 | 9 | 9 | 9 | 0 | 0 | 2.06 | 12.7 |
| Normal | 410 | 2 | 2 | 2 | 0 | 0 | 2.93 | 21.0 |
| Normal | 834 | 10 | 10 | 9 | 0 | 0 | 3.84 | 13.9 |
| Normal | 2195 | 24 | 24 | 24 | 0 | 1 | 1.55 | 15.4 |
| Normal | extraction | 1 | 1 | 1 | 0 | 0 | 1.13 | 8.8 |
| Legendary | 618 | 28 | 28 | 26 | 0 | 0 | 1.40 | 40.5 |
| Legendary | 1422 | 5 | 5 | 5 | 0 | 1 | 0.97 | 19.0 |
| Legendary | 1105 | 14 | 14 | 13 | 0 | 0 | 1.90 | 30.1 |
| Legendary | 472 | 6 | 6 | 6 | 0 | 0 | 3.06 | 13.7 |
| Legendary | 1668 | 10 | 10 | 8 | 0 | 0 | 2.13 | 23.8 |
| Legendary | 1606 | 5 | 5 | 5 | 0 | 0 | 1.46 | 22.0 |
| Legendary | 461 | 9 | 9 | 9 | 0 | 0 | 1.86 | 23.1 |
| Legendary | 410 | 2 | 2 | 2 | 0 | 0 | 2.91 | 19.1 |
| Legendary | 834 | 10 | 10 | 10 | 0 | 0 | 3.93 | 13.9 |
| Legendary | 2195 | 27 | 27 | 27 | 0 | 1 | 1.63 | 34.4 |
| Legendary | extraction | 1 | 1 | 1 | 0 | 0 | 1.10 | 10.3 |

Tests (`go test./... -count=1 -timeout 120m`, OPENWATCH_GAME set to the install folder, game closed), three full runs after
the last code change. Every package passes but `cmd/extract-objects` (2: graph patch 0x0B1B), `internal/casc` (8 and a panic
with the folder too), `internal/lobby/handlers` (`TestMembersCanInviteOffLeavesInvitingToTheOwner`) and in
`internal/game/match` `TestAnAIPlayersWayCrossesTheMap` and `TestAPlayerOfEachTeamGetsOutOfItsSpawnInEveryHostedMode`: all of
them failed in round 34's runs too. `TestARetributionsEveryArrivalReachesWalkableGround` passed in all three (and in a fourth
run of the match package before them). `TestARetributionWholeMissionPlays` passed in run 2 and failed in runs 1 and 3, new
this round: run 1, the round-33 rule (a ranged unit that saw a player 8 s and never hurt one: 2195's enforcer at 188.6 0.8
-10.9, 10.6 m off, 18 s, its button held 323 ticks and no volley begun; 1422's enforcer 10 s at 19.9 m, past its reach);
run 3, one of 834's troopers 3.7 m over the ground at 176.1 3.2 -34.6 and the mission not ending at Normal. Open: with the
low quays walkable more units reach the players' sight, and these are what the check finds next (alone on the bench the
2195 enforcer at that place hurts the player within 3 s; not found why in the mission).

## Round 34

Base tree `48bb47702b6c4724d85fa4f7a31f9b91deedcb5c` (round 33). Bench-proven unless marked; tests in
`match/retribution_round34_test.go` and the whole-mission check (code in `match/unitfield.go`, `match/ai.go`,
`match/retribution31.go`, `match/retribution27.go`). Nothing checked live this round.

- Item 1, stranded units. Diagnosis (DATA, the bench over the map's collision): of the 64 units that hurt nobody in round 33's
  check (Normal 31, Legendary 29, and 4 snipers), three causes:
  - The way search starved. A flood over the floor from the players (0.5 m grid, the way search's own step 0.4 m and
    Clearance 0.5 m) reaches 618's street units, 1668's quay unit and 2195's north quay within 0.6 m in under a second, but
    each unit asked `FindPathWide` a new leg every 2 m cell it entered; a leg with no way burns its whole budget (5-9 s here:
    461's quay, 1668, 2195's terraces), and the one worker answered the newest of eight legs, so most units walked straight
    into walls (the trace: 834's six quay units asked 25 s with no answer; a 618 trooper reached a way, entered the next cell
    and lost it). And a leg asked from a 2 m grid point can start off the floor (1105's canal: none from (2, -54), 30 points
    from the unit's own feet).
    Now (`unitfield.go`) the units that see no player walk down one field of distances from all the living players (made off
    the tick on the ways' world, again when a player moved 3 m, at most every 2 s; each point's floor and room cached for the
    next), toward the farthest point up to 3 m down it that a straight line over the field reaches (no corner cut round a
    wall). A unit off the field (no point of its level under it) still uses the way search, which now keeps the way it was
    given until its goal moves 4 m or the unit strays 4 m from it, and asks from its own feet, once per search
    (`steer`, `b.walk`/`b.asking`). INFERRED: the native AI's navigation is not in the data; the field keeps the search's rules.
  - Units left on a ledge no floor joins to the players' (2195's terrace drops at 190.9 4.8 -20.8, 6 m over the players; 1105's
    and 1668's 5.8 m balconies): after 3 s off a fresh field with no target such a unit jumps down to the nearest field point
    within 8 m level and 8 m under it (`dropDown`). INFERRED (retail's units land on the street, video 09:19, 10:01).
  - The check's own placing: 461's and 1668's start boxes have the canal under their centres, so the players were dropped into
    the water (461's quay units "25 m off" could never reach them). The check now sets the players on the ground under a box's
    centre, inside it, out of the kill volumes, with room to walk and a floor that reaches 2,000 field points (`walkableIn`;
    834's nearest ground was a pocket of 1 point, 461's of 24).
  After: 14 and 11 units (snipers apart) hurt nobody (Normal, Legendary; 17/16 and 12/13 in two earlier runs: the field is
  made off the tick, so runs differ); every section passes. A unit uses the field only when it was made within 6 m of the
  nearest player (`flowField.from`): a field of the players' last place led the arrival sweep's units toward the last source. Test
  `TestARetributionUnitsWalkDownThePlayersField` (a stage: round a 20 m wall by the field, no step crosses it; a 4 m ledge is
  off the field and is given the floor beside it). The whole-mission check fails a run with more than 24 such units
  (`strandedMost`).
  Open (logged): 834's quay units (144 -1.0 -21) are not on the field of the players' ground at 164.0 3.76 -20.0 (a floor of
  8,930 points that does not reach the quay; 2195's field does reach it); 472's units at -13.5 -1.2 -73 (15 m, none seen);
  2195's units dropped to 191.5 -1.2 -20 stand 3.3 m from a player and do not see him (a low wall or step between, not read);
  461's two units at 124 -0.5 -30 (37 m east, off the field); 461's and 618's quay/landing units that fire at 16-26 m and never
  hit (accuracy 0); the snipers that never see a player from their perches (618's two, 1668's two).
- Item 1b, enforcers that see and never hit (the round-33 rule tripped once more units reached sight lines: 618's and 461's
  enforcers fired 24-30 m off for 10-12 s, accuracy 0). DATA, the bench: the Enforcer's shotgun 0x13EB (five pellets at 80
  m/s, range 100) hurt a player held 10 m off (30 in 15 s) and 15 m off, never one 20 or 25 m off. Now a unit past its
  weapon's reach (`archives.WeaponReach`: Enforcer 15 m) closes in, cover point or not (`ai.go`). Test
  `TestARetributionEnforcerClosesToItsShotgunsReach` (held by its cover 25 m off before; 14.9 m after).
- Item 2, the terrace assassin. DATA: her AI 0x1158 holds button 36 (the pounce) only within #12018 = 2.5 m (n9 -> n8 -> n12).
  The server's leap (round 27) took her only from over 5 m (PinReach twice) and landed her 3 m off (leapShort), outside that
  reach, so a target she could not walk the last metre to (a kerb, a table, a step: the check's 3.4-3.7 m on the terrace) was
  never pounced. Now she leaps from anywhere past her reach and lands at 0.8 of it (INFERRED: the landing). Test
  `TestARetributionAssassinPouncesFromJustOutOfReach` (held 3.4 m off: fails before, pinned with 0x1177 after); the
  whole-mission check fails a melee unit that had a target within 5 m for 5 s and never hurt one.
- Item 3, the vehicles. DATA: the gunship body 0x1FDA's blend set 0x790 has five aliases: 0x0C80000080790012, 0x11
  (animation 0x0A0...5105, 1.33 s), 0x12 (0x5106, 1.00 s), 0x0C (0x52A3, 6.43 s) and 0x58C (0x52A4, 3.67 s). 0x11/0x12 swing the
  four engine pods (bones 137, 138, 140, 141) about 1.9 m (hover and flight poses); in no clip does any bone move more than 1 m,
  and bone 1 (the root) has one key. The boat body 0x22D7's set 0x8EE has one clip (alias 0x0C, 0x0A0...53D6, 4.37 s) with no
  bone moving more than 1 m. So neither vehicle's fly-in or docking is a root-motion clip (as the doors' walk-out was); 0x1547
  (the boat's graph) is in the statescript dump (round 33 read it as unshipped): 2 Anim states, no movement node; 0x11E0 (the
  gunship's) has 5 Anim states (aliases 0x11, 0x12, 0x0C, 0x58C, 0x12) and four CreateEntity (its passengers at hard points).
  INFERRED: the flight path was native code. Not wired: a vehicle needs a body with no mover moved by the server (as the carts'
  movement record), not built this round.
- Item 4, the team cards. DATA: the card class 0x6D04FAC1 (STUStatescriptStateUXOverrideHeroInfo) is of client reference with the function
  pointers, and its descriptor at (other hits are the generic
  class switch trees). Its reader was not reached this round. Not changed.
- Item 5 (blink, wall-climb arrival, grapple) and item 7 (loading screen, office windows, title cards): not worked this round.
- Item 6, Reinhardt's PvP Charge. DATA (the bench): his Charge into an enemy launches 0x83 on the victim once (tick 54), the
  slam 0x224E at tick 60, and lets him go before tick 250, the same with and without round 33's hold (m_coneVerticalScale on the carry
  track 0x7D n117): the hold changes nothing in PvP. Test `TestReinhardtsPvPChargePinsOnceAndReleases` (one launch, released,
  held under 5 s). Not changed. (The server does not carry a PvP Charge's victim: Reinhardt stops at him; as before.)

The whole-mission check (`TestARetributionWholeMissionPlays`) now also fails: more than 24 units (snipers apart) that hurt
nobody in a run, and a melee unit within 5 m of a player for 5 s that never hurt one. The table (Normal, then Legendary):

| difficulty | section | units | arrived | hurt a player | stuck | sniper hits | mean ms | worst ms |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Normal | 618 | 30 | 30 | 29 | 0 | 0 | 1.31 | 27.2 |
| Normal | 1422 | 2 | 2 | 2 | 0 | 1 | 0.84 | 4.6 |
| Normal | 1105 | 11 | 11 | 8 | 0 | 1 | 2.20 | 25.8 |
| Normal | 472 | 6 | 6 | 6 | 0 | 0 | 2.80 | 47.8 |
| Normal | 1668 | 8 | 8 | 8 | 0 | 0 | 2.32 | 19.2 |
| Normal | 1606 | 1 | 1 | 1 | 0 | 0 | 0.78 | 5.2 |
| Normal | 461 | 9 | 9 | 8 | 0 | 0 | 1.62 | 14.8 |
| Normal | 410 | 2 | 2 | 2 | 0 | 0 | 3.37 | 26.7 |
| Normal | 834 | 10 | 10 | 4 | 0 | 0 | 3.53 | 29.7 |
| Normal | 2195 | 24 | 24 | 21 | 0 | 1 | 1.56 | 14.1 |
| Normal | extraction | 1 | 1 | 0 | 0 | 0 | 0.89 | 4.1 |
| Legendary | 618 | 28 | 28 | 26 | 0 | 0 | 1.25 | 22.0 |
| Legendary | 1422 | 5 | 5 | 5 | 0 | 1 | 0.92 | 8.7 |
| Legendary | 1105 | 12 | 12 | 11 | 0 | 0 | 1.75 | 35.8 |
| Legendary | 472 | 6 | 6 | 6 | 0 | 0 | 2.75 | 14.2 |
| Legendary | 1668 | 10 | 10 | 8 | 0 | 0 | 1.93 | 33.2 |
| Legendary | 1606 | 5 | 5 | 5 | 0 | 0 | 1.41 | 27.9 |
| Legendary | 461 | 9 | 9 | 8 | 0 | 0 | 1.43 | 20.9 |
| Legendary | 410 | 2 | 2 | 2 | 0 | 0 | 3.40 | 35.9 |
| Legendary | 834 | 10 | 10 | 4 | 0 | 0 | 3.71 | 11.7 |
| Legendary | 2195 | 27 | 27 | 24 | 0 | 1 | 1.78 | 20.6 |
| Legendary | extraction | 1 | 1 | 0 | 0 | 0 | 0.92 | 5.7 |

The players now stand on 834's and 410's ground under their boxes (`walkableIn`), so 834 brings 10 units and 410 2 (round 33:
7 and 5); 834's six quay units are the open item above.

Tests (`go test./... -timeout 120m`, OPENWATCH_GAME set, game closed, after the last change): every package passes but
`cmd/extract-objects` and `internal/casc` (10 and a panic: OPENWATCH_GAME names the local client executable, which these read as a folder)
and three of `internal/game/match`: `TestAnAIPlayersWayCrossesTheMap/Retribution` and
`TestAPlayerOfEachTeamGetsOutOfItsSpawnInEveryHostedMode` fail on round 33's tree too; `TestARetributionsEveryArrivalReachesWalkableGround`
failed in two of three full runs this round, each time one unit of another source "0.8 m over the ground" (spot 1639's heavy
assault at 196.3 5.4 -30.5 at Normal; spawner 1456's trooper at -117.8 3.2 -113.9 at Hard), passed in the third, and passes
with either source alone (twice each): open, likely units bunched where the field leads them (on one another), not proven.
Two `internal/lobby/handlers` tests failed once under the suite's load and pass alone and in the next full run.

## Round 33

Base tree `8126a2887242eff3d386433aa6b99037593ca274` (round 32). Bench-proven unless marked; tests in
`match/retribution_round33_test.go` and the whole-mission check (code in `match/retribution33.go`, `match/ai.go`,
`archives/retribution.go`, `script/nodes/presentation.go`). Nothing checked live this round.

- Item 1, the sniper's pistol. DATA: her body (0x1E7D) has two weapons, slot 1 the rifle 0x1122 and slot 2 the sidearm 0x1134
  (ten shots a second), each gated by #31e == #28. The weapon manager 0x15 draws by #31e: its remote states 13/15/17 stack
  #1226e with the anim categories 0x7F/0x7D/0x7E for slots 1/2/3 (n28-n33), and buttons 15/16/17 ask slots 1/2/3 (#30e, n4-n9;
  #31e follows after the 0.5 s swap n35/n36). Round 32 tapped 15 and 16 at random (archives' presses): after her first 16 she
  held the sidearm for good (the bench: #31e = 2 and the client's copy on state 15 from 20 s on: the "pistol pose"). Her AI 0x1127
  draws the sidearm only near: #9149 (distance to target) < 8 sets #59 = 3 (n23), whose n35 presses 16 while slot!= 2; else
  n42/n136 press 15 while slot!= 1. Now `archives.Arms` (Sniper: 8 m, near slot 2, far slot 1; `match.wantedSlot`). Her hits:
  the custom games' aim error (up to 6 degrees at Normal) put her one charged shot metres off; her error is a fifth of it
  (`archives.AimScale`, INFERRED). Bench: 0 swaps at 25 m for 30 s, the client draws state 13 throughout, 18 hits (40 each,
  her rifle's 2 s charge); within 5 m she draws the sidearm. Test `TestARetributionSniperHoldsHerRifleAndHits`.
- Item 2, units frozen / not shooting. Found by the whole-mission check, which now logs for every unit that hurt nobody where
  it stood, how long it saw a player, how many volleys its weapons began and who holds #33e. Three causes, all fixed:
  - DATA: 0xE62 n63 (state 24) plays a unit's arrival clip from 0x7C8 and stacks #888e (n66) and over it #33e (n67), the stack
    every weapon takes before its volley (0x102E n44 -> n84 -> n54): no shot while n63 is on. A unit dropped on a rope or from a
    gunship gets the fall loop (#498 true) and, landing with a group that has no landing clip, nothing more: n63 looped the fall
    for good (LIVE 151's "frozen in a landing pose"; the check: "volleys begun 0, #33e held by E62:n67" at 618, 1105, 1668,
    834). Now a looping arrival clip ends when the unit's arrival ends, another one 1 s after (`endArrivalLoop`, INFERRED: the
    grace). Test `TestARetributionDroppedUnitLeavesItsFallLoopAndShoots`.
  - DATA: the Trooper's button 31 is its melee (0x1422 n8, an Ability that takes #33e); its AI presses it only within 1.5 m
    (0x102F n150). The server tapped it at random at any range. Now `archives.Press.Within`. Test
    `TestARetributionTroopersKeepShootingNearAPlayer` (the breach, over the map's collision).
  - The way search's legs (`gridded`) rounded heights to 2 m, so a floor at -1.1 or 3.1 was put a metre off and `FindPathWide`
    (which takes a floor within 0.4 m) found no way at all: units walked straight into walls and doors, were put down
    (`unwedge`) and walked back (LIVE: one trooper ten times). Heights are now kept to 0.25 m (bench: 834's -87.5 -0.2 -81.1 to
    the breach: no way before, 22 points after). INFERRED, not separately tested beyond the sweep (below).
  - Aim: a unit's miss is at most 0.5 m off its target's chest (`unitMiss`, INFERRED): with up to 6 degrees, a trooper's
    three-shot burst landed 2.6-3.8 m off a player 25-36 m away.
  - Tried and reverted: holding a unit's sending states' messages up (0xA25, the "turn to shoot" token: a player's 0x4B n36
    joins every unit that holds 0xA25 and #14068e = the first; 0x102E n85 fires on `target.#14068 == owner`, or #13394 > 1,
    or STUConfigVarIsEntityPlayerControlled, or a target without #14676). DATA, found, not wired: #14068 stayed null even with the messages held, and
    it changed nothing measurable.
- Item 3, the Heavy Assault's pin. DATA: its carry track 0x1408 n96 filters out a pinned body (`!candidate.#2024`, a condition
  of 9 terms), and the pin 0x1407 stacks #2024e on its victim (n6). So the victim left #562 at the next search (every 10 ms
  update, a found/lost pair a tick, measured), n27's subgraph ended and n158 launched the pin anew. The track's m_coneVerticalScale is
  set only on the carry tracks of the two charges (0x7D n117, 0x1408 n32 and n96: 2); a track now holds a target it found for
  that many seconds (INFERRED reading). Bench: the pin begins once and holds 2.02 s (102 launches before). Test
  `TestARetributionHeavyAssaultPinBeginsOnce`; the whole-mission check fails a pin that begins again while a player is pinned.
  The same field is on Reinhardt's charge carry (0x7D n117): its carry now holds too.
- Item 4. Director 410 never started, live too (round 31's log: 834 at 05:14:38, 2195 at phase 3, no 410)  a real bug: the
  rendezvous phase ended within 15 m of its marker (rounds 5-32, INFERRED), at x 160 coming from the rotunda, and 410's start box
  (x 164.0-172.6) is past that point while 410 is disabled by that phase's end (0x9E4). 0x14D4 is not the trigger: on 0xA79 it
  moves the players outside its area (from x 163.6) in. Now the phase ends within 2 m of the marker
  (`archives.RendezvousReach`, INFERRED). 834 also had 2 ticks before (its start within 15 m): it now plays its 7 units. Test
  `TestARetributionRendezvousLetsDirector410Start`; the whole-mission check fails a director that does not end. The sweep's open
  sources (side door 1611, terrace gunship drops 1308, 1476) were the straight walks of the way search above: `sweepOpen` is
  empty and the sweep passes at all four difficulties. Both checks now take a unit standing up to a knee's step (0.7 m,
  walkRoom's) over the ground as on it (`kneeStep`; at 0.6 a heavy assault of spot 1543 and an enforcer of 1422 failed at
  0.6x m on a kerb).
- Item 5, the vehicles. DATA: the Gunship body 0x1FDA has no mover (components: model 0x0D0...5EC6, health, statescript with
  0x33, 0x143A, 0x11E0, 0x1CF, 0x1464, 0x1480); its spot graph 0x1412 only deals passengers out (#14041-#14044). The Boat
  0x22D7 runs 0x1547, which is not in the shipped graphs. No movement node was found in them. Not wired.
- Items 6 (team cards) and 7 (blink, wall-climb, grapple line): not worked this round.
- Note on `TestARetributionTroopersKeepShootingNearAPlayer`: alone at the breach it passes with and without the melee change
  (the stall needed the mission's crowd); the whole-mission check is what catches it (before: units 5 m off with 0 volleys).

The whole-mission check now fails: a unit stuck after 20 s, a director that does not end (410 included), a pin begun again while
held, a ranged unit that saw a player for 8 s and never hurt one. Logged as open: units that never saw a player (no way to the
players from where they stand: 461's quay at 72.7 -1.1 -33.6 has none to 461's start, FindPathWide in 10 s; the 618/1422 group
at -87 -0.2 -80, 44 m off; 2195's north quay at 186 0 13), and the Assassin 3.4 m from a player on the terrace that never
pounced. The table (Normal, then Legendary):

| difficulty | section | units | arrived | hurt a player | stuck | sniper hits | mean ms | worst ms |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Normal | 618 | 30 | 30 | 24 | 0 | 0 | 1.65 | 33.1 |
| Normal | 1422 | 2 | 2 | 1 | 0 | 1 | 0.75 | 4.7 |
| Normal | 1105 | 11 | 11 | 5 | 0 | 1 | 1.79 | 29.1 |
| Normal | 472 | 6 | 6 | 5 | 0 | 0 | 1.22 | 14.3 |
| Normal | 1668 | 8 | 8 | 6 | 0 | 0 | 2.38 | 15.1 |
| Normal | 1606 | 1 | 1 | 1 | 0 | 0 | 0.81 | 10.2 |
| Normal | 461 | 9 | 9 | 2 | 0 | 0 | 2.42 | 25.0 |
| Normal | 834 | 7 | 7 | 6 | 0 | 0 | 1.23 | 9.4 |
| Normal | 410 | 5 | 5 | 5 | 0 | 0 | 0.99 | 5.5 |
| Normal | 2195 | 24 | 24 | 19 | 0 | 1 | 1.22 | 20.5 |
| Normal | extraction | 1 | 1 | 0 | 0 | 0 | 0.73 | 4.6 |
| Legendary | 618 | 28 | 28 | 20 | 0 | 0 | 1.58 | 24.5 |
| Legendary | 1422 | 5 | 5 | 4 | 0 | 1 | 1.09 | 8.7 |
| Legendary | 1105 | 12 | 12 | 7 | 0 | 0 | 1.91 | 30.6 |
| Legendary | 472 | 6 | 6 | 5 | 0 | 0 | 1.37 | 21.1 |
| Legendary | 1668 | 10 | 10 | 6 | 0 | 0 | 2.95 | 19.8 |
| Legendary | 1606 | 5 | 5 | 5 | 0 | 0 | 1.34 | 15.0 |
| Legendary | 461 | 9 | 9 | 2 | 0 | 0 | 2.58 | 16.2 |
| Legendary | 834 | 7 | 7 | 6 | 0 | 0 | 1.48 | 10.7 |
| Legendary | 410 | 5 | 5 | 5 | 0 | 0 | 1.33 | 4.6 |
| Legendary | 2195 | 27 | 27 | 20 | 0 | 1 | 1.44 | 15.7 |
| Legendary | extraction | 1 | 1 | 0 | 0 | 0 | 0.79 | 5.6 |

## Round 32

Base tree `beefc5ff1f4ecd6c2940bdc784869cc5e2a61436` (round 31). Bench-proven unless marked; tests in
`match/retribution_round32_test.go` and `match/retribution_mission_test.go` (code in `match/retribution32.go` and the files named).
Items reported live on round 31's build (two accounts, 05:03-05:19, `live_r31/openwatch.log`, screenshots 148-152) are marked LIVE.

- Item 1, the unit names over the bars. DATA: 0xC18 starts 0D24 with #14680 true (0xC18's public schema 0x3958 = 1), so the
  plate's presenter is n61 (state 53, screen 0x128), whose one binding 0x1D0 is #17476 = `#8812 || STUConfigVarGetEntityName` (n36): the
  name is #8812, a synced instance variable of 0D24 (its m_syncVars), else the body's controller's, which a unit has not.
  Component 29 is the other presenter's (n48, #14680 false). The tutorial's guide names its own plate so: 0x956 starts 0D24 with
  #8812 = display text 0x151B "TRACER" (0xD00 likewise, 0x23C6). Now each unit's 0D24 holds its hero record's name text
  (m_externalName: 0x68AF Trooper, 0x6DEB Sniper, 0x6E45 Heavy Assault, 0x6E6A Assassin, 0x72DB Enforcer; `archives.NameText`) in
  #8812 (`plateUnits`). LIVE 148 (round 31's build) already shows TROOPER/ENFORCER over the bars; this change is not checked
  live. Test `TestARetributionUnitPlatesHoldTheirNameText`.
- Item 2, the pin animations. DATA: what the server can send reaches both clients (bench, two players, the chunks decoded as each
  client applies them): the victim's 0x1177 launched on his body (its remote stack n5, #888e) on his own client and the other's,
  and the assassin's remote pounce states 0x1157 n18 (0x8FE) and n35 (#1273e, anim category 0x22B). Her pin clip n44 (state 31,
  alias 0x561) and the victim's clips 0x1177 n2-n4 are not remote-synced states (no m_remoteSyncVars_Prereqs): a client keeps only remote
  states on (decode.ClientBody, full frames), so no server frame can carry them; retail's clients ran them from their own copy
  of the graphs (0x1157 n45's PlayScript runs on both sides). Found, not wired. Test `TestARetributionPounceStatesReachBothClients`.
- Item 3 and LIVE F, the Heavy Assault's pin. DATA: 0x1407 n1 is the attach (STUStatescriptStateAttach, the victim's mover held to #27, the
  pinner); the server applied none, so the victim's client attached him inside the heavy while the server left him behind ("i
  could go inside of him... desync"). Now a charging unit carries the body its pin attaches (a graph of that body with an
  attach node naming the unit, `attachedTo`) carryReach 1.2 m ahead (capsules 0.7 + 0.5: touching, not inside) along its
  facing (its track n96 takes 2 m and a 30 degree cone of the facing, m_coneWidthInDegrees), and the pin lets go with the charge (2 s).
  The heavy's own capsule is solid on the server (radius 0.7, measured). Open: on the bench the pin still begins anew about
  every tick (n96 finds the victim on one search and not on the next with the same places; not found why). Test
  `TestARetributionHeavyAssaultCarriesAndReleasesItsPin`.
- Item 4, the team cards. DATA (live 143, 150): the viewer's own card shows his hero (Blackwatch Reyes with the check of a full
  ultimate); a teammate's shows the unknown-hero silhouette and 0%. 0x1272 n29-n32 (STUStatescriptStateUXOverrideHeroInfo) map the four story heroes to
  their portraits; the card's reader in the client was not reached. Lead (round 22): the teammate's 0xF44 (#940) leaves his
  entity after the line-up. Not changed.
- Item 5, the sweep's open sources: not changed. The whole-mission check (below) finds a terrace drop's units on
  the parapet over the terrace (190 5.4 -18.6, 6.3 m over the ground, Legendary): LIVE 151's frozen units by the railing.
- Item 6, the end screen. DATA (client reference): component 64's field records (0x38 bytes each) give fields 0-4
  the type at..., flags 0 (not owner-only); its descriptor (16 bytes) lists a u64 of type
   with the packing word 2, as fields 5-18 have (sent as a byte mask), and an f32 (as 19-34); the type's
  serializer slots 2-13 are the health pool's (component 51, whose nested fields go one after another, live). INFERRED: each
  pair goes as a byte-mask u64 and four bytes (`world.StatPair`), and the leaderboard reads it. Once the mission is over every
  client gets every player's mode stats (data: 0x25, 0x61D, 0x61C) there, once (`sendEndRows`): a wrong reading can touch only
  the end screen. Tests `world.TestAStatPairIsAnIDAndAFloat`, `TestARetributionEndRowsReachEveryClient`. Not checked live.
- LIVE A, the lag at the end (152: 2,863 ms). DATA (the log): ticks 6-9 ms on the mean through the mission, 14 ms from 05:16:32
  (the terrace) rising to 21 ms at 05:19 (slowest 122 ms). The bench's profile of the whole mission: 40% of the CPU is the AI
  players' way worker (bots.FindPathWide, off the tick), which searched every leg ever asked, in turn: each unit asks a new one
  whenever it or its target crosses a 2 m cell, so on the terrace it never caught up and kept a core busy beside the two games.
  Now at most 8 of the AI players' legs wait, the newest first (`botways.go`; the training bots' legs are unchanged). In the tick
  the cost is the units' movers against the map's objects (objectLayer, solid.mayHit). Test
  `TestTheAIWaysQueueKeepsOnlyTheNewestLegs`. This session also ran one `go test` (about 7 s) and several local asset inspection reads
  of the install while the user played; they may have added to it.
- LIVE B, the sniper's pistol. DATA: her body has two weapons, slot 1 the rifle 0x1122 and slot 2 0x1134, both on button 20 and
  each gated by #31e == #28; the bench holds #31e = 1 (the rifle), and the rifle's charging anim n48 (state 19, alias 0x492) is
  remote. The bench's snipers land few hits (one in the whole mission at each difficulty). Not fixed; why the client draws a
  one-handed pose is not found.
- LIVE C/D, units frozen after coming down and stuck in floors: the log shows units "wedged" and put down again every 0.5-1 s on
  the terrace (a trooper at 187.8 0.6 12.3 about ten times), walking back onto the same spot. Not fixed this round.
- LIVE E, dropships and boats: the vehicles (Gunship 0x1C7, Boat 0x1F9) have no mover and are not made (round 1); their units
  come at the spots without them. Every director and tag entry of the route ran in the log. Not wired.
- Items 7-10: not worked this round.

The whole-mission check (`TestARetributionWholeMissionPlays`: real collision, two players, Normal and Legendary; a unit lives
until it hurt a player, then 2 s, or 25 s after its arrival; ticks timed around Update): the mission is won at both, every unit
ends its arrival, no player stays pinned past 5 s, every section's tick is under 8 ms on the mean and 60 ms at worst (39 ms
seen). Logged as open, not failed: units that hurt nobody, director 410 not started from the
route's place, 1-2 units stuck at Legendary (2195's parapet; 618's at -91.2 2.5 -112.8).

| difficulty | section | units | arrived | hurt a player | stuck | sniper hits | mean ms | worst ms |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Normal | 618 | 24 | 24 | 13 | 0 | 0 | 2.51 | 32.8 |
| Normal | 1422 | 5 | 5 | 2 | 0 | 1 | 1.75 | 10.8 |
| Normal | 1105 | 11 | 11 | 3 | 0 | 0 | 2.05 | 29.3 |
| Normal | 472 | 6 | 6 | 5 | 0 | 0 | 1.92 | 14.4 |
| Normal | 1668 | 8 | 8 | 0 | 0 | 0 | 4.62 | 21.1 |
| Normal | 1606 | 1 | 1 | 1 | 0 | 0 | 1.06 | 7.1 |
| Normal | 461 | 9 | 9 | 1 | 0 | 0 | 2.89 | 26.2 |
| Normal | 834 | 2 | 2 | 0 | 0 | 0 | 2.87 | 4.2 |
| Normal | 2195 | 28 | 28 | 8 | 0 | 0 | 2.78 | 37.0 |
| Normal | extraction | 1 | 1 | 0 | 0 | 0 | 0.59 | 14.8 |
| Legendary | 618 | 24 | 24 | 10 | 1 | 0 | 1.89 | 35.7 |
| Legendary | 1422 | 8 | 8 | 4 | 0 | 1 | 1.96 | 34.1 |
| Legendary | 1105 | 12 | 12 | 3 | 0 | 0 | 3.25 | 31.0 |
| Legendary | 472 | 6 | 6 | 4 | 0 | 0 | 1.97 | 15.8 |
| Legendary | 1668 | 10 | 10 | 0 | 0 | 0 | 5.98 | 25.2 |
| Legendary | 1606 | 5 | 5 | 1 | 0 | 0 | 2.14 | 22.5 |
| Legendary | 461 | 9 | 9 | 2 | 0 | 0 | 2.68 | 38.3 |
| Legendary | 834 | 2 | 2 | 0 | 0 | 0 | 2.81 | 4.1 |
| Legendary | 2195 | 31 | 31 | 6 | 2 | 0 | 3.25 | 39.2 |
| Legendary | extraction | 1 | 1 | 0 | 0 | 0 | 0.58 | 16.4 |

## Round 31

Base tree `c945d2fbaeebf51d97596f4d4015aa847e1d6049` (round 30). Bench-proven unless marked; tests in
`match/retribution_round31_test.go` (code in `match/retribution31.go` and the generic files named). The retail video was read
from a local copy of Og1vJQyGdaM (the watch tool's earlier download; YouTube now refuses it), frames cut with ffmpeg at 1024 px.

Live-reported (round 30's build, two players, the log `live_r30/openwatch.log` 02:16-02:25 and screenshots 142-147), first:

- The invisible barrier at the kicked door (147: "im not able to progress") and the breakable windows. DATA: the doors and
  windows units come through (0x23ED, 0x2314, 0x23D7 running 0xF65) are breakable slots of the map (map_breakables: door 5 is
  placeable 424, zone health 1; the windows 815/823 are 1234/1242); the log shows a shot break door 5 at 02:23:09 and the two
  windows at 02:25:04-06, and the players stood at the door (-7.45 -0.25 -47.58) to the end. The break took the slot's solid
  away and told the clients (component 118: the door in pieces), but the door's own 0xF65 solid stayed on the server: the clients
  showed an open doorway the server would not let them through. 0xF65's own break is its kick: n30, a PhysicsExplosion (state
  13) after #10785 (0x2A21 of the round's group: 0.3 for the doors). Now every arrival zone is level 10 (health 1) and n30's blast
  carries m_damageClass 10, while no weapon's impact or explosion in the data carries more than 3: the zone's level keeps it whole
  against shots and the kick's blast breaks it (`damageProp`, `blastProps`); any break takes both its solids away. The hand rule
  that refused shots and broke the kicked props (`kickDoors`) is deleted. Test `TestARetributionsKickedDoorLeavesNoInvisibleWall` (install: a shot leaves window 815 whole; door 5's
  enforcer kick breaks the door and leaves no solid).
- The sniper "using its pistol and not sniping for a while". DATA: her rifle 0x1122 charges #1590 for 2 s (n53, #9272 = 2
  at n49) before its shot; the server's default burst (0.4-0.8 s) let go of the button first, so she fired short uncharged shots
  and her first charged one waited for chance (round 30's bench: 12 s). Her burst now lasts her charge and a margin (2.3 s,
  `archives.Burst`, as the Enforcer's 1.3 s; the margin INFERRED). Test `TestARetributionSniperFiresHerFirstChargeSoon` (a player
  15 m off is hit within 5 s; 1.6-3.3 s on the bench). This is also item 5's 12 s.
- "Bots that come from the ceiling get stuck in roof sometimes". DATA (the sweep below): a rope point of the atrium's rig 617
  over the roof's own surface read no height under it (`aboveGround` 0), so its unit took no rope and stood on the roof (units at
  21-28 m). A ceiling rig's units now always ride the rope (`arrive`, encounter.go).
- Units stuck, the sweep (item 2). New bench `TestARetributionsEveryArrivalReachesWalkableGround` (install; Normal, Hard, Expert
  and Legendary): every spawner of every entry (with the groups the entry allows) and every spot of every point group brings its
  units alone, the player at the nearest director's fight area; after 22 s, and again 2 s later (a walk or a recovery in progress
  is not counted), every unit that is not a cut-scene's puppet must be done arriving, alive, on the ground (not 0.6 m over it,
  not in the canal), able to walk 3 m from where it stands (a 1 m grid walk), out of its door when its arrival ended, and either
  have a target or have moved. Round 30's code failed 17 units of 9 sources at Normal alone (DATA): the terrace boats' spots 890,
  1448 and 2125 (and 889, 1735, 112: moorings at the water line, -3.5, in the open lagoon, 13 m and more from any ground) fell
  through the water to -112; rig 617's units walked straight at a cover point on the balcony over them and stood on one another
  under it; 1810's enforcer stood on an object's rim; the gunship drops 282, 1784, 556, 1308 and 368 left units on ledges, on the
  bridge arch's parapet or on another unit's head, 209/892 in a 1 m pocket over the street (the live log: 892's units came at 5.4
  m there at 02:22:12 and the sniper grappled into it, -25.0 4.2 -36.1); side door 1852's and door 695's troopers were "at" a
  cover point 3.7 m over their heads; door 261's units walked off the quay into the canal; and units that saw nobody stood at
  their spots for good (1422's street spots 1423, 1424, 1426, 250, 499, 109; 461's 2077, 2332, 2080; the terrace's 411, 412,
  160, 492). Changed (INFERRED rules; the native AI's paths and landings are not in the data): a unit walks to its cover point
  round the walls (`steer`, the way search the Assassin's rush used; aicover.go), holds a point only on its level (1.5 m), walks
  only to points within 3 m of its level, nearest in 3D, that it could step off (`roomAt`); a unit that sees nobody closes on the
  nearest player round the walls (`nearestMissionPlayer`); its walk stops where the step ahead has no ground within 3 m or lies
  over a kill volume (`keepOffEdges`); a spot's unit over no safe ground comes at the first safe ground it can walk from toward
  its director's fight area (`towardGround`; video 10:01, the boats' units on the lagoon quay), else the nearest within 40 m; an
  arrival that ends on ground it cannot walk from is put on the nearest it can (`settle`, `standing`); and a unit done arriving
  that stands twice running (0.5 s apart) off the ground or where it cannot walk 3 m is put on the nearest free ground it can walk
  from (`unwedge`, `walkRoom`). The sniper keeps her perch (archives.Perched). After (the four difficulties, failures that last 2 s; the entry's own stuck watch `unstick` runs as `stepEntry` runs
  it): every source passes but three, which the test logs as open (`sweepOpen`): side door 1611's trooper walks back to its shut
  door when the players are 40 m off, and units of the terrace gunship drops 1308 and 1476 walk back to the east quay's edge
  (211 -0.2 -20) after being put down (the AI's walk, not the arrival).
  The whole route over the map's collision (`TestARetributionsWholeRouteOverTheMapsCollision`, round 28's route on the real map,
  each unit killed once its arrival is over; the route's body is now `wholeRoute`): every director of the route starts and ends,
  the mission is won.
- Troopers frozen in an arrival pose with nothing attacking. Not reproduced: on the bench door 261's and door 5's
  units (group 0x3696, clips 0x4E8/0x4F3/0x4F4 as the log names them at 02:21:59 and 02:22:55) end 0xE62's Anim state n63 and
  #888e (n66) with their clips, walk out and take a target (DATA, a trace every 0.5 s); the log shows those units fought (kills
  02:22:03-02:23:08). INFERRED: the frozen ones were gunship 892's drop in the 1 m balcony pocket over that street (02:22:12, 5.4
  m), which the sweep found wedged; they are now put down (`unwedge`). Open: whether the clients drop the arrival pose.
- The objective banner's icons: retail draws the same white silhouettes (video 06:15, "HEAD TO THE EXTRACTION POINT" with
  four of them): not a gap (DATA, the video).
- The team cards (143: a teammate's card with "0%" and a dim portrait): not worked ("0%" is the teammate's ultimate charge, which a card
  shows; round 27's redraw stands).
- Unit names over the bars ("the bots dont have names above their health bars"): not wired. DATA: the plate graph 0D24's
  presenter is n40 (STUStatescriptStateUXPresenter, client-only); round 27 sends each unit body's component 29 with its name
  ("Trooper") to every client that has the body, as a training bot's is sent; what the presenter reads for an NPC's label is not
  read here.
- The assassin's pin animation ("pins down but no animation happens"). DATA, the bench: her 0x1157 holds 0x8FE (n18, state 16),
  plays her pin Anim n31 (state 31, alias 0x561) and launches 0x1177 on the victim (n45), whose Anim states n2/n3/n4 (aliases
  0x64, 0x65, 0x66) are the victim's pinned clips; all of it runs on the server for the pounce's 1 s; no graph of the shipped
  1,587 takes 0x8FE. Not found: whether the clients get 0x1177's states on a player body (a graph another entity launched there)
  and why her own n31 does not show. The Heavy Assault's 0x1407 (Anim n7, alias 0x13B) goes the same way; not checked live.

- Item 4, the Assassin on Legendary (the user: no assassin). DATA, the bench (Legendary, the breach played 240 s with every unit
  killed): director 618's Expert-up tag sources 0x567 (entry 0x3530: assassin spot 1587, sniper 1513), 0x568 (0x3236 with the
  ceiling rig: 1587, 260, 1513, 1510) and 0x569 (0x3536: 260, 1510) brought one sniper in all. An entry takes one place a
  round, its spawners first, and the ceiling's six units spent 0x3236's whole budget (0x3174 = 600) in its first round;
  0x3536's two doors spent its 600 in two. Now an entry owes each of its tag sources a unit: past its budget it spawns only the
  sources it owes, and it is not done until they came (`owes`, `encounter.go`; INFERRED: the native spawn node serves each
  source). A special's spots all served once a mission are asked again (not a cut-scene's: 334, 1818, 89), so a tag never has
  zero spots for that rule. The bench now: sniper at 1513 (0x3530), assassin at 260 (0x3236), sniper at 1510 (0x3536). Test
  `TestARetributionLegendaryBreachBringsItsTaggedSpecials`.
  Her blink, DATA (0x13C3): n11 (state 1) is `#13401e == 1 && #14465`, its true side n12 (state 2, a BlinkEffect from hard
  point 1, effects 0x21DD and 0x21DC) and n13 (STUStatescriptStateLaunchVelocity toward the place #14467, #1153, #1002); her own flow writes #14465
  (n86), #14467 (n89), #13401e = 1 (n113) and 0 (n16, n75), #1153 = 0.4 (n17); what begins it is the native AI's. Tried:
  holding the three at round 27's leap turns n12 on for a freshly made assassin, but once she hunts her own flow writes
  #13401e = 0 the next tick (the bench), even with the server writing 1 every tick, so n12 never comes on: found, not wired
  (reverted). Her wall-climb arrival: the 1818
  cut-scene's clip (video 06:41: she runs down the red tower and lands on the balustrade) is round 25's IntroEnd; no wall-cling
  state of hers was found (round 28's search stands): not wired.
- Item 5, the Sniper: her first charge is the burst above (the 12 s and the "pistol" are one cause). Her grapple through
  0x142C: not wired this round (round 30's reading stands: n39 casts to #431 on button 35, the beam n49; the server moves her).
- Item 3, the Heavy Assault's pin relaunch. DATA, a trace of 0x1408 on the bench: the hit puts the target in #562 (the carried
  set), n23 switches on `count(#562) > 0`, and from then two branches, n152 (state 79: n33 sets #536 = #562[0] and begins the
  pin n158) and n169 (state 92: n65, n90, n57), take turns every half tick until n9 ends (2 s), so n158 begins again every
  0.16 s (about ten launches of 0x1407 a hit). Ending n9 at the hit stops it, but n158's end then stops the victim's 0x1407
  at once (round 30's pin test fails): tried and reverted. Found, not wired: why the two branches alternate (the carry's ray
  casts n168/n171 against n170/n172), and the carry itself.
- Item 6, the end screen. DATA, the video (13:35, the end screen): VICTORY, then three columns ELIMINATIONS, DAMAGE TO
  SPECIALS, DAMAGE TAKEN, each with all four players ranked (145/144/113/69; 6,837...; 903...). Component 64's fields 5-34 and
  37-44 are owner-only (flag 0x10, menkai docs scoreboard 4.1, Gamayun), so no client has another player's numbers there; its
  fields 0-4 are five nested {packed u64, f32} that are not owner-only and that no board reads (menkai: "not used by the
  board"). INFERRED: the leaderboard's other rows are each player's fields 0-4 (three of five pairs: 0x25 Eliminations, 0x618
  or 0x61D specials damage, 0x191 or 0x61C damage taken), sent to every client. Found, not wired: the nested struct's encoding
  in an update (raw 12 bytes as component 51's pools, or its own mask) is not read, and a wrong one would garble the component
  for every viewer.
- Item 9, the title cards. DATA: the map header 0x079...79F's texts are its name 0xB775 "Rialto", m_displayKillPlaneName 0x6907
  "Falling" (its subline), m_displayTeam0ObjectiveBrief 0x6908 "DEFEND" and m_displayTeam1ObjectiveBrief 0x6909 "ATTACK"; the menu maps 0x871, 0x8B4, 0x8BE hold the
  same: no location or year field on the map. client reference strings name no movie subtitle or caption mechanism
  ("SubtitleMode" and "Enables subtitles" are the voice lines' setting; "D_WEBVTT/CAPTIONS" a media library's). Not found;
  round 30's INFERRED stands (the cards are the Bink's own frames). Textures of the words: not scanned this round.
- Items 7 (gallery doors 0x37DB, 0x34F1, 0x37F0/1) and 8 (loading screen, office windows): not worked; rounds 25-29 stand.

The units' places against the video (round 29's table, the six sections not checked there). Frames at 1024 px:

| video | the frame | our director / spot | match |
| --- | --- | --- | --- |
| 06:15-06:18 | a Talon gunship hovering over the Teatro bridge's stairs, its bay lit; then two enforcers on the stairs | 1668 0x31ED, gunship spot 1670 (hover 21.0 7.0 -68.4, over the bridge) | yes |
| 06:41-06:49 | the Teatro cut-scene: the assassin runs down the red tower, lands on the balustrade; then troopers on the raised terrace left | 1606, spot 1818's 0x13FB (clip 19.1 m ahead, 3.5 m up) and its 0x31ED (tag 0x4CB) | yes |
| 07:16-07:23 | the gallery square: the heavy assault lands in smoke before the gallery stairs, then fires from their top; a trooper under the colonnade | 461, spot 89's cut-scene, then 0x31EE (tag 0x4CF: 2077, 2332, 2080) | yes |
| 09:19 | the terrace: a gunship over the bridge arch, a sniper standing on its parapet | 2195 0x36B7 (tag 0x54B, gunship 1308, hover 199.1 13.6 -19.3): the bench lands its units on that parapet (191.0 5.9 -11.8, by sniper spot 1332) | yes (a trooper or enforcer there is now put down, round 31) |
| 10:01 | the lagoon quay: units by the steps, a gunship overhead | 2195's boats 890/2125/1448 (moorings in open water) | was not: they fell through the water; now on the quay toward the terrace |
| 11:44-12:08 | the heavy assault on the terrace, its charge pins a player against a table | 2195 0x35A5 (tags 0x52C/0x581: heavy spots 387, 1667, 492...) | yes (the carry: item 3) |
| 12:34-12:57 | the Orca over the terrace, the lift-off | 1802 / 0x146E, marker 1712 | yes (round 30) |

## Round 30

Base tree `452799390e433e812f858ee317e1e96ab95a1622` (round 29). Bench-proven unless marked; tests in
`match/retribution_round30_test.go` (code in `match/retribution30.go` and the generic files named).

- Item 1, the extraction dropship's lift-off. DATA, what kept 0xA18 from being sent: the server ended the mission itself
  (pve.go, a living player within Reach/3 of the prop) before 0x105C's phase ended; (b) its own completion 0x70D of "Get in the
  Dropship" reached 0x1457 before 0x1457 ran (the step 0x1458 plays "DROPSHIP INCOMING" 0x1467 first), so it was lost; (c) the
  zone 0x1457 counts players in (#11103) was null: 0x105C n13 hands 0x1458 a tag spec (STUConfigVarFindEntities, tag 0x53C) as a schema
  value, which the objective step evaluated as a plain value; (d) the count's condition (n20: alive and STUConfigVarIsPointInArea inside the
  zone) ran in a filter context that dropped the world's answers (place, health, area), and the mode's world answered the asked
  place and health only through Native, which evaluates the entity without the filter's candidate; (e) #10088, the players it
  waits for, was 1: 0x1457's public schema (#9472 = 4) was not given to the step's child, and n11's filter of every player (any
  kind, STUConfigVarGetEntityPassesFilter of their pawns) dropped player entities (no body flags) and was not answered in the mode's world.
  Changed (generic): the objective step gives its child its public schema, then its values, a tag spec as its entities
  (`nodes/objective.go`); filters run in `expr.CandidateContext` (`nodes/entity_lists.go`, `expr/worldfacts.go`); a filter of any
  kind (0x3FFFFFFF) takes every entity; the mode world answers STUConfigVarGetEntityPosition, STUConfigVarGetEntityCombinedHealth and STUConfigVarGetEntityPassesFilter as facts, and PawnOf
  and InsideAreaOf through its host (`modescript/world.go`, `expr/asked.go`); the match names the mission's winner from 0x100B's
  #8617 (0x71B's success parameter 0x3AE, n95) when the mode graph ends it (`match/pve.go`, `modeend.go`). Mission side:
  `archives.Extraction` is now the marker tagged 0x53C, placeable 1712 (206.74 5.34 -20.38, the terrace's east edge; DATA, the
  only placeable with the tag; rounds 1-29 used the prop 1802, 70 m away); its area is 5 m across and 4 m up and down
  (INFERRED: a marker has no volume; the video's cabin at 12:51). The server no longer completes the dropship phase or ends the
  mission there: 0x1457 counts the living players in the zone, needs all of them (min(4, the team)), sets #13988e and
  completes; 0x105C's phase end sends 0xA18 (n78 -> n79), the dropship 0x146E takes it (#13043 = the lift-off clip 0x32F8, n6 ->
  n7 -> n13/n14, effect 0x235C) and 0x105C's end (n98 -> n3: 0x71B with success) wins. Video: 12:45 "GET IN THE DROPSHIP" with
  four icons on the terrace; 12:52 the players in the cabin; 12:57 MISSION COMPLETE over the lift-off. Tests
  `TestARetributionsDropshipLiftsOffWhenEveryPlayerIsAboard` (one of two aboard: no lift-off; both: 0xA18, the clip, the win);
  the route test now asserts 0xA18. The lift-off's outside camera is the client's (0x146E's clip; no server message names a
  camera): not wired separately.
- Item 2, the sniper. DATA, the bench over the map's own collision (OPENWATCH_GAME set): of the 18 sniper spots, 12 lost their
  sniper within 10 s (she walked toward the players or off to a cover point: spot 435 at 5.9 m ended 27 m away at -1.2), the
  "under the high ground" of the live report. Now she never walks, nudges or is unstuck (`archives.Perched`); once her arrival is
  over she grapples once to the farthest other sniper spot within 25 m with ground under it and a clear line (video 09:19-09:20,
  10:24, 11:28; INFERRED: where she aims it is the native AI's), except at a story spot (993 after her cut-scene). Her grapple
  graph is 0x142C (DATA: n39 STUStatescriptStateFindGrapple to #431 on button 35, beam 0x2260 n49, done 0x9F3 n58 -> her AI 0x1127 n97); the server
  moves her (found-not-wired: no grapple line is drawn). Test `TestARetributionSnipersStayOnTheirHighGround` (skips without the
  install). Laser, DATA: her rifle 0x1122 draws it (n74, client, effect 0x21E6) while #1590 > 0.1 (n100 -> n102 #14101) and not
  for 0.5 s after a shot (#14213, n77/n78); #1590 is the 2 s charge n53 (#9272 = 2, n49). On the bench the charge runs to 1 and
  fires every ~2 s once she has begun (no change); her first charge came 12 s after she was made (not explained). Her cut-scene
  path (T2) is round 29's test; no new live evidence.
- Item 3, the assassin. The bench: she hunts and pounces within ~1 s at Normal, Hard, Expert and Legendary, and over the map's
  collision from both breach balconies she reaches the player in 5-6 s. On Legendary the breach's entries 0x3530,
  0x3236 and 0x3536 ask her tags 0x567/0x568/0x569, whose two spots serve once a mission (INFERRED, round 25): the later entries
  bring none. Guard test `TestARetributionAssassinHuntsAtEveryDifficulty`. Blink (0x13C3 n11-n13) and wall-climb: not wired.
- Item 4, the Heavy Assault's charge and pin. DATA: 0x1408 n9 (STUStatescriptStateTrackSlamming; Reinhardt's 0x7D n9 is the same class) is the
  charge, which the server never moved; n134 tracks targets within 2 m (#597), n140 plays the hit, n158 launches the pin 0x1407
  on #536. Now while n9 is on the unit is carried at its target at 16 m/s (INFERRED) over the ground until within 1.5 m, a wall,
  #559 (n9's m_out_Slammed, set on the hit) or 2 s; the graph's own search then pins the player. Test
  `TestARetributionHeavyAssaultChargesAndPins`. Known: the carry (n27 on #562, the contact set STUStatescriptStateTargetEffect) is not modelled, so
  for about a second n158 begins again each tick (0x1407 launched again).
- Item 10, the door alarm. DATA: 0xF65 n0 takes 0x818 into n5 (1 s) holding #1926 (n6); a 0x818 during n5 is no new alarm. Now a
  door gets it 3 times, 1.5 s apart, and its units come 1 s after the last (INFERRED: retail's repeats). Test
  `TestARetributionsDoorAlarmRepeatsBeforeItOpens`.
- The title cards ("8 YEARS AGO", "VENICE, ITALY"; the user: they do not show in our build). Video frames (1024 px): 00:06
  "8 YEARS AGO" centred on black and 00:14 "VENICE, ITALY" lower left over the flyover, both in the game's title font with an
  orange underline, with the movie's "HOLD SPACE TO SKIP" and voters; 01:35-01:50 (the movie's end, the line-up) shows none.
  Searched (DATA): every asset the source lists (538,919: the enUS text and speech manifests and the root manifest, every
  stored type: strings, subtitles, STUs, screens, textures' headers, movies), raw, in UTF-8 and UTF-16, lower, upper and title
  case, for "years ago", "8 years", "venice, italy", "venice", "jahre": the hits are voice-line
  subtitles ("entering Venice airspace"), the event's and achievements' texts ("The Venice Incident") and a lore line ("five
  billion years ago"); no "8 YEARS AGO" or "VENICE, ITALY" in any form. The movie graph 0x13A6 shows two screens: 0x5F2
  (MoviePlayer; its data #13252 the movie) and 0x6B1 (FadeOpacity/FadeColor; #13515 transparent black), and holds 0x875, 0xA36
  (the skip panel 0x1194 n33 takes it), 0xE18 (no graph takes it) and 0x6AF; no graph takes 0x875/0xE18 to show a text. The movie
  file 0x0AD...149 is an "IVOM" wrapper (0x130 bytes, the audio 0x0D4...482C) round the Bink 2 stream; neither holds the words.
  Not found, not wired. INFERRED: the cards are the Bink's own frames (no decoder here reads Bink 2). To tell live: whether our
  clients show the monitor scene between the cards (00:07-00:12 of the video). The live log of D88D shows the movie graph begins
  as both clients loaded (stage 2, 0 s after), and 0x13A6 n23 skips the movie when STUConfigVarIsIsRunningInBatchMode is true (the server answers null).
- Not worked this round: items 5 (video placement of the six sections), 6 (every spawner over the map's collision), 7, 8, 9.

## Round 29

Base tree `44a1f2c990f4cb5cd06eaeeb16ef6d9754a3cc5f` (round 28). The coordinator's T1-T3 (live round 28, match D88D) first, then
items 1-13. Bench-proven unless marked; tests in `match/retribution_round29_test.go` unless named. The retail video
(Og1vJQyGdaM) was re-read from frames extracted locally at 1024 px (42 moments, 00:02-12:56) and score-bar crops at 1-3 fps
(04:50-05:00, 07:40-08:50, 09:40-11:00, 11:00-12:50), viewed here, not only a model's text.

The video is a **Hard** run, not Normal (DATA, the video): its kill scores are 15 a trooper (4,830 -> 4,845...) and its bonuses
750 and 1,500, so #176 = 1.5, which 0x1462 n143 gives #9948 = 1, the identifier 0x195F (0x100B n77); it ends on "Achievement
unlocked: Into the Shadows", the Hard achievement; its bar shows four stars and a lock (cap #8753 = 3 at 0x195F, 0x1462 n47).
Round 28's "3 stars at 6,357 on Normal" was a model's misreading: at 6,357 two stars are lit and the third ring is partly full.

- T3, the log that stopped (generic, `internal/logx`). DATA, the live folder: openwatch.log 2,001,020 bytes, no.1, and after
  22:43:49 only the launcher's lines (another process holds the same file). The rotation closed the file and renamed it; Windows
  refuses a rename while another process holds the file, and the error left the file closed, so every later line of the server
  was lost. Now a refused rename copies the file to.1 and empties it, and the file is always reopened. Test
  `logx.TestRotationGoesOnWhenTheRenameIsRefused`.
- T2, "the sniper didn't spawn in after the cinematic" (D88D). The log of D88D ends at 22:43:49 (T3), before director 1422: no
  live evidence. On the bench with round 28's code the archway sniper plays her cut-scene and is taken away, the fighting sniper
  is made at spot 993, her body is created on the player's client and not destroyed, and she stands on the balcony (y > 4) for
  10 s. Test `TestARetributionsSniperIsShownOnHerBalconyAfterHerCutScene`. Open: a live run with T3 in place.
- T1 and item 12, the red effect on idle troopers and the aim lines. DATA, the bench, every 0.1 s over burst cycles and with no
  target: the volley (0x102E state 23) and muzzle effect (state 24, 0x2189) are on only for a volley's 0.1-0.2 s; the fire
  button's state 3 is a listener, on whatever the button; no other state of 0x102E, 0xE62 (its regen effect 0x511 under n123:
  off), 0x1422 (melee effect 0xA2C, an action) or 0x143A (0x1B78 below half health, client-only; units stand at 200/200) stays
  on. The one effect left on between bursts is the beam n78 (0x2201 from the muzzle hard point 0x76), which the client draws
  while #350 < 10: each volley sets #350 to 0 and n15 chases it back at 1 a second, so the line stayed 10 s after every burst, for
  good on a unit firing every 1-2 s, and 10 s on a unit that lost its target. Retail frame 02:28 shows long red lines from the
  units that aim. Now a unit's #350 is held at 0 while it has a target and written 100 (n16's own value) when it has none
  (`aimLine`, INFERRED: the user's "a line whenever they aim at a player"). Test `TestARetributionTrooperAimLineFollowsItsTarget`.
  If a red burst is still on a unit with no target after this, it is none of the server's states.
- Item 1, the stars. DATA: #8650e = STUConfigVarGetCurrentGameModeScoreArray(#6751e) (0x1462 n53; also 0x14CD n0, 0x283 n92, 0xCC7 n74, 0xEB7 n14: the PvE
  modes share it), an array the client's n45 compares the chased score with (#8651 >= #8650[#39], up to the cap #8753).
  Searched: every asset of every type of the install (538,919 read, 8 bundles unreadable by the reader), raw, for the four
  difficulty identifiers 0x0D8...195E/195F/1960/26DF: only the UX id lookup 0x022...8D and the map entity chunks 0x79F, 0x8B4,
  0x8BE, 0xAFE (the AI profiles) hold them; the mode record 0x0C5 0x25 (m_masterVars: 0x2822 and 0x3460 only); the STU schema (no
  class with star or threshold fields but portrait frames); observed behavior: STUConfigVarGetCurrentGameModeScoreArray (its STU
  type is reflection-only) and no code reads its hash or type info but the reflection, so its evaluator is reached through the type at run time; round 28's search for tables of rising thresholds stands.
  So the thresholds are the video's (DATA, the video, Hard): the first star lights between 2,415 and 2,550, the second between
  4,917 and 5,117, the third between 9,990 and 10,035; the fourth's ring is 10% full at 10,500 and 30% at 11,505 (15,000,
  INFERRED), the fifth one step on (20,000, INFERRED), the same at every difficulty (INFERRED). The mode world answers
  STUConfigVarGetCurrentGameModeScoreArray with them (`modescript.StarsHost`, `archives.StarThresholds`). Test
  `TestARetributionStarThresholdsReachTheScoreGraph`.
- Item 2, the bonus banners. DATA: they are in the team score bar (frames 04:50-04:56: "OBJECTIVE BONUS! +750 PTS", then
  "SURVIVAL BONUS! +750 PTS", in place of "TEAM SCORE"). 0x1462 n104 ("OBJECTIVE BONUS! +%1$s pts", 0x8154, #14006e), n111 ("TIME
  BONUS!", 0x81E8, #13998e) and n119 ("SURVIVAL BONUS!", 0x81F8, #14001e = 500 less 250 a down) send the client-only 0x7CF to the
  mode entity, whose client-only n38 queues it and n35 shows it for 3 s; the text is formatted from #176, the bonus and #10011
  (their sync vars 0x0B0, 0x36B6, 0x271B). On the bench the breach runs n104 and n119, the mode entity records them for its RM
  items as it does the PvP countdown (0xFD3), and its frame carries #176, #10011, #14006e and #14001e. No change. Test
  `TestARetributionSurvivalBonusIsSentForTheScoreBar`.
- Item 3, the end screen's rows (corrected). DATA: the mission's end list (0x1272 n37/n40) is 0x27F (banner), 0x281 (poses),
  0x14CC (the leaderboard: 0x631, a `LeaderboardControl` bound to `Items`, presenter STUStatescriptStateUXEndOfMatchLeaderboard with view model STUStatescriptUXView,
  the same pair as the in-game board 0x1272 n33) and 0x14CD (the stars and score); no 0x283. 25800's fields match the client
  (menkai docs 10.3:, records at the ranked-summary system's, verified here in the decrypted
  dump), but of the 42 callers of the system's slot getter only MatchRecap_FillCards (called from, in
  the card view model's) and the vote read that list: the PvP cards step. Round 27's 25800 is gone; the
  board's numbers are the players' board stats (component 64, round 7). Test `TestARetributionEndScreenRowsAreTheBoardStats`
  (replaces `...EndScreenRowsAreSent`). Open: what the leaderboard's Items read for the other players (live round 26: headers,
  no rows).
- Item 4, the title cards. DATA: the opening movie 0x0AD...149 is a Bink 2 file (KB2j, 1920x1080, 30 fps, 97.33 s, one video
  stream, no subtitle or text track; ffmpeg 9 cannot decode Bink 2); neither "8 YEARS AGO" nor "VENICE, ITALY" is a string of
  the install. Frames 00:06 and 00:14 show each card with the movie's "HOLD SPACE TO SKIP" and its four voters (0x1194, held
  while the movie plays), the second over the movie's rendered flyover. So both are the movie's own frames (INFERRED, the only
  source left); the movie plays (round 5): no work. Order (frames): 00:00-00:05 the loading screen, 00:05-01:40 the movie with
  the cards in its first 16 s, 01:40-01:44 black with the skip panel, 01:44 the line-up; the server's order is the same.
- Item 5, the Blackwatch loading screen. DATA: frame 00:02 shows it (black, the Blackwatch logo, a BLACKWATCH panel with four
  silhouettes, the spinner). Searched: the map header 0x079...79F (m_loadingScreen 0x0C0...13E39, decoded here: the night Rialto
  picture of a PvP loading screen; m_loadingScreenFlag 0x13ED3: the Italian flag), the mode record 0x25, round 8's raw scan of
  every asset for 0x63F/0x6D7 ("Lobby_Loading_Retribution"), client reference for those GUIDs as constants and for their indexes
  beside the 0x09A type (none; the end screens 0x631/0x636/0x639, which graphs do name, are not constants either: screens are
  reached through data), and for "Lobby_Loading", "Loading_", "LoadingScreen" (none; "Retribution" only in the setting
  "SeenRetributionCinematics"). Not wired: no data read links the mission to 0x63F.
- Item 6, the office windows. DATA: the start 0x7A4 (-13.36 -1.25 -34.41); within 16 m the entity chunk 0x0DD0000B0000079F holds
  31 placeables, of which the breakable ones are the 1F2F/1F30 slots of `map_breakables_174.json.gz` at y 3.75-5.75 (580, 1112,
  1233, 1289, 1823, 2235, 2424, 2501 at x -4..0, z -32..-36; 637, 714, 1096, 1142, 1745, 2450, 2877 at y 4.77), each `client` (the
  client breaks it alone); none within 16 m carries a glass or destructible component at the office's height (y -1.25 to 3). The
  arched windows were not identified; not changed.
- Item 7, the extraction dropship. DATA: 0x146E (placeable 1802) is driven by 0x105C's phase state n116, which sends 0xA1A as it
  begins (n77: 0x146E n9 -> effect 0x22DE, the fly-in) and at its end 0xA18 if #13988e (n78 -> n79: 0x146E n6 -> #13043 = 0x32F8,
  the lift-off clip n13 -> n14, effect 0x235C); #13988e is set by "Get in the Dropship" 0x1457 n13 when its FindEntities n20
  (#375: living players inside the zone #11103, by the filter's condition) counts #10088, which also sends 0xA91 to them (0xF45
  n150 takes it). Video: 12:28 "DROPSHIP INCOMING" (0x1467's timer), 12:34 the ship over the restaurant, 12:45 "GET IN THE
  DROPSHIP" with four icons, 12:51-12:53 the four aboard, 12:55-13:01 the ramp shuts and an outside camera follows the lift-off,
  12:57 MISSION COMPLETE. Changed: FindEntities applies its filter's condition and the player bit of its required flags
  (generic, `nodes/findentities.go`). Bench (route test): 0xA1A is sent; 0xA18 is not: the server's own completion of the phase
  (a living player within Reach/3 sends 0x70D) ends it before 0x1457 counts, and with that completion left out the mission still
  ended without 0x1457 running (tried, reverted). Open: the lift-off and its camera.
- Item 8, the Heavy Assault's charge. DATA: the pin is 0x1407 (on the victim: #27 its pinner, a knock-back of 3 m, a stun, and
  0xFCF to the victim's client), launched by the charge graph 0x1408 n158; 0x1408 holds button 35, radii 2 and 3, timers 0.3,
  0.8 and 3 s. Video 12:07-12:09: a charge across the terrace that pins a player against a table. Not wired this round.
- Items 9, 10, 11: not worked this round (round 28's readings stand).
- Item 13, the heroes test. `TestTheEmbeddedSpecsHoldEveryGraphIDTheDriverUsedToHardCode` held that only the pilot graph 0x26A
  has the body-pose natives; since round 7 the incapacitation graph 0x125E has them too (specs.json default). The test now names
  both; `internal/game/heroes` passes.

The units' places against the video. Frames viewed (1024 px) against the spawns of the bench route walk (round 28) and the logs:

| video | the frame | our director / spot | match |
| --- | --- | --- | --- |
| 02:25-02:28 | breach room: troopers and an enforcer on the far side and upper level, red labels, long red aim lines | 618, ceiling rig 617 (30.7 m) and its doors | yes (rounds 27-28) |
| 03:01 | upper balcony door, red light, four troopers in the doorway | 618 balcony doors 162, 495, 1221, 1949, 2222 | yes |
| 03:14 | a door with a trooper squad coming through | 618 doors 261/493 | yes |
| 03:44-04:04 | a ground-floor door on a lit room, an enforcer coming out | 618 door 1458 | yes |
| 04:56 | the street after the breach: a trooper down the alley | 1422 street entry (tag 0x4CB) | yes |
| 05:09-05:13 | the archway, smoke, the sniper; then her on the balcony | 1422 spot 334 (cut) and 993 | yes (T2) |
| 05:45 | a gunship over the canal | 1105 0x38FC gunship drop | yes |
| 06:16 | a gunship with troopers over the bridge at the Teatro | 472 / 1668 | not checked |
| 06:41-06:47 | the assassin on a ledge above the plaza | 1606 spot | not checked |
| 07:15 | the Galleria square | 461 / 834 | not checked |
| 08:09-08:24 | the rotunda: a unit on its rope down from the oculus; an assassin on the upper ring | 834 rig 1810 | yes (round 27 ropes) |
| 08:56-09:19 | the terrace; a gunship; the sniper on the bridge parapet | 2195 entries | not checked |
| 12:08 | the heavy assault's charge pins a player against a table | 2195/2196 heavy | charge not wired (item 8) |
| 12:34-12:46 | the Orca over and beside the terrace, ramp open | 1802 / 0x146E | fly-in yes, lift-off no (item 7) |

"Not checked": the frame was viewed, but no mismatch was proven against our spot, and none was changed.

## Round 28

Base tree `2d7e707f9a04f02d4a547cba2b6a50b750ee2bad` (round 27). Live report of match FC88 (21:47-21:59, Normal, two players):
units stuck behind doors, zip-line units frozen, units on walls, the sniper under her perch, and the mission stalled. Built
(bench-proven unless marked; `match/retribution_round28_test.go`, code in `match/retribution28.go`):

- What stalled FC88 (P5), DATA from the log: director 1105's first entry 0x31ED brought a trooper at a street spot of tag 0x4CB
  (-65.6 3.4 -89.5), 35 m behind the players, at 21:52:50; the entry waited for it until a player went back and killed it at
  21:58:14 (5 min 24 s), then 0x38FC came. Also: each door 924/2183 round lost a trooper a second after it came ("Trooper killed
  Trooper" at 21:50:28, 21:50:32): round 27's 2.5 m door exit put it in the canal's kill volume.
- The arrival clips' root motion (P1, P2), DATA. The arrival's Anim state on the unit (0xE62 n63) is a root-motion state
  (m_dontRestartOnDependencyChange true, m_out_MainVelocity #681, m_out_haveMainMotion #13903; n66 holds #888e, the AI off, while it plays), as the spawn graph 0xF68's own
  are (n2/n41: #681, #10823; n22 moves the unit). The clips' root tracks (bone 1 of their 006 animations, read by the new
  local asset inspection into `data/retribution_arrival_roots_174.json`): the trooper's door clips 0x4F1/0x4F3/0x4F4 start 0.6-0.7 m behind
  the prop and end 2.4-3.4 m in front of it, 0.4-0.8 m to either side; the enforcer's 0x4E8 starts moving at 0.93 s and ends 3.9 m
  out; the boats' 0x555 3.7 m; the zip line's 0x569 2.1 m ahead; the drop landing 0x554 from 5.0 m up to 0.9; the dropship's 0x54C
  2.5 m down. So a prop's units now all come at the prop's own place (rounds 23-27 put them 1.5 m apart, the outer ones in the
  walls beside a door) and each follows its clip's root track tick by tick (`startRoot`, `stepRoot`), standing on the ground; at the
  end, over unsafe ground, it takes the first safe ground ahead (`quayOf`). Round 27's 2.5 m teleport is gone. INFERRED: that the
  client takes the entity's place as the root's, and the track's origin is the prop. The door shuts 3 s after its clip (0xF65 n20,
  n21); the units are out within 2 s. Test `TestARetributionsDoorUnitsWalkOutAlongTheirClipsRoot` (out 2 m and more, apart, before
  the door's n21; the walk advances each tick).
- Every arrival ends (P2): the arrival hold is the clip's length, at most 4 s (as before); a fall or slide now lands after 8 s
  whatever the ground. Test `TestARetributionsAFallAlwaysEnds`. On the bench the zip-line units' 0xE62 n63 ends and #888e drops
  with it; they then walk and fire (probe). The live freeze is INFERRED to be the clip's root not followed, now done.
- The 30 m ropes are the ceiling rigs' alone (P4): round 27 sent every dropping unit to the surface nearest 30 m below; a
  gunship's passengers (prop 0) now fall to the first ground under the hover again. Test `TestARetributionsSniperHoldsHerPerch`
  (a sniper at spot 993's height stands on the perch 10 s on). Live, FC88's street sniper came at 993 at 5.0 m (the spot's DATA).
- Units on walls (P3): a unit whose walk gains less than 0.3 m in 1.5 s steps back and to a random side for 0.8 s (`unitNudge`,
  INFERRED: the native steering is not in the data). Test `TestARetributionsAUnitAgainstAWallStepsAside`.
- Units that cannot reach the fight (P5): an entry's unit that has moved less than 2 m in 12 s, out of every player's 25 m, is
  moved to the map AI point (0x176 placeables, tag 0x508) in its director's fight area nearest the players, else the area's
  centre on the ground (`unstick`, INFERRED: retail's units reached the fight by the native paths). Test
  `TestARetributionsAUnitStuckOutOfTheFightIsBroughtIn`.
- The whole route (P5), bench: `TestARetributionsWholeRouteReachesTheExtraction` places the breach, then goes from each director's
  start to the next killing every unit as it lands: 618 (phase 1), 1422 (street troopers, the sniper's cut at 334, the sniper at
  993), 1105 (0x31ED, the gunship drop 0x38FC, 0x31EE), 472 (five zip-line spawners), 1668, 1606, 461 (the gallery door closed and
  opened), 834 (the rotunda's rope rig), phase 2 at the rendezvous, 410, 2195's hold (its 12 entries to 0x3541, gunships and
  boats among them), phase 3, 2196 (0x3615), phase 4 and the win at the extraction. Every director of the route starts and ends;
  gunship and boat units come.

Searched, not changed:
- The stars' thresholds (#8650e = STUConfigVarGetCurrentGameModeScoreArray(#6751e)): not in the 0C5/0C7/0C0 records, the 0B5 difficulty profiles (0x68, 0x6C,
  0x6E, 0x6D: AI numbers keyed by 0x196E..0x1D62, no list), the leaderboard 0x14CD (it reads them the same way, n0, and caps the
  stars by difficulty: n47/n9 #8753 = 2 Normal, 3 Hard, 4 Expert/Legendary, DATA). The decrypted client (58 MB) holds no table of
  five rising round thresholds (as i32 or f32) other than powers of two. Open: the native's lookup in code.
- The Assassin's blink (item 13), DATA: her behaviour graph 0x13C3 holds it: n11 (#13401e == 1 && #14465) begins n12, a
  STUStatescriptStateBlinkEffect (hard point 0x1), and n13 (STUStatescriptStateLaunchVelocity: #1002, #14467 a place, STUConfigVarGetEntityPosition, a transition);
  n121 casts 40 m (#431) and n123 draws it; n156 presses button 7. What sets #13401e/#14465 and what STUStatescriptStateLaunchVelocity moves are not
  read; the round 27 leap stands in for it. Wall-cling: no state of 0x1157/0x1158/0x1172/0x13C2/0x13C3 names it (her body also runs
  0x13B8 and 0x1460, not read).
- Not worked this round: the movie titles, the loading screen, the office windows, the extraction dropship's flight, the heavy
  assault's charge, the sniper's grapple and laser, 0x37DB, 0x34F1, 0x37F0/0x37F1, the score banner on screen, the end screen's
  format (round 27's readings stand).

## Round 27

Base tree `f49940800848f909cf358260d72822a8b34906a8` (round 26). Live report of round 26 (two players) and the round 26 list.
Built (bench-proven unless marked; `match/retribution_round27_test.go`, code in `match/retribution27.go`):

- Teammate card portraits (item A). The other player's possession (44/75, his hero) reaches each client (bench, both ways). A
  player's card is sent again `cardAgainTicks` after he enters the world so the team list redraws once the portraits load; in a
  mission that is in the line-up, before anyone has a hero, so the teammate's portrait (picked later) was never redrawn. A mission
  now sends the card again after each possession change (`missionCardAgain`). INFERRED (not live-checked) that the redraw draws
  it. Test `TestARetributionTeammateCardIsRedrawnWithHisHero`.
- Ceiling ropes (item B, item 1). DATA: the dropship rig's ropes are 30 m (0x22EF clip 0x0A0...4F43); the rigs 617 and 1810 hang
  at 30.7 m. A rope unit now slides down to the surface under it nearest the rope's end (`ropeEnd`: every surface down the
  column, not the first; the rotunda's glass dome was the first, live round 26) at 8 m/s (INFERRED from the video: 20 m in about
  2.5 s), the fall loop 0x553 playing, then its landing clip. Found on the way: a write of `mover.Position` alone is undone by
  the engine capsule's next move; the rope, the leap, the door exit and round 25's `IntroEnd` move now use `Mover.Relocate`.
  Test `TestARetributionsCeilingTroopersRideTheRopeThroughTheDomeToTheFloor`; round 25's `...DropshipTroopersRopeDown` passes.
- Zip lines (item 1). DATA: the 0x23D7 points stand in pairs, high (769, 1713 at 5.7 m) 1.5 m behind low (815, 823 at -0.04);
  0x569 starts the hips 5.98 m over the entity. A high point's unit now comes at its pair's low point, 1.2 m aside, and rides the
  clip down (INFERRED: the pairing by place). The clip root's 2.14 m forward is not applied. Test
  `TestARetributionsZipLineUnitsComeAtTheLowEnd`.
- End screen rows (item C). DATA: the leaderboard step of 0x1272's list (0x14CC presents 0x631, with 0x17E3, 0x17E4, 0xB46,
  0x17FD) has no graph that sends rows; 0x14CD's list is the team score (0x6E2 from 0x1462 n67: #8641, #14000, #13999, #8525). The
  client's ranked-summary card list is 25800 (ClientInStats, channel 4; menkai-pro-server-174 docs 10.3, MIT). At the mission's
  end every player is now sent 25800 with one record per player and board stat (0x25, 0x61D, 0x61C): hero, stat, player body,
  value, team, name (`sendMissionStats`). INFERRED that the Retribution leaderboard reads that list. Test
  `TestARetributionEndScreenRowsAreSent`.
- The Legendary assassin (item D). Live CA48 (Legendary): she came at a tag spot of 0x3530 (-87.8 5.8 -117.2, the breach's
  balcony) at 19:41:58 and stayed there 4 min 18 s until killed (the user's screenshot of 19:43:41: crouched by a pillar). No
  difficulty rule kept her out. She now leaps next to her target when she has gained nothing on him for 2 s (`leap`, INFERRED:
  her wall-cling, blink and climb are native). Test `TestARetributionAssassinLeapsWhenSheGainsNothing` (Normal and Legendary).
- Name labels and bars (item 14). DATA: every unit body runs 0xC18 (record 0x1D40...), whose n6 runs the bar graph 0D24 as a
  training bot's does; 0D24 n67 takes PlateForced 0xC3C into n68 (#8807), the first term of #17850 (n69). Each unit's 0D24 is now
  told PlateForced and each client that has its body gets its name in component 29 (`plateUnits`). INFERRED: retail holds them up
  for every unit (labels 20 m off, video 02:30). Test `TestARetributionUnitsShowTheirNameAndBar`.
- Doors and the alarm (items 2, 3, 16). DATA: the unit's spawn graph 0xF68 takes 0x817 {.466 prop,.465 group,.46C,.46D,.46E,
  .470 #10738,.471 #10739,.579,.570} and passes.465/.43F/.470/.471 to the prop in 0x7C8 (n7); 0xF65 n22 keeps the door open on
  #10738, n15 holds the alarm #1926 for #10739 s after the clip, n20/n21 shut it 3 s after; 0xF65's 0x818 entry (n0; 0x1CB7 sends
  it in the install) holds #1926 for 1 s (n5) before any clip. Now: the spawners carry `stay` (m_restrictToAISpawnRequests: 162, 495, 1221, 1949,
  2222) and `hold` (m_suppressOpenAndUnitSpawnsBotCountLimit: 261 5 s, 493 7 s, 1458 11 s), which 0x7C8 sends (INFERRED that the native node filled.470/.471
  with them); a door gets 0x818 when its round begins and its units come 1 s later; each door unit is put 2.5 m out along the
  spawner's facing when its clip ends (12 of the 16 door spawners the directors use face their fight area). Video (a viewing,
  `r27_video_doors.md`): one warning tone and a steady red light about 1 s before the doors slide open, units run 2-3 m
  past the threshold; no pulses. Test `TestARetributionsDoorWarnsThenItsUnitsComeOut`.
- Boat passengers (item 12). Live B969/CA48: "Trooper killed Trooper" a second after each boat came: one of the five
  lined up across the boat fell into the canal's kill volume. A boat unit over unsafe ground now comes at the first safe ground
  ahead of the boat within 8 m (`quayOf`, INFERRED). Test `TestARetributionsBoatPassengersStepOntoTheQuay`.
- Change Hero (item 10). Alive, the select opens and the pick switches anywhere (bench). A pick while down waited for a respawn
  a mission never gives; it now comes with the revive (INFERRED: retail's rule for a downed pick is not read; ruleset 0x8D sets
  no hero-switching value). Test `TestARetributionChangeHeroMidMission`.

Found, not changed:
- The "firework" and lasers (items 4, 18), DATA: on the bench the trooper's 0x102E n15 (#350's chase) runs on after button 20
  is released (it is not under n3), so #350 passes 10 ten seconds after each volley and the beam n78 goes off; the server does
  not re-trigger it. n78 is the client's (STUConfigVarGetEntityHealth is null on the server). The user's screenshot of 19:43:41 shows the
  Legendary assassin's red blade effects while she idled (the leap above). Retail frames (02:24-02:40, local, 1024 px) show long
  red lines from the troopers and red labels.
- Waves (item 5). The log after 19:43 holds CA48 alone (618 ran 0x3236 again at 19:46:20). In B969 (Normal) 1422 was done at
  19:36:04; the players' places after it (the casts, 19:36-19:37) reach z -78, short of 1105's start volume (centre -28.9 3.1
  -46.7, half 39.4 20 28): no step failed; the next director's start was not entered. The full-route bench walk was not rerun.
- Score (item 6). Bench after the breach: #14006e [500], #13998e [500] (time), #14001e [500] (no downs), #2499e 1650 (3 x 550); the
  user's screenshot (7:35 PM) shows TEAM SCORE 1,510 with them in it. 1462 n104/n111/n119 (0x7CF) are kept as the mode entity's
  plays for the banner (not live-proven). The stars: #8650e (1462 n53, synced by n182) is STUConfigVarGetCurrentGameModeScoreArray(#6751e), the difficulty's
  star thresholds, which the server answers null, so no star lights. Not in the 0C5/0C7 records; a raw scan of the install for
  the identifiers 0x195E/0x195F found only 0x022...8D (a UX id lookup) before it was stopped (types to 0x045). Open: the table is
  the client's.
- Title cards (items 7, 9). Video (a viewing, `r27_video_intro.md`): loading screen 00:00-00:05, "8 YEARS AGO" on black 00:05-00:07,
  a monitor scene, "VENICE, ITALY" lower left over the night flyover 00:13-00:16, the cinematic to 01:40, black, line-up 01:44.
  00:05 to 01:40 is the opening movie's 97.3 s (DATA), so both cards are in its first 16 s, before the 65 s skip. INFERRED: they
  are the movie's own frames (or its subtitle track); not changed.
- Loading screen (item 8): round 8's reading stands (0x63F/0x6D7 "Lobby_Loading_Retribution", referenced by no graph or asset).
- Office windows (item 11): the panes near the start are 1F2F/1F30 slots the client breaks alone (`client` in the table); the
  arched office windows were not identified among them. Not changed.
- Not worked this round: the extraction dropship, the heavy assault's charge and the sniper's grapple and laser, the
  kick clips, the gallery door 0x37DB, 0x34F1, 0x37F0/0x37F1.

## Round 26

Base tree `44c789a00623bb7364ef3716b343a21acfe0e7be` (round 25 and the line-up Change Hero fix). Live report of match CA48
(19:39-19:45, Legendary, two players): ziplines, doors, the alarm, the shooting, missing waves, the score bonuses, the title cards,
the loading screen, Change Hero, the office windows, then items 13-22 (the idle Assassin, health bars, the HUD in the cut-scenes,
the doors kicked open, the extraction dropship, the aim lasers, the wrong first frame of the sniper's cut, the teammate cards, the
cut-scene fades, On Fire). Built (bench-proven unless marked; `match/retribution_round26_test.go`):

- The units' AI by their own graphs (items 4, 13), DATA. The units' parent definitions (local asset inspection...1EBE`...) give the
  AI graphs: Trooper 0x102F/0x11E3, Sniper 0x1127/0x1138/0x1488, Heavy Assault 0x1150/0x1251, Assassin 0x1158/0x1172/0x13C2,
  Enforcer 0x13E9/0x13EA. Their body graphs read the AI controller's variables (STUConfigVarGetPrimaryPossessorEntity.id(n): the Assassin's pounce
  0x1157 n51 #536 = controller.#1650, 0x13C3 n58/n94, 0x1034 n50, 0x142C n88, 0x1436 n74), which no server answered: an AI body
  is now its own controller (`driver/asked.go`, generic) and the match keeps its target in #1650 (`archives.AITargetVar`;
  0x1158 n53 copies #1650e into #536). The Assassin is melee (her 0x993B1B10 (STUAITargetingComponent) fire control names no weapon, m_aimHardpoint null):
  0x1158 resets #12018 to 2.5 m (n21), its move n42 stops at it and n9 -> n12 holds button 36 within it, which 0x1157 takes into
  the pounce (0x8FE to the target, ModifyHealth on #536). She now hunts the nearest player (her 0x13C2 tracks targets: INFERRED
  that she knows where they are), runs at him round the walls (`aiRush`, the bots' ways from a 2 m grid) instead of walking to
  a cover point and crouching there (the live idle: round 22's cover posts were given to every unit), and pounces within 2.5 m.
  The Heavy Assault's 0x1150 holds button 31 (n41, held) while it faces its target (n42: dot > 0.5); round 4 tapped it 0.1 s at
  random. Mission units see 60 m (INFERRED). Tests `TestARetributionEveryUnitAttacksSoonAfterItsArrival` (each kind hurts a player
  15 m off; on the bench Trooper 2.4 s, Enforcer 2.0 s, Sniper 9.7 s, Heavy Assault 6.3 s, Assassin 1.0 s),
  `TestARetributionAssassinHuntsHerTargetAndPounces`, `TestARetributionHeavyAssaultHoldsItsButtonWhileItFacesItsTarget`.
  Not done: wall-cling, blink and climb (native AI moves; no graph of hers moves her), the Heavy Assault's ram charge timing (its
  button 35 stays a paced tap: 0x1150 n46's #9781 window is not read), the Sniper's grapple after a plain arrival.
- The Trooper's "firework" and the red lines (items 4, 18), DATA, not changed. 0x102E n79 (state 29, not client-only) switches on
  `STUConfigVarGetEntityHealth > 0 && #350 < 10` into n78, STUStatescriptStateBeamEffect: a beam effect 0x2201 from the muzzle hard point 0x76 to 3 m along that
  hard point's facing (STUConfigVarGetEntityHardPointPosition + 3 x STUConfigVarGetEntityHardPointZAxis). STUConfigVarGetEntityHealth is the health pool now (alive) and #350 counts up from 0
  after each burst (n15 chases it to 100 at 1/s; the bench: 0.05... 1.8 between bursts): the beam is the aim line drawn for 10 s
  after a burst, which the client evaluates itself. Units that fire every 1-2 s keep it on, retail's too. The muzzle effect 0x2189
  (n70) is on only for a volley's last 0.1 s (bench: state 24). Where the line points is the gun bone's facing in the client's
  animation of the unit (not read). A video model asked of 03:00-04:30 saw no laser on the troopers there.
- The specials' cut-scenes are their spots' 0x13FB (items 15, 19, 21), DATA (local asset inspection; schema 0x3690 #13968 false,
  0x3694 #13972 true, 0x369D #13981 3). Rounds 24-25 played the clip and held 0x9DB at the unit's coming, so the view cut to the
  camera before the clip reached the client (the split second down an alley) and the HUD stayed. The graph is now in
  `data/game_graphs_174.json.gz` (mapped from the install as the five Talon bodies were; MERGE-LEDGER) and runs on the unit, in
  its order: n23 waits #13981 (3 s) while n35 pauses the unit's AI; n22 holds 0x6D7 to everyone for 0.65 s with the game at half
  speed (n21, STUStatescriptStateScaleTime 0.5): the fade; then n13 finds the players (n2 -> #375), selects 0x13C (n38) and plays it (n1) holding
  0x9DB to them (n17) and 0x717 to everyone (n20: the mission HUD 0x1272's n4 takes it, as it does the movie's 0x13A6 n3 and
  0x100B's n224/n307); 0x6A2 (n37) and 0xA6D (n40) meanwhile; 0.9 x the clip later 0x6D7 again (n27, the fade back), 0.45 s after
  it 0x6B0 to the mode (n36: the arrival call, which the server no longer sends at such a unit's spawn) and a puppet's destroy
  (n30 -> n29). The server turns the players' camera (0xF45's slice, n110/n111) on when n17 holds 0x9DB and off with it
  (`stepIntro`), so the view changes only after the fade. The Heavy Assault's 0x13C (5.73 s in its set) is the clip the graph
  plays, not round 24's booster drop 0x586. INFERRED: that the n20 state's activity reaches the clients as the movie's does.
  Test `TestARetributionSpecialsCutSceneIsItsSpotsGraphInOrder` (replaces round 24's `...IntroIsItsOwnCutScene`).
- The teammate cards from the start (item 20). The cards came on at the first cut-scene, which launched 0xF45's slice on the
  bodies; the slice now runs on every mission body from its spawn (`startMissionCamera`; INFERRED that the client runs 0xF45's own
  parts once its instance is there; retail ran 0xF45 on the bodies all mission). Test
  `TestARetributionMissionBodiesRunTheCameraSliceFromTheStart`.
- No On Fire in a mission (item 22). No value of the mode record 0x25 or the rulesets 0x8D/0x9C turns it off (the server's meter
  is its own table, onfire), so a mission's combat runs without it: no award, no score, no decay, field 36 stays false. INFERRED
  from the retail screenshot. PvP unchanged. Test `TestARetributionHasNoOnFire`.
- The score (item 6), DATA, already running: a unit's death gives its body 0x3E, its 0x143A n23 -> n32 sends 0x865 to the mode,
  and 0x1462 n3 scores it by kind (#499: 10, 30, 80, 80, 250) into #10245e[phase], shown as #8641e = sum x #176 (1.1 at Normal);
  0x105C's phase states send 0x7B6 (n96-n98) and 0x1462 n93 computes the survival bonus (#14006e: 500 for the breach at Normal,
  #14022 = 500/1000/1500) and sends the client-only 0x7CF to the mode (n104) for its banner. Test
  `TestARetributionKillsAndTheBreachScoreTheTeam`. Not live-checked whether the banner shows: 0x7CF is a STUStatescriptActionSendClientOnlyGameMessage the server
  keeps for the clients (nodes.clientsMessage), unproven there.

Found, not changed (with where it was looked):
- Ziplines (item 1). The zip-line director 472 (one entry 0x31ED, spawners 823, 1713, 815, 769 of definition 0x23D7 and the door
  909) brings group 0x3593, whose trooper clip is 0x569 (0x79C's selector; animation 0x0A0...506C, 1.47 s): its hips (bone 2)
  start 5.98 m over the entity and end at 0.97, its root (bone 1) moves 2.14 m ahead. So the slide is the clip, played with the
  entity at the bottom: the low spawners (815, 823 at y -0.04) stand under the high ones (769, 1713 at 5.7). The ropes the user
  saw are the ceiling dropship's (0x22EF); its units fall by the mover with the fall loop 0x553 (0x13B4 holds no speed: its n10
  and n13 are STUStatescriptStateMovementMod flags), which reads as a drop. Not changed: no data gives a rope speed.
- Doors (items 2, 3, 16). 0xF65 (every arrival prop) takes 0x7C8 (n7: group.465, category.43F,.470 -> #10738,.471 ->
  #10739), plays the group's clip (n4) holding 0xAA0 to everyone for half of it (n47/n53), bursts the door open with a physics
  explosion after #10785 (n30: the prop's 0x2A21, 0.3 for doors), and holds #1926 (its code value 0x2B77, n12: the alarm light)
  under n5 (1 s at 0x818), n13 (the clip) and n15 (#10739 s), then closes it with 0x4F7 3 s after (n20/n21) unless #10738 (n44).
  The spawners' STUAIPvESpawnComponentInstanceData hold m_restrictToAISpawnRequests (1 on the breach's five balcony doors 162, 495, 1221, 1949, 2222) and m_suppressOpenAndUnitSpawnsBotCountLimit (5,
  7, 11 on 261, 493, 1458; -1 elsewhere): a bool and a time, likely #10738 and #10739 (INFERRED; the server sends them empty, as
  round 24 did). m_endLocationLS (STUAIPvESpawnEndPoint_Raycast {-10, 1} or STUAIPvESpawnEndPoint_Plane {up, ahead}) is not read. The alarm's repeats: no counter in
  0xF65 or 0xD32; a video model saw no countdown beeps there, only the red light bar before the doors slide open. Not changed.
- Missing waves (item 5). The live log of CA48 reached only the breach (director 618: 0x3236 side doors, 0x3530 boat 1456 and,
  Legendary, an assassin at a tag spot, 0x33C2, 0x3236 the ceiling dropship); no director past it ran in that match, so the log
  shows no step that failed. Not changed.
- Health bars and name labels (item 14). The units' bodies hold STUHealthComponent as a training bot's does (the Talon one adds
  m_lowHealthTransitionEffect 0x030...82) and STUFoleySetComponent (0x09E...85/87: a sound set, not a UI). The label and segmented bar retail draws look
  like the enemy nameplate a player entity's name gives; our units have no player entity (round 1 gave them one and none was
  drawn). Not changed.
- Title cards (items 7, 9). "VENICE, ITALY" and "8 YEARS AGO" are in no string of `reference/lists/strings.json` or
  `subtitles.json`: INFERRED that they are in the opening movie 0x0AD...149 itself. In CA48 both players voted to skip the movie
  65 s in.
- The loading screen (item 8), Change Hero mid-mission (item 10), the office windows (item 11: the panes near the start are
  0x1F2F/0x1F30 slots of `map_breakables_174.json.gz`, e.g. placeables 580, 1112, 1233, 1289, 2235, 2424, 2501 at x -4..0, y 3.7,
  z -32..-36 and 637, 1096, 1142, 1745, 1910, 2450, 2877 at y 4.8, z -27..-30; which is the middle one is not read), the
  extraction dropship (item 17) and round 25's open items (item 12): not worked this round.

## Round 25

Base tree `a139d7feda1df31dcd957f625245f29b7f4e0260` (round 24). Live report: "the sniper is supposed to spawn near the window so
that it can grapple to the higher ground, but for me it spawns in a corner next to the breaching point". Watched again (a video model,
targeted at placement: `r25_video_*.md` in the coordinator's scratchpad): the sniper comes out of a smoke column in front of an
archway with double doors, grapples up to her left, and fights from the doorway of a raised terrace over the street (05:06-05:21).
Built (bench-proven unless marked; `match/retribution_round25_test.go`):

- The specials are the map's, DATA. A spawn spot's unit is its entity definition's spawn group (003 STUAISmartObjectSpawnLocationComponent, local asset inspection
  0x04000000000020DD`...): 0x20D9 trooper 0x3157, 0x20DF enforcer 0x31FC, 0x20DD sniper 0x31FB, 0x20DB assassin 0x31FD, 0x20DC
  heavy assault 0x31FE, 0x20F4 gunship 0x320F, 0x2493 boat 0x3759. Rounds 23-24 took every spot for a trooper (the specials'
  groups 0x31FB/0x31FD/0x31FE are named by the spots' definitions, which no raw scan of the chunk sees), so the server placed five
  specials of its own (`archives.Specials`, the walkway sniper at -69.7 6.3 -112.7: the user's "corner by the breach"). They are
  gone: Rialto has 19 sniper, 14 assassin and 14 heavy assault spots, and the directors bring them. A point group's spot that is
  no spawn spot (group 1106 names placeable 699, a model of 0x2020) is left out.
- The cut-scenes are the spots', DATA. A spot's STUAISmartObjectSpawnLocationInstanceData lists the graphs its unit runs; three hold 0x13FB (the special's
  intro: the clip alias 0x13C, 0x9DB to the players, 0x6B0/0x9F1/0x9F2 to the mode): the sniper's 334 (-36.1 2.7 -100.3, the
  street past the breach), the assassin's 1818 (49.8 -0.5 -53.2, the plaza by the Teatro), the heavy assault's 89 (102.6 -1.5
  -21.0, the bridge). Only those play the cut (`introduce`, once a kind: INFERRED); round 24 played it at each kind's first coming.
- The street sniper, DATA. Spot 334's 0x13FB sets 0x3690 (#13968): after its clip (n28 waits 0.9 x the clip, n31 0.45 s) n36 sends
  0x6B0 and n30 -> n29 is DestroyEntity (STUStatescriptActionDestroyEntity) on the unit. She is a puppet: her clip 0x13C (006 0x0A0...52DE, bone 2 the
  hips) drops her from 11.3 m, then the grapple carries her 16.3 m to her left and 2.3 m up, which from 334 is 1.9 m short of the
  sniper spot 993 (-35.9 5.0 -82.1) at its height: the terrace doorway the video shows. The street director 1422's next entry
  0x323F (tag 0x4CF) brings the fighting sniper there. So: 1422 0x31ED (tag 0x4CB: the street's troopers) -> 0x3242 (tag 0x4A3:
  334's cut) -> 0x323F. Snipers hold where they come (their spots stand 4-9 m up: INFERRED). Test
  `TestARetributionsStreetSniperComesAtTheArchwayAndHoldsTheBalcony`.
- The assassin's clip (006 0x0A0...5068) leaves her 19.1 m ahead, 7.9 m right, 3.5 m up (the balustrade, video 06:42); the server
  moves her entity there when it ends (`archives.IntroEnd`, DATA from the clip; that the entity follows is INFERRED). The heavy
  assault's 0x586 ends where it began.
- Which spots a tag's entry takes (INFERRED; the native spawn node STUStatescriptStateRegisterSpawnRequest is the client): the spots in the director's
  fight area first (a tag names spots all over the map: 0x4CB the street's troopers, the plaza's assassins, the bridge's heavy
  assaults), and among them the story's specials (0x1433's 0x36CE, #14030e, which the specials' graphs read only without All
  Heroes: 0x142C n70, 0x1254 n18; set on 89, 334, 1818 and 993), then the window 0x32D9..0x32DA, then nearer ones; no spot past
  the farthest (round 24 fell back to a spot across the map: the terrace's 0x36A2 brought snipers at the breach's 705), no
  special's spot twice a mission, no spot twice a round, one special of an entry alive at a time.
- 0x128A's ends, DATA (local asset inspection; #n is schema identifier n: 0x3247 = #12871). The schema's defaults apply to the
  overrides an entry leaves out (rounds 23-24 read 0: the window 25..70, the longest 30, the shortest 4, every 5 s). An entry ends
  by n45 -> n57 (the longest over and #14603e, the mode's STUConfigVarGetNumAIBotEntities, at most 0x390E: the AI controllers the match holds,
  a dead unit's until it is taken away, INFERRED: KNOWN-GAPS gap-archives-ai-counts), n38 -> n39 (0x34FC and 0x3538: its units all dead (n19-n23, #12917), the spawns done, the shortest over), n35 -> n34
  (0x3538: done, at most 0x3544 alive), else n5 (the shortest over and, done,!0x34FC || all dead; not done, 0x34FC && all dead).
  n37 stops the spawns on 0x35D0 (all dead) or 0x390F (the longest). So the bridge's endless 0x31ED (0x34FC, 0x35D0) brings the
  heavy assault at 89 and ends when it dies (round 24's reading would have brought heavy assaults for good). Test
  `TestARetributionsBridgeHeavyAssaultComesOnceAndItsDeathEndsTheEntry`. An entry that tried to spawn and has nothing alive counts
  as all dead (INFERRED: else one with no place left would hold its director for good).
- Entries under a rule, DATA. An entry's STUAIFightConstraint_GameRuleSet source names flags 0x100B sets (n196 -> n197 on #10186e: n198
  STUStatescriptActionAddAISpawningPvERulesetIdentifier 0x294C without All Heroes, n199 0x27CA with it, n200 0x35F8 always); STUAIFightConstraint_Difficulty a difficulty window. Director
  1422 has a story 0x3242 (the cut-scene sniper) and three All Heroes ones; 1606 an All Heroes 0x31ED; 2195's 0x35A5 is Normal to
  Expert, its second Legendary. `archives.Entry.Runs`, `Director.Steps(mission)`. Test `TestARetributionEntryRunsUnderItsRule`.
- 0x9DC is the doors' message, DATA (round 23 read it as the specials' spawn). 0x128A sends it with an identifier at an entry's
  start (n26 -> n27 on 0x34EB) and end (n40 -> n51 -> n50 on 0x3791); 0xD32 takes it (n33: parameter 0x586 into #13540) and sets
  #8869 true on its 0x34E2 (#13538) or false on its 0x34E3 (#13539). The bridge director 461 closes the door to the gallery
  (placeable 454 at 116.2 -1.3 -21.0: 0x34E2 0x3792, 0x34E3 0x3797) as it begins (0x33C2's 0x3797) and its heavy assault's entry
  opens it when it ends (0x31ED's 0x3792): the video's gallery doors after the heavy assault (07:42 -> 08:04). 0x34F1 (the
  breach's 0x3530) names no door of the map (the entity chunk holds it only there). Test
  `TestARetributionsDirectorTellsTheGalleryDoor`.
- The vehicles' spots, DATA. A gunship spot runs 0x1412: its passengers by difficulty (0x36D9..0x36DC; schema default four
  troopers each; 0x352C shuffles each list) and its flight from waypoint 0x35D1 to 0x35D2 (route waypoints 0x122). The passengers
  now come at 0x35D2 (the hover: 1668's 1670 at 21.0 7.0 -68.4, 1606's 1672 at 51.1 6.2 -66.6, the terrace's 556 at 179.7 7.8
  -30.1...) and drop (the video: 8-12 m, no ropes, 05:45 and 09:52); round 24 made one unit at the gunship's spot, up to 20 m up
  and far from where it unloads. Gunship 892's Normal list is enforcer, sniper, trooper, trooper. A boat spot runs 0x13A8: its
  passengers (0x3730, default five troopers) get off at its 0x33C7 (the mooring). The players call them (0x9B5, 0x9B6: INFERRED).
- The drops, DATA. The ceiling dropship (0x22EF) is a rope rig: its clip 0x0A0...4F43 (4 s) lets six ropes (bones 0xB1B..0xB2A)
  fall 30 m from six points 2.4 m about it (0xB1A..0xB29: `archives.Rope`); its group's units come at those points, not side by
  side. The per-unit graph 0x13B4 (XML: n4 alias 0x553, n14/n8 0x554): while over 4.9 m above the ground (n3's ray, n6) the unit
  plays the fall loop 0x553; nearer, its group's landing clip (0x54C for the dropship groups). The fall is the mover's, as before.
  Test `TestARetributionsDropshipTroopersRopeDown` (on a flat floor: the bench has no map collision).
- A unit keeps its place's facing through its arrival (the spawner's or spot's rotation; round 24 turned it to the players).

The order this gives on the bench (a player walked along the street, Story Normal, units killed as they came): the breach's side
doors, boat, ceiling ropes, boat, doors; past the breach 1422 (street troopers, the sniper's cut at 334, the sniper at 993), 1105
(doors 261, gunship 892's drop with a sniper), 472 (zip lines), 1668 (gunship drops 1670 and 1672: 05:45, 06:15), 1606 (the
assassin's cut at 1818: 06:40; doors 695), 461 (the gallery door shut; the heavy assault's cut at 89: 07:13; then the door opens),
834 (the rotunda's ceiling ropes at 1810, 08:09; the assassin at 1744 on the upper ledge, 08:24), 410, then the terrace 2195
(gunship drops, the sniper at 1332, side doors, boats, the assassin at 1695 (the video's 11:29 leap over the ivy wall),...).

Still open, with where it was looked:
- The snipers' grapple after a plain arrival (video 10:24, 11:28): the Sniper's AI graph 0x1127 reads 0x36F7 (#14071, set on 11
  sniper spots) before n85; the server taps her buttons 15/16 at its own pace (round 4). Not read further.
- The boats' passengers come at the mooring waypoint at the water line (-3.5); where they step onto the quay (the boat clips
  0x4F1/0x4F3/0x4F4 of the 0x22E8 props) is not modelled for the boat spots. The gunship/boat vehicles themselves are not made.
- The gallery's second door (placeable 2726, 0xD32, 0x34E2 0x37DB): no director entry or graph of the 1,587 sends 0x37DB (one
  unrelated.00D in 0x2F27).
- The native spawn node's own choice (STUStatescriptStateRegisterSpawnRequest: m_spawnPostFillDelayMin/m_spawnPostFillDelayMax = 0x37F0/0x37F1, m_spawnDelayMax/m_spawnDelayMin, m_restrictSpawningAreas =
  0x3576 the entry's UUIDs (0x3503), m_spawnedEntities #14431): what they weigh is not read; the spot rules above are the server's.
- 13FB's 0x369D and 0x3694 and 0x1433's 0x38CD (#14541e) are not read. STUConfigVarGetNumAIBotEntities (#14603e) is answered (INFERRED:
  KNOWN-GAPS gap-archives-ai-counts).

## Round 24

Base tree `78695d751f4e526ba6234bb50713b0c2793a4826` (round 23 and the Change Hero fix). Worked against a video model's second pass of the
retail video (01:40 to the end). Built (bench-proven unless marked; `match/retribution_round24_test.go`):

- Arrival clips, DATA (notes item 1; round 23's open "arrival animation names"). They are in the blend sets, not the graphs:
  every unit's and arrival prop's blend set has selectors m_metadataItems (STUAnimBlendTree_CompiledMetadata: keys m_categoryIds = [spawn group,
  identifier 0x2994], values m_packedCategoryData = [0, slot], result alias m_animAliasGUID, and the clip's game-data ids m_rangeIds). Read
  with local asset inspection of the sets: the Trooper's 0x79C (24 groups), the Enforcer's 0x8A3, the doors' 0x871 (definition
  0x23ED), the boats' 0x882 (0x22E8), the dropships' 0x883 (0x22EF), the side doors' 0x887 (0x2314), 0x8A0 (0x23D7). E.g. a
  dropship group (0x3721, 0x3720, 0x33DE) gives the trooper and enforcer 0x54C (1.03 s, the rope) and the dropship 0x4F1; a
  boat group (0x33EE) gives the troopers 0x4F1/0x4F3/0x4F4 by slot and the boat 0x55B; a door 0x4E8 or 0x4F3/0x4F4.
  The link: the graphs' anim choice STUStatescriptActionFindAnimation (local asset inspection, its outputs
  remote-synced, so the server runs it) takes a request (STUStatescriptActionFindAnimation_SearchMode_AnimAlias {m_optionalMetadataHintId identifier, m_animAlias} in 0xE62 n62 and
  0xF68 n8; STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance {m_performanceID identifier...} in 0xF65 n8) and writes the alias #9687 that the Anim state plays
  (0xE62 n63, 0xF65 n4, 0xF68 n2). 0xF68 (the spawn table's m_defaultBodySpawnPerformanceGraph) resolves the unit's clip with the group (.465 -> #10633)
  and sends the spawner prop 0x7C8 with the group (n7 -> #10632), which 0xF65 n7 resolves against the prop's set.
  Built: `tools/extract_retribution_encounter.py` now also writes `arrivals` (owner -> group -> selectors) into
  `data/retribution_encounter_174.json` (the rest of the file is byte-equal); `archives.Encounter.Clip`; the node STUStatescriptActionFindAnimation
  (`script/nodes/animselect.go`, generic: an identifier is answered by `Component.Aliases`, else the alias asked passes);
  `match.arrive`: each unit of a wave gets 0x7C8 on its body (0xE62 n64: alias.0A3, loop.43E, length.5A5) with its group's
  n-th clip, and the group's first unit sends the spawner prop 0x7C8 with the group (.465). The 39 arrival props (0xF65, Rialto
  night only) now run on the server as shown objects (`match/objects.go` arrivalKinds) and stay solid. A unit holds still (and can
  be hurt) for its clip. INFERRED: the n-th unit takes the n-th selector (the slot values 535..550 are identifiers whose meaning is
  not read; a prop's are all 536), the server sending 0x7C8 as 0xF68 did, the clients drawing the synced Anim states (the shown
  objects' path, live-proven for the line-up actors). Not live-checked. The units still appear at the prop's place (a dropship's at
  its height, 30 m up: the per-unit graph 0x13B4, a ray down and the fall loop 0x553/landing 0x554, is not in the shipped graphs).
- Specials' cut-scenes, DATA (item 2). The intro is the special's own arrival clip whose camera bone 0x7D the animation moves off
  the body (the 006 animations read with `tools/extract_idle_poses.py`'s parser): the Sniper's 0x13C (0x0A0...52DE, 5.03 s, bone
  0x7D from 7.8 m to 1.4 m in front: "dollies back through an archway"), the Assassin's 0x13C (0x0A0...5068, 4.53 s, about 20 m
  off and 4.4 m up: the overhead shot), the Heavy Assault's 0x586 (0x0A0...52AE, 3.13 s, 1.9 to 4.3 m: the booster drop). Their
  other clips keep the bone on the body (the Sniper's 0x552, 2.5 s; every trooper clip). The sets select them for the groups
  0x2E85 (Sniper: 0x552 and 0x13C; Assassin: 0x13C) and 0x2EC8 (Heavy Assault: 0x586); the Assassin's plain arrival is 0x2953
  (0x50C, 0.5 s). Built (`match/unitintro.go` introCut): a special's first coming plays its clip on its body (0xE62's 0x7C8) and
  round 22's slice of 0xF45 (Entry n109: 0x9DB with 0x5C = the unit -> the AnimatedCamera n111 on the unit's bones 0x7D/0x5F0)
  on each mission player's body for the clip's length, the unit held unhurt. Round 22 failed live because no clip played (the view
  sat on the idle camera bone); round 23's server camera stays only for a special without a clip. INFERRED: that the client's
  camera rides the clip (not live-checked). Later specials arrive with their plain clip (`archives.Specials` Group).
- Wave calls, DATA ids + INFERRED trigger (item 4). The callouts are stimuli every story hero's set holds, named by the lines'
  own labels (STUVoiceLine m_wavFileName, read from Reyes' 0x19F): 0x9B5 "BlckDrDrpshp-Spwn" (dropship), 0x9B6 "BlckDrBt-Spwn" (boat,
  "They have a boat!"), 0x9B7 "BlckDrClng-Spwn" (ceiling, "They're coming from the ceiling!"), 0x9B8 window, 0x9B9 door, 0x92D
  generic warning; 0x9B0 "TlnSnpr-Klld", 0x9B1 "TlnAssssn-Klld", 0x9B3 "TlnBrt-Klld" (the kills: "Sniper eliminated", "Assassin
  down", "Heavy assault down"), 0x9A5 the sniper targeting a teammate, 0x9AA the assassin pinning one, 0x9B4 the heavy's weak
  point, 0x955/0x952 the sniper's/assassin's spawn, 0x927/0x929/0x92A/0x92B enemy seen, 0xA26 "EnmySn-Drctnl". Their graphs: the
  specials' bodies 0x142C (0x955, 0x9A6, 0x9B0), 0x1460 (0x952, 0x9AC, 0x9B1), 0x1254 (0x92B, 0x9B2, 0x9B3, 0x9B4), 0x1177 (pin:
  0x9AA, 0x9AB), 0x1122 (0x9A5), 0xF65 (0x92D), 0x11E0/0x1547 (0x9B5), 0x13A8 (0x9B6); 0x9B7, 0x9B8, 0x9B9, 0xA23, 0xA24, 0xA26
  are in no graph of the 1,587. The kill calls already play (bench: 0x9B0, 0x9B1, 0x9B3 said by the player on the kills). Built:
  a wave at a spawner has the nearest living player say the prop's call once in 20 s (`archives.Callout`: dropship 0x9B5, the
  breach's dropship 0x9B7, boat 0x9B6, doors 0x9B9, 0x23D7 0x9B8; which prop calls which is INFERRED). The pilot's radio lines
  (set 0x1A7: 0x96A, 0x96C, 0x96D, 0x96E, 0x96F, 0x969, 0x970, 0x971, 0xA05, 0xA19, 0xA1A, 0xA1D) are 0x105C's (round 21).
- Health per difficulty, DATA (item 7). Every Talon body runs 0x143A: n20 switches on the unit's own difficulty (STUConfigVarGetAIDifficultyGUID,
  null on the server) and falls back to n1 (#9948e = the mode's index); n2 switches on the body's definition (STUConfigVarGetEntityDefinition:
  0x1EBB, 0x1EBD, 0x1E7D, 0x2279, 0x1D40, 0x1FDA) into HealthPool states whose amounts are lists by #9948 (the Heavy Assault's
  2000/3000/5000/7000...). The states ran on the server but a body's world takes no pool of its graphs, so every unit had 200.
  Now the server adds the active pools of 0x143A at the spawn (`match.unitPools`): Normal Heavy Assault 2200, Sniper 200;
  Legendary Heavy Assault 7200, Sniper 300 + 400 shields, Assassin 600 + 300, Enforcer 450 + 200 shields; Troopers 200 at every
  difficulty. INFERRED: that the pools add to the body's own.

Found, checked, already the data's (not changed this round): the survival bonus is 0x1462's ("SURVIVAL BONUS! +%1$s pts",
string 0x81F8; n93 on 0x7B6 with the phase index, max(0, #14190 - downs x 250)), 0x7B6 named in 0x105C's phase steps' schema
(STUConfigVarGraphWithOverrides); PINNED is the Heavy Assault's charge graph 0x1407 (strings 0x7EEB/0x7EEC); BEING REVIVED BY / RESURRECTED BY are
0x125B/0x125E/0xEC6 (round 5); the board's three columns round 7's; Mission Complete / Reward earned (strings 0x12DB, 0x46F8,
0x5EE2, 0x52C3) and STARTING IN (0x8251), HOLD %1$s TO SKIP (0x5BD9) are named by no graph of the 1,587 (client screens).

Still open, with where it was looked:
- Where the specials come: the director entries' 0x9DC with 0x34F1/0x3797/0x3792 (round 23) has no taker in any graph (XML grep,
  0x9DC: only 0xD32 and 0x128A); the groups 0x2E85/0x2EC8/0x2953 are named by no spawner slot, point group or director of the map's
  entity chunk (rchunk) and, in a raw scan of the install's assets, only by the blend sets and the identifier list 022 0x8D (the
  raw scan cannot see GUIDs inside STU fields, which are stored hashed: not exhaustive). The places stay the server's.
- The per-unit graph 0x13B4 (dropship drop: ray down, fall loop 0x553, landing 0x554) and 0x11E0/0x1547/0x13A8 are not run on the
  units/props; the 0x7C8 params.470/.471 (#10738/#10739) are sent empty.
- The selectors' slot values (0x2994 = 535..550) and m_packedRangeData are not read; STUStatescriptActionFindAnimation's other outputs (positions #10819,
  #10776, the game data 0x2A0A/0x2A0B/0x3542/0x2A21) are left unset.
- The unit abilities (laser charge, blink, pin, minigun spin-up, ram charge): their graphs (0x1122, 0x1177, 0x1407/0x1408) run on the
  bodies on the AI's presses (round 4); when the native AI pressed them is not read. Not changed.
- The loading screen 0x63F/0x6D7, the skip panel (0x1194) and the ending's screens: unchanged from rounds 8-9.

## Round 23

Base tree `a38bca2c33861519fcd2fffa2ca3a2cd58f27e60` (the staged round-22 tree). Built (bench-proven unless marked;
`match/retribution_round23_test.go`):

- The encounter script, DATA (item 4). It is in Rialto's own entity chunk, beside the spawners round 22 found:
  - 11 directors: placeables of definition 0x2012 with instance data STUECAIEncounterInstanceData. Each names two areas of the map's area chunk
    0x0DD0000A0000079F (m_triggerArea a start volume, m_encounterArea the fight's; local asset inspection now dumps the area chunk), graph 0x1289
    (the director: on 0xA57, which 0x14D5 holds to everyone and 0x100B plays at p226/p297, it runs entries in the order of its
    0x3383 override), graph 0x128A per entry (STUAIEncounterFight: its overrides are the entry's numbers), and a disabling graph that
    sets #12899e when one of 0x105C's phase messages ends (0x1295: 0x9E3 the breach; 0x129C: 0x9E4 the rendezvous; 0x1297: 0x9E5
    the hold; 0x1452: 0xA07 the dropship). 0x105C's phase states 113-116 hold 0x9E3-0x9E6 (and n49 0xA07): that is the phase link.
  - An entry's sources (m_constraints): spawner props by UUID (m_blackDoorSubset), with the groups allowed there (m_requiredBlackDoors), and
    spawn-point groups by tag (m_requiredObjects, m_bonusObjects with a difficulty window). A point group is a placeable of 0x20D8
    (STUAISmartObjectInstanceData, 66 of them: tags m_objectLevelTargetTags, spots m_connectedEntityRefs -> placeables of 0x20DC/0x20DD/0x20F4/0x20DB/0x2493/0x20D9/0x20DF
    running 0x121D; a spot's graphs may name unit kinds by 06B type, which 0D6 m_roster maps to the kinds).
  - The spawners' STUAIPvESpawnComponentInstanceData: m_atLeastDifficulty/m_atMostDifficulty the difficulty window (Normal 0x195E.. Legendary 0x1960; spawner 574
    serves Expert up only), slots m_spawnHarnesses -> a spawn group each. The groups (0D6 m_spawnPerformances) give the units and delays; the
    dropship's 0x3721/0x3720/0x33DE units run 0x13B4 (a ray down, fall loop 0x553, landing 0x554).
  - 0x128A's overrides, by the node that reads them (local asset inspection): 0x3247 its longest wait (n3), 0x3248 its
    shortest (n7), 0x3174/0x3191 the spawn budgets (n4, m_finishAfterSpawnOverCost/m_requestedSpawnCost; 9999/99999 = endless), 0x3171 the wait between
    spawns (n2: +1.01 s), 0x3544 the living units it ends at (n34/n39), 0x33C1 its first wait (n25), 0x352B the entry after it
    (1289 n32), 0x278A its line (n41, the pool #14247e), 0x378D its message to the game mode (n65), 0x32D9/0x32DA the spawns'
    distance window. Their meaning past where the graph puts them is INFERRED (the spawn node STUStatescriptStateRegisterSpawnRequest is native).
  - Examples: the breach director (placeable 618, 0x1295) runs 0x3236 (side doors 82/1852, then 0x3530 at boat 1456 with an
    Expert-up tag source), 0x33C2 (the PA line 0x964 and 0xA5F to 0xF43), 0x3236 (the ceiling dropship 617, group 0x3721: five
    troopers and an enforcer roping down), 0x3731 (0x965, 0xA60), 0x3236 (boat 1128, then 0x3536 at doors 924/2183), 0x3541:
    about 24 units with 4 enforcers, as the video's 18-22 troopers and 4 enforcers. The terrace director (2195, 0x1297) runs the
    pilot's 0x96A/0x96B/0x96C entries between endless waves from the boats 729/1504, side doors 1171/1611/1983 and its point
    groups, ending with 0x3541 (the pilot's 0xA19 and 0xA4A). The final director (2196, 0xA07) is endless (0x3615 -> 0x3983).
  - Built: `tools/extract_retribution_encounter.py` (from three local asset inspection dumps) writes `data/retribution_encounter_174.json`
    (40 groups, 39 spawners, 66 point groups, 11 directors); `archives.LoadEncounter` reads it and `match/encounter.go` plays it.
    A director starts when a living player is in its start or fight area during its phase, and runs its steps (0x3383's k-th
    naming of an identifier is the k-th entry of it: INFERRED from 618's three 0x3236), each entry with its chain. An entry spawns
    at its sources (all at once without a budget; else one place every 0x3171+1.01 s while under both budgets) and ends by its
    waits and living count. A done director sends its 0x35C6 message (0x9FC/0x9FD/0x9FF/0xA3E, which 0x105C turns into the
    area-clear lines) and 0xA14 to the mode. The hold phase is survived when the terrace director begins its last step (its 0xA19
    landing call); the rendezvous when a player is at its zone. INFERRED: which spawner or spot the native spawn node picks, the
    slot by turn, units side by side at a spawner, the start test (STUStatescriptStateSwitch's five conditions are not read).
  - Tests `TestRetributionsEncounterDataIsTheMapsScript`, `TestARetributionsBreachUnitsComeAtItsDirectorsSpawners` (units at the
    breach director's spawners only; no other director runs in the breach), `TestRetributionsWavesKeepComingUntilTheBreach`.
- Enforcers fire (item 2). Their shotgun 0x13EB waits at n1 on STUConfigVarIsEntityPlayerControlled (no fields: the AI's fire request; live log "graph
  13EB node 1 reads STUConfigVarIsEntityPlayerControlled: no answer"), then charges n11 (#1590 to 1 at #9272 = 1/s) before the 25-pellet volley n24, and
  its pellet damage n29 is STUConfigVarGetArrayValue, a list element ([2 4 6 8][#9948]), which read null. Now an AI body answers STUConfigVarIsEntityPlayerControlled
  with its fire button (`driver.BodyWorld.Buttons`), the list element is evaluated (`expr/configvar.go`, generic), and an
  Enforcer's burst lasts its charge (`archives.Burst`). #9948 (the difficulty's index; 0x100B n77 sets it on the mode entity)
  is read as the unit's own instance variable, which no graph sets: the server seeds it on the unit's body graphs (INFERRED). A
  list whose index reads null stays null (0xE45's health bonus [50 100 150 150][#9948] on definitions outside a mission: the
  entities test caught it adding 50). Test `TestARetributionEnforcerFiresItsShotgun`; `TestRetributionsUnitsAimAtThePlayerAndHurtHim`
  now runs 9.6 s (the bursts).
- Troopers fire in bursts and hold their cover (item 1). The rifle 0x102E volley holds 999 shots at 20/s while the button is
  held, so the AI's held fire was a muzzle flash that never stopped; units now fire unitBurst (0.4-0.8 s) then pause unitPause
  (0.6-1.2 s) (INFERRED from the video). The stagger: at its AI point (round 22's cover) a unit strafed off it and walked back the
  next tick; it now holds still there. Test `TestARetributionTrooperFiresInBursts`.
- Intro camera (item 3). Round 22 played 0xF45's AnimatedCamera on the unit's bones 0x7D/0x5F0, which only the intro clip of
  the AI behaviour 0x147B plays (STUStatescriptStateAIBehavior, identifier 0x2575, native: no graph or record names its clip) moves, so the view
  sat at the unit's own camera bone ("the player turned into the bot"). Now the cut is a server camera (a view entity 4.5 m in
  front of the unit, looking at it) that each player's entity views through 44 field 2 while fields 1 and 3 keep his body; after
  3 s the view goes back and the camera is destroyed (`match/unitintro.go`; framing INFERRED, not live-checked). Test
  `TestARetributionSpecialsFirstSpawnPlaysItsIntroCamera`.
- Line-up push-in (the coordinator's correction). 0x297B (288A state 8) holds 0xA31 (n1, bit 0) and, while the select is open,
  runs n2 (bit 1) and the listener n3 for 0xA47 (state 2, bit 2), which begins n4 (state 3, bit 3) holding 0xA30 to everyone;
  the staged camera 0x14A0's client-only n6 takes it (state 5 -> n8 #14135 = 2, which n5 maps). n3/n4 are not client-only, so
  the client runs them as the controller frame says. The frame now has n3 on with the select and n4 on while 0x100B holds 0xA47
  (`heroselect.FrameOptions.Outro`, `lineupPushIn`; the controller frame is sent again when it turns on). The server's view move
  of rounds 13-22 stays only behind OW174_LINEUP_SERVER_VIEW. Tests `TestARetributionLineupPushInIsTheStagedCamerasOwn`,
  `TestTheMissionControllerFrameReadsBack`.
- Tools: local asset inspection dumps a map's entity chunk (placeables with uuids and instance data) and area chunk; local asset inspection
  maps a graph the shipped data lacks (0x128A, 0x1289, 0x129C, 0x11A0, 0x13B4) from the install.

Found, link missing (for the next round):

- Specials: no spawner slot names a group of a sniper, assassin or heavy assault (0x2E85, 0x31FB, 0x35C4, 0x31FD, 0x35C3,
  0x31FE, 0x2EC8), and one spot (892, 0x20F4) alone names the sniper's kind. Entries holding 0x34EB/0x3791 send 0x9DC with an
  identifier through STUStatescriptActionBroadcastGameMessage at their start or end (0x34F1 in the breach's 0x3530: the video's heavy assault at 04:06;
  0x3797/0x3792 at the bridge director 461, with the line 0xA1E): no graph takes 0x9DC with them, the client's native spawner
  did. The server keeps five specials of its own (`archives.Specials`, INFERRED from the video) until that link is read.
- Arrival animations: 0x128A's spawn node sends 0x817 to each unit (F68's entry:.466 the spawner -> #10632,.465 #10633,.46C the
  alias #10161,.570 #10162...), and F68 sends 0x7C8 to the spawner prop (F65 plays it); the alias values come from the native
  spawn node and are in no graph or record read. Not built: units appear at the prop (dropship units fall from it).
- STUStatescriptStateSwitch (1289 n8, five STUStatescriptOutputPlugCaseSubgraph conditions on #59) is the director's start test; read here as "a player in its areas".
- The 168 route waypoints and 10 AI hint volumes (definition 0xCCB, STUECAIHintVolumeInstanceData: m_primaryAxis 2, m_validTeams [0,1])
  are dumped now (local asset inspection), not used.

Not done this round (item 5 beyond the above): HUD banners, 4-hero banner, landing bar, [n/4] counter, breach ring, unit
abilities beyond the presses, health per difficulty, the ending (dropship, MISSION COMPLETE, loot box, achievement, epilogue),
the loading screen, the skip panel. Not live-checked: everything of this round.

## Round 22

Built (bench-proven unless marked; `match/retribution_round22_test.go`):

- Talon shots shown. The units' volleys ran on the server only: a unit's rifle (0x102E n60, sync SHOTS_AND_PROJECTILES,
  hitscan) has no client of its own to report it, and only a ShotsOnly volley's record was sent. Now a hero bot (an AI player,
  a mission unit) is a server shooter (`Player.ServerShooter`, `HoldVolleys`, as a training bot's gun): every hitscan shot of
  it goes to the clients that have its body as a shot record (`combat.shoot` -> `ShotSeen`), its projectile volleys as server
  projectiles. Test `TestARetributionUnitsShotsReachTheClient`. INFERRED that the client draws the record (the training bots'
  path, live-proven for their projectiles; a record without ids is the ShotsOnly path's, "unverified" there too).
- Difficulty profiles read (1c), DATA. The reader wrote every hash map as `{"$": "map"}`: an AI difficulty profile (0B5
  0x68..., root STUAITuning) keeps all its values in one (m_valMap: STUAITuningValue {m_identifier, m_val}, parent
  m_parentTuning = 0x0B5...1, 31 shared values). local asset inspection now writes the entries (`graphmap.Mapper.Maps`; the data files
  are unchanged). Per unit (parent definition m_difficultyProfiles: Normal 0x195E, Hard 0x195F, Expert 0x26DF, Legendary
  0x1960) the values that change are damages: 0x1961 (the Trooper's rifle hit 1.6 / 4 / 6 / 10, Sniper 40 / 100 / 150 / 200,
  Heavy 1.65 / 5 / 7.5 / 10, Assassin 24.75 / 75 / 112.5 / 150, Enforcer 1.32 / 4 / 6 / 10), 0x1962, 0x1D62, 0x1C96, 0x2046,
  0x356A (`archives/profiles.go`). The units' graphs read them through STUConfigVarGetAITuningValue (the AI's difficulty value, default
  m_defaultValue) behind STUConfigVarIsEntityAIBot (is the controller an AI): 0x102E n56 `#476 = AI? value(0x1961): 20`. Neither was answered
  for a unit, so every rifle hit 20 (x20 shots a second) at every difficulty: the "never miss". Now a unit's body world carries
  its profile (`BodyWorld.AIValues`), D3EB8D87 answers true for it and 4049CF77 its value (`driver/asked.go`, `expr/asked.go`).
  Bench: 3 troopers 8 m off took 220 of 250 health in 4.8 s before, 14 now (Normal). Test
  `TestARetributionTroopersRifleHitsByItsDifficultyProfile` (1.6 Normal, 10 Legendary). The aim error stays the AI's own
  (`aiSkills`: Normal 6 degrees, re-drawn every 0.25 s; about one shot in three hit at 8 m on the bench). The 23 values every
  profile shares (0x196E..0x1985 in threes: 6, 2, 10, 6, 1, 25, 90; 0x1CD0..0x1D37) no graph reads: the native AI's (INFERRED:
  aim/perception; their meaning is not read).
- Cover (1b), DATA + INFERRED. The behaviour graph 0x13C3 n64 (STUStatescriptActionFindEntities) takes the 3 nearest AI points tagged 0x508 into
  #2235 and n63 (STUStatescriptActionTeleportTo) sends the unit to the first; Rialto has 191 of them (definition 0x176, already in
  `map_markers_174.json`; 20 more tagged 0x565, which another search of 0x13C3 takes around the unit's own place with counts 10/10, not used). A unit with a target now
  fights from those points (`match/aicover.go`): of the 3 nearest, the one with a line to the target and nearest it, walked to
  facing and firing (throttles relative to its aim), re-picked every 4-12 s, strafing once there. The choice and timings are
  the server's (INFERRED). Test `TestARetributionUnitFightsFromAnAIPoint`.
- Special-unit intro camera, DATA + INFERRED timing. At a special's first spawn (`archives.Special`) the server plays on each
  mission player's body the slice of 0xF45 its Entry n109 begins (the rest of 0xF45 stays unrun, as before) and holds 0x9DB
  with parameter 0x5C = the unit there: n110 (state 52) takes it into #13537 and begins the AnimatedCamera n111 (state 53) and
  n112; 3 s later the message is taken down (`match/unitintro.go`). The unit meanwhile does 0x147B's work on the server: it
  stands, holds its fire and takes no damage. Test `TestARetributionSpecialsFirstSpawnPlaysItsIntroCamera`. Not run: 0x142A on
  the unit (it is the AI controller definition's graph; the server makes no controller entity). Risk: without the unit's 0x7C8
  entry animation the camera's bones 0x7D/0x5F0 sit where the unit's idle pose leaves them (not live-checked).

- No "left the game" for a unit (live bug of round 21: "Trooper has left the game" at a unit's removal). The unit's name-only
  entity (round 20, for the kill notices) made `viewer.Shown` true, so `removeBot`'s `notices.Left` sent the 20308 leave line.
  A unit now goes with `notices.Forget` (the bookkeeping, no line); it never had a card, team list entry or join line, and
  its kill notices still name it through the name-only entity. Test `TestARetributionUnitsRemovalSendsNoLeaveNotice` (passes).

- Objective player icons (live: one person with two players), DATA: "Head to the Extraction Point" 0x14DA n4 (STUStatescriptStateFilterArray)
  filters STUConfigVarGameParticipantsList into #7566; n3 sets #10088 = max(1, min(#9472, count(#7566))), the players the zone needs; n13 puts it
  into #14758e and n5 count(#375) (the players in the zone) into #14389e, both in 0x14D9 n28's sync list (the HUD's icons).
  STUConfigVarGameParticipantsList (no fields; "every player", Menkai's reading; the "Waiting for players" graphs 0xF60/0xF73 count it) was not
  answered, so #10088 was 1. The mode world now answers it with the players' entities, no unit or bot (`modescript.PlayersHost`,
  `modeHost.PlayerEntities`). Test `TestARetributionsEveryPlayerIsTheTeamNotTheUnits` (two players). INFERRED that the icons are
  #14758e/#14389e (not live-checked).
- Teammate cards (live: four grey hexagons with two players), NOT fixed. DATA: 0x1272 n29..n32 are client-only STUStatescriptStateUXOverrideHeroInfo
  states whose only fields are a hero (Reaper 0x2, Moira 0x1A2,...), a portrait texture and a name; the server sends nothing
  per card. the client for the class was looked for in client reference: its hash 0x6D04FAC1 (STUStatescriptStateUXOverrideHeroInfo) sits only in the STU
  class registration and in generic class-switch trees (...); the state's own dispatch tables/behaviour
  (which player entity, hero source, health and ult it reads) was not reached. Leads: after the line-up a teammate's
  entity gets only the 288D team entry (`showPlayer`: `lineupPick` is false once he has a body), so the mission controller
  0xF44 (its #CurrentHero/#940 the pick) no longer runs for him on the other clients: the card may look players up by that
  controller's hero (INFERRED); the player entity carries no hero component before a body (round 17). Next: keep the
  LineupEntryFrame's 0xF44 (with the pick vars) on every mission player's entity for the whole mission, and live-check; else
  trace the class's dispatch tables with the in-module watcher.

Tests: the round-22 tests above passed on the bench, as did the archives, script, stu, local asset inspection, combat, projectiles, observers,
heroarch, notices and modescript packages, and the targeted Retribution unit tests. The full match suite was stopped part-way (a live game was running) and was not re-run.

Found, link missing (DATA; for the next round: this is the encounter script rounds 1-21 called absent):

- The mission's spawn table: the mode graph 0x100B's STUConfigVarAIEcology.m_ecology = record 0D6 `0x0AB0000000000002`
  (STUAIEcology): m_defaultBodySpawnPerformanceGraph = graph 0xF68 (the spawn graph: n7 sends 0x7C8 with four parameters to #10632, the units' entry,
  0xE62 n64), m_ecologyWideBodyScripts = [0x11A0]; m_roster = the 7 unit kinds (0D7 records STUAIHeroBundle: m_hero, m_spawnCost score):
  0x2DBF Trooper 100, 0x2E79 Sniper 200, 0x2EB9 Heavy Assault 300, 0x2F3C Assassin 200, 0x3037 Enforcer 100, 0x30E7 Gunship,
  0x3758 Boat; m_spawnPerformances = 40 spawn groups (STUAISpawnPerformance m_uniquePerformanceID the group's identifier, m_delayBeforeReuse, m_oneShotPerformance, units
  m_actors: STUAISpawnActor {kind m_rosterID, m_spawnAnimIsVelAuthority, delay m_spawnDelay (0.5, 0.7, 0.8 s), per-unit graph m_extraBodyScripts = 0x13B4}),
  e.g. 0x3721 = 4 Troopers + Enforcer + Trooper with delays, 0x29DE = 3 Troopers, 0x35C4 sniper +20, 0x35C3 assassin +10.
- The map's spawners: 39 placeables of Rialto carry instance data STUAIPvESpawnComponentInstanceData (m_atLeastDifficulty the spawner's identifier,
  m_atMostDifficulty, m_targetTags, m_spawnHarnesses = STUAIPvESpawnHarness {identifier m_spawnPerformanceID, vec3 m_pointFinderPointOffset} slots, m_requiredRulesetIdentifiers = the spawn
  groups it brings, m_suppressOpenAndUnitSpawnsBotCountLimit, two bytes). They are the arrival props, all running 0xF65 and already made by the server
  (`map_objects_174.json`): 0x22EF the two dropships (-104, 30.7, -100.5 over the breach atrium; 144, 30.7, -21 over the gallery)
  with group 0x3721; 0x22E8 four (boats, tag 0x2F0: 179/-0.24/17, -104/-0.25/-70.5, -126/3.75/-120.5, 187.6/-1.24/-55.9) with
  0x33EE / 0x371A; 0x2314 (tag 0x2F0) with 0x3438 / 0x371E; 0x23D7 six (-140/3.75/-104 and -96.75, the docks 2.01/5.7/-72.5...,
  var 0x2A21 = 0.05) with 0x3593; 0x23ED nineteen (doors, 0x2A21 = 0.3) with 0x35B7, 0x37E3, 0x3696, 0x371F; 0x1EB8 one with
  0x2EC6. Read by a raw search of the entity chunk for each group's GUID, mapped to the owning instance blob.
- Missing links: the map reader drops STUAIPvESpawnComponentInstanceData (`props.EntityChunk` keeps waypoints, followers, payloads only);
  0xF65 on those props never gets its spawner data nor a trigger (which phase addresses which spawner identifier is not read:
  the next step is to dump 0xF65 and 0x11A0 for the message/identifier they take); the server's waves (`archives.areas`)
  stay its own until and are built; then the waves are the groups, the arrivals 0xF68's 0x7C8 per slot. Also 168 route
  waypoints exist (definition 0x122, 159 in the mission layer 0x2F4A) where `map_routes_174.json` keeps 23, and 10 AI hint
  volumes (STUECAIHintVolumeInstanceData, definition 0xCCB) in the breach and on the rooftop: not read.

Not done this round: 3 (arrivals: found above, not built), 4 (waves timed by the groups), 5 (HUD), 6 (ending).

## Round 21

Built (bench-proven unless marked): the story dialogue, by the data's own speakers.

- Who speaks (DATA, a decoded scan of every 003 definition's STUVoiceSetComponent; the comms builder now keeps them
  all): the pilot is a placed speaker, definition 0x24BF (voice set 0x1A7), placeable 1500 at (234.4, 53.0, -7.2), tag 0x554;
  the mansion's PA is definition 0x23D8 (set 0x1A1), placeable 2551 at (-138.4, 8.5, -100.6). Both run graph 0xE61 and have no
  model, so the server never made them: now 0xE61 is a shown kind (`match/objects.go`), the server runs it and the clients get
  the entities. Reyes' mission set 0x19F is put on his body by the mission's body script 0xF45 (n88 wait 20 frames -> n89 the
  body carries tag 0xF6, Reaper's body 0x22 -> n134!#10186 -> n91 STUStatescriptStateOverrideVoiceDef m_override = 0x19F): the server, which runs no
  mode body script, gives the story's tag-0xF6 body that set (`archives.Mission.VoiceSet`, `comms.Ask.Set`, `match.graphVoice`).
  The other three heroes speak their lines from their Blackwatch themes' sets (round 20). The four graph-set voice sets
  (0x19F, 0x156, 0x188: `graphmap.graphVoiceSets`) are in the comms data now.
- How they speak (DATA): every one of 0x105C's 19 VoiceLine states names a speaker pool m_conversationParticipants = #14247e, which n119 ->
  n190 -> n137 fill at the graph's start: the bodies (STUConfigVarGameParticipantsBodyList) and settings.#14756 (the entities tagged 0x554: the pilot's
  speaker), kept by filter flag 0x80000. Their stimuli are conversation starters: the lines of the sets that answer them carry
  m_voiceConversations -> STUVoiceConversation (0D0; 953 of them, 104 stimuli), an ordered list of line keys (m_voiceConversationLines,
  STUVoiceConversationLine m_lineNumber order, m_line key) across several sets (0x0D0...194, stimulus 0x971: four lines, four
  speakers). The comms data now carries them (`conversations`), and a VoiceLine state with a pool asks for one conversation
  (`nodes.Speech.Pool/Openers`): the match draws one whose every line a pool speaker's set holds (else the most-held one;
  m_targets' entities open it when they can) and says each line as the 27500 of its speaker, one after the other by the
  lines' lengths + 0.25 s (`comms.Voice.Converse`, `match/conversation.go`; the gap INFERRED: the record's own timing map
  m_lineGuidToConversationLineHashMap is not read); the state lasts the whole conversation, so 0x105C's chains (m_onFinishedPlug) wait for it.
  A stimulus with no conversation the pool can say falls back to the plain ask.
- Flag 0x80000 (INFERRED, from its uses: always a VoiceLine pool or target; 0x100B's PA line 0x94F targets "every entity of flag
  0x80000" and only the PA's set holds it) is the speakers' flag: the bodies and the running map objects with a voice set carry
  it (`match/flags.go` speakerFlag). STUConfigVarFindEntity (a tag spec as a value: the entities of its tags) is answered in the mode
  world, and settings.#id reads the mode entity's own entity variable first (`modescript/world.go`): that is how n137 gets the
  pilot.
- Bench (`TestARetributionStoryConversationsAreSaidByTheirSpeakers`, one player as Reyes): the PA says 0x94F ("Intruders
  detected...") at the start; 0x9CC, 0x951 (the breach set), 0x966, 0x967 by Reyes; 0x970 by the pilot then Reyes ("Heard you
  troublemakers..." / "You heard her. Move."); 0x96D by the pilot; every key from its speaker's own set.
  `TestAConversationIsSaidByTheSpeakersOfItsLines` (comms). Subtitles: the 27500 names the line key, whose STUVoiceLine names its
  subtitle 071; the client shows it with the line (INFERRED: as for every 27500 line; not live-checked).
- Which stimulus is which line of the video (from the sets' subtitles, round 20's scan, and the conversations' order): 0x9CC the
  breach-defense banter ("So, what do we do now, boss?"...), 0xA10 "someone start a breach", 0x951 placing the device ("Want
  something done right..."), 0x966/0x967 "Breach in-bound" / through the breach, 0x970 the pilot's "Heard you troublemakers..."
  + "Head for the art gallery" + "You heard her. Move.", 0x968/0x969/0x971 the street banter chains, 0xA06, 0xA1F/0xA1A the gallery,
  0xA13/0xA12/0xA14 the sniper's, assassin's and heavy assault's intro calls (0x105C n105 on 0x6B0), 0x96D-0x96F/0xA05 the
  dropship ("I'm catching company...", "Dropship incoming", "Doors are open!", "Not a second too soon"). Their triggers are
  0x105C's own flow (its phases and messages, rounds 5-6). INFERRED mapping where the text was not read per key.

Found, link still missing (for the next round):

- Special-unit intro cinematics (item 3), DATA: they are message 0x9DB with parameter 0x5C (.026) = the special unit. On a
  player's body the mission's body script 0xF45 takes it (n110, state 52, param -> #13537) into an AnimatedCamera (n111, state
  53, owner #13537, bones 0x7D camera and 0x5F0, the same rig as the line-up's 0x14A0) and n112 STUStatescriptStatePhaseOut (state 54); on the
  unit its AI graph 0x142A (on every Talon parent definition 0x1D41, 0x1E7E, 0x1EBC, 0x1EBE, 0x227A) takes it (n29, state 17) into
  #14019e = its facing and the script 0x147B (n30): the AI held still (STUStatescriptStateAIBehavior), unhurt (n6 STUStatescriptStateLimitAim) and facing the
  camera. So the camera rides the unit's own skeleton's 0x7D/0x5F0 bones during its entry animation (0xE62's 0x7C8, round 6)
  (INFERRED). Missing link: the server runs neither 0xF45 on the players (it plays 0x125E alone, round 5) nor 0x142A on the units,
  and sends no 0x9DB; next: send 0x9DB (param 0x5C = the unit) at a special's first spawn, run 0xF45's n109 subtree on each
  player body, 0x142A on the unit, and play its 0x7C8 entry.
- Arrivals (item 2), unchanged from round 20: 0xE62's 0x7C8 entry needs the anim alias #9687 values (Talon blend sets 0x79C,
  0x7BA, 0x7C0, 0x7C3, 0x8A3) and the props' (0xF65: boats 0x23ED/0x22E8, dropships 0x22EF...) theirs. Not done this round.
- Talon AI (added mid-round, not started; leads): shots unseen on the clients (the units' weapon graphs 0x102E/0x114F/0x13B8/0x13EB
  play their fire states on the server; their hitscan/projectile records are not sent as the heroes' are); movement (the
  behaviour graph 0x13C3 searches the AI points 0x176 tagged 0x508/0x565 and the map's STUWaypointInstanceData/
  STUECAIHintVolumeInstanceData records, which the map reader drops); aim (the four STUAIDifficultyProfile per unit, 0B5
  0x68/0x6C/0x6D/0x6E, still read as an empty map by the tree's reader; the fire-control list STUAIWeaponFireControlInfo).
- HUD / ending (items 5, 6), unchanged from rounds 5-9: the phases' texts and the dropship's 0x146E run; the banners, aboard
  counter and landing bar are the phase graphs' client parts (0x1424.. 0x1458), not checked live.

## Round 20

Built (bench-proven unless marked):

- Kill notices name the unit (item 3). A mission unit's 25005 named its body, which carries no name on the client (live: a bare
  "ELIMINATED"). The client's label resolves the notice's entity through component 29 (the training bots' name-only controller,
  `botNoticeCreate`, live-proven for "Training Bot"). Now a unit's player entity is shown to each client as such a name-only
  controller (26 + 29 = its hero record's name, "Trooper", "Enforcer"...; no card, no hero, no possession), and the notices name
  it (`combat.Named`, `noticeOf`): the killer's 25005, the credited players' 25005/ASSIST, and a player's own 25004 "killed by"
  when a unit killed him. Test `TestARetributionUnitsKillNoticeNamesTheUnit`. INFERRED that retail named its units this way (the
  outcome on screen is the same path as the training bots'). The body scripts' "died" still name bodies (the graphs' own use).
- The heroes' voices (item 4), DATA: the Blackwatch themes swap the hero's voice set (STUSkinTheme m_runtimeOverrides ->
  STUSkinRuntimeOverride m_overrideAssetGUID): Reaper 0x1 -> 0xB6, Cassidy 0x51 -> 0x12E, Genji 0x54 -> 0x160 (Moira keeps 0x17B). The
  server picked line keys from the base sets, whose keys the client's (skin's) set does not hold. Now the comms data carries every
  theme's override (`voice_overrides`, 134 themes, and the 90 sets they name: `graphmap.voiceOverrides`, data regenerated from the
  install, nothing else changed) and a speaker's ask carries its skin theme (`comms.Tables.SetFor`). Generic: any skin that
  speaks with another set now does on the server too. Tests `TestASkinThemeSpeaksWithItsOwnSet`,
  `TestARetributionStoryHeroSpeaksWithHisBlackwatchSet`.
- Challenge missions (item 5), DATA: their Arcade cards (reference/arcade.json 0EE 0xDC, 0xE7, 0x185) say "Difficulty: Expert"
  (rounds 1-19 had Legendary) and state the rules: "Only critical hits do damage.", "Enemies can only be damaged if a player is
  nearby.", "Damaging enemies heals other enemies." Built on the units only (`match.missionScale`, `sympathy`, combat's new
  `Config.Scale` hook after the mods): no damage but a critical hit's; none while no living player is within 8 m of the unit; the
  damage dealt heals the other living units within 20 m, shared (the two reaches INFERRED: the text gives none). Test
  `TestRetributionsChallengesPlayTheirCardsRules`.

Found (DATA), for the next rounds:

- The mission's voice lines (the exhaustive list of STUStatescriptStateVoiceStimulus states of the 98 graphs 0x100B, 0xF44, 0xF45 and 0x105C reach,
  read from the graphs XML): 0x105C's 19 (stimuli 0x951 breach set, 0x966 door about to blow, 0x967 through the breach, 0x96D-0x96F
  and 0xA05 the dropship, 0x968-0x971 and 0x9CC/0xA06 the banter chains, 0xA10 "someone start the breach", 0xA12 assassin, 0xA13
  sniper, 0xA14 heavy assault, 0xA1A/0xA1F the gallery); 0xF45's four (0x7AC, 0x7AD, 0x7D8 downed/revive calls, 0x1F/0x5A);
  0x125E's 0x9FF (Talon "Don't let them revive!", the Trooper's set 0x188); 0x125B's 0x7AC; 0x100B's 0x94F ("Intruders detected.
  Initiate lockdown procedure.", only in set 0x1A1: the mansion's PA, targets a filter). 0x3F2 is the generic announcer (the
  countdown 0xCE-0xD2, the 30 s left 0xCC,...), not the mission's dialogue.
- Who says what (scan of the 165 voice sets' lines, stimulus -> subtitle): Reyes' mission lines are in set 0x19F ("If you want
  something done right...", "Shut up and keep shooting!"), which no theme override names (0xB6, Blackwatch Reaper's, holds none of
  the mission stimuli): which entity speaks with 0x19F is not found yet: a raw scan of the install's assets (all types but textures, sounds,
  models, animations, materials, movies, map chunks, strings, subtitles) for the GUIDs of 0x19F, 0x1A7, 0x1A1 and 0xB6 found only
  0xB6 (in theme 0x168B and Reaper's Blackwatch weapons 0x035...1FFD/1FFE) before its 900 s limit: NOT exhaustive (it stopped part
  way), so 0x19F, 0x1A7 (pilot) and 0x1A1 (PA) stay to be placed; the likeliest owners are the speech manifest's own records. The
  pilot's lines (0x96A "Blackwatch team, I'm entering Venice airspace now", 0x96E, 0x96F, 0xA19) are in set 0x1A7. The Talon units'
  barks are their own sets' (Trooper 0x188: 0x973 "Form up", 0x9D7 grenade, 0x9DD reinforcements, 0x9E3/0x9E4 breach, 0x9E6
  "Heavy assault's here", 0x9EF, 0x9FD reload, 0xA00; Assassin 0x9F4 manic laughter; Heavy 0x9EE/0x9F0/0x9F1/0xA25; all units
  0x9CF-0x9D8 pain/death): no graph of the 98 asks those; INFERRED the native AI did (the client says a line the server sends as
  27500, so the server's AI asks them: built for a wave's arrival, `archives.ArrivalBarks`: the first trooper's "Form up" or,
  with a heavy assault in the wave, "Heavy assault's here", and the assassin's laughter; the timing INFERRED; the rest not built).
- Arrivals (item 1): 0xE62's 0x7C8 entry (n64, four params) -> n63 STUStatescriptStateAnim on #9687 (the anim alias) with #10162,
  #498, #14003, #13903, #681: the alias values for the zipline/elevator/boat/dropship entries are not in any graph (unchanged from
  round 6); next step remains reading the Talon blend sets' (0x79C, 0x7BA, 0x7C0, 0x7C3, 0x8A3) alias tables.

Not done this round: the arrivals and boats/dropships (item 1), the units' own weapon/ability graphs (item 2), the skip panel, the
loading screen, the fade: unchanged from rounds 6-19.

## Round 19

Live testing (round 18) established that graph 0x297B ran on the local player's entity
(states 0,1,4,5,6,7,8,9 in the line-up, the possession's view the server's view entity) while no instance of 0x14A0 ran: the
client never began the staged camera's graph on the static we made. The actors' 0x1465, which the server runs (round 8), do reach
it. So the camera object is now run the same way (`shownKinds` 0x14A0, `match/objects.go`): the server runs 0x14A0 (its only
server node n13 -> n14, state 11, which syncs the schema's clips #14132 #14133 #14134 #14163) and the client gets its instance,
whose client-only Entry n0 then waits for 0xA31 (297B holds it, state 0 active) and starts the AnimatedCamera (bench:
`TestARetributionLineupRunsTheStagedCameraForTheClient`). The server's own view entity of rounds 9-17 is now off by default and
the fallback: the switch OW174_LINEUP_SERVER_VIEW=on (admin `switch`) turns it back on. INFERRED that the client's camera then takes
the view.

## Round 18

Live round 17 (server 565a5d39): the framing looks right, the background does not (retail: a narrow field of view from farther
back). This round looked for what keeps the client's own AnimatedCamera (0x14A0 on 0x247E) from the view; nothing built, round
17's view stays. Findings below are DATA unless marked.

- 0x14A0 (local asset inspection): all client-only but n13/n14 (STUStatescriptEntryClientOnlySharedVars -> STUStatescriptStateClientOnlySharedVars, state 11, syncing #14132 #14134 #14133 #14163, the
  schema's 0x3734/0x3736/0x3735/0x3753: the clips). Its client-only Entry n0 -> n9 waits for 0xA31 -> n11 the AnimatedCamera
  (m_cameraBoneID bone 0x7D, m_cameraFOVScaleBoneID bone 0x5F0, m_modelEntity = owner, m_clipAgainstEnvironment false) and the data flows 0x679.. 0x67F. A static
  runs its own graph on the client (reportKinds), so the instance most likely exists there; not proven.
- The runtime state (object 0x240 bytes): enter/leave are the base's no-ops; slot 15 (per frame) and a
  callback through its interface at (which sets the "ready" byte: a resource or binding arriving,
  INFERRED) both call the activation; slot 25 releases the camera at.
- 's gates before the code that applies the camera:: a component of the owner (virtual, type-checked)
  must exist, else the state ends; an entity from the node's field at (or, when that is not set, a lookup
  at the context's through) must be in the client's entity table; that entity must have component 4 (its
  component mask at, with 4); the entity of the field at (m_modelEntity: owner) must resolve. The code
  that then pushes the camera (from on) is still encrypted in the dump: what view it replaces, and for which local
  player, cannot be read.
- 297B's state 1 (STUStatescriptStateSetLightingLayer): its dispatch tables overrides nothing past slot 3: it does nothing on the client.
- So the blocker is one of: 0xA31 not reaching the static's instance, the owner component of missing on the static we make,
  or the entity of / (INFERRED: the local player's view or pawn, which in the line-up is none). Settling it needs the
  undecrypted code or a live trace (the in-module watcher); no server change is proven to start it.

## Round 17

Live round 16 (server 81b09d69): close, overshot (heads 18%, feet 82-86%, much floor; retail heads 13%, feet 90%, x
27/46/65/83%, the windows near level). The eye is now 0.2 m behind round 15's along the view and 0.15 m under round 16's, turned
-162.9, 4 degrees down: (0.05, 1.22, 1.44) in the rig's frame (INFERRED fit with round 16's live offsets: heads about 17-22%,
feet 80-94%, x 31/46/62/82%; at the client's 103 degrees retail's heads and feet cannot both be met).
The red circle-slash (the ultimate meter) stayed with round 16's unpossessed view, so possession is not its cause; the view
without possession works and stays. Not found: what shows the meter. Read and ruled out: the player entity carries no 44/75
before its body (`playerCreate`: `own && p.hasBody`), so no hero reaches the HUD from it; 20E4 (0C90 n215's client-only HUD
subscript, always on from its client-only Entry n214) presents #10964/#11815 under conditions on client functions
(STUConfigVarIsInTutorialMode, STUConfigVarGetLocalPlayer) and mode variable #23604; 0x1272's entry holds 0x7E2 (received by 0xC8C, 0xE95, 0x1950, 0x1FC0).
Leads not read: which client widget the meter is and what state of the local player it reads.

## Round 16

Live round 15 (server fbe4b02d): the opening played once (the loop is gone); other players' picks showed (name, pose) and READY
came once everyone picked. Left: the frame too close (the left actor's head at 7%, the right one's at 3% with his feet off the
bottom; retail all four in frame, heads 13-14%, feet 95%) and a red circle-slash bottom-centre: the ultimate meter's
"unavailable" state, the in-game HUD up while the player has no body.
- Frame: the eye 0.4 m back along the view and 0.25 m up, turned -164.9, 8.5 down: (0.106, 1.37, 1.632) in the rig's frame
  (INFERRED fit; the bench's heads sat 5-10% lower than live, so the fit takes that offset: about 14-19% heads, 77-93% feet live).
  At the client's 103 degrees zooming out narrows the spread to about 31/45/60/76%.
- HUD: the line-up player's 44 possessed its own camera since round 10 (round 9 the view entity), and the icon was first seen
  with round 9. Now it possesses nothing and watches the view entity, as a retail spectator's 44 does (spectate.go). INFERRED:
  that the HUD's ultimate meter follows the possessed entity, and that the view needs no possession.

## Round 15

Live round 14 (match CD3B, 16:54-16:56, player A + player B): the line-up worked (office, four actors, SELECT, picks: player A Cassidy 16:55:14,
Test Reaper 16:55:20, stage 3 and both bodies at 16:55:25), but "the starting cutscene keeps looping" into play, which it did not
before round 13.

- The loop (fixed, bench-proven): round 13's outro queued one movement record of the view entity a tick. A record with no create,
  update or chunk never leaves a client's queue (`server.leavesQueue`, there for the bodies' per-frame records), so the outro's
  ~100 records went out again in every frame for the rest of the match: the push-in replayed each frame on the destroyed view
  entity, and as queued records go first they crowded out the frame's other records. The outro's record now goes with the
  frame's movement records (`match/lineup.go` outroMovement, `RemoteMovements`), one a frame, only while the player has no body.
  Test: `TestARetributionLineupClosesInBeforeThePlay` (no such record queued; the view moves in the frames). The same pattern is
  in `staticcam.go` (a spectator's static camera jump: one record a jump, never leaves the queue): not changed.
- Other players' picks (built, bench-proven on the wire; live check): another player's controller entity carried his pick only
  once he had a body. Now it carries #940/#2114/#13161 = his line-up pick, and runs his 0xF44 with the pick branch on: a remote
  frame with 288D (instance 1) and 0xF44 (instance 2) states 1, 18, 19, 20 (n1, n29, n30, n31: all remote-synced, DATA) under
  which the client runs the client-only n17 (0xA12 with #940 to the actors: the pose) and n22/n23
  (`heroselect.LineupEntryFrame`; the 288D-alone part is byte-equal to `TeamEntryFrame`, the whole read back by the client's
  tables). Back to the plain entry once his body comes. Why it should show the name (DATA, local asset inspection, 297C): each actor's 1465
  launches 0x297C for the local client (n34, params #940 = the actor's hero, #39); 297C collects the entities 288D posts with
  0x134F into #7566 and names over the actor (n8 STUStatescriptStateUXMatchPlayer, #3179) the one whose #2114 is on and #13161 equals the actor's #940.
  So the name needs the picker's #2114 and #13161 on his entity: now sent for teammates too (own: since round 12).
- READY / the red icon (not solved): the log shows both picks taken and the controller re-sent with #2114 on, #13161 and #940 =
  the pick, F44 states 17-20 on; live still SELECT and the red icon, so round 12's guess (those vars drive READY) is refuted.
  Leads, DATA: 288B is wholly client-only except n170 (state 94, #2114e -> n171 -> n172 sets #2438e false) and n183/n184; the
  per-actor SELECT widget is 297C's UX presenter n11 (#11270) with #14051 -> 0xA35 and #14048 -> 0xA22 (1465 n16 -> n18:
  effect 0x227C when the actor's #940 equals the parameter),!STUConfigVarGetUsingGamePad -> 0xA42 (1465 n26 -> n27 -> n16); 0xA8B (F44 n23)
  -> 1465 n32 -> n20 (#1344 && #14556 == #940) -> effect 0x227D. The red icon is likely one of these widget states (INFERRED); the
  conditions STUConfigVarGetUsingGamePad / STUConfigVarIsHeroPlayable / STUConfigVarGetHeroSelectCanSelectHero are client code, not read.
- Field of view (not built). the zoom state STUStatescriptStateCameraTransform: its field m_fovValue is an int 40 in 0x3CA, 0x55A, 0xD42, 0x109D,
  0x12B7, 0x28FE, 50 in 0xB52, a float 1.12 in 0x47E (a booster's widening: a factor, not degrees), an entity (#6851) in 0xB7A,
  and a variable only in client-only nodes nested in hero or menu graphs (0x255, 0xF7C, 0x1155, 0x1203, 0x1267, 0x281): no node
  takes a value the server can set, and its unit is not settled. (b) the client's own camera: 297B's state 1 (STUStatescriptStateSetLightingLayer,
  m_lightingLayer = STUConfigVarLightingLayer) is on in our frame since round 8 and its 0xA31 hold too; held messages from frame-activated states do
  reach client-only receivers (live round 13: 0x100B's 0xA47 posed the actors), and statics run their own graph, so what keeps
  0x14A0's AnimatedCamera (its m_cameraFOVScaleBoneID -> bone 0x5F0: likely the field of view) from the view is not read. The frame stays round
  13's fit at 103 degrees.
- Not done: the fade into play (none found sent).

## Round 14

- Outro end (live round 13: the actors played their outro poses, so the client takes 0x100B's 0xA47; our invented end was at
  Reaper's hips): the view now ends at the rig's push-in rest, 0x5283's last key (the bone at (0.254, 0.910, 1.838) in the rig's
  frame, turned -154.7 degrees in it and 14.7 up: DATA), Reaper in the middle 2.6 m off. "The animation keeps looping": on the
  bench 0x100B holds 0xA47 once, for 1.6 s, and the view moves once; the bodies come at stage 3 right after (the log of every live
  run shows "comes in"). INFERRED: what loops is the actors' outro clip on the client while the heroes load, with no fade over it
  (none is sent; not found).

Findings on the perspective:

Live round 13: the places match retail, the perspective does not (retail: four heroes of one size, a narrow field of view from
farther back; ours: 103-degree wide angle, Genji large).
- Retail's camera is 0x51F5's key at a field of view near 67 degrees: that key at the client's 103 degrees put the heroes at 38 to
  68% of the width (live round 10), and the ratio of that spread to retail's (27 to 84%) gives tan(half) = tan(51.5) / 1.9, about
  33.4 degrees a half (INFERRED from the two live frames).
- No placement at 103 degrees gives four heroes of one size: a fit that weighs every head and foot equally still leaves 0.09-0.20
  for the heads and 0.81-0.94 for the feet. So the frame was left as round 13's.
- The server cannot set a field of view on the spectator-style view: no field of view in the camera definition 0x123's components
  is known, and the client's FOV strings are its own settings (Spectator_FOVChangePerZoom, Spectator_MaxFreeCameraFOV,...).
- Leads not built: the zoom state STUStatescriptStateCameraTransform (menkai: ZoomStateApply, client; the victory-pose camera 0x281 n8
  sets 40 degrees with it) is server-synced in 0xB7A "SELECT" and 0x3CA (the play of the game's intro): such a state on the
  player's entity may narrow the view; its field and whether it acts without a pawn are not read. The client's own 0x14A0:
  its entry waits for 0xA31, which 0x297B holds in the hand-built controller frame; how the client routes a held message from a
  synced state to another entity's client-only graph is not read in the dump.

## Round 13

- Framing (live round 12: a little too close and tilted, Genji cut at the edge): refitted to retail's 27/45/64/84% with heads near
  15% and feet near 88%: eye (-0.005, 1.12, 1.248) in the rig's frame, turned -163.9, 4.7 down (INFERRED fit; bench: every head
  and foot inside the frame, Cassidy smaller as he stands 1 m back in his clip).
- Outro: 0x100B holds 0xA47 for the select's last 1.8 s (n237 -> n215, DATA); the client's 0x297B turns it into 0xA30 (the rig's
  push-in) and 0x1465 n28 into the actors' outro pose (n29 = 2: the 0x3780 clip). The server's view entity now moves over those
  1.8 s from the line-up's eye to a low point before Reaper, looking at his chest (`stepLineupOutro`; INFERRED place and path),
  and the bodies come at stage 3 as before. The actors' outro pose rides 0xA47 on the client (not checked); no fade is sent
  (the screen cuts to play).

## Round 12

Live round 11 against a retail screenshot: retail's heroes at 27/46/64/84% of the width, Moira's head and feet at 10% and 90% of
the height; ours 28/43/57/70%, 22% and 70%. After a pick retail shows the player's name over the hero, READY and CHANGE HERO;
ours kept SELECT and a red no-entry icon.

- The frame: the view entity carries no field of view (none found on the spectator's camera), so the eye is fitted at the client's
  103 degrees to retail's six screen positions: (-0.236, 1.549, 1.141) in the rig's frame, turned -168.2 degrees in it, 19.1 down
  (INFERRED, least squares; bench: within 0.03 of each). Retail's camera is likely the 0x5283 rest with a narrower field of view
  (bone 0x5F0 or the AnimatedCamera's config, not read): the background (more floor here) will differ.
- READY / the name: 0xF44 n29 sets #940 (the controller's hero) to the pick and 288B sets #2114 (picked) and #13161 (the picked
  hero) (DATA); the server sent none of them for a line-up player (no body: no #940; #2114 was!choosing, on before any pick).
  Now a line-up player's controller frame carries #940 and #13161 = the pick and #2114 = whether it picked (`match/select.go`).
  INFERRED that these drive READY/CHANGE HERO and the name, and that the red icon was #2114 on with no hero (picked, nothing named).
- The selected pose (retail: Moira's orbs, Reyes' shotgun...): 0xF44's client-only n17 holds 0xA12 with #940 to the actors;
  0x1465's client-only n3 takes it (#1344: the actor's hero is the pick) and n4 maps it into the pose (DATA). It had no #940 to
  send; now it has, for the local player's own pick. Other players' picks pose on a client only if their controller entities
  run 0xF44 there; the server gives them 0x288D alone (TeamEntryFrame): not built. The STARTING IN countdown is 0x100B's own
  (n142, 3 s, once the picks reach it): unchanged.

## Round 11

Live round 10: all four actors drew (Moira, Reyes, McCree, Genji left to right) in a fixed view; it was too wide: Moira at 38% of
the width, Genji at 68%, exactly what 0x51F5's key gives at the client's 103-degree field of view (bench projection 41/48/57/66%),
which confirms the transform. The eye is now 0x5283's last key (the push-in's rest: (0.254, 0.910, 1.838) in the rig's frame,
DATA), level, turned to the middle of the line's two ends: 29/42/56/71% on the bench (retail about 25/43/62/80%; INFERRED that
the camera rests there; the remaining spread may be the camera's own field of view, bone 0x5F0, not read). The red no-entry icon:
still not identified.

## Round 10

Live round 9 (match 3E61, 15:20-15:21): the view was inside Antonio's office and Moira (Blackwatch) drew at the right edge; the two
clients had two different views; a red no-entry icon sat under the line-up.

- Two views: round 9 named the view entity in all three fields of the player's 44, so each client possessed it and turned it by
  its own aim (the two players' aims differ: two views; the "low" view is an aim's pitch). Now as a spectator's static camera
  (spectate.go): a camera of the player's own in fields 1 and 3 and the view entity, posed by the server, in field 2
  (`match/lineup.go`). INFERRED from the spectator's 44, which shows a static camera at the server's pose.
- The framing, checked on the bench (`retribution_round8_test.go`): the actors' places are each slot's clip (0x3670 parameter:
  Moira 0x51B7, Reaper 0x51BB, Cassidy 0x51BD, Genji 0x51C1), whose pelvis (bone 2) first keys stand in the rig's frame at
  (-1.32, 1.08, -0.03), (-0.79, 1.10, -0.57), (0.05, 1.07, -1.03), (0.93, 0.67, -0.68) (DATA); composed with the rig's transform
  (the same quaternion turn as the map's collision boxes, measured: +Z -> (0.882, 0, -0.471) = 118.1 degrees), all four are within
  30 degrees of the view's middle and in retail's order left to right. The camera bone key composed the same way is the eye. So
  the transform of round 9 was right; its misframing was the aim (above). INFERRED: the client's handedness (right-handed, Y up)
  for the left-right order.
- Whether all four actors draw: the server runs all four hosts (placeables 808, 1104, 1595, 1952) with their schema heroes,
  bodies and skins (bench). On the client each CosmeticEntity (0x1465 n1) shows unless #1962 (0xA4F) or #12884 is set; n13
  sets #12884 when STUConfigVarGetEntityHasPendingMaterialEffects is false (client-only, after the preload n14): not read what it tests. Live check.
- The red no-entry icon: not identified (the hero select's or 0x1465's client-only UI; no server state found for it).

## Round 9

Live round 8 (match F497, 14:50-14:53): the line-up's SELECT buttons and names showed and picks worked; the view was the same canal
view as round 7; the end screens played, with the PvP summary drawn over the mission's result.

- The view. Moving the player's own entity to the camera's eye changed nothing (live): a player with no pawn does not see from
  its entity. Now the server shows the line-up player the staged camera's view as a spectator's static camera is shown (proven
  live for spectators): a view entity (0x123, the spectator's camera definition) at the eye (-131.22, 4.82, -105.34), yaw 314,
  3 degrees down (the bone key of 0x51F5, round 8), named by the player entity's 44 until its body comes at stage 3, when it is
  destroyed and the body's 44 follows (`match/lineup.go` stepLineupViews). INFERRED that a team player takes a view target as a
  spectator does. Not settled statically: where the canal view comes from (no possessed entity: the client's default; not
  identified), and whether the client delivers 297B's held 0xA31 to the camera entity's client-only 0x14A0 (the entity is made:
  it is a static with a model, bench-checked). With the view at the eye the four actors (round 8: run, past their 0xA0F entry)
  are what it looks at.
- The PvP summary over the result. The mission's end steps are the HUD graph 0x1272's own list (0x1272 n37/n40 -> n41 sends
  0xBBB with #16638 to 0x180A, DATA): banner 0x27F...; 0x1F93, 0x281...; 0x14CC (leaderboard 0x631, logo 0x636), 0x17E3, 0x17E4,
  0xB46, 0x17FD; 0x14CD, 0x17CA,.... 0x17CA is the generic summary; its client part chooses its view by the step's parameter
  map #13784, which in the mission's step holds 0x2822 = true (and 0x2DE4, 0x41A4/5 textures); the server cannot send a map
  (`statescript.ValueSendable`), so the client drew the PvP summary. A mission now leaves 0x17CA out (`modeHost.SkipsLaunch`
  through the mode world's GraphLauncher); INFERRED that the map selects the view. The server never sends 25800-25802 (no code
  sends them).
- Skip UI: not built (round 8's reading stands: 1194 under 0xF44 state 6 needs its own states and the voters array in the
  hand-built controller frame; a wrong frame would break the line-up that now works).

## Round 8

Live round 7 (match 65F5, 2026-10-28 13:49-13:53; the skip vote worked) and what each finding changed. Bench-proven
(`match/retribution_round8_test.go`) unless marked.

- The line-up (item 3). What reached the clients, from the log and the data: the four actor hosts (definition 0x2411, graph
  0x1465) were never made for the clients: they are not in any list of objects the server runs, and as statics they need a model
  ('M' in `data/definition_components_174.json.gz`; 0x2411 has only 'S'). 1465's way to its client-only CosmeticEntity (n1) is
  its 0xA0F entry n22 (state 18) -> n21 (state 17) -> the STUStatescriptStateClientOnlyController states 30..36, none client-only: the server must run it.
  Now 0x1465 is a shown kind (`match/objects.go`): the four run, take the mode graph's 0xA0F (0x100B n185 -> n188, held to
  everyone) and reach states 18, 17, 30..36 with their schema values (hero, entity, skin theme, animations) on the bench. The camera
  host (definition 0x247E, graph 0x14A0) has a model and was made as a static; 14A0 is wholly client-only (n9 waits for 0xA31), so
  the client runs it once 0xA31 reaches it from 297B's held state in the controller frame: whether the client delivers a held
  message from a synced state is not read (INFERRED). So the line-up player's own entity is now also made at the staged camera's eye
  (a player with no pawn sees from its entity, as a spectator with nobody to watch does): the camera bone 0x7D of the clip of 14A0's
  0x3734 (0x51F5: 2.67 s, one key a track) stands at (0.502, 1.067, 3.209) in the rig's frame, turned 196 degrees (rotation key
  (-0.004, 0.990, -0.026, -0.139)); DATA, the 006 read as `tools/extract_idle_poses.py` reads one. On Rialto that is
  (-131.22, 4.82, -105.34) facing 314 degrees, 7 degrees off the line to the actors' origin (INFERRED: the bone looks along its +Z).
  Live round 7 picked no hero by hand ("pick time is over" for both at 13:51:29): with the actors and the view the CHANGE HERO
  pick is the live check. 0x5283 (14A0's 0x3735, a 3 s push-in to 1.84 m) plays on 0xA30 (297B n4, after 0xA47): client-side.
- Mission failed / complete (item 4), DATA: the loss path is 0x100B stage 4 -> n235 -> n203 (#7525 = the winner) -> n206 -> n14
  (game over) and n16 (0x695 to everyone). The mode entity's end sequence 0x180A (launched by 0xCBB) took 0x695 on the server but
  stopped at its for-each n42 (STUStatescriptStateForEachValue, unmodelled) and its step list was empty (STUStatescriptActionArrayAddDeep, the server's ArrayAdd,
  unmodelled). Both are modelled now (`script/nodes/launch.go`, `entity_lists.go`; the for-each's reading is menkai's,
  docs/game/modes/game-mode-and-controller.md section 7, credit menkai-pro-server-174, MIT): the steps' scripts launch on the mode
  entity in order: 0x27F (the result banner) with 0x17DF, 0x181E, 0x184C; 0x281 and 0x17E2; 0x14CC, 0x17E3, 0x17E4, 0xB46, 0x17FD;
  0x14CD and 0x17CA (the summary); then n22 (STUStatescriptActionEndMatch), 46 s after the loss on the bench. The banner presents 0x639.05A
  ("MissionFailed"/"MissionComplete", 0x27F n35 -> n44) when #10274 is set: that is the mode record's own value 0x2822 (0C5 0x25
  m_masterVars, with 0x3460), which the server now sets (`archives.ModeValues`). 0x14CC/0x14CD/0x17FD present 0x631.05A
  (End_of_Match_Retribution_Leaderboard) and 0x636.05A (End_of_Match_PvE_Logo) (graphs XML). A mission now stays up until n22
  (cap 90 s) instead of 10 s. The win path is the data's too (n202 -> n264 -> n212: the presenter n221 of 0x639 in 0x100B itself,
  then n222's fade -> n169: the ending movie 0x14A). Not live-checked; 0x632 (Progression) is named by no graph (only the layer
  0x29B lists it: client code).
  In other modes the same steps now launch for the 10 s the match stays up (the VICTORY/DEFEAT banner, menkai's live result).
- Loading screen (item 1): NOT found. 0x63F/0x6D7 "Lobby_Loading_Retribution" (DUTS screens with Intro/Outro states) are
  referenced by nothing read: no graph (XML, 1,587), no other asset (every asset of every type of the install scanned raw for their GUIDs: none; the only "Lobby_Loading"
  screens of the install; the LoadingLayer 0x503 lists no screen), not the map header (0x079...79F: STUMapHeader with
  m_loadingScreen 0x0C0...13E39, a texture, and three texts 0x6907..0x6909), not the mode or queue record, not as an 8-byte constant
  in the decrypted client. The client picks it by code from data not identified (INFERRED: the map header's type 2 or the texts).
  The normal loading graph 0x147 presents EndOfRound_NextMap (0x6B2/0x0C0).
- Skip UI (item 2), DATA, not built: the UI is 0x1194's (0xF44 state 6): the presenter n2 (client-only) waits for 0xA36 (13A6
  holds it) under 1194's state 25, the four icons are n15/n17 (client-only) over the voters list #7566 under state 26 (after 0x8C8
  from 0x1195). The controller frame would need 0xF44 state 6 with a 1194 child, its states 5/3/4/25/26 and the list #7566 (an entity
  array, which `statescript.WriteVariable` cannot write). The vote itself works (round 7).
- Not done: the Talon arrivals, the challenge rules, the dialogue triggers (unchanged from round 7).

## Round 7

Live round 6 (match C62F, 2026-10-28) and what each finding changed. Bench-proven (`match/retribution_round7_test.go`,
`heroselect/mission_test.go`) unless marked. A reference written for this work (`Overwatch_PvE_Technical_Handoff.md`, beside the
tree) agreed with the data read here where both speak (the line-up actors, the camera, 288A -> 297B).

- The mission "lost" at 13:06:57 was a bleed-out, not the Sniper's intro: player A fell in a canal at 13:06:12 (kill volume 966), was
  downed there out of reach, and 0x125E's countdown (#8837 = 45 s) ended exactly at 13:06:57; its 0x709 makes 0x100B n24 -> n25 ->
  n130 send the game over (DATA: any player's bleed-out loses the mission). 0x125E was meant to move such a body back: n6/n5 keep
  the last ground (#10384e) where STUConfigVarIsPositionOnMainPathIsland(point) holds, and on a down n86/n91/n72 -> n74 (1.8 s) -> n80 put the body there
  when STUConfigVarIsPositionOnMainPathIsland(its place) does not. STUConfigVarIsPositionOnMainPathIsland was unanswered (false), and STUConfigVarGetEntityBasePosition too on 0x125E. Now: the body world
  answers STUConfigVarIsPositionOnMainPathIsland (`driver.BodyWorld.Safe`) as "no lethal kill volume at the point or within 2 m under it" (INFERRED reading;
  the depth is the server's: a canal floor at -2.25 is 1.7 m over the volume's top -3.91, the quays 4.2 m), and 0x125E's body pose
  natives are answered (`heroes/specs.json` default). The Sniper intro was a coincidence of the same second.
- The line-up (item 1), DATA: the mode record's controller is 0xF44 (m_teams[0].m_controllerScript), which plays 0C90 in its state
  2. Its n0 asks for the player's pawn (STUConfigVarGetEntityExists(STUConfigVarGetPrimaryPossessedEntity(owner))); only without one does it hold 0x68A (n1) and, once the
  player picked (#2114e, n28), set #940 to the pick (n29) and hold 0xA12 (n17) and 0xA8B (n22) to the line-up actors 0x1465: retail
  had no body during the strike-team screen. The camera: 0x100B n188 holds 0xA0F to everyone; 288A's 0xA0F entry (state 7) starts
  its state 8, the graph 0x297B, whose switch on #2438e (the select open, state 9) holds 0xA31 to everyone (state 0): the rig
  0x14A0's entry (n9) and its AnimatedCamera (n11). The server's hand-built controller frame had 0C90 at the root and no 297B.
  Now (`heroselect.Mission`, `match/lineup.go`): the frame's root is 0xF44 with 0C90 under its state 2, 288A's state 8 plays 0x297B
  (switch on, hold on while the select is open), 0xF44's no-pawn and pick states are on as the player stands; a mission player
  has no body until the graph plays (stage 3), a pick in the line-up is kept and told (0x68E), and the bodies come at stage 3 as
  the picks. The frame reads back through the client's codec tables (test). Not live-checked: whether the camera takes over.
- The line-up actors' heroes: the four 0x1465 placeables (chunk 389, 685, 1176, 1533) set #940 (0x3AC) hero, #1206 (0x4B6) entity
  definition, #8172 (0x1FEC) skin theme and five animations (0x3670, 0x3671, 0x3674, 0x3675, 0x3780); the camera 0x14A0 (chunk 228)
  0x3734/0x3735. The map data had dropped them (the reader knew no hero, theme, entity definition or animation config var). Now read
  (`props/statescript.go`, the GUID at +40 as an asset reference's: DATA, the values read out are the four story heroes in slots 0
  Moira, 1 Reaper, 2 Cassidy, 3 Genji with their Blackwatch themes) and set on Rialto's five objects (`data/map_objects_174.json.gz`,
  those records only: a full re-extraction differs on other maps).
- One of each hero (item 2): a story pick or start of a hero a teammate plays or picked is refused (`storyTaken`); INFERRED from the
  four single actors and retail's play (no ruleset value says so). A player who has not picked when the line-up's 90 s run out
  (0xF44 n24 #9102 = 90; n15 at its end) gets a free hero (INFERRED reading of STUStatescriptActionBootPlayer).
- The skip vote (item 3), DATA: 0x1194 (0xF44 state 6) counts a hold of logical button 11 (command bit 0x40) for #9830 = 1 s while
  the movie holds 0x6AF, and holds 0x79C; 0x1195 (0x100B n164) waits until every player holds it, 1 s, then sends 0x8CA (0x100B
  n162) and 0xA58 (13A6 n20). The server counts the holds itself (it runs no controller graph) and sends the two at the
  unanimous vote. The vote's own UI (1194's presenter) is not shown: 1194 is not in the controller frame.
- Breach waves (item 4): while 0x105C is in "Survive Until the Breach", the mansion's waves come again (6 s after the last is down)
  until the breach blows (INFERRED pace; the spawn points are the map's AI points as before).
- Board stats (item 7), DATA: mode 0x25's board lists 0x25 (eliminations), 0x61D and 0x61C; each is a copy of another stat
  (STUStat m_numeratorStat): 0x61D of 0x618, which 0xF45 n121 -> n125 adds a hit's damage to when its target passes a filter, 0x61C of
  0x191. The server adds the damage a player takes to 0x191/0x61C and the damage dealt to a Sniper, Assassin or Heavy Assault to
  0x618/0x61D (`combat.Config.Damaged`; which units the filter passes is INFERRED).
- Teammate cards (item 6), DATA: 0x1272 n29..n32 are four fixed cards, one per story hero (STUConfigVarHero Reaper, Moira,... with
  their portraits): a card fills from the player who plays its hero (client-side). Both players were Reaper live; with one of each
  hero the cards have their players. INFERRED, not live-checked.
- Not done: the Talon arrivals (0xE62 on 0x7C8, 0xF65's boats and dropships: unchanged from round 6), the extraction-to-ending
  movie flow beyond round 5/6, the vote UI, the challenge rules.

## Round 6

The opening movie, the hero select after it, the story's skins and HUD, the breach's charge and door. Bench-proven
(`match/retribution_intro_test.go`) unless marked. How each was found: a scratch reader of the install (`gamedata.OpenSource`,
every asset of every STU type decoded with `stu.Decode` and searched; movie headers read raw), the graphs XML of
local statescript graph data with their plugs followed node to node, and the ruleset records (local asset inspection...`).

- The opening cinematic IS in the install, a movie: 0B6 `0x0AD0000000000149` (Bink 2, 1920x1080, 2920 frames, 97.3 s, audio
  0x0D4...482C), and the end's `0x0AD000000000014A` (925 frames, 30.8 s, audio 0x0D4...482D). Round 4 looked for a movie by
  name; movies have none. A search of every decoded STU asset for the 177 movies' GUIDs finds them in one graph each: 0x100B
  plays the movie graph 0x13A6 at n163 (schema 0x33C4 = the movie, 0x33C3 = 97.3, 0x3789 = 20) and n169 (the end's, 30.8;
  after the win, n260 -> n222). Uprising's 0xD28 plays 0x119 (53.5 s) and Storm Rising's 0x197B plays 0x1EB/0x1EC the same way
  (DATA). 0x13A6's client nodes show it (n19 STUStatescriptActionSendMovieCompleteFromClientToServer plays #13252); its server nodes last 97.3 + 20 s (n1 chase, n14).
  Its 0x1195 (n164) is the skip vote: on 0x79C (0x100B n160) it counts the votes and sends 0xA58 when all voted.
  What was wrong: the server's sub-script state gave a child graph only m_initSubScriptWithVars's values and not the node's schema values
  (m_subscriptConfiguration.m_subscriptConfiguration.m_inputs), so 0x13A6 ended in 0.1 s; and the server told the picks (0x68E, #8613) at once, which
  ended the setup in 5 s. Now the sub-script gives the child its schema values (generic: `script/nodes/structure.go`; INFERRED
  that the client does the same, from the plugs), and the picks wait for the movie graph's end.
- The hero select: 0x100B's stage 2 (n216) is both the movie (n291 -> n163) and the wait for the picks (n31, n32 -> n142 -> n29 ->
  stage 3), with no clock: the mode's stages are now waiting, assemble, assemble, play, over, and the assemble is untimed
  (`modescript` `untimed`; the server ends it when the graph leaves it, and goes straight to play). The match opens on the hero
  select (PhaseAssemble) instead of playing at once. #8613 (start with fewer than four) is set once every player of team 0
  picked (INFERRED). The strike-team line-up: 0x100B n185 holds 0xA0F on the line-up entities 0x1465 for the whole mission
  when #14145e is set (story), and n237 holds 0xA47 for the last 1.8 s; the controller 0xF44 n17 holds 0xA12 while a player's
  hero select is open (#2114e from 0x288B): all client-side once the mode entity's state is synced. The camera rig 0x14A0's
  0xA31/0xA30: no graph of the mission sends them (only the Practice Range's 0x297B, n1/n4); NOT done (needs a held message to
  a client-only graph, no server path exists): INFERRED native.
- The ruleset values (DATA, local asset inspection...8D/9C/FD/103/12F`, m_gamemode.m_masterVars, every one bool 1): story 0x8D
  sets 0x3741 (#14145e); All Heroes 0x9C sets 0x27CA (#10186e); the challenges add 0x6E87 Crits (#28295e), 0x7065 Close
  Quarters (#28773e), 0x886B Sympathy (#34923e). Rounds 1-5 set none of them. They are now the mode entity's variables
  (`archives.Mission.Rules`, `match/mode.go`), which the graphs read and the mode's snapshot carries to the clients
  (INFERRED that the client reads them there). #10186e gates the movie (n291) and the story achievements (n244); #14145e the
  line-up (n185), the 3 s countdown (n142) and the HUD.
- Team HUD (C): the mode's HUD graph 0x1272 (0x100B n73, client-only) shows the four teammate cards (n29 -> n30 -> n31 -> n32,
  STUStatescriptStateUXOverrideHeroInfo each) and its 0xA19/0xA34 only under #14145e (n24): that is why the four hexagons were empty. Now set for the
  story cards. Not live-checked; All Heroes shows no cards by the same data.
- Skins (B): the story ruleset 0x8D's team lists, beside each hero (m_availableHeroes.m_heroes), its skin theme
  (m_forcedSkins): Moira 0x0A5...1C75, Cassidy 0x0A5...19B6, Genji 0x0A5...1B7D, Reaper 0x0A5...168B, the Blackwatch skins
  (data/lobby_items_174.json). The server now gives the story's heroes these themes whatever the player owns
  (`archives.Mission.Skin`, `match/select.go` skinFor). DATA.
- The breach (D2): the charge (0x105C n128: n123 sets #10269 = 8, #154 = 0, #13904 = 105, #14204 = 20; n122 chases the duration
  105 -> 20 at 1/s; n124/n121 restart a chase of #154 to 1 over #13904 s every 0.5 s while n125's #154 < 0.99) stops at
  0.98999 on the bench, under the server's own 0.99 test, so 0x9EA (the end of 0x1428) never came and the ring went on.
  The test is now archives.ChargeFull (0.989): the breach blows about 2.5 min after the press, the data's own pace (n145: 0xA08 to
  the prompt, the explosion n190, then "Head to the Extraction Point").
- The door (D1): the breach door is placeable 2366 (definition 0x20D6, graph 0xD32, tag 0x30E = 0x105C's #13812); 0x105C n55
  -> n68 -> n10 holds 0x702 (0x3C5 true = #8869, open) on it only from phase 2, after the breach (DATA). Its model has a ring
  mesh with a round hole and the plug as a hull hung on a bone 14 m behind the frame in the model's space; the server poses no
  bone of it (no idle pose), so the hole was open on the server. A door's hull that lies off its meshes now stands as a box over
  them (`match/layer.go` fillStrays; shortcut, see the comment) until the door opens. Not live-checked.
- Talon arrivals (E), found, not built: the unit body graph 0xE62 plays a scripted animation on 0x7C8 (n64: four params, the
  anim alias #9687 with root motion, n63) and on 0xE01 (n103, #20698); the mission layer's set-dressing graph 0xF65 (39
  placeables) plays its own animation on 0x7C8/0x844/0x818 (0x818 hands it its riders #54/#490). Its placeables by definition
  (`data/map_objects_174.json.gz`): 0x23ED x19 at the docks' water line (-7, -0.2, -48...), 0x22E8 x4 at the water by the
  extraction (179, -0.2, 17), 0x22EF x2 30 m over the mansion (-104, 30.7, -100.5), 0x2314 x7, 0x23D7 x6, 0x1EB8 x1: the boats,
  the dropships and the props the units come with (INFERRED from their places). No graph of the install sends 0x7C8 to them or
  to the units in the mission (senders: Pulse Bomb, Shield Bash, the hack terminals, B.O.B....): the mission's code did, with
  anim aliases of the props' and units' animation sets that are not read yet (next step: read the definitions' anim alias
  tables, then send 0x7C8 to a prop and to its riders).
- Challenge rules (F): only their flags (above) are in the data; no graph reads #28295e/#28773e/#34923e but 0x100B's
  achievement criteria (exhaustive over the 1,587 graphs of the XML). The rules themselves stay unbuilt.
- Mid-mission cutscenes: none; the 177 movies' references are exhaustive (above), and the only AnimatedCamera states of the
  mission's graphs are the line-up rig 0x14A0 and 0xF45 n110 (0x9DB, sent by no mission graph).

Exhaustive evidence: every STU asset of 136 types (all but textures, sounds, models, animations, materials, movies themselves
and map chunks) decoded and searched for the 177 movie GUIDs: 15 hits, all in 0x100B, 0xD28, 0x197B; the 0B6 headers read
for size and length (the six 1080p movies with their own audio: 0x1EC 158.6 s, 0x1E 119.3 s, 0x149 97.3 s, 0x1EB 86.9 s, 0x119
53.5 s, 0x14A 30.8 s). The lobby capture (`retail_templates.json`) and Menkai's server name nothing of the mission.

## Round 5

Bench-proven (`match/retribution_downs_test.go`, `retribution_breach_test.go`) unless marked.

- Incapacitation (DATA, graphs 0xF45, 0x125E, 0x125B, 0x100B): the mode record's team 0 body script is 0xF45
  (local asset inspection, m_teams[0].m_bodyScript); its entry sets #8837 = 45 and plays 0x125E for the body's life.
  The server does not run body scripts of modes, so it plays 0x125E itself on each new body of a mission player (`match/downed.go`)
  and gives no respawn. 0x125E then does the rest: dead (#478e) and #10335e set (0x100B n122, 3 s into the play stage), its
  countdown #8836e runs from 45 s; teammates within 10 m get 0x125B, whose held 0x9FB (within #422 = 3.2 m) fills #9841e up to
  #9842e = the difficulty's base revive time (STUConfigVarDifficultyNum: 3, 3, 4, 5 s) + #688, which each down raises and which decays at 1/30
  per second (so the revive time grows with each down: DATA). Full, the server revives the body where it lies (0xF45 n6's resurrect);
  at 0 the body sends 0x709 to the mode and 0x100B n24 -> n25 -> n130 sends the game over (lost). Water: the map's kill volume 966
  (three boxes under the canals) kills (a down), and 0x125E's raycast/teleport (n6, n80) is meant to put a body that fell back on
  its last ground (DATA for the nodes; not bench-checked that the server moves a dead body so).
  Server-side changes this needed: count(entity) is 1 (0x125E n51 counts the reviver 0x125B passes as its own entity; INFERRED),
  STUStatescriptStateBridge entered by its in-plug follows its out-plug (INFERRED from the plugs; 0x100B n25), STUConfigVarDifficultyNum picks by the mission
  difficulty (field order INFERRED).
- Difficulty (DATA): 0x100B n322 sets #6751e from STUConfigVarGetDifficulty and n77 maps 0x195E/0x195F/0x26DF/0x1960 to #9948e 0..3 (Normal..
  Legendary); the server answers STUConfigVarGetDifficulty with the card's identifier (`archives.Mission.Identifier`). The team score (0x1462,
  kill points by tag 10/30/80/80/250 times 1.1/1.5/2.0/2.7 by #9948e) now scales by the card; it was always Hard before.
- The breach and the objective HUD (re-examined item 7a: NOT impossible). 0x105C's phase driver STUStatescriptStateAIMissionFlow and its steps
  STUStatescriptStateAIMissionFlowObjective / STUStatescriptStateAITask / STUStatescriptStateAIObjective / STUStatescriptActionSendAIObjectiveComplete / STUStatescriptActionSendAITaskComplete are now modelled (`script/nodes/objective.go`, INFERRED
  from the plugs: a step runs its graph as a child with its schema texts, follows m_onObjectiveActivatedPlug on begin and m_onObjectiveDeactivatedPlug on end, and ends
  when the child completes). The phases are the data's, with their own texts (strings 07C): 0 "Place Breaching Device"/"Breach"
  (0x1424), 1 "Survive Until the Breach" (0x1428), 2 "Head to the Extraction Point"/"Rendezvous" (0x14D9), 3 "Survive Until
  Extraction" (0x1428), 4 "Dropship Incoming"/"Get in the Dropship" (0x1458). The server sends 0x85A 1 s into the play stage (the
  phases' start, 0x105C n0; no graph sends it: INFERRED native), runs the breach prompt 0x144E and the dropship 0x146E as shown
  objects, tags the prompt 0x53A (0x105C n70 finds #13847 by it; INFERRED: no placeable carries it), and lets an object launch on a
  player (0x144E plays 0x144F, the PRESS-interact state, on the players by it). Pressing interact there places the device (0x144F
  -> 0xA05 -> the prompt's #13627e -> 0x1426 completes 0x1424); the graph's own arming charge (#154) and the door blow (n145 ->
  0xA08 to the prompt, n190 the explosion) follow. What the native code did and the server now does (INFERRED): 0x9EA when the
  charge is full and when the last area's waves are down; 0x70D (an objective part done) when the last area has begun
  (rendezvous; the zone 0x14D4 is tagged 0x55D for it) and when a living player is at the dropship; the old extraction win stays.
- Callouts: each unit's arrival is sent to the mode as 0x6B0 from the unit's body; 0x105C n105 plays the sniper's, assassin's and
  heavy assault's lines by the unit's tag (INFERRED that 0x6B0 is the spawn). The phase voice lines of 0x105C (n14-n17, n63-n65,
  n80, n88-n93, n106-n110, n143, n212) now play because their phases run.

Not done, with the evidence:
- Boats and dropships as vehicles: the Boat 0x1F9 and Gunship 0x1C7 bodies have no mover and no graph that moves them; no
  placeable of the map is a boat or a Talon dropship (only the escape dropship 1802). The units still come at the docks' AI points.
- Challenge modifiers: the three cards' rulesets (0xFD "Retribution Crits", 0x103 "Retribution CQB", 0x12F "Retribution Sympathy")
  carry no config values (reference/brawls.json), so the rules were native; the wiki rules (crits only, close range, heal from
  damage) are not built (combat has no damage hook for them).
- Opening cinematic (7b), superseded by round 6 (it is the movie 0x0AD...149 that 0x100B n163 plays): unchanged from round 4's finding (no Antonio scene, movie or narration asset found); the phases' own
  lines and the intro line-up rig remain what plays.
- Difficulty profiles (7c): unchanged (empty with the tree's reader); the difficulty now reaches the graphs through the identifier.
- Rewards/achievements/XP: the end comes from the graphs (0x100B game over); no lobby-side reward code exists on main for missions.

## Round 4

What changed (bench-proven unless marked):
- A mission unit walks to its area (archives.Area.At) while it sees no player, round the map's walls on the AI players' ways
  (botWays, wide), instead of to the players' start, where every unit of round 3 went (live: "the bots look lost").
- A unit's ability taps are the logical buttons its own AI graph presses (STUStatescriptStateAIPressButton, the AI's button, in the parent
  definitions' graphs; DATA): the Trooper's 0x102F and the Heavy Assault's 0x1150 button 31 (command bit 0x800) and 35
  (Ability1), the Sniper's 0x1127 buttons 15 and 16 (action bytes 1 and 2), the Assassin's 0x1158 button 36 (Ability2), the
  Enforcer's 0x13EA none. Which body graph takes each button is the data's (0x102E fire 20 and reload 14, 0x114F 20, 0x1157 36,
  0x13B8 20, 0x13EB 20); when they press is the server's pace (INFERRED).

What the data shows cannot be had from it, with the evidence:
- The units' behaviour itself (cover, advancing, picking a target, when to roll, grapple, pin or charge): the AI graphs on each
  unit's parent definition (0x102F, 0x1127, 0x1150, 0x1158, 0x13EA, and 0xC83, the "unstuck" graph that presses the movement
  buttons 7 to 10) are made of the AI's configuration states (STUStatescriptStatePathGoal_DistanceEnvelope behaviour scorers, STUStatescriptStateAIBehavior controller
  behaviour, STUStatescriptStatePathConstraint_TowardTarget target position, STUStatescriptStateAIMoveDesire move), which the role table's evidence and the client show to be
  plain states whose fields "are read by server code the client does not have" (the client builds them as its shared stub). The native AI that read them is not in the install; the server's AI players stand in.
- The breach: 0x105C's driver is STUStatescriptStateAIMissionFlow (n1: a phase state with six subgraph plugs, the phase in #13601, done to n98),
  whose phases are STUStatescriptStateAIMissionFlowObjective sub-script states (n9, n11, n12, n13, n58: each plays a graph such as 0x1428 and has two
  outcome plugs m_onObjectiveActivatedPlug and m_onObjectiveDeactivatedPlug) over graphs with further unmodelled classes (STUStatescriptStateAITask, STUStatescriptStateAIObjective in 0x1424,
  0x1428, 0x1458, 0x14D9). Neither class has a client class beyond the stub, and no graph names which outcome plug fires when,
  so the device's arming, its waves and the door are not modelled; the STUStatescriptStateDebugMenu states (0x105C n37, n169, n197; 0x100B n174)
  are lists of unlabelled jumps to the mission's steps (stage 2, 3, 4, the entity creates), a developer's step list, not the
  breach's driver (INFERRED from their outputs).
- The opening cinematic: no graph of the install plays an Antonio scene or names Antonio, and no movie (0B6, 177 in the
  install) is named for it; the camera rig 0x14A0 is also the Practice Range's hero camera (0x297B sends its 0xA31 and 0xA30
  there), so it is the hero line-up's camera, not the cinematic. INFERRED: the cinematic was played by the native mission code
  from assets this pass did not find.
- The difficulty profiles (four STUAIDifficultyProfile per unit, 0B5 assets 0x68, 0x6C, 0x6D, 0x6E): the tree's STU reader
  dumps them as an empty map, so their values are not read; difficulty stays a trooper more per step and the AI skill.
- Incapacitate/revive, the boats and dropships, the challenge modifiers, the dialogue triggers, the objective HUD, the
  end-of-mission rewards: not built in this round (no driver for them is in the data read; the dialogue's 41 messages and the
  HUD states are listed above for the next pass).

## Round 3

- The start: the map's four markers tagged 0x310 (placeables 438 to 441 at -133.0, 3.8, -103 to -98.25, the tag the mode
  graphs' spawn pickers search: 0x100B n22), in Antonio's office beside the intro's camera rig. Round 1 and 2 started the
  players at the map's 0x7A4 anchor in the middle of the map, far from the breach.
- A mission unit's body create carries the team word and the health only, as a training bot's (no hero component 123), and no
  player entity (round 2). Round 2 live: still no unit drawn; which of the two the client refused is not read (INFERRED).
- The waves are areas (archives.Area), retail's order: the mansion (the breach), the walkway (a sniper), the docks (three
  boatloads of two troopers and an enforcer), the hall, the bridge (an assassin), the gallery (a heavy assault, then troopers and
  an assassin), the courtyard and the rooftop hold (troopers, enforcers, a sniper, a last heavy assault); each area's units come
  at the map's AI points (0x176 tagged 0x508 or 0x565, which the units' behaviour graph 0x13C3 searches) nearest it; an area
  begins when the one before is cleared and a player comes within 30 m; the mission is won at the extraction dropship's place
  (placeable 1802) once the last area is cleared. Areas' centres and compositions: INFERRED from the retail flow; points: DATA.
- The breach (bench): at the play stage 0x105C counts the players near the device (its FindEntities, #8892) and goes on to its
  sequence state STUStatescriptStateDebugMenu (n37, n169, n197), which the server does not model: a state with a list of action outputs
  (m_pulsePlugs) and state outputs (m_subgraphPlugs) whose choice field is not read (the same class in 0x100B n174 lists the stage
  changes 2, 3 and 4 and two entity creates). The prompt 0x144E plays 0x144F (LogicalButton 30, the interact key, modelled) on
  the players near it; on the bench it was not seen on the player's body. Whether the device can be planted live is a live check.

## Cutscenes and set pieces found (round 2)

None is a movie (0B6) or a graph named for a cinematic: the mission's scenes are the map's placeables of the mode's layer 0x2F4A
and the mode graph's held messages. The tree's map data had left 54 of the map's placeables static (made with no graph); the
map's objects are extracted again (`cmd/extract-objects`, Rialto night only), so the server now makes them with their graphs:
- the start's camera rig 0x14A0 (placeable 647, definition 0x247E, at -133.8, 3.8, -103.4: an AnimatedCamera, client-only,
  started by 0xA31 and moved by 0xA2F/0xA30) and, at the same spot, the four hero line-up entities 0x1465 (placeables 808,
  1595, 1952, 1104, slots 0 to 3: a cosmetic entity of the slot's hero, shown on 0xA12, which the mission's controller 0xF44
  holds, and 0xA0F, which 0x100B n188 holds): the mission's intro line-up (INFERRED from the graphs);
- the escape's dropship 0x146E "Get in the Dropship" (placeable 1802, definition 0x229B): its animations and effects on 0xA18
  and 0xA1A, which the objective graph 0x105C sends (n79, n77) and 0xF45 n156 takes;
- the breach prompt 0x144E ("PRESS %1$s TO START BREACH", placeable 2580), the zone 0x14D4, 0x14E1, 0x1503
  and 78 placeables of the set dressing graph 0xF65;
- the mission's dialogue 0x3F2 "Retribution" (138 nodes, 42 voice-line states), which 0xCBB plays on the mode entity, on the
  messages 0xCC to 0xD7, 0x11F to 0x122, 0x668, 0x66C, 0x6E0, 0x6E1, 0x811, 0x917 to 0x933, 0xEDF;
- the end sequencer 0x180A (the result banner and the end's steps; the server plays none of it, gap-match-end).
What plays now: the line-up and camera graphs and the dropship are made and run on their entities; whether their messages
come is the graph flow's (0xA0F at the stage after the breach, 0xA18/0xA1A from 0x105C). Not bench-proven that any is drawn,
nor which dialogue messages the game's mission code sent: a live check.

## Missing (gaps)

- The mission's own flow past the breach (whether 0x105C's prompt can be pressed and what follows), the
  intro/outro (the end sequencer 0x180A plays only in the game), the Antonio finale: they wait on messages of the game's mission
  code (0x100B's entries for game messages 0x685, 0x6D5, 0x691, 0xA0F...). Which ones and in what order is not read.
- The units' real behaviour (cover, the Assassin's leap, the Heavy's charge, the Sniper's laser, the Enforcer's ring volley
  pattern from the port): they play as generic AI players; their own body graphs run but nothing synthesises their abilities.
- The difficulty's effect on the units: their damages are read and applied since round 22 (archives/profiles.go); the 23 values
  every profile shares (the native AI's) are not interpreted.
- The vehicles and the Gunship/Boat set pieces; the challenge missions' modifiers (crits only, close quarters, the healing rule).
- Achievements and rewards of the mission (the lobby counts nothing).
- From pull request #79's port not taken (pack-vm-port diverged by 800 commits from main): `.bot`'s name/list/remove options, a
  body's create carrying only its definition's components (3ff8852c: the live failure with component 123 on NPC bodies), the
  spawned message and dead flag for NPC scripts (631e8b03, d63a5d9f), the ring volley (be5770b1), the PC type table (b4e6a3ff).
  Each is a live check for the Talon bodies here.

## Live checks

Queue a Retribution card; look for: the loading screen ending (the gate of m_showLoadingScreenUntilScriptIssuesGameModeReady), the hero select offering four heroes, the
start point on the map's ground, the Talon bodies drawn (models and nameplates) and shooting, waves coming, and the result screen.

## The port onto main (November 2026)

Main's server rewrite (#110) and CASC authoring (#111) came in by merge. What changed for the mission:

- Graph data, collision and comms now come from the install at start (`gamedata`, `local/cache`, DecoderVersion 86, which adds `voice_overrides` and `conversations` to the comms); no graph file ships.
- The mode graph, the map objects and each player's controller run on the server from their graphs (main's `controllergraph.go`, `spawnflow.go`, `modeplay.go`). So the hand-written mission frames are gone: the line-up, its camera 0x297B, the skip vote 0x1194/0x1195 and the body's spawn are 0xF44's own, with the fallbacks of `match/lineup.go`. Rounds 7-20 and 47's frame-level findings are history.
- Main's sequencers (`nodes/steps.go`, verified in client behavior) replace `objective.go`'s phase driver: an objective's `STUStatescriptActionSendAIObjectiveComplete`/`STUStatescriptActionSendAITaskComplete` finish the card or part that runs it, and the sequencer takes its next step when that has ended (INFERRED; the input plug has no link in the data). 0x85A comes in on n1's `m_nextObjective` and begins it.
- `STUStatescriptStateDebugMenu` is a plain state again. Main's reading (begin everything it holds) set the stage to each value in the first frame, 0x100B's n296 ended the mission at once; it exists only in the missions' graphs, as a designers' menu (INFERRED).
- The units keep `match/unitai.go` (the tree's own rules, not main's AI engine) and `bots/path.go` (not `nav`). Main's Spawnable, NPC bodies, pool states and placement aim replace ours; ours for hero AI (`heroai`, `herobotai.go`), bots' graphs and Shadow Step's ledge search are removed.
- Round 49's unfinished work is in: no kill feed line for a unit, every player's stat slots on every client, the padlocks' star limits, the revive drone's offset, the stats of the mission's boards.

## The first live run of the port (a784ace5)

Main's graph-run controller 0xF44 did not work live: no actors, buttons that sent no pick, and DEFEAT at the select's end (20:54:00 the pick time, 20:54:05 stage 3 with no bodies, 20:54:08 0x100B n18 found no living player). A mission's controller is the hand-written frame again (`controllerFromGraph` false, `heroselect.Mission`, `lineup.go`, `retribution47.go`): the pick is kept, told to the graph, and each player's body comes in the tick the graph plays, picked or not. Bench gate: `retribution_gate_test.go`. The indexed sequencer now begins one card at a time, so the objectives' presenters do not overlap. (The game setup's ruleset went on by default here; see the next section.)

## The second live run of the port (e1750905)

Live 21:43-21:54, both clients: no actors, a fixed view of a wall, four SELECT buttons that sent nothing (the server logged no 1361), STRIKE TEAM with "?" and a banner "WAITING / UNSPECIFIED"; the mission started at the timer's end. The bench passed: it held that the actors' and the camera's states ran and that a chunk went, not what the chunk held.

Run on both trees, the same two-player bench dumped every record each client is queued, decoded as a client decodes it (8a0ca2a5, the build that played the line-up, against e1750905). The differences, DATA:

- The four actors' 0x1465 frames held only #39: #940, #1206, #8172, #13936, #13937, #13940, #13941 and #14208 were gone. The camera's 0x14A0 lost #14132 and #14133. Main reads a map's objects from the install (`graphmap/placeables.go`) and leaves out an override of a class it does not list: hero, skin theme, entity definition and animation are the classes round 7 added to the old reader. 0x1465's CosmeticEntity draws #1206 in the skin #8172; 0x14A0's AnimatedCamera takes its clips from #14132-#14134. Read now, DecoderVersion 87. INFERRED: no clip is the fixed view (the rig's origin); the SELECT's silence follows from the actors' missing heroes (288B sends the pick's hero from client-only nodes).
- The map's own entity (main's `startMapEntity`, here 0x31A as A0040000) runs Waiting For Players 0xC36 and 0x10F. Its C36 waits for 0x830, held only by 0x1C7, which is not among the graphs the mission's mode runs at its start (INFERRED that it never comes); the entity's life ended 83 s in. A mission makes none now. INFERRED: this is the banner; main's own note on w103 saw the same text from those graphs.
- The controller frame had lost #31435 (main: the client's own). A mission's frame sends it again; the rest of the frame is the same bit for bit but the skip vote's #7566 (round 49).
- 20301's team had lost the story's roster. It is back, in the order of `archives.StoryHeroes`, where the old build listed the same four in another.
- 20301 named the ruleset (on by default since e1750905, never with the roster in the game). It is behind `OPENWATCH_EXP_RULESET=1` again, as in the build that worked: the Blackwatch loading screen waits for a run with the line-up proven.

Differences left, not suspected: component 64 of the player creates (round 49's stat slots); component 114's third field; main's extra objects made for the clients (0x423 0x57E 0x71D 0x8AD 0xB33, graphs 0x15D1 0x14D4 0x0E66 0x14E1, and 0x229's graphs); mode variables main sends and the old build did not. The reader's change gives other maps' objects the same classes of override (0xC6E, 0xB4A, 0x224, 0x12B7, 0x18C6), as the data says.

Bench: `retribution_gate_test.go` now reads what each client was sent (`checkLineupOnClients`, package clientview); every check fails on e1750905's code. Live still decides the view itself: the camera's pose, the actors' draw, a click's 1361.
Main's graph-run controller 0xF44 did not work live: no actors, buttons that sent no pick, and DEFEAT at the select's end (20:54:00 the pick time, 20:54:05 stage 3 with no bodies, 20:54:08 0x100B n18 found no living player). A mission's controller is the hand-written frame again (`controllerFromGraph` false, `heroselect.Mission`, `lineup.go`, `retribution47.go`): the pick is kept, told to the graph, and each player's body comes in the tick the graph plays, picked or not. Bench gate: `retribution_gate_test.go`. The indexed sequencer now begins one card at a time, so the objectives' presenters do not overlap. The game setup names the card's ruleset for the loading screen by default; `OPENWATCH_NO_RULESET=1` leaves it out.


## The second live run of the port (e1750905, 2026-11-03 21:43-21:54)

- Item 1, the revive that does not finish. DATA (live_main2, match A2C3): an Enforcer killing one player at 21:52:44, revived at 21:52:49, then his commands held no movement key for about 2,300 frames (f36040-38400) and his server place stayed (-127.35 3.75 -110.83) while the units shot him. DATA: 0xF45 n6 is a Respawn with m_isResurrection true (the XML, in place); docs/KNOWN-GAPS.md (2026-10-23) has a respawn on the body that died tried and taken out, "the client keeps a death of its own". INFERRED: the same death is what held that player down; main's `died` also sets #478 on the body, which the old revive left on, and 0x125E's lying Anims n2, n3 are remote states on while it is. DATA (bench, the old revive at e1750905): #478 stays true, 0x125E's countdown runs on and reaches 0 and the mission is over 48.6 s after the kill with nobody dead, which is the losses of A2C3 (killed 21:52:44, over 21:53:36) and 3626 (killed 22:45:13, revived 22:45:26, over 22:46:03). FC15 is not this: one player had left at 22:46:24 and the Assassin killed the last one, in the tick before the end. Now `stepDowned` makes a new body at the place, as `controllerRespawn` does, and tells it spawned; `Combat.Revive` is gone. Test `TestARetributionRevivedPlayerStandsAndWalksOnANewBody` (the mission goes on past the 45 s). Not kept: #688 (n56, what each down adds to the next revive) starts from 0 on the new body (a `shortcut:` in `stepDowned`). Not checked in game.
- Item 2, the units' bars (live_main3: every special). DATA (bench, the client's copy): a unit's pools are its 0x0E62's and 0x143A's HealthPool states (Enforcer 250 + 100 shields, Assassin 400 + 100, Sniper 300, Heavy Assault 6000, Trooper 200 on the server's vitals), which begin around the create, so their update reached nobody, and `bodyComponents` wrote `Player.pools`, which main has empty for an NPC: the create held a health part 0/0 numbered 1, the number the server gives the shields, and a first hit sent the shields alone. INFERRED: that is the bar all blue, and the shots that did not seem to land are the shields taking them, or a client with its health at 0 refusing its own hit effects. Now the create holds the pools as they are and the client is sent them as it first has the body (`Vitals.Whole`, `healthComponent`, `tellNPCPools`, for NPC bodies only). Open: this explains blue for the two with shields; on the wire the Sniper and the Heavy Assault differed from the Trooper in nothing (DATA), though every special runs a remote-synced 0x143A HealthPool state and the Trooper none (n2's switch, n15). Whether the client acts on that state is not read. DATA (bench): real shots hurt each of the five, shields first; DATA (live_main3, match FC15): Enforcers killed 11 times by the one player left, hits 80-100% of shots in most windows, so the server takes the hits the user does not see land; no invulnerable state, hit volume or filter separates it from the Trooper on the server, and the live log has "Test killed Enforcer" at 21:46:55 and 21:47:40. Test `TestARetributionUnitsBarsHoldTheDatasPools`. The client's own hit test was not read, so "sometimes do not register" may have another part.
- Item 3, desyncs. DATA: the log cannot place them. The correction records of the run are the server's moves (`[correct]` at 33165, 38500, 38717, all on one player's body and each 1.5 s after he made the entity 0x1F0E, at 21:52:01 and 21:53:30: INFERRED, an ability the server moves him by, not a collision), in `server` mode a collision is never corrected, and the positions are one a second. What was fixed is read from the code:
  - Other players' bodies, a mission's units above all (they are players here, not `m.bots`), stood in the mover's step where the server has them now. Main's rule for what a client poses (`bots_seen.go`) names no kind of body, and the tree before the merge rewound them. Now each viewer keeps a ring of each body's records (`sawBodyRecord`) and `obstaclesFor` poses the capsule by it (`bodyAsSeen`): the view delay back, the earlier record whole across a teleport, a killed body solid until the record that says it is dead. Main's soft group for allies (`Obstacle.Friendly`) is the old rule's, so it is not ported again. Test `TestARetributionBodiesStopThePlayerWhereItsClientPosesThem`. INFERRED: that this is what the user saw.
  - `Mover.ShownVelocity` is back in `movementOf`: the other clients get the step a blocked body made. Test `TestABlockedBodyIsShownTheStepItMade`.
  - Mission props: not changed. DATA (bench, the map's solids): the arrival door 0x2314 (placeables 501, 1174, 1590, 2030, 2271, 2402, 2464) and the ship 0x229B have a shape of mask 0x88, which stops team 0 and not team 1: the one-sided solids, from the data, the same for both sides of the wire unless the client's team proxy differs (not read). Of the places a body stalled with its keys held, only those at the shut breach door 2366 (-90.4 2 -100.7, -90.3 2.8 -99.6) have a solid within 1.5 m; the others have none, so they are units, a teammate or the map. No prop is shown to differ between server and client.

## The third live run of the port (live_main4, 2026-11-03 23:35-23:44)

Bench-proven unless marked; tests in `match/retribution_units_test.go` and the rounds' own files. Nothing checked live.

- Moira. DATA: none of the three kept live runs of the port played her (live_main2 Genji and Reaper, 3 Reaper, 4 Reaper and Cassidy), so no log names an ability that failed. DATA (a kit script of 1,836 frames in a practice match, on origin/main and this tree): every state of her body, her health and ult, and all 31,860 entity updates to her client, an ally's and an enemy's (chunks, movement records, creates) are byte-identical. In the mission her kit's states match too but for her target's; main's Moira tests run in the mission pass but for three whose scene needs main's flat floor or wall. DATA: there, Coalescence hurt an enemy player at 2.5 times its data's 70 a second (175), healing at its 140; not chased (no unit was measured). The cause of the user's report is not found. What differed from main beyond the mission is now scoped to it: `ShownVelocity`, the bodies' ring and rewind, and a SubScript's schema values (289 nodes of hero graphs read them). Left generic: `count()` of one entity is 1 (expr/eval.go; the wire above shows no change for her).
- Heavy Assault, DATA (bench): main models 0x1408's movement mods, so the mover ran the unit at 15 m/s under `stepCharge`'s 16: 31 m/s, 60 m in the 2 s. The step is now what the mods leave of 16 m/s. n9's wall test ended the charge alone: its states ran on 1 s with the speed and the pin (14 m further, then the player snapped 14 m). The end now takes the graph's hit path (#559) with its 2 s recovery, in which the unit stands and still fires (`standUntil`; before: `heldUntil`, the user's "idles after a pin"). CODE: the rays n168, n170 are of m_type 1, which the client's cast takes to the map's navigation, so a hit is the mesh's edge; cast on the surfaces from the feet they met the floor wherever it rose a centimetre and ended the charge after a metre. Such a cast now asks whether the ground goes on (`navRay`, INFERRED its 0.9 m step). INFERRED: an AI's wall test leaves out bodies (its target ended the charge short of the grab).
- Riders, DATA (bench over the map's collision): a passenger's ground search found its own vehicle's hull: a gunship's riders stood on it 0.1 m under their seats and flew off with it, into the canal 40 m on; a boat's stop read as ground, and its riders stepped into the water. The search now leaves the vehicles out (`offVehicle`), and a boat's riders go over the side toward their goal.
- Ropes: a rig's unit slides at one speed, 1.75 s to 1 m over the floor, then falls (`slideFraction`; DATA the 3 s of the rig's ropes, INFERRED the numbers). A gunship's belly drop stays a free fall. The zip-line props' units are unchanged: round 47 never touched them (DATA: they play clip 0x569, 1.47 s, at the low end, and no `stepRope`). INFERRED that the user's "zip-line" is the rig.
- Hits, DATA (bench, each unit's hit volumes scanned from 8 m): under the Enforcer's walking clip 0x5190 all 13 volumes lie within 0.3 m of its feet, so a shot through its chest passed. Volumes under half the body's height now give way to its capsule in a mission (`volumesOnTheFloor`; a `shortcut:`, the clip's real pose not read).
- The flow field: `ahead` stayed on a unit's own point where the next was a diagonal past a door's jamb (the gallery door 454).
- Desyncs, DATA (live_main4 game 1, Reaper, about 500 s): 38 movement mismatches. 10 carry, the teleport counter, each a jump of 14-35 m (INFERRED: his Shadow Step), 19 are level velocity differing, in runs of up to 80 frames at gaps under 7 cm (f7559-7642, f15851-15872), 9 others, among them a server launch of 21 m/s no client predicts (f30180). INFERRED: the velocity ones are contacts with a body; the CSV has no other body's place, so this is not shown, and nothing was changed for them. 1,160 of 4,229 statescript undos changed state, mostly his weapon graph 0x44's own variables, no unit's.

## After the PR opened

- The ruleset goes out by default (live: a mission loads and shows the Blackwatch loading screen); `OPENWATCH_EXP_RULESET` is gone.
- A server with no kept correction switch runs `always`: `server` is for watching prediction on a local server, and this one is played over a network. It applies to every mode. `--correction` or `OW174_CORRECTION` still choose.

## The leftovers list (2026-11-07)

Live runs with autotest on this PC at 150 ms latency. Tests named per item, each failing without its fix.

- End board. LIVE: the client's snapshot (mode graph 0x100B n234, at the match's end) keeps no row for a player whose component 75 field 4 (+240) is 0; the row's binder takes its portrait from that STUSkinTheme. `possessionOf` now sends field 4: the skin theme, else the hero's GUID (a `shortcut:`, no default theme table). LIVE: every row and its portrait show. Test `TestARetributionEachClientEndsWithEveryPlayersRow`.
- Emotes. LIVE: the emote 0x23A n2 multiplies the throttles by #2101, which nothing writes; the client reads it as 0 and holds the hero, the server read "no value" and let him walk, so every emote snapped. A movement mod's value variable with no value now reads 0 (`statescriptMovement`). A plain emote holds the hero about 219 frames, as the client predicts. Test `TestAnEmoteHoldsTheHeroAsTheClientDoes`.
- Genji's first shot after spawn (empty clip, a stray reload). LIVE and CODE: an undo puts back a variable's old value from the instance's shadow table (instance; undo, record); a variable with no entry is undone to no value. The first owner frame empties the table. A packet's write fills it only when it changes the variable (= (inner, inst, var, changed)). The full frame held every value, so the first owner frame's same values changed nothing and the table stayed empty: the first undo of #53 (clip) left it with no value, read 0. `TreeFrame` now sends the instances without values; the first owner frame gives them as changes, which fill the table. Generic: every hero's first predicted write. Test `TestTheFirstOwnerFrameGivesTheValues`.
- Reaper's Death Blossom. LIVE: 0x44 n85/n86 draw random values (#8, #10). The client's statescript RNG is SFMT seeded from `time` and never synced, so the server's draw never matched and each frame overrode the client's: 60 real rollbacks in one ult. A variable whose last SetVar drew a random number (`runtime.Var.Drawn`, counted by `Component.Draws`) is now left out of a body's snapshot (`driver.putVar`). LIVE: the server no longer sends #8/#10. Left: the client re-draws on its own re-runs (harmless); the server sends state 79 of 0x44 (n79, a server-only ModifyHealth) and n76 differs, 10 times in a run. INFERRED: what the user saw as the ult's desync is one of these; not identified. Test `TestADrawnVariableStaysTheClients`. SUPERSEDED (s108, 2026-11-08): CODE: the client keeps no draw of its own through a confirmation; its undo (case 2/3) puts back the shadow table's value, none for a first write, so left out the variable held no value on the client (Ashe's reload #8743, play6: 97 rows x/FF). Drawn variables go with the server's draw again. Tests `TestADrawnVariableGoesWithTheServersDraw`, `TestADrawnVariableARunningStateReadsGoesWithTheServersDraw`.
- Biotic Grasp. LIVE (before the Genji fix): the client predicted no target in F76 #375 (n208 TrackTargets) at the first grasp's start while the server held the unit, 3 rollbacks; the same first-write undo as Genji's clip. LIVE after it: no #375 mismatch in two grasps of 6 s; left 18 one-frame rollbacks (the beam ray n54's #14517 3 times, #11999, end-of-grasp anims).
- Teammates' cards: the user saw the portraits during the autotest runs (2026-11-07). The card is 0xF45 n96 STUStatescriptStateUXMatchPlayer on each body; its portrait STUConfigVarGetHeroIcon(STUConfigVarGetEntityHero(STUConfigVarGetPrimaryPossessedEntity(#3179))), whose 93DCDDFD reads component 75, else 123. The server sends 123 on bodies and 75 on the player: on paper fine.
- Touching units. LIVE (150 ms, Moira walking into moving Trooper/Enforcer units, 7 times): 112 movement corrections, each 1-2 mm of place or 0.003 m/s of velocity, in runs of up to 47 frames while she stood against a unit; each replayed her commands and rolled her scripts back. A standing admin bot gave none. The client poses a remote body a few millimetres from the server's pose (the rule of bots_seen.go, MEASURED 0.50 cm), so the two solves of the contact differ. In always mode a state next to another character (`mover.Snapshot.NearBody`, 0.3 m) is now not sent but counted as sent (the ack goes on); a server-moved state still is. LIVE after: 26 (one run of 21 frames as a contact ended). Tests `TestASnapshotNextToACharacterIsNearBody`, `TestAStateNextToACharacterIsNotSentInAlwaysMode`. INFERRED: the server's place of the player can stay up to a few millimetres off the client's during the contact; hits on her use the server's. The millimetres are found (seen probe, 2026-11-07): the step's sample (with its flag) rounds each record to the 1/256 m grid (floor(x*256+0.5) in float32) and blends in float32; the server now does the same (`bots_seen.go stepGrid`), and LIVE its pose of a walking unit equals the client's to the bit (39 of 39 step samples; before, 1-2 mm). Test `TestTheStepsSampleTakesTheRecordsOnTheQuarterMillimetreGrid`. NearBody stays: no run yet had the player against a unit with it off. Open, not bots: Moira pressed against the Practice Range wall near (52.5, 1, 26) gives 79-147 corrections, the touch flag (0x20000) set on one side only.
- Players left behind at the hold (s95, PvE list: "stuck before the final phase in the 'spawn room' if someone triggers the end battle scene and others are still behind as the doors close"). DATA: the hold phase (0x105C n942, 0x9E5) applies 0xA79 to #14387 (the zone 0x14D4, placeable 1406, tag 0x55D) for as long as it lasts (n986); 0x14D4 n5 -> n14 tracks every player outside its volume into #375 and n24 (TeleportTo, every 1 s while any) moves them to the zone's place, and n48-n85 remove the Talon units outside it. The server moved nobody: TeleportTo took only a list's first entity, and a map object's graph could not move a player (`objectHost.MoveTo`). Now every entity of the list moves (INFERRED: the client's TeleportTo moves nothing, so no client code settles first-or-all) and a map object's move of a player is a server-forced move (`forcedMove`: break counter raised, the owner's records sent). Test `TestS95HoldPullsPlayersLeftBehindIntoTheZone`. LIVE 2026-12-30 (match 2EBB): the zone moved bodies as the hold began, the player already in it. A downed player was still left out: `Pawns` showed a map object the living alone, and n1's filter refuses no dead body (DATA; 0x125B n0, the same class, finds the downed by the dead bit). On the bench he bled out behind the doors and the mission was lost. `Pawns` now holds a mission's downed players with their dead bit. A down's safe ground (`bodyDepth`) is 1.68 m over the kill volume, not 2 m: the rotunda and the terrace read as not safe, and 0x125E n80 put a player downed there back in the street. Tests `TestARetributionHoldBringsADownedPlayerIn`, `TestARetributionPlayerDownedOnTheTerraceStaysThere`, `TestARetributionHoldBringsTheBodyguardsIn`.
