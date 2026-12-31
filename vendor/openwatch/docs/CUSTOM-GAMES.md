# Custom games

Create opens a room without starting a match; only the party's leader makes one, and only while the party has none.
Every connected party member receives its custom lobby context. The editor gets the map list; the separate active
map/mode stream ends explicitly so the room can use it for Start. The leader can edit settings, move members and swap
occupied slots. Start and Back to Lobby use the room's existing lifecycle. Restart reloads the match, as the retail one
does behind a black screen (the owner's account of it): the room takes its games out of the match (20304, as Back to
Lobby does) and, restartLeaveWait (1 ms) after the last is back, starts a new match from the room's settings as Start
builds it, so another map, mode or changed settings come with it. When a match is over and the lobby rules do not send
the room back, the next match comes the same way, on the same map or the next (afterMatch). In game (2026-10-23) waits
of 1, 300, 600 and 1000 ms all loaded the new match; 1000 showed the room's screen first, 300 and 600 for a glimpse, 1
none. The wait counts from the game's close of its old link (gamehost.Left). OW174_RESTART=leave:MS sets it (1 to 5000
ms), for a slower PC or a far player should one not take the handoff. A room's map list and mode list hold at most
256 entries (the 1.74 data has 132 maps); a Start upload or an edit past that is dropped. An edit's map, mode and hero
parts are not under the fan-out bound, as Start's upload parts are not: at 50 a second the room
kept 48 of an edit's 100 map parts and lost the rest (handlers test TestAnEditsPartsPassTheFanOutBound).

