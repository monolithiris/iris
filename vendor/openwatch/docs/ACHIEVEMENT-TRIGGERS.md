# Achievement triggers of the modes that do not play yet

For the builder of a mode. Each row says which graph node earns the achievement, which game event must happen for it to
fire, what the server already does with it, and what the mode's builder must make happen. Node numbers are positions in
the locally generated graph cache (`local/cache/graphs-*.json.gz`). Open work is in
[KNOWN-GAPS](KNOWN-GAPS.md) (gap-achievements, gap-achievements-live).

## What every mode gets for free

| Trigger kind | Path on the server | Proof |
|---|---|---|
| Criteria action in any graph (mode, controller, body, aura, map object) | `comms.go speakFor` to `match/achievements.go noteCriterion` (skips custom games, bots, players with no account) | Lockdown (mode 0x100B), Bounty Hunter (controller 0xF74) live |
| TrackStat in a mode graph | `modescript.World.TrackStat` to `match/statuses.go trackStat`, the player's result, the career | `TestARetributionStoryWinTracksTheVeniceStatOnEveryPlayer` (d58af4e67) |
| TrackStat in a body or controller graph | the same `trackStat` | `TestTheControllersTrackedStatReachesItsPlayer` (cee84aa46) |
| A volley's `m_projectileSpawn.m_playScriptOnSpawnedEntity` | `projectiles.LandingOf` to `match/landing.go`, the graph runs on the landed entity | `TestYetiHuntersMeiTrapRunsItsGraphOnTheTrap` |
| "N distinct heroes" rows | career check over the stat per hero | Retribution's 61E / 61F |

So a mode's builder makes the graph run and makes the game event happen. Nothing more is needed for these rows unless the
last column says so.

The "Proved by" column names the trigger contract test (`internal/game/match/triggercontract_test.go`) that runs the mode's
real graph on a bench, delivers the row's game event as the message the graph takes, and sees the criterion reach the
player's progress. Each test's comment says what it sets by hand (a difficulty, a ruleset value): that is what the mode's
missing parts must provide. "Not yet" rows: the
per-hero stat rows (Strike Team, Replacements, Storm Warning, Freelancers) count on the players' bodies, and on a gated
mode's bench the player gets no body (its hero select waits on the mode's script); Handle With Care needs the payload
object (0xD57) to send 0x716 with its health.

## Junkenstein's Revenge

Cards 3C, 3D, 4A, 3E; Endless 43, 44, 49, 45; challenges 16B to 170. Mode graph 0xC8C. All rows fire at game over (n184)
when the defenders won (n85, v8617). v8617 comes from vG8493, which the final-wave graphs 0xCC0 n5 and 0x10E1 n5 set when
the made bosses are gone.

| Achievement | Trigger | Game event | Server already | Mode builder must |
|---|---|---|---|---|
| Survived the Night 21B8 | 0xC8C n86, Hard or higher | win | criteria path | make the AI units (below) |
| Dawn Breaks 2DDB | n124, Expert or higher | win | criteria path | same |
| Held The Door 2212 | n175, Legendary | win | criteria path | same |
| Not a Scratch 21B9 | n89, Hard+, door not hit (n88, vG8439) | win, door never damaged | criteria path | same, door health |
| Unscathed 2E0A | n208, Endless, Hard+, door not hit | Endless win | criteria path | same |
| Hardened Defenders 445D | n209, vG1303 >= 960 s, Hard+ | survive Endless | criteria path | same, wave timer |
| Survivor 2E09 | n252, same at Expert+ | survive Endless | criteria path | same |
| Dawn Patrol 445E | n255, vG1303 >= 1440 s | survive Endless | criteria path | same |
| 6 challenge rows 7E30, 7E24, 7E31, 7E32, 7E33, 7E34 | n287, n288, n291, n293, n296, n294 on the card's rule globals | win the challenge card | criteria path; rules from the card's ruleset | same |
| Four They Were, Six Wanderers | stat 0x450 (n122 TrackStat) on 4 / 6 heroes | win | stat path | same |
| Six They Were | stat 0x57F (n187) on 6 heroes | Endless win | stat path | same |

The one missing hookup (S5): `ActionCreateEntity` with `m_spawnAsAI`, `m_aiHero`, `m_aiDifficulty` (0xCB3 n108 Zomnic,
n110 Zombardier; also 0x1061, 0x1062, 0xCBA, 0xCC7) is not read. `script/nodes/entities.go makeEntity` reads only the
definition fields. Make such a create a unit through `match/unitai.go putAI` (as Retribution's `makeUnit` does) and write
its id to `m_out_entity`, so the graph's own lists see the unit die. Keep Retribution on its own encounter (0x100B n283 and
n284 are AI creates too).

## Freezethaw Elimination

Card 98, mode graph 0x1A59, team body graph 0x1A5A on every body. A freeze is 0x1A5A n39 StateUnkillable at 1 hp, n40
starts the frozen state. All three rows fire inside round 1, so the round loop gap does not block them.

| Achievement | Trigger | Game event | Server already | Mode builder must |
|---|---|---|---|---|
| Thaw-Stopper 81C4 | 0x1A5A n138, message 0x168A, #33419 >= 3 | hit an enemy who thaws a frozen teammate, 3 times | runs 0x1A5A on bots and players | nothing known |
| Relentless Cold 835C | n104, 0x169F with #33632 | freeze an enemy during its ultimate | same | nothing known |
| Snow Trouble, Friend 81C6 | n171, 0x16A2 (sent by 0x1A77 n27) | thaw a player who thawed you | same | nothing known |

## Yeti Hunter

Cards 4B, 5B, mode graph 0x112A, Nepal Village Winter 0x7FD.

| Achievement | Trigger | Game event | Server already | Mode builder must |
|---|---|---|---|---|
| Thinking With Your Stomach 3294 | 0x1131 n16, message 0x8A7, #8980 >= 4 | the Yeti eats 4 meat (0x1143 n15, n27 send 0x8A7) | the mode spawns four pickups and the fourth starts rage in `TestYetiHunterMeatStartsRageAndExhaustedHunterLivesEndTheMatch` | nothing known |
| Rampage 480E | 0x1131 n75, Eliminated 0x93, #6966 >= 3 | 3 kills as the Yeti | criteria path | nothing known |
| Yeti Catcher 3295 | 0x11F2 n86, the trap's master #7059 | Mei's trap (her swapped ultimate 0x11F3 n6) catches the Yeti | secondary fire charges the trap and entity 0x1FEF runs 0x11F2 in `TestYetiHuntersMeiTrapRunsItsGraphOnTheTrap` | a Yeti caught by the trap still needs verification |

## Lucioball

Mode 0x20, cards 35, 132 (Remix), Copa. Hosted, graphs run. Ball object definition 0x15DE (graph 0xC43), goals 0x15D9
(graph 0xC2C), mode graph 0xF9D, player controller 0xFC3 (holds all five criteria).

| Achievement | Trigger | Game event | Server already | Mode builder must | Proved by |
|---|---|---|---|---|---|
| Volley 2AC1 | 0xFC3 n39 (goal 0x83C, v10982) | goal from a touch with no ground 4 m below (0xC43 n66) | the goal chain after 0x11E8 is graph logic | ball physics, the contact message 0x670 to the ball (param v41 = toucher) | `TestTriggerContractLucioballGoalsAndSaves` |
| Safe Hands 2AC2 | 0xFC3 n37, 3 saves (0x83F) with no enemy goal | 3 saves in a row | same | same, ball heading into own goal (0xC43 v8224) | `TestTriggerContractLucioballGoalsAndSaves` |
| Lucio Hat Trick 2AC3 | 0xFC3 n27 (goal, assist, save in one game) | one goal, one assist, one save | same | same | `TestTriggerContractLucioballGoalsAndSaves` |
| Quick Brace 7AA4 | 0xFC3 n48, 2 goals within 5 s | two goals by one player in 5 s | same | same | `TestTriggerContractLucioballGoalsAndSaves` |
| Frenzied Defense 7AA5 | 0xFC3 n52, 15 saves | 15 saves in one game | same | same | `TestTriggerContractLucioballGoalsAndSaves` |

Goal chain: 0xC2C n1 finds the ball in the goal, n10 sends 0x11E8 to it, 0xC43 n94 broadcasts 0x671, 0xF9D scores and
sends 0x83C to the scorer, 0x83E to the assister, 0x840 to all. Missing: ball rigid body, the physics contact listener
(0xC43 n123), contact messages 0x670 and 0x1040.

## Mei's Snowball Offensive

Mode 0x08, card 1F, Ecopoint 0x70D or Black Forest 0x7F7. Not hosted. Mode graph 0xCE4 (stage switch n12).