What the client does not take, seen in game the same day: a second 20300 on the link it is in a match on (to load the
map again) crashed it a second or two after it began the load, whatever came before it: 20303 (empty),
20316 (empty; its handler runs 20304's packed code later, a leave) or nothing. 20304 with 1 sent it back to the room as
0 does. A handoff taken while in the match loaded and played the new match, the game closing its old link
itself (FIN), but that close deleted the world the new link was in once it completed, at once when the server answered
it (FIN|ACK) and ten seconds later when it timed out unanswered (acked or not). So the games leave first, and the
handoff waits for them to be back (a handoff at the leave went unanswered: it reached the old world before it was
gone). The client's handlers of 20304 and 20316 are packed in the dump; 20303's ends in packed
code.

OW174_RESTART=inplace keeps the old Restart: the match is made again in place (gamehost.GameHost.RestartMatch) from the
room's settings as they are then: the game server makes a new match under the same id and moves each connected game the
new seats name to it without the menu; a game they do not name goes to the menu. Each game keeps its link: the game
server tracks every entity it has created on that game, tells the game to destroy them all, and once those destroys
have gone (nothing queued, nothing in flight, at most two seconds) the new match takes the link as it takes a game that
loaded its map: 20302, 20301 and the world follow. A started game mode stays started. The games keep the map they loaded
and the game setup of the match's 20300, which a restart in place cannot send again: one on another map or mode, or
whose team sizes, hero settings or mode settings (handlers' setupKey) changed since Start, goes through the room, as one
the game server refuses does.

The room's chat tells its members of a restart and of an edit, with the client's own texts in 23319 {text id,
account}: the owner's Restart sends "Custom game match restarted by moderator." (0x0DE0000000000E3B), and an
edit of the settings while the match plays "Custom game settings updated, will take effect next match."
(0x0DE0000000000E3C), once an edit (the editor sends several messages for one). Not game-checked.

The room's match is the one Start made: a match a member connects to while the room starts is not the room's. Remove
From Game takes the player out of the room's match too, so a later join does not add the account a second time. A
Restart counts a player back when the player's game leaves the old match, whether or not the player still has a lobby
session or a seat.

The chat commands `.team1` and `.team2` are for a player seated in a custom game room. They seat the player on that
team of the room and, in the room's own match, move the player there. They do not act on any other match. Living
heroes respawn on the new team's side; dead heroes use the new team at their next respawn. Full room teams refuse the
move.

## Waiting for players and Start Game Mode

A custom game's match holds its stages while its mode setting Game Mode Start (0x25C8) says to wait. All Slots Filled
(the default) waits until both teams are full or the owner presses Start Game Mode; Manual waits for the button alone,
full teams or not; Immediately does not wait. With the mode script (main's mode graphs), the graph stays in its waiting
stage meanwhile: the server does not send it 0x691, which moves it a stage on. Its waiting state (0xF4A state 5) holds
the message 0x700 on the players and is sent to the clients like any other state. The in-match menu graph 0BCE shows
Start Game Mode while that message is held (pos 50).

Start Game Mode arrives as 24018 action 5 (a press of the button sent it in game). The match then sends the mode graph
0x789, the graph's own Start Game Mode message (0xF4A pos 81 sets #9677, and the waiting stage's transition takes it at
pos 80). From then on 0x691 is never sent: it would skip the assemble stage. A match without a mode script begins its
fixed assemble countdown instead. When the assemble stage begins after a wait, every player is choosing again: the body
goes, the player waits at the team's spawn with hero select open and no hero locked in, and the next pick makes a new
body. An AI player goes back to its spawn in a new body.

## Competitive rules

The mode entity's variable 0x2548 (9544, the ruleset setting Competitive Rules) says the match plays by competitive
rules. It is set before the mode graph's first step for a competitive card's match and for a custom game whose mode
settings turn it on. From a contributor's notes: the mode graphs (0xF4A, 0xEC2) branch on it for their rounds, and the
clients' music graphs (0x1B47, 0x1B5C) keep the competitive music and its round-end music when it is set.

With it, Assault, Escort and Hybrid (graph 0xF4A) play more than one round. After a round the graph counts it (#7901,
pos 110), may hand the attack to the other team (#10795e, pos 170), and puts its stage back to assemble (pos 112). The
objectives reset by their own graphs: the cart goes back to its route's start and the count of objectives done goes to
0. The match does the rest itself when the stage returns to assemble (match/rounds.go newRound):
- the assemble and setup countdowns start again;
- every player's body comes back at its team's spawn with the hero select open; a dead player comes back at once,
  without waiting out the respawn;
- once team 0 attacks, each team takes the other's points of the map's spawn table.

Ultimate charge carries over for a player who keeps the same hero, as after any respawn. No graph resets the charge
(`#342e`) when a round begins: none of the writes in the charge graph 0B8B are tied to rounds.

The spawns also move with the objectives within a round. The map's table tags each team point with the objective it
serves (team 1 attack, team 0 defense; every Assault, Escort and Hybrid map tags 6 points per team for each
objective). The mode holds no later spawn room open as Control's does: its open rooms just drop to 1 or 0. So the match
takes the points of the objective at `#10548e`, the objectives done (catalog.GameMap.PhaseSpawns, match.objectivePoints).

0xF4A's `STUStatescriptActionInstanceEvent` (pos 118 and 120, competitive only) has no client object. It gets an empty text or one made of
the team scores, and nothing follows it, so the server treats it as a no-op (INFERRED: a record of the round for the
retail server).

Tests run King's Row to its second round, with a player dead as round 1 ends, and to its next objective. Before this,
round 2 kept the match playing, nobody went back, and the sides stayed as they were (seen in game). Not game-checked
since the fix.

## Teams and modes

Each team of the room's mode entry names its size, the size 20300's team list counts its empty slots
the match takes those sizes, at most six. A team with more players or AI than its size refuses Start, and the
owner is told why in chat. A mode that a queue card plays free for all (Deathmatch) starts a free-for-all match: every
player seated on a team plays on their own, and the match holds the two sizes together.

A mode's on/off switch is checked by the client before it is taken, on the room's settings as the client last kept
them (its custom game object +2576), not on the editor's copy: the mode's screen (dispatch tables) copies +2576, applies its own switch alone (+552: on rebuilds the mode's maps from the hostable
list; off only clears the mode's bit), drops every map whose mode is off and copies each mode that is on into
its maps, then runs the room check (one check per map entry). Any error but 33
shows "Invalid Settings. You must fix or discard your changes." (+568; 0x45B8). So a mode can be turned off
only while the kept settings hold a map of another mode that is on; with one map of one mode left the map list goes
empty (error 1). The snapshot that ends an edit (customWorkshop) is what the client keeps there. It used to carry the
room's next map alone: in game (2026-10-23) the owner turned on Control, the snapshot dropped its six maps, the
client saved the one map left as its last settings (an upload of kind 1, which then
replaced the room's seven), and turning off the first mode then showed "Invalid Settings" on Back. The snapshot now
carries every map, the next one first, with that map's entries in its other modes. Not game-checked since.

The client keeps a map once for each mode it is played in (adds an entry per map of the mode), and finds a mode
entry by its game mode; a mode it adds has no ruleset. The room matches map parts
by map and mode, and mode parts by (mapEntryKey, modeEntryKey); before, a map in two modes kept one entry and two
modes the client added replaced each other. A Workshop import gives a map to each mode that lists it. The room's next
map is an entry too (services.CustomRoom.MapGUID and MapMode): Map Rotation and Start play the entry's own mode, so a
map in two modes plays each in turn; a mode the map no longer has falls back to the map's first entry. A new room, or
one whose edit took its next map out of the list, picks its next map at random from the list (rollRoomMap, the
matchmaker's Pick; INFERRED uniform); before, it played the list's first, the alphabetical first (user report
2026-11-22). Not game-checked.

The mode entry's mode settings (which the client checks against the mode's schemas) reach the match:
the mode graph and the map's objects read them in place of the mode's defaults (Game Mode Start, Spawn Health Packs,
...). A setting the ruleset schemas do not allow is left out, as for hero settings. Skins (0x2535) set off plays every
hero in its default skin; no graph reads 0x2535, and that it is Skins is INFERRED by elimination among the general mode
schema's flags (internal/game/match/select.go).

A new room sends its members 23301 with the maps the server can host as a custom game (matchmaker.CustomHostable: every
map of the data that a mode of it is found on, six against six or free for all) and no training map. The client drops
from its room's map list every map not in that list, so the editor does not offer a map Start would refuse.
The login's own 23301 lists every map header. Not game-checked.

The editor builds each mode's map list from that list alone: for each map it loads the header
(0x0790... with the map's index) and adds the map to every mode of its m_supportedGameModes that the editor
shows (with: the mode's m_showInCustomGame, its m_requiredCelebrations), labelled with the
header's m_overrideName, else its m_displayName. It checks nothing else of the map, so the server's list
decides. Two kinds of map are left out of it (catalog.GameMaps.CustomGameMap), each of which showed a second copy of a
real map (user report 2026-11-28): a menu scene, whose header's m_mapName names a lobby (Paris 0xAF0,
"Maps\LobbyMaps\Paris_Lobby_Final", which supports Hybrid; a match hosted on it, live 2026-11-28, warned that the
players' controllers named spawn points the map does not have; Busan 0xA14,
Malevento 0xE49, Havana (Archives) 0xB56, Chateau Guillard (Halloween) 0xA5A and the Lucioball lobbies 0xCFE and 0xCFF),
and an event variant with no name of its own whose base is hosted (Numbani 0x751, the variant of 0x1D4 for
celebration type 0x26E3, which no record but 0x1D4's names). The other event variants keep their own names ("King's
Row (Winter)") and stay. INFERRED that retail's list left them out. public format references's "Disabled" status is the header's
m_defaultGameMode (STUMapGameModeDefaultBehavior: SUPPORTED_GAME_MODE_0 = 0, LEGACY = 1), which no client code
was found reading; it is not a hostable flag (Numbani 0x1D4, the one the queue cards play, is LEGACY) and is not used.
A map is still shown in every mode its header supports (Paris 0x891 in Assault, Skirmish, Deathmatch, Team Deathmatch
and Bounty Hunter): the list names maps, not modes.

## Hero settings

The editor sends a team's settings for every hero inside the mode entry, and each hero's own settings on
their own: 24011 from the editor and 40805 in Start's upload, { item, entry, team, more}. The
room puts an item on that team of that entry as the client's own merge does: the entry is one of the mode
list once the settings have modes, else one of the map list. A second item for the same hero takes the first one's
place. The members are sent the items after their mode (23315 to the editor, 23307 to the room's queue), never inside
it: the client takes an item for a hero it holds already as a failed snapshot.

A custom game's hero settings reach a body only when the 1.74 ruleset schemas allow them: a known setting, of its
schema's kind, within its bounds, or one of its choices (internal/game/script/rulesets/limits.json, made by
tools/extract_ruleset_limits.py). Anything else (an unknown id, 0 or negative health, NaN) is left out. An enumerated
setting reads as an asset, as the schemas' own defaults do. The body holds its settings as entity variables, which go
to the client with the body's statescript: every key its team sets for all heroes and for its hero (the ruleset data's
m_allHeroBodyVars and m_bodyVars, `rulesets.Table.BodyVars`), seeded before the body's instances start. Many graphs read a
setting only that way, not through GetGameRulesetValue: 0033 n47..n50 start the Damage Dealt, Damage Received, Healing Dealt
and Healing Received modifiers (n43..n46, a factor of the body's #9529, #9533, #9524, #9534) only when IsValueSpecified,
and ability graphs take ValueOrDefault of #9528 (Ability Cooldown Time), #9536/#9537 (an ability's cooldown) or #9532
(Ultimate Generation). Before 2026-12-01 only Receive Headshots Only and the two gravities were seeded, so those settings did
nothing, and combat left 0033's modifiers out. `TestACustomGamesDamageSettingsScaleAHit`.

The team's hero roster is the game setup's (hero indexes) with: set, the list is the heroes the
team may play; clear, the heroes it may not. INFERRED from the client's check of a game setup: a team with
 set must list a hero its mode allows, one without it may list none. The match refuses a pick (or.hero) of a
hero the roster leaves out, a player whose hero it leaves out starts (or, changing team, respawns) as the first hero it
allows, and 20300's teams carry the roster to the clients' hero select. Start's log line names each team's roster.

The client's hero select greys a hero out with IsHeroPlayable: the hero list's item property 0x63AB (288B) and the pick's
gate n241 read it. The client's IsHeroPlayable is CanUseHero. CanUseHero reads component 74's
filter list first (a "Filter categories" state, 0C90 n6): a hero on its allowed list is playable, and the game setup is
not read. Then it reads the mode's team heroes, and last the game setup's roster: the team whose is the
player's team (the filter bits 23 to 27), else the team whose is 5 (STUGameRulesetTeamTeamAllOthers), else every hero. The match refuses by the same rule and in the same order (rosterAllows, controllerFacts.CanUse).
A free-for-all has one team, 4 (the rulesets' m_team 4). The match sends it the room's first team roster and uses
that roster for every player. Before, a free-for-all's 20300 carried no roster: the client offered every hero, and the
server refused a hero the roster left out to a player of the room's first team. INFERRED: the room's entry for a
free-for-all mode holds that one team first. The hand-written controller (no mode graph) refuses the pick too, and sends a
new controller frame. `TestTheHeroSelectOffersTheHeroesTheServerTakes`, `TestAHeroAFilterAllowsIsTakenAsTheClientOffersIt`,
`TestTheHandWrittenControllerRefusesAHeroTheRosterLeavesOut`.

A pick of a hero the roster leaves out is refused as retail's server refuses it. The client's Pressed Hero and Pressed Lock
(288B n242 -> n34 -> n241 -> n208) show the lock (#17598:= 1) and send 1361. The server's n31 -> n41 -> n214 -> n36 tests
the hero with IsHeroPlayable (the match's CanUse, which reads the roster). A hero it refuses goes to n200, which sends 1399
to the owner. The client's n201 -> n205 then clears the lock and n204 goes back to the hero played. Before, the controller
kept the 1399 from its own client (only a predicted body sent such a message to its owner), so the client's screen stayed
locked on a hero that the server did not take. A tester saw the game freeze after a pick of a hero that was set off
(2026-11-25). Now the controller of a human player sends its client-only messages with a remote index to its own client
as RM items (runtime.Component.OwnClient). That this was the freeze is INFERRED: no log was given. That the owner's client
runs a controller's RM item as it runs a body's is INFERRED. `TestARefusedPickOfAHeroTheRosterLeavesOutReachesTheOwner`.
Not game-checked.

The controllers' graphs (the 14 team controllers and the graphs they play) hold 16 such nodes, and the owner's client now
gets each of them: 0215 n20 (0x193), n47 (0x633), n86, n87, n88 (0xFCE); 0C90 n162 (0xC02), n206 (0x959); 0CA2 n11
(0x8CC), n12 (0x8CD); 0D5E n14 (0x135); 0F44 n11 and 194E n11 (0x22B); 0F74 n72 (0x1790); 13C1 n103 (0xC02); 288B n200
(0x1399), n248 (0x13EF). No node of the 16 is client-only, and only entries that are not client-only lead to them (server
cache d115). So retail's server ran them. INFERRED: the client does not run them itself, so each reaches it once (every
graph has m_predictionBehavior 0). Before, they reached no client.

## Hero select's pick flag

The controller's v2114 says the player's pick is taken. Retail's server ran 288B's networked nodes that keep it: pos 84
clears it when heroes begin to assemble, pos 43 when the screen opens, pos 271 sets it once v940 names the picked hero.
The client's hero select reads it: a first pick goes only with it off (pos 241: `STUConfigVarIsHeroPlayable &&!#2114e && #2438e`),
a pick of another hero while heroes assemble (UI event 65D3, pos 167 -> 266 `#25377` -> 210 `#2114e`) only with it on.
The server sends no 288B state, so it sends v2114 itself in every controller frame of a custom game's match (the queue
matches keep the frames their goldens hold until this is seen in one): off while the player is choosing
(at spawn, when the screen opens, when Start Game Mode takes the hero away), on once a pick is taken. Change Hero while
heroes assemble sends a pick that names no hero (pos 39: `STUConfigVarHero` of none), which retail's server took as
clearing v2114 (pos 42); the server does the same and keeps the hero played until the next pick. Without it a hero
picked before Start Game Mode stayed locked in (seen in game). Seen working in a custom game.

## Hero rules

Five hero settings are read only by the modes' body script 0xC8E and controller 0xC90 (GetGameRuleset, STUConfigVarGetMasterEntity).
The server runs both: 0xC8E as the team's body script on every hero (match/bodyscript.go, driver.BodyConfig.Extra) and 0xC90
from its graph (match/controllergraph.go). They read the room's settings as ruleset values (match/custom.go applyCustom), so
no code of the server's own plays the rules below; the 2-custom-games branch's herorules.go, which did, was not merged. A
setting the room does not send has its schema's default. Not game-checked.

- **Respawn Time Scalar** (0x253B): a death lasts as 0xC8E pos 65 sums it, max((seconds + 3 in overtime) x scalar +
  the side's seconds, 1), in every match (match/herorules.go respawnSeconds). The seconds and the sides' seconds are the
  mode's: its graph holds 0x6FD {0xB7 seconds, 0x55D [team 0's, team 1's]} up for everyone (0xF4A 10, 0xEC2 10, 0xF60
  12, the Practice Range's 0x13C0 3), which 0xC8E takes at pos 17, and the match keeps that hold (noteHold); without a
  mode script the server's own 10 s (3 s in the Practice Range). Overtime is the mode entity's #3392 (0xD40), which 0xC8E
  reads as the game mode settings': 0xF4A holds it true in a Stack (pos 439) and tests it with a point's contest (pos
  232), 0xEC2 with a point's progress short of 99 (pos 128), so that it is overtime is INFERRED. 0xF4A's sides are
  #21748 for the attacking team (0, pos 400) and #21749, which no graph sets. What the client's countdown shows is not
  known: 0xC8E syncs its sum to the clients (pos 65's remote variables 0x2567, 0x869, 0xD40, 0x253B, 0x3367), and the
  server sends no 0xC8E.
- **Allow Hero Switching** (0x2533, on by default): off, a player with a hero takes no other one once the match is past
  assemble, and the hero select does not open (0xC8E pos 66 and 71 keep it shut in the spawn room and while dead). The
  first hero and assemble's choice are let.
- **Hero Limit** (0x254C, 1 Per Team by default): 1 or 2 Per Team, or 1 or 2 Per Game (0xC90 pos 100: #8430e and #8431e).
  A pick past it is not taken; heroes picked for the respawn count. In a free-for-all every player is a team of one.
- **Limit Roles** (0x2598): 2 Of Each Role Per Team (0xC90 pos 105: #8917e) refuses a third hero of a role.
- **Respawn As Random Hero** (0x228F): no pick is taken (0xC90 pos 50), a player gets a random hero at its spawn and at
  assemble with the screen shut, and another at each respawn (0xC8E pos 67), among those the roster and the limits let.

The hero select shows nothing of a refusal: the screen stays as it was, and the log says why.

## Pause Match

The in-match menu's Pause Match sends ClientOutInstance 21619 {flag} (seen in game: `21619 true` at the press). The
custom game's owner (gamehost.MapSpec.Owner, the room's owner at Start) pauses its match with true and resumes it with
false, or with true while it is paused; anyone else's request, or one in a queue match, is refused. The games are told
the rate of their clock, 20307 {scale}: 0 to pause, 1 to go on. The client writes it to its game clock's +248,
which the clock's reset makes 1, and its input and play stop while it is 0 (and the steps that test
it return). A resume counts three seconds down first (seen in game): the games are told when the match goes on, 20311
{seconds}, which the client makes a deadline on its game clock and its HUD shows (bit 0x100); the
match stays paused until then, and the rate 1 at its end clears the deadline. A Pause Match during the countdown keeps the
match paused (the rate 0 clears it too). While paused the match does nothing, takes no commands and leaves the paused time out of its own: its
timers, the mode graph's stages and the respawns go on from where they stood. A restart of a paused match tells the
games to go on. With the lobby setting Pause Game on Player Disconnect (CGTeamRules.pauseOnDisconnect, gamehost.MapSpec.
PauseOnDisconnect), a player whose game drops (its link closed or went silent, not sent home by the server) pauses the
match; while the owner is not in the match, any of its players may resume it.

## The room during its match

While the room's match plays, the room's roster goes to it at once (syncRoomMatch): a member seated on a team plays on
it (ChangeTeam: a living hero respawns on the new side), one moved off the teams leaves, and a member out of the match
who is seated on a team or with the spectators joins it. Add AI, Remove and a move of an AI row reach the match too
(SetAI, by the room's id of the AI): a new AI player joins at its team's spawn, a removed one leaves, a moved one
changes team. Between Start and the match's making the room's AI rows do not change, as before. Not game-checked. The
match moves no one between a team and the spectators (ErrNoTeam, see Spectators), so the room takes a player moved
either way out of the match (rejoinRoomMatch, services.CustomRoom.Rejoining) and, when the game server says its game
left (gamehost.Left, not a drop), joins it again in its new seat as a late joiner (joinRunningMatch, after
roomJoinDelay): its game shows the room, then loads the match again. Game check 2026-11-22: the reload to the spectators
loaded with no black screen; the live move back onto a team that came before it left the client with no hero to pick.

Leave as group in the room's match leaves the custom game, as Leave does: the party's games go to the menu and the room
closes. A room with players outside the party (guests, or a leader who is a guest) stays for them, and the leader leaves
alone. A guest who joins the room's party becomes one of its members, in the same seat; before, it was in the room twice
and its Leave took only the guest place. A player whose game drops out of the room's match (no datagrams for 10 s, or
too many records waiting) is shown the room and is not put back by itself: the lobby cannot tell when the client has
given up its old world. The owner's next move or AI change puts every seated member who is not in the match back in it;
leaving and rejoining the room also works. Not game-checked. The host's log names a drop: "no datagrams for 10 s,
dropping the game" (the game froze or its link went) or "entity records wait to be sent, past the 2048..." (records piled up for it); a
12-player bench queues about two such records a second, so the second needs a very long stall. No log of a custom game
had either line on 2026-11-22.

A seated member who leaves the room's party while the room's match plays (Leave 22107, Remove from group, or a join of
another group) stays in the room as a guest in its seat (services.Social.leaveLocked): its game stays in the match, its
client keeps the room, and Back to Lobby and Restart take it out with the room's other players (user report 2026-11-22:
leaving backed the player out of the game, and one who joined another group stayed in the match after the room went
back). A member or guest whose lobby connection ends leaves the room and its match (lobby.Server.RoomLeaving, which the
session's cleanup calls before it leaves the party). A player who joins a group (Accept, the group finder's Join) goes
where the group is, as retail's (game check 2026-11-22): it leaves the room it was in without the guest's place a Leave
keeps, and the match it plays unless the group's room or leader plays it too (joinParty, leaveForGroup); it joins the
group's room, and that room's running match once its game is out of the old one (GameLeft, joinRunningMatch). Not
game-checked. A team change the match makes itself (a mode's side, a mode that sorts its players) moves the player's
room seat to that team when it has a free seat (seatMatchTeam), so the room's next sync does not move it back;
spectators and the unassigned keep their seat. Not game-checked.

## Open Custom Game To

The room's privacy is three flags of its settings, which the client sets from its lobby's Open Custom Game To
(UI property 0x66C8: writes, and by the setters, and) and reads
back (Everyone, else Friends Only, else Invite Only). Everyone and Favorites Only set all three,
Friends Only alone, Invite Only none; a room is made open to everyone. The settings upload carries them to
the server, which lists a room in the game browser and lets a player join it as they say: anyone, the owner's friends,
or a player the room invited (an invite is kept until its player joins or declines). A refused join shows a system error.
For a 24020 request, the server also returns the room ID with the failure in 23320.

The lobby shows the flags of the settings the server last sent (reads). A change sets them in the
client's kept copy and sends 24008. The client keeps a room's when it loads a
preset, the last settings or a code, so the server cannot set the kept copy's flags. An upload (40802: the
autosave, a save, a share, Start's) carries that kept copy, and its flags used to replace the room's: the room went from
Everyone to Invite Only with no choice of the owner's (reported). The server now takes privacy from a 24008 only; an
upload keeps the room's flags (keepRoomPrivacy). The kept copy's first flags come from client code the server does not
reach (HYPOTHESIS: the player's own Open Custom Game To default), so a first 24008 can still change them. Not
game-checked.

A new room's flags come from the server. Create keeps the chosen preset in the custom game object
and marks it. When the 23304 arrives, hands its settings to the object,
which keeps them as the server's copy and puts their into the preset. On the next tick
 sends that preset back as 24008 (only when it differs from the server's copy). So the room keeps the
flags its 23304 named, and the server makes every room open to Everyone (fillDefaultRoom; TestANewRoomIsMadeOpenToEveryone):
the player's own Social option is not read on this path, and the HYPOTHESIS above is ruled out for it. Clone Custom Game
 instead sends the stored settings (dispatch table slot 11, source unconfirmed) right after its create, flags included: the one path found that gives a room flags that are neither the server's
nor the owner's choice, a lead for the reported flip, not proven. Not game-checked.

A new room's map and mode lists come from the room's queue as well. The 23304 waits for its map parts
 and mode parts, which add to its settings, and takes it once a part
says none follows; a part with no 23304 before it is dropped. The queue used to carry the room's next map and its first
mode alone. On a hosted server (2026-11-24) the first edit of a new room then held that map and that mode alone
and cut the room down to them: 19 maps and 4 modes became Oasis in Control with the Assault mode, and the next Start
played Control with no entry for it. Traced in the client (2026-11-25): calls the MECGMPStats object's slot 6
(virtual method) with the settings, which calls, which calls slot 9 (virtual method). Slot 9 sets
the server's copy (+912) and the kept copy (+2576) from them, so the room's editor edits what this queue gave. A preset chosen at
Create replaces the kept copy with the preset, so that player sent the preset's maps. The queue now carries every map, the
next one first, then every mode and their hero items (publishActiveRoom). Start takes the room's entry of the map's own
mode, or the map's own copy of that mode when the room has none (mapMode); before, the first entry stood in, and the
match took another mode's team sizes and settings. Not game-checked.

Custom Game Members Can Invite, Open Custom Game To (as a default), Receive Custom Game Invites From and Receive Custom
Game Invite Requests are the player's own Social options, not the room's (the Social screen's text list 05E 0x268). The
client checks none of them before it sends an invite or shows one, so the server does
(handlers/roomprivacy.go): a member who is not the owner may invite only while the owner's Custom Game Members Can Invite
is on (never saved counts as on), and a player whose Receive Custom Game Invites From is Friends gets invites from friends
only; a refused invite is only logged. Not game-checked.

Each option's wire field layout matches the client protocol, not from a game session. The client has a table of its settings
(108 keys of table E0, then their names; E0B03A UnacknowledgedOpenedLootboxCount is the key the
server already used), and its Social screen fills itself from them: one model property per option, whose id
is the setting's (0x0D80...614D for E0614D), read from a byte of the Social block (the client's copy at of its
settings object) or from the saved values (22204, 20802, by key). The block (22202, 20802; the types are
the schema's, 0 a bool, 2 a u8):

| Byte | Setting | Option |
| ------ | --------- | -------- |
| | PartyMembersCanInvite | Group Members Can Invite (game-checked) |
| | ShowRealNames | Display Real IDs for Friends |
| | ShowOfflineFriends | Display Offline Friends |
| | ShowFriendRequestToasts | Display Friend Request Notifications |
| | FriendNotificationsMode | Display Friend Notifications |
| | IncomingWhispersMode | Receive Whispers (0 nobody: the client hides incoming whispers) |
| | IncomingPartyInviteFilter | Receive Group Invites From |
| | PartyOpenStatus | Open Group To |
| | AllowJoinRequests | Allow Players to Join Group |
| | ProfanitySetting General, Match, Team, Party and WhisperChat | Text Profanity Filters |
| | CustomGameInviteFilter | Receive Custom Game Invites From |
| | CustomGameInviteRequests | Receive Custom Game Invite Requests |
| | not read by the screen | |

Saved values instead: CustomGameMembersCanInvite (E0614D, on while not 0), CustomGameOpenStatus (E0614E, Open Custom
Game To), ProfileVisibility (E065EF) and Enable Group, Team, Match and General Text Chat (E09488 to E0948B). A u8 option
is the index of its choice in the screen's list (05E 0x268 items; Receive Custom Game Invites From).
The choices' labels are ids that name no text of the client's, so which is which is INFERRED: 0x2985 is the second
choice of both invite filters and of Open Custom Game To (Everyone, Friends Only, Invite Only), so 1 is Friends and 0
Everyone. The one profile that saved Custom Game Members Can Invite saved 0 when the option was changed in game, so it
starts on. A save of a block still logs the fields it changed (blockChanges).

## Game Settings Codes

Share Code uploads the room's settings as 40802 of kind 2 with their parts (Upload to Existing Code,
names the code). The server keeps them under a new five-character code in the sharer's profile (or
under the code named, when it is the sharer's), names the code in the room's link identity and answers
40913 {code, uploaded again, error 0, 0}, on which the client shows it. Import Code is 40809 {code} (graph
0xDFC's node STUStatescriptActionUXLoadCustomGameSettingsLink); the server answers 40901 of kind 2 with the code at
and the settings in their parts, or 40912 {code} (lobby error 92, Error importing Game Settings Code). The editor
sends nothing back after it loads them, so the server also makes them the settings of the room the player edits, its
link naming the code, and its rules the room's rule parts (importIntoRoom). A retail code fetched from workshop.codes
answers later. It is applied only if, since asking, the player imported no other code and still edits the same room,
which had no other import; else it is answered 40912, or not at all when the player imported another code. Report is
40812 {code, reason}, logged and answered
40915 {code, false}. The game browser's lists (asks list 0 with 40702, 1 with 40701, 2 with 40700; 40602, 40601
and 40600 answer): Recent are the codes the player imported or started a room with, Favorites the codes the player
marked (40704 {link identity, on}, answered 40604 {0, 1 full, 2 failed}), All Games the codes rooms play with
their lobby count. Which list is which tab is INFERRED from the order of their texts (Recent, Favorites, All Games). A
search whose texts are shared codes lists the rooms that play them (INFERRED). Also fixed: Start's last settings (s32
id -1) were never kept and never sent back. Not game-checked.

## After a match

A custom game's match that its rules ended is not sent home at once: the game server reports it (gamehost.Finished) and
the room's lobby rules decide, with the enum numbers of the client's CustomGame.proto descriptor (1 every match, 2 on map
finish, 3 never; CGNextMapRule 1 InOrderNextMapRule, 2 RandomNextMapRule, 3 CalculateNextMapRule; see CustomGame.proto
below). The room counts the matches of its map's mirror: two in a
two-sided mode (Assault, Escort, Hybrid, Assault Test) unless Competitive Rules play both sides in one, one in any other.
Team Balancing shuffles the players and AI on the teams at random, each team keeping its count; without a shuffle, Swap
Teams puts every one of them on the other team. Map Rotation moves the room's map on (services.CustomRoom.MapGUID) in
the list's order, at random, or, calculated, to the map of the list the room played least (services.CustomRoom.
MapsPlayed), the first after its own among those (INFERRED: the client names the rule CalculateNextMapRule and nothing
of the client computes it: no code of the client compares the rule with 2 or 3). Then Return to Lobby takes
the players back to the room, or the match is made again in place on the same map, or the next map is played through
the room (the games load it). A room the lobby cannot act for is sent home by the game server five seconds later
(server/finish.go matchFinished, finishWait); a queue match sends its players home at once. The per-match runner of the
game server had lost that event, so until 2026-11-22 no lobby rule ran: every match end sent its players to the room,
whatever Return to Lobby said. A finished match takes no join (JoinMatch: ErrMatchEnded) while it waits. A new room's
Team Balancing is Off (setValidationHeads: team shuffle 3), so its teams stay as seated until the owner sets a shuffle;
it was every match, which went unseen while no lobby rule ran. A new room's Swap Teams After Match is On and its Map
Rotation and Return To Lobby are After A Mirror Match, so an Escort, Assault or Hybrid room plays the mirror match
with the teams swapped before it goes back to the room (TestANewRoomPlaysTheMirrorMatchBeforeTheRoom). Until 2026-11-25
both were After A Game: a match of one attack ended about 6 minutes in and the players went back to the room, which
testers reported as the game sending them to the lobby in the middle of play. INFERRED that these are retail's defaults:
the client holds no default object (no STU class has a field of the rules' enums; the settings screen, only maps
its choices, and to 1, 2 and 3), and a retail settings code leaves out these lines at these
values.
Start logs the room's lobby rules. The team rules' flag is Swap Teams After Match and Pause Game On Player
Disconnect (the client's settings text, see CustomGame.proto below).

## AI players

Add AI creates native room selections with hero portraits and localized difficulty labels, using the shipped roster fields.
Selections can be swapped and removed. Their IDs are not reused after removal. The remove request
24004 contains the selection and the target identity (the shipped protocol schema).

Start sends the AI seated on a team to the match (MapSpec.AI). The live game's AI ran on its servers from data the
client is not given, so the match plays them by its own rules (internal/game/match/ai.go). An AI player is a hero bot
on its team that starts at the team's spawn point and plays its hero through ordinary commands. It looks for the
nearest enemy it can see, turns toward it at its difficulty's rate, and fires once its aim is on the target. It walks
in to 12 m, backs off inside 5 m and strafes. With no enemy in sight it walks toward the other team's spawn. While it
fires it taps Ability 1 or Ability 2 (command bits 0x08 and 0x10) at random every few seconds, at its difficulty's
pace, and Ultimate (0x20) once its body's ultimate is charged; its hero's own graphs decide what a tap does. It knows
nothing of what an ability is for. Every number is INFERRED. AI players count toward full teams.

## Spectators

Start sends the room's members in its spectators' section to its match too, as spectators (gamehost.SpectatorTeam), and
so does a join of the room while its match is on. A spectator's player entity carries the filter's spectator bit (bit
28, which the client reads as GetEntityIsSpectator and answers with the spectator's HUD) and no team bit. It is in no
team of the game setup or of the loading screen, does not count toward full teams or free places, is in no player's team
list (the other clients get no team list entry, 288D, for its entity: seen in game, one put it in their hero select),
and takes no hero: its hero select stays shut and a pick goes nowhere. Where the mode's controllers run from their
graphs, a spectator runs none (startController): the first team's controller graph it got (0C90 for Control and Escort)
opened hero select at its state 1 (live 2026-11-22, a Hanzo pick by a spectator). It gets no controller frame at all
(sendController): the hand-written frame is a team controller too (0C90, or 13C1 on the Practice Range), and both start
graph 20E4 (0C90 n215, 13C1 n114), whose n24 (LocalPlayer == Owner) shows the own hero HUD (screens 5A7 and 59D, with
the ultimate icon). The HUD reads the hero of the local player's view target (44's second field,
STUConfigVarGetLocalPlayerPossessedView); a watched body's own graph 1CF (n78, PossessedView == Owner) shows
that player's HUD. Seen in game 2026-11-22 with the frame: a disabled ultimate icon on a static camera; retail shows no
own HUD, and the watched player's while watching (user). INFERRED that retail's spectator runs no controller graph; not
game-checked. The hero command is refused for a spectator: its camera has its first body's id, and a hero body there was
a create of the camera's entity with the own body's components, which the client read as a camera update and left
("Failed to deserialize component update for 0x0400000000000123 PE:{A0001101}/51, 0 of 3", Assert.log 2026-11-22;
TestASpectatorGetsNoHeroBody). No move goes to or from the spectators while the match runs (changeTeam, ErrNoTeam; the
room joins the player again in its new seat, see The room during its match). A live move onto a team (the camera
destroyed, a new body id, the graph controller started, hero select opened) left the client with no hero to pick in game
(2026-11-22). The other way, 288D's switch on IsCosmeticallyHostileEntity reads the spectator bit, and a teamless
spectator is hostile to team 1 alone: a live bit would put it in every team 0 client's hero select and team 0
in its own, seven rows when team 0 is full. Not game-checked: a spectator who joined again with nobody to watch saw its
camera at the spawn, which it could move (the no-target view, below, is a static camera now).

A spectator's camera is its player entity's view target (component 44's second field, m_currentViewTarget): the server
names the body of the player it watches there, and again when that body changes (seen in game: the camera follows that
player). It starts in its own camera, the free cam: the camera's graph 055A runs STUStatescriptActionSpectateSelf at its
entry for an omniscient spectator (n36 -> n53), whose client code (console) hands the local
spectate system's callback the local player's own entity; the server's camera script does the same on its side
(nodes.spectateSelf, Match.spectateSelf), and a click or a Spectate Player then watches a player (2026-11-23; it used to
watch the first player with a body until it chose). With no one to watch the camera stands at the player entity,
which has no first-person component for the camera to take its view from: seen in game, under the map.
So the spectator gets a camera of its own, as the client's replay session makes for its viewer: an entity of
0123.003 (first person 46, possessable 43, a flying mover 31, graph 0B6B) with the spectator bit as its filter, made on
the spectator's own client at its spawn point's eye, and the player's 44 names it as the current possessable and the
primary, with the watched body, or with no one to watch the camera itself, as the view target. Retail's spectator with
no one to watch is in a free cam that flies, left and right click cycle the players and Space goes to the free cam
(user, 2026-11-22). The flight is the camera's graph 055A, which 0B6B starts away from a replay (n9): its n36
(STUConfigVarGetEntityIsOmniscientSpectator of the camera, true for its filter) begins n81, whose movement mods set gravity
0 and the move intents 0, add the throttle along the facing and the up/down variable as velocity (n20) and cap the speed
(n108). The client begins those networked states only from the server's frames, and without them the camera kept its mover
data's walk (gravity scale 1.75): in game it was a body its client walked on the ground (2026-11-22). So the server runs
the camera's graphs as a body's (camerascript.go): from the spectator's spawn step, with each of its commands, the frames
going to its client only. 055A's n50 (STUConfigVarGetEntityViewTarget of the camera's possessor!= the camera, opcode 38)
begins n175 while the spectator follows a player (its false branch n79 holds the camera at the followed body's head) and n37
in the free cam; the server answers it from the view target it sent, which a spectator's command sends before the camera's
graphs run (movement.go): with the tick's send alone, a datagram of many commands ran them all on the old target and the
switch kept its branch. The camera's graph
data comes from graphmap.SpectatorEntities (decoder 108). The server flies the camera too: its mover (the camera
definition's, on the map's collision) steps each command with the movement mods the camera's graphs have on, as a body's
does (cameraCommand), so the server knows where the free cam is (cameraAt); on the bench a second's full throttle moves it
about 5.6 m along the view, it stops within a second of letting go and does not fall. No movement of it is sent: its
client moves it. Not game-checked: that the server's flight matches the client's.

055A's own buttons are logical-button states the server already runs, pressed by the spectator's command bits and actions
(driver.ButtonEdges, the client's): under n36, 111 to 114 (bits 0x01 to 0x08: Ctrl, Shift, E, Q) hold the
Stack states n105, n106, n22 and n24 (n22 and n24 on the up/down variable 9, which the flight n20 adds), 115 and 116 (bits
0x40, 0x20) n154 and n99, and the wheel's 117 and 118 (actions 39, 40) set variables (n71, n72, n112, n113). The free cam's
right click (109, n38, in both branches) and its left click (110, n37, the free cam's branch) send 0x6E5 to the camera, which 0D08 takes to stop a
camera flight; after the left click the server-only n52 clears or fills global #375 with TrackTargets (n41: a 25 degree cone of
70 m from the camera), the target n37's CameraLookAt (n43, n42) looks at. The camera then stands behind the
watched body's view, so INFERRED nothing of it shows; the server's camera place is where its mover stands (cameraCommand). The client
relays the custom spectator options (2FCA's 0x17AB and 0x17AC) to the server as 0x151F and 0x15D4 on its camera (055A n230,
n231, client-only; 055A whitelists both), which the server's 055A takes (n220, n221 to #34496 and #34497): the server takes
a client message to the spectator's own camera (clientmsg.go). 0B6B switches on STUConfigVarUXAreSpectateOptionsSet of
the camera's controller (the spectator component's flags, 84, against a mask, all of it for
m_forwardChaining 0, any for 1): n14 (all of 8) plays 11BB in place of 0D04, 0D08, 1165 and 055A, n15 (any of 9) begins
n17, a movement mod of float 23 = 0 (on the bench the server's camera then no longer flies). The flags are the spectator's:
its own 114D n11 (STUStatescriptActionSetLocalPlayerSpectateOptions, m_options 1, m_setType 0, at the camera's
client-only button 120) changes them (set type 0 toggles; 1 sets; 2 clears; a
toggle or a set keeps one of the bits 0x10, 0x20, 0x40) and sends the same in 42700 { options, set type}. The
server keeps them (Match.SpectateOptions) and answers the class from them; the camera's controller is the spectator's player
entity (camerascript.go). Without them the server's n15 stayed off, so the client's never began. 1165's STUConfigVarGetEntityAtSlot (Spectate Player 1 to 12, for the
lock-on list #375) is answered as the client's does: the pawn of the team's participant at the slot (GetPlayerAtSlot's
walk, then component 44's possessed entity), the null entity for none. The camera graphs' presentation classes were read
slot by slot (nodes readStates and readActions; none of their own slots' callees writes a variable, finishes a state or sends
a statescript message): CameraLookAt, SpectatorCamera, ForceSoundImportance and SuppressLowHealthEffect work on the local
player's view, its audio or its screen; SetLocalPPlayerSetting
on the local settings (a change reaches the server as 21623); ReplayTogglePause on the replay system. The custom spectator
options screen 2AA1 is the client's alone: only 055A's client-only branch plays it (n219, button 124), and its Cancel and
Restore Defaults change the client manager's copy of the options. The replay camera 1155 never runs on
the server: 0B6B plays it only in a replay, kill cam or highlight scope (n9), which the server never is. SpectateSelf is
modelled (above). Not game-checked.
A spectator's team bar (the two teams across the top) is the camera's: 0B6B n1 plays 0B6C, whose n33 shows MatchStatus (04C4)
into #11389, and its team lists (Spectator_ShowTeam0UnitFrames and 1) draw the items of its Players list, each with HeroIcon,
UltimateAmount and IsDead. 0B6C adds placeholders only, for a slot with nobody (n26 to n29). A player's item comes of 1A36 on
that player's entity, which only the team controller 0C90's client-only entry n172 plays (n171): for a local player that is an
omniscient spectator (n11) it takes the player's possessed body (n2) and adds the item (n17 STUStatescriptStateUXMatchPlayer,
m_hero GetEntityHero of the body). The controllers' frames went to their own clients alone, so the bar's heroes were blank (user,
2026-11-23). A spectator's client now gets every team player's controller graph as its root instance alone, one plain full
frame on the player's entity with no state and no variable (showController); a team player's client keeps the 288D team entry
there and gets none. 1A36 reads its own variables and the bodies' alone. The runner's copy would not do: it holds the
instances 288A, 0215, the hero select 288B and the team entry 288D (on a spectator's client the full-team crash, see
teamListed), the hero filter n6 (STUStatescriptStateHeroSelect: its begin adds a filter to the state entity's
component 74), and the switch notice controllerNotice writes into the switcher's and each teammate's runner (v4513 to v4515),
which n244's Watch posts as "%1$s switched to %2$s (was %3$s)." (n241, unless Respawn As Random Hero, n240): once a copy.
With no variable n242 (v4513!= v4514) stays false. 0C90's other client-only entries do nothing there (read in the data):
n153 (colorblind settings) and n225/n227 (0x113E, the kill feed 0xDEA) begin only for LocalPlayer == Owner (n155, n224); n214
plays the HUD 20E4, whose HUD is behind the same test (n24) and whose own match player item (n3, n10) needs #23604 on the
master entity, which no graph writes. INFERRED that the client runs a remote instance's client-only entries as it does the
owner's. The Practice Range's controller 13C1 plays no 1A36, so a spectator there gets no
items of its players, in retail too (INFERRED from the data). The other player of 1A36 is the bot controller 1882 (entity
004F, STUDerpBotEntityComponent); an AI player here runs 0C90 as a player does and gets its item through n172. Not game-checked.
The spectate controls come as the action byte of the spectator's commands; the client's tables of actions
and logical buttons and the input bindings of the spectator's mode name them: 10 Spectate Next, 11
Spectate Previous, 17 to 28 Spectate Player 1 to 12 (1 to 6 the first team's players in the match's order, 7 to 12 the
second's), 12 Spectate Self, 41 Spectate Target Under Reticle and 14 Spectate Toggle 3P. The default bindings
(STUGenericSettings_DefaultInput) put Lock On (the command's button 0x10) on the left mouse button, 41 on the right and
14 on Space (key names INFERRED from the same keys' play bindings); Next and Previous are on gamepad buttons only. As
retail's (user, 2026-11-22): the left click watches the next player, the right click the one before, and Space and
Spectate Self go to the free cam, which stays until a click or a Spectate Player (spectatorCommand). The client's graph
055A reads these buttons otherwise for an omniscient camera (Lock On aims, 41 watches the player under the reticle or
goes back to the own camera); the server runs 055A (above), and its button states change no view target on the server
(INFERRED that retail's watch choice is the server's, as ours). Every action and button change is logged. The client's spectate message, 42700
{options, set type}, comes from STUStatescriptActionSetLocalPlayerSpectateOptions: the camera's 114D n11 (above) and graph
1147's admin panel, which also needs STUConfigVarSpectatorAdminPanelEnabled, false in the retail client. 21620 and 42700 are in the
input recording (kinds camera and spectate). Not game-checked: the controls, the start in the free cam.

With the camera's graphs a Static Camera key is theirs (spectatorCommand leaves the view entity to a camera without
graphs): 0D04 n34 asks STUConfigVarGetCameraBookmark, which the server answers from the cameras it sends in 20312 (a map of
#17771 found, #1629 position, #634 facing, #9362 the field of view, as the client's builds it), and n24 sends the
camera 0x6D4; n37 sends the camera the field of view in 0x17BA, which 055A n237 makes the camera's #9362 (n222 caps it at
#34497, 70, from above only). The server's cameras have the free cam's own field of view, 70 (055A n158): with the f32 0
they had, a key made the camera's view 0 degrees wide (INFERRED from the graphs). 0D08
then takes it: n5 STUStatescriptActionGetFlightPathToPosition, a class with no client code (no dispatch tables on either build: only
the game server computed it), writes the path #375 while #8673 holds (055A n110 sets it; button 116, bit 0x20, clears it while
held); with one point or none n6, n20 and n7 put the camera there at once (a MovementMod's place operation, kind 0), else n27
adds the goal and n2 STUStatescriptStateGenerateMoveToFollowFlightPath flies it along the points at min(25, #8769) m/s (#8769
is 055A's speed, 8) through n1 STUStatescriptStateSetMoverPosition, and ends within 0.25 m (n12, n8). The client's 0D08 n15
goes to its own camera, and the server names the camera as the view target. The server keeps where the graphs put the
camera (cameraAt: its mover, which the commands fly and 0D08 and 055A n79, at a followed body's head, place) and gives the
path as the line from there to the goal (INFERRED: the path class's fields name no path data, only m_startPosition,
m_goalPosition and m_out_List, and the schema has no flight network), so a camera its input flew flies to the key from where
it is. Where the map's collision stands across the line (lineClear), there is no path and 0D08 n6 n7 put the camera at the
goal at once, as SetMoverPosition would fly it through the wall. A camera with no mover data is not where the server
has it once its input flew it, so it gets no path and goes there at once. The path reaches the client with n2, whose codec none+u16 is its point index (the word its begin sets
0). An action presses the camera's button once, in the first command that carries it, as spectatorCommand takes it: pressed
in every command, a second 0x6D4 made 0D08 n29 put the camera there at once. Not game-checked.
The camera's own keys are the client's: the camera's graph 0B6B runs 0D04, whose logical buttons 133 to 141 (Static
Camera 1 to 9; actions 29 to 37 in the table) set #8550 to 0 to 8 and 142 (Objective Camera; action 38) sets it to 9.
A static camera is an entry of the owner's spectator component (84: {u64 key, vec3 position, vec3 facing, u32
index, f32}), which only 20312 fills (via the node STUConfigVarGetCameraBookmark, reads it by #8550 and
outputs found 0x456B, position 0x65D and facing 0x27A); 0D04 then sends 0x6D4 to the camera, which 0D08 takes. Where the
original servers had the nine places of a map is in no client file, so the server sends its own (below): one 20312
{: { key, position, facing, index, f32}} a camera, to a spectator once its controller
is sent and to a player moved to the spectators, the index 0 to 8, the key the map's GUID and the f32 the field of view. The handler's
store (read in a dump of the client) adds the entry to the component's array (40 bytes an entry, the
count), or puts it in place of the one with the same key and the same index. STUConfigVarGetCameraBookmark looks an entry up
 by #8550 and a GUID it reads from the world (of the object), which makes
a map header (type 09F) of: the key is the map. The server used to send the index + 1 there, which the lookup never
found. The f32 is the camera's field of view: STUStatescriptActionSaveCameraBookmark sends its m_cameraFov (#9362) in that place. Another project's notes call 20312 an effect queued at a position; the
store is a keyed list, not a queue. Searched for the original places and not found: the map's label and text chunks
(empty), its placeables (no entity with a first-person component or a camera graph), its header and map asset, the STU
schema (no class of a 20312 entry's shape) and the client's strings; only 20312 fills the list. A spectator saves its own:
a Static Camera key while the modifier button 111 (bit 0x01) holds 055A n100's #8556 goes to 0D04 n7,
STUStatescriptActionSaveCameraBookmark, which online sends the server 21620 { u32 index #8550, f32
m_cameraFov #9362} (message, through the server link) and keeps nothing; in a replay it
writes its own store. The id is verified in client behavior: the message's descriptor (dispatch tables slot 2) holds
0x5474. The client keeps the 20312 entries in the spectator component 84 (written only), which
starts empty with the component and is never saved, so each match needs them from the server again. The server keeps the camera where
its mover stands, looking as the spectator's last command looks, at that index (Match.SaveCamera; an index past 9 is
dropped, a field of view outside 0 to 180 is 70) and sends it back in 20312, which takes the place of that index's entry:
that key then flies there (spectatorCamera answers the saved one first). The lobby keeps it in the account's profile, one a
map and key (gamehost.CameraSaved, profile spectator_cameras), and the account's next match on that map sends it in 20312
with the server's cameras (gamehost.PlayerSpec.Cameras). INFERRED that the original servers kept them past the match: the
entries carry the map as their key, which one match's would not need. Not game-checked. The Objective Camera is 0D04's own sum from game message 0xC49 {0x4E7 place, 0x92
facing, 0x3BA flag}, which its state pos 35 takes (#8792, #634, #8793): the place +, or with the flag 7 m
behind the place along the facing and 3 m up (pos 27 to 29), put where a sphere cast of 10 m from the place towards it
hits (pos 31), looking at the place (pos 36). The mode graphs hold 0xC49 up for everyone, the place 1.5 m over the
objective's entity (0xF4A pos 460, 0xEC2 pos 394), and the payload's graph its own place and facing with the flag set
(0x1225 pos 286). The spectator's camera holds 0xC49 as a body's script does (holdModeSignals, match/camerascript.go),
so Objective Camera (action 38, logical button 142, which 0D04 pos 30 takes as #8550 9) is its graphs': 0D04 sends the
camera 0x6D4 with that place and 0D08 flies it there, as for a static camera (on Hanamura Assault the camera holds it 3 s
in). A camera without graphs gets no Objective Camera (staticcam.go showObjective). The mode's world answers the objective's place (STUConfigVarGetEntityPosition: a map object's pose, a
body's or a bot's feet), which it used to answer with nothing. Not game-checked.

The static cameras are the server's own (match/staticcam.go): one over each objective point's zone (the map's objects
that run the point graph 0xE8E and have an area) in the objects' order, then one over the first spawn point of each
team, nine at most; Numbani gets three. Each stands as the Objective Camera stands from its point: 7 m behind it along
the facing (from the first team's spawn towards the point; a spawn point's own yaw) and 3 m up, pulled in to 0.5 m off a
wall in the way, looking at the point. Static Camera n (action 28 + n) makes a 0123.003 of the spectator's own on its
client at the camera, or moves that entity there with a new break count (a jump), and the player's 44 names it as the
view target, as for a watched body; Spectate Next, Previous, Player n, Target Under Reticle and Lock On go back to a
player, and joining a team destroys it. The same cameras go to the client in 20312. Not game-checked: whether the
client takes its view from an unpossessed 0123.003 and its movement's yaw and pitch, and what the client does with
20312's entries (0D04 may move the spectator's own camera with them, which is not the view target then).

## Data center

The settings' is the data center (datacenterOverrideStr), not the room's name: loading a preset, the client looks
it up in its data centers (empty is any) and says "Preferred data center is no longer available"
(lobby error 121) for one it does not know, then puts its own there. Rooms used to keep their name there; the server
now keeps it empty in what it makes, takes and sends back (anyDataCenter), as it offers no data centers (35500 lists
none). The room's name is its link identity's gameTitle.

## Room name

24019 {kind, text, value} with kind 1 is the room's name: the client sends it once its room is made, with its player's
name as it formats it, and after an edit, refused past 64 characters. The name goes to the room's
metadata, which the room's bindings and the game browser show. Kinds 2 and 3 are Team 1's and Team 2's names (sent as
"Team 1" and "Team 2" with the room's name, and on a rename; 64 characters at most), 4 and 5 their colors
(the value of the UI properties 0x67E7 and 0x67F1, an STUTeamColor GUID, asset type 0CE; the server refuses another
type). The room keeps them (services.CustomRoom.Teams) and sends them as the list of 23304 and 23310,
{ color, team, name}: 23310 puts it at the custom game object's, where the lobby's Team 1 and
Team 2 labels look a team up by and show the client's own text for a missing or empty name.
The server used to send the members there, which named Team 1 after the first member. Not game-checked.

## Start's other actions

24018 action 2 is sent by one button of the in-match lobby graph 0BCE (pos 8, UI command 0x61C3); action 1 there is
START (0x679D, node STUStatescriptActionUXLobbyCustomGameStartInstance), 3 RESTART MATCH (0x6658), 4 BACK TO LOBBY (0x6062), 5 Start Game Mode (0x679E). No
label for 0x61C3 is in the client's data: the lobby layout (05A/04E7) binds its buttons by command name (StartCommand,
BackToLobbyCommand, RestartMatchCommand, StartGameModeCommand,...), the model 116/01E6 lists the commands by id only,
and the client enables only 0x679D, 0x679E and 0x6658 for the owner. The server takes 2 for End Match
(INFERRED: the text END MATCH, 0x2D0A, is next to RESTART MATCH, 0x2D09, as 0x61C3 is next to 0x6658 in the model): the
game server ends the match with no winner as a game over of its mode graph does (Match.EndMatch; a paused match goes
on), and once it is finished the room's lobby rules say what comes next (GameFinished). Every action is logged. A 1.74
client may never send it. Not game-checked.

## Proof

Protocol regression tests cover room context for two members, active map stream closure, AI identity, swapping,
removal, ID reuse, the AI sent to the match, the list bounds, the team commands and the room's match. Protocol tests also
cover one hero's settings from the editor and from Start's upload, the team sizes and mode settings of the mode entry, a
team over its size and a free-for-all mode. Match tests cover the held waiting stage and Start Game Mode with the mode
script, Game Mode Start's three choices, a free-for-all match's full teams, the mode graph reading a mode setting,
settings validation, and an AI player that finds, turns to and hurts an enemy. Only the button's action number has been
seen in game; the hero settings, mode settings, team sizes, free-for-all modes and the AI in play still need an in-game
check.

## CustomGame.proto

`CustomGame.proto` defines the lobby settings carried by room settings (message 24008), `CGOptions`:

The client writes and reads the lobby settings as text too (the Workshop's settings text), each field under a keyword of a per-language table, whose entries are text ids (07C). That names every field:

| Field | Number | Keyword (text id) |
| --- | --- | --- |
| mapRules.mapChangeRule,.backToLobbyRule | 1 | Map Rotation (0x4122), Return To Lobby (0x2C4C) |
| teamRules.performTeamShuffleRule | 2 | Team Balancing (0x2C45) |
| teamRules.maxObservers | 2 | Max Spectators (0x5A92) |
| teamRules.swapTeamsIfNoShuffle,.pauseOnDisconnect | 2 | Swap Teams After Match (0x7063), Pause Game On Player Disconnect (0x7110) |
| rulesetMapPairs, savedGameRulesets | 3, 4 | (the map and mode lists) |
| matchVoiceChatEnabled | 5 | Match Voice Chat (0x6A04), Enabled or Disabled |
| datacenterOverride (u32) | 6 | |
| description | 7 | |
| rootLogic | 8 | |
| difficultyGUID | 9 | |
| allowSkirmishers | 10 | Allow Players Who Are In Queue (0xF25B), Yes or No |
| useBalanceTestIfAvailable | 11 | Use Experimental Update If Available (0x102F5), Yes or No |
| minimumLatencyNS | 13 | Minimum Latency (milliseconds) (0x1249D), written as the nanoseconds / 1,000,000 |
| linkIdentity | 14 | |
| datacenterOverrideStr | 15 | Data Center Preference (0xAADE) |

The settings text also has Max Team 1 Players and Max Team 2 Players ("Max %1$s Players", 0x5A91, with Team 1 and Team
2) and Max FFA Players (0x6ABB). nextMapRule has no keyword: the text cannot set it. Start logs the fields the server
does not act on ("Lobby fields").

Allow Players Who Are In Queue is the client's play while you wait in queue: off, the room refuses a player whose party
searches a queue, a Join from the game browser and an accepted invite alike (handlers' joinsWhileQueued); a room whose
settings never had the flag lets the player in. A new room has it on. Last settings saved while off was the default go
back to the client with it on (fetchPreset), as Create sends them for the new room. That it refuses only those players and that
the browser still lists the room to them is INFERRED from the setting's text. Not game-checked.

## Gaps (custom games, outside game modes and the Workshop)

Found by reading the client's data and code; not game-checked unless an item says so.

- **Mode settings the clients read themselves** (0x2543, likely Enemy Health Bars, read only by the nameplate graph
  0D24; 0x2544 only by 0DEA) go to the clients in 20300's game setup, (CGGameRuleset.masterVars), after the
  viewer's entry the first servers sent there. The client's ruleset read looks a key up there before
  the mode's own values; Skins 0x2535 is read so by native code alone. The merge a784ace50 dropped
  this list and the teams' hero rosters from 20300; both were put back on 2026-11-25 (masterVars,
  gameStruct). Only the lobby's room check tests the list against the mode's schemas.
- **Mode settings read as the mode entity's variables.** Respawn Time Scalar 0x253B and Allow Hero Switching 0x2533
  (body graph 0C8E), Competitive Rules 0x2548, the Lucioball ball counts (0F9D), the CTF flag rules (2E98, 0CDE, 0DAA),
  Door Health Scalar 0x2FB7 (0CA7), Endless Mode 0x2C7A and Training Bot Respawn Time Scalar 0x6C03 (0BA8) are read
  from the mode entity (STUConfigVarGetMasterEntity), not by GetGameRulesetValue. The mode's runner holds the room's
  values as that entity's variables from its start (modescript.Config.Rules), and the bodies, controllers and map
  objects read them there. 0C8E n65 makes the respawn wait: max((2153 + (0xD40? 3: 0)) x 0x253B + 0x3367[team], 1).
  Spawn Training Bots 0x6B7A has no reader in the 1.74 data: the match makes no training bots when it is off.
- **Lobby settings.** Max Spectators (CGTeamRules.maxObservers, settings, 0 to 12 by the client's check
  6 when unset) is how many spectators a room seats (services.CustomRoom.Observers) and the spectators' places
  the game browser shows. Allow Players Who Are In Queue (allowSkirmishers) and Minimum Latency (minimumLatencyNS)
  apply (CustomGame.proto above, and below). Not applied, as the server has nothing they would act on:
  matchVoiceChatEnabled (no voice service), useBalanceTestIfAvailable (no other build), difficultyGUID (no reader
  known). datacenterOverride: see Data center.
- **Minimum Latency** (settings, nanoseconds; gamehost.MapSpec.MinimumLatencyNS). The game server holds each
  datagram of an open link back by the floor less the link's own round trip (internal/game/server/latency.go): the
  lowest of its last 16 samples, each from a datagram of ours leaving to the game's first ack of it. So the client's
  LATENCY figure, the round trip from its probe to our ack, is at least the floor, and a link slower than the floor is
  not held. The handshake is not held; the datagrams go when the server next runs (a datagram in, a tick), so the floor
  is kept to within a tick. The client's commands are not held. That this is what the original servers did is
  INFERRED from the setting's name. Not game-checked.
- **Invites** (game-checked: an invite reaches its player and Accept joins). 24001 {account, typed name, u8, u32, i8,
  flag} is Invite: the server sends the named player (by account, else by typed BattleTag) 23302 {the inviter's card,
  room id}, which the client shows and keeps (lobby +664). Accept sends 24006 {room id}, which joins the room as
  a guest as the browser's Join does; Decline sends 24007 {room id}, and the room forgets the invite. A player already in
  a room joins no other. A room that closes sends every invited player online 23303 {room id}, which clears the kept
  invite when it is that room's. Not game-checked: 23303.
- **Modes on and off.** Bit 0 of a mode entry's flag byte is the mode on or off: the Modes screen's toggle
   sets it with and sends the entry, and the client takes the maps of a mode that is off out of
  its list. The server keeps the bit as the client sent it; set again by the server, a mode turned off came
  back on (seen in game). A map entry's own copy of its mode is still marked on.
- **Hero select after Change Hero.** Change Hero sends a pick without a hero (288B pos 39), and the server turns v2114
  off. The client's pick node (pos 241, then 213 and 30) then sends the hero the screen shows (#14152), which is the
  hero being played. The server turns v2114 back on for that pick too, as retail's pos 271 did once v940 named the
  pick. Left off, the screen sent no pick of another hero (pos 167 needs it on; seen in game).
- **Presets** (game-checked: saved and loaded; internal/lobby/handlers/custompreset.go). The server keeps them in the
  profile. The login's 40900 {[id, name]} is the client's list (lobby +4424, ids below 200). Save is 40802 of kind 0
  { id} with its parts (Start's upload is kind 1, id -1), then 40808 {id, name}; a name for a preset the server
  kept no settings of (its save was refused) is refused, so no empty preset shows in 40900. Delete is 40801 {id}. 40802 of
  kind 1 is also the client's autosave (graph 0xDFC: a Wait loop around STUStatescriptActionUXAutoSaveCustomGame), which uploads the kept copy when it differs from the last one saved (stores it). Every 40802 begins a new upload: what an unfinished one left (its rules among them) is dropped. Showing the
  presets sends 40800 {id, false} for each id, then {-1, true} for the last settings Start uploaded; 40901 (kind 0 a
  preset, 1 the last settings, 2 a custom game link) and its parts 40902 to 40906 answer, in the order of the editor's
  snapshot.
- **Practice Range settings.** Spawn Training Bots (0x6B7A, read by no graph) off makes a match without training bots;
  the Training Bot Respawn Time Scalar (0x6C03) scales a bot's 3 s of death, as the bot graph 0xBA8 does (pos 41: 3.0 *
  valueOr(ruleset 0x6C03, 1)). Training Partner (0x730A) is read only by the graphs 0x265F and 0x26F8 of the entities
  0x3963 and 0x3992 (0x26F8: an entity that reads it off takes itself away, pos 1, 2, 0; on by default in the Practice
  Range's ruleset): not applied. The two stand on the Practice Range (placeables 267 and 586) in data/map_static_174.json.
  The shipped object tables are what cmd/extract-objects makes from a graph file cut to the graphs the running objects
  run (its test); with 0x265F and 0x26F8 added to that cut, the two, and nothing else of any map, move into the running
  table. That changes nothing in a match yet: a Practice Range match runs none of its map's objects but the health
  packs' pads and creates no static object (statics.go liveObjects), since its mode graph 0x13C0 is not run, so the
  partner is in no Practice Range, on or off. Training Partner waits on the Practice Range's mode and objects running.
  Not game-checked.
- **The game browser's search.** Each word typed is an entry of the search (splits the text): the word, the
  maps whose names match it, other records whose names match it, {group, index} pairs of the game mode
  list 0x0CA0000000000138 and the team sizes of a word such as 6v6. The server lists a room only when
  every word is in its name, its shared code, its map's or its mode's name, or its team sizes as 6v6, case aside
  (INFERRED: how the retail server matched a word is not in the client). The Filters screen's Heroes (UI property
  0x2101) sends the heroes it ticks at of the search (with the same helper as the modes and
  maps); the server lists a room when either team's roster allows one of them (INFERRED: any, not all, since the screen
  ticks every hero at first).
  The Filters screen (texts 0x59B2 to 0x59B8: Max Ping, Only show games with space for party, Show Games, Game Modes,
  Maps, Heroes) fills the search's own fields: is the game modes it shows and the maps (seen in game:
  unticking Assault sent the eight other modes, the maps came as 64 GUIDs), and the server lists a room only when its
  map and the map's mode are in them (an empty list filters nothing). The other fields are verified against client behavior
  (fills the search, and are the Filters screen; handlers/browser.go searchText has the
  list): is Only show games with space for party {party size, on, second choice}: the Filters commit keeps
  the carousel's choice at service (by default), and write 0 0 0 for Off,
  size 1 0 for and size 1 1 for. They are the options of enum 0C8.081 (UI property PartySizeFilter):
   RoomInGame, "Room In Game" (0DE.10D88), and RoomOnDeck, "Room In Lobby" (0DE.10D86), read from the
  install. The server lists for Room In Game a room whose free team seats hold the party, for Room In Lobby one whose free
  seats anywhere hold it (INFERRED which sections the original servers counted); is Workshop Games (three
  choices) and PC Games Only / Console Games Only, logged only (no room has Workshop rules, every player is on
  PC); and are the player's own, is always 3. Max Ping and Show Games (All or Friends) are not sent:
  the client applies them to the list itself. Not game-checked: the filtering.
- **Bans** belong to the client's Custom Servers (its lobby errors 58 to 61 and 76 to 84: That player is already banned,
  Unable to ban owner or moderator of a Custom Server, Ban list is full, the moderator, mute and access lists), which a
  custom game room does not have. Remove From Game on a player's row is 24002 (kickRoomAI).
- **Requests the client never makes.** 24015, 24016 {account, u8}, 24023 to 24028 have no constructor outside the
  protocol's own factory (a slot of its object) and its copy (and 24028's copy method); every request the client sends has one (24014's from Make Owner; 24017's;
  24001's). The same holds for 24021 {u64, u64} and 24022 {u64} (built on 24018's base class: their
  classes and are written only by the factory and by copies, where 24018's also has the
  sender of Start) and for 40810, 40811, 40813 and 40814 (their classes,
   and only by the group's copy switch and their copy methods, where 40800, 40801, 40808,
  40809 and 40812 each have a sender:, and). So no handler is needed for
  any of them. The lobby logs each as "not handled" with its id.
  23318 {text, u64} and 23319 {u64, account} are not answers: the client puts them in the room's chat as notices
  (formats 0x0DE0000000000E39 with the text; a text id, with the account's name when it has one).
- **The CustomGames answers the server does not send** (local asset inspection lists them). The client's dispatch of the
  group (23300 + n) hands 23312 to 23317, 23320 to 23325 and 23326 to 23331 to three part assemblers of its
  lobby service: each keeps a first message and its parts by a 16-byte id and completes when a part's "more" bool is
  false. 23320 to 23325 are the answer to the browser's Join 24020: the client takes 23320 only when the lobby context's
  id matches the requested room id, as joinListedRoom sends it; 23321 to 23325 follow only when additional parts are
  indicated, and the server sends none. 23326 to 23331 answer a serialization test and require nothing from the server.
  23333 is tournament-mode pending-game setup, not a retail custom game.
  23332 sets the show-mode matches-finished flag read by STUConfigVarShowModeMatchesFinished: graph 0x0280 (played by
  0x17E4, which mode graphs name) switches on it between a presenter of the screen 05A 0xAA and a switch on
  STUConfigVarGetLocalPlayer that sets UI properties 0x68E3, 0x6479, 0x681B or 0x621C in #11840. The flag is only active
  under launch option tank_ShowMode, which also gates STUConfigVarShowMode, UXLobbyShowModeSplashScreen and LAN announce
  (05A 0xED UX_Lobby_Show_Mode_Splash, 0xCF UX_Lobby_Show_Mode_Thanks_For_Playing). 0x0280 n3 shows 0xAA
  (EndOfMatch_Countdown) on its false branch, the only one a retail client takes. So 23332 is for an event's kiosk
  clients, and the server never sends it. Stubs and Workshop parts from the same sweep: 40605 and 40907 to 40911 have empty handlers, 23308,
  23309, 23316, 23324, 23330 and 40905 carry Workshop rules (the Workshop is not built).
- **52901 is Rejoin Match** (internal/lobby/handlers/rejoin.go), for queue matches and not custom games: the main menu
  (graph 1214) shows REJOIN MATCH (text 0x4589) in place of PLAY while the client's match lobby has an id, is of type 4
  (GAME_QUEUE) on a queue whose 0C7 record sets m_rankedRuleset (the competitive cards 0121, 0151, 01B3 and 01B4 do,
  Quick Play 00ED does not) and the play state is 3 to 6; a press sends 52901 {lobby id} (node
  STUStatescriptActionUXLobbyRejoinMatchmakingRanked, sender). The game server marks a leave whose game dropped (gamehost.Left's Dropped, with the
  player's team and role); for a competitive match the lobby keeps it and sends the 53000 of a popped queue on the
  match's card, at once while the lobby connection is up, else when the menu is ready after the next login, if the
  match still has players. 52901 for that match puts the player back in it on its team and in its role (JoinMatch and
  20600); any other, or a match that ended or is full, gets 53003. Not game-checked.
- **What the mode graphs hold up for everyone** (STUStatescriptGameMessageTargetBroadcast: 0x692, 0x694, 0x695, 0x700, 0x701, 0x713, 0x727, 0x6FD,
  0x735 and 0xC49, in 0xF4A, 0xEC2, 0xF60, 0xF73, 0xCE8, 0x29A6, 0xD76 and the Practice Range's 0x13C0) reaches the map's
  objects and every statescript the match runs: the bodies, a hero's ghosts and pets (match.listeners, for the mode and
  for an object that holds something up for everyone; the mode's holds go to a body's script as an object's do). The
  hero graphs that listen take them so (0x1C7 0x694 and 0x700, 0x1D8 and 0xD38 0x694 and 0x713, 0x456 0x700 and 0x701,
  ...). With a mode script the server no longer holds its own stand-ins for 0x694, 0x700, 0x701 and 0x702 on the bodies
  (holdGate); without one, and once a failed mode graph is dropped, it does. The other listeners are graphs the server
  runs none of, the controllers 0xC90 and 0x13C1, the hero select 0x288B and the modes' body script 0xC8E: the server
  stands in for them where it says so. The spectator's camera 0D04 holds them as a body's script does
  (match/camerascript.go: its Objective Camera takes 0xC49). Not game-checked.