| Achievement | Trigger | Game event | Server already | Mode builder must | Proved by |
|---|---|---|---|---|---|
| Snowed In 2387 | 0xCE4 stage 4, n95, n97 (n102 for team 1) | win the match without losing a round | criteria path | on the bench 0xCE4 runs its rounds and brings the players back itself | `TestTriggerContractSnowballOffensiveLastOneStanding` |
| Hot Hand 480C | stage 3, n231 / n234, own living list count 1 | win a round as the last one alive | criteria path | same | `TestTriggerContractSnowballOffensiveLastOneStanding` |

## Uprising

Modes 0x0F (story) and 0x1A (all heroes), King's Row 0x6FE. Mode graph 0xD28. Win = game over message 0x71B
with v8617 true (n121). Difficulty vG9948 (0 Normal to 3 Legendary) as in Retribution.

| Achievement | Trigger | Game event | Server already | Mode builder must | Proved by |
|---|---|---|---|---|---|
| Mission Complete 2826 | 0xD28 n156, story, Hard+ | win | criteria path | un-gate, mission facts (difficulty, rules), omnic waves | `TestTriggerContractUprisingWinPerDifficulty` |
| Unit Commendation 2827 | n154, story, Expert+ | win | same | same | `TestTriggerContractUprisingWinPerDifficulty` |
| Distinguished Service 2824 | n159, story, Legendary | win | same | same | `TestTriggerContractUprisingWinPerDifficulty` |
| Handle With Care 2825 | payload 0xD57 n111 sends 0x716, then 0xD28 n141 (payload health >= 80 %) | payload arrives at 80 % health or more, story, Hard+ | same | same, payload escort | not yet |
| Strike Team | stat 0x4AC (n171) on 4 heroes | story win | stat path | same | not yet |
| Replacements | stat 0x4AD (n170) on 8 heroes | all heroes win | stat path | same | not yet |
| Molten Cores 70E2 | n274, rule 0x6E8C (card 119) | win the challenge card | criteria path | same, card rules | `TestTriggerContractUprisingWinPerDifficulty` |
| Glass Cannon 70E3 | n271, rule 0x70EE (card 112) | win | same | same | `TestTriggerContractUprisingWinPerDifficulty` |
| Bulletproof Barriers 88E7 | n277, rule 0x886A (card 1A9) | win | same | same | `TestTriggerContractUprisingWinPerDifficulty` |

The cards' difficulty and values come from `archives/uprising.go` (`pve.go missionFacts.Difficulty` and `modeRules`).

## Storm Rising

Mode 0x43, Havana 0xAFE. The hosted mode graph 0x19A3 plays its three scripts from the STUAIMission record selected by the
map loader. The collector follows that record. Criteria graph 0x194D, stats graph 0x1951, win sender 0x197B n83
(broadcast 0x7EC with 0x3AE = won).

| Achievement | Trigger | Game event | Server already | Mode builder must | Proved by |
|---|---|---|---|---|---|
| Tempest 4CA0 | 0x194D, story, Hard+ | win | criteria path once 0x194D runs | verify on the played card | `TestTriggerContractStormRisingWin` |
| Maelstrom 4CA1 | 0x194D, story, Expert+ | win | same | same | `TestTriggerContractStormRisingWin` |
| Hurricane 4CA2 | 0x194D, story, Legendary | win | same | same | `TestTriggerContractStormRisingWin` |
| Storm Chaser 4CA3 | 0x194D, all heroes, Hard+ | win | same | same | `TestTriggerContractStormRisingWin` |
| Storm Rider 4CA4 | 0x194D, all heroes, Expert+ | win | same | same | `TestTriggerContractStormRisingWin` |
| Eye of the Hurricane 4CA5 | 0x194D, all heroes, Legendary, no down (v11634, +1 on 0x6C7 from body graph 0x194F n30) | win with no down | same | same | `TestTriggerContractStormRisingWin` |
| Storm Raging 70E5 | 0x194D, rule 0x6ED6 (card 11B) | win the challenge card | same | same | `TestTriggerContractStormRisingWin` |
| Blood Moon Rising 70E4 | 0x194D, rule 0x70F2 (card 111) | win | same | same | `TestTriggerContractStormRisingWin` |
| Thunderstorm 88E9 | 0x194D, rule 0x886C (card 1AB) | win | same | same | `TestTriggerContractStormRisingWin` |
| Storm Warning | stat 0x682 (0x1951 n120) on 4 heroes | story win | stat path | same | not yet |
| Freelancers | stat 0x684 (0x1951 n119) on 8 heroes | all heroes win | stat path | same | not yet |

The trigger-contract test runs graph 0x194D with the criteria inputs set by the test.
