# Known gaps

Everything that does not work or is not proven, plainly. Each entry has an id, which the ledger, PROOF.md and
DECISIONS.md use where they refer to it.

## gap-race-detector

The default gate runs without the race detector (D12). Focused `-race` runs with cgo and GCC cover the remote
package/sign-in regressions and the durable-journal/launcher regressions. The complete game engine has not had a
full race-detector run. An earlier lock audit read every goroutine that shared state, at the close (REVIEW.md):
it found a session's cleanup changing shared maps outside the
state lock, which a test showed could stop the process, and that is fixed; its tests run many times on one, two and
eight processors, which shows an interleaving only when it happens. The audit was made before the map objects were
ported (gap-match-rules) and does not cover them. The one goroutine beside the tick that reached them, the training
bots' way search, is given a world the tick never writes: the map with a copy of what only stands, taken on the
match's goroutine (`match.waysWorld`).

## gap-end-to-end

The end-to-end check (`internal/game/e2e`, DESIGN.md, test plan) is offline: a run that passes says the server sent nothing
its rules see as refused, not that the game works. The gate runs it with every other test; it caught the
two bugs of the 2026-10-15 live test it was built for (the mode entity's full frame dropped, the RIP-Tire's create with
the hero's component 123) before their fixes. What it does not check:

- The outcomes of what its players do, but for one death. The body an ultimate's charge goes to and a switched hero's place
  are not judged: the owner's client is not sent its own body's place, and the charge is a statescript variable the check
  does not read, so neither has an oracle at the wire yet. The fall run (King's Row's Hybrid, two players; gap-death-view)
  walks A along a path the collision gives to the nearest drop into an out-of-world solid, steering by where B's game sees
  A's body, and judges A's death script as A's game reads it (the chunks read by `script/decode` as the client reads them):
  never the kill cam's replay with no replay, and the spectating at n67's timeout. A fall that never comes fails the run.
- The answer keys: the client's own predictions were measured offline against 332 recorded keys (the replay harness is not shipped in this snapshot).
- The controller rule (`controller_c1_carries`) reads whether a frame carries something, not
  whether it is new: a delta carries again what the unacknowledged chunks carried, so a C = 1 frame that only carries that
  again passes. The Practice Range's hand-written controller is read by the same rule.
- A component in an update that no recording saw on the definition is listed, not judged (its rule's text in the report
  says why); a definition no recording describes is unknown to the component rule, except that component 123 (the hero) on
  one that is not a body of the install's roster fails. Without optional local match recordings every definition is unknown to that rule.
- Its reader of the frames is `servertest`'s, and of every entity's statescript chunks `script/decode`'s (rule
  `frame_readable`); both follow the server's writer and the client's reader where the client's functions were read; a part
  of a frame the server writes and that reader does not know fails the frame as unreadable, so the reader must grow with the
  writer. A placeable's chunks are read against the graphs the map gives it; an entity whose graphs neither the install's
  definitions nor the map's placeables give is listed unknown, not read. The game mode entity (0x16B2, about 1,400 chunks a
  hosted run) is one: its definition's statescript component lists no graph, yet read from an empty table its delta of
  tick 50 (on King's Row, Gibraltar and Nepal's Control) names instance 2 with no descriptor and no record, which the
  decoder holds the client to refuse. Whether the client's mode entity holds instances the server
  never sent (the mode's own setup) or the server's first mode frame is one the client refuses is not established
  (HYPOTHESIS either way; settled by the client's instance table of the mode entity in a sampler session).
- A hosted run plays 40 s of script after the teams are assembled and the bodies are out of their rooms (from 40 s of match time; the Range 44 s, from 4 s), so nothing past a mode's first phase is
  played. The run has two players, so Elimination and Yeti Hunter take their two-player (duel) branch (0xD0B pos 132 on TotalPlayerCount == 2); the full-team branch (a 5 s countdown, pos 133) is not played. The run waits for the bodies to leave their spawn rooms (up to 150 s) and fails (rule `body_leaves_spawn`) when a player has no body or
  its body never gets 20 m from where it was made. The walk can take a body off a drop (a run on Nepal had the Reaper of
  the `.hero` command walk off a drop near (-51, 1, -84), whose columns end in an out-of-world solid 7 m down, and die); the report notes every
  death a game is told with where its body was, and rule `hero_command` takes the respawn's body as a new life,
  which must be of the commanded hero, not as a second body of the command.
- Not written, for want of a phase or an oracle at the wire: a mode's flow to its winner and the end of the match (no run
  lasts so long), the movement as the recorded matches
  have it (a replay of recorded inputs through the mover), the patch applied to a copy of the install and read back (it
  needs a content package, built from the user's local client install), the lobby phase (sign-in, the lobby's
  frames, parties and the queue, profiles), the end-of-match 20304 and the statics sent before the answer to the map
  loaded (the simulated game sends that at once). The rules that are written: DESIGN.md, test plan.
- The sides run (King's Row's Hybrid, one player choosing sides; gap-team-choice) checks the team the client holds its
  player on, its team lists and where its bodies come; what its HUD and team lists show is not decoded (no oracle at the
  wire: the HUD's text is a client-only state, the lists a UI of the client).
- The mechanisms run (Team Deathmatch on King's Row, two players on opposite teams; `mechanisms_test.go`) walks both players
  to each other over the map's cells until they stand within 3 m on one level (a walker that a post or a ledge the cells do not
  show stops steers aside and jumps, then leaves that place out of its path, as the generic walk does), then each pushes the standing other once: a sound wave (0x776 pos 30)
  and a whip shot (0x1259 pos 32), the packages that name their own velocity (`m_knockbackOverrideVec`). Rule `directed_push` judges the
  target's movement records as the pusher's game reads them: a ground speed along the aim within 30 degrees, and a rise (the
  install's vectors go along the aim and up); the push's size is not judged, and that the server's push of a target is the
  client's own branch stays a HYPOTHESIS until a live push. Two ways the scene can fail are the script's, not
  the server's, and the rule says "cannot": bodies that do not meet in 120 s (the push is not made; the report gives where
  each body was every 10 s, the movement records the other game had of it and how many path searches found a path; before
  the walkers steered round what stopped them, two of 96 repeated runs of the check stood 120 s at the same two places), and a target with a wall within 1.5 m along the aim
  that still rises (the mover slides the push along the wall, which can take all its ground speed: a run had the sound
  wave's push turned into (-1.9, 7.6, -0.3) by a wall 0.5 m ahead; a target against a wall that does not rise fails). Then one player picks the hero whose ready state's own path leads back
  to its begin (0xF2 pos 5, the only one in the install), presses ability 2, confirms with fire, presses during the cooldown
  and after it; rule `button_reentry` judges the owner's copy of the body against the client's TryComplete and link entry: the ability the first press began ends, the press in the cooldown leaves the
  ready state on, the press after it begins the ability again. The player faces, of sixteen headings, the one with the most room
  whose aim falls on open floor at the body's level: an aim on something 0.9 m high beside the body, or on a slope, was
  refused by the finder, the ability stayed on and the rule failed (3 of 72 repeated runs of the check). It needed the IfButton list read by rid (`31226cef`) and
  the placement aim (gap-placement-aim); without the aim's class it fails (the ability never ends). That the body lands
  where the aim found is not judged (nothing at the wire says where the client's own finder put it). A message state's filter per source
  (`held-filter`) runs in the existing runs (0x121E pos 9, an only source refused) with nothing at the wire to judge.
- The session recording (`internal/game/server/record.go`, DESIGN.md, test plan) is proven offline only: each of the 16 runs,
  recorded, plays again to the same datagrams on the build that recorded it, with the state trace on in the replay and off in
  the run. No live session has been recorded yet, so with a real client it is open whether the server gives the same bytes
  again: its pings and their pongs (stamped with the server's clock), a game that connects again on the same socket, ticks a
  slow server skipped, and the lobby's calls in the middle of a match are not in the runs (HYPOTHESIS that they replay the
  same; refuted by a live recording whose replay on its own build differs). A switch set while a match runs is not recorded:
  the replay has the switches set when the match was made.
- A match's bodies walk on a flat floor until its map's collision has loaded in the background
  (`collision.Library.WorldWhenReady`), and when that happens is the machine's time, which a recording does not have. The
  end-to-end check and the replay load it before the match is made. Found by the replay: recorded with the race, Skirmish and
  Yeti Hunter differed from their recordings in the heroes' first ticks (D.Va and her mech made on one spot fell differently),
  and two replays of one recording differed from each other; with the collision loaded first, two replays were the same byte
  for byte and all 16 runs replayed to their recordings (the sides run came later: its recording holds the lobby's call
  `choose_side`, which the private replayer does not take yet, so its replay is not proven). A live server begins the load when the match is made and a game
  takes seconds to load the map, so its bodies should have the collision (HYPOTHESIS; refuted by a live recording whose replay
  differs at a body's first moves). Bots are made at once: in King's Row VS AI (test server 2026-11-24, match D0DE) the bots were
  made 0.9 s before the map's collision, and two of them fell under the map's barred height 3.7 s later, 15 m from their spawn
  room (INFERRED: they walked out through its walls on the flat floor). Now a hero bot's body takes no commands while the load
  runs (`Match.mapLoading`, `collision.Library.Loading`; the commands are dropped before they are recorded, as in a pause), and a
  failed load keeps the flat floor. A player's commands are still taken during the load: dropping them too failed 25 match
  tests whose presses came during it. TestFillersDoNotWalkWhileTheMapsCollisionLoads. Not game-checked.

## gap-frame-tracing

Windows event tracing of the game's frames needs an elevated session, which the work does not have. The frame rate is
read from the game's own frame counter and from the server's count of the client's command frames.

## gap-menkai-data-tests

419 of menkai's 2,512 tests skip without its gathered data folder, which is made by.NET extraction tools that would
have to be downloaded; they did not run here. Its platform test `platform_h0` fails here (its queue-card table is
empty for the map the test chooses).

## gap-graph-install

The statescript graphs and the ruleset defaults the matches run are not shipped: they are made from the player's install (D7) by
`internal/game/gamedata` and kept in `local/cache`. Two limits come with that.

- Without an install and without a data pack made from one, the server does not start (it has no graphs to run, and says
  so). With a pack (`openwatch data build` on a PC with the install, then `openwatch serve --pack <folder>`, or the
  server's own `local/cache` and `local/collision` filled by it) it starts with no install, and with `--pack` it never
  reads the install for the game's data even when `--game` names it (`--game` then only says which program signs in;
  shown live on 2026-10-19 at 13:17: sign-in, the Practice Range, a hero and a kill, with no collision built): the graph data, every map's
  collision and the map objects' models' physics are the pack's (`internal/game/datapack`); what is still read from the
  install, and is missing without it, is for the admin acts alone: their English texts, map pictures and item names come
  back empty, and choosing a competitive season after the recorded ones fails with the install's records unread. No game of that PC can sign in (only a process of
  the game's executable is), and `serve` listens on 127.0.0.1 only; `host` (gap-hosting) lets games of other PCs sign in by
  password, which need no game of that PC, so a pack alone is what a host can run from. An add-on that reads the install
  (the panel, the map viewer, scriptedit: their manifests pass `{game}`) is not started there, as the install is not
  there; one that names `{gamedata}` instead and has a `data` hook in its manifest is started with its own folder of the
  pack (`openwatch data build` runs the hook of every enabled add-on, `addons/README.md`). To play from a pack on the
  host's own PC, start it with `--pack` and `--game` both: the install then only lets the game of that PC into the
  lobby, and the server and the add-ons with a folder in the pack still read the pack alone. Run offline with a
  stand-in add-on and with the real panel (2026-10-19: what the panel serves from its folder is the bytes it serves
  from the install). Shown in the game on one PC (2026-10-19, `--pack` with `--game`): the pack made by the launcher's
  button, the panel served from its folder, a game that joined with the add-on's change sent its event, the Practice
  Range on the pack's data; a host on a PC without the game is not shown. The tests that need the graph data (`scripttest.Graphs`, `gamedatatest.Graphs`, and the
  332 offline answer keys) read it from the cache folder when there is no install (on 2026-10-19 the keys passed from a pack
  alone, and with the install hidden 44 tests pass and the 14 that read the install itself skip); the end-to-end check
  runs its server from a pack alone with `OPENWATCH_E2E_PACK=<folder>`, its rules still judging by the install (on 2026-10-19:
  20 of 20 runs pass, the install unchanged); the tests that read the install itself (`castest.Game`: the end-to-end check, the storage tests) skip on a
  machine whose `OW_CLIENT_EXE` (in the gate, from local developer configuration) and `local/game_path.txt` name no install, and
  the gate on such a machine passes without them.
- The install of the target build does not hold 20 records the earlier data file had, because their content is not in the
  install's encoding table: graph 7533 and 19 entity definitions (0x1343, 1344, 1346, 1347, 1349, 134A, 134B, 134C,
  1351 to 1357, 1C1E, 1C42, 2787, 307E). With them go graph 3905 and four definitions (0x2B8, 0x333, 0x63B, 0xFB6), which
  nothing else named. They are definitions with a model and a local idle-animation component (graph 3905 their
  rest pose; 307E runs 7533; the four are effect and contact-set children). The old extractor reached them only as
  server objects a map places (17 of the 19 are named by no graph, definition or body of that file). Of the 132 map entity
  chunks of the install 130 open, and none places any of them; the other two (maps 0xEEE and 0xF14) cannot be opened (no
  key 28b8ebb462b83eea in the install's keyring), and neither map has a record in the install (its content is not in the
  encoding table either) or an entity chunk the install opens, so no match on this install can be on them. HYPOTHESIS:
  those two chunks are where the 17 are placed (refuted by one of them placed in a chunk that opens). The 332 answer
  keys give byte-identical reports with and without the 20 records (the six report files of `OPENWATCH_KEYS_REPORT`).

## gap-spawn-room-volumes

- A player with no body yet waits at the first point, in the map's chunk order, of its team's current list (the mode's spawn
  tag, `match.waitPoint`, followed by `followWaitPoints` while it has no body), after LeSqueed's vm-casc-parser commit
  539bca2b; the hand layout (`catalog.GameMap.SpawnPoint`, the n-th point of the team and 1.5 m side steps) is gone. UNKNOWN:
  where the engine keeps a player before the mode has written its tag (the first map point whose team is the player's, else
  the map's first); the first body stands where the mode's pick puts it. That commit's pick rule (the first free point) is not
  taken: the client's own pick runs at the input plug (calls, verified against observed client behavior: a
  random start and a memory of m_timeBeforeIndexCanBePickedAgain seconds, `nodes.pickEntity`), against vm's reading that the class has no pick code.

The volumes of the entities a map places (a spawn room's, in the first place) are read from the install and the in-volume
evaluator `STUConfigVarIsPointInArea` answers from them; written, not checked live. What is in place: `graphmap` reads the map's area chunk
(0x0A) and the area uuid of each placeable's target tag data (`STUTargetTagInstanceData` `m_area`, +24 of the instance) and
keeps the oriented boxes with the placeable (`graph.Placed.Area`, `graph.Point.Area`, with the placeable's position and rotation);
`graph.Store.Volume` answers by entity id; a `query.World` that is also a `query.Volumes` (the match's search world is) answers
`STUConfigVarIsPointInArea` inside a target search as the client's evaluator does (the position, the entities of the list one by one,
true at the first entity whose volume holds it). The box test (`graph.Box.Contains`, the offset turned back by the box's rotation
into its own axes) is the C++ server's, and on Dorado it holds every spawn point of the six rooms' tags inside its room; the
client's own shape test (the entity's component 6) is not read. A map object's TrackTargets (`nodes.pawnTargets`, the
search of a spawn room, a payload's pushers and a control point) evaluates the filter's condition for each body, as the candidate, and
the object's world answers what the condition reads about it (the team `STUConfigVarGetTeam`, the place `STUConfigVarGetEntityBasePosition` and `STUConfigVarIsPointInArea`)
through the match's search world (`mapobjs.QueryHost`, `query.Native`), so a spawn room's own-team scan holds the heroes of its team in
its volume and the other scan the heroes of another team in it (a Numbani run gives each body the heal message of its own room and no
damage message; written, not checked live). Every body runs its team's body script (0xC8E, `Match.modeBodyGraph`, whatever runs its controller, after LeSqueed's vm-casc-parser commit e1d46d4a) and is healed by that heal alone, 400 a second (the lasting ModifyHealth of graph 0xC8E, HYPOTHESIS that the rate is per second, refuted by a session where a room heals at another rate); the match's own heal (`stepSpawnRooms`), of the amount that node holds (`roomHeal`, read from the graph data), is kept for a body that runs no such script (a mode whose team names no body graph), and had made it 800 a second for the graph's bodies. The same script holds the hero-swap prompt in the room (0xC8E n42 holds 0x68A on the controller, its n149 runs the client-only n145 that holds 0x725), which the Practice Range's bodies, whose controller is the hand one, lacked while the script was gated on a controller run from its graph. A room serves a team only while the mode holds its message 0x724 up, and then the team its variable 1777 holds (`spawnRoom.team`, after LeSqueed's vm-casc-parser commit c6a7e5c6: MEASURED graph 0xD62, n2 writes the message's team into 1777 and runs the scan, heal and damage only while it is up), so the match's heal and the in-spawn-room byte follow the mode's rooms of the round, where a room took the team of the spawn point nearest it and healed whether or not the mode held it up; for a living body of a team the mode has given no room the byte is the controller's hero select state's answer (`hasRoom`, `controllerAllowsSelect`).
A map object's TrackTargets also finds the map's objects
that stand, by their tags and places (`runtime.MapEntityFinder`, `match.objectHost.MapEntities`), unless its filter's kinds take
heroes only (`m_acceptBitmask` 1: the rooms' scans), and keeps its list when it ends, as the base search and the C++ server's objects did
(`map_entities.cpp` track, live in session 15): a control point's search for the tag 0x302 (0xE8E pos 7) lists its capture ring and
its next state (pos 5) sends the ring 0x79F (offline on Numbani: the ring's 0x267A is set 30 s in; written, not checked live). A
placeable whose instance data names no tags carries its definition's (`STUTargetTagComponent`'s `m_targetTags`, graphmap
`definitionTags`; the ring's 0x302 is there; HYPOTHESIS that the instance list stands for the component's where there is one, refuted
by a recording where a placeable with its own tags is found by a tag only its definition lists), so the mode's tag lookups see them too.
Our TrackTargets' transition fires at its begin when its plug has a link; the C++ fired the point's on the first find (it works for
the ring, which stands before the point's phase begins). Not done: the bodies' searches find no placed entity (the match's search
world gives facts only of bodies, bots and made entities, with no tags), the body worlds (`driver.BodyWorld`) and the mode's
world (`modescript.World`) do not answer `STUConfigVarIsPointInArea`, so the 29 graphs that read it keep their previous behaviour there. Of
the 212 spawn rooms of the install 210 name an area the chunk holds; the other two (map 0x705 place 91, map 0xce6 place 127) name
one it does not. A placeable takes such an area from another map's chunk whose box holds it (`graphmap.otherAreas`, after
LeSqueed's vm-casc-parser commit c6a7e5c6 cmd/extract-objects otherAreas; decoder 34): map 0xce6's two placeables that name it
take map 0x891's (the same place in another variant), and map 0x705's room, which keeps no volume, its uuid being held only by boxes
around other points (MEASURED, vm's reading, and the d34 cache's points: 533 with an area, 531 before), has a box of `match.room.box_width` by `box_height` around its placeable (HYPOTHESIS, the reference server's 16 by 12 m) as the match's spawn room. Only the target tag data is read: the other instance data that name an area (capture
areas, damage areas, gravity and dampening areas, AI hint volumes) are not read by any server code yet; the graph data keeps
them and every area with its shapes since decoder 108 (gap-map-data). HYPOTHESIS: the boxes are in world space for every
entity (spawn rooms: shown by the spawn points inside; the damage areas: `kill-volumes.md` of the C++ server), refuted by an
entity whose boxes only hold its points in its own frame.

## gap-link-late-datagram

When a datagram arrives late but inside the receive window, the link drops it and does not acknowledge it; Gibraltar's
link marks it received. No data recorded from the client shows which acknowledgement the client expects, so the rule
is the base's, which mirrors the client's drop rule as the base reads it.

## gap-link-kinds

The client has only been seen to send datagram kinds 0 and 1. What it does with other values of the kind field is not
shown, and the link writes the kind as a four-bit field without further meaning.

## gap-link-address-moves

The link moves a connection to a new source address when an authentic datagram with a not-yet-seen sequence number
arrives from it. A party on the network path that holds back a genuine datagram and sends it from another address first
can therefore move a client's address; one that can copy a datagram and forge its source address can point the
server's frames at a third host until the client's next datagram moves the address back. This follows from the
client's protocol; it matters when hosting for other PCs.

## gap-lobby-integrity

The lobby stream is encrypted but carries no integrity check (the client's design). A party on the network path cannot
read it, but can flip bits in either direction, including the game server's address, port, connection id and keys in
the hand-off message: it can break a client's game link, though it cannot learn the link's keys or forge its datagrams.
When joining through `openwatch join` or `OpenWatchLauncher`, the local lobby filtering proxy (`cmd/openwatch/lobby_proxy.go`)
enforces an endpoint allowlist derived from the OWS3-authenticated `Welcome` on hand-off (`20600`), replay (`51804`), and
voice (`51500`/`51501`) messages alongside DLL destination policy, preventing misdirection to unapproved third-party hosts.
The server treats every lobby message as possibly altered, after the handshake as before. It matters when hosting for other PCs.

## gap-lobby-framing

Three behaviours of the lobby framing on input the client is not known to send are open, with the base's kept:
an empty frame (the base hands it on and its session drops it; Gamayun also accepts it; Gibraltar closes the
connection), a frame over 1 MiB (the base buffers up to 16 MiB; Gamayun and Gibraltar refuse it), and a
protocol announcement shorter than its count (the base and Gamayun refuse it; Gibraltar takes the CRCs that fit).
A frame-size cap is added with the lobby.

## gap-link-message-packing

Message headers start on byte boundaries. The client's reliable-sequence reader
clears the boolean bit cursor, and unreliable headers do the same. The final message can
leave a partial byte for the following channel.

Tests cover a combat notice ending in a boolean followed by a reliable leave or an
unreliable message. A stand-in receives the leave on the first send tick and closes
without the grace timeout. In the 2026-10-10 run, 20304, FIN and the return to the
menu all appear at 16:56:30, where the earlier run waited from 16:38:36 to 16:38:49;
the operator confirms a fast return. Group departure still needs a run with two
clients, and broader mixed-message traffic needs further observation.

## gap-codec-allocation

The lobby codec decodes a body into maps and lists, so a small body can make it allocate far more than its size: a
1 MiB body of one message made it allocate 424 MB here before it refused the body. The lobby now caps inbound frames
at 16 KiB and admits frames only after the handshake; at that cap the worst body found allocates 6.8 MB (184 bodies of
one array each were measured, not every shape). A decode budget per message is still to be added before hosting for
other PCs.

## gap-login-content

The login and menu content is built without recordings and checked against the client's message layouts, against
Gibraltar's builder and against the base's recording (which is not shipped). A run of the game has shown only the core
set reaching the main menu (the hello, the player card, an empty content-key list, the preload lists and the leaver
meter; PROOF.md, P2). The full set has been run once, at 90bf629 through `openwatch play`: the lobby logged "Login as
'Prover'" and "Sent 48/48 login messages (Level 100, Credits 50000, Boxes 140, Extra unlocks 0, online: Prover, Bot)",
the client then sent 21809, 35600, 21802, 21801 ("Leaving the game") and 60002 and kept its lobby connection until its
window was closed ("Client closed socket." 38 s after the login), and the game exited with code 0; whether the main menu
was drawn on the full set was not looked at, and the client's own log was not read for it. The runs of the login study
(the core without the content-key message, the full skin-theme list, the account features, the interface states, the
empty messages, presence, the play cards, the shop, career stats, competitive cards, the custom-game maps, events, the
dynamic configuration, and the gallery) settle what each other message needs. In a run the shop screen kept its spinner
for over 80 seconds when the server answered the shop's request with 26404 alone; with 26400 sent as well (the account's
currency, no product), a run at 51512e6 showed the shop screen open, its loot box drawn, with no spinner. Also open: what
the achievements still lack (gap-achievements); some seasonal items that the recording priced at three times their rarity's price (they keep the rarity's price,
a value the server owns); and two of the base's constants kept where Gibraltar sends other values (a field of 2000 and
two tutorial flags: the first, "prompted", a literal, and the second, "trained", the account's TutorialDone, which the Practice
Range's training gate reads too, gap-modes).

Events (after TripleFault's optional events add-on, PR 62, at e64262fa26): an account runs one event, the first name of its
profile, set by `openwatch admin event`, `event-all` (which also sets the template profile new accounts copy) and
`challenge`. Its 38900 record names in the resource key (an STUResourceKey of the install, 090) that the event's
own unlocks name in `m_resourceKey`; the client gathers the keys of every record it holds for its unlock
filter. No run of the game here has shown it. TripleFault's operator saw the Summer Games 2021 "New trophies"
list empty with the resource key at 0 and filled with 0x0F10000000000178, on an install his storage package had patched
(2026-10-10, their PROOF.md). That the filter compares the unlock's `m_resourceKey` is a HYPOTHESIS read from the data
(the key each preset sends is the one its unlocks carry); refuted by a login with `lunar` on whose "New trophies" list
stays empty. Three presets send no key: no unlock read names one for the farewell lobby or Anniversary Remix 1 and 2.
His package's editions (the older events) are the presets of an install add-on that applies his package (an optional events add-on,
not distributed with OpenWatch), offered only while the core's journal says it is applied on this PC's install, or, on a
server started with `--pack`, from the data pack (DESIGN.md, "Add-ons that change the install"; gap-install-addons); their hero challenges are not here. Their Arcade
cards are: the cards of an event follow from its own data, its celebration type, which every edition of an
event shares, so `lunar_2019` shows what `lunar` shows (`typeCards` in `internal/content/arcade.go`); 13 of the 33
presets of the optional events add-on have such a type, and the other 20 are scene-only events with none and show no card. Two things
are not here: the cards of a single edition (Competitive CTF of Lunar New Year 2022 belongs to `lunar` alone, and the
2021 archives editions (Uprising, Retribution, Storm Rising) show all three missions, where retail may have shown the
one of their year), and a retail capture of an edition's 39802 to check them against. HYPOTHESIS that an edition shows its type's
groups; refuted by a retail capture of an edition's Arcade that lists other cards.

The Arcade menu an operator composes (`arcade`, `arcade.set`, `arcade.reset`; `internal/content/arcadeslots.go`): written, not
checked live. The client takes a 39802 at any time (dispatch to QueueSystem_TakeCardLists, which replaces
its card lists with no fixed cap and tells its menu to rebuild), so no relogin is asked for; HYPOTHESIS that a screen that is
open redraws, refuted by an open Arcade that keeps the old tiles until it is left and entered again. Seven slots is retail's
number and what the server keeps to; HYPOTHESIS that the screen would lay out more, refuted by one with an eighth tile that
shows seven. A card that no group of the server holds goes on a tile of its own; HYPOTHESIS, refuted by a live Arcade that files
it under another tile. A group whose modes load through their own script (Junkenstein, Retribution, Storm Rising) can be
put in a slot and shows, but hosts no match; the act warns. No Arcade group belongs only to an install add-on's event today
(its presets use 1.74's event kinds), so the refusal of an add-on-only group, with what would enable it, is in the code and not
reachable with the data we have.

The Play vs AI cards (0x...70 to 0x...72) are not in 39802 and need not be: the stock client's Vs. AI click (menu graph 0xBE9, action class 0x3BCD4C40 (STUStatescriptActionUXLobbyJoinMatchmakingVersusAI) with its level 1 to 3, run function) reads the three card keys from a table in the client's own data and sends 44100 with the card in the key, and its 39802 handler takes only the Arcade list, the Quick Play card and the competitive list. The lobby takes the 44100 for those cards as for any other (no role check, the cards list no roles); `TestAPlayVsAIClickIsTakenWithoutTheLoginListingTheCard` pins that the login lists none of them. HYPOTHESIS that the key's other fields (flags, for a solo player, built) do not matter to this server: it reads the card only; refuted by a queue entry that depends on them. Not checked live.

The competitive season (`season`, `season.set`; `internal/content/ranked.go`, `internal/app/adminseason.go`): one season for
every account, 32 by default, chosen by the operator and kept. Written, not checked live in OpenWatch. The client takes a
36300 at any time (hands and to, which stores the current card, replaces the season
list and sorts it, then and to setters that empty and refill their lists, then signals its script globals), so
no relogin is asked for; HYPOTHESIS that a competitive screen that is open redraws, refuted by one that keeps the old title
until it is left and entered again. The records of seasons 33 to 36 are their cards' own assets' (the same reader gives all
73 records of the recording field for field, but the map pool: measured 2026-10-18 by reading the card of every record of
`data/lobby_seasons_174.json` from the 1.74 install and comparing);
their names and rewards are those the C++ server's hand table gave them, with which the competitive screen of a live run
of that server on 2026-10-03 showed "Season 35". Their map pool, which no asset holds, is
season 32's record's, as the C++ server built it; HYPOTHESIS that the client does not need a later pool, refuted by a
competitive screen or a queue of a later season that lists season 32's maps where the season played others. Ratings, matches
played and the closed season intros stay with each account across a change (the intro is per card, so a new season's shows
once).
a value the server owns); and a constant of the base kept where Gibraltar sends another value (a field of 2000). The
two tutorial flags of the progression record (24300 and, "prompted" and "trained" in Gibraltar's names) come
from the account: a new profile has both false, as a retail record of a new account (level 1) has them; a profile saved
before they were kept has both true, the base's constants. The first is set when the player goes into the tutorial
(create-game kind 3) or answers its prompt (the interface state 0 saved with 22207), both when the game server reports
the Tutorial's graph finished it (its result, `gamehost.Result.Tutorial`, at the end; no experience, cards, summary or match
record go with it, user decision 2026-11-03), and the record then goes again at once. What
the client does with either flag is not read from its code (HYPOTHESIS: the server's copy of the tutorial's state). The
first-login prompt is the client's graph 0C75 (while IsInMainMenu, 0x9BA) launching 0C73, whose root switch shows the Tutorial
prompt while interface state 0 is 0; neither graph reads 24300. That state in 20812 follows the two flags (1 once offered or
done, 0 before, over what the client saved) and goes again with each change (DEVIATION: the server's choice to make the profile
decide; retail kept state 0 as the client saved it).

## gap-lobby-requests

Every lobby request that one of the sources answers is answered here: the base, Gamayun and the base's Python ancestor
register the same 51 handlers, menkai 50 of them, and this server registers all 51 and also the two that only Gibraltar
handles (the report of an opened box and the gallery's every-item-seen), as Gibraltar handles them: 53 in all; the
client's reaction to the hero catalog sent again on every-item-seen is not shown by a run. Presence (27113, and the
friends list's records), which the other sources send cloned from a recording, is built here from the fields the
client behavior reads: the player's status, each friend online or not, away or busy, and the last-online time; a player
who appears offline shows friends a last-online time equal to the login; the presence of the friends a player sees
offline goes again after the login and every minute (the next paragraph). One answer still differs from a source:
create-game requests of a kind other than the Practice Range and the Tutorial, which Gibraltar sends to its game
and the others log as unknown, as this server does. The client also sends messages no source answers: 21802 (as it leaves a game), 21809 (its
locale), 35600 (an empty list after 35500), 39200 and 39201, and 60002. The last asks for console link status and gets an
empty link list in 59902. The server holds no console links. Of the other messages and
the client's other notes, this server takes 21802 (true: the player quits the game; false: it logs out), 21809, 21814
(a menu action, at most one each 300 ms), 21707 (its voice channel), 21704 (Squelch Chat on and off) and 27005 (a whisper put
on screen), and logs the first five (handlers' clientnotes.go); none wants an answer.

The presence of offline friends goes again. The last-online time is a Unix time in microseconds, not an elapsed time:
the client works out "offline (4 minutes)" from it and the PC's clock (GetSystemTime) when it rebuilds its friends
list (the text, the rebuild), and keeps the text in the row. Message handlers (the friends,
party and relationship ones among them) and the binding of some screens set the flags that start a rebuild, and no
timer was found setting them; the reader of 27113 reports a change for every field it takes, an
unchanged one too. The text therefore stands still until the next rebuild. The time unit comes from a settings record
that is an asset handle: when it is not loaded at a rebuild the text is built with an empty time, which
the sources describe as "offline " shown after a login (said by them; no run here has shown it). As the sources do,
the server sends the presence of the friends the player sees offline again 3 s and 10 s after the login (the waits of
3 s and 7 s follow one another, as for 55500) and then every 60 s while the player is connected, on a goroutine of the
session; a friend who is connected but appears offline is sent too, which the sources leave out. A presence taken
again raises no "came online" or "went offline" notice (announces only when the game account's online bool
differs from what it announced last). Tested with a clock the tests move; open: a run showing the empty time, and the
text moving at the sends.

## gap-queue-waits

The role cards' estimated waits are worked out per card (`matchmaker/waits.go`). A card whose searching players
already start a match reads no wait; a role whose pick would start a match now, or that a free seat of one of the
card's open matches takes (asked of the game server at the send, for a role queue's card), reads 30 s ("< 1 min").
A card none of
whose matches took anyone in the last 6 hours reads each role's searching players times 60 s (`content.RoleWaitSeconds`),
so an empty queue reads none. Once its matches took players, a role waits by its pressure: its searching players and the
card's searches that ended lately, matched or cancelled (half their weight every 10 minutes), per seat the role has in a match, against the scarcest
role's, at most 4 times; an All Roles player counts for the role the roster search would seat them in. Pressure 1 waits
the shortest recent mean wait of a role of the card (its last 20 matched players per role), else the card's mean; a role
waits that times its pressure, halfway to its own recent mean when it has one. The flex card (All Roles) reads the
shortest role's wait, since its player is seated in the role the match lacks. Every wait is capped at the client's
"> 20 min" band. Retail's own formula is not known: these numbers are this server's choice. A party gets the card's last
waits when its role check starts and the new ones while it is on the role screen: worked out only when a search starts or
ends, a match pops or a check starts on waits older than 30 s, at most every 2 s, and sent only when they changed.
Nothing polls. Open: the card's players to start appear only in the log, since nothing the client reads in 56200 holds a
player count.
Cost (`go test -bench Wait./internal/lobby/matchmaker`, 2026-11-21): the copy under the locks 1 us with 10 searching
players and 11 us with 1000; the estimate outside them 1 us with 10 and 93 us with 1000 of mixed roles. A full queue
whose roster cannot fill (1000 players, all damage) is ruled out by a role count before any roster trial: 21 us per send.
How close the waits come is measured: each pop logs every player's shown wait against their real one
(`[MM] Card... wait: shown... s, waited... s`), and the admin act `queue.accuracy` gives per card, pick and pass the
medians of both, of the gap, and the share whose wait fell under the minute the card drew (`matchmaker/accuracy.go`).
A simulated crowd (`TestSimulatedCrowdWaitsTrackRealWaits`: 8 hours, a player every 12 s, half of them damage, giving
up after 12 minutes) measures the model as it is: tank and flex within about a minute (shown 78 and 69 s, real 59 and
53 s), support shown 140 s for a real 204 s, damage shown 466 s for a real 677 s, so the damage card promises too short
a wait and only 1% of damage players got in within its minute. Open: the waits of players who give up are not counted
(only matched players' are), the mean of 20 is pulled by one long wait (a median would not be), and a role's longest
current search does not raise its wait; the test's numbers are the yardstick for changing any of them.

## gap-priority-passes

A party holding a priority pass (spent when its search starts, given back when it ends without a match or the player
takes it back, and only for a player who picked that one role, as the client offers it) is
seated before the parties without one, by age among each, in a new match's roster and in an open match's free seats
(`matchmaker/passes.go`). The damage card offers the pass with its own wait: the scarcest role's, longer only when more
passes of the role search than it has seats (`gap-queue-waits`). A player a role queue's match took as All Roles earns
passes in that queue's pool from the match's result: 6 for a win, 1 for a loss or a draw (this
server's choice: no Blizzard note we found gives retail's numbers), at most 40. Open: a match left before its result pays nothing (not checked
against retail).

## gap-battle-net-relogon

Closed. After the login the client signed in to login service again each time the server closed a stream it held: 3, 3, 2
and 7 logons in four runs on this server, each closed stream followed by 21802 and 21801 ("leaving the game") on the
lobby, and once "SORRY, WE WERE UNABLE TO LOG YOU IN. DISCONNECTED" before the main menu. The server now keeps the
stream open (D32): a run at 51512e6 logged on once in five minutes, answered 14 keep-alives, and showed no leave message
and no error screen.

## gap-hero-runtime

On the client's own predictions in the 332 recorded keys the hero runtime reproduces 86.0% of the state changes
(95,106 of 110,538, the key run of 2026-10-19 at a5373c9d; 85.9% seeded at the key's snapshot, 88.3% forced). Gibraltar's runtime, run here over 320 of the
keys with its own comparator, makes 90.3% of the client's own predictions; on the 107,888 that both
comparators judge it makes 92.6% and this runtime 81.1%, Gibraltar alone making 13,000 of them and this runtime alone
520 (counted before the shockwave and vibration classes and the pool evaluators; to be counted again). By rate the
weakest heroes here are Zenyatta 24.5%, Hanzo 36.5%, Pharah 48.7%, Widowmaker 49.3%, Torbjörn 50.2%, Wrecking Ball 62.7%
and Cassidy 69.4%; Sigma's 62 keys still hold the most changes missed. A test pins these results
per hero and graph. Still open:
- No hero has code or a spec of its own (internal/game/heroes keeps a body's pools and a role's queue number): the hero
  framework (registry, specs, switches, dispatcher, hooks, modules) is gone. The hero a hand-off that names none starts as is
  the roster's mark (`fallback` in data/game_heroes_174.json, `catalog.GameHeroes.Fallback`): a hand value kept from the
  specs (UNKNOWN: the game's own default, what the hero select shows before a pick, is not read; task: find it in the
  install's lobby or mode data). The gravity scale of the movement records the match sends of a body it does not run a
  mover for (a training bot, a create's rest pose, a pet's create) is the body's mover record's gravity_scale
  (`match.Deps.gravityOf`; MEASURED 1.75 in every body with a mover), or `mover.Movers.Default`'s for a definition with none.
- The driver holds no graph-keyed answer (after LeSqueed's vm-casc-parser commit c6a7e5c6; the hero specs' natives are gone):
  the body's pose (`STUConfigVarGetEntityYaw`, `STUConfigVarGetEntityPosition`, `STUConfigVarGetEntityBasePosition`, `STUConfigVarGetEntityForwardVector`) is answered in every graph where one graph
  (0x26A) had it, the spawn point `natives.spawn_lift` (0.75 m, HYPOTHESIS) over the feet; the depleted flag #33688 is never
  sent for any body (`expr.Names.DepletedVar`); and the pet-making graph's state 0x26A:95 is no longer withheld by default
  (the possession is the match's default path, which the client takes instead; `OW174_WITHHOLD_STATES` still withholds a state
  by hand). The keys did not move (own 95,106/110,538, seeded 94,937/110,507, forced 96,674/109,489). HYPOTHESIS that the pose
  evaluators hold no condition on the graph that asks (each reads the entity unverified component lookup,
  -> for the spawn point); refuted by a graph whose recorded prediction reads a null pose, or a pilot's screen that
  blacks while 0x26A:95 is sent.
  The spawn point's evaluator is read unverified (CODE): 's tail writes the entity's
  component-1 translation (composed through the parent by its rotation and scale) with no offset
  of its own, and does not call Mover_BodyPosition (the movement place plus 's m_standingPogoStickHeight times the up row).
  So the 0.75 m is how far a body's scene transform sits over its feet, still HYPOTHESIS: two graphs of two bodies make an
  entity at the point less 0.75 (0x26A n7 and n72, 0x19EB n4; MEASURED in the d31 cache, 40 nodes read the class). Refuted
  by the writer of a body's component-1 translation from its movement state (task: find it and read its offset over
  MovementState_GetPosition). `query` still answers STUConfigVarGetEntityBasePosition with the entity's position, with no lift.
- The health component's evaluators are answered in every graph, read from the client's evaluators, which hold no
  condition on the graph that asks: each reads the entity the config var names and one slot of its component 51
  (`STUConfigVarGetEntityCombinedHealth` slot, `STUConfigVarGetEntityCombinedRestorableHealth` at, `STUConfigVarGetEntityCombinedMaxRestorableHealth` at
  and the per-list `STUConfigVarGetEntityHealth` at, `STUConfigVarGetEntityMaxHealth` at ->
  `STUConfigVarGetEntityCurrentRestorableHealth` at, `STUConfigVarGetEntityMaxRestorableHealth`). A made entity gets
  all seven from its pools (the first lifted Sigma's own-mode share from 72.6% to 87.7%, his barrier's meter in graph
  0x1B55). The body gets the three sums from its own health component, made by the HealthPool states of its graphs (the
  combat's `Vitals.Pools` once it has told them), the temporary parts left out of the flagged ones. The per-list slots
  read, as the client's and its siblings do (read in static analysis real flow, local analysis helper), the list the pool
  operand names (0 health, 1 armour, 2 shields; above 2 gives 0) from the entity's own
  pools: the current and the maximum of its parts, and the same over the flagged parts. The pool
  operand is evaluated first (configvar_evaluate, ss_value_to_int), so a variable there names the list it holds
  (`expr.withPoolKind`; the Trooper's 0x102F n27). OPEN: the family operand `m_healthPoolFamily` (ss_value_to_id, handed to
  the component's slot with the list) is evaluated by the client and not by ours: the worlds' pools keep no family per
  part, and the slot's implementation (the runtime class of component 51) was not located (its PC slot is reached only through
  the encrypted component table; the console twin calls slot of an unnamed class). One node of the data sets it, a
  variable. A null
  entity id gives 0, an entity without component 51 gives 0 and an entity the world does not hold stays unknown (the
  client's lookup fails). So the body, its partner and the made entities answer in every graph, and no graph-keyed
  answer is left (the `healthPool` mark of graph 0x157 is gone; Genji's blade ends with his ultimate without it). What kept state 2 of graph 0x8B6 off in the client's first
  sight is not the answer but the state: it is `STUStatescriptStateAIFaceAim` (AiFireState), whose begin (through)
  aborts it at once unless the host has component 0x56 and its controller 0x46, which only training bots carry; the
  runtime models that (`nodes/aifire.go`: a world that does not say the host carries both aborts the state, so a hero's
  body begins and aborts it). What stays open at first sight: the client begins the true branches of graphs 0x176 and
  0x2F3 (the states under their health switches) in key 0020 only at tick 3033, while the runtime, with the body's pools
  from its first frame, has them on at once (Zenyatta: 10 more states after 40 frames, "runtime alone" at first sight
  9135 -> 9147 in the own run, 11 of the 12 in that key); and Echo's graph 0x19EB gains state 101 (`STUStatescriptStateClientOnlyController`, the
  same class as the one begun at 3033) in key 0206, which the client never begins in that key (the other one of the 12).
  HYPOTHESIS: the client's component 51 holds no part until the match starts, so the switches read 0 before; refuted by
  a key in which a host-health switch is begun after the match start at a tick the pools were filled earlier. Nothing
  moved down by hero or graph in the keys, tokens included.
  Still null: an entity the runtime does not hold, and for the three sums an entity variable never set (graphs 0x56,
  0x1571, 0xF76, 0x176, 0x2F3 in the keys; the client reads an unset one as no entity and answers 0, here it is also what
  an unmodelled graph leaves). In
  the seeded and forced runs the key's own entity handles (Sigma's barrier 0x80000200) name entities the runtime does not
  hold, so the meter is read only in the own run. On the keys 23 of the client's own changes moved up and none down by graph
  or hero (own run: Symmetra's 0x157C 118 to 126 of 158, Orisa's 0xCF5 476 to 491 of 491); token by token 41 are newly
  made and 18 are not (0x157C: states the client ends at 2413 and again at 2596, a packet's tick; the runtime now makes the
  first end and no longer the second; HYPOTHESIS that the second is the recording server's correction, refuted by a key
  where the client ends them at 2596 alone).
520 (before the shockwave and vibration classes). By rate the weakest heroes here are Zenyatta 24.5%, Hanzo 36.5%,
Pharah 48.7%, Widowmaker 49.3%, Torbjörn 50.2%, Wrecking Ball 62.7%, Cassidy 64.7%, Doomfist 72.3% and Sigma 72.6%;
Sigma's 62 keys hold the most changes missed. A test pins these results per hero and graph. Still open:
- The keys' runtime has no map: a ray cast there meets nothing. Wrecking Ball's Piledriver (160A st38, 3.5 m down
  from the feet into #2413) so reads no ground, and its switch st39 (!#2413) takes the airborne branch (st42, then
  st0) where the client found ground and began st40 (key-01ca-1, tick 3582; the client's +40, the runtime's +0 and
  +42). Before StateRayCast was modelled, #2413 stayed null and the switch took the client's branch by chance; the
  seeded and forced pins of 01CA are 240 for it, not 241. A live server casts against the map's collision.
- A vibration lasts its record's duration over its speed, and one whose speed is 0.004 or less (167 of the 208
  vibration nodes have 0) ends at once, as the client's own code does (its vibration state's begin), and
  as the client's own predictions show where no packet is near (none of 18 such vibrations lasts its length). The
  recording server read a speed of 0 as 1, so the keys' packets favour that reading; that the data's 0 is the speed
  the client holds is not shown by a run.
- Sigma's barrier cooldown runs 47 ticks short. Tracer's rewind class `STUStatescriptStateHistoryRewinder` ends on its timer (`#D7`, the
  duration the client reads) and the mover walks the way back (`kitmoves.go`, `mover/rewind.go`); the way back's
  slack is fitted (below).
- A held anim whose only end is a condition on whether an entity a volley made exists finishes at its duration, as the
  server makes no such entity (one anim in the data, Sigma's `1BBB` state 9); Lúcio's `073A` state 4 stays on to the
  key's end, its release reading an entity filter (`STUConfigVarGetEntityPassesFilter`) that the runtime answers false when the words do not settle it; a voice state
  (`STUStatescriptStateVoiceStimulus`) with no delay and no wait ends a tick after it begins, as the client ends it (the others after their
  delay and wait, gap-voice-length). In one key
  key's end, its release reading an entity filter (`STUConfigVarGetEntityPassesFilter`) that the runtime answers false; a voice state
  (`STUStatescriptStateVoiceStimulus`) of a body is never ended by the runtime, where the client ends it a tick after it begins (the mode
  graph's end with their lines, as the class's code reads: nodes.TimedSpeaker; a body's world does not take that yet). In one key
  (Doomfist, `012f-1`) 38 states stay on to the end because the recording server took a transition with no button
  pressed, which the client followed: that one is the recording's, not the client's own.
- A standing chase's arrival timer is now listed in the owner's frames, as Gibraltar lists it; whether the client wants
  it there needs a run of the game. Other departures from Gibraltar's runtime: angular chases run as linear ones;
  lengths use exact square roots where Gibraltar uses the client's approximation (last-bit differences); a chase starts
  again from where another node's write puts its variable; a stepped chase that begins at its destination always loses
  its timer; a class's own re-check runs before its transitions are tried, where Gibraltar tries the transitions first.
  The logical button's early press follows the client in the one key that tells the two rules apart.
- A timed state with no length and no flag to finish it: when the server should finish it is not in the keys. The
  rule taken (at its timer, at least a frame later) matches the later recordings; it ends the quick melee's timer a
  frame after it begins, where the client keeps it until its parent ends.
- The scripts' on-fire question is answered from the player's tracker, which the match gives each player's scripts;
  once the player burns, the owner's frames carry the HUD's pulse, and the pulse stays on after the fire ends.
  Whether the client wants the switch sent, and whether the runtime misses its end, needs a run of the game.
- Where Gibraltar's runtime still leads is to be counted again by class after these changes.
- A dead pawn made again as the same hero keeps the cooldown left of each Ability whose m_cooldownZeroedOnRez (a
  resurrection) or m_cooldownZeroedOnNonRezRespawn (any other respawn) is false (`match/keptcooldowns.go`). DATA: all 1233
  Ability nodes hold m_cooldownZeroedOnRez 0; m_cooldownZeroedOnNonRezRespawn is 0 in 45. No client code reads either field.
  HYPOTHESIS that the cooldown falls while the hero is dead; what would refute it: a retail resurrection that gives back the
  cooldown left at the death. A living pawn's respawn (a round's end) begins every cooldown at 0, as before (UNKNOWN).
- ModifyHealth's m_healthPoolOwnerDetail (162 nodes, fed by TrackTargets' m_out_TargetDetail, as in
  graph 0x48 n9 and n10 on #23530) is not read, and the server writes no target detail. No client code reads or writes either
  field (static analysis field-uses; no in the 13 own functions of TrackTargets or its scan). Task: find the meaning
  in a recorded frame or another build.

## gap-hero-controls

The hero graphs read the player's hero settings (the options of the Controls pages, such as the Guardian Angel and beam
options) as entity variables named by each setting's identifier, and the client never fills them. A body starts with the
settings of its hero, and those every hero has, at their defaults (`driver.BodyScript.writeControls`, from the
install's hero settings record), and its owner frames carry them.
- A player's own choices do not reach the match. The lobby saves what the client sends in 22200 to 22204 into the
  profile (`lobby/handlers/settings.go`, the key/value list of 22204 keyed by 32 bits) and hands none of it to a body;
  whether a hero setting a player changes is sent there is verified against client behavior, not from a capture: every
  function that writes the account's saved settings (the setter, and, the list writer that sends
  the changed entries) has a fixed key, and none of the writers of 22204 uses a hero setting's key; the keys are derived
  from an identifier by. The one writer whose keys are not fixed in code is the options system's Apply
  (which writes the list through), and no code found registers the hero settings in its list.
  HYPOTHESIS: the Controls page's hero options go through that Apply and reach 22204 as a key/value entry; refuted by
  the list of 22204 after changing a hero option holding no new key (a live session in which a hero option is changed and the saved list read back). A player
  who changed a default plays with the default.
- The earlier C++ server's live sessions showed only the hero-specific settings written and sent (Guardian Angel flew,
  the beam healed); here the 34 settings every hero has are written too, one of which a graph reads. Whether the game
  sends them the same way is not shown by a run.
- The answer keys were taken with a server that sent the client no hero controls: in all 332 keys every control the
  client holds is present with no value, except one setting of graph 0x95's hero (0x2EE6, true, its default). With the
  controls set, key-0004-1 gains four runtime-only tokens (graph 0x6E states 56 and 57, ticks 2589 to 2595, after node
  123 reads 0x1E48, 0x98B7 and 0x256E), the keys' condition and not the runtime's error; the keys that hold 0x2EE6 gain
  107 matches in graph 0x95 state 45, where the client's own value equals the default. The client reads entity
  variables by id with no sync list and makes one it was never sent with no value.
- Written, not checked live in this port.

## gap-message-entry-filter

A game message entry may carry a filter (`m_filter`): the client's delivery of a message to an instance
tests it before it binds the message's parameters, and an entry the filter refuses does not fire. The runtime now tests it
(`Instance.entryAdmits`, `driver.PassesEntryFilter`): the masks, then the condition, then the tag lists, in the order of
the client's filter test (which calls for the condition). The entity tested is the message's
sender (`*(message + 0x98)`), the asker is the entity of the receiving component. The condition reads the sender as
parameter 9 before the message's parameters (in hybrid.md of the earlier C++ server section 8.1) and as
parameter 8, the candidate; the other ids it reads are the message's parameters, so one the message does not carry
reads as nothing (equal to 0).
- In the install, 85 EntryGameMessage nodes in 46 graphs (31 hero graphs, 11 entity graphs) and 14 message states
  (12 server, 2 client-only) carry one. All have six masks of 0 except two states (anyKind, which takes any entity);
  96 of the 99 have a condition (54 compare parameter 0x932 with a number, 7 test parameter 0x5D, the rest read the sender
  and variables); one is a tag list (all of tag 0x0D60000000000034, graph 0x16C5 node 10) and asks nothing else. Before
  this every one of them fired for every message.
- A message with no sender skips the filter, so an engine message keeps reaching its entries.
- Where the filter cannot be settled the entry fires, as before: a mask that needs a filter word of an entity the world
  does not give, a tag list of an entity the world does not know, or any other filter field with a value (none in the
  data). Only a hero body's world knows words and tags (the match's `FilterFacts`); a made entity's and the mode
  entity's worlds test the condition alone, and the pickup pads' world and a test world without
  `runtime.EntryFilterer` test nothing. The ids 0xA and 0xB of the delivery's context (the message's and an inner
  virtual) are not modelled; no filter in the data reads them that was found.
- A message state (StateGameMessageEntry) tests its filter on each source of a held message, not once on the delivery: its
  refresh asks the listener store for the best source with the state's filter and for the sources it joins, and both run the filter test for each
  source, with that source's sending entity as the candidate and its sending state pushed as the context the condition reads. A refused source is neither the best, nor joined, nor counted (counts after the test), and another
  source can be. The runtime does so (`Instance.Admitted`: each source tested with its own sender and parameters; the
  state's delivery, its binding and its source changes use only the admitted ones), after PR #67 (LeSqueed), which found it.
  Before this the state tested the best source alone, then joined and counted every source. HYPOTHESIS: parameter 9 reads
  the source's sender in this path as in the delivery's (the store pushes the sending state, which was not followed into the
  condition's parameter lookup); a listening state with a filter on parameter 9 that takes a source of another sender in a
  live session refutes it. An EntryGameMessage node that a held message reaches (`HoldShared`) is still tested on the best
  source only: the client's path for that case was not read.
- The 332 keys do not judge this: no key delivers a message to a filtered entry (counted with the runtime
  instrumented), and their reports are identical before and after, for the entries and for the per-source test of the
  states. Nor does the end-to-end check yet: in its 19 runs the per-source test refused a source three times, each the
  only source (the event waypoint's phase listener 0x121E pos 9, the payload's message), where testing the best source
  alone refuses it too. The PvP controller's team lists (0xC90 pos 10, 18, 45) get no source here: their senders (0xC90
  pos 132, 44) hold for the world, which a controller's world does not (gap-message-targets). Written, not checked live
  in this port.

## gap-ported-entry-rules

A rule of a message's delivery came with the map objects' port (merge b1b2ebb) and is not accepted: it is written, not checked
live, and nothing yet measures it. The 332 keys leave it unjudged: the keys barely reach the graphs that rely on it (the mode's
and the map objects' graphs), so unchanged keys are no measurement of it. (The port's other rule, that a parameter the sender did
not give leaves the entry's variable as it is, is the client's binding: gap-message-parameters.)
- A message state writes the message's sender to the variable its field m_out_Sender names on every message it takes
  (`nodes.gameMessageEntry.Message`), with no test of the node's class, where the entries write it only for the message and
  play entries (`Instance.deliver`). HYPOTHESIS: refuted by the client's handler of a message state not writing that
  variable, or by a live session where the variable keeps its value across a message the state takes.

## gap-message-parameters

A game message entry (`EntryGameMessage` and the `StateGameMessageEntry` state) binds the parameters its message carries into the
variables its `m_params` name, and only those. The client's delivery calls the instance's binding after the
filter; the binding loops over the message's own parameters (`*(message + 0x30)` of them) and, for each, asks whether
an entry parameter has the same key (`*(entry param + 0x10)`) and a variable; only then does it resolve the variable
(which builds the variable's scope and number pair) and queue its write. An entry parameter the message does not
carry is never visited, so its variable keeps what it held; one the message carries as null is written null. Before this the
runtime looped over the entry's parameters and wrote null for each the message lacked (`nodes/structure.go`,
`runtime/instance.go`). It matters where a sender leaves a parameter out on purpose: the mode graphs of Control (0xEC2 pos 254)
and the Practice Range (0x13C0 pos 14) send 0x724 without 0x473, and the entry of a spawn room keeps the 0x473 it held (the
placed 0x6F1 override, or the schema default) in its #1777. The ruleset or schema value is the variable's value only while no
message has written it: that the value a room holds before its first message is the placed override is not checked here.
- This settles `phases-and-rooms.md`
  hypothesis 1 and the map objects' port's same rule (a parameter not given leaves the variable): it is the client's binding,
  not a hypothesis.
- The 332 keys, their three modes' tables and every token, are identical before and after the change. Written, not checked live.

## gap-message-targets

A StateSendGameMessage whose target names entities (a list the graph builds, or one entity; the target class that names none, the
world, is the world signal of `gap-match-rules`) holds its message on every entity of the target for as long as it is on, and
follows the target. The client's state registers for an update every frame (its calls, which sets
byte and queues the state) and the update (Refresh) walks the entities its target class lists
(iterator and over the target's descriptor) and publishes the message as one source for each
entity that is neither the null id nor the invalid one. That a source for an entity the target stopped listing goes
down (the function ends with, which was not read) and that the end of the state takes all of them is HYPOTHESIS, refuted
by a retail message state that stays on after the sender's target or the sender itself is gone. Before this the state sent once, to the first element of the list (`expr.ToEntity` of an array), and never took the
message back.
- How it is modelled: `sendMessageState` (`nodes/structure.go`) evaluates its targets and parameters at its begin and at every
  tick, holds the message on each new entity, gives the ones it keeps the new parameters (`RefreshHeld`), releases the ones that
  left, and releases all at its end and when its component is released. Each sending state is one source of the message on each
  entity (`runtime.Delivery.From`, its priority and its order key; the client's listener store keeps one source per sending state,
  and the entry takes the best: the greater `m_priority` level; at an equal level a source whose priority
  flag is set beats one whose flag is clear; at equal flags the oldest state, the newest when the flag is set), of those its
  filter admits (gap-message-entry-filter). The order key is one counter taken at a state's first hold and kept while it is on, in place of the
  client's (tick of the first refresh, place in that tick), since a match's components keep no common tick: HYPOTHESIS that it
  orders the sources as the client does, refuted by a recorded entry whose sender is not the one the client's key orders first. On
  its own entity a hold is `Component.HoldShared`: the message states that wait for it take the best source (`HoldMessage`), a
  state that begins later takes it at its begin, and every change of the set reaches them (`runtime.SourceBinder`): the entry
  (`gameMessageEntry`) writes the best sender, binds its parameters (by its `m_paramBehavior`: 0 the best source's, 1 every source's
  joined with lists flattened, 2 joined whole) and the count, and goes back to its idle subgraph without ending when the
  last source goes, its joined lists then empty. The client drives the variable with the joined array and releases it at
  the entry's end; the entry writes it at each change instead, which reads the same while it is on. The message stays held while
  one source is left. The
  world holds it on the other entities: the mode's directory and the map objects hold signals (`nodes.Signals`, the match's
  `modeSignal` and `objectSignal` beyond them); the body worlds (`driver.BodyWorld.Hold`) and the made entities
  (`entities.HoldHost`) hold through `runtime.Holder` (`nodes.holderSignals`), given the match's `hold` (`match/signal.go`: the
  mode entity's run while the clients get it from the graph, a hosted map object, a player's controller and body). An entity such a world runs no
  script for, and a body's partner or route (`driver.BodyWorld.Routes`, `Partner`: the owner's messages wait in the match's
  outbox), get the message once at the time they enter the list, as the state sent before.
- An `EntryGameMessage` (the entry that is no state) takes the message once, when the hold begins, as a message sent to the entity
  does; the client's rule for entries and sources was not read, so that an entry fires again when its entity re-enters a list is
  HYPOTHESIS, refuted by a retail entry that fires once whatever the list does.
- Not modelled: a kept entity's new parameters through a `runtime.Holder` world (the bodies' and the made entities' keep the
  parameters the hold began with; the signal worlds refresh them, as the C++ engine's `state_message_refresh` did, `doors.md` 10.5); the channel flags of the
  source (+8, +9, +10 of the target object); a hold on a player's own entity stays on the script it had when the hold began (a new
  body is a new script, and the list names the new body by its own id).
- A world signal of a `runtime.Holder` world (a state of a body, a controller or a made entity whose target names the world,
  `STUStatescriptGameMessageTargetBroadcast`) is held as the mode's own are, where the client's state adds one source under the world's key that every
  listener's lookup reads after its own: `holderSignals` hands it to the holder for the null
  entity and the match holds it through the mode's run (`Match.hold`), on the run's components, the map objects and the players'
  bodies and controllers, the sender's among them; so the PvP controller's locked hero and its category (0x8BE, 0x70B from 0xC90
  pos 132 and 44) reach the other controllers' team lists (pos 10, 18, 45). With no mode run from its graph (the Practice Range,
  a mode with none) it is held nowhere, as before. Not reached: the training bots' and the made entities' scripts, which the run
  does not list (`modePlay.scripts`). Written and tested offline, not checked live.
- A list [A, B] holds both, [B] lets A go, the end of the sender lets B go; of two sources the entry takes the better by the
  rule above. Written, not checked live.

## gap-statescript-payloads

The encoder now writes the sixteen state classes it had no writer for, by their layout in the codec table; its payloads
read back to the last bit by the table, and it writes the 140 payloads of Gamayun's vectors for them (made by that
implementation) byte for byte. It sends seven of them, with what the runtime gives: a view lock carries only its linked
state, none, so the client puts it last in its order of view locks; a grapple carries its begin; a rewind carries the
time it finishes, and 0 for its 16-bit time, which only a begin before the stream started reads (what it stands for is
not read); a placement (`STUStatescriptStateValidatePlacement`) carries its lock byte 0, as the client's begin sets it, since the input that sets it
to 1 is not modelled for that class; the placement aim (`STUStatescriptStateFindGround`) carries 1 from a confirm the server found a point
for and 0 otherwise (gap-placement-aim); a shockwave carries no hit list in its payload (its hits, the bodies its sector holds, go into its output variable m_out_Targets since
the parity pass, `nodes/shockwave.go`, HYPOTHESIS for the sector; whether the payload's list should carry them is not read); a blink carries its movement
frame to observers (client and); the spray carries its hit (aim, position, normal:
`nodes/spray.go`), sent since b2c3b09cf took it off the withheld list (with no hit the client takes the spray off the wall).
Eight are written but not sent, because in place of a value the runtime does not give the server would send one that changes
what the client does with its own (verified against client behavior): the delayed switch (its side is not modelled), the teleport (with no due time the client finishes it at half its length after the frame), and six classes no
body's graph sends. Three classes (026ED8D3, 9E3A8497, C72FF969) have no layout read to the end in the table, and no
body's graph has a state of them. A target-tracking node sends the list its search finds, each target aged 0, as Gamayun
does; an H = 0 frame carries a list only from a state that searched (gap-statuses). A state goes on being sent until the
client acknowledges the frame that turned it on, so a placement's lock byte 0 sent again in that time could undo a lock
the client set in it. The placement aim sends 0 after a confirm the server refused, which puts the client's own aim back on
(HYPOTHESIS; refuted by a client that keeps its marker frozen after a refused confirm). The three classes kept unsent are D34's. None of this has been seen in a run of the game.

## gap-expression-roots

The expression opcodes follow the client's handlers one float32 step at a time, except where the client's own result
depends on the processor. A length, a distance and a square root take `rsqrtss` and one Newton step (`Float_sqrt_rsqrt_newton`
`Vector3_Length`, `Vector3_Distance`); the bits of `rsqrtss` differ between Intel and AMD, so
the server takes the exact root of the same float32 sum and can differ from a given client by one float32 step (HYPOTHESIS
that no program's outcome turns on it; the 332 answer keys do not show it). A normalized vector is the vector over that
length, where the client multiplies by a reciprocal root (`rsqrtps`): the same one step. The negation of a vector
and the equality test of two floats were not read against their handlers.

## gap-mover-throttle

CODE: the movement state keeps the throttles the move reads, as the movement mods shaped them and the steering entries turned
them, not the command's bytes. The tick builds the move context from the command's s8 / 127;
the context builder puts them at (right) and (forward) and calls the shaping
which writes them back in place after the mods of indexes 17 to 19 and after the steering
entries; the move takes the same context's and, times 127.0,
held to -127..127 and truncated, into state and, and copies them to the last input's
 with the tick at when either is not 0. The server does the same (`mover.stateByte` in `readCommand`), as
Gamayun did. Not read: whether a modifier's hook (with the context) changes the context's throttles before
the move; none of the server's modifiers does. Kind: an observation of client behavior with no run. The in-game check: a charge
(a turn state that steers) or a wall climb (strafe set to 0, backward x0.4) played with no correction of the owner on those
ticks; a correction there refutes it.

## gap-mover-switch

After a hero switch the rebuilt physics body counts that tick's spring motion twice (Gamayun's mover does the same):
the feet are off by up to about 6 cm for one tick, until the next probe corrects them. Not compared with the client.
Gamayun also orders movement mods whose priorities differ by less than 0.004 as equal, where this server orders them
exactly; every priority in the 1.74 data is a whole number, so it changes nothing there.

## gap-mover-definition-values

A definition's mover values (`mover.Movers`) are the fields of its `STUCharacterMoverComponent` and the two eye heights of its
`STUFirstPersonComponent`, read from the install as they are stored. Two things are not as the client has them. The C++
server's loader (`loaded_component`, from the client's own load) raised a standing height under 2.1 times the radius plus the step
height to that sum, and a crouched one alike: the RIP-Tire's 0.8 became 0.93, Wrecking Ball's 2.0 2.47 (`movement-abilities.md`,
C++ docs, from `mover_params_174.json`). `Movers.Data` answers the stored 0.8, and no hero's value is under the sum, so the heroes'
bodies are unaffected; the raise is not modelled and no live session has shown a body under it. A definition with a mover and
no `STUFirstPersonComponent` (the five training and friendly bots) has no "eye" entry in the graph data (decoder version 30)
and the client's default eye, 1.55 standing and crouched, with no spring (`MoverData.NoFirstPerson`, `mover.eye_default`: the
eye height gives such an entity its caller's default, CODE; decoder 29 gave it the schema's 1.55 and 1.15); a bot's target
and its query facts take these mover values (its capsule's height and that eye), its shots' hits its model's hit volumes under its
pose and its shots their guns' hard points (`combat.VolumeArena`, `match.botPose`, package models, after LeSqueed's vm-casc-parser
commit 3f81ba07; HYPOTHESIS: the pose is the first frame of the armed or the unarmed clip the ids table names, bots.pose_armed and
bots.pose_unarmed, the bots' set 0x5A8 naming them only in an item the animset reader does not model). A
definition with no mover component at all is an error to its callers: its body is left out of the targets, the obstacles and
the facts, gets no mover and rests at spring 0, and a warning names it once (`Movers.Find`).

## gap-game-server-peer

The game server no longer keeps or logs anything per unauthenticated datagram, but these remain, and matter when hosting
for other PCs: a client holding its connection's keys can make the server log a line, by length only, for each payload
it cannot decode and each unknown message, and can grow the server's messages in flight by one a tick by never
acknowledging them (the pongs its pings can make wait stop at 960, the window a game's reliable messages may wait in: a
ping past it gets no pong and is counted); connection ids are given in sequence, so a forged datagram can name a live
link, though it costs only a tag check; a receive error that persists keeps the read loop turning (without a line each
time); and under a flood of hundreds of thousands of datagrams a second the system drops datagrams before the server
reads them, genuine ones included.

## gap-panic-containment

A panic in a goroutine that does not recover ends the whole server. The lobby's, login service's, the admin surface's, the
password sign-in's, the task groups', the commands', the game server's, the matchmaker's, the collision loader's and the
voice server's goroutines and timers contain theirs: each ends only its unit of work (in the game server, one match's step
of a tick, one game's frame and one reliable message's handler; in the voice server, one call, one connection or what a
room had waiting to be sent), and the panic is logged with a stack that holds no argument values
and no folders. The log's console writer, in a package below the task wrapper's, has no recover of its own; it only
writes lines to the console. What stays is a fatal error of the Go runtime (a map written by two goroutines, memory run
out): it is not a panic and cannot be contained.

## gap-peer-bounds

Bounds on what a connected peer can make the server hold, chosen rather than measured from the client. The game server
holds the reliable messages that come ahead of a missing one up to 960 sequence numbers and 78,720 bytes (what the
link's acknowledgement window carries) and drops the rest, counted in its drop summary, though the link has already
acknowledged them; it lets 2,048 entity records wait for a game's frames (normal play leaves a few dozen, twelve players
of a Control match under random input at most 148) and drops a game past that; a client that keeps to the window never
sends one past it, and the client's own limit on messages in flight is not measured. A profile keeps at most 4,096
setting ids (no list of the client's ids is known); profiles that grew past that before are not trimmed; and each
accepted 22204 rewrites the whole profile file (up to about 280 KB), with no limit on how often. A client's commands are
taken while their frame is at most 32 past its clock (the packet frame, or its first frame when that is later, then its
rate) and while the frames they step (at most 65 a command: a longer gap's older frames are skipped) keep within a credit
of that rate and an eighth more, at most 288 at once, of which commands more than 65 frames old leave 130 to the newer; the
client leads by at most 16 (its code), the rest is chosen. A first command may name any frame and starts the clock
there, so the statescript catches up at most 256 frames, once. A player's hero select messages are bounded as the
wheel's choices are, twenty in any second: no client rate is known.

## gap-combat-ties

Two differences from Gamayun's combat code are open, with no client data on either: a direction exactly on a
half-unit tie rounds one unit apart (this server uses the standard library's atan2, Gamayun a correctly rounded
one; 8,425 of 100,000 constructed ties differ, 0 of 200,008 random directions), and a heal by an amount that is not
a number returns that value here and 0 in Gamayun, with the pools alike in both.

## gap-voice-length

A VoiceLine (`STUStatescriptStateVoiceStimulus`, `nodes/speech.go`) ends after its delay `m_preWait` plus its wait `m_wait`, at least a
frame on. MEASURED for the 312 of the 589 server VoiceLines with neither: the client ends such a line a tick after it begins
(key-012f-1 P 2336 +49, 2337 -49). For the others the client's end is, after menkai's reading of it (effects 13.3), the
line's length plus the wait when its voice system gives a line back, and the delay plus the wait when not: the server draws
the lines it sends but not their length, so a chain of lines on the mode entity (the announcer 0x3F2) or on a map
object that speaks goes on before the client's line is over. Owed: read the client's end of the timed cue
(SsStateTimedCue) and the length of a voice line's sound from the install, and take the length for a line the server
draws.

## gap-step-sequence

The step sequencers are verified in client behavior (`nodes/steps.go`, CODE): the plain one `STUStatescriptStateAIObjective` takes no step at its begin
and is armed by the card that plays its graph (the activation arms the first sequencer that is on in the card's child, address
 and; the release disarms it), and the indexed one `STUStatescriptStateAIMissionFlow` (the tutorial graph 0x105C)
activates its five cards in turn. One ordering is not read: the indexed sequencer activates its first card in the update in
which the cards make their children (an event of its own), and the client's activation finds the
child's sequencer only when it is on; the runtime runs a new child's entries in its next update, so the first card would find
none. The server arms a sequencer that begins in the child of a card already activated as it begins (HYPOTHESIS, inferred from
the tutorial working in the game: refuted by a client recording in which the first card's steps do not run). Read since
(2026-11, the Archives review): the indexed sequencer's begin follows every step's subgraph plug (one
ss_transition_plug_follow per entry of m_objectiveSubgraphPlug, client reference) and then posts its event 1 at now (with
r8d 1), so in the client every card is on from the begin and only its activation and release move with the steps; the server
follows the playing step's card alone, because a live run with all five cards on showed their texts over one another (main's
comment in `indexedSequence.OnEnter`). Which of the two the client's presenters gate on (the card's activation, or the armed
sequencer) is not read; until it is, the server keeps its rule and its begin-arming. Owed still: where the first card's
activation falls against its child's first update. Modelled now: arming keeps the instance's graph in the entity variable
13938 and disarming clears it (the unset-or-0 rule); an index change drops the jump still queued
. Their registration with the world's system 95 lands in a client system whose slots 2-9 are `ret 0`
(created via the index): nothing to model. Not modelled: the step number a sequencer
writes to its parent's state of another card kind, which no sequencer of the data has.

Ported from main's tutorial (PR #82, lane tu1): AutoInput `STUStatescriptStateAutoInput` and the face state `STUStatescriptStateAutoFacing` (`nodes/drive.go`;
the client gives both no behaviour: begin/end the base default), the run toward the next dash (`nodes/runahead.go`,
look-ahead 12 HYPOTHESIS), the game speed `STUStatescriptStateScaleTime` (`nodes/gamespeed.go`, begin read; the ramp CODE, the reducer at -: `nodes.SpeedOf`, all but its skip of an entry with frame < End and frame >= EndOut, which only a wrap of the frame counter reaches;
the wire keeps it withheld) and its stretch of the mode graph's waits (`modescript.Runner.Step`). Markers are read from the
install (`mapobjs.Table.Markers`), not main's json. Not ported: the world side (main's `entities/drive.go`/`bodies.go`: no world
implements `nodes.BodyDriver` yet, so AutoInput and face are inert), `match/staticcam.go`, `match/broadcasts.go`,
`modescript/reach.go` and the tutorial hosting (lobby, matchmaker, match). `TestTheTutorialsFirstCardTakesItsFirstStep` skips
until a world feeds 0x105C's gates (pos 2, 55, 198).

`STUGameMode.m_gameModeTickRatio` is an enum (alternate-platform metadata names: EVERY 0, HALF 1, THIRD 2, QUARTER 3, SIXTH 4);
the four mission modes (0C5:1A, 0C5:25, 0C5:2A, 0C5:43) store THIRD. The server reads no such field and runs every mode graph every tick.
Open: the client's consumer of the ratio is not found (no indexed reader of the field's offset), so neither the scheduler nor
its phase is known; nothing is modelled on the name.

The client's keyed list (type 12 with a key per element: ArrayPopulate and ArrayMap with m_eachKey, KVPairArray) has no form
of its own here: KVPairArray answers an `expr.Map`, whose truth is its count (the client's type 13) while the wire writes it as
the keyed list, and ArrayPopulate and ArrayMap drop the keys (no authored use sets m_eachKey: 0 of 3 and 0 of 231; KVPairArray
has 24). Open: the value model (keys on `expr.Array`, or `expr.Map` as the keyed list) is a shared decision.

## gap-ported-node-readings

The node classes ported from vm-casc-parser c6a7e5c6 (2026-10-19) hold these readings that no client code, data or run
settles; each is marked HYPOTHESIS where the code holds it:
- The per-target state `STUStatescriptStateForEachTarget` (`nodes/pertarget.go`): `m_allDonePlug` is followed when the targets that were there are
  gone; an entry whose child instance ended itself stays, and is not made again while its target is listed, and its id is
  still sent; an entry's index is the number of entries when it was made, which repeats after a drop. The sync-variable
  lists `m_remoteSyncVars_Dynamic` and `m_remoteSyncVars_Prereqs` (in 15 of its 18 nodes) are not read.
- The counted state `STUStatescriptStateForEachIndex` (3 server nodes, graphs 0xEDD, 0xF75, 0x1FEB): a section per index, m_out_Index set to it.
- The frame-step wait `STUStatescriptStateWaitForRenderFrames` (`nodes/steps.go`): its step is taken once per command frame.
- The port block `STUStatescriptStateDebugMenu` (`nodes/structure.go`): it begins everything it holds; `m_watchVariables` (one node) is not read.
- The value link `STUStatescriptStateTimeInArray` (`nodes/value_link.go`): its value is `m_value`; its own field `m_array` (the variable
  `m_value` reads) is not read.
- The conditional broadcast `STUStatescriptActionSendClientAutomationGameMessage` (`nodes/actions.go`): `m_condition`, null in every use, gates the message.
- The criterion event `STUStatescriptActionStrobeAISpawners` (`nodes/speech.go`): it is the Criteria action without its targets.
- The score sort `STUStatescriptActionSetEndOfMatchSortedControllers` (`nodes/entity_lists.go`, one node, 0xF73 pos 89; the client builds it as a generic action, STUStatescriptAction, with no code of its own): its key is
  the variable 0x9C3 (the game's identifier Score, the ids table's `deathmatch.score`), highest first, because the graph
  reads list[0].var[0x9C3] after it as the leader's; its field `m_isAction` is not read.
- The target-tag actions `STUStatescriptActionAddTargetTags` and `STUStatescriptActionRemoveTargetTags` (`nodes/entity_lists.go`) do nothing in a world that is no
  `runtime.Tagger` (a hero's body); MEASURED that none of their 11 and 6 graphs is in a body's graph list of the data.
- The stat events `STUStatescriptActionAddStatEvent` and `STUStatescriptStateTrackStatEventTime` and the stat time `STUStatescriptStateTrackStatTime` (`nodes/statevents.go`): a timed event's
  amount is the seconds it runs, and the stat time gives its stats the seconds it was on. An event adds to every counter whose m_primaryEvent it
  is: event 44 has three (0x...31D, 0x...320, 0x...323) and 46 three, whose time frames and teams are not read. Only
  Capture the Flag's 0x0DAA raises 44 and 46; on a point or a payload the career takes them from 17, 22, 41 and 42
  (gap-career-stats).
- The write of another entity's variable `STUStatescriptActionCGLogicSetVar` (`nodes/entityvar.go`; its one node, the controller's 0x0C90 pos
  248, counts the mode entity's 0x5760 down, which the match phase graph 0x0CBB counts up): the server writes it and the
  mode entity's frames carry it; refuted by a recorded client whose mode entity's 0x5760 moves while no server frame changes
  it. What the count is (0x0CBB pos 124 compares it with its 22388) is not read.
Owed: the client for each, or a run that shows them.

## gap-wall-test

The wall test `STUStatescriptStateTrackSlamming` (`nodes/wallprobe.go`, `mover/wallahead.go`; 5 nodes in graphs 0x7D, 0xD06, 0xD07, 0x1408 and
0x1537) is verified in client behavior (CODE: the tick, the trial, the mover's trial run) and runs the trial
as the engine's character move of the body's capsule: the way times the reach, in the node's steps, from where the body
stands. Kind: a model short of the client's mover (no recording yet). Not modelled, each marked HYPOTHESIS in the code:
- the mover's own phases inside the trial run: the ground probe and its plane, the step up and snap (which `m_disableGroundDecel` and `m_disableAirDecel` turn off in 0xD06 and 0xD07), the gravity (`m_gravityScale`) and the lift off;
  the way's velocity is set again in every step, so gravity changes nothing in the three default nodes;
- the gate (a mover that moves without its collision answers "not blocked" unless `m_enableCharacterCollision`, which no node sets):
  this tree's mover always collides;
- the enter's test of the component's slot (the enter writes false and ticks only when it answers no): taken as no.
Refuted by a recorded charge or slam into a step, a slope or a ledge whose client-side end differs from the server's. Owed:
the trial's step functions read through against the mover's tick.

## gap-probe-filter

The cast filter assets (STURayCastType) and the ray-cast receivers are read from the install into the graph data ("rayFilters",
"rayReceivers", decoder 31; package `rayfilter`), and a body's casts meet the map in their filter asset's category: the asset's
m_category folded by the client's into the query's category word (CODE, the cast;
`driver.BodyWorld.castCategory`). The casts that name one: the ray cast `STUStatescriptStateRayCast` (m_castFilter), the wall
sweep `STUStatescriptStateValidateWidth` and the ground probe `STUStatescriptStateValidateColumnHeight` (m_castFilter, 0x0690000000000107 in all six nodes of graph 0x622,
category 0x1F9F, where they cast in the shots' 0x40 before), the grapple's main ray, fan and rope sweep (m_hitEntityFilter) and a
sweep's filter when the query gives no category. The spray `STUStatescriptStateSprayEffect` has no filter field (the schema) and casts with none.
The blink's search loads no filter asset (no immediate of the type in it, and the dash action's fields name none),
so its sweeps keep the shots' category (gap-blink-navigation). The searches' sight rays (`query.SightRay`, the match's
`searchWorld.Clear`) cast with the filter asset their `m_lineOfSightFilter` names, or the client's default 0x...2D (`query.sight_filter`,
CODE): of the install's 211 TrackTargets that ask for sight, 68 name a filter of category 0x1FDF (0x...2C 52,
0x...105 14, 0x...111 and 0x...79 one each), where all cast in 0x40; the other 143 name one without m_category or none.
That filter is the rays' alone: the candidates pass `m_filter` only (CODE in LeSqueed's vm-casc-parser commit
354504ce's reading: into the query, only for the rays), where the server also tested every candidate against
it, so the EMP search 0x0B31 n40 (`m_lineOfSightFilter` none of 0x3A) lost a barrier; Gamayun's vectors apply it to the candidates,
and the comparison counts those 31 searches apart.
A blast's line of sight to a body (`combat.ExplodeTagged`) casts in its filter asset's category, the client's default for an
explosion that names none 0x...19 (`combat.blast_filter`, CODE in the spawn-record builder), which leaves
m_category out: HYPOTHESIS that an explosion's filter is its line of sight (no reader of the record's is found;
`combat.blastSight`). The props' shots and blasts (`match.BreakAlong`, `BreakAround`) keep the shots' category: no filter of
theirs is known. What stays open:

- HYPOTHESIS: a filter asset that leaves m_category out (0x...01, 0x...18, 0x...2B, 0x...2D, 0x...A1, 0x...12E among them) and a
  cast with no asset cast in the shots' category (0x40). The client folds the asset's whatever the asset holds, so it
  folds the loader's struct for an absent one, which this tree does not read; the schema's defaults would fold to 0x1FDF. vm's
  MEASURED hooks (LeSqueed's vm-casc-parser, the 2026-10-15 06:05 session, client recording frames 26688 and 28297) ended on
  triangles of 0x6c0, 0x640 and 0x4c0 behind a 0x199f clip and a 0x111a proxy box their rays met first, which 0x40 gives and
  0x1FDF does not. Refuted by a hook that stops on a triangle without bit 0x40. Owed: the STU loader's value of an inline struct
  the asset leaves out.
  MEASURED in the bench (2026-11-26, a window 1.6 m wide whose opening holds a 0.04 m face of mask 0x1A): Roadhog's chain
  (0x1C8 n137, 0x...129) and the catch's sight (n17, 0x...2D) cast in 0x40 and pass the face, the hook catches and deals its
  damage, and the victim's server-only rays (0x1C9 n47, n55, n62, n63, 0x...2C, category 0x1FDF) all meet it, so n52 ends
  the hook one tick after the catch and the victim is not moved; without the face the victim is pulled through. The user
  (2026-11-26): "roadhog hook cancels if u hook through a window in the wall". The cast's triangle test here is one-sided (the
  triangle's mask against the query's category); the client's pair test is `(a[1] & b[0]) && (b[1] & a[0])`, whose
  other half for a map triangle this tree does not know (`contacts.body`, "always so for map shapes"). UNKNOWN which half
  the 0x1A face fails on retail, if any. Owed: the words a map triangle's shape gives that test.
- The entity stage runs on a body script's rays that name a filter asset (`CastRay` on the match's `driver.EntityStage`,
  `match.driverCollision.RayHitEntities`, after LeSqueed's vm-casc-parser commit c6a7e5c6): the intact breakable props are met
  only when the asset's entries count their scene flags (`match.prop.scene_flags`, bits 48 and 56: CODE, the breakable's init
   sets 56 in place of the scene node's 57 at, and the cast's entity callback meets no entity without 48,
  which the vm MEASURED hooks of the 2026-10-13 16:44 and 05:53 sessions on crates need; 61 of the 66 assets carry
  48 or 56, the line-of-sight ones among them, so a sight ray stops on an intact crate), and the standing hero bodies (as
  capsules from the feet) when the entries count the body's words (`match.body.scene_flags` bits 48 and 56: CODE, the
  character mover's attach at; `match.body.receiver_word` 0: CODE, test B reads 0 for an entity without component 0x8D, STURayCastGameplayFilterComponent,
  and none of the 32 hero bodies' definitions has one (34 of the 3509 do, props and breakables); agrees with Roadhog's press RayCast 0x1C8 n100 on 0x...02
  meeting an enemy bot's body on the client, MEASURED autotest 20261114-183407), its receiver (by `Match.definitionOf`, a driven mech's own) keeps it
  where they leave it undecided (`rayfilter.Receivers.Result`, hostile when a team is not known) and one of its proxies
  passes the pair test (`match.body.hit_box.*` MEASURED live, the mover capsule; `rayfilter.Table.MeetsShapes`): the hooks'
  category 0x40 pairs with neither (vm's MEASURED claw of the 2026-10-18 21:39 session flew past a training bot), so they
  still pass through bodies, and a filter that tests the hit volumes (0x...01, 0x...110, 0x...129) meets them at those volumes in the
  hit test's kept pose (`Match.castBodyHit`; none kept: the capsule), since its category 0x40 pairs with neither proxy (HYPOTHESIS: that a player's hurt volumes of category 0x4, kept in physics world 63 for the targeting, are
  not the entity's own physics body the cast walks: `match.body.hit_box.mask`). An entity with no receiver component but one
  of two other component classes is given the receiver 0xA3 or 0x15 by the client (HYPOTHESIS, not modelled: the two classes
  are not identified; `rayfilter/receivers.go`). The made entities are met by those rays and by the searches' sight rays (`searchWorld.Clear`)
  at their models' shapes where they stand and face (`collision.Library.EntityShapes`, the moving parts' among them:
  `props.Rig.PosedAll`; the graph data's definitions hold the models of the entities the graphs make, decoder 33, and a data
  pack's rigs mark the moving shapes, rig version 2), counted by the entries on their own scene flags and 0x8D word
  (`match.made.scene_flags` bits 48 and 57, MEASURED: 48 is the model component's, which every made entity met at its model's
  shapes has (68 of the 72 definitions with health or a pet component, d36), and 56 in place of 57 would decide nothing, as
  every one of the 66 filter assets answers both alike; `match.made.receiver_word` 0: HYPOTHESIS) and by their receivers: an enemy's barrier (0x...2A, 0 / 7) stops the default sight filter 0x...2D and a
  friend's does not (MEASURED in the d33 cache: the barriers 0x...11A, 0x...1C3, 0x...3DA, 0x...13F4 and 0x...14A1 have one
  shape each and 0x...223 nine, none static). Not applied: a ray that names no asset meets the map and every prop and no body
  as before (the client's filter for it is not read); `World.Cast` and the sweeps meet the map and its objects only. The
  searches' sight rays (`searchWorld.Clear`) meet the hero bodies by the RayCast's test (`Match.bodyHit`; CODE: the sight test
   casts each ray by, the cast with the entity stage, and a ray is blocked by anything met but the
  candidate; the query's is the asker's entity, as the RayCast's fills it), so an enemy body
  stops the filters 0x...01 (Death Blossom's server-only damage 0x44 n78), 0x...79 and 0x...111 (the comms wheel 0x5AD n115 and
  n113), and a friend's passes them (receiver 0x15: 0 to a friend); 0x...2B, 0x...2C, 0x...2D and 0x...105 pass any body by the
  receiver's override. 0x...A1 (0x258, 0x13C3 three nodes, 0x2B33) meets no body: it names no category, the server casts it in
  the shots' 0x40 (`Deps.castCategory`), which pairs with neither proxy (UNKNOWN: the category folds from a missing
  struct). Owed: the nearest hit (a body behind the target's surface but before the ray's end blocks too); a made entity is the upright capsule of its model's shapes' reach to the searches (`match.madeSize`). A weapon's shots and projectiles meet the made
  entities with health by their volley's cast filter (`combat.Combat.castFilter`: m_rayCastType, else the client's default 0x...02,
  CODE) through the same stage (`match.arena.MadeTargets`), so an enemy's barrier (0 / 7 for 0x...02)
  stops a shot and takes its damage and a friend's does not; HYPOTHESIS that the client's shot reads the record's +0xC8 so
  (its projectile sweep is junk code), refuted by a retail shot through an enemy's barrier. Whether a barrier or a Deflect is on is the server's present for every shot, projectile and script ray; only where it stands is rewound (`combat.deflectionOn` has the sources; `TestAShotMeetsAShieldAsItIsOnTheServer`). INFERRED for barriers and for a shield that has just ended; refuted by a retail clip, with both screens, of a shot that a just lowered barrier stops. A shot or projectile that starts inside a closed hit volume (a capsule or hull; Winston's dome is one sphere of radius 5) meets it where it leaves it, so an enemy inside the dome hits Winston and its fire at what is outside stops at the edge; a point counts as inside only 5 mm deep, so a blast on the dome's outer face stays outside (`match.volumeHit`). HYPOTHESIS from retail play, the client's cast not read; refuted by a retail recording in which an enemy inside the dome cannot hurt Winston, or shoots out through it. A projectile that sticks
  to a made entity stays where it stuck, and a blast's rings do not reach made entities (no distance to their shapes). Refuted by a recorded wall placement next to a body or a prop the filter lets through, a hook that
  passes a crate, or a sight a friend's barrier blocks, or one an intact crate does not block. Owed: the 0x8D word the client
  gives a body, a prop and a made entity, the components a made entity's definition gives it, and the stage on the other
  casts.
- The placement scene (`placement.OnWorld`) casts its rays and sweeps in `collision.Kept`, every shape the cache keeps, for
  each of its filter assets (m_initialFindCastFilter, m_castFilter, m_lineOfSightFilterOverride, the snap 0x...16 and the strict sight 0x...C9, all in the
  data now); its filters are not applied. Owed: the scene's casts in their assets' categories, checked on a placement the
  client refuses.

## gap-eye-scale

The client's eye height (CODE; `mover.EyeHeight`) is the first-person component's eye (or under the
movement state's crouch flag) plus the state's (the spring's offset) plus the offset STUStatescriptStateOverrideCharacterHeight writes, or,
for an entity with no first-person component (finds none), the caller's default (1.55 from both the eye
point and the remote aim: `mover.eye_default`) plus the offset; the state the callers pass is the movement
state the server's mover keeps (the entity's state history, records of 0x6C0 bytes;: the
remote's state, or its copy by, whose, and are the mover's gravity scale, crouch end,
spring offsets, steps, speed and pitch). Both are modelled (decoder 30 keeps no eye for a body without the component). The sum
is then multiplied by the x of STUSceneComponent's vector at (gets its type mask),
the entity's scale: the server keeps no scale of a body (it creates every body at scale 1, and STUConfigVarGetEntityScale answers
`natives.entity_scale` for every entity), so it is taken as 1. Kind: an observation of client behavior not modelled; nothing
recorded shows a scaled body's eye. Owed: a source of a body's scale. The client's index holds 17 readers of
STUSceneComponent and no write (static analysis field-uses, 2026-11-21); the scale a statescript state holds
(`driver.BodyWorld.SetScale`) is not shown to be the same value, so it is not used.

## gap-roll-record

The roll (the client's mover modifier class 15, hung by `STUStatescriptStateNewWallBounce`, the role `modifier.reel`; one node, graph 0x1203 pos
174) is run by the server's mover matching how the client runs it (`mover/roll.go`: the configure every tick, the
activation at a new begin of the state, the velocity kept before the move and the contact step
after it, CODE). The flag mover.flags.roll and the block at state go in the movement record
(world.RollFlag, the third optional sub-structure, reader; wb1 2026-10-29). Not checked live: the server hangs the roll from the tick after the
state's begin through the tick of its end (trackControllers runs after the script, for the next tick), which LeSqueed's
vm-casc-parser branch measured against the client's flag in a recording of 2026-10-14 22:22 (not checked again here). The step's
call of is read (CODE): on the wall path it copies the kept velocity (modifier, xmm9),
puts the kept one on the grid of 1/1024 in place (x 1024, + 0.5, truncate, -1 for a negative fraction, / 1024), and
the change, the speed and the direction then use the copy before rounding; the step before the
next move writes again whatever it held, so the rounded value is read by nothing the mover runs and
the server leaves it out. The step's grid puts the block's five floats on the grid of 1/1024 while the flag is
set, and the server's grid does the same (`mover.onGrid`, CODE): the configure that runs again
on the hung roll writes the modifier (+24..+44), which only the activation copies into the block, and the contact step reads the
block (at, +8 at, +0, +4), so the bounce runs on 0.2998046875 for
m_horizontalRestitution's 0.3 from the tick after the activation. The activation's copy is vm's reading of (unverified, not read
again here). Kind: an observation of client behavior not modelled (the record); nothing recorded on this line. Owed: the record
encoder's flag and block, and a recording of a roll's bounce.

## gap-blink-navigation

The blink (the dash action `STUStatescriptActionBlink`, 2 nodes: graphs 0x24 pos 3 and 0x992 pos 6) puts the body where the client's search
 finds (`mover/blink.go`: the direction and dead zone, the head room, the attempts and the landing, CODE, after
LeSqueed's vm-casc-parser commit c6a7e5c6). Its fourth part, the navigation fallback (`mover/blinknav.go`),
runs on the map's navigation (`nav`, packed beside the collision and loaded off the tick: `collision.Library.Navigation`):
when the distance the landing found over the divisor (the action's `m_pathingPreference`, or `mover.blink.ground_divisor` on the
ground after a landing that was not walkable; CODE..) is under the blink's distance and the map has
navigation, it walks the navigation's floor up to five times (`mover.blink.nav_*`) and may land further along it
(TestTheBlinksNavigationFallbackWalksTheFloorUnderABeam). While the navigation loads, and on a map without one, it is
skipped. Open: the floor walk's step order (about 1,000 instructions) is the neighbour project's reading, checked
by its constants and depth limit and by vm-casc-parser's replays of four blinks of its session DF49 (HYPOTHESIS: refuted by a
blink on stairs that lands where the floor walk's step order would not put it); no session of this line has a blink the
landing left short.
The override point (`m_overrideDstPos`) is taken as the evaluated vector; `m_overrideDstFacingInDegrees` (to the controller's with a flag
at) is not modelled (its reader not found), and the controller's and floats are not read by the search. The attempts' sweeps use the map's every triangle in the shots'
category (`collision.World.CastEngine`) and leave the map's objects out, as LeSqueed's port does; the temporary body that walks
an attempt meets the objects. Kind: an observation of client behavior not checked against a session of this line.

## gap-grapple

The grapple `STUStatescriptStateExtender` (`nodes/grapple.go`, `grapple_fan.go`; two nodes in the install, graph 0x5A n1 and 0x14E4 n1, graph
cache decoder 30) flies, catches and misses as the client's begin, tick and end run it (CODE), with
the fan of sweeps, the aim start and the catch kept in the space of the entity it met (`match.scriptFrame`), as
LeSqueed's vm-casc-parser grapple set has it (395eeed9 to c6a7e5c6: the attach test, the casts at the begin and every tick, the
head's start at the client's apply frame with D44's correction, the ledge assist, the outputs sent bound to the state and the
standing map objects valid for the rope). Where this tree's reading of the client refutes vm's it is kept, with the code:
the arrival of a hook whose rope's sweep runs is caught by any hit of the main ray or the fan, with no attach test (sil, set at
written at; the attach test only for the sweep's own hit, and for a hook whose sweep is
off), read again at; a hook of no speed or length is thrown; the hook's output and a miss's head are the
getter's; the tick casts from the throw's start for the whole flight, not from vm's head moved
at the apply frame (below). Kind: observations of client behavior that are not modelled. LIVE 2026-11-13 (11 Widowmaker flights on
Workshop Expanse, runs 20261113-213310, -232044, -232704): the client's resolved #431 stayed at the throw's start in every
flight; with the server casting from there, 6 of 6 pulls began in the client's frame (before, 5 of 5 began one or two frames
early). Open:

- The ledge assist: a record whose m_findLedgeAngleDegrees is above 0 (graph 0x5A: 10 times the variable 9585, the player's grapple setting,
  a hero control the body gets its default of) turns the aim toward the wall under a ledge near it at the begin (the ledge
  finder from, `nav.Grid.Find` on the map's navigation, `driver.BodyWorld.LedgeAim`, after LeSqueed's
  vm-casc-parser commit ab904ec2). UNKNOWN: what an assisted throw writes to the ledge's point and way (m_out_HangPos,
  m_out_ToLedgeHangDir; the finder's fourth output, stored at from its local arg_40): the server leaves them, so the pull of graph
  0x5A that reads #1220 on an assisted throw (n2) reads the last value. UNKNOWN too whether the client aims at the candidate's
  anchor where `LedgeAim` aims at the wall point under the edge (`nav.Result.Hit`). Task: read arg_40's
  writer. No session of this tree has an assisted throw; refuted by one whose client direction m_out_TravelDir differs from the
  server's.
- The hand: the hook's output 1 starts at the model's hard point m_sourceHardPoint posed (AimStart; for the first
  100 ms after the begin), and so does the server's: the hard point 0x55 of the body's model under the first frame of the clip
  the Anim state the grapple's subgraph begins plays (graph 0x5A n52's alias 0x3B in the body 0x1C's own set 0x2A: a blend of
  nine clips over a plane whose nearest clip to its drivers' place plays, 0x311 with every parameter at 0), placed where the
  body stands and faces (`nodes.grapple.handOf`, `driver.BodyWorld.PosedNodeInWorld`, package models over the graph data's
  skeletons and clipPoses sections, after LeSqueed's vm-casc-parser commits 291b9d74 and bde38797). UNKNOWN: the set's
  parameter updater (m_animParamUpdater, STUAnimParamUpdater_Biped3P) that gives the blend's drivers their values; every
  parameter reads 0. MEASURED on vm (14 hooks of its 2026-10-13 21:15 and 22:42 sessions): seven of the eight level or upward
  throws start on the line from that hand within 3.1 cm, the six downward ones 11 to 18 cm under it, and no clip of the nine
  puts any of those six within 5 cm (the drop is outside the throw's tree: the IK node beside it, STUAnimGameData_NodeToDirectionIK at,
  turns the root by a yaw only). HYPOTHESIS that only the drawing reads the flying head before the end (vm's reading). Task:
  read the parameter updater, then compare a downward throw's V rows. Only the body itself is posed (vm's world posed the
  other entities the match knows; no graph asks for another's).
- The head's start, settled 2026-11-13: the tick reads the head under the getter's guard, and the
  binding has flag A (`driver.bindFlags`), so every read resolves it and the guarded getter answers
  nothing: the tick gets the variable's own value, the throw's start, for the whole flight. The server casts from there
  (`nodes.grapple`). vm's recache (the start moved by the run at the end of the apply frame, LeSqueed's vm-casc-parser commits
  f57464cb, ba77661b and 1e44a59b) and wb10's miss head 6.2 m out were measured while the server sent these bindings with
  flag A clear (before c70f6eefb), which makes the client resolve once and keep the value. Not live-checked: a miss (a miss
  writes the getter's head and hook at the end's clock, CODE, unguarded reads and) and the claw of graph
  0x14E4 over a long flight.
- The pull's end (fixed 2026-11-14, `nav.Grid.MantlePath`, `mover.DropTimedMove`, `ledgeStage`): the timed move's path now
  follows the client's finder (both ends put on the floor, the path the body's floor point then voxel middles), the
  controller runs one step after its state ends, and a one-point path is done at once without its time gone advancing
  . Run 20261114-005151: one pull end of six still differs, at frame 3042 (client 0x20 one step longer); that
  flight's hook frames reached the client as two records at once (ss_rollback records=2, frames back 2 at 3039) while the
  server's steps match the other ends', so it is read as transport timing (HYPOTHESIS). The path finder's voxel search is
  ported (2026-11-19, `nav.Grid.SearchVoxels`, see the ledge controller); the end's re-snap is not.
- The bone: the end writes the hit's bone (from the hit's part, unverified past) to m_out_CollisionBone as an id of
  type 0x11; the server writes the id with part 0 (0x0880000000000000, the client's value for a hook
  caught on the map, live run 20261115-100421), and a reader takes the object's own frame, not the bone's. Open: the part of
  a hit on a posed body.
- The mantle after a pull (2026-11-15, open): the timed move STUStatescriptStateVoxelClimb now ends when the movement state has flag 0x20 and
  the ledge block at status 2 (its Tick), replacing an "anchorless" rule that ended it one update after its begin.
  Live this changed nothing on a wall's ledge: the server's state still ends one update after its begin (its path is one
  point, done at once), and the client's records keep flag 0x20 one step longer (runs 20261115-101725 before and
  20261115-103423 after: 7 of 7 wall pulls, dpos under 1 cm, three with 0.34 m). Read as the client's path having more than
  one point there (HYPOTHESIS: the finder's voxel search, see the pull's end above). The frame before it also differs: the
  pull's status is 1 on the client and 2 (stopped past) on the server, the server's body 12 cm closer to the wall's
  top edge (HYPOTHESIS: contact at the edge, not MoveTo code).
  Follow-up 2026-11-15 (`mover.timedFind`, `ledgeStage`, `DropTimedMove`): the multi-point path is refuted. At these wall pulls
  the path query fails on the server (debug run 20261115-112428: MantlePath found nothing from a body in the air) and, by its
  velocity, on the client too: the client's state has two steps with flag 0x20, the first not taken by the stage (the pull's
  velocity), the second holding that velocity bit for bit (P 2091 = S 2090: C12F6000 4089D800 C0D92800). CODE: the timed
  finder answers true at once while the block is at status 2 and the stage then takes
  the step and leaves the velocity; ported. Keeping the controller a step past the state's end at status 2 was tried and
  dropped: it adds a row on Workshop Expanse's floor pull (matrix run 20261115-113132 frame 1932, S 0x20 where the client
  has none after its one-point path), so the client's second step at the wall comes from its later pull, not a longer keep.
  The wall rows are the client's pull and mantle being one step behind the server's (P pull status 1 where S has 2, the 12 cm
  above). Next: the pull's end, not the finder.
  The finder's voxel search (an A* over the free volume's 64-voxel blocks, open/closed masks at block,
   the expansion, the way back) is ported (2026-11-19, `nav.Grid.SearchVoxels` and `WayPoints`), and
  `MantlePath` uses it in place of Path. The end's re-snap runs only for an AI host (component 0x56) and
  is ported (`mover.mantleResnap`, not game-checked). The ledge controller's finder asks the same search
  (`nav.Grid.LedgePath`).
- The aim start's clip sweep (`grapple_fan.go` `aimStart`) does not take a shape it starts in contact with (HYPOTHESIS: its
  query's is not set at; refuted by a client start that stays at the eye with the eye inside a
  wall's skin).
- The frame of a caught object is its place and turn (`solid.at`, `solid.rotation`), not the client's matrix with its scale
  ; HYPOTHESIS that no object a hook catches is scaled.
- The rope's sweep and the main ray meet no body (the world's rays meet the map and its objects only), and the attach test asks
  the body's world's filter test for the entity met (`driver.BodyWorld.PassesAttachFilter`), with a map object's own tags where
  the filter facts do not know it (`ObjectTags`, after LeSqueed's vm-casc-parser commit 395eeed9: the kill volumes' tag
  0x0D60000000000356). Its masks stay unsettled for an object with no filter word and pass (HYPOTHESIS: the attach filters'
  m_acceptBitmask is 0x3FFFFFFF, any kind). The ray filters m_hitEntityFilter give the casts their
  category (`driver.BodyWorld.castCategory`): both assets leave m_category out, so the hook still casts in the shots' category
  (HYPOTHESIS, gap-probe-filter); their entity stage decides the props and bodies the casts meet (`driver.EntityStage`,
  `match.castCountsProps` and `castMeetsBody`: the props that break, vm's 5c43d625, and none of a body's proxies).
- A body whose world casts no ray or gives no aim, or does not know the body's aim, cannot throw the hook: the server warns once a
  cause and leaves the state on plain, its end writing nothing, as vm's begin did (HYPOTHESIS: the client always has an aim, so
  this happens only on a server that cannot cast yet; refuted by a graph that waits on the hook of a body with no aim). A hook of length 0 ends at its first tick and one of speed 0 stays on, as the
  client's tick arrives at `run >= end` with no test of either (CODE); the server's casts of
  length 0 meet nothing (HYPOTHESIS: refuted by a zero-length query of the client's physics that reports a hit).
- An end of reason 5 to 7, or with the component's empty, writes nothing in the client; the server
  writes at every end of a thrown hook. UNKNOWN which ends those are (task: read the reasons the runtime's end passes to the class's end, and what the component's holds).

## gap-rope

The rope (the client's mover modifier class 14, hung by `STUStatescriptStateTether`, the role `mover_controller.ai_mover`; one node, graph
0x14E4 pos 47) is run by the server's mover matching how the client runs it (`mover/rope.go`, after LeSqueed's vm-casc-parser
commit c6a7e5c6, read again in the client): the list's step at the tick's start, the configure every tick, the
activation and deactivation, the reel before the move, the hold after it and
the second move, the count, the velocity phase whose up is the rope in the air
and the ground's normal on the ground, and the anchor kept in the frame of the entity the grapple caught
(`match.scriptFrame`: a map object, a body or a made entity such as an Ice Wall piece), CODE. An entity that is gone leaves the
anchor where it last was until the graph ends the rope (0x14E4 n112): the configure, which would read the kept
point as a world point, runs at the begin and on a variable's change only (n47 m_updateContinuously false). A rope hung again behind an ended one still listed keeps its anchor too: the activation writes only the body's rope block, not the modifier's kept anchor (`mover.ropeEntry` keeps it). The move now runs in the client's order: the main move, each modifier's step after it, the second
move, each modifier's last step, then the grid and the body's place; each character move sets the touching flag from
its own planes. Settled against vm's reading: the configure is plain code past its hashed
constants (the fields go to the modifier by the schema's offsets: the reading holds field for
field); the count runs inside the move before the grid, where vm ran it on the state on the grid
(HYPOTHESIS there); the rope is the first state on, as the list's step keeps the first hung entry (vm took the last begun; with
one node in the data they agree). No session of this tree has a rope in it (the keys hold, 95,106/110,538 own). Open:

- HYPOTHESIS: the anchor's entity frame is the object's place and turn: the client takes the bone's (`m_destinationBone`)
  matrix, and the server writes no bone (gap-grapple). Refuted by a caught object whose bone moves apart from it.
- Not the client's: the server places the anchor again only when the point or the entity changes, the client when any variable
  its configure read does (the rate, the range, the bone, the normal too). The two differ only for a change in the tick or two
  between the entity going and the graph ending the rope.
- HYPOTHESIS: the attach point's offset is turned by the body's yaw: the client turns it by the state's rotation.
  The data's one offset is (0, 0.7, 0), which no yaw turns.
- HYPOTHESIS (vm's): the second move's velocity is the correction over the step clipped by that move's planes, the output of the
  character move at not read past its call.
- HYPOTHESIS (vm's): the input axes' turn into the plane square to the rope is the shortest turn (`toFrame`).
- The rope's air phase runs this tree's friction and cap (float64) in the rope's context, not the client's float32 sums that
  vm's `frictionIn` and `capSpeedFrom` model; the ground's acceleration on a slope (`accelerateUp`) is vm's float32 one.
- A tick of another length than 16 ms takes the hold's speed from the reel's attach point; the server's ticks are
  16 ms and it is not run.
- Not sent: the flag mover.flags.rope (0x1000) and the block at state are not in the movement record (gap-roll-record).
- vm's first divergence of its 2026-10-14 22:22 session (frame 4917: the client's rope yanked the body to its 6 m minimum 19
  frames after the state's begin, where the server's never pulled) was the head sent as a plain value: the client lost the
  binding to the grapple's output, its rope (0x14E4 n47, m_destinationPos = #431) anchored at the throw's start and the anchor's
  arrival yanked the body (vm's 15e7ed0c, MEASURED in its 2026-10-15 21:25 session, 7.4 m in one frame at 42146). This tree
  sends the head and the flying head bound (`driver.outputWriter`), casts from the throw's start as the client's guarded read of
  the head gives it (`nodes.grapple`) and counts a standing map object as a valid entity, so a rope caught on a platform no longer ends
  in the tick it began (0x14E4 n112, `driver.BodyWorld.Objects`). Not compared on this tree.

Kind: observations of client behavior not modelled. Owed: a recording of a rope's swing on this tree,
compared from its first frame.

## gap-stick

The stick state `STUStatescriptStateSphereInterference` (eight nodes: graphs 0x57, 0x96B, 0x9BB, 0xC1A, 0xD00, 0x151A, 0x157F, 0x1688; six run by made
entities' definitions) is left to the server by the client: its typeinfo is in no registration of the node factory, which takes
its parent's generic state (CODE). The server asks the host what the sphere of `m_radius` at the entity's place plus `m_offset`
touches, writes it to `m_out_InterferingEntity` and follows `m_onInterference` (`nodes/stick.go`, `match/stick.go`). Every node's plug leads to a test
of whether that entity carries the target tag 0x0D600000000002BD; the false branch drops or destroys the device. The match answers
only a body (a player's or a training bot's) whose capsule the sphere meets; otherwise it cannot tell and the state stays plain,
as before it was modelled, because the server has no entity for the map's surfaces and an answer of nothing would drop every
device that lands on the map. HYPOTHESIS: the engine names the body a device lands on, and the map's surfaces as an entity with
that tag; refuted by a device that stays on a body it landed on, or one the map drops. Not read: the offset's frame (taken as the
world's axes; every offset of the data is vertical) and the bools `m_ignoreStaticWhenAttachedToStatic`, `m_useProjectileCollision` (their reader is not found). Kind: a
server-only class whose engine answer is not in the client; nothing recorded on this line. Owed: a recording of a device landing
on a body and on the map, and the tags of the map's entity.

## gap-correction-per-state

The owner is corrected by the state its body is in, not by its hero (D44; package `correction`, `driver/servermoves.go`, after
LeSqueed's vm-casc-parser commit c6a7e5c6). Before, the hero specs corrected five heroes in every frame: 0x02E000000000006E and
0x02E0000000000029 (`always`), 0x02E0000000000003 and 0x02E0000000000007 (`walked`: the turn states, rewinds and dashes the
mover walks) and 0x02E000000000007A (`configurable`, `OW174_CORRECT_DVA`, on by default). Now none of them gets a record but
while a server-moved state is on, so wherever the server's mover differs from the client's prediction the client drifts and
nothing pulls it back. Kind: a hazard of the change, no session of this tree yet. What the end-of-PR session looks for, with
the default mode: on each of those heroes, the server's body (another game's view, or local asset inspection's positions) apart from
where the owner's own game shows it after a dash, a rewind, a charge's steered run, a wall climb, a hover, a mech's boost and
a TeleportTo; a shot or a hit that the owner's game and the server place differently; a body that stays where the client left
it after a server-only move. A drift there is a gap in the server's mover, to be found from the first frame the S records
differ, not a reason to correct the hero.

Open in the model, each to be checked in that session:
- The hold after a server-moved state's end until the client acknowledged the chunk that carries it (`BodyScript.ServerMoves`)
  is MEASURED on a hover whose frames left out #417; for the held body (server_position) it is a HYPOTHESIS: no recording of a
  records gap after a charge or a recall. Refuted by a held body whose client shows the extra ticks after the release.
- The records go on after the end while the last one sent carried the turn state's flag 0x40 (`Corrector.Correcting`,
  `mover.CorrectedSteering`): MEASURED (2026-10-14 20:08: a charge whose last record had the flag froze the client's yaw for
  2637 frames), but which read of the client freezes it is a HYPOTHESIS (the flag of comp59's copy); task: find the
  view's read of the server state's flags in the client.
- `server_move.move_to` has no server-only node in this install (15 MoveTo nodes in 13 graphs, none server-only), so only
  graph 0xD06's three server-only movement mods, the 7 pin markers, the one rewinder and a TeleportTo of the body correct the
  owner in the default mode.
- The undecided apply frame (D44's other case) no longer corrects the owner for the grapple (the owner's decision of
  2026-10-21: the correction at the begin made the client let its hook go); since 2026-11-13 the grapple reads no apply frame
  at all (gap-grapple, the head's start). It corrects the owner
  for the end of a state the client does not end
  itself (`BodyScript.EndInFlight`, `TakeEndUndecided`, corrected only when `mover.ModsAre` says the mods change, after
  LeSqueed's vm-casc-parser commits 085b1968 and 6cd3d1ce): while such an end is in flight the mover keeps the mods and state
  operations it had, its thrusts not, as vm's gate (UNKNOWN whether a thrust state ends with such a stopwatch; task: list the
  stopwatches without m_predictFinish whose end ends a thrust state). vm's local asset inspection count of
  the `[correct]` lines is not ported either: they are in the log. Refuted as a need by a session in which the end does not
  drift.
- Ended pull and rope entries are pruned only when a record went (`mover/pull.go`, `mover/rope.go`); with fewer records they
  stay longer in the list (no effect on the move, only on its length).

## gap-physics-props

- A client-made prop stands in the collision for the movers and the shots (`props.Data.MapShapes`, Mover|Shots, cache version
  11, after LeSqueed's vm-casc-parser commit 2eb49aad): the weapons' traces, the projectiles and the hook meet railings and
  cover. Its model's visibility sets are read (after that branch's a428c1e3, `props/looks.go`; CODE makes an
  instance's mask, bit 63 and the model's MDLC ids its model component's sets or its look's; the breakable builder
  makes a part of motion type 2 only when its sets are all ones or meet the mask, the loop): the graph data's
  "modelLooks" (DecoderVersion 48: 1,418 definitions, 2,003 looks) gives each placement's sets, and a part its look hides stops
  nothing. MEASURED (d48, the Practice Range): 454 shot shapes of the props without the sets, 180 with them, the 178 mover
  shapes the same; the railings 0x2600 (look 0x...1EEA, set 0x...0002) lose their two planks. HYPOTHESIS: the instance's look
  stands over the definition's (the client's pick of the look its model component loads is not read); refuted by a placement
  whose own look the client does not show.

The physics classes `STUStatescriptStatePhysicsExplosion` (124 nodes in 78 graphs of the d31 cache, 115 the server runs) and the
shot `STUStatescriptStatePhysicsImpulseRay` (9 nodes in graphs 0x241, 0xF76, 0x1007, 0x157C, 0x1FBD, 5 the server runs) hand the map's breakable props
their blast and ray (`nodes/physics.go`, `match/props.go` `blastProps`, `shootProps`), as the client's builders give them to its
physics world (CODE: the blast's record, its prop damage at; the shot, its damage; both
again every round(1000 / `m_hertz`) ms while on, and). Not read, each a HYPOTHESIS:
- the zones' damage level is read (CODE): the builder copies a zone's `m_damageClass` into its record's level
  the explosion form takes the zone only when that is at most the blast's `m_damageClass` and the direct
  form when the shot's is at least it; the definitions' "zoneLevels" (DecoderVersion 32) carry it, and a zone that
  leaves its health or level out holds the class's schema initializers, 100 and 0 (24 zones of the install's 280 breakable
  models had a hand 25). Still HYPOTHESIS: a weapon's shot or blast (combat's `BreakAlong`, `BreakAround`) takes a zone of any
  level, as the level the client's fight hands the direct form (through) is not read; refuted by a prop of level 2 or
  more that a weapon's hit leaves standing in a recording.
- the blast's reach: the client's form takes the zone's nearest point within the radius with no ray; the match keeps its own sight
  test of the map (`BreakAround`, the menkai-port model). Refuted by a prop behind a wall that a blast breaks in the client.
- which hits of the shot's ray break: the client's shot walks every hit of its raycast ('s loop over the hits, the
  callback not read); the match breaks the first prop before the map (`BreakAlong`).
- the enter's guard (the state's activation word +68 against +456, at and): the server acts at every enter.
Kind: client code read, no session; owed: a recording of a blast at a fence (a prop damage of 30, level 1) and of the shot.

## gap-deflection

A DeflectProjectiles state's boxes take an enemy's projectile and an enemy's hitscan ray (`combat/deflect.go`
`DeflectBoxAt`, `combat/shots.go` `deflectionOn`, `nodes/deflect.go`, after LeSqueed's vm-casc-parser commit c6a7e5c6): the
box the segment enters first among those whose state's filter takes the projectile's definition by its target tags (the
install's four states, 0x2CC n9, 0x3A3 n18, 0x1D02 n7 and 0x22F0 n14, all refuse the tag 0x0D60000000000145), and the
state's own `m_nullifyInsteadOfDeflect` says whether it is removed (1: three of them) or sent back along the deflector's aim (0: 0x3A3 n18).
Before, the hero spec's `reflectsShots` said it for one hero and the filter was not read. CODE that a hitscan ray meets the
deflector registry as a projectile's step does (the record's one step of its whole range through the sweep, which
asks the registry). HYPOTHESIS: the filter is tested on the projectile's entity (the state's hooks
do not read it; the registry's query is not read), the nearer of a box and a body takes a ray, the
deflector is met where the shooter saw it (its turn is the present one), and a ray sent back fires from the deflector's eye along its
aim with the shot's reach and is not sent back again. Refuted by a recorded shot of a definition with that tag turned away,
or a reflected ray that leaves from elsewhere. The masks of the filter (`m_acceptRelativeBitmask` 2: an enemy) are not read. Not checked
live. The board's reflected-damage stat is the deflector graph's own TrackStat, run from the state's notice; the combat no
longer adds it as well (after LeSqueed's vm-casc-parser commit 898279bc), where each deflected shot counted twice.

## gap-team-index

Kind: HYPOTHESIS and UNKNOWN, offline (no session). A graph's set team index (STUStatescriptActionSetTeamIndex, `nodes/team.go`, after LeSqueed's
vm-casc-parser commit c6a7e5c6; 21 nodes in 14 graphs, d36) gives a made entity its own team (`entities.Entity.TeamIndex`), which
its facts as a target and a cast's hostility (`searchWorld.Facts`), the mode's team evaluator (`Match.teamOf`) and its filter word
(`entities.Set.Word`: the team bit of 0 or 1, none for -1) answer from then on, and a map object one its facts and filter word
answer (`Match.objectTeams`). The client has no code of its own for the class, so the meaning is the server's (HYPOTHESIS: the
team is the entity's from then on; refuted by a retail entity of 0xC20 whose team stays its master's). Open:
- A player's or a training bot's index is not taken (their team is the team choice's): mode 0x29's graph 0x112A and its
  controller 0x11D0 give the players 0 and 1, and a body graph's 0x5FE and 0x622 take -1 for the entities they list; the node
  notes each once.
- The clients are not sent the new word: a made entity's create carries its master's team bit (component 26), and an index
  given after the create is not sent as an update; nor is an object's.
- Index 4 (everyone's enemy) has no bit here: the client's word for it is not read.
- STUStatescriptStateAIUntargetable stays the conceal state (`nodes/conceal.go`, CODE: the filter word's bit 8 that the hidden-from test
  reads), where vm-transition reads it as a claim of a team by stack priority (HYPOTHESIS there, `nodes/team.go`
  teamClaimState): the client decides for menkai's reading.

## gap-engine-orders

Kind: UNKNOWN, offline (no session). The server-only actions whose whole effect is an order to the engine (`nodes/orders.go`,
after LeSqueed's vm-casc-parser commit c6a7e5c6: InstanceEvent STUStatescriptActionInstanceEvent and ten other classes, 64 nodes in the d36 cache,
none client-only) hand the match an Order of their evaluated fields, which it keeps (`Match.Orders`, at most 4096) and logs once
a class; nothing acts on one. What the engine does with each is not read: the client has no code of its own for them. Open:
what the mode graphs' InstanceEvents (the mode's event log), STUStatescriptActionClearStatLifespan and STUStatescriptActionAddAISpawningPvERulesetIdentifier (a mode graph's ruleset test at
its start) order; whether STUStatescriptMakeAISound (the wheel's spray, emote and voice scripts: a position and a kind of 1 to 3) is what
the server counts a player's communication by; what STUStatescriptActionSetPetScore's two numbers at the start of the health-bearing entities'
graphs set. Refuted, each, by a server log of the retail game, which is not to be had: the readings stay HYPOTHESIS.
- The ledger actions (`nodes/ledger.go`, after the same commit: points STUStatescriptActionAIFabricateDPSDamageEvent, 25 nodes; the Play of the Game's scores
  STUStatescriptActionScorePOTG, 37; the replay window STUStatescriptActionDistributePersonalHighlightReels, 2; the wheel's acknowledgement STUStatescriptActionCallOutInWorldTarget, 1) hand the match their
  records the same way (`Order.Ledger`, one entry per target): no board shows the points, no Play of the Game is chosen from
  the scores (gap-death-view's kill cam keeps its own), and the window and the acknowledgement act on nothing.
- The use of an unlock (STUStatescriptActionUXTelemetryUnlockUseEvent: the emote's 0x23A, the spray's 0x2CF and the voice line's 0x686, after the client's
  usage notice) and the pawn's permissions (STUStatescriptActionAIDisableStrategicSystems: the modes' player scripts 0xC8C, 0xD28 and 0x100B, seven booleans
  all true at their start) are orders of their fields too (`nodes/orders.go`, after the same commit's nodes/unlocks.go and
  nodes/pawn_settings.go): HYPOTHESIS that the first is counted for the player's records (menkai's communication-wheel.md 5)
  and the second is what the player may do; nothing counts a use or reads a permission.
- After LeSqueed's vm-casc-parser commit 02f3128c (the classes its registry had and this tree's lacked): the replay actions
  STUStatescriptActionGenerateReplayReel, STUStatescriptActionTransferReplayReel and STUStatescriptActionDumpPlaysOfTheGame (the death's and the end's kill cam and Play of the Game: make, send, keep 12 s)
  and the source action STUStatescriptActionSetKnockerback (an ability's made entity's owner and loadout) are orders of their fields too; no replay
  is made (the death script's #0x55E keeps its -1, as on vm, whose recorder hooks no match wired) and no credit reads the
  source. The states that hold a value for the engine keep it with no reader: the code values STUStatescriptStateForCodeSynced, STUStatescriptStateForCodeUnsynced and
  STUStatescriptStateForProbe (`nodes.CodeValueOf`), the size multiplier STUStatescriptStateSetScale (`BodyWorld.ScaleOf`; every hero's root graph sets it)
  and the factor table STUStatescriptStateAlwaysReceiveCrits (`BodyWorld.FactorTables`, a.05C asset the data does not hold); the named listener
  STUStatescriptStateCreateConsoleCommand (0xF73's "a player joined/left", `nodes.DeliverNamedEvent`) waits for an engine event nothing raises. What reads
  each is open (task: the client's or a retail server's reader of the code values, the scale and the factor tables).
  Acting: the CreateEntity action (STUStatescriptActionCreateEntity, 67 nodes), the timed move STUStatescriptStateVoxelClimb and the timed
  teleport STUStatescriptStateTeleportOverDuration, the blink effect's movement frame (its remote-frame payload), the damage source STUStatescriptStateCombatModCache (credits a
  ModifyHealth whose m_modCacheHandle names its variable). Not modelled, deliberately (the owner's decision, 2026-10-20): the health
  forward STUStatescriptStateForwardModifyHealth (ForwardModifyHealth, two nodes, graphs 0x26A and 0x19EB); a package that reaches its m_source is
  given to that entity alone. Left to their roles: the presentation family's actions and states (plain, following their
  plugs), the movement mods and modifiers the match reads by class, the combat modifiers (combat/mods.go) and Set Invisible
  (conceal.go); the place request STUStatescriptStateReloader is its own item (gap-room-hero-change-place).

## gap-carrier-parenting

The owner's live session on Ilios, 2026-10-20: "glitches that seem familiar to the camera shifting when I stepped onto the
sloped spawn door". Ilios's spawn doors (map 0x080000000000066D, definitions 0x1D0D..0x1D12, graph 0xD32) have the flags
MVSTC in the d39 graph data: movement and the carry marker, so they carry, and a body on a leaf is parented to the leaf's node
(the hull shape's node, the parent's sub-index). Kind: a port gap (the parenting chain of vm-casc-parser, compared piece by
piece); no session of this server on the doors has been recorded.
- Fixed, CODE: the own body's create had no world-frame flag 0x1000000 (`Player.pose`), so the client's velocity and
  orientation getters turned its state by the parent's node and the view was the aim turned by the leaf for
  the tick after a boarding; the change of parent took nothing off at a boarding: it now takes the new parent's
  velocity off as it puts the state in the frame, as it adds the old one's coming out, from the carrier's
  pose a tick before (`solid.poseBefore`, `mover.frameVelocity`).
- The parent velocity is the speed of the carrier's root under the body, the node under it held (`mover.parentVelocity`):
  CLIENT, run 20261103-025316-l_side2, stepping off Ice Wall's rising column (root still, bone at 23 m/s) the client's own place
  goes on at about nothing. HYPOTHESIS for other nodes; is readable with the static analysis (place now less place a tick
  before through the rewind, over the tick; fixed value without a parent), is not read as far as the nodes.
  What refutes it: a ride on a turning carrier whose leaving velocity differs from the point's by the turn. Still MEASURED: mover.parent.detach (2, the client's probe keeps meeting the old parent a tick past the
  server's; unverified, the beta's) and mover.parent.spring_zero_after.
- Fixed, CODE: a carrier's pose for a step was the tick less a measured 0.103 s (a path follower) or two ticks back (a
  graph-moved object); it is now the stepped command's view delay (lead and interpolation delay, the command's Extra, as the
  client's render clock has it), between the two records around it, the delay match.interpolation_delay (20 ms)
  before any command came.
- Fixed: a rider on a door's leaf was kept in the leaf node's bind (shut) frame while the hulls followed the clip; the node
  frames are now posed by the same clip sample (`solid.poseAt`, `collision.Library.ObjectFramesPosed`). HYPOTHESIS that the
  client's frame of a parent's sub-index is the node's animated matrix; refuted by a recording of a body on an open leaf
  (an Ilios spawn door after the round's start) whose local place agrees with the shut frame. Open: while a leaf swings
  (0.33 s) the carrier's pose a tick before (`solid.poseBefore`) is the door's own, so a body that boards a swinging leaf
  takes no velocity of the leaf off, as the column above.
- Fixed, 2026-11-26: the client's parent velocity at a boarding or a leaving was 0.75 of the server's on Volskaya's pit
  platforms (definition 0x516), 12 to 22 velocity rows a dm3 run. The cause is the order, not a
  factor: the step changes the parent ahead of the ground phase and the move, so the step's own ground
  friction works on the velocity in the new frame. That friction takes about 1.3 m/s off a tick, and the platforms go about
  5.3 m/s. The server changed the velocity after the move and kept the whole of it. MEASURED in a live test (run
  20261126-154419): at the boarding of 0x800001DB at frame 4838 the parent velocity was the whole
  4.54 m/s, and the velocity after the step -3.417/-2.1045. Now `mover.relinkVelocity` takes the velocity at the probe, and the
  boarding step sweeps the new parent's motion (`carryShift`); `reparent` keeps the frame and the place. The lift burst (a
  platform passes under a still body and lifts it: the client left it at velocity 0) is the same: what is left after the
  carrier's velocity is added back is under one tick of friction. dm3 run 20261126-160423: 5 velocity rows. 4 of them are under
  0.03 m/s: the client reads the platform's place at a render time (changes from call to call within a frame), the
  server at the command clock. The fifth (frame 5646, and 5642 in earlier runs) is the scenario's admin teleport (`objat`) of
  case z2.
- CODE, multiplies the parent velocity by the carrier's `STUMovingPlatform.m_inheritSurfaceVelocityFactor` (+8, 1 when
  the definition has no such component): (place now less the place through the rewind a tick before) times the factor, over the
  tick (`net_tick_quanta`). With a factor of 0 it takes the first carrier up the carrier's own parents that has a factor, and zero
  without one. In the records, 104 definitions have 1, the two definitions 0x3C40 (Hollywood) and 0x3CD8 (Volskaya) have 0.15, and
  7 have 0 (0x932 and the spawn doors 0x1D0D..0x1D12). The server applies the factor (`mover.SetInherit`, issue #469), without the
  walk up the parents. Not checked in the game. The rewind goes from the render time to the tick's time; the place a tick before
  is read 0.016 s before that.
- What a session must show: F flags with 0x1000000 from the first frame of a life; on a carrier, no position error at the
  boarding and at the take-off.

## gap-charge-interactions

The charge graph (0x7D) catches, carries and lets go in the match tests (match/charge_test.go), after LeSqueed's
vm-casc-parser commit 91f8bac6; no game session on this line has shown it yet. What the graph does, and what each part runs on:

- The catch: TrackTargets n117 (state 52, a band around the run, radius #9149, at most 1) writes #562; n34 copies #562[0]
  into #536, ApplyAura n36 (state 14) puts the aura 0x04A000000000001A on it, whose graph 0x83 attaches the victim to the
  aura's owner (STUStatescriptStateAttach n1, parent #27), pins it (STUStatescriptStateSuppressMovementPrediction n11), locks its view (n5) and holds its movement (mod 22
  = 0, n3). The catch does not test its members again (m_allowTargetsToBeRemoved unset: CODE, the scan; nodes.trackTargets.merge),
  so the caught enemy stays in #562 when the run passes the cone's middle; the match holds it at its parent (holdAttached).
- The impact: the wall test n9 (STUStatescriptStateTrackSlamming) sets #559, #59 goes to 2, n202 copies #536 into #29321 and ModifyHealth n30
  (state 12) deals m_amount 300 to it.
- The run's end without a wall (the chase n27 of #561 finished): n29 and n31 clear #562 and #563 (ArrayClear, which did
  nothing in a body's world until now), the aura ends, n109 waits 0.1 s, TeleportTo n108 puts the victim 0.5 m in front of
  the charger (another entity than the body: BodyWorld.TeleportOther, match teleportOther), ModifyHealth n110 (state 49)
  knocks it off: m_amount 0, push 10, lift 5. No damage.
- The brushed enemies: TrackTargets n33 (state 13, #563, the caught one left out, members tested again) and ModifyHealth
  n37 (state 15): m_amount #980, which n55 sets to 50, and a knockback (push 30, lift 10, times the ruleset's #10641).

Open:

- The impact's 300 on a training bot at a wall (match TestTheChargePinsATrainingBotIntoAWall) and the brushed 50 in the
  open with the caught one let go unhurt (match TestTheChargeBrushesASecondEnemyForFifty) are tested, and so are the bumps
  (match charge_bump_test.go): two chargers that meet (TrackTargets n155 takes an enemy whose #596 is on; n152 false ->
  #59 = 2 and 0x224E played on both, no damage) both end; n122 takes an enemy whose #961 is on or that passes kind 0x80
  (its condition #8.#961 || STUConfigVarGetEntityPassesFilter(#8, 128)), and #961 is set only by 0x636 (Mei's Ice Wall), 0xD00 (0x174E), 0x11E0,
  0x1547 and 0x1688 (Torbjorn's turret 0x28B7), so the run stops at an Ice Wall piece and n125 deals it 175, and goes
  through a Reinhardt barrier and catches its holder. INFERRED for the barrier: its kind bits are the HYPOTHESIS of
  gap-object-kinds (no 0x80). Not game-checked: two clients charging each other, a charge into a wall piece.
- The release's ModifyHealth n110 (m_finishStateAfterModification = m_finishStateAfterModification set, alternate-platform names) also runs 0.1 s after
  every spawn: n22 -> n28 (count(#562) > 0, false) -> n112 (no #559) -> n109 -> n108 -> n110 with #536 unset. The server
  begins and finishes it in the client's frame (match state trace: n109 17040, n110 begun and ended 17140); the client has
  no class for the state (0x826613B7 (STUStatescriptStateModifyHealth), no dispatch tables), so its predicted begin stays on until the server's frame ends it: one
  ss_rollback "7D n110 StateModifyHealth on/off" row per Reinhardt life and per release (client 1 / server 0, entries
  i2n96, every Reinhardt matrix run of 2026-11-14). INFERRED inherent: only a server that never finishes the state, against
  its flag, would leave no row.
- The wire of the carried body (HYPOTHESIS): the server sends the victim's world place each frame (its owner corrected
  through the pin marker); the client's own attach modifier writes the movement state in the parent's frame. Whether the
  victim's client takes a world-place record while its attach is on is not read. Check in game: a second client charged in
  the open; its view should ride with the charger and land 0.5 m in front of it.
- The release's places: the victim's owner is no longer pinned 0.1 s after the run, so whether its client is told of the
  0.5 m placement is not read (kind: wire timing). The aura's own end (n36's end plug) teleports #536 to #1189 =
  STUConfigVarGetEntityProjectedPosition(#536) (n199, n130): the class is not modelled, its variable stays unset and the teleport is skipped.
- The array actions (ArrayAdd, ArrayClear, ArrayRemove, STUStatescriptActionArrayAddDeep) now act in every world: a hero graph that kept a list
  in a variable keeps it now (MEASURED in vm: 374 of the install's 500 nodes of the four classes on both sides, 55
  client-only, 71 server-only); the keys run is the check of every body's lists.

## gap-charge-live-2222

Session 2026-10-14 22:22 (Practice Range, the charge graph 0x7D), after LeSqueed's vm-casc-parser commits f89a2ae1 and
54b439cd: the client's prediction caught the standing training bot at frame 6338 and the server never did. Cause (fixed):
the catch's cone (TrackTargets n117: 30 degrees, yaw m_coneYawInDegrees = #85 x 180/pi x 0.125) is in the frame of the entity it
searches around (m_posEntity), CODE; the server took the yaw as the world's, so the cone looked along +Z whatever way
the run went. Over the install's 79 nodes with the field, the yaws that are an entity's own aim (STUConfigVarGetEntityYaw of self) never
name an entity to search around, the five that name one (0x7D n117 and n155, 0x1203 n58, 0x1537 n16 and n58) are relative
to it. Kind: a field's frame misread.

The band (fixed, CODE + MEASURED, the 2026-10-15 06:05 session): n117 sets m_useAsCylinder, which turns the cone into a band
along the axis (branch: ahead of the centre, the body's capsule within tan(half the cone) x radius of the
axis from centre - radius to centre + radius, the width from m_coneHorizontalScale level to m_coneVerticalScale a metre off; a body the axis
touches ahead is in at once). The client caught at 4485, the run's first frame, with the cone still 0; the server, with a
cone, brushed the bot off (n33) and caught it in the air three frames later. 11 of the install's 297 TrackTargets set the
flag (0x7D n117 and n155, 0x0D06 n14 and n145, 0x0EE3 n114 and n118, 0x1007 n26 and n28, 0x1762 n13 and n31, 0x1E41 n37).
The radius #9149 = 1.8167 needs the world's speed scale of the last unheld step (driver.BodyScript.Run, already on this
line). Test: query.TestABandSearchTakesTheBodiesNearItsAxisAhead, TestASearchsConeYawTurnsByTheEntityItIsAround.

Open:

- The cone test without the band (compares the angle to the body's surface point nearest the axis segment,
  lerped between two half angles by that direction's height; the server's takes the axis point). Kind: a reading of the
  client behavior not yet modelled. Check in game: charge a standing bot straight on; it should ride from about 2.2 m before
  its place on both screens, the server's catch a frame ahead of the client's (the retail keys' own timeline).

## gap-trace-states

The TrackRay (`STUStatescriptStateTrackRay`) and RayCast (`STUStatescriptStateRayCast`) states cast at their begin
and every update (`nodes/trace.go`, after LeSqueed's vm-casc-parser commits d938bc6c and 7d778b76), through the body world's
`CastRay` and so the cast filter's category and entity stage (`driver.BodyWorld.castCategory`, `match.RayHitEntities`, the
rayfilter tables); a sphere's radius widens the bodies, the map's faces are met by the line. Written, tested offline, not
checked live. Open:
- HYPOTHESIS: only the hard points 0x01 and 0x12 are placed (the entity's eye); a TrackRay that starts or ends at any other
  warns and does not cast. Refuted by a graph whose ray must start at a bone. The start entity's orientation is not applied
  to the offset.
- The body world knows its own eye only (`BodyWorld.EyePosition`); an aim point of another entity is not placed (vm took the
  other bodies' eyes from the match).
- UNKNOWN: whether the entity the states publish (`m_out_Entity`, `m_out_HitEntity`) names a map object the cast met, as the
  grapple's hit writer does; here it names whatever `CastRay` met (a body or a map object), where vm published bodies
  only. Task: read the RayCast state's hit writer in the client.
- A RayCast's `m_type` is not read.
- A TrackTargets state's second output `m_out_CountOnly` (31 of the install's states, 19 with no list) is given the number its list
  holds whenever the list changes (`nodes.trackTargets.search`, after LeSqueed's vm-casc-parser commit 5e64802f). HYPOTHESIS: a
  count, not a flag (every graph reads it as "> 0" or against another count); refuted by a client variable frame that holds
  1 for a list of two.
- Whip Shot catch rows (0x1259, one real row per catch frame F: #431, #434, #1180, #1175, on far catches also i6n42/i6n38).
  MEASURED (live probe on, 2026-11-14, 6 catches): the client's own forward prediction catches in
  the server's frame with the server's centre (shape c = server's #431 to the float), so hit, catch frame and knock frame agree.
  The row is the client's rerun of F after chunk F-1: the chunk reader re-begins the frame's states in key order, so n11
  (state 7) ticks before the chase n23 (state 12); the rerun's scan takes its stored answer (no shape built); the
  chase copy (set by the owner payload) answers a read without stepping, and its tick then steps the whole frame at
  `count(#375)? 13: #681` = 13 m/s, so #431 bakes the previous frame's head less 0.21 m. #1180 (TrackRay n24) and so
  #1175 (n42) are mostly the chase's start #10534 in the rerun (INFERRED: the cast read #431's base); past 5 m n15 then takes
  the near branch (n43, n39) for a frame or two until chunk F. Not fixable by the server: #431 is read by nothing after the
  catch (n11, n23, n24 end there), and #1180 feeds n25's blast and n15's branch on the server. Same class as the #375
  first-hit rows.

## gap-fireball-cone

Closed. The direction's angles `STUConfigVarGetYawPitchFromFacingVec` are the client's evaluator (`expr.anglesOf`, after LeSqueed's
vm-casc-parser commit 91cb23aa), so the Fireball's TrackTargets (graph 0x1203 n58) evaluates its cone's yaw along the body's
travel (90 for a travel on +x with the aim on +z) and its radius 3. vm's bench test of the catch
(`ball_fireball_test.go`: a Training Bot 1.5 m ahead on the travel enters #375, takes n63's 50, on the ball's client
too, and flies 22 m/s along the travel and 5 up) passes in this tree, after two causes found by tracing it on vm-transition and
here tick by tick (Practice Range bench, no map):
- the ball form's mover lost the 18 m/s set on it within two commands (14.6, then 2.1): this tree skipped the ball state's
  component entry (`STUStatescriptStateMovementModOp_Base`, 0x1203 n1) and rolled on the walking body's values (run 5.5, ground deceleration 15); the
  entry now gives the mover its whole STUCharacterMoverComponent (`mover/component.go`, after LeSqueed's vm-casc-parser commit
  e94a48c6), and the ball's velocity and position are vm's to the bit over the test's 20 ticks;
- n58's filter condition `STUConfigVarArrayContains` (#468 holds the expression over the candidate, dynamic variable 8 =
  `runtime.CandidateParam`) answered nothing on the search's context, whose knowsEntities is false; it is evaluated on every
  world as in LeSqueed's vm-casc-parser commit b576bfbf.
Check in game: roll the ball at full speed into a standing bot; the bot should take 50 and fly along the travel.

## gap-rewind-health

The rewind (graph 0x1A) runs as after LeSqueed's vm-casc-parser commits 40475da8, 27999f25, fcd879dc and e2bde11a: the history
keeper STUStatescriptStateHistoryBuilder holds its handle in m_out_Handle from its begin and after its end (`nodes.historyKeeper`), samples its body's
pools every max(1/rate, 0.01) s into a ring of the client's size while its m_healthHistoryType is set, the rewinder STUStatescriptStateHistoryRewinder raises
the pools at its finished end to what the keeper kept over its seconds back (`rewind.OnEnd`, `combat.RestorePools`), and the
mover cuts the trail by those seconds at the hold's end (`mover.cutTrail`). Written, tested in a match scene
(`TestARewindRestoresTheHealthOfItsSeconds`), not checked live in this tree. Open, each a HYPOTHESIS of vm's:
- m_healthHistoryType is the health's mode (no client function of the keeper or the rewinder reads it:), and mode 3 gives the most of each kind over the seconds back, another mode the sample that far
  back. Refuted by a retail rewind after a heal and a hit within its seconds that ends at the lower health.
- A restore takes nothing (each kind only rises) and an aborted rewind restores nothing. Refuted by a rewind whose end lowers a
  pool, or an interrupted one that gives health back.
- The keeper samples only its own body's pools (`driver.BodyWorld.PoolsNow`); vm read any entity's through the match. No graph
  of the install points a keeper at another entity as far as vm's commit says; a keeper on a made entity keeps nothing.
Kind: a reading of the graph data with no client code behind it. Check in game: take a hit, rewind within 3 s; the health
should come back on both screens.

## gap-remote-effects

Every body the observers send keeps its Play-effect actions, and the other clients are told to play the ones they show by RM
items in the frame group of the chunk each first went in (`observers.Observers.Update`, `OthersSee`, `statescript.writeRM`),
after LeSqueed's vm-casc-parser commits 01b2eea7 and 76712d0a. Which effect shows on another client is read from the effect
file's components' viewer bytes (`props.EffectViewers`), carried in the graph data's effectViewers section (decoder 44;
MEASURED d44: 765 remote-synced Play-effect nodes, 706 of them a constant effect, 527 effects read; by effect 473 play for every
view, 84 for the owner's two views only, 56 for first person only, 55 for the world's views only, 23 have no component).
Open:
- HYPOTHESIS (vm's) that ViewOthers is the bit of a client whose own entity the body is not; refuted by a remote client that
  plays a first-person-only effect of another's body.
- An action whose m_force1PViewedTargets or m_forceLocalViewedTargets list could name the viewer's own entity is sent to every viewer (the lists are not
  evaluated per viewer), and so is one whose effect is not a constant or has no component.
Kind: an observation of client behavior (vm's), shown offline by `TestTheOtherClientIsToldToPlayTheRewindsEffects` and
`TestAnEnemysClientIsNotToldToPlayTheAttackersHitAndKillSounds`, not checked live in this tree. Check in game: a second client
watching a body that rewinds sees its world effects, and hears none of the attacker's hit sounds.
Two stale caches of this pass sit in local/cache: d42 and d43 hold an empty effectViewers section (the section was walked before
the graphs were in) and are read by no decoder version; d40 was stale before.

## gap-sight-points

The TrackTargets sight test (`query.visible`, CODE) casts, after the rays the search lists, to the candidate's own
points in the client's order (`query.seesPoints`, after LeSqueed's vm-casc-parser commit f10286ad): the hard points of
`m_lineOfSightExtraRayCastHardPoints`, the places of `m_lineOfSightExtraRayCastPoints`, the offsets of `m_lineOfSightExtraRayCastOffsets`, the centre hard point 0x01 unless listed, the base plus
`query.sight_low` of the height, the high hard point 0x1CD (else `query.sight_high` of the height), and with `m_lineOfSightExtraRayCasts` two
side rays; a hard point is the candidate's model's in its bind pose where it stands and faces (`match.searchWorld.HardPoint`,
package models over the graph data's skeletons of the bodies' and the made entities' models, decoder 46), where the ray went to
the nearest part of the body. Kind: two readings of that disagree, kept merged. This tree's reading tries the rays of
`m_secondaryLosChecks` first (with `m_requireSecondaryLosCheckSuccess`: they alone decide) and the point `m_lineOfSightOverrideEndPos` only under the flag `m_useLineOfSightOverrideEndPos`; vm's
models no `m_secondaryLosChecks` (it says those pairs replace every ray) and sends the low ray to `m_lineOfSightOverrideEndPos` whenever it is
set. HYPOTHESIS: the bind pose stands for the client's posed model (on the model component); the
bounds (unverified) are the feet, the height and the diameter. Task: read and the use of `m_useLineOfSightOverrideEndPos` in
 to settle the two readings; a recorded search whose target is seen only by its high hard point would show the
order. No session of this tree has checked it; the keys and the match package's long suite were not run for it.

## gap-room-hero-change-place

Closed for the place, open for the request. A hero changed in the spawn room on a living pawn is made where the pawn stands
(`match.controllerSpawn`: a living pawn's hero change keeps its place and facing unless the order names a vector, whatever spawn
point it names), after LeSqueed's vm-casc-parser commit 5a7f3bfb (controller.go ChangeHero, its `living` case); the test
`TestAHeroChangeInTheRoomKeepsThePawnsPlace` (Control on Ilios, one player a team, 2026-10-21) fails without it (the new body
0.5 m off, at the room's point). The pick reaches the StateHero through the mode: 0xC90 n50 -> n51 sends 0x685, the mode's 0x687
(n2, its point v8370) -> n143 -> n26 -> n204 -> n91 -> n3 (`!8849 && v940!= v12511 &&...`: a hero is pending) -> n5 -> n1 (v940 =
v12511) -> n95 -> n0, which reads `v17153? v17154: v8370`. MEASURED (vm-casc-parser's tree run in a scratch copy, 2026-10-21):
vm's place request (nodes/engine.go placeRequest, serviced in stateHero.apply) never services in vm's own run of its test (the
pawn's place, STUConfigVarGetEntityPosition of the pawn, is null in vm's controller world), so vm's room pick keeps the place by ChangeHero alone,
and the request's 0x687 (n218 -> n219) is never sent. Kind: a model left out. The place request STUStatescriptStateReloader (n220, role
place_request, begun by the entry n221 and on for the controller's life) has no model here: serviced at the hero change, as vm's
code would when the place is known, its 0x687 comes after v940 took the new hero, so n3 is false and its false side (n71 -> n4)
respawns the living pawn at v8370, a second body within the frame (the tag 0x4CE of n143 is only ever given by 0xCA n68's
ApplyTargetTags to an ability's user, so the false side is the normal one, not the difference). HYPOTHESIS for the retail order:
the engine services the request while the pick is pending (before n3 reads v940), which makes the StateHero read v17153 and
v17154; then the mode's 0x687 for the same pick would find no pending hero and respawn the pawn, unless n50 sends no 0x685 for a
living pawn in its room (its condition `canUse(v12511) && (!settings.8847 || 8849 || 23689)`, 8849 and 23689 not read). Task:
find in the client what services the request (its begin appends it to the world's list, 5a7f3bfb's
reading; the reader of that list is not found) and whether n50 is false for a living pawn in its room; refuted by a recorded room
pick whose client sees two creates.
The respawn in place (m_isResurrection) and an order naming an entity that is no spawn point are modelled (`match/spawnflow.go`, after the
same commit).

## gap-climb-2222

Live session 2026-10-14 22:22 (client logs/rec/client-game1-20261014-222217.owrec, server
logs/rec/server-LeSqueed-20261014-222245.owrec), read on vm-transition: "Hanzo's Lunge and Genji's double jump felt off".
The jumps themselves agreed (graph 0x157 n3 -> n2 STUStatescriptActionMovementMod at 15625, 15932, 16087, 17077; the Lunges of 0x10C n82 at
17699, 18033); what differed was where the body was after the wall climbs.
- Fixed (kind: a wall search's measure read wrong; CODE): the fan in (the loop at, behind the junk
  code at, read past its control flow) casts and reads the hit's point, normal and
  fraction. The gap the pull closes is the nearest |centre - point|^2 to the sweep's contact on the wall, and a hit
  counts within the near reach by its fraction (mover climbCast). With the sphere's centre stop as the point (the first
  cast on a wall, 0.95 of the radius, 0.3 s after the climb's begin) the gap fell from 0.55 m to 0.07 m at 15558, the pull
  stopped and the body drifted 0.25 m off the client's; vm's replay of 15500..16000 keeps within 4 mm with it.
- Fixed (kind: a client rule not read; CODE): the climb's cap splits the velocity along the mover's up (+176), not
  the wall's normal: it holds the horizontal speed to the top speed in its direction or to the plane speed before
  the tick, and keeps the vertical speed (mover climbCap). The cap along the normal took 1.9 m/s off the speed across the
  wall and 0.4 m/s off the vertical one at 17730, and the body stepped onto the ledge top nine frames early; vm's replay of
  17402..17900 keeps within 1.2 cm with it. The client's mover flag 0x20 from the first climb press to the death is never set
  by the server; both climbs agree without it.
- Ported onto this tree after LeSqueed's vm-casc-parser commits fb319c74 and b0b972fe, without vm's replay fixtures.
Open:
- The double jump's armed state (0x157 st1, the Wait n0 of 0.1 s) came back without its Wait on the client at 15718, 15904
  and 16088: the client's rollback re-run feeds only the commands' button edges to the graphs (through
  /), with no tick of the states and no step of the mover, so a landing and a takeoff after the confirmed
  frame never reach the switch on #417. Kind: a client mechanism, not a server rule; the rollback bit policy is the
  server's only lever (decided 2026-10-18). Check in the game: hop on landing with the double-jump kit; a double jump in the
  air right after a hop must still work.

## gap-hero-select-messages

The hero select's messages and the pawn field, after LeSqueed's vm-casc-parser commit 488cc6c1. Kind: readings from the uses,
each a HYPOTHESIS. Frame: the bench's controller (Control on Ilios, 2026-10-21).
- The pawn field STUConfigVarGetEntityCurrentPossessable (0xC90 n175's `.#232`, about 80 nodes of the hero graphs; `expr` configvar.go): CODE client
  resolves m_controllerEntity to an entity and returns the handle in its field (vm's reading); answered as the pawn of a player's
  entity (PawnClass's relation), from how the graphs use it (0x215 n78, 0x1127, 0x1158, 0x215, 0xCA5). Not established: what
  that field holds for an entity that is no player's (answered as PawnClass answers: the null entity, or a body standing for
  its own player), and what entity variable 232 of a pawn is (no graph writes it). Refuted by a client whose answer for a
  player's entity is not its body. Test: `driver.TestThePawnFieldIsThePawnOfAPlayersEntity`.
- The screen's hero-less pick (1361 with an empty list at 0x5D) and the pointer leaving reach the graph as the unset hero
  (`match.unsetEmptyPick`); a message that carries no 0x5D leaves the variable as it is (the entry binding, CODE), where
  vm writes the unset hero for it too. The bytes of a retail empty pick were not read: refuted by a capture whose take-back
  carries no list. The pointer's messages (1370, 1373, 142E) are bounded at 60 a second (`match.hoverBurst`).
- Already on this line from earlier ports, checked against 488cc6c1: the pawn valid while the player has its body (the
  controller's EntityValid through FilterFacts), the predicted hitscan's entity confirmed (`combat.FiredHitscan`), the landing
  specs, the failed body script rebuilt, the Practice Range's room from the install, and the null evaluators the commit names.
  Not taken: its termination harness (a broad suite) and its goldens.
- A refused pick (288B n200, 1399 to the owner) now goes to the owner's client as an RM item of the controller
  (`runtime.Component.OwnClient`, docs/CUSTOM-GAMES.md "Hero settings"). Open: That the tester's freeze (a pick of a hero
  set off in a custom game, 2026-11-25) was the lock that 1399 clears is INFERRED: no log was given. Check it in game: set a
  hero off, pick it, lock in, and look for the screen to stay usable. That the owner's client runs a controller's RM item
  as it runs a body's is INFERRED. The client greys a hero out and sends no 1361 for it (288B n241, the list item's
  0x63AB) by IsHeroPlayable, CanUseHero (console twin, pair medium) -> over 20300's
  setup. Two differences from the server were found and fixed (docs/CUSTOM-GAMES.md "Hero settings"): a free-for-all's
  setup had no roster, and the server read the roster before the filter list, where the client reads it after. If the
  tester played a free-for-all, the first difference explains why his client sent the pick: not known. Checked and equal:
  the team ids 0, 1 and 4 (the filter bits), the u16 hero indexes (is an array with no fixed size), team
  swap and a late join (20300 holds both teams). The rebuild runs only when component 114's ruleset differs from
  and the match sends both the same (gameModeCreate), so it does not run. A room's settings cannot change
  in a running match (gamehost has no call for it). Not checked: the client's room entry for a free-for-all mode (INFERRED
  to hold its one team first). The hand-written controller (no mode graph or a failed controller graph) now refuses a
  pick the roster leaves out (`Match.GameMessage`) and sends a new controller frame. The frame has no RM item, so it is
  INFERRED to lift the lock (#17598). Not refused: the admin `.hero` outside a spawn room (`Match.SwitchHero`). The
  owner's client now gets the 16 client-only messages with a remote index of the controllers' graphs: none is client-only
  or reached from a client-only entry. That the client does not also run them itself is INFERRED.

## gap-mover-jumped-frame

Over a command whose frame jumped and whose frames between the mover did not run (`mover.Step`: the command follows the last
one run, or the gap is longer than the fill), the mods and velocity entries given for the frame after the last tick start at
the jumped command's tick, their windows moved with them (`tick.go` startAtTick, after LeSqueed's vm-casc-parser commit
52ef4804). MEASURED on the 2026-10-18 20:42 session (the client's frames 7612 -> 7617): a pulsed fall mod (vertical speed set
to -98, the air control off, given for the script's frame + 1 to + 2, CODE) acted in the
client's tick of 7617. UNKNOWN: how the client's frame bounds meet its jumped tick; the lead is its command frame list,
renumbered from the jumped frame at. Kind: a measured behaviour with its code unread; refuted by a recording
in which a mod given for the frame after a hitch does not act in the jumped tick. Not settled either: the server still runs the
frames of a gap of at most twice the repeat whose command does not follow the last one run, where vm-transition's mover runs
none (its reading: none of 131 gaps in seven sessions has its frames in the client's file).

## gap-unverified-readings

The rules and values below are not settled by the client, its recorded data or a run; each is marked
"unverified", "a guess" or "an assumption" where the code holds it (`git grep -n -i -E "unverified|guess|assum"` lists
them), and runs of the game (P6) would test them. By area:
- Combat (`internal/game/combat`): the damage falloff (full damage to its start, the floor from its end, a
  straight line between) and the splash's scaling from ring to ring; armour (5 less a hit, at most half, OW1's rule);
  damage taken from shields, then armour, then health, and healing in the other order (the damage order is stated by
  the developers, not confirmed in this build: their patch notes of January and February 2019 put the unrecoverable
  pools, shields, armour, health, before the recoverable ones; this build's data and client name no order, the pool
  flags m_recoverable and m_actAsUnrecoverable being only the axis the notes turn on, and whether the build is from
  before or after that patch is not established; `Vitals.Damage`); bodies as capsules from the feet
  to the mover's height, a hit at or above the eye less a head depth counting as critical; the 25001 flag bits (bit 0
  critical, bit 1 killing); the aim taken from the eye; the training bot's hit height and head centre; positions between
  two ticks on a straight line, kept about a second; the range of a hitscan shot whose volley names none; a
  rocket's splash reaching the body's capsule; the attacker credited from 01CF's graph data;
  a dead pool sent as id 0; a training bot's 3 s on the ground; the assist window and its damage threshold; the pools a
  ModifyHealth state reaches are its three flags m_affectsHealth / m_affectsArmor / m_affectsShields (DATA, `statePools`),
  and a flag left out beside one written counts as not set (INFERRED from 0x0033 and 0x0E62, whose amount is the owner's
  shield level).
- Projectiles (`internal/game/projectiles`): the frames ahead a turn's state is stamped; the frames after a rocket ends
  before its release; the Biotic Field's heal as 35 a player each second, its centre, and where its canister falls on
  the other clients' screens; that a shot starts its record, and that the client plays a shot from a record with no ids.
- Movement and contacts (`mover`, `contacts`, `collision`, `correction`): whether the client lets a jump pressed within a few ticks of walking off an edge count as the first jump (the mover has no such rule; the double jump is the graph's);
  the ground rays; the order the map's shapes are made in, and of the tree's proxies (each decides only between hits at
  equal distances); the shapes' margin, uniform scale and the boxes of rotated props; the character's side of a contact
  with a capsule; corrections on stairs and slopes; a rewind's extra frames (fitted to the keys).
- The statescript runtime (`script/...`, `statescript`, `query`), fields read from how the graphs use them: the targets'
  searches and filters (the aim's eye, yaw, pitch, forward, facing and ground classes, an entity's master), an ability's
  buffered start and the rules for a dead owner (read in the alternate-platform build), ray casts, motions, the pulses a presentation
  sends, speech, sprays, a stack's guard, a wait of server frames counted in command frames, an entity's scale as 1.0,
  the configuration variables' containers, the climbing heroes' variables, the view direction of a dash; a state with
  no known layout sent as none, and times relative to a frame the client does not have.
- A new body's frames before its create's acknowledgement (`script/driver` beforeCreate, `statescript` parts.go SentIn): that
  the client drops a statescript chunk for an entity it does not have and still acknowledges the datagram, and that it
  stamps a chunk sent in parts with the packet frame of one of its parts (the stream takes the newest).
- Made entities and pools (`entities`, `world`): how long a dead entity stays and an unowned one lives; the pools' ids in
  the order 0033 begins them, a byte no reader of the client was found for, and the field component 72 takes.
- Heroes: D.Va's flight constants (12.1 m/s, 3 s, 40 m/s^2, measured on the 1.74 client) and the states that turn it
  on (graph 0x47E, states 8 and 9); the On Fire meter's threshold and fall (gap-on-fire); the health packs' numbers.
- Match, bots and stats (`match`, `bots`, `stats`): how a bot's walk takes its AI's point and where it stops (the AI's own
  graphs say when it walks, where to and when it shoots, gap-training-bots); a shooter's
  shot's kept share of its gun's offset (bots.gun_kept); a made entity's size as a target (the reach of its model's static shapes
  as an upright capsule, `match.madeSize`, after LeSqueed's vm-casc-parser commit 3f81ba07; HYPOTHESIS: the client's target size); whether a client without the body fails on a
  comms send; the medals as server rules and their ties.
- Comms (`comms`): the voice lines' rules, the loadout component's layout, the possessor taken first.
- Elsewhere: a click's aim with the yaw first, the wheel's slots (up, right, down, left), and the pawn's size as a target
  in the key replay.

## gap-answer-keys

The 332 recorded hero keys are the strongest data from the client that any source holds, with limits that bound what
they can show: the client was playing on one of the sources' own servers, not on the original service; the lines
for held buttons were decoded by that server (and some filled from the client's own log, which the files do not
mark), and four line kinds are that server's output; an `O` line (a variable of an instance's own store) does not say
which instance owns it, and 217 keys repeat a graph; commands and ticks are taken to share one numbering, which the
files do not state; and no key records aim, movement, other entities or the data version. What they can judge is the
client's own states following its own button presses (DESIGN.md, P7). Of Gibraltar's 384 runs whose client logs hold
the key reader's lines, 332 gave the keys, 12 of them runs with two clients in one server log, each key made from the
lines of its own client's connection; 36 were refused by its key maker's own checks, 15 had no server log and so no
command stream (13 of them hold the second clients of those twelve runs, whose lines the same split would give), and
one stopped the key maker with an error. In 110 keys the runtime begins states the client did not,
1,420 states and 770 instances: in 88 the hero root 0x4B has its switches st12 and st13 (a filter on the hero's own
body) begun and none of the seven states they start (st4, 6, 7, 8, 9, 11, 21), nor the graphs 0x1D8, 0x2CF, 0x5AC,
0x5AD, 0xB3B, 0xBA4 and 0xF82, which is how a switch decided false looks (the recording server answering them false is
SAID, not shown by the keys, which carry no build); in 22 0x4B holds only st3, st33 and st34, 21 of them with no S line
(the recording server's runtime did not start) and key-023b-45 with one (S 2408, K 2427), not accounted for.

## gap-match-rules

The mode's own graph runs on the mode entity, in every mode whose record names one (the Practice Range's 0x13C0 included, gap-modes), and
decides the stages of a match and its end (gap-match-end), and the map's objects that take their orders from it run with
it, hosted by the match: every placeable that has a statescript (spawn walls, doors, spawn rooms, the payload and its route, the
control points, lifts, the phase ends, volumes and markers, the objects that play effects); the static objects are created with it
(DESIGN.md, "Map objects and the mode script"). Each hosted object is created for every client, the ones with no model too (phase
ends, volumes, markers, waypoints): the phase ends' owner variable is the one settled need (`shared_owner_vars`), and the others are
a HYPOTHESIS that the clients read them, refuted by a Control or attack match in which no client graph reads their variables or
tags, or by a datagram that no longer holds the creates. A hosted object whose model has hulls is a solid; the ones that were not
before (the animated fields 0x1BE5, and 0x1143, 0x4BA and 0xD8E on the install's maps) are now, and their Set Invisible state takes
them out of the way (HYPOTHESIS that this is what Set Invisible does to the collision; refuted by a body that stops against one in
that state, or walks through one that stands). Written, not checked live. The Practice Range runs its mode graph 0x13C0 too (the Practice Range
paragraph of gap-modes): its 22 objects run (four health packs, the two hero pads, graphs 0x265F and 0x26F8, the three doors, six barriers, six volumes
and the spawn room) and its four platforms are created; the C++ server created 26 entities, `practice-range.md`. The graph runs in every
match whose mode's record names one, with no setting, and what of it reaches the players (the mode entity's frames, the controller's
graph and the messages to their scripts) reaches them in every such match but the Practice Range. The map objects' port kept a Control
round's spawn points and the mode's order to a body to come back (0x5D1) by hand (`match/rounds.go`); it went with the switches
(HYPOTHESIS that no hero bot is told 0x5D1: Control's list of bodies, STUConfigVarGameParticipantsBodyList, holds the players' only; refuted by a bot told it at
a round's end), and the graph's own chain brings a body back (0x5D1 -> body graph 0x1CB -> 0x685 -> 0xC8F -> 0x687 -> controller 0xC90 Respawn, `controllerRespawn`). The health
packs of a mode whose graph says it has none go with the mode's start: Elimination (0xD0B pos 233), Freezethaw (0x1A59 pos 219),
Yeti Hunter (0x112A pos 114) and the snowball modes (0xCE4 pos 220, 0x2250 pos 4) hold the mode entity's 0x25C0 at 1, and the pack's
graph 0x46, under the ruleset's Spawn Health Packs "Determined By Mode" (0x25BD, the default; pos 32 and 33), reads it (pos 35) and
destroys its pad (pos 34), so the clients are sent none (7 of the maps it plays); the C++ server
saw the same packs not made (its deathmatch.md 13.6). Written, not checked live. What is open,
and what is known of it:
- **A placed body turns its owner's view.** The client keeps its own view angles across a new body (component 59; the
  create's rotation and the possession do not change them), so a body the controller's StateHero or Respawn places
  (`switchHeroAt` with a place) is sent 25009 with its entity and the rotation of its facing (`select.go` viewTurn; CODE address
   sets the view through when the entity is the followed one, else keeps it by entity). Without it, on Ilios
  in Control (session 2026-10-20 16:41, match 0371), the heroes came at their points facing 65 and 157 degrees with the views
  where the players had looked. HYPOTHESIS that the quaternion is the yaw's turn about the vertical with the view level; refuted
  by a spawn that faces another way than its point or looks up or down. A body that combat's own timer or a pick in place makes
  is not turned (the old body's facing, or a first body's create, as before).
- **The first phase's spawn points are read from the mode graph.** A body the match makes itself (before the controller's
  graph runs, combat's own respawn, a hero bot) stands at the n-th point of its team that the mode's spawn manager would find in
  the first phase (`match.installMaps.TeamSpawns`, `modescript.FirstSpawns`): the map's standing points that carry the tag the
  mode graph writes first into `mode.spawn_tags` at the team's index and the spawn manager's all-of tags
  (`spawn_manager.all_tags`, given by the state that plays 0xC8F). The spawn table that said it (`data/game_maps_174.json`) is
  gone, and with it its names, modes and entry lists (the client's map list, the headers' event names and flag W instead).
  The ball mode 0x20 writes no spawn tag: its graph 0x1005 (named by 0xF9D) fills the manager's candidate lists itself
  (`spawn_manager.candidates`, `modescript.CandidateSearches`), adding for each player of team 0 the point of one slot tag
  (0x42E to 0x433, drawn from a list by the team's player count, n16) and tag 0x310 (n15), and for team 1 of 0x341 (n20).
  MEASURED (d38), against that table's first-objective rooms on its 95 maps in their first listed mode: equal on 84 (the eight
  ball maps among them); the six Control maps of mode 0x17 keep one round's rooms (0x310, 0x341) of the table's three; on five PvE and menu maps the install gives points the table had none of (team 0 on 0x6C9, 0x6FE and 0x79F, both
  teams on 0xB56) or more (team 1 on 0xAFE: 22 of the table's 18).
  The 139 points whose team the table and the install gave apart are settled for the tag: the spawn manager's FindEntities
  (0xC8F n1, n2) has only tag lists, and its test is tags alone (CODE: any of, all of, none of), so a point's
  STUECSpawnInstanceData teams do not pick it. Of the 139, the 80 the table gave a team carry the tag the mode gives that team (0x341,
  team 1's: 68, the Tutorial's and 48 of the ball maps among them, which the install lists for team 0; 0x310, team 0's: the
  six of Ecopoint: Antarctica 0x70D, listed for team 1; 0x30D, the second phase's defenders': six of Route 66, listed for none),
  and the 59 it gave none carry no tag of a first phase (0x34A and 0x34B, the snowball graph's later writes; 0xA16 and 0xA6D;
  0x5F1 with Havana's 0x693).
  HYPOTHESIS, refuted by a recording whose first bodies stand at points of another tag:
  - the first write the walk from the graph's plain entries meets (breadth first, plugs by field path) is the first phase's: the
    switch's first case first (0xD76 n18 case 0: n17 0x310, n16 0x341), and Control's first round n92/n93 (0x310, 0x341), whose
    round the graph draws at random (0xEC2 pos 105, 107 and 269);
  - the attack graph's writes (0xF4A n94, n132: the current phase end's 0x2935 or 0x2936 by the attacking team) are evaluated
    with the attacking team n103 writes and the phase end that carries phase 0 (`mode.phase` 0 or not set: one on each
    attack map);
  - a team mode whose graphs neither write a spawn tag nor add to the candidate lists takes the points whose STUECSpawnInstanceData lists
    one team; no hosted mode of the install is one (0x59 is a free-for-all, 0x43 loads by its own script);
  - the ball modes' candidates are every point of the team's tag, the slot tags (0x1005's any-of) left out: each such point
    carries one, and which slot a player gets is the graph's random draw.
  The entry's placeables are the install's: every placeable whose definition has flag W (a component of type 58 or 94, which
  the map load's functor puts on the loading's pending list) and whose identifier the mode lists or that has none
  equal to the table's lists on all 95 maps and 324 per-mode lists. keeps an entry also when a second list
  holds its identifier (`[v16+176]`, not read): HYPOTHESIS that no mode needs it, refuted by a mode whose loading waits for an
  identified placeable the mode does not list. Maps that the client's list and their headers name alike (King's Row 0x6FE,
  Rialto 0x79F, Havana 0xAFE, Busan 0xA14, Route 66 0xA84, the Kanezaka and Malevento lobbies, where the table had labels of
  its own) are told apart by the install (`GameMaps.nameMaps`): the one the list plays in the most modes, the lowest GUID of
  those, keeps the name, each other takes the label of its header's `m_mapName` ("King's Row (Archives)", "Route 66
  (Canyon_Lobby_Final)"), and a label still shared takes the short id ("Kanezaka (Lobby 0xDBC)"); no two maps the install holds share
  a name. The event names are the game's sources' words ("Archives"), not the events' ("Uprising").
- **No run of the game.** Nothing of the mode script, the objects, the carriers, the breakable props or the kill
  volumes has been seen in a run of OpenWatch. The source's notes report runs of its own server (MAP-OBJECTS.md, "What a
  run of the game has shown": Volskaya's walls, doors, HUD and dashes, the shots at the objects, the carriers) and say
  what no run of it had shown: the doors of Dorado, of a Control map and of the Practice Range, and the kill volumes.
  The rest is tests on the server alone: the assemble countdown; the first point of fifteen Assault and Hybrid maps
  taken, the cart of eleven Escort and Hybrid maps pushed and a round of six Control maps played, each by a
  hero the test puts on the objective (`match/mode_test.go`); and, with shapes and tables the tests make where the game
  has models, a body and a ray stopped by a wall, a hero carried round a bend, the world-frame flag and the parent in a
  hero's own records, a prop broken, a door shut and opened, a kill volume, and four maps played with every object
  solid (`match/solids_*_test.go`, `objects_*_test.go`).
- **The payload's escort bar.** The cart's movement state writes the bar's inputs (the route's phase ends as marks in
  `CheckpointDistances` 0x1D9E, the distance in `Distance` 0x1DF), as the C++ server's `path_marks` rule did, which that server
  settled live (payload.md 23.6). Written, not checked live in OpenWatch: the end-to-end `payload_bar` rule reads both from the
  clients' chunks of an Escort run with the cart moving; the bar drawn on a screen was not seen. The live bar of 2026-10-17 (no
  mark, a marker that never moved) is what the rule fails on without it.
- **Which modes.** A match runs the graph its own mode's record names in the install's data (`graph.Store.Mode`), never
  another mode's, and there is no list of the graphs the server runs: gap-modes has them mode by mode, with what is known
  to go wrong in the graphs that the map objects' port did not run.
- **The end of a match.** A match that its mode graph ends is over for the server too, and its players' games go back
  to the menu (gap-match-end). In Assault, Escort and Hybrid the attackers' objectives follow one another, each adding
  its seconds to the clock, and the last one ends the match (gap-modes). Not compared with the retail game: the
  objectives after the first, the end of a match by its rules, overtime, a second team's round, the Hybrid's unlock,
  the payload's contest by the defenders and the score's HUD.
- **Doors.** A door is shut for the bodies of both teams and for the shots until its graph's collision animation moves its hulls. In
  Assault and Escort the mode opens the attackers' spawn doors when the match stage begins (Hanamura 2 of 4, Dorado 4
  of 10), and on Escort and Hybrid maps the gates on the payload's route open and shut with it. On Control the mode
  opens the doors of the round's place for both teams when the round begins and shuts them at its end, on all six
  maps. The hulls are the pose of the clip the door's graph last played on its collision (`STUStatescriptStateScriptedPathdataInvalidate`), read from
  the install at run time: the panel door 0x20B2 begins to move them 1 s after the order (the graph's wait is the
  open delay plus the panels' seconds less the variable 0x1B7F, HYPOTHESIS that this is a one second lead, refuted by a
  recording that shows a pawn blocked or freed at another time) and takes its clip's 2 s, a hero's capsule passing about
  0.8 s into it; the clips of other doors last 0.33 s to 15 s, so the same order frees the doorway at other times (the
  gates of the Control maps, 0x1D0D and 0x1D0E, swing about a hinge in a third of a second).
  Not shown in the game: that the client's hulls follow the clip frame by frame (the gate of Eichenwalde, whose rubble
  rose and collided in session 15 of the C++ server, is the evidence for it), that the first push of a door's closing
  alias plays the clip from its start (the hulls begin 2 s apart and close; unseen, nobody is at a door then), what the
  state does that has a condition and no alias (0xF65, 0x1A25, 0x1CB7: the hulls are left as they are), and the 14 s
  clip of the doors 0x20E4 and 0x16B8, which moves its hulls 12 m between two frames 8.27 s in and is blended over a sample
  step, 0.32 s, by the baked samples. The shot-candidate word of a door is cleared when its hulls first leave the place
  it stands shut in and set when they are back (HYPOTHESIS that the client's trace tests a door where it stands shut
  until then, refuted by a shot the client stops, or lets through, at a door part way open).
- **A Control round.** A match of Control goes through its rounds on all six maps: the doors and
  spawn rooms of the round's place, the point unlocked, taken and held, the bodies called back, the next place. The spawn
  points of a round are the spawn manager's pick (graph 0xC8F) among the points of the team's tag of the round's place. A body
  the mode calls back at a round's end (message 0x5D1) is put back by the graph's chain (written, not checked live; HYPOTHESIS:
  the graph that takes the order ends in a class that is not modelled), and keeps its
  ultimate's charge as a respawn does. And the team barriers of a spawn room stand, but by a walk at knee and chest
  height a team gets into the other's room on one place of Lijiang Tower, Ilios and Nepal. In the attack modes the
  attackers still come at their first spawn points after a point is taken (the same missing table).
- **Parts of the graphs that do not run.** The node classes without a model and the config vars the server cannot
  compute are named in the server's log, once each, under `mode graph` and `map object graphs` with the graphs'
  numbers. None stops a round on the maps played in the tests.
- **Carriers.** A hero standing on an object that carries is taken along with it, walking and jumping, and a
  statescript's move of that body (a dash, a teleport) goes its whole way: the body keeps its parent through the move,
  and the parent ends as it does after a step off. That the client keeps the link through such a move is inferred from
  the notes the port rests on, not yet verified in client runs (MAP-OBJECTS.md). A path follower's distance is worked out in
  float32 from the server's start, as those notes give the client's function: after a day up a platform's place has
  steps of centimetres, the same ones for the body that rides it. What would take them away is a clock that starts with
  the match.
- **Standing objects' records.** The record of an object that only stands (a door, a hologram, a static object) goes
  to a client in every frame of the first second it has the object and then once a second in its turn, and yields its
  place in a frame that is full; the cart and the lifts keep theirs in every frame. The turn of a second is INFERRED
  from the resting training bots, whose bodies have the same movement component: it is not seen in the game for a door.
- **A graph that faults.** A map object whose graph panics is logged once and dropped as one the rules turned off: gone
  on the server and destroyed on the clients, so a door or a wall that faulted stands open, and a cart or a lift is
  gone. A mode graph that panics is dropped with the walls and doors that took its orders, and the assemble stage ends
  by its countdown (every player's controller stops too and the hand-written spawn takes over: a pick the graph held is made at the player's spawn point, a body that died waiting for the graph's respawn gets combat's timer; written, not checked live); the clients keep the mode entity's last statescript, so their HUD stays at that stage, and a
  player who joins afterwards is sent no statescript for the mode entity at all (neither the graph's nor the static
  frame of a match without one). That the client lets bodies through where a destroyed door stood is INFERRED from the
  pads, which go that way.
- **The breakable field** goes by repetition: sixteen frames a change, and again when a game reports its map loaded
  and with the world's state. A client that loses every one of those frames is not told of the prop.
- **A match with no mode graph** (a mode whose record names none) runs no objects that take the mode's orders and no static
  objects, and counts its fixed 30 s. It is not the match as it was before the port: the breakable props are solids that
  break, the kill volumes kill, every corrected hero's own records carry the world-frame flag and the mover's in-air
  ground preference is on (DESIGN.md). The Practice Range, which has no kill volume, has the others:
  its 43 props that the server breaks are solids of the match where the game is installed, and a rule of its own for
  its out-of-bounds floors (below).
- **Guesses in what was ported** (HYPOTHESIS in the code, or called a guess in the source's notes; MAP-OBJECTS.md):
  that a kill volume kills at any amount but 0, at the feet; the Practice Range's out-of-bounds floor rule (a hero on a
  not-walkable clip-only surface dies; written and tested offline on the installed collision, not checked live: the first
  version, which asked for a standing body, never fired in the 2026-10-15 session), and a 100 m safety floor under every
  map's lowest triangle; that a player who lands in or under one of the map's out-of-world solids, or falls 18 m past its top, dies (the spectator camera's floors, the boxes of mask
  `0x0002` alone under the drops of 61 maps, `collision.Solids`; written for the live session of 2026-10-16, where a hero fell
  through King's Row's slab at y -11.2 alive while the game kills much higher; not checked live); that a body whose capsule middle is under the map record's barred height dies (`Match.underBarredHeight`, s150: the 002
  asset's, under which the client's query bars every point as it bars a damage area; it replaced the fall-distance
  rule `fellTooFar`, which no data held; no spawn and no walkable floor joined to the spawns of any hosted map lies under it); refuted
  by a retail body standing alive under its map's height; written, not checked live; that a door's variable 8869 set means open (the mode's order; the hulls follow the clip); that a prop with several damage zones breaks by its first;
  the heading of a path follower that turns along its route; that a lift's route is put back to its start before each
  ride; and the mover's in-air ground preference, which the client's probe was not read to have and which no test
  needs.
- **A hero change of a living body keeps its place and facing** (`switchHeroAt`; for a player whose controller does not run from its
  graph, as the Practice Range's): the pick, the lobby's hero command and a skin
  change make the new body where the old one stands, as the spawn room's change did in the C++ server (settings_status.tsv
  `hero_change_in_place`, settled session 5); the spawn point is for a first body and for a dead one's respawn. For a graph
  player the lobby's hero command is the hero select's pick (`Match.SwitchHero`: game message 1361 to the controller), so the
  graph's StateHero makes the body where the graph names, the spawn room's point (live 2026-10-17 07:47, the pick: `controller
  asks for Reaper at` the room's point), not the old body's place; written, not checked live (the command made its own body
  and the graph put the old pick back at once, live 2026-10-17 07:47). Written and
  tested offline, not checked live: the 2026-10-15 Practice Range session showed the old behaviour (every change sent the hero
  back to the spawn). The start music playing again after a change is not the server's: the music graphs (the mode's music
  0x1B47, the hero HUD's music player 0x1E5) are never sent by the server in that session's log, so the client plays them
  itself, HYPOTHESIS: its HUD graph starts again on the new body entity, which retail also creates (OW2 traffic); what would
  refute it is a retail recording of a hero change where the body entity stays.
- **A hero change only in a spawn room of the team** (`Match.inSpawnRoom`): component 74's field 6, the byte the client's
  hero select asks before it opens the screen or takes a pick (STUConfigVarGetHeroSelectCanSelectHero; 288B n187, n200; byte 1 opens it and 0
  refuses it, C++ sessions 5 and 12), is sent to the player's own client from the rooms' volumes: set while the living body
  stands in a spawn room of its team (the room's own 0x6F1, which the mode gives it with 0x724, else its spawn points' team:
  the Practice Range's room counts) that the mode holds live (0x724, so a forward room counts from its phase), before the first
  body and while dead; for a living body of a team the mode gives no room (the three missions) it is what the controller's
  hero select state allows (`controllerAllowsSelect`: STUStatescriptStateHeroSelect m_allowHeroSelect, kept at by PC
  which no client code reads back: INFERRED, the server's mirror of it into m_heroSelectCanSelectHero; 0xC90 n6
  #8419, 1 while 0x68A is held, which the missions' controllers 0x0D2A / 0x0F44 / 0x194E n1 hold only while the owner has no
  pawn), and 0 on a hand-written controller; sent again as a component 74 update when it changes. The Practice
  Range's hand-written controller refuses a pick and the opening of the screen of a living body outside, and sends nothing (the
  graph's n217 tells itself 0x13EF there, HYPOTHESIS a notice). HYPOTHESIS: that
  the game's byte is the volume's; refuted by a live hero change refused inside a live room of the team, or offered outside
  every one. Two parts are not modelled. Where the mode gives the team a room the controller's graph is still answered 1
  (`controllerFacts.InSpawnRoom`), so it takes a pick anywhere if a client sends one (a living body of a team with no room,
  the missions, is answered `controllerAllowsSelect` as its client is, so there a pick after the spawn is refused): its
  spawn request rides on the byte (0xC90 pos 263, 259, 256: 0x685 when in a
  room with a pick and no living pawn), and with the real byte a death outside a room respawned at once when the byte rose
  (offline, the yard: 0x685, 0x687 and the body in under 0.1 s) or never when it did not (two players); what holds the game's
  request back until the respawn is due is not known (the 0x56E1 wait of the 0x687 entry, 0x842 at a death: not read). The
  byte read from the room's message to the body (0x723, the C++ server's mode_room_says) falls for up to one scan at every new
  body, and the controller's graph answered each rise with a respawn, a new body every two frames (offline, the yard). Written
  and tested offline, not checked live.
- The objectives pay the On Fire meter by their graphs' stat events (gap-on-fire); the board's and the career's Objective
  Time and Objective Kills are the time on a point or by a payload and the eliminations made there (gap-career-stats); not
  checked live.

## gap-team-choice

A player chooses the side it plays in the modes with an attacking and a defending team (`internal/game/match/teams.go`;
`.team attack|defend|none` in chat, `openwatch admin team ACCOUNT attack|defend|none`, act `team.set`; DESIGN.md, "The
local admin surface"). Attack is the team the mode's entity names in its variable 0x2A2B now (0xF4A n92 makes it team 1 at
the script's start, so a lone player, whom the matchmaker puts on team 0, always defended: live 2026-10-16 21:07, King's
Row), defend the one in 0x2A2C (DefendingTeam); a mode whose entity names none (Control, deathmatch, the Practice Range) has
no sides and refuses. The choice is kept in the account's profile (`side`) and taken by its next matches once their mode
names its sides (during the teams' assembly, before the first body: the mode graph starts with the first world entry,
after that player's first game struct went out), and in the running match at once: the player's filter word (component
26) to every client that has its entity, every living training bot's word to the player's own client (a bot's ally bit is
per viewer and goes out in its create, so without it the client kept the old allies while the server's mover and filters took
the new ones: the first point of Logo2K's review of #36), the boards and the game struct again, and a living hero is told the
mode's come-back (0x5D1), so the game's own chain brings it back in the new team's spawn room (0x5D1 -> 0x1CB -> 0x685 ->
0xC8F -> 0x687 -> the controller's Respawn); without a controller on its graph, a new body at the new team's spawn point.
The end-to-end sides run shows it offline: the client's entity, its 20301 and its bodies on the chosen team each time, each
body nearest to a spawn point of that team, back within a tenth of a second. Written, not checked live. Open:

- Whether hero select's and Tab's team lists follow a 20301 sent in the middle of a match. The client's handler
  hands it to, which replaces the world's game struct and sends the game message 0x741, which no graph of the
  install takes: HYPOTHESIS that a UI listener redraws the lists from it; refuted by a live session where they keep the
  player on the old team.
- Whether the objective HUD says ATTACK after the change: 0x1FEB's Stack n25 computes the local team (0x59D8) and n23
  compares it with 0x2A2B; HYPOTHESIS that the Stack follows the entity's new filter word while its state runs; refuted by
  DEFEND staying after `.team attack`.
- Whether retail's own team change (a custom game's) brings a living hero back this way: not measured (HYPOTHESIS, from
  the mode's own use of 0x5D1 at a round's change; refuted by a retail recording where the moved hero dies or goes to hero
  select).
- A mode whose record names another controller or body graph for each team (0x18: controller 0x13C1 for team 0, 0xC90
  for team 1) keeps the controller the player started with. No mode with sides is one: the attack modes and Skirmish
  name 0xC90 and 0xC8E for both teams (the graph cache's mode records).
- The player's own hero bots (`.bot`) stay on their team: after a change they may be allies.
- No run takes a team change with training bots in the match, so the bots' words after one are written, not checked: the
  maps with training bots are the Tutorial, which seats its one player alone (Matchmaker.Tutorial), and the Practice Range
  (`data/ai_spawners_174.json`), whose mode names no attacking team, so a side choice there is refused, and which seats
  nobody on team 2 (`catalog.PracticeRange` `TeamSizes {1, 0}`), so `ChangeTeam` refuses it too. The end-to-end rule
  `bot_allies` holds every client's bot words to the team the client holds its player on in every run with bots, and would
  fail on a change that left them behind.
- Entities the player made before the change that outlive it keep the old team on the clients (Logo2K's note on #36): the
  word their create carried was their master's team bit then, the server reads the new one (`madeHost.Filter`), and nothing
  sends it again.
- A full team takes nobody (no swap with another player); the account's side is then not taken in that match.
- The session recording keeps the call as `choose_side`; the private replayer does not take it yet.
- `.team1` and `.team2` (`GameHost.ChangeTeam`, Bogu's PR 36) move the player to team 0 or 1 by number through the same `ChangeTeam`,
  so a full team refuses them too (the Practice Range seats nobody on team 2) and a free-for-all has no teams; the recording
  keeps the call as `change_team`, which the private replayer does not take either.

## gap-death-view

After a death the hero's own death and respawn script (0x1CB, shared by the heroes) decides at n64 between the death
spectating and the kill cam: `!ruleset kill_cam (0x2545) || STUConfigVarSkipKillCamForPlayer{owner} || RespawnTriggered (0x2CDD)`. The server
left `STUConfigVarSkipKillCamForPlayer` ("skip the kill cam for this entity"; its only other use is a mode's team body graph, 0xD6E n13) unanswered,
null is false, so every death took the kill cam branch (n38 to n4), whose replay is never made: n4 plays the replay id 0x55E,
which stays -1, the client's n4 handler acts only on another id, and the view stayed on the death camera until the
player pressed a button (live 2026-10-16, two sessions: does not work). Now the body's world
answers it from combat's record of the death (`Combat.SkipsKillCam`, `BodyWorld.SkipsKillCam`): true for a death with no
killer but the victim (a fall or a kill volume: `Combat.Kill` with no killer is the victim's own, and no credit rule names
another killer for it today); a kill by another player takes the kill cam: the server sends the replay and the make replay n2 writes its id into 0x55E (`Combat.KillCamReplay`, `nodes.ReplayWorld`; kc1-kc3, always on). False for a body with no death on record (the client's own getter). HYPOTHESIS that the evaluator means this (its only two uses, and 0xD6E's true branch pushes
`kill_cam_skipped_by_rules`, 0x22ED); refuted by a retail fall with no enemy credit that still shows a kill cam.

The end-to-end fall run (gap-end-to-end) shows it offline: the falling player's own game gets n67's 3 s Wait (state 33) at
the death, never state 2, and the spectating's synced states 72, 117 and 139 3.0 s after 25004; without the answer it got
state 2 with 0x55E = -1 at +3.0 s and no spectating. Written, not checked live. Open:

- The other player's copy of the dead hero is sent, at +3.0 s, states 72, 117 and 139 under n135 (n134, n216, n242) as well:
  what preceded the killer's game closing in the C++ server's live session 14 (its death-and-respawn.md 20.1; cause
  unproven). The first two-player live check watches for it; the run's report lists what that copy gets.
- In the C++ session 14 the victim's spectating started and then showed no countdown (n132 waits on the controller's
  0x511C or 0x231F; its death-and-respawn.md 20.4). OpenWatch runs the player's controller graph, which the C++ server did
  not; whether that gives n132 its input is not known until the live check (fall, press nothing: spectating with the
  countdown at about +3 s, the respawn at +10 s).
- The respawn wait of a player whose controller's graph does not bring it back (combat's own timer: the Practice Range, a body
  made by hand before its controller started) is the constant seconds the mode's graph tells the bodies with
  message.respawn_time (`match.respawnSecondsOf`, after LeSqueed's vm-casc-parser commit c6a7e5c6; MEASURED d34: 3 in the
  Practice Range's 0x13C0 and 0x13A3, 10 or 12 in eleven mode graphs), where it was a hand 10 s and 3 s. Open: 0x112A sends 10
  (n62) and 12 (n170) and the first is taken (HYPOTHESIS: which runs is not read); 0xF4A and 0x29A6 send the dynamic variable
  20680 and five graphs (0xC8C, 0xD28, 0x100B, 0x19A3, 0x2250) send none, and those modes wait `combat.respawn_fallback`, 10 s
  (HYPOTHESIS). Refuted by a recorded respawn in one of those modes after another wait. Owed: the variable 20680's value as
  the mode's graph runs (its one writer, 0xF4A n512, writes 10).
- The general hazard: a server-only evaluator the server does not model answers null and its branch quietly takes the false
  plug. The ones that reach a branch condition today are those of the death script 0x1CB's branch conditions.

## gap-modes

A game mode's record names the graph that runs on its mode entity (the field m_masterScript of the game mode records, read
from the install: `graph.Store.Mode`). A match runs the graph of its own mode, never another mode's: in the map objects'
port every mode but Control had run Assault's 0xF4A, which on a map with no phase end calls the match over when its setup
ends, 76 s after the first spawn. The port then ran seven of the graphs from a list of graph indexes; the merge with the
mode runner dropped that list, and every mode's graph runs. That this is right is not accepted: the entries marked "not
run" below were not run by the port, and what they say goes wrong may go wrong now (HYPOTHESIS, refuted by a test of each
such mode that plays through its hero select and out of its spawn). The keys do not settle it: they barely reach the mode
graphs, so their unchanged reports are no measurement of them (gap-ported-entry-rules has the delivery rule that came
with it). No run of the game has shown any of
the five that are new here (0x29A6, 0xF60, 0xF73, 0x2250, 0xCE8) with OpenWatch. What is tested is the server alone: the
stages and the clock of each, the mode entity's statescript frames and their size, every map through its hero select
in the first of its modes whose script runs (and at its start in each deathmatch mode a queue card plays it in), and,
over the installed game's collision, that a player of each team can walk out of its spawn in every hosted mode.

The mode record's variable list (`graph.Mode.Values`; the Practice Range's 0x6B8E = 0, Snowball's score to win 0x2295 = 3,
Assault's 0x4504 = 1, Junkenstein's difficulty 0x1A5F and endless mode 0x2C7A = 1) is set on the mode entity before its graph is
created (`modescript.Start`), so the plain entity-variable reads of the graphs (0x13C0 n6, 0xCE4, 0xF4A pos 455 and 456 and
0x29A6's, 0xC8C) see the record's values and not null. HYPOTHESIS that the engine creates the mode entity's variables from
that list; what supports it is that every key a mode's own graph uses is read plain, and the C++ documents call the ruleset
values the mode entity's owner variables. Refuted by a recorded client whose mode entity lacks a key its record lists and a
graph reads (no recording settles it: the 66 show no change of 0xF4A's 0x4504). Written, not checked live. The reads through
`ruleset(...)` were already answered from the record and are unchanged.

A match plays its mode with the record's values, its queue card's premade ruleset for the mode over them (the graph data's
"gameRulesets" section, STUGameRuleset: 112 rulesets, 87 of which set values, listed by 190 cards; no card lists two of one
mode) and a custom game's values over that (`match.playedRules`). They are the mode entity's variables as the record's are,
and every graph of the match answers them through GetGameRulesetValue for the mode (`rulesets.Table.With`): the bodies', the
controllers', the bots', the made entities' and the map objects', which answered the schemas' defaults alone before, the
record's values not among them. HYPOTHESIS that the client's ruleset lookup answers every entity from the one
ruleset of the game; refuted by a body graph of a competitive match that reads 0x2548 false. Not read: a ruleset team's
m_availableHeroes and m_bodyVars (Mystery Heroes' and the arcade cards' per-team rules), and the offline keys' replay
(not shipped in this snapshot), which runs its bodies on the schemas' defaults. Written and tested offline, not checked live.

The modes the queue cards host, each with the graph of its record:

- **Assault, Escort, Hybrid** (0xF4A): run; gap-match-rules. The attackers' objectives follow one another: each one done
  adds the next one's seconds to the clock (the objective's variable 10803: 240 then 180 on Hanamura, 300, 180 and 120
  on Dorado) and the last one done ends the match for the attackers (gap-match-end). Two readings of the script runtime
  make that so. A state's begin ends the states its node lists (the field m_exclusiveStateIndices, which the graph file names by its
  hash; the runtime read it by a name no node has, so no begin ended a state): the graph's one state group is the state
  an objective's end begins (pos 137) and the state that runs the objective at hand (pos 230), each ending the other.
  And an entry of a game message takes the message only when its filter's condition holds: a cart's objective is done
  at the event waypoint whose phase is the one at hand (pos 282), where every waypoint of the route used to count (the
  third objective of Dorado 16 m after the second, the first checkpoint of King's Row 8 m from the cart's start). The
  listening state that hears a point taken (pos 135) wants the message's parameter 9 to be the objective at hand, and the
  point's message names no parameter 9 (0xE8E pos 49 and 52); its filter is tested on each point's source
  (gap-message-entry-filter), with parameter 9 read as the source's sender (INFERRED, and not read in the game: the
  listeners of 0xC90, pos 10, 18 and 45, and of 0xCBB, pos 146, compare it with their own owner under senders that name
  none), so it takes the objective's point and not another. And a cart nobody stands by rolls back past a checkpoint it has reached, to the start of
  its route (Dorado: from its first checkpoint, 86 m along, to the start in about five minutes): the floor of its walk
  is the cart's own variable 479, which the cart's graph sets at a round's start only (0x1225 pos 225 and 228, on the
  mode's message 0x91A). The objective stays done and its seconds stay on the clock; pushed past the checkpoint again,
  the cart is not counted a second time.
- **Control** (0xEC2): runs; gap-match-rules.
- **Practice Range** (0x13C0, mode 0x18): runs on the mode entity like the others, with no stage, no timer and no round, and
  its objects run with it (gap-match-rules). The mode record's 0x6B8E = 0 (seeded, above) makes the graph's 0x6B90 true, so it
  takes the branch that tracks the bodies: the doors (0x702) are not ordered at the first step, as on mode 0x5A (0x6B8E = 1,
  which the lobby never asks for), but once the first body is tracked. After the first body is listed (n18, n20) the graph asks the
  training gate `STUConfigVarAccountCompletedHeroSwitchTraining`: true opens the doors at once with the snap flag 0x3C4 = 1 (n12), so their collision goes at once
  (within a tick of the order). In a solo Range, a first-time player enters the guide. The controller 0x13C1 starts Soldier: 76.
  The announcer 0xBD6 receives the player's hero select steps from 0x292E, then sends the door order (0x71, n77) without the snap
  flag. Its next action (n80) reports hero switch training complete. This saves a separate profile flag. An old profile without
  the flag uses the saved Tutorial flag as a default. A group Range skips the single-player guide.
  The headless test sends the hero select events and checks the door order and the completion report. The guide's UI still needs
  a stock client run. The hard-codes the Range keeps while its frames and controller are written
  by hand, each the graph's own mechanism modelled by hand and not following the data (it stays so until the graph's frames
  can be used there): `combat/modeframe.go:24` turns on state 6, the branch of 0x13C0 that sends the scoreboard permission 0x6DF
  to the HUD, which on mode 0x18 the data says the graph never sends (0x6B90 true; only 0x6B8E set, as on 0x5A, takes that
  branch): a DEVIATION from the data. The C++ settled "Tab opens" (session 8, `scoreboard_permission`), but it forced the
  0x5A-like branch onto mode 0x18, so that retail 0x18 opens the scoreboard is not known: a live question. If Tab must follow
  the data, the mode frame loses state 6. Also `combat/modeframe.go:69` (state 21, the UI sub-script), `match/ultimate.go:23`
  (`IsPractice` holds 0x694, which 0x13C0 n3 sends) and `match/select.go:29,44` (`HideAssemble` for the Range). The graph's
  other sends reach no player's script (`modeFromGraph` is false in the Range). Not done: the aura 0x04A0000000000273 that n23 applies to the tracked body is a
  plain state (the mode world implements no `nodes.AuraWorld`), the voice lines are drawn but sent to no client (`match.modeSpeak`
  sends the mode entity's lines only to clients that get the mode from its graph, and `modeFromGraph` is false here), and whether the barriers
  stop team 0 at the exits is not tested here, where the test matches have no game collision (their default Set Invisible hides
  them for team 1 only; with the game installed `ObjectShapes` returned no hulls for the three barrier definitions on
  `reconcile` 430dfc00, so they are no solids, which fits the C++ sessions' report that nobody was stuck).
- **Assault Test** (0x29A6): runs. The graph is 0xF4A's with other texts and times (the same stage switch at pos 0, the
  same end at pos 57). Its two actions on the entities tagged 0xA15 and 0xA16 (STUStatescriptActionRemoveTargetTags and STUStatescriptActionAddTargetTags, pos 570,
  571, 593 and 594) take and give those entities the tags of their m_targetTags (`nodes/entity_lists.go`), not checked by a
  run.
- **Team Deathmatch** (0xF60): runs, and is played to its end by its rules. The hero select is the graph's 25 s, the
  match its ten minutes (rule 0x2C22), the first team at 30 points wins (rule 0x2295) and the clock ends it otherwise.
  The points are the graph's own count of message 0x884, which the match sends for each player's death in the place of
  the mode's body script 0x1066 for a body that runs none (`modescore.go`; every body runs its team's body script now, so the
  match's message goes only where the mode names none). The graph destroys the spawn rooms
  tagged 0x442, and the teams spawn at the map's free-for-all points, half of them each, a player at the same point for
  the whole match: the game's chooser (0xF63, which scores the points for every spawn by where the two teams are) is
  run for a player whose controller does not run from its graph; for one whose controller does, the graph makes the bodies (below). (With those points the mode's cards also play the maps that have no team room: Château Guillard, Petra and
  Malevento.) Not modelled: the points message 0x85D takes back from a team under rule 0x2B97 (pos 103: nothing sends
  it), the classes STUStatescriptStateAFKSettings (pos 289), STUStatescriptStateEnableStatTracking and STUStatescriptStateForCodeSynced (pos 59 and 58; the latter a code-value state
  since LeSqueed's vm-casc-parser commit 02f3128c's port, whose values nothing reads: gap-engine-orders), STUStatescriptActionNoOp (pos 107 and
  108) and STUStatescriptStateClientOnlySharedVars (pos 351), and the team's controller 0xF62. The graph reads its random-heroes rule 0x228F as a
  bare member of the settings (pos 274); the mode's world answers such a read with nothing for a flag set false and
  with the rule's own number for any other rule that has a value, which is INFERRED from the graph and not read in the
  game. The spawn managers 0xF63 (Team Deathmatch) and 0xF72 (Deathmatch) wrap the first entity of their point finder's result in
  STUConfigVarGetAISpawnEntityIDFromReturnedSpawnDataIndex (pos 15 and 16 of 0xF63, pos 3 and 4 of 0xF72); the expression evaluator reads it as the identity of its one member
  m_returnedSpawnDataIndex (client class ConfigVarBaseImpl, typeinfo). HYPOTHESIS: refuted by a recorded 0x687 whose point is not the entity at
  the first place of that list.
  The lists the two managers fill before the finder (the hostile heroes 0x22FF, the friendly player entities 0x2985, the entities of
  kind 32768 0x301 and the hostile bodies that carry the tag 0x44A, by the one-shot entity search `STUStatescriptActionFindEntities` and the relation
  classes `STUConfigVarIsHostileTo` and `STUConfigVarIsAlliedTo` between the player at the head of the queue and the candidate) are filled in the mode's
  world from the match's players' living bodies and their player entities, bots and body pets (`Match.searchableEntities`, the words
  of `filterFacts`), through the client's filter test (`driver.FilterTest`). Written, not checked live. HYPOTHESES, each with what refutes it: the client lists the
  entities that have component 0x19 and the match's set is that one (refuted by a retail list of kind 1 that holds one entity per
  player: then player entities have none, and the friendly list 0x2985, whose kind only player entities carry, is a different set);
  dead bodies are left out of the set (the lists ask "not dead", bit 4 of the word, which no body carries yet; refuted by a retail
  list of the hostile heroes of a spawn that holds a corpse); `STUConfigVarIsAlliedTo` is true for two entities with the neutral bit, false
  for one, the opposite of `STUConfigVarIsHostileTo` for none (refuted by a retail friendly list that holds a spectator beside a player). The
  match keeps a second statement of the bodies' flags for the flag-only reading (`match/flags.go`, a tag spec's flag filter and the
  hosted objects): it stays until the graphs that use it are shown to read the same set through the new path. The hero worlds do not
  answer the search or `STUConfigVarIsAlliedTo` yet: that moves the heroes' kits and is a piece of its own.
  The point finder `STUStatescriptStateAIPointFinder` (pos 7 of 0xF63, pos 45 of 0xF72) and the candidate registration `STUStatescriptStateRegisterEntitySpawnLocations` that the manager's
  Watch begins (`nodes/pointfinder.go`) make the graph's bodies appear in Team Deathmatch and Deathmatch: the finder
  takes the entities the registrations that are on list as its candidates, scores each with the scorers its plug leads to, drops the
  vetoed, orders by score with ties in the order of a walk from a random start, writes the entities to 0x334D and their places to
  0x298A, and finishes in the tick it begins; with fewer than its least it fires its failure plug, which leads to the manager's
  PickEntity. The real 0xF63 answers with the finder's first point; written,
  not checked live, and the choice is not the game's until a retail respawn is recorded. The client gives only the finder's contract
  (the result entry: a sorted list of records, an entity per record, which ends the state, or a failure that fires the
  plug); the scorers have no client class, so the rest is the server's own reading of the data's numbers, each a HYPOTHESIS: the
  candidates are the entities the registration lists (refuted by a retail respawn at a point that is not one of them: then the finder
  samples around its position and needs the map's navigation points); the finder finishes in the tick it begins (the real one waits for
  a queue; refuted by a retail pick that comes whole seconds after the request); `STUStatescriptStatePathGoal_AvoidEnemyLocations` takes its weight off a candidate with
  an entity of its list closer than its distance, and with its flag set removes the candidate (refuted by a respawn within a ring of
  an enemy while a free point farther than every ring exists, or by two players made less than 3 m apart); `STUStatescriptStatePathGoal_PreferNearFriendLocations` adds its weight
  when the nearest entity of its list is between its two distances (refuted by a respawn with friends alive outside every band while a
  point inside one exists); `STUStatescriptStatePathGoal_TacticalVisibility` takes its weight off (adds it, with its flag set) a candidate that at least its fraction of the
  list sees, traced from 1.5 m above the feet, on a map without its tactical volumes (with them: the volumes' visibility of the data,
  `nodes/tacticalvis.go`) (refuted by a respawn in plain view of an enemy while an unseen free point exists);
  `STUStatescriptStatePathGoal_Random` adds its weight to every candidate and `STUStatescriptStatePathGoal_UseRegisteredSpawnLocationList` is not read; distances are straight lines to the entity's place, a
  player entity being where its body is. The finder's radius, angle and direction (set by the AI graphs only) and the sight scorer's
  ray count are not read. CODE: the attempt counter `m_out_numConsecutiveFailures` takes one more on each failure and 0 when points
  are found, and the found points close the plug `m_pointFindingSubgraph`; the request's defaults are the client's
  (least 1, tried at least the least, 1 s between failures and never under 0.5 s, the radius at most 1e6, the cone 360
  degrees); a search's cone is the client's "Sphere Dir" (its cosine and normalized direction INFERRED). The server's
  scoring stays INFERRED (one block in `nodes/pointfinder.go`); "Avoid Spawn Blockers" (physics layers 65 / 66) is not
  ported. A point entity counts as a valid entity
  (`STUConfigVarGetEntityExists`) in the mode world while no graph has destroyed it.
- **Deathmatch** and **Bounty Hunter** (0xF73): run. The stages and the ten-minute clock are the graph's, and it
  destroys the spawn rooms tagged 0x442. A player's points are kept by the player's controller (0xF74, which asks the mode
  what a kill is worth with message 0x1700): a kill's Eliminated reaches the killer's controller (`runtime.Component.Mirror`,
  7d35ad25), and its kill entry (0xF74 n9) goes on when the settings' member 59, the stage, is 3 (n33), which a controller's
  world now reads of the mode entity (`match.controllerOther` as its `driver.BodyWorld.Others`: the mode's component, another
  player's controller, else the match's component for the entity), after LeSqueed's vm-casc-parser commit f6a9bd90. The mode
  ranks the players in its variable 11306 with the graphs' own writes: the list 0x1D8E starts as every player of the match
  (STUConfigVarGameParticipantsList, 0xF73 n264, `modescript.Facts.Players`, 76d6b88c); each player's script 0x104B tells the mode 0x873 while its
  player is a valid entity (n2, STUConfigVarGetEntityExists, which the mode world now answers true for a player's entity or body,
  `modescript.World.EntityValid` over `Facts.ControllerOf`: HYPOTHESIS, refuted by a recording whose mode lists no player); the
  scoreboard 0xF75 watches each listed player's score 0x9C3 on its controller (n45, which the mode world now reads,
  `match.modeHosted.Var`) and tells the mode 0x81D (n44); the mode raises 11358 (0xF73 n101, n105) and 0x105D n12 ranks the
  list by STUConfigVarArraySort (keys: minus the score, then 0x4964), whose first entry is the leader 0x2C29 (0x105D n0) that the
  score limit is read of. STUConfigVarArraySort's evaluator unverified in client reference (type registered):
  HYPOTHESIS that it ranks ascending and stable (`expr.sortedByKey`, read from its four uses: a distance key in 0x1A5A n246 and a
  random one in 0xF9D n317 besides this one; task: read it in the beta client), refuted by a recorded scoreboard whose leader is
  not the highest score. Measured in the bench (map 0x5B, four players, 2026-10-21; `match.TestDeathmatchEndsWhenTheLeaderReachesTheScoreLimit`):
  three kills with a limit of 3 make the killer the leader and end the match (stage past 3). Open: the mode's own move of a
  player to the list's front on message 0xD01 (0xF73 n240 -> n251, n252), which no graph of the install sends (the engine's, not
  read), and the ranking STUStatescriptActionSetEndOfMatchSortedControllers at the end (0xF73 n89). vm-casc-parser's engine fill of the list (c6a7e5c6,
  match/ranking.go keepRanking) stays not taken: the graphs fill and rank it. Bounty Hunter's bounty is in the same graphs: a kill sends 0x1700 to the mode
  (0xF74 n35), the mode keeps the target list vG12803 and answers 0x16EC to the killer's controller (0xF73 n291), whose Criteria
  actions name Pay Up (n59, 8 claims), Quick on the Draw (n61, 3 kills as the target) and Not So Fast, Outlaw (n68, the target
  killed in its ultimate). The controller's script speaks through the match since 2026-11-21 (controllergraph.go World.Speech),
  so these reach noteCriterion; TestBountyHuntersQuickOnTheDrawReachesTheMatch. The only voice state a controller now asks is
  0x215 n96 (0xC9, 1.6 s after a triple kill, speaker the player's own entity), which no voice set answers: nothing is said.
- **Snowball Deathmatch** (0x2250): runs. Its six nodes play 0xF73 (pos 2), so it is Deathmatch as above. The mode locks
  every player to Mei (message 0x6FE, pos 3). The server confirms the selection once the controller's select screen opens.
  The Arcade queue and custom rooms with default start settings can start with two players and keep all eight seats. The graph table
  STUStatescriptStateManageScripts (pos 0) replaces the hero's three graphs and adds 0x22F0 to the definition 0x...8BA, and a body made while it
  is on runs them (`nodes/graph_overrides.go`, `match/overrides.go`; the same tables in 0xCE4, Lúcioball's 0xF9D, Yeti
  Hunter's 0x112A and Freezethaw's 0x1A59). HYPOTHESIS that the engine applies a table to the bodies made while it is on, a
  replacement in its original's slot with that slot's variable overrides; refuted by a recorded client whose body in such a
  mode runs the original graph or the replacement under another instance id. A body made before the table (none: the
  mode's graph begins it near its start) keeps its graphs. The bench verifies that both players get the snowball blaster.
- **Capture the Flag** (0xCE8): runs with its flags (the two map objects of definition 0x1735 that run 0xCDE), after
  LeSqueed's vm-casc-parser commit ecebf592 (`match/ctf_test.go` TestACapturedFlagScoresForTheCarriersTeam: a flag taken by an
  enemy hero follows it, brought to its own base scores for its team 4912, and goes back to its base). The stages are the
  graph's: 45 s of hero select, 25 s of setup behind the spawn doors, eight minutes of match. What it takes: the flag's touch
  search (0xCDE n6 and n18, kinds 0x40000, the player kind) finds no map object (`nodes.playerKind`; before, it found the other
  flag, whose pickup aura then took it) and keeps the filter's relations against the flag's team (`nodes.TeamWorld`,
  `mapobjs` world TeamOf); the pickup aura 0xCF2 on the hero broadcasts 0x6C3 to the objects and the mode
  (`driver.BodyWorld.Broadcasts`); the flag is held at its carrier by its own Attach (`mapobjs.Runner.follow`) and put back by its
  TeleportTo (`mapobjs` world Teleport), and reads where the bodies, the objects, the map points and the statics stand
  (`mapobjs.PlaceHost`, `match.objectHost.PlaceOf`); the "flag locations" rule 0x6CC5, false in Quick Play, names nothing when
  read bare (`mapobjs` world EntityVar, as `modescript.World.EntitySetting`). A mode broadcast now reaches the players'
  controllers and bodies (`match.modeHosted.Entities`). The flag's definition 0x1735 has a movement component. The server
  sends the flag's current scripted position after a drop and after TeleportTo returns it to base
  (`TestTouchingYourOwnDroppedFlagReturnsIt`). (A draw plays on, at pos 184, only while an entity tagged 0x41F exists: no object of the
  tables carries the tag, so the entity of that tag, STUConfigVarFindEntity, is the null entity.) Check in the game: take the enemy
  flag, bring it home, and watch the flag go back to its base.
- **Elimination** (0xD0B) and **Freezethaw Elimination** (0x1A59): a round ends by the kills (after LeSqueed's
  vm-casc-parser commit 3e2fe804; `match/elimination_test.go` TestAnEliminationRoundEndsWhenATeamIsWiped). A round ends when a
  team that has players has none alive (0xD0B pos 29): the number of a team's players is STUConfigVarGetNumPlayersOnTeam with the team
  (`modescript.World`, the match's `Facts.TeamPlayers`; HYPOTHESIS for the meaning, its evaluator was not read), and the
  living are the two lists n57 and n58 keep (TrackTargets over the bodies, whose filter's masks now test the team flag in
  the all-of mask, `nodes.passingMasks`; a dead body carries no flag in the match's list, `match/flags.go`). Open: the
  role `mode.team_players` (data/statescript_roles_174.json) says STUConfigVarIsGameModeTeamFull's evaluator was not read and reads it as the
  same count, where `modescript/world.go` reads it at as "the team's players fill its places"; this tree keeps the
  latter (vm reads the count), and the two readings differ only for a team with players and empty places. And the rules need what the match does not do: no
  respawn within a round (a dead player is back after the 10 s its graph tells the bodies, 0xD0B n107), every body back in its room and the hero
  select open again at each round (stage 1 again, pos 34; the match's hero select opens once), and the list of the
  heroes already played, which goes through STUStatescriptStateArrayShuffle (pos 42, the shuffled-deck draw of `nodes/random_pick.go`).
- **Skirmish** (0xD76): not run. Its graph has no stage variable, so it gives the match no assemble stage to end, and it
  opens the doors by the kind of map it is on: STUConfigVarIsGameModeSupportedByCurrentMap with a game mode (pos 44 and 46; INFERRED from that use:
  whether the map is played in the mode), which the mode's world answers from the client's map list (`catalog.GameMap.Modes`,
  `modescript.Facts.MapListsMode`, after LeSqueed's vm-casc-parser commit 7d35ad25; the class's evaluator, registered at
  was not read). Whether the doors then open as on retail was not run.
- **Skirmish** (0xD76): run. Its graph has no stage variable, so the match keeps the server's fixed hero select and setup
  (beginStages), and the graph counts its thirty minutes (pos 105) and opens the doors by the kind of map it is on:
  STUConfigVarIsGameModeSupportedByCurrentMap with a game mode (pos 44, 46 and 131) is whether the data plays the map in that mode (modeHost.PlaysMode;
  INFERRED from that use). A Control map has every door open (pos 4); any other map plays spawn set 0 (pos 134, then
  pos 12 to 17: the entities tagged 0x310 and 0x341), and the other sets' doors (0x3CC, 0x3CD) stay shut. Checked over the
  game's collision: a player of each team walks out of its spawn on Temple of Anubis. The graph orders the match over
  (pos 84) on message 0x9A3, which every mode graph takes (0x1384 and 0x1D55 send it); when its thirty minutes run out it
  runs STUStatescriptActionEndMatch (pos 38), which has no model, so the match then ends when its players leave. Not game-checked.
- **Lúcioball** (0xF9D): the server moves the ball, delivers contacts, and sends the recorded goal with its camera script.
  Two client readers tested a shot through the Estádio goal, the score change, and the replay transfer.
  With the mode's graph running, Lúcioball's player is given a body from the graph: the player's controller (0xFC3) asks the mode
  for a spawn point with 0x685, and the graph that takes it (0x1012) is played on the mode by the controller's play state
  STUStatescriptStatePlayScript (0xFC3 pos 42, `script/nodes/playstate.go`). Its STUStatescriptStateArrayBorrow state (`script/nodes/takeslot.go`) takes the next
  slot of the player's team out of the queue graph 0x1005 filled with 0 to n-1, and 0x1012 answers 0x687 with the point at that
  slot of the team's shuffled list, which 0x1005 builds from the slot tags the action switch gives by index (pos 2) and names
  with STUConfigVarFindEntity (an entity of a tag). That the state removes what it takes, so no two players of a team share a point, is a
  HYPOTHESIS (the client's class only mirrors an int and two bits), refuted by a live Lúcioball with two players of one team on
  one point; a slot is not given back when its player leaves. Not checked live.
- **Yeti Hunter** (0x112A): asset tests cover four meat pickups and automatic rage, five hunter deaths and a Yeti win,
  and a hunters' win after a Yeti death. The tests also charge and deploy Mei's trap by ordinary fire.
- A controller starts from its graph only when the closure of the mode's graphs has a graph that takes the spawn request 0x685
  (`graph.Store.ModeTakes`); otherwise the player stays on the hand path and has the body at the pick. Storm Rising's mode is
  hosted. Its mission loader plays the scripts named by its placed mission definition (`graphmap.collectConfigRecords`).
  HYPOTHESIS: the closure gives the right set; refuted by a mode whose answering graph is launched by a map object
  or the engine and named by no graph of the closure.

A death lasts as the modes' body script 0xC8E sums it (match/herorules.go respawnSeconds; docs/CUSTOM-GAMES.md, Hero
rules): the seconds the mode graph holds up in message 0x6FD (parameter 0xB7: 12 in Team Deathmatch, Deathmatch and
Capture the Flag (0xF60 pos 51, 0xF73 pos 37, 0xCE8 pos 69), 10 in Control and Elimination (0xEC2 pos 37, 0xD0B pos
107), and in 0xF4A (pos 34) a variable with a part for each team), else the server's own 10 s (3 s in the Practice
Range). The server runs no 0xC8E, so it keeps on the dead body what 0xC8E keeps there (combat.DeadFlag, RespawnLeft,
RespawnShare): the dead flag #478 from the death and, until the respawn, the seconds left of the wait (#6034) and their
share of it (#6036). They are set before the body's "died", so that 01CB takes its death (st3) and its kill cam (pos
92: min(10.5, 0.7 x the seconds)) from them; the HUD and the nameplates (0D24, 0D5E) read the share. Not game-checked.
0xC8E then asks the spawn manager 0xC8F for the respawn (0x685), which gives the controller a spawn point (0x687); the PvP
controller 0xC90 (pos 2, 3, 4, 0) respawns the same body there when the hero is the one it had (STUStatescriptActionRespawn, Gibraltar's
RespawnInPlace, with the point and its facing) and makes a new body (StateHero) when another was picked. Mercy's
Resurrection (00CA pos 20) and 0xC8E's answer to it (0x686, pos 3 and 12) use the same action without a point. The
action has no client object (its type has no factory entry; the client only follows m_outPlug): what it resets on the
body was the original server's code. The server gives every respawn a new body, the same hero's too, except a
resurrection outside a mission (match.reviveInPlace, 2026-12-04): Mercy's Resurrect brings the same body back where it
lies (combat.Revive: full pools, field 50 back to 0; the dead variable 0x1DE false; the movement record loses the dead
bit 0x2000), so the client lifts its corpse instead of making it vanish. The client has no resurrection code of its own;
its death of a body is the health, the dead bit and 0x1DE (the death graph 0x1CB holds its death cameras under n6, a
switch on 0x1DE), each of which the revive ends. Game-checked once (Workshop Expanse, a bot Mercy revives the player's
Soldier: 76, which then walks); the crosshair and a shot after it were not checked. A respawn in the
body that died, as 0xC90 does it, was tried and taken out: in game (2026-10-23, a hero dead in a kill volume, twice)
the kept body came back with no crosshair and did not shoot, though its states on the server were the ones it had
before the death; the client keeps a death of its own that such a respawn did not end, and its camera could face down.
HYPOTHESIS: STUStatescriptActionRespawn's m_isVoluntary (True in 0xC90 pos 4) starts the body's script again, so the client makes its
instances anew. Its graphs begin a life on the body's "spawned" (game message 0x13, which no graph sends and 59 graphs
take: the weapons fill their ammo, 0016 n22 and 0304 n17). Mercy's Resurrection is another branch's work. A respawn
as the same hero moves what the player made from the old body to the new one (entities.Set.Rebody: the maker, and the
owner, instigator and sender of their scripts), so a Venom Mine that stood through the death poisons in her colour. A
client that already has such an instance keeps the owner its create named: the server sends an instance's owner only
with its create. And outside Control, whose spawn points follow the round (gap-match-rules), a player keeps one spawn
point for the whole match.

A mode whose graph is not run plays as every mode did before the mode scripts ran: the hero select counts the server's
fixed 30 s, there is no stage and no clock, none of the objects that take their orders from the mode is made (no spawn
wall, door, spawn room, cart, point or static object; the health packs, the props that break and the kill volumes are
there), the mode entity's statescript is the static frame, and the match ends when its players leave.

The tutorial's training bots, which its step graphs have the map's AI spawners make (STUStatescriptActionStrobeAISpawners), run their body's graphs
(0xB4E, 0xA5B: the hits they count, their end) and their spawner's two graphs: one tags the bot for the step graph that
finds it (0xBE5, 0xBEB to 0xBF0, 0xBFA to 0xBFF), the other walks and aims it (0xBE6, 0xBF1, 0xC00, 0xC01). The spawners
stand in alcoves the map's walls hide from where the player stands (measured on the map's collision), and the second graph
walks each bot out to the hint points its spawner lists (AIMovementPoints, 0x1C9E): its behaviour state (STUStatescriptStateAIMoveDesire) and its
movement state (STUStatescriptStatePathGoal_AtTarget) walk the bot straight to the point and take the behaviour's m_onPathFollowArrived when it is there (INFERRED
from the graphs: the client for the classes is not read). Not modelled: the steering (STUStatescriptStatePathConstraint_TowardTarget), the aim at the
player (STUStatescriptStateAIFaceVector: the bots face the way they walked), STUStatescriptStateAIFaceVelocity and the random actions (STUStatescriptActionStopPathing). Whether the
client is meant to get the spawner's graphs as the bot's instances (it is sent them, as any launched graph) is INFERRED, not
read from a retail run. Their body graphs force their bar (a subscript of 0xD24 with ForceNameplateVisible true, 0xB4E n35, 0xA5B n50); the
client does not draw it from that schema value alone (live), so the server holds the plate up for them as for an ally
(PlateForced, match.forcesPlate): why the schema value alone does not reach the client's bar is not read. The first bot
outlasts the rifle by STUStatescriptStateUnkillable (0xB4E n139), modelled as a floor on its health (1, or m_optLowestRecoverableHealthPercentage of its most): what its
m_immuneToKillVolumes and m_countAsDeadWhenHitThreshold add is read in combat/holds.go (gap-graph-damage),
and the same state now keeps alive the bodies of the other graphs that hold it (the tutorial's player graph 0xB40, Immortality
Field 0x1763 at 10%, Cryo-Freeze's thaw). A dead bot answers no target tag while it stands its last 2 s (INFERRED: the ability
step makes a spawner's next bot at once and looks it up by the same tag, 0xB58 n1720 to n272, which only works so).

## gap-match-end

A scripted match ends by its rules. When its mode graph orders the game over the match is over for the server: it takes no new
player, the mode entity's sequencer plays the end of the match (below), and when it has played its last step the match reports
itself finished (`match/modeend.go`, with no bound of the server's own: every mode whose graphs order a game over reaches
STUStatescriptActionEndMatch in 0x180A n22, after LeSqueed's vm-casc-parser commit ef8ed04a); the game server then
sends each of its players' games back to the menu (20304, as when the lobby takes a player out of a match), and the match ends when the last has left. In
A scripted match ends by its rules. When its mode graph orders the game over (in a free-for-all mode, whose graph
orders none: when it reaches its last stage) the match is over for the server: it takes no new player, stays up 10 s
(the server's own number) and reports itself finished; the game server then sends each of its players' games back to
the menu (20304, as when the lobby takes a player out of a match), and the match ends when the last has left. The
tutorial has no 10 s: its only end is the last node of its last step (0xB59 n1, `STUStatescriptActionEndMatch`, which the client registers
with no class of its own, as it does the other end actions), reached 2.1 s after its "COMPLETE!" screen while the step's own
fade covers the screen, so its player goes back to the menu at once (HYPOTHESIS that retail's server did the same; no recording
of a retail tutorial's end). In
Assault, Escort and Hybrid that is when the attackers finish their last objective (with one attacker who follows the
objectives: 48 s into the match on Hanamura, 160 s on King's Row, 196 s on Dorado) or when their clock runs out, which
with nobody on an objective is about 316 s after the first spawn in Assault (Temple of Anubis) and 375 s in Escort and
Hybrid (Watchpoint: Gibraltar, King's Row); a Team Deathmatch match ends at 30 points or on its ten-minute clock, Capture
the Flag after its eight minutes, Control when a team has won its rounds. A Deathmatch match reaches its last stage on its
clock and is not over for the server until an end is played on its mode entity: the free-for-all graph 0xF73 orders no game
over, since it names no team, and whether its match reaches the sequencer here was not run (0xF73 holds 0x695 up at pos 32, as
the team modes do; what ends its match in the game is not read) (the map objects' port ended it at the graph's last stage, read from a list of the
stage numbers of each graph by index, which the merge with the mode runner dropped). A match with no mode graph (a mode whose
record names none) has no end but its players' leaving.

What the game does at the end and the server does not:
- The graph orders the game over with the action STUStatescriptActionSetWinningTeam and the winner in variable 0x1D65 (0xF4A pos 57, 0xEC2 pos
  60, 0xF60 pos 71, 0xCE8 pos 112), gives the match's record with STUStatescriptActionRoundChangeEvent (the two scores and the winner: pos 71,
  67, 89 and 160) and, in Control, orders each round over with STUStatescriptActionEndMatchRound (pos 250). The three are orders to the game's
  server: the client registers them with no evaluator of its own (`script/nodes/matchend.go`). The server takes the game
  over as the end of the match and its winner for the log, and logs the other two. It keeps no record and tells nobody:
  the lobby counts no win and no loss, and queues nobody again. What the game's server does with the record and with a
  round over beyond the graph's own count is not read.
- The graph holds message 0x695 up for everyone with the winner as parameter 0x3A6 (0xF4A pos 32, 0xF60 pos 46) and
  sends the scores to the mode itself (0x86D: 0xF4A pos 406, 0xF60 pos 290). Here "everyone" (STUStatescriptGameMessageTargetBroadcast) is every
  component of the mode's directory, the mode entity's own among them: an Assault match's sequencer takes it (the end's test
  below). The players' scripts are told the mode's messages in every match with a runner but the Practice Range.
- The mode entity's sequencer takes 0x695 (graph 0x180A, launched by the match phase graph 0xCBB; an entry state at pos 4)
  and walks the end of the match, which the server plays (`script/nodes/endsequence.go`): its list of steps (Quick Play's
  five, the fifth added by ArrayAdd's second class STUStatescriptActionArrayAddDeep since Competitive Rules is not set; the join STUStatescriptAndGate
  adds 0x7C17 only once both its ways in, pos 31 and pos 32, have come, and nothing begins pos 31: `script/runtime/join.go`),
  its length in 0x3AE4 (56.5 s: the fold reads each step's map by member
  id), and for each step its scripts played on the mode entity for the step's seconds (the for-each STUStatescriptStateForEachValue over
  the play state STUStatescriptStatePlayScript: the banner 0x27F and four more in the first step, the poses 0x281 in the second) and a
  screen fade STUStatescriptStateUXFadePresenter that moves it to the next step at the end of its 0.3 s fade-in (HYPOTHESIS, the C++ server's
  reading); then its last node, pos 22, the action STUStatescriptActionEndMatch, after which the match is finished. An Assault match ends
  so 56.25 s after its game over, which is what C++ session 19's
  recorded match took. (Skirmish's graph runs the same action straight from the end of its thirty-minute clock, 0xD76 pos 71
  then 38, with no winner and no sequence: HYPOTHESIS from the two that it is what sends the players back; refuted by a
  recording where the menu comes back without it.) The scripts are instances of the mode entity, so the end reaches the
  clients through the mode entity's frames from the graph: each step's scripts reach a client with their remote states, the banner
  0x27F with its state 9 half a second after the game over and the poses 0x281 4 s after it; a client on the fixed mode frame (a match whose graph failed) is sent
  no chunk of the mode entity after the game over.
  No narrower rule sends the graph's frames for the end alone: once a client has the graph's full frame it takes no
  hand-written one (`match/modesend.go`, `handWrittenMode`), and the C++ server played its settled end (rows
  `end_of_match_sequence`, `match_end`) with the mode entity sent from its graph (game-mode-and-controller.md section 7). The screen fade
  between two steps reaches the clients too (3.4 s after the game over, the same test): the mode entity's presenters are
  sent, since its screen is everyone's (`driver.Source.Presenters`), and the fade's bit is sent 0, the fade as it begins,
  which the client plays through on its own clock (its update sets the bit itself; `statescript/wire.go`). Open:
  the slow motion (0x181E's state 0, the time scale STUStatescriptStateScaleTime) is withheld: its payload is a begin or end tick of the
  client's clock, and a 0 end tick is a slow motion with no end to the client's reader, so the fields 0 the C++
  server sent are not taken (`statescript/wire.go` says what is read and what is HYPOTHESIS). The poses read each player's hero from field 3 of component 75 (0x4B; the
  presenter STUStatescriptStateArrangeHeroes, reads its), which the match writes as the hero (`match/entities.go`
  `possessionOf`), as the C++ server did when its winners posed (row `player_loadout_component`, session 14). The post-game
  cards are sent (`match/cards.go`): at the game over every player gets the same list, picked by the C++ server's
  rule (for each of eliminations, objective time, hero damage, healing, objective kills, final blows and best kill streak,
  the leader above 0 with no card yet, at most four; retail's rule is in no client data, so HYPOTHESIS), and each first vote
  of a player for a card the match shows goes to every player, as the C++ server's did in session 19 (row
  `post_game_cards`). Objective time and objective kills are counted (gap-career-stats), so those two cards can come. Open:
  the play of the game needs a recorder (the server classes of its script 0xD94, STUConfigVarGetServerTime and STUConfigVarPlayOfTheGameTime, are not
  answered); the summary's stats are sent (`match/summary.go`), its comparison with the career is
  gap-career-stats. STUConfigVarIsCurrentInstanceOfType (asked with Competitive Rules) is not answered.
  sends the scores to the mode itself (0x86D: 0xF4A pos 406, 0xF60 pos 290). Here "everyone" (STUStatescriptGameMessageTargetBroadcast) is the map's
  objects and the statescripts the match runs (match.listeners, docs/CUSTOM-GAMES.md): the message reaches the players'
  scripts, not the mode entity's own instances.
- The mode entity's sequencer takes 0x695 (graph 0x180A, an entry state at pos 4) and walks the end of the match: five
  steps of 2.9, 5, 17, 15 and 15 s with four fades of 0.4 s between them, 56.5 s in all, each step a list of scripts
  played on the mode entity (the first of them 0x27F), and then its last node, pos 22, the action STUStatescriptActionEndMatch, which
  has no field. (Skirmish's graph runs the same action straight from the end of its thirty-minute clock, 0xD76 pos 71
  then 38, with no winner and no sequence: INFERRED from the two that it is what sends the players back.) The
  sequencer's classes have no model here (STUConfigVarArrayDeep, STUConfigVarObject, STUStatescriptActionArrayAddDeep, STUStatescriptStateForEachValue, STUStatescriptStatePlayScript,
  STUStatescriptStateUXFadePresenter, STUConfigVarUseRankedRules, STUConfigVarIsCurrentInstanceOfType) and the sequencer is not played, so nothing of it reaches a client. menkai's
  notes (docs/game/modes/game-mode-and-controller.md, section 7) report from a run of its server what a client then
  shows: the HUD goes and no banner replaces it, since the VICTORY or DEFEAT banner is the script 0x27F of the first
  step; and that after the banner come the victory poses, the play of the game and the cards, each needing more of the
  server. None of that is here: for the server's 10 s the clients have the last stage of the mode graph and nothing
  else, and then the menu.
- Not compared with the retail game: all of it. No run of the game has shown a match end with OpenWatch.

`internal/game/modescript` is the first step: it runs a mode's own graph on the mode entity, and what it computes is sent to
the clients (below; the Practice Range, a mode with no graph and a match whose graph failed get combat.ModeFrame and the countdown variable 1303). Since `mode-in-match` a Hybrid or Control match holds a runner (`internal/game/match/modeplay.go`; the Practice Range's clients stay on `ModeFrame`) that is stepped once per match tick from the match's own frame count (16 ms a frame, whoever is connected), gets the message 0x691 where the first player's world entry starts "assemble your team" (`assembleEnds`) and logs each stage change; it sends nothing, and on King's Row its stage 1 starts in the tick after the first spawn and stage 2 30.016 s after it, `assembleEnds` being 30 s after the spawn. From the install it
reads each mode's graph, teams and ruleset values (`graph.Store.Mode`). Run for 150 s after the engine's message 0x691
(HYPOTHESIS for when the server sends it: once the first player's world is made, as the C++ server does), the graph of
Hybrid (0xF4A) asks the world for 15 config var classes, Control's (0xEC2) 11 and the Practice Range's (0x13C0) 5, of
which 12 are not answered (11 in a match, which places a body for STUConfigVarGetEntityPosition).
Hybrid's last three come with the end of the match, which its graph reaches in those 150 s offline and whose sequencer now
walks its steps: STUConfigVarGetServerTime and STUConfigVarPlayOfTheGameTime (the play of the game's server-only
classes, script 0xD94) and STUConfigVarGetGlobalEntity (a condition of no field in 0x180A and in several step scripts; not read).
Since the merge of the map objects' port the entity tests
STUConfigVarDoesEntityHaveTag, STUConfigVarIsValueSpecified and STUConfigVarGetCaptureSpeedScalar are answered by package expr in a world that knows its
entities, before the world is asked; the target set STUStatescriptGameMessageTargetSpecific (its m_targets: the client's send state evaluates them in
its own context, whatever the component, and a body's world sends through it too), the lists STUConfigVarArray and
STUConfigVarArrayDeep and the list test STUConfigVarArrayContains are answered in every world (after LeSqueed's vm-casc-parser commits 600d865d
and b576bfbf: 0x1C8 n183 sends 0x251A = [0.15, 0.15, 0.4] from a body's list), and so is STUConfigVarFindEntity (an entity of a tag: the entity of lowest id that carries its
tags, `expr.entityOfTag`), which Hybrid's end of match and Control reach. Its 34 uses of the install that name a filter
(m_filter), which the client hands to the lookup too, are not answered. The runner answers the game mode's ruleset values over the schemas' defaults, the
list containers STUConfigVarArray and STUConfigVarArrayDeep, the map STUConfigVarObject, the target set STUStatescriptGameMessageTargetSpecific and the
settings entity STUConfigVarGetMasterEntity, which is the mode entity itself (HYPOTHESIS that every graph means that; refuted by a
message sent to it that the mode's own graph has no entry for). With that the attack modes' graph runs "assemble your
team" for 30 s and the setup for 45 s on its own timer 0x517, as the C++ server's offline test shows; the Practice
Range's graph has no stage and no timer. Since `mode-classes` it also answers the classes the client's own evaluators settle
(`modescript/world.go` names the address of each): STUConfigVarIsInternalBuild and STUConfigVarIsGameModeLegacy are false and STUConfigVarGetCurPvPPhase is the id 0
; STUConfigVarUseRankedRules is the ruleset's key 0x2548, Competitive Rules (over the lookup); STUConfigVarGetMinArrayValue is the least
float of a list or its default and STUConfigVarGetArrayValue the element of a list at an index; STUConfigVarGetFixedRNGInt is
the client's table of 16,384 random numbers at an index, modulo the number of values, from the lower bound: the table is
the client's own, generated at start-up from SFMT19937 seeded with 1 (package `fixedrand`), so a pick is the
one every client makes; a replay's pinned words (`Settings.ModePicks`) still decide; the spread models of `combat` read the same
table (one generator). The second table, 16,384 floats at from a xorshift64, is generated too
(`fixedrand.Floats`, equal to the client's bit for bit) and read by nothing: the spread sampler takes its radius
from it only when the context's byte is set, and every caller writes 0 there (the spread paragraph of
gap-projectile-flight below); STUStatescriptActionBurstRaycast has no implementation (gap-burst-raycast); the
float evaluator STUConfigVarGetFixedRNGFloat (through) is used by no graph of the install and has none
here; the other code sites that load the table are not traced.
STUConfigVarGetFixedRNGInitialIndex has no client implementation (no dispatch tables, no runtime record on the console): the
runner answers null, index 0 (below). Four more come from the match through `modescript.Facts` (implemented by `match/modeplay.go`, so they hold in
every match with a mode graph and the runner knows nothing of them offline): STUConfigVarGameParticipantsBodyList is the body of each player who
has one, in slot order (a hero bot is not a player here, as for `FreePlaces`; whether the client's player list holds the bots was not
read; the body a player controls and the player's hero are one entity in the match; the players' controllers get the same list, which 0x215's team-kill
check n46 filters: before 2026-11-29 it read null there, `TestTheControllerListsThePlayersBodies`), STUConfigVarGetEntityPosition the place of a player's
body at its feet, STUConfigVarGetGameModeTeamSize the places the lobby's team list gives a team (the mode's team size, the
free-for-all team 4 with the first size, 0 for a team the list lacks) and STUConfigVarIsGameModeTeamFull whether the players on the team
are at least as many as those places (the C++ document's guess for it, "the team has all its slots", is what the client
says). A message the graph sends the match's entities (a player's script, a pad) is delivered in every match with a runner but the
Practice Range (`Match.deliverFromMode`). What changed in
the runs: Hybrid's stages are the same (30 s, 45 s, the phase ends' times); Control now has a round's point, because the pick
STUConfigVarGetFixedRNGInt gives 0x27A2 a value (0 to 2, random per match) where it was null, the mode's message 0x79E reaches that point's graph
0xE8E, which puts its world signal 0x8AD up. Who stands in a
point's zone is the graphs': the point puts its aura 0xF00 on the heroes of each team (pos 77, pos 78), the aura's state
STUStatescriptStateTrackCharacterMoverInArea on each body says whether the body stands in the point's area (`nodes/inarea.go`: the body's feet raised by 1 m
against the boxes of the point's area, HYPOTHESIS for the height, the C++ server's settled value, refuted by a recorded body
counted with its feet at a box's edge), and while it does and lives the aura holds 0x8AE or 0x8AF up for the point, whose entries
pos 103 / pos 104 join every body's parameter into the team's list (an aura
runs on its body's commands). The point runs only
where the map's entities reported it to the mode (0x27B4): on Lijiang Tower in these runs only the slot 2 holds an entity (why the
other slots stay empty was not read), so a pick of another slot still leaves the mode's message with nobody. Not answered:
- STUConfigVarAllPlayersLoadedMap (the start test of every mode's graph, 0xF4A n7, 0xEC2 n8), STUConfigVarIsCustomGame (0xF4A n547's stack value, 0xF60, 0xF73),
  STUConfigVarGetGameInfoSnapshotInterval (the wait timeout of 0x11A6) and STUConfigVarGetFixedRNGInitialIndex (Control's pick index): the client builds no class of its own for them,
  only the generic base STUConfigVar, whose value getter gives no value, so they are server-only evaluators and nothing in
  the client says what the retail server computes. A null reads as false (and as index 0 in the pick). STUConfigVarGetGameInfoSnapshotInterval is used by
  0x11A6 n3 only (no fields; "Show the round result" STUStatescriptActionRoundChangeEvent repeats while message 0x8D7 holds, 0 when FirstGameInProgress
  0x300E): the stock drain runs an event posted at now in the same update and stops an instance past 1000 events at
  one time, so with 0 the stock runtime loops and stops 0x11A6 too; the retail value is above 0 (HYPOTHESIS: a period in seconds). The
  server now answers 30 (runtime.SnapshotIntervalClass, 2026-11-29): read as 0 the loop stopped 0x11A6 at stage 3 of every live match, and its
  n8/n9 IsContested stack (0x8A4, synced, read by the objective HUD graphs 0xD4B and 0xFEF) with it; the value itself is still not known. HYPOTHESIS for STUConfigVarAllPlayersLoadedMap:
  every team has all its places filled (C++ document; its sibling STUConfigVarIsGameModeTeamFull is exactly that for one team); refuted by a retail
  recording where the first stage begins without that. Today stage 0 ends by the engine's 0x691 only.
- STUConfigVarGetDynamicConfigValue: a read of the client's own options by a key (a table of 1,650 keys, for a boolean and for
  an integer over the client's option objects; no value when it has none). The keys the Practice Range's 0xCBB and 0xD24 ask belong to
  the player's client; the server has no such option.
- STUConfigVarGetAutoBalanceScalar: the float at (hash cff0c4e3) of the game mode's component 114, 0.5 when there is none. The server
  sends that component with the mode only, so the client's field starts as it does; what the field stands for was not read (it is two of the
  three terms of 0xF4A n547's stack, which writes the synchronized variable 0x71A5).
- STUConfigVarFindEntities: a tag spec (any, all and none of the target tags, m_filter) that gives the entities carrying them, which the doors'
  lists of 0xF4A hold. It needs the target tags of the map's entities, which `graph.Placed` does not read (only the graphs and
  variables a placeable runs); the doors' messages that come of it (0x702) have no receiver in the run today.
- STUConfigVarIsCosmeticallyHostileTeam: compares m_team with the team of the player the graph's script belongs to (in whose rule the
  spectator state and the teams -1 and 4 are special). The mode entity belongs to no player, so what the client answers for it was not
  read (HYPOTHESIS false); 53 uses, Control's data-flow mappings and stack among them.
- STUConfigVarGetEntityPosition for an entity the match does not place: a map's entity (the chunk's placeable positions are not read).
- The Practice Range: STUConfigVarGetDynamicConfigValue.
The modes the install names besides these three run other graphs. Run for 150 s they ask 20 more classes, left to the same rule:
STUConfigVarGetGameModeTeamSize, STUConfigVarIsGameModeTeamFull and STUConfigVarGetArrayValue are answered (through `Facts` the first two; offline they stay null), STUConfigVarGetDifficulty,
STUConfigVarIsProbe, STUConfigVarGetNumAIBotEntities and STUConfigVarGetNumAISpawnDataEntities are server-only like STUConfigVarAllPlayersLoadedMap (the two counts are answered from the match's AI entities, INFERRED: gap-archives-ai-counts), and STUConfigVarGetCurrentGameModeScoreArray, STUConfigVarArraySort,
STUConfigVarIsIsRunningInBatchMode, STUConfigVarGetEntityForwardVector, STUConfigVarGetMap, STUConfigVarGetEntityPhysicsIsReady, STUConfigVarTargetTag, STUConfigVarSpectatorBodyList, STUConfigVarIsGameModeLegacy and
STUConfigVarColor were not read. STUConfigVarGetNumPlayersOnTeam (a team's players), STUConfigVarIsGameModeSupportedByCurrentMap (the map's listed modes) and STUConfigVarGameParticipantsList (every
player) are answered from the match (`Facts`) after LeSqueed's vm-casc-parser commits 3e2fe804, 7d35ad25 and 76d6b88c, each a
HYPOTHESIS from its uses.
The runner's component also builds the clients' remote (H = 0) frames, with the code the observers use for a body
(`observers.Replica`, over a `driver.Source`):
at stage 1, on a runner with no map objects, the full frame is 5,536 bits for Hybrid and 5,830 for Control (8 instances, 52
and 54 variables, 65 states on), against 248 and 211 for `combat.ModeFrame`; in a match, where the map's objects fill the graph's
entity lists, Hybrid's is 17,508 (below). Each stage of the mode graph has its own sender of the scoreboard message 06DF.025,
begun by the stage switch in the frame the previous one ends (Hybrid 0xF4A states 4, 8, 13, 17, 48 for stages 0-4; Control 0xEC2
states 4, 8, 14, 18, 85), so the signal never drops in stages 0-3 (runner scan; the session-15 recording of our C++ server shows
8 -> 13 -> 17 the same way and Tab opening in stage 3). Stage 5 (match over) has none, where `ModeFrame` keeps one on: HYPOTHESIS
that the HUD's 06DF entry (0CC9 node 4) ends with its source so Tab stops opening in stage 5; refuted by Tab opening in stage 5 live.
Since `mode-send` a match that has a runner sends the mode entity as the graph runs (`internal/game/match/modesend.go`): once a client acknowledged the entity's create, a
remote full frame built by `observers.Replica` from the runner's component (a Hybrid match: 17,508 bits at stage 1; 5,748 when
`mode-send` landed, the rest the entity lists that 0xF4A and 0xC8F fill since the map objects run on the mode's world, merge
`b1b2ebb4`, and `graph-spawn`), then a delta
whenever the instances, the states that are on or a payload change, or every `observers.LazyTicks` ticks while only values
change (the phase's seconds 0x517 change every frame); a stage change turns the old stage's scoreboard sender off and the new
one's on in a delta. These frames replace the one
`Combat.Spawned` sends and the countdown's (`sendCountdown`) once the client acknowledged the graph's full frame; until then,
and for good when the transport drops that full frame (an error in the log), the hand-written frames go on, numbered below the
graph's first chunk, which is `handWrittenRoom` past them, so whichever reaches the client the graph's wins and a client
is never left with no mode frame. The
Practice Range (its graph runs, `modeFromGraph` is never true there), a mode with no graph and a runner
that never started keep `ModeFrame`. A runner that stops (its graph panicked) leaves a client that has the graph's frames with
the last one. Live 2026-10-15 (`9267ef2d`, King's Row Hybrid, the session's `openwatch.log` lines 18851
and 20029) the full frame fitted no datagram and was dropped, and the hand-written frames were already off: no time remaining, no
Tab, no announcer or music, parts of the HUD missing. Since `mode-frame-parts` a statescript chunk too long for a datagram goes in
parts (`statescript.Parts`, queued by `server.Client.QueueEntities` for every entity; the client's join is in the package's
`parts.go`), which over 40 s of every hosted mode carries every mode-entity chunk, the longest 18,534 bits (Escort on Watchpoint:
Gibraltar) against 9,444 that fit one datagram alone (8 of the 15
hosted modes send one longer). Written, not checked live: that the client joins the parts and applies a joined remote frame of
that size, and that it takes the graph's remote frames after the hand-written owner frames on the same entity. Open: nothing
has shown a client takes these frames (the live test is to show that the scoreboard opens in every stage, the countdown shows
and nothing is drawn twice). Since `mode-stage-select` the teams' assembly ends when the graph takes
its assemble message 0x692 down (`Runner.Raised(modescript.AssembleMessage)`, `match.assemblyOver`): Hybrid's and Control's
stage 1 raise it with the phase's seconds for the world and drop it when the stage ends, so hero select closes and the gates
and holds (`endAssemble`) follow on the graph's own timer 0x517, and on a changed one (`Runner.SetSeconds`), instead of
`assembleEnds` (a match with no runner: `assembleEnds`). The
transition asks the world for nothing it does not answer: stage 1 reads the ruleset value 0x228F (answered; true would skip
it), the graph's variables 0x1EDA (the match time paused, unset: false), 0x1EDD and 0x3395 (rounds, unset), and its timer; the
classes it asks that stay unanswered (Hybrid STUConfigVarIsCustomGame, STUConfigVarAllPlayersLoadedMap, STUConfigVarGetDynamicConfigValue, STUConfigVarGetAutoBalanceScalar, STUConfigVarFindEntities; Control
STUConfigVarIsCosmeticallyHostileTeam, STUConfigVarGetEntityPosition offline, STUConfigVarAllPlayersLoadedMap, STUConfigVarGetDynamicConfigValue, STUConfigVarGetFixedRNGInitialIndex) are all asked by the end of stage 0 or stage 1's
sub-scripts and none changes when stage 2 starts (runner scan at 0.03 s and 30.03 s, repeated after `mode-classes`). Left as is: the assembly of a later round (the graph starts stage 1 again with 25 s; `assembled`
stays true), a mode whose graph skips the stage (ruleset 0x228F true: the countdown decides), `AssembleSeconds` (only the
fallback while the graph decides), and the heroes picked and team sizes the graph never asks of the world in stage 1 (the
stage-0 "both teams full" test STUConfigVarAllPlayersLoadedMap is never reached, since 0x691 jumps over it). Open: the mode's
timer is not synced to the countdown the select screen shows beyond what the frames carry.
Since `mode-messages` the game messages go both ways between the mode's graph and the match
(`internal/game/match/modemsg.go`). To the players: each world signal the mode raises is held on the statescript of every live body
the match runs (a player's, a partner's, a pet's; not the training bots' or the made entities') while the sending state is on and
dropped when it ends, and a script made while one is up is given it at once, so a message state of a body graph that waits for it
takes it as the directory's components do (in Hybrid's
stage 1 a body holds 0x692, 0x68A, 0x6DF, 0x6E3, 0x6EE, 0x6FD, 0x70C, 0x727, 0x738, 0x774, 0x8D7; stage 2 drops 0x692, 0x68A,
0x738, 0x774 and holds 0x701, 0x735 and 0xA5B instead; stage 3 holds 0x694 and 0x89D to 0x89F). A message the mode sends one
entity (a player's entity, or the members of a target set) goes through `Match.deliver` to the script of that player's body.
To the mode: a body's world answers the settings class STUConfigVarGetMasterEntity with the mode entity (`BodyWorld.Settings`, only while the
mode runs from its graph; null otherwise, as before), so the messages the body graphs send "to the settings" (01CB node 163 sends
the spawn request 0x685, 01CA nodes 197, 207 and 208 send 0x3D and 0x1A3) reach the graph's entries (`Runner.Receive`: 0x685 reaches the spawn manager's entry, 0C8F node 15, in
stage 3). Since `controller-graph` the hero select controller (the graph the mode names for the player's team,
0C90 for the attack modes and Control, with 288A, 288B and 288D under it) runs on the player's own entity as a `driver.BodyScript` of an
entity that is no body (`driver.Config.Initial`; `match/controllergraph.go`), from the newest command frame on once the player's world
exists, stepped by the player's command frames. Its owner frames are C = 1 only when its own stepping changed what the client
holds: what the component was told (a message, the match, a polled re-check of the world) and what follows from it through the
graph go with C = 0 and get no C = 1 later; what they changed goes again when the client undoes its records
(the client had the old value for 14 to 46 ms then, in eight respawns at 185 ms)
(`driver/rollback.go`, `runtime/told.go`; run in the game on 2026-12-22: no preview
model stayed after hero select closed, 0 of 43; the skin label was not looked at). Before
(live 2026-10-16 21:07, with a C = 1 at every frame, kept every model and left the label empty); the client's rule that a
re-simulation makes and removes no cosmetic entity is the C++ server's reading (HYPOTHESIS until that run). It holds the mode's world signals (`holdModeSignals`: in a Hybrid match 0x692, which
keeps the spawn back while the teams assemble in 0C90 node 23, in stage 1 and not in stage 2), takes the client's 21616 messages (`controllerMessage`: the parameter bag is read by
`driver.ReadBag`, the instance the client named takes it, else the instances in turn; a list of one stands for its element, as the C++
server reads an entry's parameters, HYPOTHESIS for the client), and a message for the player's entity through `Match.deliver`
(the mode's 0x687 among them, to 0C90 node 2 as well as to the body, as before). A pick reaches 288B's entry (instance 3): the graph
holds the hero in 0x3369 and says it picked in 0x842. Its world is the body's over
the match's facts (`heroselect.Answers`, `controllerFacts`): the filter and team evaluators from the entities the match knows (its
own filter word is the player's), the mode, the settings entity, and six classes the controller asks about the player, each read in
the client: STUConfigVarIsInternalBuild a constant false, STUConfigVarGetHeroSelectCanSelectHero the byte at of component 0x4A, which the
controller's graph is always answered (its spawn request rides on it; the player's own client is sent the room's byte: the hero
change in gap-match-rules), STUConfigVarGetEntityHero
 a 64-bit asset from a component record at, taken to be the hero of component 0x4B (HYPOTHESIS: which component), and
STUConfigVarIsHeroPlayable the client's CanUseHero (which calls): a hero of the match, of the queued role, that the
mode's team entry of the player's team lets it play (over the entry's m_availableHeroes: an STUGameModeAvailableHeroesSpecific passes only its
m_heroes, an STUGameModeAvailableHeroesNotSpecific all but them, no object or another class every hero; Yeti Hunter's teams have Winston and Mei; the
client's other refusals, two lists of the entity's record, bits of component 74 and the ruleset's per-team hero lists at /
are not modelled), STUConfigVarGetPlayableHeroes the hero list of a controller, the match's hero table less the heroes CanUseHero
refuses (the client's fills it from Hero_BuildAvailableList and its next keeps those passes;
HYPOTHESIS that the match's table is the client's list, refuted by a hero leaves out), and STUConfigVarGetEntityExistsAndIsLoaded whether an entity is there and not hidden by a flag at of one of its components (the
C++ server's "shown"; the match has the players' entities and bodies and hides none: HYPOTHESIS for which flag). STUConfigVarGetHeroSelectedSkinTheme, which the client builds from no class of its own (its factory gives the base config var), so only the server computes it, is the skin the player has equipped for a hero: 288B pos 295/291 put it in the owner's synced 0x8793 (HeroSelectSkin) for the picked hero, state 120 hands it to the client as code value 0x8016, and reads it while the pick is held in place of component 0x4B field 1, resolved as a skin theme; the controller answers the skin theme component 75 field 1 carries for that hero (`controllerFacts.SkinOf`; HYPOTHESIS that it is the equipped skin and not another look, refuted by a preview showing a skin the player did not equip). Still unanswered: STUConfigVarGetHeroSelectedWeapon, its pair (0x8017, code value 0x8017, read in place of field 2, which the server sends empty), and STUConfigVarIsProbe, both built from no class of their own; the node class STUStatescriptActionArrayClear has no
model. STUConfigVarGetPrimaryPossessedEntity is an entity's pawn (client): it looks m_entity up among the world's entities and gives the third entity
field (the primary possessable) of its component 44, the null entity for an entity without that component (a body, a made
entity, the mode entity) or a player with no body yet, and no value for a null id or an unknown entity (the client then watches
the entity table). `expr` asks it of the world (`expr.PawnClass`, an asked class; a context that does not ask reads the
entity itself, its old reading): the body worlds from the match's facts (`driver.EntityFacts.Player` and `Pawn`, `Match.pawnOf`:
slot 2 of the player's possession record, normally its own body. A control state with `m_becomePrimary` can change this slot.
It is empty before the first pick. A dead body remains the player's until the match makes another), the
made entities' and the mode's through the host (`entities.PawnHost`, `modescript.Config.Pawn`, `madeHost.Pawn`). One stand-in
keeps what the server models: a body with no partner is its own owner (GetOwner is the entity that hosts the graph's instance,
the client's `STUConfigVarGetOwner`, for any graph, a pet's included), which stands for its player, so its pawn is
itself. A pet's partner (its master) is a player like any other: its pawn is the body slot 2 names. The 332 keys
did not move (all three modes' tables are the same text as before). So the controller (0C90 nodes 49, 66, 71 and 79 ask whether
the owner's pawn is valid) sees no pawn before the first pick.
The spawn loop is closed in its first half and open in the second. The mode now answers the spawn request: 0x685 reaches 0C8F node
15 (with no pawn, the pick made and the teams assembled it is sent: seen by leaving the pick to the controller for one run, a probe
not kept), whose FindEntities states (STUStatescriptStateFindEntities, 1 and 2) list the map's entities that carry the team's spawn tag and whose
PickEntity states (STUStatescriptStateArrayPicker, 6 and 7) pick one, and node 4 or 5 sends 0x687 to the player with the point as 0x3A1
(Hybrid on Numbani: each team gets a point of its tag, 0x310 and 0x341).
FindEntities is the client's (begin puts it on the per-frame update, the update fills its out variable
m_out_Entities with the world's entities that pass the tag lists m_acceptTargetTags "any", m_requireTargetTags "all" and m_rejectTargetTags "none", test
; the C++ server's documents call m_requireTargetTags a count); the entities are the map's tagged placeables
(`graph.Store.Points`, read from the entity chunk by `graphmap`: place, rotation, `STUTargetTagInstanceData`'s tags and
`STUECSpawnInstanceData`'s spawn teams; every team spawn the C++ server's spawn table listed for Numbani and King's Row is among them), given to the mode's world by `modescript.Config.Points`, which the match fills
(`Match.startMode`); a body's world holds none and leaves the state as before. PickEntity's client enter is a stub (client check), but its input plug handler runs the
pick function when a link enters the state's execute plug (m_pick) while it is on, and that is the choice, read from
the client: m_timeBeforeIndexCanBePickedAgain (3 in both states) is a number of seconds, the time the state remembers its picks for; the candidates are the
elements of m_array (the null entity too); with none the out variable m_out_PickedValue is set to none; with some a start index is drawn
at random and the first index from there, wrapping, that was not picked within the time is the choice (when every candidate is
remembered the oldest memory goes first); the choice is remembered and written to the out variable; then m_onPick is fired, with
or without a pick. The client's random stream is not ours (the component's is used), so which point of the tag comes first is
not the game's; that it is not one picked in the last 3 s is.
The Bridge (STUStatescriptStateBridge, 0C90 node 26 between the controller's 0x687 entry and the hero change) is the same kind of state: a link into
its m_inPlug while it is on fires its m_outPlug (client); without it the controller stopped at node 26. On the
332 keys it changes one Cassidy prediction (runtime-only 80 to 79 of 183; nothing else moves).
The mode world answers the team evaluator (node 3 sends the player to the state of its team) from the host
(`modescript.Config.Team`, `Match.teamOf`). The second half is modelled as requests the match obeys: the controller's
StateHero (0C90 node 0) and Respawn (node 4, a STUStatescriptActionRespawn whose targets are the owner's pawn) have no client code (the client
builds Respawn as the generic action STUStatescriptAction whose enter returns false, and StateHero is a server node), so what they
do is the server's: the C++ server's reading, HYPOTHESIS refuted by a live spawn that puts the body anywhere but at the point the
graph names, is that StateHero puts the player to the hero in m_hero (v940) at the point m_spawnPos facing m_spawnYawInDegrees, once for each
change of the hero or the point while it is on, and Respawn puts the dead pawn m_targets back at the point (m_isResurrection true: where it
lies, the Resurrect; m_isVoluntary and StateHero's m_respawnOnHeroChange and m_reloadCount are read by nothing). The runtime asks its world
(`nodes.EngineSpawner`: `SpawnHero(HeroRequest)`, `RespawnPawns(RespawnRequest)`; `driver.BodyWorld.Spawn` and `Respawn` are the
hooks), and a world without one leaves the state plain and the action following its plug, as before. A StateHero that ends takes
the pawn away (`nodes.PawnDropper`, `driver.BodyWorld.Drop`, `Match.dropPawn`: the body goes from every client and its script
ends), and a return of the mode's stage to the assemble stage counts as assembling again (`Match.assembleAgain`), after
LeSqueed's vm-casc-parser commit 53c435bd: every controller holds its StateHero as the false branch of the SuppressBody switch
(0xC90 n95, 0x13C1 n28, 0x13A4 n40) whose one abort is the round reset 0x669 (`message.round_reset`), and the graph then waits
for "no valid pawn" to open the hero select and take a pick (0xC90 n66, n259 -> n257 -> n256). HYPOTHESIS that the engine destroys
the pawn at the end (the client's StateHero begin and end slots are unverified binary code); refuted by a retail round reset whose
living players keep their bodies through the next round's hero select. What retail sends the player entity's 44 and 75 for
"no pawn" is UNKNOWN (they keep naming the gone body until the next); whether the reset keeps the ultimate charge is UNKNOWN.
Shown offline by `TestARoundResetTakesThePawnAndAPickMakesANewOne` (Ilios Control, the reset sent to the controller); the return
to the assemble stage of a second round is not shown offline here. Check in game: an attack map's second round opens the hero
select and takes the pick. The match sets the hooks
(`spawnflow.go`): with the controller running from its graph, a pick makes no body (the graph stores it, 0x3369), and when the
teams are assembled the graph's 0x685, the mode's 0x687 and its StateHero make the body at the point of the team's tag, facing as
the point does (`Match.controllerSpawn`, `switchHeroAt`). A death sets the engine's dead variable 0x1DE on the body's script (only
for such a player: it starts the death graph and the respawn script) and no combat respawn
timer (`Player.RespawnFromGraph`, only while the controller runs from its graph and the body runs the mode's body script: in the
Practice Range, whose controller is the hand one, the body's 0x685 goes to a mode graph with no entry for it, and combat's timer
brings the body back); the body also runs the mode's own body script of its team (`graph.ModeTeam.Body`, 0C8E, the
respawn countdown; `driver.Config.Extra`, placed last: HYPOTHESIS), which counts the mode's 10 s and sends 0x685; the mode names the
point and the controller's Respawn puts a new body there (`Match.controllerRespawn`). v940 is the graph's own write (0C90 node 1)
for these bodies; the match writes it (`controllerHeroChanged`) only for a body it makes without the graph (a new skin; the lobby's hero
command goes through the graph's pick). The offline match of King's Row Hybrid shows it; nothing of it is shown live.
What the live test must check: the hero select closes and the body appears at the room of the team's phase when the assembly ends;
the client takes the extra body instance (0C8E) and its respawn countdown; a death shows the death screen and the respawn comes at
the point of the phase's tag; a hero picked while dead comes with the respawn; Control and the Practice Range (not graph-driven).
What the mode raises for 288B (0x700, 0x701, 0x71D, 0x738) is
held on its component too. The controller's frame is its graph's too (`Match.controllerFrames`, the body's owner path): the plain full
frame (611 bits in Hybrid; the hand-written owner full frame is 509) once the player's world exists, the first owner frame with
every state that is on (992 bits), then an owner frame of 122 bits for every command frame that carries what changed (the body's
own acknowledgement of the client's command frames, which replaces `p.script`'s `ownerAck`; the hand-written stream sends nothing
and is not used while the controller runs, and a controller that stops leaves the client its last frame). The screen follows the
graph as the hand-written flow did: open after the pick while
the teams assemble, closed when they are assembled, opened by the client's 1360 and closed by a pick of another hero. One hand-written
input remains: the hero switch
notice, which the match writes into 0C90's three instance variables v4513 to v4515 (`controllerNotice`; a delta sends them once,
where the full frame had to clear and set them) instead of the presence bits of the hand-written frame; the instance the client
names for 288B is now 4 (0x215 is 3: the controller starts it for a player whose filter matches), not 3 as the hand-written frame
had it. Measured in a King's Row Hybrid match for stages 1 to 3 and, for Control, by the runner alone for stages 0 to 2. Not shown live:
that a body graph reacts to the signals (and to 0x687) as the client's does.
The runner also runs the entities the map places for the server to make beside the mode entity (`Config.Objects`, made by
`modescript.MapObjects` from the install: `graph.Store.Placed`, the "maps" section that `graphmap` reads from each map's
entity chunk, with the graphs of each definition and the variables the map sets on them, and only the placeables whose
identifier the mode lists). They sit in a directory with the mode entity: a game message sent to one of them is delivered to
its component, and another entity's variable is read from its component. With that Hybrid's stage 3 takes its time from the
map's phase end as the client's data says: Numbani's phase ends (point A and two checkpoints) tell the mode their number and
send it 0x813, and the mode reads 0x2A33 from the one of the current phase, so the match stage lasts the 300 s of point A; without them the graph goes from the setup (stage 2, at
75 s) straight to stage 5. With no capture and no players the stage ends at 375 s and the graph goes to stage 5 (nothing
plays the control point or the payload, so the phase never advances; why the graph does not enter overtime instead is not read).
The map's chunk is read in full (`graphmap/placeables.go`): a placeable of the entity chunk that the client does not make (local
id 0) stands when its chunk data or its definition runs a graph, with the variables of the definition and, over them, the map's.
The reader agrees with the C++ server's export of five maps (the recipe `map_placeables`), and over all 76
maps in definition, identifier, graphs and the variables of the classes it reads (6,384 placeables, no difference; 14 whose
override entry has no value, offset 0xFFFFFFFF, were dropped whole before and are read now). The classes of overrides it reads:
bool, int, float, team literal, identifier, text (STUConfigVarString, evaluator: the u64 at +16 is the blob offset of
the string's info {size, checksum, offset}; a control point's letter 0x6D9 "A" and name 0x1DDB "Point A", which the point's
graph 0xE8E shows on its HUD icon and world marker and which "UNSPECIFIED" stood for, live 2026-10-16; a map object's graph
starts with the text and its remote session sends it as the wire's string; written, not checked live); the literals that share the client's evaluator (a GUID at unless a
content key at is set and not held: STUConfigVarTargetTag a target tag, STUConfigVarEntityDefinition an entity definition, STUConfigVarEffect,
STUConfigVarGameMessage; no override in the data has a key set); and STUConfigVarEntityReference (STUConfigVarEntityReference, evaluator
: the 16 bytes at +16 are a placeable's uuid, which the client's entity lookup turns into its entity), resolved to the
placeable of the same chunk with that uuid and named as `MapObjects` names a placeable (50 of the 113 references resolve; the
63 others name a placeable that is not an entity of the chunk, and `Result.Issues` says so). Not read, in `Result.Issues`: the
voice stimulus, animation, hero, skin, model look and UX text literals (819B1577, 12B8954B, CBEDB8FD, 9EA8D0BA, F2179AD1,
1E2AF12C) and four rarer classes; none is a variable of a mode's graph.
With the tags read, each phase end of Numbani carries its spawn tags (variables 0x2935 and 0x2936: point A 0x310 and 0x341, the
checkpoints 0x30D with 0x3CC and 0x3CD), and the mode graph writes the tag of each team itself from the current phase's end
(0xF4A n83 and n118: the attackers take the end's 0x2936, the others its 0x2935, death-and-respawn.md 14.3 of the C++ server's
documents): Hybrid on Numbani from the match stage, `Runner.SpawnTag(team)` is 0x310 for team 0 and 0x341 for team 1
. Not run: a phase change (a capture or the payload's checkpoint
moves the phase; nothing plays them), so the later phases' tags are in the objects' variables and not yet in the mode's list.
The target class STUStatescriptGameMessageTargetBroadcast is read (client, `graphmap` data: all 719 uses are the target of a StateSendGameMessage,
STUStatescriptStateSendGameMessage): it names no entity, it is the world. The state's refresh (dispatch tables slot 0xe0) makes for this class one
message source keyed on the null entity id (flags +8, +9, +10 of the 0x10-byte object choose the channels 1/4, 0x10, 0x20), where
the other target class (descriptor) makes one per entity it names; a state that listens (StateGameMessageEntry) takes
the sources of its own entity and then the world's (takes the null id as its second key; the full lookup is not
traced: HYPOTHESIS that the world's reach every entity, refuted by an object whose entry stays down while the mode's state is
on). It is not "every other entity": it addresses no entity, so the sender's own entries are within its reach too (HYPOTHESIS, same refutation). The directory therefore holds the signal on every component
while the sending state is on (`nodes.Signals`, `World.RaiseSignal`), as a held message that the listening message states take and leave. The channel flags
are not modelled; each state that holds a message on an entity, or on the world, is a source of its own there and the entity takes
the best (`gap-message-targets`). The objects other than the phase ends (spawn walls and doors, rooms, volumes)
run their graphs but nothing answers the classes they ask. Control's graph goes 1 (30 s), 2 (30 s), 3 the same way. A message
to an entity that is not in the directory goes to the host (`Config.Deliver`; the match's delivery, below) and is recorded and not
delivered when no host takes it. A state that names entities (not the world) holds its message on each of them (`gap-message-targets`).

The team walk of a mode graph (the sub-graph 0x1005 of 0xF9D, mode 0x20) is a loop of actions that ends when a team
variable, set to an int literal (STUConfigVarTeam, client), differs from the literal it is compared with. The literal
asks the world nothing; before the runtime evaluated it itself, a world with no answer for it read null, the loop never ended
and the Go stack overflowed. Repeat (STUStatescriptActionRepeat, Execute) runs as the client's. The three array actions only follow
their m_outPlug here: ArrayClear (STUStatescriptActionArrayClear, Execute) writes an empty array to m_out_Array, ArrayAdd (STUStatescriptActionArrayAdd, Execute
 and InsertValues) puts the values of m_value at the end of the array or, with m_index inside it, from
there on (with m_addOnlyIfUnique leaving out a value it holds), and ArrayRemove (STUStatescriptActionArrayRemove, Execute) takes out the
element at a non-negative m_index or else every element equal to a value of m_value (walks m_value's values with the
iterator InsertValues walks them with, / /, so a list takes out each of its elements as ArrayAdd puts
each in; in a world that knows its entities `entity_lists.go` runs both so); each makes the variable an array first
(drops what else it held) and the client's array holds entries of a key and a value, which the runtime's does
not. They are not modelled because modelling them lowers the answer keys: 100 first-sight values (variables 0x232 and 0x233 of
graph 0x7D in 50 keys of one hero) go from equal to different, as the runtime clears them when the IntSwitch on variable
0x3B begins and the client's sample of those keys is still unset. The switch is not the cause: the client's IntSwitch (Begin
match) reads a variable nobody wrote as empty (makes it kind 0xff), and Variant_EqualsCoerced
(kind 0xff) answers true for an empty value and a case value that is false or 0, so the client takes
case 0 at begin as the runtime does, and case 0 of that graph is two ArrayClear nodes, 0x232 and 0x233. Why the client's
sample is unset is not read. The 18 other keys of the hero that hold a count-0 array there all lie 187 or 188 ticks after S;
of the 50 unset, 48 lie 163 or fewer ticks after S and two lie 188 (the O lines are observed at runtime,
keys.OriginOf). The 18 arrays are "form not modelled" to the first-sight count, so correct arrays win nothing there.

A write to the phase's remaining time (0x517) by a graph's state is held, as the client holds it: every ChaseVar of the
attack modes' script that drives the variable has m_onVarInterrupt = 0, which lets the variable go on a write by another
(case 1; `nodes/motion.go`, `chaseVar.VarWritten`), so the written value stays and the stage ends
at the chase's own arrival time. The debug command that sets the remaining time does not go through that rule:
`modescript.Runner.SetSeconds` writes the variable and restarts every active chase linked to it from the new value
(`runtime.Instance.WriteRestarting`, `chaseVar.Restart`). The chat command `.set.RemainingTime <seconds>` (above 0, at most
an hour; `handlers.remainingTimeCommand` -> `Match.SetRemainingTime` in `testcommands.go`) calls it on the match's runner; it
is refused when the clients get no mode from a running graph (the Practice Range, whose clients keep the hand-written frame, a
mode with no graph, a stopped graph) or the graph has no timer. The clients are sent the mode entity from the graph, so their
round timer moves to the new value and the assembly ends when the graph's stage 1 does (`assemblyOver`). Written, not checked
live.

## gap-on-fire

The On Fire score adds what the game's table gives (003F.054 with the heroes' own weights, `data/game_onfire_174.json`)
for the stat events the server raises, and what the graphs' scored events give (STUStatescriptActionGainedScore). What is not the game's:
- The threshold, the fall and the minimum burn are not in the data; they are Marblr's measurements of the live game in
  its last days (his video on the fire system, October 2022), whose kills, assists and healing match the table: 225 to
  catch fire, a fall of 4.25 a second, at least 18 s of fire (a player who reaches 225 "cannot drop below 225 until 18
  seconds has elapsed"), and no top. His destroyed deployables fit the table's pet events in part: Pet Elimination's 10
  and 90 times the share give the supercharger's and D.Va's mech's 10 to 100, Pet Assist's 5 and 20 times it
   the Junkrat trap's 5 to 25; the turret's 10 to 50, Symmetra's turret's 1 to 10, her teleporter's 10 to 25
  and the Venom Mine's 10 fit neither. The server raises Pet Elimination on the last hit of an enemy's pet (27 once, 28 the destroyer's share of
  the damage the pet took: `combat.petKill`; which of 27 and 28 is the count is a reading of the weights), not Pet Assist.
  The threshold, fall and minimum burn were searched for again (2026-10-29): 003F.054 holds only the weights and the
  notice groups (m_statEventScoreToasts: text, events, three numbers), the client only registers its class. He gives a stun fire for Earthshatter's alone
  (10, 0x00BE pos 91), counts Sigma's rock among the assists and the Flashbang's stun as earning none. The
  data also gives the rock 25 under Enemy Stunned (0x1BBB pos 69, after it plays the knockdown script 0x224E on what it
  hit) and the Flashbang's knockdown 10 (0x224E pos 129, the kind 0x4EB6 that 0x0228 pos 7 plays). The server pays
  neither: the rock's way there passes a test of the hit's tags (pos 15, STUConfigVarArrayContains), which the server does not
  compute, so the rock knocks no one down; the Flashbang's 10 sits behind a filter on #393 (pos 131), which neither
  0x224E nor the Flashbang's play writes, so it is not paid (tested offline). The game's fall is 4.25 a second only on
  average, over a full drain: faster while the score is past the bar's top, slower within it, in a curve not measured.
  The client draws the bar full at 1.28 times the threshold, 288 (the video's "up to 300"). The 17.3 s crackle the
  client plays on catching fire (its effect's loop, kept alive until its 8 loops end) falls within the 18 s.
- The server raises Elimination and each credited player's own share of the damage (90 for all of it: the video's
  11 to 100), healing given (0.04 a point; 0.06 for Mercy, Zenyatta, Lúcio, Ana and Baptiste, 0.033 for Roadhog, none
  for Torbjörn) and an assist: 5 and the share times 20 or the hero's own weight (54: the video's 5 to 15, 25, 35
  and 60). Which share an assist counts is a reading (the killer's), as is 54 over 55, which only Lúcio weighs apart.
  Healing comes from the Biotic Field only, the server's one heal with a healer (packs credit none), the healer's own
  health counted (whether the game's Healing Done counts it is not read), and no assist is raised yet: no rule makes
  one (combat/assists.go). The objectives' events are the graphs' own stat event nodes (STUStatescriptActionAddStatEvent once, STUStatescriptStateTrackStatEventTime
  while on: 17, 18, 41 and 42 in the capture point's 0x0E8E, 22 to 24, 41 and 42 in the payload's 0x1225, 44 and 46 in
  Capture the Flag's body script 0x0DAA), paid by the table and added to the stats that count them (`Match.statEvent`, the
  graph data's "stats" section; 17, 22, 41 and 42 to the Objective Time, gap-career-stats). HYPOTHESIS that a timed event's amount is its seconds (the payload's 2 a second, the capture point's 10);
  refuted by a meter that a push or a capture fills at another rate. Written and tested offline, not checked live; whether
  the graphs' targets (the bodies on the point, variable 10400 of 0x0E8E) are the players the server fills them with is the
  objectives' (gap-match-rules). No pet's event is raised.
  The table's m_objectiveScore, set on the seven objective events, is kept in the data file and not read.
- A scored event's points go to the player its target is (a made entity's to its master): mostly the graph's own
  entity (Damage Reflected, Enemy Stunned, Ultimate Shutdown among them) or the instance's owner, 0x1B (Blocking on the
  barriers and the Defense Matrix, Resurrection, Enemy Trapped, Recon; gap-instance-owners), some another variable (the
  hacker in 0x0B1F, the stunner in 0x224E). Whether one is reached is its kit's: the Defense Matrix's is (0x02CC pos
  37); the barriers' and walls' are not, as the server deals them no damage (some wait on more, gap-instance-owners);
  Enemy Trapped's is not, as a shot's landing graph (0x09BB) is not run, nor Resurrection's, as Mercy's search finds
  no dead ally (the server's candidates are the living); Recon's is not measured. The fields m_objectiveScore and
  m_playOfTheGameScaler are not read.
- The server sends a 25007 popup for the table's action and stat groups. The wire carries the points and the group's
  localized text. The batch, minimum points and time window come from the table. Their interpretation follows the
  observed 5-point minimum and 25-point batches. The elimination and assist notices carry their points in 25005.
  A death puts the fire out (unverified).

## gap-damage-amplified

Game message 0x0D9A, the engine's "damage amplified", is sent (`combat.tellAmplified`: written, not checked live) to the entity that a
damage dealt modifier credits (`m_instigatorEntity` of the CombatModFilter state, read from the data) once per strike that took health off its
target. The client sends nothing like it and never reads the credit field; the sender is the server alone. The receivers take four
parameters: 0x74D the amount the modifier added, 0x13 the strike's damage, 0x5C the victim, 0x74C the strike's amount before the
modifiers (the game names the variable that takes it PreModAmount), and the staff graph's ultimate-charge branch (0x6B pos 186) needs
the fourth. What is not built:
- The split of the damage between the modifiers (the amount times the damage taken off, over 1 plus all the added amounts) and the value
  of 0x74C (the strike's amount before the modifiers) are the C++ server's reading and the variable's name; HYPOTHESIS, refuted by a
  recording of a receiver's variables 0x1DC and 0x19B5 against the strike that made them.
- Modifiers that name no credit but whose graphs take the message (Ana's nano boost, 0xB9F pos 34 and the receiver 0xB9E pos 84): the
  engine's default credit is not read. HYPOTHESIS: the aura's applier; refuted by a live session of the boost in which the receiver's
  variable never changes.
- A damage taken modifier with an identifier (m_modId, set in one node, the deflect's 0x3A3 pos 107, whose receiver compares the
  message's 0x76A with it): nobody is told, and 0x76A is not sent.
- Credits that are a pet master's pawn (the modifiers a hero's pet carries) are read through the made entity's world (`GetPetMaster`, then
  `GetPawn`); only a credit that is an instigator variable was run against the install's graphs.
- A factor modifier or a healing one with a credit, and a strike a shield absorbed whole, send nothing.

## gap-ultimate-charge

The ultimate's charge is its own graph's (0x0B8B, on every hero's body): 5 a second by itself, the damage dealt and the
healing given, under the rules the graph holds. What the server gives it, and what it does not:
- The graph charges while #2426e is up, which 0x1C7 holds under the mode's messages 0x694 and 0x700 (its other way,
  for STUConfigVarIsGameModeLegacy, is not taken: the server answers that false, as the client does). With the mode's graph running
  (`modeFromGraph`) the graph is the only writer of both holds on a body it reaches (`holdModeSignals`,
  `Match.holdGate` skips those scripts): Hybrid's `match_setup` stage (0xF4A pos 25, 0x701) holds no 0x694 and its
  `match_playing` stage holds it (pos 30), so the ultimate does not charge in the setup. This is the data's rule, not a guess: 0x1C7 holds
  #2426e under 0x694 and 0x700 alone (n75, n76; uc1 re-read), and no setup message (0x701, 0x702) reaches it. The server's own gate holds 0x694 while the match plays and 0x700
  while it waits for players, as the modes' scripts do, for the scripts the runner does not reach: the Practice Range,
  a mode with no record, the training bots, and every script after the graph has failed (`inMode`); no frame carries
  0x700 there: the heroes' assembly begins in the tick the first player spawns, and during it that gate holds neither.
  Rounds and a match's end are not modelled.
- uc1 (graph 0x0B8B re-read): passive n3/n4 +5 every 1 s times rules #9532 and #12918, only while #2426e, charge < cost,
  STUConfigVarGetEntityController and no ultimate (#842e), and not under #11002/#11942 (n63, n64); damage n0 -> n23 #336 times #9532 and
  #13022, halved for target tag 0x3C3 (n59/n60), 0.75 for 0x11E (n97/n98), none for hit tags 0x1FD/0x25A, targets with
  #6442/#1363/#602, non-hostile targets, or #12321; healing n31 -> n32 #499 times #9532 and #13022, none for heal tags
  0x292/0x25A or a healed #17625 (no self test: self-heal counts); every add is min/clamp to #338e; #9530 or
  #10482/#10480 false hold the charge at 0 (s10-s13); #232e fills it (s5); 0x610/0x13/0x67/0x14F2 set it (n47, n75, n96).
  The spend is the heroes' own graphs. Tests: `match/ultcharge_test.go` (all heroes' passive, cap and #7730; damage;
  self-heal; death keeps / swap drops). Open: D.Va's pilot gains nothing by itself in the first second (test skips her);
  a blast at an enemy also hits a second team-1 entity 1 m from it in the Practice Range bench.
- The hold begins every body graph that waits for 0x694, not 0x1C7 alone: 0xBA4 holds up #7059e, the match's live
  flag (as does 0x1537 pos 188), which 63 graphs read (voice criteria, counters, conditions); 0x1CA asks the body's
  controller for a criterion (0x172F), which the server does not answer; 0x1D8 begins its POTG data. In the Practice
  Range they run from the body's start, as 13C0 holds 0x694 from its own.
- "Damage dealt" carries what the target's pools lost (after armour, no overkill: not yet verified in client runs), the hit's
  tags and the parts the temporary pools with an identifier took (param.pools, `combat.poolParts`, after LeSqueed's
  vm-casc-parser commit 51bdcac3), so 0x0B8B n83/n84 leave out an adaptive shield's part (pool 0x3EBB, 0x1566 n12) and
  charge every other pool's in full (0x249D among them). The parts that are not temporary and the pools without an
  identifier are not listed (HYPOTHESIS: no graph folds them). It goes to made shooters too: the
  turrets' graphs (0x1688, 0x157F, 0x18E) charge their owner from their own (0xEB). The damage boost's
  credited entity gets game message 0xD9A instead, whose receiver adds to the ultimate (gap-damage-amplified). The target's variables the graph tests (#602e, #6442e, #1363e, #20682e) read as none, as does the healed
  entity's #17625e: a barrier, B.O.B. or an Ice Wall are left out only because the server deals them no damage.
- "Healing given" comes from the Biotic Field, the server's one heal with a healer, with the tag of the field's own heal
  (0x1DC0, aura 0x25F's ModifyHealth, 0x0B3C pos 0). The wiki's rule that healing health lost to self-damage or the
  environment earns nothing is not built: an explosion's own share (`m_selfModifyHealthScalar`) now lands on its shooter (see the explosion's push below), and that heal is still counted.
- "Healing given" comes from every heal with a healer: the Biotic Field, with the tag of the field's own heal (0x1DC0,
  aura 0x25F's ModifyHealth, 0x0B3C pos 0), and the graphs' ModifyHealth heals and healing projectiles with their
  package's tags (combat.Heal), the healer the heal's instigator (an orb's aura heal is its thrower's), the healer's
  own health counted as the field's is. The wiki's rule that healing health lost to self-damage or the environment
  earns nothing is not built.
- The passive charge runs while the hero is dead: the server answers the gate's STUConfigVarGetEntityController (0x0B8B pos 1) with the
  body itself (the class is the entity's controller, component 43, client; `expr.ControllerClass` asks the world
  through `runtime.Controlled` and reads the entity itself where the world says nothing, as every world does until a body is
  possessed away). Whether the live game charged the dead is not read.
- Torbjörn charges nothing while he throws Molten Core's projectiles: 0x16DA holds the ultimate's flag #842e (pos 27's
  Stack) while pos 25 chases #215 from #567 - 0.5 to 0, #567 = 6 times ruleset #13032e, and 0x0B8B charges nothing
  under the flag. The wiki and Marblr count him among the heroes who charge during their ultimate (with Ashe, Hanzo,
  Tracer and Wrecking Ball, whose graphs hold the flag a moment or not at all); by a player's account of the live game,
  the flag's window is his throwing time and he charges again while what he threw burns.
- A respawn keeps the charge of the body a life begins in (the wiki). The kept charge and cost reach the client at the
  first command past the packet frame of the create's datagram, not after two acknowledgements (`driver.BodyScript.Created`;
  checked live at 80 ms ping with two clients: 11 of 11 respawns kept the meter, main showed the cannot-use symbol or a
  blank ring in 3 of 4). D.Va's mech does it through the pilot: when the
  mech lets go of her, her graph copies the mech's charge and cost into her #2511e and #7351e and adds 5 a second (0x26A
  n147, n148, n134), and 0.1 s after the next mech starts its graph sets the charge from the #2511e of its master's pawn (0276
  n17). It reaches the mech since `pet-ult` (see the Self-Destruct entry); a mech called with the charge the last one had
  starts with it, and the first mech starts at none. Her Call Mech fills when her Self-Destruct goes off (0xB2F n18 sends
  0x592, 0x26A n75 to n77; the wiki), by the graphs alone. A respawn keeps the pilot's mech charge too (`Match.giveHeld`):
  retail's pilot keeps it through a death (n132 adds to it while she is dead), and here a respawn makes a new pilot, so the
  new body is sent the game's set-charge message (message.ult_set, 0x14F2), the pilot keeps it and passes it to her mech once
  it is there (0xB49 n28 to n30); a death in the mech keeps the mech's own, and Echo driving a copy keeps none. The controller
  graph's sender of 0x14F2 (0xC90 n274) is for a hero change and waits on the master's #32271, which no graph writes and the
  server does not set, so it stays silent. A write into her #2511e at the start would be lost, as her first frame copies the
  mech she has not called yet (0x26A n147). The spawn message (0x13), which the graph and her pilot take, is not sent to
  players' bodies.
- The charge is the body's the controls drive. The client shows the #342e and the cost of that body, so in her mech D.Va's meter
  is the mech's (Self-Destruct, cost 1540) and the pilot's (Call Mech, 319) is not on screen. The engine's "damage dealt",
  "healing given" and "eliminated" go to the script of that body (`combat.steeredScript`), and the test command fills it
  (`Match.FillUltimate`). Both went to the parked pilot's script before: the mech charged only 5 a second, the pilot's meter
  filled unseen and showed full the moment the mech let go (live session 2026-10-15, `admin ult` in the mech did nothing
  visible). Written, not checked live. HYPOTHESIS: the game's own Set Ultimate Charge (Workshop graph 0x1DAB) writes
  every entity of the player (C++ `dva.md` section 5), so the pilot's would be filled as well; refuted by a live `admin ult`
  in the mech that shows the pilot full after the mech ends (the server fills the driven body only). Not reproduced
  offline: the report that the meter stayed dead after switching hero (a Reaper charges from damage right after a D.Va).
- The answers to the tag test (STUConfigVarDoesEntityHaveTag) and the hostility test (STUConfigVarIsHostileTo) reach every graph on a body, not
  0x0B8B's alone (0x01CF n186 and 0x05AD n112 and n136 among them), as the client answers them from the same tags.
- The scored event STUStatescriptActionGainedScore is the On Fire score (`nodes/score.go`) and, since LeSqueed's vm-casc-parser commit
  051b82d5 came over (the parity pass's rule: vm's reading stands where the client does not refute it, and the
  class has no node code to refute it), also the ultimate's charge: its points go to the target's body as message.ult_charge
  with its amount (`match.chargeUltimate`), which 0x0B8B adds times the rule 9532. The client settles nothing: the class has
  no node code (its STU type is for its data alone, 224 bytes; the server-only action family). The
  data splits it (d28 cache, 42 nodes, none client-only): 13 name the identifier 0x0D8...805 with an amount that is a share
  of a damage variable (0.02 to 0.05 times #337, the damage the game message 0x11 hands the barrier graphs 0x96, 0xFC,
  0x256, 0x636, 0xBD8, 0xD5D, 0xEE4, 0x156C, 0x1A2A, or #6584 in 0x2CC, 0x3A3, 0x1D02: menkai's barriers.md reads it as the
  ultimate charge of what a barrier absorbs), the others 15 other identifiers with whole points or none.
  HYPOTHESIS (open): every identifier charges the ultimate, the whole-point ones too, which the identifier's meaning (no
  other record of the install names it) would settle; refuted by a scored event of another identifier whose charge a
  retail recording does not show. The points (STUStatescriptActionAIFabricateDPSDamageEvent)
  and the Play of the Game scores (gap-engine-orders) drive no board and no charge: the client shows no field for them.

## gap-hosting

Written, not checked live on this line (D5, MERGE-LEDGER.md G1). `openwatch host` takes the explicit IPv4 bind, the
advertised address and the source URL (D6); the password sign-in, the lobby and the game listen on the bind, login service
and the admin surface stay on loopback, and the advertised address is the one the welcome, the referral, the lobby's
handshake and the game's hand-off name. Each sign-in draws random connection keys; a recorded real-client fresh-key
proof remains open. The advertisement supports forwards that preserve external/internal port numbers. One explicit
address serves remote peers including LAN peers; using a public address from the same LAN can require hairpin NAT. The
two-option launcher (`Start.cmd`, CONNECT.md) uses a wildcard bind so the host's own ordinary local play still reaches
loopback. A specific LAN-interface bind is for remote hosting and does not support the ordinary loopback-only
`play --no-server` path.

What ran: TripleFault's commit d7b6307d (PR 70, this repository) reports hosting and joining verified on two PCs on
2026-10-19 with his build. This line carries more (the data pack, the install add-ons, the DLL's policy routes, the
end-to-end check), and no live session of it has run `host` and `join`. The end-to-end check plays offline matches and
does not reach the listeners.

A server that runs without the install (a data pack, `serve --pack` or its own `local/cache` and `local/collision`;
gap-graph-install) is what a host on a PC without the game runs: games of other PCs sign in by password and need no
game executable of the host's PC. Run on 2026-10-19 with the program of this merge (a scratch sign-in client, no game):
`host --advertise <this PC's LAN address> --source-url...` with no game named (the graph data and collision cache made earlier), listened on
0.0.0.0 for the lobby, the game and the sign-in, and a password sign-in from that LAN address was welcomed with the
advertised addresses and the source and opened a sealed channel, while a wrong password was refused; no real client has
joined it, and the lobby and the game server beyond the sign-in were not reached.

The package id the OWS3 channel carries is compared with the server's own add-on package to tell a joined game that has
an install add-on's change (D42, gap-install-addons); that part is written, not checked on two PCs.

## gap-launcher-injection-tests

The launcher's test that starts a stand-in game and loads the DLL into it as the launcher does
(`TestTheRealDLLPutsThePolicyInForceInAGameBeforeItRuns`, `internal/launcher/windows_test.go`) was stopped by Microsoft
Defender's behaviour monitor on the machine the work is done on, so the gate runs it only when asked (D28) and its line
reads `injection tests: off (D28)`. It has not passed in a gate run here; run by hand on 2026-10-18 with
`OW_INJECT_TESTS=1`, it passed and was not stopped. What the policy refuses does not depend on it: the same stand-in
loads the DLL itself and tries every route on every gate (`TestEveryRouteOutOfTheGameIsRefused`); only the launcher's
own steps (the suspended start, the remote load, the start before the first instruction) wait for it. The program that
takes those steps with the real game (`openwatch play`, and a probe built on the same package) was not stopped in any
of the fifteen or more launches made, so P1 does not depend on it.

## gap-replays-view-http

The Replays tab's View fetches the stream from the root the login's 51804 names (`internal/replays`, DESIGN.md "Replays: whole
matches"). The client was only seen to fetch it over https, from a proxy that ended TLS in front of the route; that it takes a plain
`http://127.0.0.1:13728/` root is HYPOTHESIS, so the scheme is a setting (`--replays-scheme`, http by default). Nor is it known whether
its download goes through WinHTTP, which the DLL refuses unless asked (`launcher.Request.HTTPSessions`): `play --replays-winhttp`
allows it, off by default. Decided by one in-game test: a match, then Career > Replays > VIEW, with the DLL's log beside the
route's log line for `manifest.json` (none means the fetch never left the game). Also unproven on this server's recordings: that the
viewer plays a reel file written uncompressed with a 0 at header +4 (the manifest then names the target build), and that the first
snapshot with more records than the first one is the first with a player's body (`replays.firstPlayerKeyframe`, INFERRED from the
recordings it was measured on).

Seen in a run of the game (2026-11-09, the same route and stream with an earlier recorder): VIEW fetched the manifest and its chunks from the plain http loopback root through `play`'s allow line, with no WinHTTP setting. A proxy root (`--replays-url`) and remote `join` still need a run in the game.

## gap-replays-join

The password sign-in's authenticated welcome gives `openwatch join` the replay root URL when replays are enabled.
The lobby sends the same route in 51804 for that lobby referral. The launcher adds the permitted addresses and port for this route.
Tests cover the endpoint, lobby message and launcher rules. Playback on a 1.74 client over remote HTTP, HTTPS or SSH still needs a run.

## gap-launcher-join

`openwatch join` signs in with a password and carries the game's login service streams in sealed channels (D38); a real
client joined on the same PC in PROOF.md P2. OWS3 authenticates the exact welcome, session ID and transcript before
using its endpoints. Local login-service (`cmd/openwatch/bnet_proxy.go`) and lobby JAM (`cmd/openwatch/lobby_proxy.go`)
filtering proxies sit between the client and the remote server, enforcing protocol allowlists, endpoint pinning, consent
gating, and Warden blocking (backed by a runtime guard in `dll/warden.*`). The launcher selects a local IPv4 route without
sending a datagram. The DLL moves UDP binds to that interface while TCP and the default policy stay on loopback;
destination restrictions (including explicit deny rules for proxied remote ports) remain in force.

The channel's first authenticated frame carries the joining launcher's applied package id, 32 bytes, all zero for none.
Our `join` sends the id of the package of the install add-on whose change is on its PC's install (D42; zeros when none is
on or the add-on names no package), and the server counts the game as having that change when the id is the one of its own
applied add-on's package (gap-install-addons). Older sign-in protocols are incompatible, so both peers must update. What
has run is in gap-hosting.

## gap-local-access

Closed by D39. The server gives `local` an access list of the user and the system alone at each start, and does not
start on that folder or on a secret file in it that another account owns; `openwatch admin` and `openwatch account`
refuse such an address file without connecting. Tested offline, under a drive root that lets every signed-in account
modify its files: the list on a new folder and on the files and folders already in it, a start that leaves the folder
the user's alone, a start refused for each secret file another account owns, and a call refused. Read on this PC after
the server's starts at 4a1f19f: its local folder lists only the system and the user, and the files and folders in it
inherit that.

## gap-launcher-orphan

Closed but for one instant. The launcher puts the game, at its suspended start, in a job whose processes end when the
launcher's handle to it closes, as it does when the launcher ends, however it ends; it logs a warning and goes on if the
system refuses the job. Shown at 4a1f19f: the real client's launcher killed while the game ran, the game ended with it
(PROOF.md, P1). Tested with a stand-in: a launcher killed while its game is suspended takes the game with it within 5 s.
Left: a launcher killed in the instant between the game's start and its placing in the job leaves it suspended.

## gap-install-addons

Written, not checked live (D42). The hooks, the journal, the snapshot, the delta check, the restore and the refusals of
`play` and `join` were run end to end only on a fake install (16 buckets of two `.idx` versions, four archives, two
configs, the shmem pair) with a stand-in add-on that patches the way install add-on tool does and with modes that misbehave: an
undeclared file, an `.idx` that changes size, a death in the middle of the `.idx` before `.build.info`, the core
itself killed in the middle of an apply, a file its revert does not know, the repair marker, a program of the install
running, the game moved to another install. Each ended refused or recovered with the install byte for byte as before;
the run and its report are kept outside the repository. Then, on 2026-10-16, the whole cycle ran through a server's acts
with TripleFault's install add-on tool (built from the optional events add-on 046d8c6f) and his package, on a copy of the user's 1.74 install (its
33 archives hard linked, which install add-on tool only reads and the core never copies; everything else copied): the full check
(665 files, 83 s, making the install's manifest), the apply (20 s: 16 files changed, `.build.info` and 15 `.idx` at
their size, 2 added, `data.033` and one build config), the full check while applied (667 files, 61 s), the add-on's
33 event presets offered only while applied, the revert (5 s), the install's files and folders as before, and the full
check after it (665 files, every one as it should be); the user's install was hashed before and after and did not
change. That run found that a revert hook which removes its files left the folders the apply made for them
(`config/b1/f1`); the core now removes them. Not shown:

- No run with the real client: what the client does with the patched storage is the add-on's (TripleFault's
  optional events add-on, written, not checked live on our side).
- install add-on tool's status hook prints `patched=true package=...`, not `applied`: an apply of it cut short is always taken back
  at the next start, never kept.
- An install add-on's events run for a client only when its own install has the change, decided at its sign-in: a game of
  this PC on this PC's journal, a joined game by the id of its add-on's package against the server's (D42, DESIGN.md). A
  server started with `--pack` offers the events of the add-ons whose folder of the pack holds their presets and the id of
  their package (`openwatch data build` writes both for every enabled add-on that names `event_presets`), whether or not it
  has the install or the add-on in its `addons/`: a joined game counts when it says the pack's id, a game of the host's PC
  (`--pack --game`) when its install has that add-on's package applied. Run offline with TripleFault's real package and
  a sign-in of our own that says a chosen id (an end-to-end check kept outside this repository). Shown in the game on
  2026-10-19 (the session of gap-graph-install: `join` to a pack server with the optional events add-on applied on the game's install):
  the game signed in and was sent the event. Not shown: a game without the change on a pack server (it is shown 1.74's
  edition, written below) and `localPatched` with a pack (a game of the host's PC, `--pack --game`).
  A client without the change is shown 1.74's edition of the event's Kind instead (DESIGN.md), the same record and cards as
  a profile running that 1.74 preset gets; which the game shows for it is as unshown as `lunar` itself (no live session has
  shown a login with `lunar`). Written, not checked live: the end-to-end check (`TestEndToEndArcade`, rules
  `event_unpatched_sent`, `event_unpatched_fallback`, `event_unpatched_invented`, `event_patched_missing`, `event_stock_lost`) runs the server's lobby with fake clients whose sign-ins say they have or
  lack the change, and with a stand-in add-on; no two-PC session has joined a game with and one without the change, and
  `openwatch join` sending the id and the server comparing it with the real `openwatch.res` was not run. The add-on's
  `addon.json` must name `"package": "openwatch.res"` (a file of its folder; the add-on is not distributed with
  OpenWatch), else no joined game counts as having the change and only this PC's games are sent the events.
  HYPOTHESIS for what a client without the change does with a record of celebration 0x200: errors or shows missing
  scenes; refuted by a joined client without the change that shows the event; the filter makes that session unnecessary
  but a session that sends it on purpose would show it.
- The flag is judged once, at the game's sign-in: an add-on enabled or disabled on the server while a joined game is in
  the lobby changes what the server offers (the journal is read at every use) but not what the game is counted as; the
  game counts again at its next sign-in.
- Whether a game of this PC that login service or another program started has the change is the journal's word for this
  PC's install, whether or not that game was started by OpenWatch.
- The full check compares with `install-manifest.txt` in the install's record folder (DESIGN.md, "Add-ons that change the
  install"), which, with no client manifest on the PC, is made
  from the install the first time it runs: it finds what changed since then, not what differed before. On the PC the
  work is done on it read 665 files, 27.8 GB, in 72 s, twice (read-only, 2026-10-16), and 61 to 83 s on the copy
  above; the quick check's record took 31 ms (36 files hashed). Since the full check keeps its own record (D42), a
  switch's check read 36 files in 20 ms on that install after a first read of 71 to 86 s (read-only, 2026-10-16, with
  the program of this branch and a scratch harness, not through a switch: no apply ran). Not run: the server's own start
  of `openwatch addons prime`, the launcher window's, and a switch that waits for it; only the command and a `verify`
  that waited for it ran. The record trusts size and time (see the next point).
- No server has run `addon.restore`; it and the refusals of `play` and `join` ran only as commands on the fake install.
- The record is kept per install outside the OpenWatch folder (D42): written, not checked live. The move of a record an
  older version kept in `local/addons`, a replaced OpenWatch folder, two folders on one install (one hanging apply and the
  second folder's refusals by the lock), two records that differ and a record of another install were run end to end with
  the programs of before and after on the fake install (87 checks, the report kept
  outside the repository); the real record of the user's 1.74 install (a journal of about 250 KB, its snapshot, the full
  check's record) has not been moved, so how long its first move takes on a real disk (each file is synced and hashed on
  both sides) is unmeasured; a server that starts while an older version's program still runs from the old folder, and
  the launcher window's own start of `openwatch addons prime` on the new place, were not run. The lock files
  (`<key>.journal.lock`, `<key>.check.lock`) stay beside the folders once made. A game launched from an OpenWatch folder
  that does not have the add-on installed leaves its change on (D42, the user's decision of 2026-10-19) and a server
  from such a folder offers none of its events: run only as `play`, `addons prime` and `addons off` on the fake install,
  no server and no game; a folder with the add-on installed and disabled still reverts it.
- A file the quick check does not hash (an archive) is judged by its size and time: a rewrite that keeps both is seen
  only by the full check. The full check made at a switch takes a file whose size and time are the record's as already
  checked: only `openwatch addons verify` (which ignores the record) and the record's 30 days see such a rewrite. Shown
  on a small install: it goes unseen by the switch's check and `verify` finds it.
- The game started outside OpenWatch (login service, its own executable) while an add-on is applied reads the patched
  install, and nothing stops it. HYPOTHESIS: the client writes nothing in the install but the shmem pair while it
  runs; refuted if a quick check after a live game finds another file changed.
- The core puts back only what it copied; a change of an archive or of another file outside the copy ends in needs
  repair until the user removes or repairs it.

## gap-addon-package-size

Not a defect today: no add-on that needs more exists. An install add-on that adds a great deal to the install, such as
whole maps (several GB), is refused, in three places, and past the size there are two design questions with no answer:

- **The package.** An install add-on's storage package is capped at 512 MB (`maxPackageSize`, `internal/casc/package.go`,
  TripleFault's format: it also bounds the assets' total once decompressed), and `casc.PackageID` (`packageBody`) reads
  the whole file into memory to check its digest. The server asks for the id at every sign-in, so `app.packageID` keeps it
  per package file while the file's size and time stay (`internal/app/addonacts.go`); the cap and the whole read remain.
  Raising the cap means reading and hashing the package in chunks instead of whole, a change to TripleFault's format code.
- **The snapshot.** The install's snapshot copies at most 512 MB of the files an add-on says it modifies and of the
  storage's metadata (`maxCopied`, `internal/addons/install.go`), so an add-on that rewrites the game's large archives is
  refused at the apply (`snapshot`, `installguard.go`); the files it adds are not copied, and a revert deletes them.
- **So** an add-on that brings whole maps is refused today.

Beyond the size, open: the server would need the new map's data, and that `openwatch data build` reads the patched
content of an install with the change applied is a HYPOTHESIS, refuted or confirmed by a data build on a patched install
that lists the new map. And a map only some players have has no per-player fallback like an event's 1.74 edition (D42):
a game without it would have to be kept out of that queue, which nothing does.

## gap-launcher-hook-failure

A policy hook that fails ends the launch before the game runs: the launcher ends a game unrun for each failed or short
answer. Written, not checked: no test makes a hook fail, and no run of the real game has shown it, as no hook fails on
this PC and a run cannot make one fail without changing the system's DLLs.

## gap-relay-broken-pipe

When the pipe to the server breaks (the server stopped or was restarted), the relay tells the client its sends went out
and its receives found nothing, as the published relay does: the client keeps a dead login service stream and does not sign
in again until it is restarted. Telling the client of the break, as a real TLS stream would, needs a run to see what the
client then does. Seen in a run of a joined game: after a kick the client dialled login service again, join's channel was
refused and the pipe closed, and the relay then counted failed receives at about 86 a second, logged at each power of
two, until the game was closed.

## gap-relay-frame-rate

The relay's effect on the client's frame rate has no line of record yet (P5). Two runs measured it while other work
loaded the machine (22 to 29 per cent of its 24 logical processors in the windows read): the game's own counter read 59
and 60 in the menus and 294 to 302 in hero select and in the Practice Range (the game's cap is 300), with the login service
stream closed and with it open, and the server counted the client's command frames at 62.1 to 63.0 a second (the full
rate is 62.5; 576 samples in the two runs' server logs, none below 62.0). The game used 2.4 processors; the relay's own
scan thread 0.12 of one (a scan of 4.4 GB in about 0.7 s, every 5 s or so), which D33 has since stopped once the dial's
stream is swapped. P5 waits for a run on an otherwise idle machine.

## gap-wine-proton

OpenWatch showed a native Linux `host` and a Proton `join` of the 1.74 client on one machine. The run used
GE-Proton 11, SteamLinuxRuntime_4, a MinGW `openwatch.dll`, `tools/OpenWatchLauncher`, and `--password-file`
(docs/LINUX.md). Do not use native `serve` with Proton `play` on the same machine. Linux has no local game peer
lookup, and loopback Admit does not see the Wine game. coolekuh's PR 64 (`lucio`, commits 5b215a8b and 14461d19,
both taken) also reports GE-Proton 11 starts that signed in after the DLL changes.

The DLL under Wine:

1. Wine's ws2_32 has no `WSAConnectByList` and no `GetAddrInfoExA`. Those hooks are optional, like the five DNS hooks.
   If the export is missing, the install skips the hook. The launcher's floor `PolicyHooks` is then 49. On Windows both
   exports exist and are hooked; the answer still reports 56 hooks.
2. Wine puts heaps low in the address space. The relay scan starts at the lowest application address (0x10000) on every
   system; with Bottom-up ASLR off, Windows also puts the heap below 1 TB.
3. Unreadable memory is read with `ReadProcessMemory` on the process, on Windows and Wine. PR 64's author traced most
   Proton start deaths to the old `__try` around `memcpy` (Wine +seh, `openwatch.dll` relay scan thread).
   This repository did not see that trace.

Still open: Wine without that GE-Proton and SLR setup; other Wine builds that lack a required policy-hook export (the
launch ends by design); the cost of those reads over the client's ~2.5 GB heap; how far a Proton `join` goes past
sign-in in a full match (see also gap-hosting).

## gap-relay-one-build

The relay checks the locally prepared client profile (`local/client_profile.json`, generated from the user's own
executable); on any mismatch it swaps nothing and its log says which value differed. The launcher refuses any
mismatched executable in any case.

## gap-policy-paths

The runs of the real client drove its start-up, its login, its main menu, the Practice Range and, in one run, the store,
the patch notes, the hero gallery, the loot box, the league screen and the team voice chat's button. At
start-up the client asked for external vendor CDN, content-delivery, and telemetry hostnames as well as the name of
this PC, and each was refused and logged; the patch notes asked for external content delivery again (refused; the screen
said "AN ERROR HAS OCCURRED"), and the voice button asked for
nothing (the voice component waits for a channel the server does not give). Its UDP socket on loopback port 4242 also
tried to send to the multicast address 224.0.0.5 port 4242, which was refused. Not driven: a crash report and the news
page. The hooks are on the exports of system DLLs: a call made straight to the system's lowest layer
(`NtDeviceIoControlFile` on a socket, ntdll's `NtCreateUserProcess` to start a program), to a Winsock provider's own
functions, by code the game maps itself, or by another process on the game's behalf (BITS, a COM server) is not seen.
HYPOTHESIS: no module the client loads calls those; a module of the client's that imports one of them refutes it.
Joining a multicast group (`WSAJoinLeaf` on a multipoint socket, `setsockopt` with `IP_ADD_MEMBERSHIP`) is let through:
it makes the system send an IGMP report on the local link, not a datagram to a host, and a datagram to the group is
still refused (shown alone and in force by a probe of 2026-10-18; the stand-in does not try it). Ten ways of starting a
program are left open: kernelbase's own `CreateProcessW`/`A`, `CreateProcessAsUserW`/`A` and `CreateProcessInternalW`/`A`,
and kernel32's `CreateProcessAsUserW`/`A` (with no token) and `CreateProcessInternalW`/`A`, which reach kernelbase without
passing a hooked export: each started a program with the policy in force (the stand-in, 2026-10-18). The user's decision
(2026-10-18) is to leave them unhooked: kernelbase's `CreateProcessInternalW` is undocumented and every program start of
every module in the process, drivers' and overlays' among them, passes through it, so a hook there risks new failures,
while the evidence is that the client does not use them. In the DLL's logs of the 11 live sessions of 2026-10-15 to
2026-10-17 (every "policy: refused" line about a program, 83 game logs), the only program start was `CrashMailer_64.exe`
through kernel32's `CreateProcessA`, which the hooks refuse; `the local client executable` imports only from USER32 and dbghelp, and
its three bundled DLLs (bink2w64, ortp_x64, vivoxsdk) import no function that starts a program (dumpbin /imports,
2026-10-18), though each imports GetProcAddress. HYPOTHESIS: the client never starts a program by these routes. Refuted by
a module the client loads importing or resolving one of them, or by a live DLL log showing a program started that no
hook refused. The stand-in does not try them, so the route run neither refuses them nor pins them as open. Every other route the
policy guards, and the exports and libraries that lead to them (WinINet included), are tried by the launcher's stand-in
run on every gate (DESIGN.md); service discovery, multicast and raw DNS queries and NetBIOS among them, none of which
was seen called in a run of the client. Two refusals it cannot reach: an accepted connection from a peer off loopback
(the policy keeps every listener on loopback, and Windows refuses a connect to 127.0.0.1 from another address), and a
send on a socket connected to a host off the list (every connect to one is refused).

## gap-client-log-refusals

The client's own log records an error for each name the policy refuses (the resolver's and the downloader's lines),
besides a pair of path errors it writes without the DLL. P6's "the client's own error log stays empty" cannot hold while
the client is kept off Blizzard's hosts; it is read as: no error other than those.

## gap-settings-second-file

The launcher changes the name of the interface settings file as well as the name of the settings file, and reports both.
The client wrote the settings file under its new name in every run and wrote no interface settings file in any, so the
second name is changed but no run has shown the client using it.

## gap-ability-runs

A run of the game at 1f3a957 drove four heroes' abilities in the Practice Range. The client did not crash or freeze,
its error log held nothing new, and Soldier: 76's Biotic Field worked (the server confirmed the projectile and opened
the field; the client drew it). Not working:
- Reinhardt's Charge: the server does not move him forward. During the charge the client's camera showed a fixed
  place, then the charge drawn in the spawn room, and afterwards the view was put back where he had stood and faced
  earlier, losing the turns made since. His barrier meter read 0 of 1600 from the spawn on. The drawing in the spawn
  room was measured again live on 2026-10-17 (drawn at the spawn for 5.8 s while the client's mover charged): the
  client keeps a body's newest server state and takes a record of it only when the record's frame is above that
  state's, and the owner's create put its state at frame 0xFFFFFFFE, so no owner record was ever taken and the create's
  state was the one drawn. The create now puts its state at the tick, as the other bodies' creates do; the end-to-end
  check's rule `own_record_newer` holds every owner record to it. Written, not checked live.
- Reinhardt's barrier and Winston's dome: the server made each entity (and ended the barrier at its release, the dome
  only at the 120-second fallback) but the client drew neither.
- Tracer's Recall: the mover holds the body where the rewind began and stands it on the keeper's entry in the hold's last
  tick (`mover/rewind.go`), as the client's mover does: its rewinder eases only the drawn body, at the render
  rate. MEASURED 2026-11-14 (autotest recall_stopped, a temporary probe on): a server that eased the body along the
  ring had 59 move_mismatch rows a recall (the client one frame behind each), holding it leaves 1, at the end. The step
  still runs under the hold and only the place is pinned (`mover.pin`): with forward held the client's velocity went on
  from the input (-3.36 m/s, one walk step a frame), where a server that zeroed it had 58 velocity rows. Not checked: what
  another player sees during the hold (the owner's client only was measured), and the velocity of a hold over a moving
  carrier (the step's, kept after the hold).
The server logged 117 configuration values its scripts asked for that it does not compute, 17 node classes it has no
model for and 7 entity-filter questions it answers false.

A second run at b7a56d2 (with the statuses, presence and the gallery's handlers) again had no crash, freeze or new
line in the client's error log. Working now: the friends list (the Bot listed and online), the status dropdown
following all four statuses with the server's presence, the shop and the hero gallery, and Winston's dome ended by its
own script about 9 seconds after it was made. Still not working: neither barrier drawn and Reinhardt's meter at 0 of
1600 (made entities get no health from their maker's graph: gap-made-entities); Cassidy's Flashbang on a training bot
drew its flash but put no status on the bot (the statuses do not reach the training bots' scripts: gap-statuses);
Ana's Sleep Dart fired with no projectile of the server's for it and no sleep drawn.

## gap-ability-movement

- The free flight (`STUStatescriptStateFlight`, 6 nodes: 0x006E, 0x047E, 0x10DA, 0x1BB6, 0x1E41, 0x2EF8) flies the body while its state is on,
  for every body whose graphs have one (`driver.BodyScript.FreeFlight`, `match.trackFlight`, `mover.StartFlight`; after
  LeSqueed's vm-casc-parser commit c6a7e5c6), where one hero's module flew one graph's states 8 and 9 at a hand speed of 12.1
  m/s, an acceleration of 40 m/s^2 and a cap of 3 s (measured on that hero's boosters, not read). CODE: the modifier's
  velocity phase bounds the change of the velocity by accel_air x run_forward x dt; its wish
   is the movement input times the run speeds along the view's axes. HYPOTHESIS: the wish is a full forward input
  along the aim at the run speed with the tick's mods (the server does not read the input into it); refuted by a recorded
  boost whose speed is not its body's run speed under the state's mods, or that turns with the movement keys. The flight's
  end keeps the run speed (EndFlight) as before. Not checked live since the module went.

Reinhardt's Charge, the heroes' view locks, Tracer's Recall and Blink and the owner's body record are shown in match
scenes, not yet in a run of the game. Open: Recall's path during its hold (the spring is left as it was) and its slack
of 3.5 frames, fitted by another implementation to its runs and not yet verified in client runs; the blink's navigation fallback's
floor walk (gap-blink-navigation: the search's four parts are the client's, `mover/blink.go`, `blinknav.go`); whether a MoveTo skips the view step (only the mods
would differ, since the locks apply before it); the ground pitch's arcsine and its points turned by the yaw (both
sources' reading); the mods 25 and 27, which neither source models; the barrier's own value while it stands still, which
needs STUConfigVarGetEntityHealth (answered for a made entity since the pool evaluators; graph 0x95's own figure on the keys is 99.5%); three configuration classes left null (STUConfigVarGetEntityBasePosition,
where this server's reading and Gibraltar's differ; STUConfigVarGetGameValue, whose data the graph file did not hold; STUConfigVarGetMasterEntity,
answered by Gibraltar for its bots only; STUConfigVarDoesEntityHaveTag is answered from the bodies' target tags, gap-ultimate-charge); D.Va's pilot view held while her mech is called, which
only a test shows; and the owner's body record goes every frame for Reinhardt and Tracer only, where Gibraltar sends it
for six more heroes.

The mover runs velocity entries and caps after gravity and before its move (`mover/pushes.go`, the client's phase),
which the graphs' movement actions (`STUStatescriptActionMovementMod`: rolls, jets; `script/nodes/pushes.go`) hang for the frame after the action's
own, from the velocity the action read; the left and forward axes they read are answered for the body. The velocity operations of
movement states (`STUStatescriptStateMovementMod`: set `09F9B1FE`, add `56F54BF7`, multiply `09441550`, kinds 0 to 4) hang an entry from the frame
after the state's begin to its exit, in the same list: evaluated once at the begin, or at every update with `m_updateEveryFrame`; the
state's parameters 32 to 35 are caps and go there too, not into the mods (`match/mods.go`, `mover.TrackStatePushes`). A number
where the operation wants a vector (the Barrage holds the body still with a float 0) is taken in all three lanes (HYPOTHESIS for
a number other than 0, refuted by a recording where a non-zero number acts on one lane only). Written, not checked live. The
entries of kinds 2 to 4 are run matching how the client runs them (after LeSqueed's vm-casc-parser commit c6a7e5c6, read again
in the client): kind 2 turns the throttles toward the direction it makes of the facing (one state in the data, graph
0xd06 pos 76), kinds 3 and 4 push the velocity up to at least a speed after the kind-0 entries (the actions'
kinds 2 and 3 hang them with their own operation and vector, and: two actions in the data, graphs 0x12b pos 0
and 0x1513 pos 21, no state). Kind 1 is x and z alone, its vertical lane put back, of the velocity relative
to the carrier under the body (taken off at and added back); the client runs kind 0 on the body's
velocity with the carrier's, the mover on its own velocity without it (HYPOTHESIS that this differs only for a body on a moving
carrier under a kind-0 set or multiply; refuted by a recording of such a body whose velocity follows the client's). The steering's
atan2f, sinf and cosf are float64 functions rounded to float32 (HYPOTHESIS to the last bit; refuted by a steered command whose wish
differs from the client's in the last bit). Not done there: the state's clamp. Its component entry (`STUStatescriptStateMovementModOp_Base`, the role movement_mod.component) gives the mover a whole STUCharacterMoverComponent in place of the body's values while the state is on (`mover/component.go`, after LeSqueed's vm-casc-parser commit e94a48c6): the ball form of graph 0x1203 runs on its own run speed 10, ground acceleration 4 and friction. The thrust state (`STUStatescriptStateAccelerate`, Hover Jets) is a controller of the mover (`mover/thrust.go`): before the default velocity phase it adds `dt * vector` and takes off `min(a, a / S^2 * (v. U)) * U * dt` (the client's slot, read once at the state's begin, speed 9999999 when it names none); a rise lifts the body off. In a scene the body climbs to 9 m over its start by frame 151 and falls after, which is the figure the C++ server's test gave (written, not checked live). Not
verified in client behavior: the clamp's two bounds (taken as `m_minVal` low, `m_maxVal` high), whether a velocity entry also ends one frame after it starts, as a cap does (taken so). The cap tick
measures the lengths as the client does, the squared length times its refined rsqrtss. The time scale mod
(index 27, held to 0..100 by the mods' pass, and: `mover.time_scale_most`) scales the move's step.
The wall climb and Lucio's wall ride are one mover controller (type 3, `mover/wallclimb.go`), hung by the state class `STUStatescriptStateWallMove`
and by nothing else: `driver.BodyScript.Wall` finds a state of that class that is on in any of the body's graphs (the client's
class returns the controller type it hangs, dispatch tables slot), so Genji, Hanzo, Lucio and the RIP-Tire get it and no hero spec
names it. The controller is configured once, when the state begins (`driver.WallState.Fields`, hung by `mover.HangWall` and taken
off by `DropWall` when the state ends), with every field the client's configuration code reads, the two expressions on the owner's
variables included (`m_engageWhileOnGround`, the ground search, and an entry's `m_canEngageWhileMovingBackwards`, the side test: both true for the two climbing
heroes' graphs while their variables are unset, and the side test on for the tire's), so no hero table, no per-body cache and
no default configuration remain; the client's lean fields (all 0 in this build) are not read. The wall contact of every body is
the block's status 2 to 5 (`nodes.Movement.Word`, bit 8 of TrackMovement; there is no contact from touching a wall without the
controller), and the state class also writes the three output variables its node names (`nodes/wallstate.go`, the client's): every frame the state is on, the block's normal, side byte and status, or up, 0 and 1 without a block, each only
when it differs from what the variable holds, and kept from the clients (`driver.BodyScript.NotSent` and `ServerOnlyIn`) because
the client's state writes them itself. HYPOTHESIS: keeping them from the clients is right because the client compares with the
variable and writes it again after a correction undid the write, which is how reads (a compare against the variable,
not against a last word as TrackMovement keeps); refuted by a recorded owner frame whose #1207 differs from the client's own
after a correction. The answer keys do not move with the outputs (the three reports equal the baseline but for 007a).
The block is on the wire as the fourth optional part of the movement state (reader), and the records carry flag `0x80`
exactly where they carry it (`world.WriteMovement`), on every path that writes a body's state: the owner's corrections
(`correction.Movement`) and the records the other players' clients get (`match.movementOf`, which gave the flag the mover holds
and no block until now). Whether the owner gets corrections at all is the state its body is in (D44, gap-correction-per-state), a
separate gate: the block follows the controller, not the hero. Written, not checked live.
The values are the install's float32 figures, as the client holds them. The ride's parts a straight climb does not use (the
first cast along the velocity, the side, the corner probe and status 5, the anti-return, the held spring, the floor check, the
run along the wall) come from coolekuh's lucio branch (ledger) behind the entry's and the state's own fields, so an entry like
Genji's runs none of them. Written, not checked live (`settings_status.tsv`: `wall_climb` pending). Open:
 A recorded climb (match 2110942200819706699, ticks 6396 to 6460) has status 3 once, 4 for 63 ticks and 6, with the vertical
speed 4.5, 5.755, 7.25, 7.8 and then 7.8; the controller on the real body gives the same statuses and ends (`match/wall_test.go`)
but 4.5, 5.748, 6.996, 7.8, as it did before the controller was made one machine: its gain per tick is the acceleration
under the graph's mods less the ground friction (17.5 x 7.8 x 0.016 - 7.5 x 7.8 x 0.016 = 1.248), the record's first gain is
1.255 and its second 1.495, which the steady mods do not give (a mod that changes inside the climb, or no friction on the
first tick of status 4, not read). In a recorded ride
(match 8488527808610292947, ring B, ticks 4399 to 4414) the vertical speed falls 0.28 per tick in status 2 (5.439 to 2.917), is
held at 2.917 for the first row of status 5, falls 0.28 per tick again in the five rows after (4410 to 4414: 2.637 to
1.516), and the horizontal velocity is constant from 4403 on; the controller reproduces status 2 (`mover/climbride_test.go`) and
goes from 2 to 5 where the wall ends, and in status 5 it holds the vertical speed on every tick (no gravity). What was read:
 treats statuses 4 and 5 alike but for one call (not made in 5), its ways out with a false
return are the wall lost, the entry gone, the speed guard and the duration over, and the mover's default phase, which holds gravity,
runs only when no controller's stage returned true (`Mover_step`); the that picks the
function by status has no readable body in the corpus, so which status returns false is not read. HYPOTHESIS: the client's
status 5 hands the velocity phase back to the mover from its second tick on; refuted by a read of showing it takes
the stage for status 5, or by a recording where status 5 holds the vertical speed for more than one row.
 SETTLED 2026-11-15: the client works out the side (the block's byte) for every entry, and its first sphere cast is made
at once for an entry that is not held (the held term at, the sphere); the controller
now does both. MEASURED: run 20261115-061927-gw1_wallclimb, the client's side 1 on a straight climb (frame 4074), and with a ray
the server took the Practice Range wall's edge normal on the climb's second tick and lost the wall (frames 3721..3723). Statuses
3 and 4 also zero the air ticks with the jump and fall flags (at and; run 20261115-062853,
frame 3788). Still open: the ride's attach normal on a sloped facet or in a concave corner (lw1_wallride frames 2212 and
2731..2743; a step oracle on the client's dumped states agrees on the normal on 920 of 934 ticks). INFERRED: there the
client's first sphere takes an edge or corner contact where the engine gives the face, or its fan hits other faces; which
one is UNKNOWN without a probe of the fan's hits. Turning the fine fan the other way was tried and is worse. The ride
along a wall (modes 3 and 4) has no recorded step. The ride's scenarios run on the real body of the speed hero
(`match/lucio_wall_test.go`: jump held into a wall in the air takes it through statuses 2, 3 and 4 along the wall at
5.5 x 1.55 m/s and level; on the ground at the wall with the state on there is no contact and no attach), written, not
checked live. In them the body jumps off the wall at the release of jump, up at 1.15 jump speeds (6.9 m/s), with no new
press, where coolekuh's scenario pressed jump again after the release. The jump is the graph's own (graph `0x263`, node
numbers are `rid`): the ride hangs under jump's LogicalButton (n3), so the release ends it and the wall contact drops; n15 ->
n99 -> n95 then reads the hero setting `0x8058`, "Wall Jump on Release" (a `STUHeroSettingBool` on the hero's controls page,
default true, written to the body at its default by `writeControls`). n92 asks whether jump is held (`STUConfigVarIsLogicalButtonHeld`,
modelled: the held list the client's reads); at the release it is
not, so n93 pushes the body up by 1.15 jump speeds at once. With jump still held (the ride ended by another cause, e.g.
button 12 coming down, which the switch n100 turns into the abort of the state) n16 waits 0.2 s for the release and n17
jumps then; held longer there is no jump off (`match/lucio_wall_test.go`). With `0x8058` off the jump needs a new press
within 0.2 s (n97, n96), which the runtime runs as the graph has it. The player's own choice of the setting does not reach
the body, which runs the install's default (`gap-hero-controls`). HYPOTHESIS: button 12 is crouch (the option "crouch lets
go of the wall"); refuted by a recording where button 12 is another action.
The ledge grab is a second mover controller (type 2, `mover/ledge.go`), hung by the state class `STUStatescriptStateLedgeClimb` and by nothing
else, as the wall's is: `driver.BodyScript.Ledge` finds a state of that class that is on in any of the body's graphs (the
client's class returns the controller type it hangs, dispatch tables slot, and its slot, configures it), so the
two climbing heroes and the RIP-Tire get it and no hero spec names it: the `abilities` list of the specs and the mover's named
abilities are gone, and so is the wall controller's call of the finder. The controller is configured once, when the state begins,
from the node's seven fields (`mover.LedgeConfigFrom`, the float32 arithmetic of; the three nodes of this build hold
the same numbers), and `match.trackLedge` hangs and drops it as `trackWall` does the wall's. Its velocity stage is the client's
: it probes for a ledge at every step its block is not grabbing, so it needs the forward key (more than 0.004) and
nothing else starts it, and a body falling beside a ledge with no wall hang grabs it, as the client's did in session 9 (tick
6492). A grab sets the block (flag `0x20`, status 1), lifts a body off the ground, sets its air ticks to 0 and brings the feet to
the point at the elapsed share of the path at once, at most the block's speed (7.5 m/s: ring B has 7.500 on the first step of
every grab), a quarter of it when the path is done and forward is let go; the step that finishes the path ends the grab (status
0), so the status is 1 for the steps before that one. The stage takes the mover's friction, acceleration, cap and gravity from the
step; the statescript's velocity entries and caps (`mover/pushes.go`) run after it, as the client runs its velocity modifiers
after the controllers' stage. It runs before the wall's, and while it grabs the wall's does not run (H-L3): the wall block stays
where the grab found it, and the fell flag, the ledge flag and the counting air ticks are the grab's.

What the graphs and the wire get from the block: TrackMovement's bit 7 (the client's tests the block's status for 1)
and so the variable #474 follow the status 1, written by the graphs' own TrackMovement like the wall's bit 8, and the owner
frames carry the server's value. The state class also writes the three outputs its node names (`nodes/ledgestate.go`, the client's): while the block is grabbing, the edge point (#1630) and the yaw (#1631) the finder keeps in the block
(`mover.ledgeEdge`, the client's: a cast from 0.6 m out of the wall to 0.06 m into it at the mean of the fan's hits,
raised 0.05 m at a time while it hits, whose last hit is the edge, and atan2 of minus the normal's x and z), and the edge's
height over the path's first point where a node names a variable for it (none of this build's does); else a zero vector and 0,
each only when it differs from what the variable holds, and kept from the clients with the wall's (`driver.BodyScript.NotSent`
and `ServerOnlyIn` read the output fields of every controller class). A ledge state is sent like
any other state. MEASURED (live 2026-11-19, ledge probe): the client's stage calls its finder only while the state is on and the movement state has the block (flag 0x20). While the server held the state back
until its own grab, the client never ran its finder and took each grab from the correction; sent, the client finds the same
grab itself, and the Hanzo and Genji climbs and double jumps and the RIP-Tire have no visible row. The block is on the wire as the sixth optional
sub-structure of the movement state (`world.ledgePart`, the reader called after the climb's and the
turn rate's), and the records carry flag `0x20` exactly where they carry it: the status byte; the duration, the time gone and the
speed on the 1/256 grid (the flag passes is 0, not the 1/1024 the C++ docs took); the edge point grouped on
the 1/256 grid; the yaw as a raw float (the quantised forms of are not written); the number of points and each point
as raw floats; the integer at (meaning not read) goes as 0. So a server whose mover grabs sends the grab in its
corrections, where the recorded servers' records had no block and the client grabbed again from each. Written, not checked live:
a record the client reads in another order would shift everything after the block, so the first live session with a grab is the
check, and `world/ledge_test.go` pins the bits to the reader's order, not to a recording.

The path is the client's (2026-11-19, `nav.Grid.LedgePath`): the finder's steps 1 to 5 of with the node's numbers
(step 5 also tests a byte of the cast result, whose meaning is not read, and the finder does not), then the landing put on
the walkable set and moved one voxel back from its leaf's ledge faces, one voxel up, the voxel search from the feet
(`Grid.SearchVoxels`) and its turns (`WayPoints`), the first point the feet and the last a voxel lower.
MEASURED (Hanzo's climb onto the Practice Range wall, ledge probe run 20261119-160255): the client's block holds the 5 points
the server's test (`nav` package) now builds, and the duration 0.5435 s. HYPOTHESES: a brick of the free volume is one leaf
(the client keeps up to four apart and links them); the search's two region checks pass.
MEASURED (runs 20261119-182722, -182803, -182844, no probe): the client moves on the tick its finder finds, as the server does,
and the grab's every frame is within 1 mm of the server's (left: the time gone and the edge on the wire's 1/256 grid); no
visible row. A ledge probe that hooks the stage must not read or log before it calls the original: the stage takes
its step in xmm3, and a clobbered step held the client one tick (runs 20261119-161533, -163747), which read as a client hold.
A mover with no navigation keeps the straight line. HYPOTHESES: (H-L1) the begin's gate (which asks slot +8 of an object the
movement component holds, or bit 19 of the component's word, before it builds the controller) is true for every body that
can take a controller, so the class alone selects; it is true for the recorded Genji (the block is present on his rows); refuted
by a recording where the state is on, the body is a plain hero and no ledge block works, or by reading that slot. (H-L2) The
configuration is read once, at the begin (has one caller); refuted by another caller of slot on this
class. (H-L3) When both controllers are hung the ledge's stage runs first and, while it grabs, the wall's does not run: ring B, ticks
11376 to 11386 of match 7032363081772344871, has the climb block at status 4 and the ledge block at status 1 throughout, flags
`0x4a9` with the fell flag set on every row and the air ticks counting 0 to 10 (the wall's stage at status 3 or 4 clears the fell
flag, which makes the next tick's air ticks 0), and speed 7.500, not the climb's 7.800; the order and the skipping are one reading
of that (the client's list order, or a stage loop that stops at the first controller that takes it); refuted by a recording where
both hang, a grab is found and the fell flag clears or the velocity is the climb's. (H-L4) Every grab length in ring B (6 to 12 ticks) is a lower bound, because the next
row is a server state with no block; refuted by a match whose server ran the block. (H-L5) The straight path moves the landing by
less than a voxel (0.25 m) and a grab's length by less than three ticks for ledges like the recorded ones; refuted by session 9's
second point (57.874, 9.269, 4.626) if the landing differs by more. (H-L6) The same code hangs the controller on the RIP-Tire's
mover, and the tire's state is held back from the client like the heroes' (it was sent before, having no table entry); refuted by
a recorded tire against a ledge.
The double jump is the graph's alone: the mover had its own (a hard-coded 7.5 m/s on the press, once per landing, with a coyote
rule of 2 ticks) and it is removed, since the client has none. In 22 of 22 double jumps of the recorded Genji matches
(1992080653598936648, 2110942200819706699; ring B of the movement sampler) the vertical speed goes from the plain fall straight to
9.0 in one tick (the tick before is the plain fall, 0.28 less than the one before it) with the flags 0x405 -> 0x4a9 (jumped lost,
fell gained: the lift-off of a velocity entry), never through 7.5, and the feet rise by 0.1436 m in that tick, which is what the
server's body now does (match 1992080653598936648, ticks 11660 and 11661: 1.796 to 9.0 m/s, 13.625 to 13.769 m).
What is left open: the flags of the tick after (the client keeps 0x4a9 over the following ticks, the server 0x409; 0x20 and 0x80
are not read), and whether the client's own mover treats a press within a few ticks of leaving an edge as a first jump, which
the graph does not do (its button listener waits 0.1 s after the body is off the ground).
The mover takes a knockback (`Mover.Knock` and `KnockFrom`, `mover/knock.go`) as the client's receiver (`Mover::knockback`) does in the branch its one caller takes: (at, the receiver's only code reference) reads each
velocity from a queue the server fills and passes r9b = 1, frame offset 0 and 5th argument 0, which every push of the server's
(a ModifyHealth package's, `Combat.knock`, and an explosion's own, `Combat.knockSelf`) is. In it (CODE) the receiver adds the
velocity times the knockback scale on the next tick (a one-tick velocity entry, target 1) and hangs a movement mod:
the ground deceleration (index 4) multiplied by `mover.knockback_decel` (0.01), priority 0, through into the mods'
list, for `mover.knockback_time` (0.32 s, trunc(20.48 + 0.5) = 20 ticks),
which folds with the statescript's mods by priority, then start. It writes no knockback frame (the
movement record's `+20`), gives the ground no air acceleration and opens no air window: those are the mods' pass's windows
(`mover.knockback_air_micros`) and their expiry, which run only while
 is set, and only the other branch (r9b = 0 with the 5th argument set: a velocity entry of target 2 and `[rsi+0D54h]`
at) sets it, which no caller takes. So the server's records carry no knockback frame and TrackMovement's bit 10 stays
clear after a push; before, the server sent the frame, cut the ground's deceleration to 1% by overriding every mod and gave the
ground the air acceleration for 20 ticks and plain air deceleration for up to 63. The push is scaled by the knockback scale
mods (index `0x1A` applied to 1, at least 0, kept at) of the tick before it, read by the
receiver at, and a scale of 0 or less hangs nothing (CODE). HYPOTHESIS: the push's mod sorts
before a statescript mod of the same priority and start (the client breaks that tie by the entries' 64-bit ids, the receiver's
from the mover's counter; refuted by a recorded push on a body under a statescript mod of index 4, priority 0, that
sets or adds in the same frame). Not modelled: a push that arrives while the mover is held (it is dropped), and a rewind of the
mover (a Recall) that would take the push back.

The held flight of every MoveTo on a body with a mover (the install's 15 MoveTo nodes) is the mover's (`mover/pull.go`, the client's
modifier class 1; `nodes/heldflight.go`, `driver/held.go`), after LeSqueed's vm-casc-parser commit c6a7e5c6: the state's enter
 hangs the modifier whenever the body has a mover, and m_robustDstResolve only decides
the destination: with it (graph 0x5A pos 2 and graph 0x1DB pos 4) the capsule is cast toward the point moved off the surface
(`mover.CapsuleOffset` at, `mover.CastCapsule`), without it (the other 13: graphs 0x6E
pos 1, 0x1C9 pos 0, 0x232 pos 55, 0x26A pos 85, 95 and 200, 0x65E pos 0, 0x9BC pos 6, 0xB27 pos 18, 0xCCE pos 3, 0x11F1 pos 6,
0x142C pos 16, 0x2EF8 pos 1) returns the point itself and nothing refuses it; protocol notes
movement-abilities.md "StateMoveTo" reads it the same way. The mover flies it from the state's frame + 1, the state ending on the
mover's status 2 or 4 in the same frame. A training bot's MoveTo is flown the same way, by its flight's mover (`match/botknock.go`
holdBotPull, 2026-11-25): through `World.MoveToward`'s rays a hooked bot stopped at any curb 0.35 m or higher. A MoveTo on a world
with no mover at all (a made entity's) runs as before through `World.MoveToward`.
Written and tested in units, not checked live. Open: the unflagged MoveTos, flown by `World.MoveToward` to their raw point
before, now fly the pull's way (the configure's speed, acceleration, slow-down distance, sideways bleed, progress and stuck
tests and exit caps); none was checked against a recording; HYPOTHESIS: the size scale is 1. multiplies the stance's height and radius
by mover, which the capsule resize takes from, the mods' scalar of index 12 held to 0.1..20
; the mover runs no mod of index 12, which three movement states set (graphs 0x1C7 pos
159 and 0x1537 pos 217 from entity variable 31210, default 1; graph 0x623 pos 18), refuted by a recorded flight under such a mod
whose destination is off by the scale; HYPOTHESIS: the destination entity's frame is its place and turn, not the bone's
m_destinationBone names (the hook's pull names one), refuted by a pull to a turned bone; the flight's block (the movement
state's first optional part, reader) is not written, so `world.WriteMovement` clears flag 0x10 and a body's
record during a flight carries neither, as before the mover flew it; HYPOTHESIS (vm's, MEASURED there in the 2026-10-16 20:05
session): a modifier activated again keeps its block, and an ended one stays in the list until a correction prunes it
(`mover.held.prune_window`); the exit velocity's up is the body's up at mover and its velocity goes through
first; the mover takes and the velocity as it is.

## gap-validate-placement

The placement state (`STUStatescriptStateValidatePlacement`: D.Va's Call Mech, graph 0x26A pos 38; Junkrat's RIP-Tire, 0x232 pos 37; 0x1571 pos 72; two
graphs of entity 0x040000000000020F) is one general class (`script/nodes/placement.go`), as the client has it: the begin clears the
result, binds the seven outputs in the client's slot order (position, verdict, whether the first ray hit, normal, tangent, first
point, entity) and asks for updates; at an update the state evaluates its fields into a `placement.Query` and asks the world
(`nodes.PlacementWorld`, an optional capability: with none, or with a query the world cannot answer, the state stays on and takes
no plug, it never invents a verdict). The answer is written to the first group (the outputs), to the second group the client
never writes (`m_outValidatedPosServer`, `m_outValidatedNormalServer`, `m_outValidatedForwardServer`, `m_outBasedEntityServer`, which the graphs read: the Call Mech's SpawnPet position)
and to the done byte (`m_done`, the one replicated byte), and the state takes `m_onServerValidationSucceeded` (valid) or `m_onServerValidationFailed`. The
end releases the first group. In the Call Mech the valid plug drops the mech at the committed spot and the invalid one, for a
spot that is blocked, steps the pilot back 1.27 m first. Written, not checked live.
- The hero module that took `m_onServerValidationFailed` in the begin's own tick is gone: it took the invalid chain always (its permissive
  branch) and ended the state at once, so the pilot stepped back and key 007a never showed state 21. On the keys 007a's own
  predictions go from 76 to 77 of 81 (seeded and forced 78 to 79), graph 0x26A agrees in every prediction of that key, and no
  other hero moves. The match's D.Va call takes a map to
  decide on (`dvaFight`).
- The geometry is the client's search (`placement.Compute`, float32 in the client's order: up to five samples across the cast,
  the centre ray and four side rays, five footing spheres and the snap, the body's capsule, the line of sight there and back),
  on the map's collision (`placement.OnWorld`, which the body's world reaches through `driver.SweptCollision`; a world whose
  collision answers rays only, or no map yet, leaves the state waiting). Tested on the hand-worked vectors of a flat floor and
  on a ledge, an edge, floors of 50 and 20 degrees and a low ceiling (`placement/compute_test.go`). The Call Mech's mech now
  comes down at the spot its graph found (1.5 m ahead on a flat floor, else where she stood), no longer always where she
  stands.
- HYPOTHESIS: the server decides at the first update after the begin, or later, not in the begin's own tick (the client
  computes in its update and has no code that takes the plugs). A retail trace that follows the plug at the begin refutes it.
- Fields the server does not evaluate keep the state undecided: the optional condition on the candidate point (`m_extraValidateConditionClient`),
  the per-entity callback of a footing hit (`m_baseFilter`) and the
  extra entity list (`m_clearanceCheckIgnoreTags`). So do the config vars the world does not answer. The nodes of 0x1571 pos 72 (all four fields
  set), 0x169 pos 38 (condition and preview) and 0x17E pos 7 (condition, preview and callback) stay in the state, as every graph
  did before the class was general: they also read evaluators the server does not have (`STUConfigVarGetEntityVisualForwardVector`, `STUConfigVarIsPointInArea` (in a body's
  world; gap-spawn-room-volumes), `STUConfigVarTargetTag`, `STUConfigVarArray`, and `STUConfigVarGetEntityVisualHeadPos` in 0x17E). The cast of 0x232 pos 37 reads only evaluators the server has, but
  its position `STUConfigVarGetEntityPosition` is answered in every graph (`driver.bodyPoseNative`). The Call Mech's cast reads `0BA27A07` (an
  entity's position) and `2EDEE064` (its aim forward), answered for the body and its partner (`driver.placementNative`;
  HYPOTHESIS for both meanings, read from how the graphs use them, refuted by a retail value at a known pose).
- Readings of the map, each HYPOTHESIS with what refutes it. The filter assets are not read from the install: every query takes
  the map's whole collision (`collision.Kept`), which stands for the assets' category masks on static geometry (refuted by a
  placement the client accepts or refuses on a map where a shape the cache leaves out decides it). The map's rays meet both
  sides of a triangle, where the client's queries seem to skip the back of one (a thin ceiling under the cast's origin is a
  floor here; refuted by a retail cast through a back face). The capsule is the engine's sweep of no length with a start in
  contact reported (`contacts.SceneSweepTouching`), where the client has an exact overlap test; they can differ
  only at touching contact. The hard point of the line of sight stands 1.5 m over the entity's feet where the client reads
  the animated bone.
- Entities are not query targets: a made entity does not block a placement (`placement.Cast.Ignore` is carried and unused).

## gap-placement-aim

The placement aim (`STUStatescriptStateFindGround`: 0xF2 pos 3, 0x622 pos 3, 0x156B pos 57, 0x1571 pos 69, 0x1902 pos 16, 0x1E41 pos 23, 0xB27
pos 15) is one general class (`script/nodes/placement_aim.go`). The client's
class finds its own copy of the aim at every update for its marker, takes the confirm `m_serverCheckPosition` itself (no
begin) and follows neither plug; the point the commit reads (`m_out_serverValidatedPos`) has no writer in the client. The server's class
binds the client's three outputs at its begin and runs the client's finder (`placement.FindAim`, after
LeSqueed's transcription of on vm-casc-parser `73394e58`) from the body's eye and view on the map's collision at its
begin and at every update while its done byte is 0, as the client's update does (after vm-casc-parser `c7211618`),
giving the outputs the validity and, when found, the point, its carrier and `m_out_serverValidatedPos`; at the confirm it runs it once more,
sets the done byte and takes `m_onServerValidationSucceeded`, or takes `m_onServerValidationFailed` and the aim goes on. Written, not checked live; proven offline by `button_reentry` (above). Open:
- HYPOTHESIS: the retail server decides at the confirm only; refuted by a retail recording in which a state or a server
  output of a confirmed aim changes before its confirm.
- A world with no map collision (the answer keys) takes no verdict and follows neither plug; the keys did not move.
- The dash node (0xB27 pos 15) has no confirm; its transition (pos 155) waits for the server's found flag `m_out_serverFoundValidPos`
  (`#1627 ServerFoundLocation`, an output at that no client code writes) and the variable `m_continuousOnServer` names
  (#1321). verified in client behavior (2026-10-19): `m_continuousOnServer` is a config var, not an output; the class's begin
   reads it with `m_enableClientPrediction` (a bool, true in this node) and, when the first is set and the second true, calls
   (the state's want flag 0x80 at, or its instance's), so the begin does not write #1321 either. Taken
  in the parity pass (2026-10-20, vm wins where no client code refutes it) after LeSqueed's vm-casc-parser commit 7d778b76
  (`nodes/aimdash.go`, fitted to two retail recordings, 21:11 frame 32001 and 2026-10-13 frame 47819): the dash node finds its
  point at its begin and every update (the aim ray within the reach, dropped by `m_walkbackDelta` onto the floor), gives it and its
  validity to its bound outputs (#432, #983), writes #431, and from the ability's begin (`Ability.startAbility` tells it)
  writes #1627 and #1321 true while the point is valid (`placementAim.updateDash`). The code read above does not refute the
  server writing them: no client code writes either. HYPOTHESIS: the server writes both; refuted by a retail recording's
  variable frames in which #1627 or #1321 changes with no server chunk naming it. Owed: who writes #1321 (a graph's SetVar or
  the server) and #1627, read in the beta.
- CODE (read 2026-10-19): the begin binds its three outputs to the node record's, and
  which the schema's offsets of `STUStatescriptStateFindGround` name `m_out_validatedPos`, `m_out_foundValidPos` and
  `m_out_surfaceEntity`. The record has the schema's layout: the update reads the entity `m_srcEntity` at, and the begin
  reads the dynamic `m_continuousOnServer` at and the bool `m_enableClientPrediction` at. The third output is a float (binder;
  the output reader gives the state's), the point's speed, which the update sets. `placement_aim.go`
  bound `m_out_posChangeSpeed` there; it now binds `m_out_surfaceEntity`. The confirm no longer writes the integer 0 to the carrier: the
  binding holds the variable while the aim runs and the end leaves the speed in it. No function of the class (dispatch tables) reads, or.
- MEASURED in the d30 cache: `m_out_posChangeSpeed` is #1002 (0x3EA, menkai's `sprint_speed_bonus`, an instance variable) in all seven
  nodes. #1002 has 59 field references in the install, as a number wherever the class says (SetVar and Stack outputs, the
  `m_speed` of MoveTo, ParametricMoveTo and STUStatescriptStateDropshipMover, ChaseVar). In the aim graphs it is read only in 0xF2 (pos 33, a
  data-flow mapping; pos 114, STUStatescriptStateClientOnlySharedVars) and 0x622 (pos 15, pos 160). No client code writes it, so, like `m_out_serverValidatedPos` and
  `m_out_serverFoundValidPos`, it is one of the server's outputs. What the server writes there is UNKNOWN (task: a retail recording's variable
  frames of 0xF2 or 0x622 during an aim). `m_out_surfaceEntity` is #1883 in all seven nodes. #1883 has 50 field references, each read or
  written as an entity wherever the class says (a position's `m_entity`, `m_destinationEntity`, a CreateEntity's output, SetVar
  of an entity). So while the aim runs, the client reads the speed float where the graphs read the carrier. HYPOTHESIS that the
  speed is 0, so no entity, whenever a graph reads it as the carrier; refuted by a placement on a moving object that follows it.
- The carrier (`m_out_surfaceEntity`), after LeSqueed's vm-casc-parser commit 58b6b68a: the finder's sweeps meet the standing map
  objects' shapes (`placement.OnWorldWith`) and name the object that carries what stands on the shape met
  (`contacts.StaticShape.Owner`); from the confirm the third output gives that carrier (0 for the map) and `m_out_serverValidatedPos` holds
  the point in the carrier's frame (`expr.Frame.ToLocal`), which the graphs' STUConfigVarGetWorldSpacePosition turns back into the world, and a
  CreateEntity with `m_parentEntity` makes its entity the carrier's child (`entities` adopt, follow). MEASURED on vm, Session R
  match 17BF: the 21 refused presses at platform 0x80000081 (20899..22424) went through its deck with the map alone swept, and
  with the point frozen in the world the body fell off the platform through the wind-up. HYPOTHESIS: the carrier is the
  shape's carrying owner (the client's entity path not read); the bone `m_out_surfaceBone` is not written (no skeleton of
  the objects; no reader's STUConfigVarGetWorldSpacePosition has one). The server's speed output stays 0 until the confirm (the update that
  computes it is not run). The placement state (`STUStatescriptStateValidatePlacement`) shares the scene, so its sweeps meet the objects too and its
  surface entity is the carrier.
- The finder leaves out the floor test of a hit on an entity ('s other
  path: a floor on a map object is tested as the map's), the query bits `m_ignoreBreakables`, the
  per-floor condition `m_posCondition` (0x1571 pos 69) and the height limit (0xB27 pos 15); its arithmetic is float64, not the
  client's float32 order (HYPOTHESIS that no verdict turns on it; refuted by a confirm the client's marker shows valid and
  the server refuses, or the other way, at the same place and view).
- Not read: the surface word of an object's triangle (CODE). When the record's +24 word has bit 0x8000, the client
  reads the surface from the model's material (the material's +56 word); else from the record's +26 word. The server
  reads +26 only. Dorado's planter (0x1233) has +24 = 0x8000 and +26 = 0 on all 470 triangles. MEASURED: the client's own
  marker took the planter's top (dz9 shots a1_01 and a1_03), and its flight matched the server's to the abort (run
  20261126-181637), so that material does not refuse the floor. The floor test has no other test for a breakable.
- Not exercised by the end-to-end check: the uses in 0x622, 0x156B, 0x1571, 0x1902 and 0x1E41 (their heroes are not in the
  run's script).

## gap-made-entities

A flown projectile's own entity runs its definition's graphs on the server, unshown (`nodes.Making.Unshown`: no create, no
log line), at the projectile's place each tick, and is told its end (the engine's message.detonated 0x5D4 when it exploded)
and goes a frame later (`match.projectileEntities`, `combat.ProjectileEntities`, after LeSqueed's vm-casc-parser commit
9563c797): the Pulse Bomb's 0C1B turns its PhysicsExplosion on by 0x5D4. HYPOTHESIS (the ids table's message.detonated) for
what raises that message: no graph sends it. The unshown entity is a made entity like the others to the searches and the
filters. Not checked live on this branch.

Made entities exist and are shown, but most of what they do is not modelled yet. The graphs a maker plays on its entity
run on it (the PlayScript action, gap-statuses): 16 of the 54 definitions with health get one, found in the data, and
13 of those graphs can destroy the entity, so their lives follow (Winston's barrier goes after about 9.5 s, when its
dome graph ends it). Their pools are the ones their HealthPool states hold while they are on, of their own graphs (the
body graph 0033 among them) and of the played ones: the state's `m_amount` is the maximum and `m_initialAmount` the start,
as 0033 sets them (menkai's docs call that reading a hypothesis), a start of 0 or less read as full, as menkai's pool
book reads it and as Gibraltar starts every pool. Combat keeps them; the entity's statescript gets #253, #1732, #1737
and #1762. When its health has a maximum and none of it is left (the client's reading of death, from the health
alone: an entity of shields or armour alone lives on), the entity dies: #478 is set and game message 0x3E sent with
its killer (Gibraltar's way; a graph that takes it, such as 003D, gets the killer), and a graph that watches #478 may
end it at once (a dead turret's 018E does). A pool that begins in the tick after its entity's create reaches the
clients as an update. Tested offline only: no run has shown a made entity's pools. Open:
- Reinhardt's barrier (entity 011A; its pool is state 1 of graph 0096, which his 0095 plays on it) starts its pool at
  #586, his meter, divided by the configuration value J (STUConfigVarGetRulesetHealthScalar): the host's setting 0x254B, 1.0 where the game
  has none, as in the Practice Range. The first barrier starts at 1600 of 1600, later ones at the meter (1000 after
  combat took 600 from the one before); the meter follows the pool while the barrier stands. J is the health scale of
  the holder's rules (`Match.healthScaleOf`: the value 0033 hands as 0x254B), and every HealthPool state's pool is given times it (nodes.healthPool): in
  Total Mayhem his barrier has 3200 and D.Va's mech 600 and 600. INFERRED: a driven body reads its team's Health as the player's own body does. In Reinhardt's 72 keys
  (own mode) the runtime never begins or ends 0095's ChaseVar state 4, which refills the meter, and his meter stays at
  1600; the client begins it 20 times (in 9 keys) and ends it 14 times, cause not settled. With the asked
  classes off (`OPENWATCH_KEYS_WITHOUT=asked`) J reads null, the start reads 0 and is read as full, and the runtime
  makes 133 begins and 138 ends of that state that the client does not.
- A pool that a definition's 0033 starts below its maximum stays there: Torbjorn's turret 28B7 starts at 75 of 250,
  and what raises it (read as entity variable 1769 chased to 100 in 0x1689) is not modelled. That turret is not made as
  a made entity yet: it lands from a volley (gap-projectile-confirmation).
- A pool's maximum is read once, at its state's begin; two pools of one kind are kept as one; a kind whose last pool
  ends while its entity lives goes to the clients as none (id 0, unverified). The pools' flag fields (`m_isIntrinsic`,
  `m_transient`, `m_recoverable`; menkai reads them as the pool's bytes) are not read, and every pool is sent as health,
  armour or shields drawn plainly.
- The create of an entity whose definition has a pet component carries the master's team bit alone in component 26,
  as Gibraltar's drawn barrier had it, beside the pet master and the pools; an entity without one gets
  neither, so that no create carries a component its entity may lack. No run has shown that a pet's entity on the
  client takes component 26. The client copies that word's low 48 bits into the entity's class word, which its target
  searches test: whether the client's own shots meet a barrier with that word is not known.
- Made entities with health are hit by weapons' shots and projectiles at their models' shapes, by the volley's cast filter
  (gap-probe-filter), and take the hit as a pet (`combat.petShot`), but not by a blast's rings; a graph's ModifyHealth
  empties their pools too. That package (`combat.Modify`, `modifyMade`) takes
  the entity's shields, armour and health under the dealer's and the entity's modifiers, credits the dealer (the kill
  is the dealer's: `Vitals.Killer`, which `PetDied` hands the graphs), tells the entity's statescript its health and
  game message Damaged, and tells the dealer's statescript the damage dealt (as the C++ server told the attacker of a hit
  on a driven mech: the C++ server's notes on the mech hero, offline tests, not live). It gives no hit
  marker, kill feed, damage in the dealer's stats or aura for a made entity (nothing of that is known for one), and
  a healing credits nothing. Not checked in a live game. A package whose source is a made entity (a turret's own
  ModifyHealth state, now given the combat's Modify like a body's) is credited to the entity's master, up the
  chain of makers (`creditOf`), where it dealt nothing before. HYPOTHESIS: a package whose source is the entity
  itself (its own decay) is credited to its master as the killer; refuted by a game where a made entity's
  self-inflicted death names no killer. Turrets search for targets but do not fire;
  placements are not checked; a held barrier is placed where it was made with no parent (Reinhardt's attach
  controller STUStatescriptStateAttach and the movement block's parent are not written); a definition's child entities are left to
  the client.
- An entity no state keeps and no graph ends goes at the 120-second fallback.
- A body pet has no 120-second fallback (HYPOTHESIS: a body lives as long as its master, its keeper, its death or a graph's
  DestroyEntity allow, not a timer; the data holds no lifetime for it: none of the SpawnPet node's fields (`m_playGameModeBodyScriptsOnPet`,
  `m_clobberOldestPetThisType`, `m_isAction`, `m_useOwnerForwardForPlacement`, the position, facing and master) is a time, and the 120 seconds is itself unverified;
  refuted by a recorded match where a pet body is destroyed by the client or the server at a fixed time after its create
  with no graph ending it). A body pet that nothing ends (its master present, no keeper) stays until its master leaves.
- A body pet can be driven by its master's controls (`Player.takeControl` in the match, `Entity.Driven`), written and tested offline,
  not checked live; the possession states call it (`settlePossessions`, below), and D.Va's pilot graph makes the only body pet a
  match has, her mech, and hands it the controls from her first frame. The master's own body stays the
  hero's (`p.body`, mover and script), parked: its script runs on the command frames with no buttons, and the buttons, the
  input and the shots are the pet's, and so is the owner's correction: the movement record its client checks its
  prediction against is the pet's mover's state on the pet's entity (`correctionPlayer`, as the C++ server's pawn was the
  driven pet's), and the owner gets no other movement record of the pet (`petMovements` leaves it to the others). The set then neither steps the pet's mover nor runs its script between commands; both run
  on the master's command frames (HYPOTHESIS: the pet's script keeps the time of the master's command frames, as the master's
  own body's does; refuted if the mech's timers jump when control is taken, since the script would then have run on the set's
  frames before). Open while driving: the pet's graph's kit dashes and rewinds act on the master's own mover (its velocity entries,
  the movement actions, act on the steered one: `hangPushes`), the shooter's `ModScale` in combat reads the parked script (the `Deflector`
  and the reflection read the steered body's script and aim), the master's health reads (`VitalsOf`, and `Combat.Resolve` of her player
  entity) answer the pet's, the first target of her slot (a heal or a package sent to her body's entity reaches her parked body), and the free flight acts on the steered pair
  (`trackFlight`, `Player.Steered`: the mech's boosters fly the mech's mover). While she drives, the parked
  pilot rides with the mech on the server (her Attach on it carries her at every command, below); what the other clients draw of her
  is the client's own StateAttach (dva.md 3.3), which only a game shows. The parked body is a target as well, after the pet (`Combat.targets`; its health is kept from tick to tick and areas, packages and heals reach it; what it takes is its graph's holds, D.Va's and Echo's StateInvincible, so only an unheld body such as Junkrat's can die while it is parked; a ray meets the driven pet first when the two stand on one spot, which a carried pilot does). `Kill` of a driving player takes both bodies, the pet
  and the parked one, in one call (a kill volume takes whatever is in it: HYPOTHESIS R of possession.md 5.2, refuted by a retail driven
  machine in a kill volume that releases the pilot first). With no killer the kill is the body's own and an invincible body takes it, so
  D.Va's body dies and the death entry of her graph (0x26A pos 129 -> 136 -> pos 19) returns her controls within a tick, and Junkrat dies
  with his tire, which breaks up by its own graph. Not modelled: what the retail game does to the controls of a master whose parked body
  dies by damage while the driven pet lives (no data says: C6; the death entry above ends D.Va's control, no graph ends Junkrat's), and her
  own ModifyHealth death (0x26A n117 -> 0x618 -> 0x276 n72). Other players meet the pet's capsule and not the parked one (`obstaclesFor`).
- Junkrat's RIP-Tire (definition 0x39C, graph 0x232 pos 30, 47 and 48) does not work: it is made as a plain pet, nobody drives
  it. Made as a possessed character (a mover of its own definition, a body's statescript, and the create of a body pet: a movement
  block, component 26 with the body kind, 123 with the hero; branch `nonbody-possess`, merge `9b9f374e`, tag
  `before-nonbody-possess` is the state before it), the client left the match the moment the create arrived (live session
  2026-10-15, build `9267ef2d`: openwatch.log "made entity 039C as A0040008" at 20:45:53, the last line before the DLL log
  ends, exit code 0x80000003, a breakpoint exception, not a clean leave). Branch `tire-out` takes that out: `Entity.Character`
  and the possession dataflow (`Making.Possessed`, `Possesses`) are gone, only a body pet (`Bodies`) is made with a mover and a
  body's create, and the tire's create is a plain pet's (a transform, the team word and the master, its pools), tested. What
  stays of the piece: a control state that names a made entity that is no body pet (the tire, a turret) is held for the graphs
  to read and the client is told nothing (`plainEntity`: the 44 does not name it; HYPOTHESIS: a 44 naming an entity the client
  has no mover for is harmless or at least no worse, refuted by a leave after the tire is cast with this build), and the
  kit-move velocity entries act on the steered mover (`hangPushes`). The other 26 definitions with a character mover (B.O.B.,
  the pads) stay plain entities. The tire keeps the 120-second backstop of an entity no state keeps (its own graph ends it).
  Why the client died is open, two HYPOTHESES (possession.md 2): N1 the client builds a definition with a character mover without
  the movement component 0x1C, so a create with a movement state fails the reader ("Missing movement component",
  wire-validator rule 3.1; refuted by a `world_entity_added` of 0x39C that lists 0x1C, 0x1F and 0x2B, and by a leave whose client
  log does not carry that error); N3 the body words (26 with the body kind, 123) are refused for a definition that is no hero (rule
  3.2; refuted by a create of a plain pet with only the movement block that is also refused, or by one with only the words that
  is accepted). The exit code is a breakpoint, not the error leave of Moira's Fade (session 13), which favours an assertion
  over N1's clean error; no client log of the session was kept to tell. Driving the tire needs one of them settled, then the
  create sent with what the client accepts.
  A destroyed entity ends the possession that holds it (the tire's graph, 0x0232 pos 45, `STUConfigVarGetEntityExists`, though the tire is not driven now): the graph's switch on its validity is
  re-evaluated once per change of the world's made entities (`runtime.SetVersioned`: the client's registers a variable
  watch on the world's global variable 0 instead of polling; that global being notified whenever the entity table changes is
  HYPOTHESIS G0, refuted by a recorded switch on that class that does not turn when its entity goes), so the control state ends
  and the controls and the 44 return to the caster's body within a tick; an entity that is dead but still there stays held (its
  destruction ends the control). The watch moves the same two keys that polling moved, so the capture of a polled switch (`driver/capture.go` `PolledSwitch`) was
  not the cause: the runtime now ends states the client's keys show later or not at all (runtime-only states, own mode: Winston 0009-1
  +1, Ashe +50 over keys 0200-5 to 0200-23, +4 seeded, +4 forced; no prediction of the client lost, no pin moved). The made entity
  of Ashe's ultimate (B.O.B., graph 0x1536) went at tick 11087 of key 0200-5, 85 ticks after its make, because of two defects of
  the expression layer, not of its removal rules or its health (`Life`, `entities.Set.over` and the key host's health never
  acted): a GetGameRulesetValue whose key is an expression, not a dynamic variable, read 0 (the length of the stand, 10 x
  ruleset #13032, was 0 s), and a random-float config var was not evaluated, so a Wait on it that begins itself again ran 1000
  events in no time and stopped its instance. Both are fixed (below); B.O.B. now lives 710 ticks in keys 0200-6 to 0200-9, and
  goes by its own graph. The client's 11315 is the recording server's B.O.B., not the game's: the other Ashe keys show it leaving
  771 to 943 ticks after its make (HYPOTHESIS: the recording server despawned it early in 0200-5; refuted by a record of its entity
  table, or a second key of the same build with a 312). The runtime's stand comes 0.85 s after the make, Gibraltar's about 4.6 s
  (HYPOTHESIS: its charge needs the movement and target states the keys do not give; refuted by a key with a map that still gives
  0.85 s), so the end of B.O.B. adds 2 runtime-only states per Ashe key (graph 0x1536 -11 and -12, which the client makes
  100 to 230 ticks later): 40 more in the seeded mode, 38 in the forced one, 6 fewer in the own mode, over the 23 keys; no prediction of the client is lost and no pin moves. Winston 0009-1 is a different gap: the barrier
  (0xFC) is destroyed at the end of its chase, `#567` = 9 s after its make as the data says (563 ticks), and the recording
  server's is there past that (HYPOTHESIS: it does not destroy the barrier at the chase's end; refuted by a key whose `C` lines
  show the barrier's state 13 ending at 3477).
  The key of a GetGameRulesetValue that is an expression (78 nodes of 34 graphs) is its first dynamic variable (client
  reads the first entry of the expression's variables and asks the entity's store); the answer is the entity's variable
  of that id, else the ruleset's value. The expression is still run for what reading its operands registers: dropping it moved the
  one frame of the D.Va matrix scene in `golden_hero_edges.txt` (a switch on the pawn of the owner's controller, graph 0x2CC).
  The entity operand is not used to pick the store (HYPOTHESIS R1: the other operands read the same defaults; refuted by a recording
  where an entity other than the instance's reads a ruleset value that differs from the table's). `STUConfigVarFloatRandom` and `STUConfigVarIntRandom`
  (random float and integer between `m_min` and `m_max`) draw from the component's random source; equal bounds give the bound; the
  integer's bounds may come in either order (`m_jitPtr` is not read: HYPOTHESIS, a draw's seed or stream; the C++ server ignores it
  too). The offline key run reports any instance the runtime stopped (an error of the pins test): none stops in
  the 332 keys, in any mode.
  Not covered: players and the host's other entities coming or going (`BodyWorld.Known`, the match's `FilterFacts`, the host's `Valid`) raise no change (the team controller's 0xC90 pos 66, which asks about its owner's pawn, is a polled switch and sees the pawn come). The tire's explosion, the third-person camera and the wall-climb side test are not modelled.
- A body pet is a target (`combat.BodyPet`, which `entities.Entity` implements): shots, blasts and packages meet it with its
  master's team and credit, as `Target.Pet` with `Player` the master, and a hit on it hurts, depletes or kills the pet and
  never the master. The pet the master drives is the master's first target (the parked body is the next, a target of its own, not a `Pet`); one nobody drives is listed
  beside the players. The shooter has the hit marker and the damage in their numbers; the pet's script gets its health and
  the hit (game message 0011); it dies from its pools unless a StateUnkillable holds it (below). The master is told the damage
  taken only while driving (`tellTaken`, for a training bot's shot); what the master's client shows for a hit on an
  undriven pet is not known. A kill (`Kill`) of a driving player kills the pet's pools, not the player: the pilot's own
  death while driving is open (C5.7). Written, tested offline, not checked live.
- TeleportTo (`STUStatescriptActionTeleportTo`) moves the body the graph belongs to (`nodes.Placer`,
  `BodyWorld.Teleport`, taken by the mover through `TakeMove`) for every body's script (`wireKitMoves` sets `World.ServerMoves`; the
  answer keys leave it off). The 37 TeleportTo nodes are in 18 graphs and the 28 Attach nodes in 23. A TeleportTo whose `m_target`
  names nobody moves nothing. A TeleportTo of another entity than the body (graph `0x7D` pos 108: the victim in `#536`, put in
  front of the owner after a 0.1 s Wait) is the match's (`BodyWorld.TeleportOther`, `teleportOther`: a player's body at rest, a
  training bot given a flight with no push; gap-charge-interactions). The client
  runs neither as a mover (the node factory gives TeleportTo the base action class, `client.py node-class CFCE55DC`: it follows the
  out plug and moves nothing), so the owner's client learns of the move only from the server's correction record: `Relocate` rewrites
  the newest snapshot, and the teleport counts as a server move (`BodyWorld.Unpredicted`, `BodyScript.ServerMoves`), so the
  correction (`correction.OwnRecord`) sends it to the owner whatever its hero (D44). The fields: in 36 of the 37 nodes `m_target` is the entity that moves and `m_locationWS` where to (a position, or an
  entity); `0x26A` pos 138 has a position in `m_target` and the pet in `m_locationWS`. The rule reads them by what they hold, so that
  node moves its owner to the position (HYPOTHESIS that the node means the position and ignores the pet; refuted by a game where the
  body lands at the pet's place instead; both readings put it at the same place when the Attach has just left it there). Not modelled:
  the turn (`m_worldYawDegrees` a yaw, `m_pitchDegrees` a pitch; a node that has them keeps the body's facing, warned once); `Relocate` leaves the
  body at rest, where the C++ server kept the velocity (HYPOTHESIS, `pawn.cpp` `teleport_step`); the ray of `0x26A` pos 139 that
  skips the teleport under a ceiling (the VM answers it as free); a destination entity this body's script cannot place (only itself
  and made entities). An Attach holds its owner on its parent while it is on, as the client's type-8 mover modifier does
  (`nodes/teleport.go`, `match/attached.go`, CODE: the configure by the client's own record of the class, meta,
  ten fields; the ground phase; the facing step): after each of the body's steps and the graph's moves the match
  puts the body at the parent's feet plus the offset (`m_parentOffset`) turned by the parent's yaw, at rest, and with `m_overrideYawInDegreesPS` turns
  it to the parent's yaw plus that many degrees (`holdAttached`; a parked body too, and a training bot, `holdAttachedBot`); the end
  leaves the body where it was last held. The hold's frames are the client's modifier's (LIVE probe of the mover's list,
  2026-11-14, runs 20261114-131625/-131643/-131659): it acts from the frame after its state's begin through the frame of its end
  (RIP-Tire: modifier [3230, 3310) against a release at 3309 before, so the end row is gone), and one begun by an unpredicted end
  hangs only when the client applies that end's chunk, from two frames after (3776 apply, entry from 3778; another run 2778/2779),
  so the hold waits for that, and for a body whose script has no chunk applied yet. The frame before the hold (A+1) is not sent
  to the owner (`mover.Snapshot.Unsure`, `correction.record`): the client takes its hold there or a frame later as the chunk came
  before or after its step of A, which the ack does not tell (LATENCY 80, 2026-11-19, D.Va's mech entry, same A: 3 of 6 runs held
  at A+1 and that record put her pilot back 1.4 m; with it unsent, 0 of 3). A hand-over's component 44 changes the controls on the
  client when it arrives; the server changes them when it sends it, so at a round trip the client had no prediction of the new
  body for that long (LATENCY 80 matrix 2026-11-19, D.Va's mech entry and eject, Echo's Duplicate, the RIP-Tire: from 2 frames
  after the send to the datagram that acknowledged the 44, 5 of 5). The server (`match.takeHandover`, on by default since
  2026-11-20; `OW174_HANDOVER=off` puts it back) makes a take when the client acknowledged the 44, sends no record of either body while it is in flight,
  and leaves the datagram's own frames unsent; a release gives the controls back at once (the eject's knock begins on the pilot
  then) and sends her records as the parked body's until the client took her back. MEASURED on 8 rows (D.Va, Echo, Junkrat): at
  80 ms 36 no-prediction rows to 13 (the release's parked records; none at a take), the other rows as before; at 0 ms none in
  either. LATENCY 80, 2026-11-20, 11 take and release rows, two runs each way: 34 and 38 maybe rows at the send, 17 and 18 at
  the acknowledgement, no row worse; at 0 ms none either way. HYPOTHESIS: the 13 are records of a body the client does not predict yet, drawn as a remote body's. Open (MEASURED): the client's tire mover has
  no modifier at the hand-over and hangs it 4-5 frames later (frame 3225, entry [3230,...)), 2-3 rows of at the start; at
  D.Va's ult eject the client's modifier ends in the server's frame, but its pilot then steps a held state (local 0, flag,
  no velocity) for a frame or two without the pet's knock (0x26A n128 to n18) the server flies her by (HYPOTHESIS: the knock begins
  while her controls are still on the mech, so her client never steps it; refuted by a probe of her mover's push at those frames).
  The held body is no obstacle to its parent (`heldBy`, HYPOTHESIS: the ground phase clears
  the state flag 0x80000, whose meaning for the contacts is not read). HYPOTHESIS: the parent's frame is its feet turned by its yaw;
  the bone (`m_parentBone`, the sub-index, 17 nodes) and the hard point (`m_parentHardPoint`, unverified at, 3 nodes) are
  not read, so the owner is held at the parent's origin plus the offset; refuted by a recording of a held body against its parent.
  Not modelled, each warned once: `m_parentAppliesAimPitch` (the state flag 0x8000; false in every node), and `m_softCharacterAttach`, `m_attachFromCurrentPosition`,
  `m_targetOffsetMaxDisplacement`, `m_targetCharacterOffset` (the kept-place path and the offset from the owner's place; in no node). This tree's schema lists six
  fields of the class with `m_overrideYawInDegreesPS` at 0x118; the client's record has it at 0x138, read as degrees. HYPOTHESIS
  S of possession.md 5: the carried body is also at that place for hits; refuted by a retail shot at the mount point of a mounted
  pilot that hurts her. The
  graph's own chain at a release is then: possession ends (`releaseControl`), Attach ends (the owner where it was last held), the heal and push
  of `0x26A` pos 18 (its push is the package knockback below: the pilot leaves backwards from the pet's facing and upward), TeleportTo 0.5 m above. Written, tested
  offline, not checked live.
- Made entities are hit by shots only as gap-made-body-hits gives (a capsule for a turret or a pad; their shapes are
  not read); a graph's ModifyHealth on one deals for an enemy instigator or, with none, is the entity's own end, and one
  on another entity is dealt for the entity's master; turrets fire as gap-pet-weapon-ai gives; barriers stop shots as
  gap-made-body-hits gives;
  placements are found as gap-placement-probe gives; a held barrier is placed where it was made with no parent
  (Reinhardt's attach controller STUStatescriptStateAttach and the movement block's parent are not written); a definition's child
  entities are left to the client.
- An entity no state keeps and no graph ends goes at the 120-second fallback, but a thrown one, which lives as long as
  its projectile (a turret, whose volley gives no lifetime, until it dies).
- Gamayun's entity vectors (made by that implementation) are compared with the pools Gamayun reads, the 0033 schema's.
  With the pool states, 16 pool steps and 16 creates differ: 0F9B, 1575, 174E and 2578 hold pools
  of their own graphs that Gamayun does not read, and 28B7 starts at 75 of 250; 98 statescript chunks are alike where
  118 are, as the entities' scripts carry their health and dead variables.
- A SpawnPet of a body definition makes a body pet (`entities.Entity.Body`, written, not checked live). What a graph makes in its first frame is made at its body's place now (`driver.Config.Position`): Brigitte's and Sigma's entity 0xA0040000, whose create carried the position, changes by a few bytes in their goldens (`golden_players.txt`), nothing else. Of the graph data
- The play state STUStatescriptStatePlayScript plays its script while it is on (`script/nodes/playstate.go`, written, not checked live): Echo's body graph 0x19EB pos 145 now runs 0x25B5, whose nodes are all client-only (UI the client runs once the server launched it), so `golden_players.txt` lists graph 9653 for Echo. The client's begin of the state only writes two words, so an instance of 0x25B5 can only come from the server.
  only two nodes name one outright, both D.Va's pilot graph (`026A` n7 and n15, the mech; `m_playGameModeBodyScriptsOnPet` is 1 on them and
  on no other node, unexplained); two more take their definition from a variable. The pet's statescript is a body's
  (`driver.New` on the definition, so its graphs run in the order session 8 recorded; the Partner of the script is the master's
  entity, whose messages its graphs send, and its graphs' GetOwner is the pet itself, as every graph's is: the mech's
  StateUnkillable and its lethal ModifyHealth aim at GetOwner, and while the pet's GetOwner was its master the hold fell on the
  player and the mech just died with the controls still on it), its pools are those its HealthPool states hold (300 health and 300 armour for
  the mech, as the C++ server's session 8 had them), it has a mover from the master's (`Player.MoverFor`), component 72
  always (a body record has no component list) and a create that is a body's (the master's team word with the body kind,
  the hero, a movement block at rest at its place), and what its graphs send their owner is given to the master by
  `Set.Step`. A pet nobody drives moves as a body does (written, not checked live): `Set.Step` calls the BodyHost's `MoveBody`
  each frame before the pet's script runs (`madeHost`, `match/petbody.go`: `Mover.Use` with the definition's values and
  the map's collision, the other characters' bodies but its master's, a command with no input that keeps its view, the same
  `mover.Step` a player's `TakeCommands` calls), so it falls, lands and is stopped as a body is, and `TrackBody` gives the
  mover the movement mods, pushes and thrusts of its own script after it ran, as `TakeCommands` does; the entity's place
  and yaw follow the mover, and a dead pet lies where it fell. Its movement records go to every client that has it, from the
  frame after its create, built by the same `movementOf` as another player's body's (`RemoteMovements`). The C++ server
  stepped the driven pet's pawn frame by frame (`pet_track_movement`, settled in session 7). Not done: nothing gives it
  input until the control passes to it (the possession states do that, below), its statescript frames are the set's tick, not a player's
  command frame, and its statescript goes to every client as a ghost's does (a plain full frame, then plain deltas) until
  its master drives it (the owner's frames of the pet, below). The made entities' ids are the 0xA0040000 range, where the
  C++ pet was 0x80001005 (HYPOTHESIS that the client does not care, refuted by a live create or 44 update it rejects).
  The pet's graphs first run in the set's next step, not in the frame that made it (`driver.Config.Defer`): the pilot's graph
  possesses the pet in the frame that made it, and the mech's Defense Matrix reads who controls it in its first frame (0x2CC
  n77: the matrix starts at 100 times a setting of the pawn of its controller, 0 without one). HYPOTHESIS that the engine
  starts a made entity's graphs in the frame after the one that made it; refuted by a graph that needs the entity's first
  frame in the frame that made it. Its pools exist from that step too. The offline keys' runtime refuses body definitions:
  a key records the client's prediction, in which a SpawnPet makes nothing (`O 026A 0026 empty`) and the
  key starts in the middle of a life. A hero bot has no controller (`controllerOf`), so a D.Va bot's graph makes the mech and
  does not possess it: it stands beside the pilot, a pet of her team, until it is spent. Whether the client's graph takes
  that path after an eject (its variable 6868 unset) is not known.
- The match models the control state (STUStatescriptStatePossessControl) and the view state (STUStatescriptStatePossessView) of the graphs (0x26A nodes 20 and 16, 0x232
  nodes 48 and 47, 0x19EB, and the death camera's view alone in 0x1CB node 137 and 0xD5E node 32) call `nodes.Possession` on
  their world at their begin (`Possess`: control or view) and at their end (`Release`); a view never asks for the control,
  because its body may be another player's or a killer's. `BodyWorld` hands the calls to the match (`matchPossessions`),
  which keeps the controlled body, view target and primary body (`Player.held`, cleared with a new body) and builds
  component 44 from them (`Player.possessionSlots`). The native descriptor registers those fields in that order
  (component offsets, and). `pawnOf`, `madeHost.Pawn` and the filter facts read slot 2.
  The record answers the controller evaluator (STUConfigVarGetEntityController: the hero of a player
  who controls a pet has none, the pet has the player; `Match.controlOf`) and the view test (STUConfigVarGetLocalPlayerPossessedView) for the
  body worlds, and answers nothing while nothing is held, so the 332 keys and the matches are as before. The record reaches
  the clients by the handover and the release below. Echo's Duplicate sets `m_becomePrimary` at 0x19EB n3 for the copy and
  at n43 for Echo's return. Call Mech and RIP-Tire leave it clear. The client starts from the selected hero in component 75
  and uses the primary body's hero in component 123 when present. It loads the local reticle profile for that hero
  . `TestEchoDuplicateTellsTheClientWhoseReticleSettingsToUse` verifies the three hero lookups from the
  emitted packets. The handover (`settlePossessions`, after the tick's
  frames): a control state that names a body pet of the player's only records the pair (`Player.pending`; the state may begin
  in the pilot's first frame, inside the script's construction), and the graphs read the controller at once, but component 44
  names the pet, and the controls (`takeControl`) pass to it, only once the pet's create went out in an earlier frame and its
  remote full arrived (`Observers.Has`; a pet with no statescript waits for its create alone), then the owner's client is sent
  the 44 alone. A primary take includes the pet in slot 2. Component 75 carries the selected hero (`possessionUpdate`).
  A hero bot has no client and takes them in the next tick. The creates of the body pets go
  ahead of the players' frames in the tick (`Set.ShowBodies`), so the order on the wire is the recorded game's: pet create,
  the pilot's variable 38, the 44. Another client is sent the 44 when the slots change (`showPossession`'s key holds them),
  alone when only they changed, and not before it has the pet (a slot that names anything but a body pet, the death camera's view, is still not told to the others). The control state's end (`Release`) gives the controls back,
  lets go of the pet script's buttons (`BodyScript.ReleaseButtons`: no command reaches it, and the set runs its frames with
  no edges) and sends `[hero x3]`, taking the view of the pet with it; a hero change, a respawn (`NewBody`), a leave or a
  bot's removal gives the controls back and destroys the player's body pets (`retireBodyPets`, as the C++ `retire(relink)`).
  Open: a pet destroyed or dead while driven is not a release (the state's end must come from the graph; the 44 keeps naming
  it), a second control state that names another pet while one is driven swaps at the next settle with no `[hero x3]` between
  (HYPOTHESIS: the C++ sent none), and a view state that begins after the control was handed over sends the 44 at once while
  one before it waits for the control (the mech's graph begins both in one frame). The owner's frames of the pet, written
  and tested offline, not checked live: from the handover the owner's client gets the pet's statescript as owner frames, as
  its own body's (`petFrames`, `BodyScript.Frames`), and the observers send it no plain frame of the pet while it drives
  (`Player.Drives`). They go on the stream that carried the pet's plain frames to it (`Observers.Stream`,
  `BodyScript.Own`): one stream for both, since the client numbers an entity's chunks in one sequence whatever their H and a
  delta must start from what it acknowledged, so the first owner frame is a delta (C = 0) from the acknowledged plain
  frames and no second full frame goes. That is the C++ server's order, its remote full and then local frames only
  (`possess_pets`, settled in its session 8); HYPOTHESIS H5 that the client takes it from this server too (refuted by the
  client dropping the pet's owner frames after the 44, or not predicting the pet). A release inside a command (the
  Self-Destruct's press ejects her in the press's command) first sends the pet's owner frame of that command, then the 44
  (`releasedPetFrames`): with none, the next chunk was a plain delta read at the CmFD before the press, and the client undid
  its record of the press and played the server's ult state over it (kit_dva 2026-11-13, one real row each run; gone in
  3 of 3 runs with the fix). The release gives the pet's plain frames
  back to the observers on the same stream, so the next is a plain delta from the owner frame the client acknowledged last,
  with the keys of the ones it had not (the C++ `RemoteSession::adopt`), begun one past an owner delta still on its way
  (`Stream.Delta`, chainOn) so it does not cover it; HYPOTHESIS H7 that the released pet goes back to
  plain frames, not settled in the C++ either (`pet_release_local` was never decided; refuted by a live release where the
  client keeps predicting the wreck, or rejects the delta). Other clients' plain frames of the pet go on as before
  throughout.
  A pet a player's controls drove (`Entity.Possessed`) has its weapon volleys told as they are, not held on as a server-run
  made entity's (`HoldVolleys`): held, D.Va's Micro Missiles stayed on in every client's copy after the Self-Destruct ended
  them (s83). The released pet's mover is `Unstepped` (the set's frames follow the player's command frames, and the frames
  between ran at once: 4 m of fall in one tick). Open (s83): its script likewise goes from the player's command frames to the
  set's, so the Self-Destruct's 3.3 s measured 3.09 s on the bench (2.88 s mid-air); a lead of the command frames would
  instead pause it for the lead. A released pet's mover takes the free flight and the top-down view from its own script
  as a driven body's does (s149: the Boosters' flight, 0x47E n62, stayed hung after the eject and the mech of a boosting
  Self-Destruct flew on level to its removal; the boost now goes on to its own end, 842 only barring a new start (n4
  m_startCondition), and the mech keeps the speed the flight left and falls, as the client's modifier end writes nothing).
Not shown by a run: the pet master (the maker's player entity here, its body in Gamayun) and the team colours after a
respawn, the 0.5-second dead time and the 120-second life, whether components 26, 72 and 51 belong inside the create
(Gamayun) or in an update (menkai, Gibraltar), and the Biotic Field's state 8, which both statescript runtimes turn on
and its hand-made frame leaves off. Seen in a run of the game (2026-11-12, two clients 5 m apart): the field showed on its
shooter's client and on no other, whose create carried the transform alone (a movement component places 03DC, as a made
entity's, and the transform alone stood it at the map's origin); with a movement block (`FieldCreate`) the other client shows it
with its beam, ring and canister (seen in a run the same night). On the recorded keys, states that wait on a made entity now run where the recording
server made none (Winston, Ashe, Reinhardt): the keys cannot judge them.

## gap-instance-owners

Every statescript instance has an owner, its variable 0x1B, bound as the client binds its own: the entity named at its
making, else its parent's (a SubScript's child), else its own entity (Statescript_AddGraphInstance,
StatescriptNode_AddChildGraph). A PlayScript's instance is owned by the play's instigator, else by its sender
(StatescriptComponent_AddGraphLocal), and a play that names no instigator takes the playing instance's owner
(SsAction_PlayScript_Execute); a SubScript's child also takes its parent's instigator. An instance's header carries
its owner when it is another entity (SsRepl_ReadInstanceHeader); 0x1B itself is not sent while it holds the owner, as
the client binds it from the header, and is sent like any variable once a graph wrote it. Tested offline only: no run
of the game has shown the client take an owner from a header. What 0x1B now reaches:
- In play: the Defense Matrix's Blocking (D.Va's own 0x02CC pos 37) puts 0.04 a point of the damage blocked on her On
  Fire score, and her Self-Destruct's search (0x0B2F pos 67, hostile to 0x1B) finds enemies, whom pos 66 sends 0xAA5,
  which nothing the server runs takes (0x142C pos 117, on entity 0x1E7D, which the server does not make). Sombra's
  hack (0x0B1F), which on the server only her EMP plays (0x0B32; her Hack's TrackRay is not modelled), now holds her
  body in its target's #6396e (pos 14's Stack), which the clients get, and puts aura 0x286 on her while it lasts on a
  hero (pos 51); on a made entity it lasts the entity's life, where it stopped after 3 s, the graph's way for a hack
  with no hacker (pos 19 to 140). The EMP's own graph gives a barrier a ModifyHealth of 10000 at once (0x0B32 pos 9,
  from the barrier to itself), which breaks a made entity with pools (`combat.Modify`, gap-made-entities): Winston's
  barrier is gone within a second of the hack landing. Written, not checked live. The EMP's search (0x0B31 pos 40) also
  finds the health pack pads in its reach (gap-object-kinds): 0x0B32 runs on the pad, plays the hack on it, and the hack
  lasts 60 s there (pos 46 asks for the pack tag 0x29C, which the pad carries) with the hacker in the pad's #6396e, which
  the pack's graph 0x46 reads (the hacker's team takes the pack, pos 12; the respawn time a quarter, pos 17). The
  end-to-end check plays it in every mode with a pad (rule `emp_hacks_pack`: every game is sent the pad running 0x0B1F
  with the hacker's body in 0x18FC, from the cast on); written, not checked live.
- A body's world now answers whether an entity is valid (STUConfigVarGetEntityExists, driver.BodyWorld.EntityValid) for every entity the
  match has facts of (FilterFacts: the players, their living bodies, the bots, the made bodies), where it knew only its
  partner, the entities it was told of and the made ones: the team controller's 0xC90 pos 66 needs it to see its owner's
  pawn and let hero select close (its pos 65 holds 0x738 open_hero_select up through pos 73 while the pawn is no valid
  entity). So a graph played on a hero or a bot that tests its hacker or its sender (the hack's 3 s test, Roadhog's hook's
  0x01C9 pos 48 before pos 46 sends him 0x622 and pos 41 asks his voice criterion) takes its way for a valid entity when
  that entity is one of the match's; not run offline on those heroes, written, not checked live. Junkrat's RIP-Tire (0x0233), which tells him of itself through 0x1B, is made when the cast's placement
  (0x0232 pos 37, STUStatescriptStateValidatePlacement, gap-validate-placement) finds ground, and driven by his controls (gap-made-entities).
- Made entities now take a graph's damage and shots (gap-made-entities), so these run once one
  breaks: a broken barrier's 0x53 starts Reinhardt's lockout (0x0096 to
  0x0095, tested with the barrier's health taken), Zarya's bubble's 0x146 and Blocking (0x0256; run since the Blocked message, gap-zarya-pr106), and the other
  barriers' Blocking. Mei's wall's 0x5F5 and Blocking (0x0636 pos 36, 37) and Symmetra's barrier's Blocking (0x156C
  pos 31) wait on more: tests a made entity's world does not answer (hostility, an entity filter, another entity's
  variable). Orisa's barrier graph (0x0BD8) runs where her volley lands, which the server does not model.
Readings, not yet verified in client runs:
- A made entity's graphs are owned by the entity itself; what the client binds for the initial graphs it builds is not
  read (StatescriptComponent_InitGraphs' callers). The one such graph the server runs that reads 0x1B reaches the hero
  through its pet owner (0x25B4 pos 4). A shot's landing graph would be the shot's owner's (0x09BB sends it the hero's
  stats 0x2B9 and 0x2B7 and voice criteria, 0x0258 reads the hero's variable 28985 through it, as a shot's owner is its
  volley's, UnitSpawner_BuildSpawnRecord); the server runs none.
- An aura's instance is owned by its applier, as menkai has it; the client has no code for auras. Its plays and auras
  that name no instigator, and its SubScript children's, pass on the aura's instigator, where the client's play would
  take the owner.
- A launch handed to a running instance (policy 2) leaves its owner as it was.

## gap-object-kinds

A map object the server makes holds the filter word (component 26) the server sends in its create; the client has no
other source for it, and copies it into the entity's class word (`match.shotCandidate`). The entity filters' kind masks
test that word, so an object is a target only for the kinds the server gives it. A health pack pad carries its placement's target tags, read from
the install (0x29B and 0x29C, the target tag component of its definitions 0xFC2 and 0xFC3; before, a pad had none), and
the kind bit 29 (`packs.Kind`), sent in its create; the match's filter facts and the target searches know it (word, tags,
no team: hostile to every body, as the client's mask test settles a relation through Entity_IsHostile), the
searches see it as the sphere of its pack's pickup volume, a launch on it runs on its component, and its graphs answer
whether an entity is valid from the match's facts. What is open:
- HYPOTHESIS that a pad's word is bit 29: the only filter of the install that names a pack beside kinds (the EMP's,
  0x0B31 pos 40, kinds 0x20000040) needs bit 6 or bit 29, bit 6 is in every hero body's word, and the only other filter
  that names bit 29 (0x0CD4 pos 103, client-only) looks for objects by a tag. Refuted by a retail create of a pad whose
  component 26 lacks bit 29.
- HYPOTHESIS that the client's search measures a pad by its pack's pickup sphere (0x46: 0.7 m, 0.5 m above the pad), the
  pack there or away. Refuted by a retail search that finds a pad farther, or not at all, where the sphere is in reach.
- The other objects (doors, carts, walls, the hero pads) have no kind bits here: what retail sends them is not known, and
  their word feeds the client's physics class word, so none is given. They are no search candidates and have no filter
  facts; a filter that names a kind still leaves them out.
- The hack itself (0x0B1B pos 50, kinds any, its tag lists name 0x29C) finds the pads now, but its TrackRay (pos 59) is not
  modelled (gap-instance-owners), so only the EMP hacks a pad on the server.
- The stealth's detection (0x0C9B pos 128, kinds 0x40000) refuses a pad by the mask test, in the team modes and in the
  free-for-all ones (an asker of the free-for-all team and an entity of no team are hostile, as with any other team): the
  end-to-end rule `detection_takes_no_pad` judges it on the words the games hold, and caught the free-for-all case, where
  the masks had been left unsettled and the reading from before the words took the pad. Written, not checked live.

- A made entity's kind bits (`entities.Entity.FilterWord`, after LeSqueed's vm-casc-parser commit 71dc61a4): the client builds
  none of its own (CODE in vm's reading: the word's writers are the component 26 update, which sets the dead bit 4,
  and from and for the team bits and bit 29), so the server's create decides them. HYPOTHESIS
  (the client constant entities.kind, 0x40 for a definition with a health component): read from the filters, the barrier
  lists need bit 6 (0x44 n78, 0x139 n95, 0x7D n33) and the searches of kinds 0x80 alone (0x27 n6, 0x43 n63, 0x10A n46,
  0x1DB n66) must not take a barrier or a turret. Refuted by a retail recording of a barrier's or a turret's component 26.

## gap-statuses

The statuses run (the PlayScript action and its four launch policies, the target search of TrackTargets, auras put by
ApplyAura states and by strikes, the combat modifiers), tested offline only: no run of the game has shown any of them,
and no key records a status, as the keys hold only the pawn. What stays open:
- Whether the client takes a root instance with no parent made mid-match on an entity (a launch, an aura). The model of
  the client's frame reader in the tests takes it; only a run shows the game does. A PlayScript the owner's client
  predicts on its own hero could make an instance under the same id as the server's, or under another one.
- A graph that runs on one entity reads another entity's variable (an aura's graph reading its source's: Crossfade's
  0x267 reads the singer's choice of song, #1735 of 0x266, to heal or to speed) from the component the match runs for that
  entity (`BodyWorld.Others`), the partner's ruleset keys excepted; a state that reads one re-checks every update
  (`runtime.LiveVars`), as it does for a native, since no watch reaches into another component. Before, the read gave
  nothing: the heal song healed no one and the speed song never switched off. The player's body and a training bot's
  status script are read through `componentOf`; the graphs of a made entity run in the entities' own world, which is not
  given the read. Not checked live: the heal of 16 a second (52 amped) and the
  speed song's 1.25 going off at the switch are the card's numbers (the C++ server's notes on that hero), read on the
  server in a test. Amp It Up's heal is continuous: 16 a second for the 0.2 s of the ability's wait (0x277 n7), then 52 a
  second for its 3 s (n9, #215), so 2.3 s after the press an ally 100 under gains about 112, not the 104 of 52 a second
  from the press; measured on the server, the alternative being a retail heal in whole pulses.
- An aura held by an ApplyAura state ends when the state lets go of it: its end, the target leaving its list, or its
  script running no more (a body gone, a made entity taken away). Any other (a strike's) ends with its record's life
  (`m_applicationCountdown`, when between 0 and 9,999 s, counted from each application), as Gibraltar's status code ends one that no
  applier binds; menkai and Gamayun keep it until its graph stops itself. No source acts on `m_applicationLifetime`. A second
  application of an aura on an entity that runs it gives that instance 0x0F again (menkai's rule, the only one; HYPOTHESIS:
  the client has no aura code). Game message 0x10, which two graphs wait for, is not sent on a release.
  `m_applicationLifetime` is the enum STUAuraApplicationLifetime (alternate-platform metadata names: 0 WHILEMAINTAINED, 1
  UNTILCOUNTDOWNEXPIRES, 2 UNTILAPPLICATIONSCRIPTENDS; 50, 6 and 9 of the 65 records), read into `graph.Aura.Reapply` and acted
  on by nothing: every held application ends with its holder as WHILEMAINTAINED would. Acting on it needs, per value, what
  ends a held application (1: the countdown from the application, so a release would not end it; 2: the script alone) and
  which of the fifteen records of 1 and 2 an ApplyAura holds (0x265, Seismic Slam's 0xB4F, is one); with no client code for
  auras each rule would be INFERRED from the names, and it changes when common statuses end. Searched for the client's rule
  (stage 3): `absence` of STUAura, STUAuraApplicationLifetime and STUStatescriptStateApplyAura on both builds (no PC dispatch tables,
  no alternate-platform metadata implementation record; PC code naming them is registration, type getters / and the
  type-name report; console: data create / construct and the enum registration); `field-uses STUAura
  --field m_applicationLifetime` (no access, PC, console). the client says nothing of what ends an
  application, so nothing acts on the enum and no hero's aura changes.
- Instance ids go round 1 to 0x7FFF: the client reads an id as a signed 16-bit word and numbers the instances it makes
  for itself alone -1 down (0xFFFF, 0xFFFE... in the keys), its synced ones the highest plus one (`runtime.LastID`).
  An id comes back only after every other free one, and not before a frame has carried its instance's removal; that the
  client acknowledged that frame is not waited for. An instance made and gone between two frames never reached a client
  and leaves nothing behind.
- A strike's aura gets no parameters (menkai's); Gamayun hands it the strike's amount as 0x2A in place of the damage. 13
  aura graphs take 0x2A with their 0x0F, so on a strike's aura it stays unset. A package with no amount (one blast's,
  aura 0x37D) puts none, as the combat deals no damage with it; a ModifyHealth state's package puts its aura through
  combat.Modify, once with the whole package (gap-graph-damage). An aura's
  instance is owned by its applier (gap-instance-owners), as menkai has it. The two hosted
  ApplyAura nodes (`m_overrideApplicationEntity`: Death Blossom's `0044`, Deadeye's `022F`) put theirs on each target, not on the host.
  A training bot runs its body statescript from its make, which the statuses put on it run in. A bot that a status's
  instance or a launched knocked-down script (224E) holds with one of its animation states on stands and does not fire
  until the state ends; another launched graph's animation (a pull, a hack) does not hold it.
- An instance's variables are kept from the clients by its own graph's list of server-only variables (`m_serverOnlyVars`),
  for every body and every entity that runs graphs: a variable number means something else in another graph of the
  same body (Tracer's `#D7`, the rewind duration, is synced in her graph 001A and server-only in the elimination
  scorer 01D8). Before 2026-10-16 the body's graphs shared one list (the union), so 33 of the 39 bodies lost a
  variable one of their graphs syncs, Tracer's Recall its duration. The entity's own variables, which belong to no
  graph, are withheld by no list from a player's body or a bot's (`driver.Config.OwnServerOnly`, after LeSqueed's
  vm-casc-parser commit caea729b): MEASURED over the install (`TestTheServerOnlyListsNameInstanceVariables`), every entry of
  the 531 is used by its graph at the instance scope only, and no node the client runs reads one. Before 2026-10-21 they
  were withheld when any graph of the body listed the number, so the elimination scorer 01D8's own #417 and #2413 kept
  the ball form's in-the-air bit and its slam's floor ray (graph 0x160A n1, n95) from the owner (`slam_height_test.go`).
  HYPOTHESIS that this is why the slam did not go in the live session of 2026-10-21 07:04 (no recording of it): refuted
  by a session on this fix whose slam still does not begin in the air high over the floor. The observers' frames (other clients) still withhold such an entity variable,
  as vm's do.
- An out var that names a place inside a variable (an element or a member, as 224E keeps its statuses in
  `#7B28[#27].6BD6`) is written for every entity: an array grown to the index, a single value taken as element 0 (as
  the index reads it), a structure made by member key. Before, such writes were dropped.
- StopScript ends an instance made mid-match, or a SubScript's child whatever its root is; the hero's own root instances that
  stop themselves run on as before (the answer keys pin that; the client's own rule for them is not read). One that names
  another instance is not modelled. Before 2026-10-17 a mode graph's child was not stopped: Elimination's duel intro (0xD0B pos
  98, child 0xD42, taken when two players are in the match) and Yeti Hunter's (0x112A pos 58, child 0x12A9) never ended, so
  the mode stayed in its setup with its spawn rooms shut. The client posts the stop event of the instance with no test of how
  it was made (action, PostStopEvent).
- The target search reads its fields as the client's scan does where that was read (config registration): `m_lineOfSightRequired` is the line of sight, `m_maxNumberOfTargets` the most it finds, `m_sortTargetsBy` and `m_sortTargetsRule`
  the ranking. The rest is Gamayun's reading. The state around it follows the client's update
  and scan: it scans when it begins, then once per command frame, at the frame's last millisecond, when the frame is due
  by `m_updateRate` (1, 2, 3, 4 scan every 3, 6, 12, 30 frames, at the frames where the FNV-1a hash of the node's
  RID (`m_indexInNodesArray`, the config's) xor the entity id, plus the frame, divides by the
  period; any other value scans every frame). A member
  stays in the list until a scan tests it again, which only a state with `m_allowTargetsToBeRemoved` does, and drops when it no longer
  passes, after `m_delayBeforeRemoval` seconds counted from the first scan that lost it when that is set. HYPOTHESIS, refuted by a
  scan on a frame the hash does not predict: the server's command frame is the client's tick word (the host's) and its entity id the client's. HYPOTHESIS,
  refuted by a list in which a member that no longer passes stands before one that passes and ranks better: a state with
  a ranking lists what passes in the search's order and the members kept without passing after it. The client's
  replay of a scan stored for a tick is not modelled. The keys do not show any of this: the target search
  moves in them only the case below. The filters' `m_requiresBitmask`, `m_acceptRelativeBitmask`, `m_rejectBitmask` and other fields
  are not read, nor, where an entity has no filter word (a made entity), the kind flags `m_acceptBitmask` names beyond 1 (menkai: the
  stun wants flag 64, which a body's word carries). On the keys this shows once: Zenyatta's Transcendence (`017B`) finds the pawn, where the client found
  nobody, and the runtime ends three states the client never began (3 runtime-only tokens; no client change lost). Agreement with Gamayun's own vectors (made by
  that implementation): 505 of 505 searches, 720 of 720 filters, 1,326 of 1,326 relations, 1,440 of 1,440 answers; the
  other 95 searches have a cone and no axis of its own, which Gamayun applies to nothing and this search points along
  the facing of the entity it searches around (a swing), so the test counts them apart.
  The sight test also runs the expressions the client runs once for each candidate, with that candidate as `param`
  (`runtime.EntityParam`; 18 of the install's 297 TrackTargets states read it: 9 in the rays, 14 in the point, 2 in
  `m_lineOfSightExtraRayCastPoints`): the rays `m_secondaryLosChecks`, the point `m_lineOfSightOverrideEndPos` where `m_useLineOfSightOverrideEndPos` is set, and `m_requireSecondaryLosCheckSuccess` (the rays alone
  decide). After them the rays go to the candidate's own points in the client's order (`query.seesPoints`, after LeSqueed's
  vm-casc-parser commit f10286ad, gap-sight-points): the hard points `m_lineOfSightExtraRayCastHardPoints`, the places `m_lineOfSightExtraRayCastPoints`, the offsets
  `m_lineOfSightExtraRayCastOffsets`, the centre hard point, 0.3 of the height, the high hard point (else 0.6), and the side rays of `m_lineOfSightExtraRayCasts`.
  Not read: the condition under which a shifted ray first tests that its origin reaches the shift, and `m_lineOfSightBlockedByAllTeamCollision` (the
  first cast). Not checked live.
- The combat modifiers are Gibraltar's reading (four kinds, a factor flag, two tag lists, its floors, the body graph's
  four modifiers left out); menkai reads the same fields otherwise. Where the floors come from Gibraltar does not say.
  A heal meets them by its package's tags as a strike does (`healFrom`, after LeSqueed's vm-casc-parser commit 9a1ffda6:
  the Biotic Grenade's anti-heal 0C72 n17 lets a heal tagged 0x293E through), and the target tags a body's graph gives an
  entity (ApplyTargetTags STUStatescriptStateApplyTargetTags, the add and remove actions) are held on it (`match.heldTags`, after 4976153d) and
  read by every script's filter facts, the map objects' and the mode's TagsOf: the anti-heal's 0x2FB (0C72 n7) holds on
  the enemy for its 4 s and the health pack's 0046 n1 leaves an anti-healed body's pack be. A bot's script answers
  STUConfigVarGetPrimaryPossessorEntity and STUConfigVarIsEntityAIBot of the entities the match knows (`EntityFacts.Controller`, `Bot`). Not checked live.
  The tags a definition gives its entities are every definition's STUTargetTagComponent, not the playable bodies' alone
  (`graphmap.Comms` "tags", decoder version 47, after LeSqueed's vm-casc-parser commit 354504ce; MEASURED d47: 328
  definitions, 12 with the barrier tag 0x3A), so a made entity or a pet carries its own.
  Its 240 scaling cases agree (made by its retired C++); no modifier has been seen to act in a run. A modifier applies only
  when the strike's other party passes its filter for the kind (`combat/mods.go` admits, after LeSqueed's vm-casc-parser
  commit ae71a630; CODE in vm's reading): the source against `m_receivedDamageFilter` for a taken kind, the target against
  `m_outgoingDamageFilter` for a dealt kind, by the body's filter test (`driver.BodyWorld.PassesFilter`) with the party as parameter 8;
  so Deflect's factor 0 (0x3A3 n107, source in front of the body) no longer takes away a quick melee from behind. The filter
  is skipped only when neither party is valid (CODE..); a strike with no source on a valid target goes to
  the world's filter test with the invalid source, which answers 0 for a candidate in no entity map
  (CODE: 1 only with no filter record; 0 otherwise), so `admits` refuses an invalid party
  itself and the modifier is left out. Open: a valid party's filter that a world cannot answer still applies (logged once).
  The worlds' own PassesFilter (`script/driver/evaluators.go`, `entities/world.go`) answer the same: refused and settled
  for an invalid id with a filter, passed with none.

## gap-graph-damage

Every hero deals and heals what its graphs' ModifyHealth states give (`combat.Modify`, `script/nodes/pickups.go`): the
package the state names, to each entity its TrackTargets state finds, once or over the state's period, credited to the
package's instigator, else the aura's, else the entity whose statescript runs it. The server holds no table of its own
that names a graph, a state or a radius (the melee and sweep tables and `package fight` are gone). Written, not checked
in a live game: a test shows Lucio's Soundwave giving its 25 with credit to him, and the goldens hold what the other
graphs now do (Winston's beam 1 a tick, Death Blossom's 136, D.Va's Boosters 10). A healing whose source is no player (a spawn room's: the
room entity is its instigator) heals the body all the same and counts for nobody's numbers;
HYPOTHESIS: retail credits nothing for a room's heal, refuted by a recorded retail match where a room's heal appears in a player's healing
total. Any other package with no credit does nothing. Open:

- D.Va's Self-Destruct hurts by the graph, written and tested offline, not checked live: the press in the mech runs graph 0xB2F
  once the mech's own charge is full (the mech charges itself, 5 a second and by the 0x0B8B graph every body runs, and a mech called
  after another starts with the charge its pilot kept, see the ultimate-charge gap above; the test sets it by hand), the pilot is put out at once (message 0x16C), and when the 3 s fuse (state 6,
  pos 16) ends the TrackTargets of pos 8 lists the enemies in its 20 m and ModifyHealth (pos 22) hurts each by its distance
  (50 at the edge to 900 at 4 m, 1000 inside it). Two things had kept it from hurting anybody, both general: the search's
  filter asks whether the mech, which hosts the graph, is hostile to the candidate (STUConfigVarIsHostileTo, `m_source` = the instance's
  owner variable), and `Match.filterFacts` did not know a made entity, so nobody was hostile to it; a body pet is now known
  (its master's team bit with the body kind, as its create record carries it; the target tags of its definition; its master
  as owner); any other made entity has a filter word since LeSqueed's vm-casc-parser commits 71dc61a4 and a5011703
  (`entities.Entity.FilterWord`: its team bit and, for a definition with a health component, the kind bits 0x40 of the
  client constant entities.kind, HYPOTHESIS in gap-object-kinds), which its create's component 26, the searches' facts and
  the filters' facts carry, with its definition's tags; the relation classes
  STUConfigVarIsHostileTo and STUConfigVarIsAlliedTo asked in a made entity's own graphs know its team bit and owner (`entities.RelationHost`),
  and a search whose masks ask only kinds is settled by the candidate's word whatever the asker's (`query.Passes`): before
  both, the RIP-Tire's blast killed its own owner (graph 0x233 pos 60, kinds 128, took everybody; "Menkai killed Menkai",
  live 2026-10-16) and its enemy search (pos 49) found nobody; the search wrote no distances, and the blast reads the falloff from `#9326[#39]` (`m_out_TargetDistances`, "the
  query's" in the C++ docs): an empty list read 0 for everybody, the inner circle's 1000. The state now writes the distance of
  each listed entity beside the list on every scan (`nodes.TargetMeasurer`, `query.Distances`), in the list's order. The line
  of sight and the stale `World.Origin` suspected earlier were not it. HYPOTHESIS: the distance is to the nearest part of the
  body (the search's own measure, a Reaper 18 m away is 17.5 m), not to the entity's position; refuted by a blast whose
  damage falls by the distance to the position. The six other graphs that name `m_out_TargetDistances` (0x233, 0x96B, 0xC51, 0x1502,
  0x160A, 0x1804) get the distances too; no golden moved, and the offline answer keys do not read them (the key runner has no measuring
  world, so a key's TrackTargets writes none). An enemy 18 m
  away loses the graph's 182.8, one 22 m away nothing (offline). Not built: what the damage's
  knockback rings do, and the credit of the kills.
- The pilot's controller question and what hangs on it (`pet-ult`, written and tested offline, not checked live): a state that
  asks who controls an entity (STUConfigVarGetEntityController) now re-checks every update whenever its world can answer, not only once the world
  has: 0x26A node 2 asked in the pilot's first frame, before her mech took her controls, got "the entity itself" and stayed on
  its true branch for good, so while she drove her false branch (hide and protect the pilot, stop her Call Mech) never ran and
  nothing copied the mech's charge into her `#2511e` (the true branch's n147 and n148 run when the mech lets go). Two more
  general answers were missing for the new mech to read that number: a body pet's master (STUConfigVarGetPetMaster) is the player it was
  made for (the pawn asked about was the null entity), and a pet's read of a variable of its master's pawn gives what the pawn's
  graphs wrote, the ruleset-key stand-in only when none did. Effects: D.Va's pilot is protected while she drives (the combat
  refuses to kill her, so the body the controls drive is killed, for every hero alike, with only what the graphs give: the mech dies, lets go of her and she stands on her own body; what a pilot's own death while she drives does stays open, above), Brigitte's and
  Sigma's graphs and hers each lose one sent state, the polled switch (an untrusted native, `TrustedNative`; HYPOTHESIS: the
  client answers the same from its component 43, which would make it trustworthy and send it again; refuted by a live
  session whose client flips that switch against the server's), and the transcripts of D.Va's frames change by a few bytes
  (`golden_hero_edges`, `golden_wire_match`: no entity id and no event moved). The answer keys: D.Va 76/81 to 77/81 (own),
  78/81 to 79/81 (seeded, forced), no other hero moved.
- The targets a graph's TrackTargets finds are those of the search at the update that runs it (the bodies' current
  places); the client's own hit is at its view tick (lag compensation). A graph's hit is as late as the shooter's
  command and no more lagged than that.
- An ability's own stats are its graphs' TrackStat (`nodes.trackStat`, the player's board through `BodyWorld.Stat`; 491 nodes
  in 208 graphs): the Dragonblade's final blows are 0x0304 n70 (0x...2B3 and 0x...2B4), run on the Eliminated its body is told;
  HYPOTHESIS that the client's handler adds the node's amount as the board shows it (no client reader read), refuted by a
  board whose ability stat moves by another amount than the node's.
  A made entity's TrackStat goes to the board too (`entities.Config.Stat`), and a stat a graph names for a made entity is its
  master's (`match.trackStat`): the barriers' and the turret's graphs hold 13 such nodes, for the player that played them
  (variable 27) and the attacker. HYPOTHESIS that the client counts a made entity's stat on its master's board (no
  client reader of TrackStat is read), refuted by a board where a turret's kills count on no one. The dash's refund for an elimination is the dash graph's own answer to that
  Eliminated (0x01DB n9), told to the final blow's player and to every player the death credits without it
  (`combat.creditOthers`), no longer to the assisters; the module that refunded it by hand, and waited for a dash that was
  running to end, is gone (after LeSqueed's vm-casc-parser commit c6a7e5c6). A made unit's death by a player (a body its made
  controller plays) is told as a training bot's (`combat.unitEliminated`): the kill, the ELIMINATED notice naming the controller,
  the credit and 0x93 with the credit flag. INFERRED: no graph sends 0x93 (143 entries take it), so who is told it is the
  engine's; a unit is counted as the engine's AI player, as the bot is. A hero's pet and a death with no player behind it
  tell no elimination. HYPOTHESIS: a refund sent while the dash runs is
  kept by the graph as the client keeps it (the module noted that the ability writes its cooldown when it stops, which
  would undo it); refuted by a refund lost after a kill in the dash's wind-up.
- A package reaches a made entity that holds pools, and a made entity's own ModifyHealth states give theirs through the
  combat's Modify like a body's, credited to the entity's master up the chain of makers (gap-made-entities). Written,
  not checked live: no run has shown a made entity's graph dealing damage.
- A period's amount is spread over the updates as the part of the period that passed (unverified as the client's
  reading).
- A one-shot state (`m_finishStateAfterModification` set, no `m_loopModification`, no period, in no state's subgraph: 78 of the install's 210
  ModifyHealth states) finishes in the tick it gives its package to the targets it begins with, and goes on from its
  finished plug (16 of them name one); the client has no class for the state, so this is the server's rule read from the
  graphs (HYPOTHESIS: the retail server does the same; refuted by a graph that reads such a state as still on after it
  gave). One in a subgraph stays on with its parent and gives to each target as it comes. The package's expressions
  read the target they are given to as `param`, the number the install's TrackTargets use for the entity of a
  per-target expression (HYPOTHESIS for a package: only Winston's Jump Pack impact reads it). Not checked live.
- A state with no period that stays on gives its package each time a target joins its variable: a target that leaves
  and comes back gets it again. Swift Strike's ModifyHealth 0x1DB n12 starts at the graph's entry and stays on for the
  body's life; n67 and n72 empty its list #375 at each dash's begin and end, and its TrackTargets n69 keeps a target to
  the dash's end (`m_allowTargetsToBeRemoved` 0). Kept once per activation, a dash hit each enemy once per life. The
  trackers that drop a member after a delay feed the same rule: Reinhardt's charge brush (0x7D n33, 0.3 s), 0x1537 n184
  (0.3 s) and the map kill volumes (0xC3E, 0x1660, 0x2EE4, 1 s). HYPOTHESIS, read from the graphs (the class has no client
  code); refuted by a retail dash that does not hit an enemy the last dash hit. Checked live: three dashes through one
  bot hit it three times, and a reset dash hits again an enemy the first dash hit.
- A graph's heal tells the healer's graphs (the ultimate charges by what it gave) and counts for the healing stat, but
  earns no On Fire credit as the Biotic Field's does.
- A ModifyHealth package's knockback is given (`combat/knock.go`, `Combat.Modify`, after LeSqueed's vm-casc-parser commit
  c6a7e5c6 `combat/knockback.go`, read again in the client): the record its builder fills, read by the package's field
  table, is the centre `m_knockbackSourcePosition` (a position, or an entity: GetOwner in 21 of its 49 uses), the
  package's own velocity `m_knockbackOverrideVec`, the push `m_knockbackLateralImpulse`, the lift `m_knockbackVerticalScalar`, the least vertical speed `m_knockbackMinVerticalImpulse`
  (default -FLT_MAX) and the top speed `m_knockbackMaximumVelocity` (default FLT_MAX), and the rings (`m_radius`, `m_knockbackLateralScalar`, `m_knockbackVerticalScalar`).
  `m_knockbackMinVerticalImpulse` was read as the lift before; it is the floor of the vertical part. The velocity is the client's push vector
   for every body (`Knockback.velocity`): the gap from the centre to the sphere of the body's radius at its middle picks the
  rings' scalars (1 and 1 with no rings, 0 past the last); the direction aims from the centre (moved out sideways to the radius
  when it is within it) at 0.2 m over the closest point of the body's axis from a third of its height to its top; the push is the
  ground part of that direction normalised, the vertical part the direction's height times the lift; a package's own velocity
  replaces both; inside a ring that lifts the vertical part is raised to the floor, and the length is held to the top speed less
  the body's velocity along the push. A record pushes only when its push or lift is over 0.004 or it names a velocity.
  Every target it is given to that has a mover (a player's own body, the pet a player drives, an undriven body pet; not a training
  bot, not a dead body, not one an Attach holds, K4) is pushed by `Mover.KnockFrom`, from where it is when its tick takes it (K3
  held in effect). HYPOTHESIS (K2): the server pushes another body by the vector the client computes only for its own ('s
  one caller is, the owner's own projectile); refuted by a recorded push of another body that differs from it.
  HYPOTHESIS: a centre that is an entity is that entity's place, its feet for a body (reads a centre of kind 0xA from its
  transform unverified); before, the 21 packages centred on an entity (the Jump Pack's 0x10A n15 and
  n21 among them) pushed nobody. Not read: the branch on the push context's (a fixed direction and the
  first ring's scalars), whose record field is not found; the crouched radius (the stance's) is the standing one here.
  The package-level scale of the mech's release (`m_knockbackVerticalScalar` 1.15) is the lift now (K1 is settled by the record's layout). A training bot
  takes it on a mover of its body (`match/botknock.go`, below in gap-training-bots). Not given: a made entity's with pools but no
  mover. Written, tested offline, not checked live.
- A package that names its own velocity (`m_knockbackOverrideVec`, four in the install) is a directed push: the record's flag (push
  context) makes the client's push that vector, its ground lanes times the ring's push scalar and its height times the
  ring's lift scalar, then the scale, the floor and the top speed as above; the package's push and lift do not enter. The
  Soundwave (`0x776` pos 30), graph `0xB27` pos 154 and the Whip Shot (`0x1259` pos 32) push what they hit along it.
  HYPOTHESIS D1: a package with no centre searches its rings at 0 (none of the three names rings that are not flat). Not given:
  the Coach Gun (`0x1513` pos 41) and `0x1C6` pos 33 name one in a volley's impact, and no impact pushes on this line (the
  impact's package is not knocked). Soundwave's vector is built by `STUConfigVarClampDirectionVectorToAngles` (`expr/configvar.go` `clampedDirection`, the
  client's), after coolekuh's PR #64 (`knockbackOf`, `clampDirection`).
- An explosion pushes the bodies its relation bytes reach (`combat/rockets.go` `knockAround`; `Reach`: the enemies, the allies,
  the shooter's own body by `m_modifyHealthSelf`), each once, when it is within the explosion's last damage ring and the blast sees it
  (`inSight`, the blast's filter category), by the same vector about the blast (`explosionKnockOf`): the shooter's own times the
  block's `m_selfKnockbackScalar` (1 when unset), the others at 1. The shooter's is the push its client predicts for its own
  projectile (`Explosion_ApplyKnockbackLocal`). The points S1 to S3 of the reading before are settled by: the
  ring is searched at the gap to the sphere of the body's radius at its middle, the reference point is 0.2 m over the closest
  point of the axis (with the 0.004 test and the move out to the radius), and a direction with no ground part
  gives no horizontal push. MEASURED (session S70, 2026-10-18 18:35, frame 7072, read by LeSqueed's commit): a body on a rail
  that fired a rocket at the floor below it took no push in its client, the rail between the burst and its middle, which the
  sight test now gives. HYPOTHESIS: the shooter's own body is reached only by Self (13 of the 15 explosions that push have it;
  0x00BB n1 and 0x157C n85 do not, and no longer push their shooter); refuted by a recorded push of a shooter by one of those
  two. A blast's damage (`combat/rockets.go` `blast`, after LeSqueed's vm-casc-parser commits f62fc71a, f5b22fd8, a293810a and
  a2142871) reaches the bodies its relation bytes reach that it sees (`inSight`, as the push): an enemy that is not phased its
  amount, an ally the package's aura alone, the shooter its share `m_selfModifyHealthScalar` (0.5 on a rocket, 0 on a frag grenade; absent
  read as 1, `combat.own_share_default`, CODE). HYPOTHESIS that the record slot is the shooter's share
  (its reader is not in the client); refuted by a retail rocket that takes its shooter other than half its damage. Written,
  not checked live.
- A hero's body holds the pool of every HealthPool state of its graphs besides the body graph 0033 (whose states are the
  hero's own pools, which the player's `Pools` already reads) from the state's begin to its end (`combat.BeginPool` and
  `EndPool`, through `driver.BodyWorld`; made entities' own states are `entities`, gap-made-entities). The install has 57
  such states (45 health, 3 armour, 9 shields). One that is neither temporary nor named raises the base pool of its kind
  (its maximum by the pool's, its amount by its start), the C++ server's rule for the pools that count
  (`health_pools.cpp` `setup_of`). A temporary one (`m_transient`: 6 states, 0DF3 n0, 12C1 n6, 1566 n12, 1721 n9, 1D03 n6,
  073B n5) or a named one (`m_healthPoolFamily`: 5, all temporary) is a part of its own in the list of its kind after the base
  pool, with an id of its own, holding what its state starts it with and with a maximum that is what it holds (an ability's
  extra is not a capacity: a constant maximum would make the shield question of 0033 n52, which compares the per-pool
  sums, see a shield below its maximum while a temporary one decays). On the wire each part carries its state's four
  flags in the bytes the client registers under their names (`world.PoolFlags`; CODE, the PC's
  MirroredHealthPool registration: `0E8A5C8E` m_transient, `64839023` m_recoverable, `BFA825EA`
  m_actAsUnrecoverable, `30465518` m_intrinsic; alternate-platform metadata registers the same names at the same
  offsets). The state's m_transient, m_recoverable, m_actAsUnrecoverable and m_isIntrinsic go each into the byte
  of its name; a field the state does not set leaves an entity's own pool's flag (`world.OwnPool`, `{0, 1, 0, 1}`).
  INFERRED: that the engine copies each state field to the byte of its name (the state has no client class); refuted by a
  retail recording of component 51 whose part bytes do not follow the state's fields. A pool whose flags are not the own
  pool's is a part of its own. The client's HUD bar draws a part as health, armour or shields only when is set and
   clear, and its flagged sums add the same parts; the server's flagged sums follow
  (`PoolFlags.Counted`). DATA (the current graph cache, the 63 HealthPool states): m_recoverable is set in all 63, false in
  the 6 temporary ones and 0x11FC n4, a variable in 0x2A2F n17/n19/n26 (the negation of their m_transient);
  m_actAsUnrecoverable in none; m_isIntrinsic true in 15, false in 2 (0x12F n187, 0xD2F n1). An earlier reading of an
  older cache (m_recoverable false in all 60) disagrees with the current one; its cause was not looked for. Until this, the server wrote m_transient into
   and m_isIntrinsic into. Damage takes the parts of a kind before its base pool, the latest
  first, and a heal fills the base pool and the parts that are not temporary; HYPOTHESIS, the alternative being the C++
  server's order (the base pool first, the parts in the order they came on, a heal filling every part); neither has
  a live verdict (`health_answers` and `barrier_pools` are pending in `settings_status.tsv`); refuted by a recording
  where a hit on a body that has an ability's pool lowers its base pool of that kind while the ability's part is whole
  (or the reverse), or where a heal refills an ability's pool. A ModifyHealth state that names a pool by
  `m_healthPoolFamily` (2 of the 210: 0DDD n3 and 1D02 n70, both damage over a period of 1 s, naming the pools of 0DF3 n0 and
  1D03 n6) gives its package to the parts of that identifier alone, and nothing else is hurt (no hit marker, credit or
  death: it is the shield's decay); a body that holds none takes nothing. HYPOTHESIS, refuted by a game where such a decay
  lowers the body's other pools. A ModifyHealth state also aims its package at a pool through the variable it reads in
  `m_healthPoolHandle` (1 of the 210, 073B n4, the barrier's decay, reading #5275): a HealthPool state that names a variable in
  `m_out_HealthPoolHandle` (5 states, the temporary ones above, all with #5275) writes the pool's handle there when it begins, the
  identifier it names, else the number the body gave the part. A HealthPool state writes what its pool holds to the
  variable `m_out_curPoolHealth` names (60 states in 40 graphs: the body graph 0033's three at #520, #2311 and #7789, 073B at #199)
  when it begins and then each update, one update behind the combat (`nodes.PoolReader`, `combat.PoolLeft`): a part's
  amount, else what is left of the kind's base pool. The remainder is how 073B ends the barrier: its switch (n7) reads
  `#199 > 1` and its false branch ends the aura when the 750 shields are spent, 6 s after the drop. The client runs the
  HealthPool and ModifyHealth states as plain states that do nothing (typeinfos and, both built as
  STUStatescriptState by, every hook the no-op at; `m_out_curPoolHealth` and `m_out_HealthPoolHandle` sit at
   and with a descriptor of their own, `m_healthPoolHandle` at with the expressions'), so
  nothing in the client writes them: the evidence that the server does is the graph.
  The variables the states name (#199 and #5275 in 073B, #520, #2311 and #7789 in 0033) are exactly the entries of each
  graph's sync table (`sync_vars`), and the barrier's switch and its bar mapping (n13) read #199. The recordings do not
  watch these graphs, so there is no value to compare. HYPOTHESIS: the retail server writes the pool's remaining amount
  (not its maximum) into `m_out_curPoolHealth` and a pool handle into `m_out_HealthPoolHandle`, and a ModifyHealth with `m_healthPoolHandle` aims
  at that pool alone; refuted by a recording of a barrier instance whose #199 does not follow the shields, or whose decay
  is seen on the ally's health. Each instance keeps its variables by its own graph's server-only list, so 0033's #520 (the
  health pool's amount, server-only in the hero root script 004B) reaches the clients with #7789; when only #7789
  did, the goldens of the heroes with armour (D.Va, Reinhardt, Winston) and of the clients that watch them gained 8 to
  26 bytes in their final lines. Made
  entities' states do not write (their world is no PoolReader). A healing package that names a pool is not run (none exists). A kind holds 15 parts at
  most beyond the base one (the client's list of sixteen); the 16th is refused with a log line. A pool of a state begun
  before the body's health record exists makes the record at full. Only a player's body takes pools (a training
  bot's status script is not wired to the combat's pools). Written, not checked live: the game must show a
  temporary shield's bar and its decay.
- A graph's StateInvincible (`D07EBF01`; 34 states in 29 graphs of the install, 33 with `m_target` the graph's own
  entity and one a variable) holds its target from its enter to its end, and the combat's one damage entry refuses every
  hit on a held entity (a graph's package, an explosion, a shot, a kill with a killer; healing and the aura-only package
  are not refused). The client has no class for the state (it builds the base state class), so the rule is the server's.
  Held by a state twice or by several states, the entity is held until the last lets go. A package goes through only when
  it sets m_evenIfInvincible, whoever its source (DATA: 7 ModifyHealth packages, among them Ice Wall's own end 0x0636 n3
  and 0x026A n135; no field lets a package from the held entity itself through, as the code did before). The world's own
  kill (a kill volume, a fall, a player's own death) goes through unless a holding state sets m_immuneToKillVolumes (4 of
  the install's StateInvincible nodes: 0x0C1A n45, 0x0C51 n140, 0x0EE4 n70, 0x1A2A n87); the test switch's hold is not
  immune. INFERRED from the fields' names (the server decides); refuted by a held entity a package with the field leaves
  whole, or a retail held body that a kill volume does not take while its state names no immunity. Held entities are the players'
  bodies, training bots and the made entities with pools (a graph's package refuses a
  held one in `modifyMade`; shots meet body pets and made entities with health, gap-made-entities). Not checked live.
- A body for which a STUStatescriptStatePhaseOut is on is left out of what its enemies do (`combat/status.go`): its
  enemies' shots and projectiles do not meet it (`meetable`), their blasts miss it (`blast`) and a strike from another body
  does not hurt it (`damage`; a kill outright and its own strikes still land). One of m_type ENEMY_AND_FRIENDLY (enum
  STUPhaseOutType, 17 of the install's 73 PhaseOut nodes: Recall 0x001A n3, Fade 0x0F7C n1, Freezethaw 0x1A5A) is out of
  its allies' reach too: their impacts do not meet it and no ally's heal lands (`healThrough`). A heal that no player gives
  (a health pack's, a spawn room's) lands: Meteor Strike drops its pack block #11252 (0x0C51 n134, the only writer in the
  install) at the dive's end (n28) while its PhaseOut n161 stays on to the strike's end (n48), and the pack (0x0046 n1) tests
  only #11252, death and the anti-heal tag. MEASURED (live 2026-11-26, Practice Range, 4 landings on pads): the gap is 31
  frames, as long as the body's finder cycle (0x0033 n33, Wait 0.5), so before the change every landing on a pack took the
  pack and healed nothing; after it, all 4 healed. INFERRED from that data; refuted by a retail pack that a phased body takes
  with no heal. An explosion reaches a
  phased ally only when it sets m_affectPhasedOutAllies (0x007B n2, Biotic Grenade 0x0B97 n1). The class has client code
  (its begin links the state into its entity's list of such states, shared with 16 other status classes), but the
  reader of that list that applies m_type is not found, so the rules are INFERRED from the names; refuted by a retail body
  in Wraith Form taking a hit, or a Fade healed by an ally. The variable IsPhased (#530), which the combat read before, is set
  by Stacks inside those PhaseOut states; the searches of the graphs (`match/statuses.go`) still read it. Not read:
  m_canceledByPhasedOut on a ModifyHealth package (1 on 4 looping damages, 0x0139 n15, 0x0261 n2, 0x0F76 n51,
  0x157C n170; 0 on the 6 that pass invincibility; absent on 211): its default, and so what an absent field means, is not
  established. A phased made entity is left out of its enemies' shots and projectiles as a body is, but its maker's
  (`meetableMade`), and refuses another's strike (`damage`), both
  as it is on the server now: Brigitte's barrier is phased from its lower on, a few ticks before its shapes go.
- A player's body hit by another is told "damaged" (0011.025, message.damage_taken) with the amount, the attacker, the hit's tags
  and the line from the attacker, as a training bot's was (`combat.tellHurt`), and the one a heal reaches is told "healed"
  (0043.025, message.healed, with the healer 003E, the healed 003F, the amount 0040 and the tags 0041; the healer's "healing
  given" gains the healer too), after LeSqueed's vm-casc-parser commit c6a7e5c6 (`combat/events.go`). No graph sends either:
  MEASURED in the identifier table's evidence. HYPOTHESIS that the engine sends them to a player's body as to a bot's; refuted
  by a retail recording of a hit player whose graphs do not take 0011.
- A push credit (`STUStatescriptActionAddCGLogicCombatEvent`, 4 in the install, each beside the movement action that pushes) is kept as its victim's last
  push (`combat/credits.go`, `nodes/credits.go`), and a death the victim takes from the world within the push window (the
  client-constants entry `combat.push_window`, UNKNOWN, 5 s) is the pusher's kill. An effect link (`STUStatescriptStateAssist`, 35 states,
  a plain state in the client) is kept with its credit, targets, kind and duration while its state is on and its seconds after
  (`Combat.LinksOn`); nothing reads the links yet (HYPOTHESIS of their meaning: the assists' book). After LeSqueed's
  vm-casc-parser commit c6a7e5c6 (`combat/pushes.go`, `links.go`, `nodes/pushes.go`, `effect_links.go`). Refuted by a retail
  environmental kill after an enemy's push credited to nobody.
- A graph's StateUnkillable (`61FE0F01`; 10 states in 9 graphs of the install: 9 name the graph's own entity as `m_target`
  (8 as the entity, one by an expression; GetOwner is the host of the instance, so a pet's graph holds the pet), one names none; the client builds only its base state class for it, so the rule
  is the server's) holds its target from its enter to its end, as the invincible state does (same book, `combat/holds.go`).
  The combat's one damage entry hurts a held entity as any other, down to zero health, and the hit that empties it is not a
  death (no death, no killer, no elimination, no respawn); a kill (a kill floor, an outright hit) zeroes it the same way and
  Kill still reports true; a hit on it at zero does nothing more; a bot is held the same way. The floor is zero because the C++ server's notes of one mech (its HUD
  shows 0, `dva.md` 3.4) say so; the data has no floor field. HYPOTHESIS: zero for every holder; refuted by a graph with a
  StateUnkillable whose entity is seen on 1 health. Not read: `m_source` (one state, a variable) and the flags
  `m_immuneToKillVolumes` (5 states, true) and `m_optLowestRecoverableHealthPercentage` (one, a float 0.1), whose meaning no data or
  client code gives. `m_countAsDeadWhenHitThreshold` (2 states, true: the mech 0x276 n22, Echo's Duplicate copy 0x1544 n28) picks
  the floor (0, `spends`) and what component 51 shows: while such a hold keeps the entity at zero, component 51 carries a health just above the client's
  no-health test (`combat.heldAtZero`, `heldHealth`), because the client plays the death of a body sent zero at once and a mech
  sent zero blew up at the hit, before its breakdown and eject (live, main bbc688068; `TestDVasMechBreaksDownBeforeItDies`). Its
  pilot's HUD still reads 0, as the C++ server's notes say. That retail sends such a value is INFERRED from the client's rule;
  refuted by a retail capture of component 51 with a held mech at exactly 0. Echo's copy under the same rule is not checked live.
  The mech's graphs read the same value (#253, `Combat.HeldHealth`), INFERRED: told 0, the HUD graph 0x1CF (n24, #253 <= 0) took the mech for
  dead and covered the entry on #33 with which 0x276 n11 stops it, and D.Va drove her broken mech on until the eject. The value is above
  the compares' tolerance (1.19e-5) for that. `OwnerDead` (driver/body.go) is false with it. A made entity with pools that is held at zero (a body pet, for one) is not declared dead by the match
  (`stepMade`) and gets `combat.DepletedFlag` (entity variable #33688 = 0x8398): true while held with no health left,
  false when it has health again or nothing holds it, written by the engine because no graph does (the C++ server's
  reading, `dva.md` 3.4) and tested by graph 0x276's entry for game message 0011 (n131, `#33688 &&!#842`). The message
  itself is the ordinary one: every hit that took health sends it (`petHurt`), so the hit that empties the pet sends it
  after the flag is set. Not modelled: the flag on a player's body or a training bot held at zero, the message sent again to
  a held entity at zero (a hit there takes nothing and sends nothing; the C++ server's notes leave it open, `dva.md`
  13), and the C++ server's dooming of an entity that is let go at zero (HYPOTHESIS there too: here a pet let go at zero
  dies at that tick, with the killer and the weapon its own last package names (`modifyMade`; the mech's 0x276 n7 names the hit that
  broke it), INFERRED, and with no killer if its graph sends none). The flag's clearing at a heal is a
  HYPOTHESIS (the C++ server cleared it with the health), refuted by a graph that needs it still true after a heal. Not
  checked live.

## gap-training-bots

The Practice Range's training bots, as play-tested; what is the server's own rule and what stays open:
- A bot's AI is its spawner's graphs (the patrol 0xB8E, the shooter 0xB92: graph data d37 holds them), run on the server for
  its controller entity with the spawner's variables (`match/botai.go`, after LeSqueed's vm-casc-parser commit c6a7e5c6):
  the AI states are requests (`nodes/ai.go`) that `driver.AIEngine` reads as the pawn's move, aim and trigger, the walk is
  the bot's body's (`bots.Bot.Goal`), and the trigger presses the fire its fire request names (ids bots.fire_input) on the
  bot's body script. MEASURED in a bench run: a patrol bot sets off 3 s after its make (the graph's waits of 2 s and 1 s),
  waits 1 s at each point and walks on; a shooter fires after the 2.75 s its "spawned" quiets it. What is not the client's
  or the data's: which move event is "arrived" and which "failed" (HYPOTHESIS, Menkai's docs, training-bots 10.1:
  refuted by a patrol that takes the 2 s retry after a walk that reached its point); a behaviour's utility as the product of
  its considerations' value over scale, their curves not applied, and its condition list all holding (HYPOTHESIS,
  training-bots 10.2); the hint point config var (ai.config.hint_entity) answering the hint point's entity, whose place the
  move reads (HYPOTHESIS: its evaluator was not read); the controller's pawn and the pawn's health (the patrol's n7 runs its
  behaviour while it is above 0) given by the match. The controller also runs its definition's own graphs, the definition
  being the one each bot body names in m_defaultController (0x0400000000001404 on the bodies 0x1403, 0x143E, 0x146E and
  0x14ED: the idle 0xBC1 and 0xC10; `match.brainGraphs`). The PvP bot scalars (STUGameValue_PvPBotScalars
  0x0F48000000000004: easy 0.25, medium 0.5, hard 1, named by the hero stat Health 0x0F48000000000001, m_pvpValue 150) are read
  as the client's GetGameValue reads them (`graph.Store.GameValue`): 37.5 / 75 / 150 at
  Normal / Hard / Expert or Legendary for an entity whose controller is an AI's playing a hero with m_isPlaytestReady, else 150.
  Open: no authored STUConfigVarGameValue names that record (the one instance names 0x0F4800000000015D), and the server's
  graph data holds no hero record (STUHero), so the gate's m_isPlaytestReady reads false until the decoder keeps hero records
  (`stu/graphmap`, not this change). The
  history keeper STUStatescriptStateHistoryBuilder (the rewinder's trail) is a request that holds its handle in m_out_Handle from its begin and
  after its end (`nodes.historyKeeper`, after LeSqueed's vm-casc-parser commits 40475da8 and 27999f25). A walk's leg is asked of the way search when the walk
  first begins it, so a patrol's first round goes straight (pushed off the walls) and the later rounds take the ways.
- A push on a training bot flies it with a mover of its body (`match/botknock.go`, after LeSqueed's vm-casc-parser commit
  c6a7e5c6): the bot's body is a hero body with a player body's mover record, so the push goes through the receiver a
  player's body takes it by (mover.KnockFrom: the knockback scale of its statescript's mods 0x1A, the ground deceleration's
  mod for mover.knockback_time) and the map's floor and walls hold it; the bot's own walk is held while it flies. The
  hand-over back to the walk, on the ground under bots.rest_speed past the cut friction, is the server's (FITTED: in the client
  a bot's body is one mover throughout; task: walk the bots with a mover of their body, keys from the AI's move). The flight
  meets no other body (no obstacles), and an Attach that lets a bot go leaves it to walk on from there, not to fall
  (HYPOTHESIS, refuted by a recording of a bot an Attach let go of in the air).
- A player's move meets a training bot where the player's client posed it for that command (`match/bots_seen.go`, CODE: the
  rewind scope's time, the command's frame less its view delay, and the movement ring's sample of the
  records sent to that client, 64 kept, blended unless across a break), where it met the bot where the server had it at its
  tick. Not checked on this line against a session: vm-casc-parser's S65 replay put the ball within 0.50 cm of the client's.
- A training bot whose last hurt came from another bot says no hurt line (0608, 0609, 191D), by the server's rule, not
  the voice graph's: its hit entry asks for them whenever the hit's identifiers lack 0262. A training bot shows no plate
  (its name and bar) without PlateForced: the server holds it up always for a bot on a player's team, and for an enemy
  while a player's eyes are within the nameplates' range of it with nothing between (1 m more once it stands, so that it
  does not flicker, INFERRED), or for their health bar's timeout from a player's hit: DATA, 054:004
  (STUGenericSettings_Nameplates) m_nameplateRange 15 m and m_healthTimeout 5 s; that the server's hold follows them is
  INFERRED (the client's plate pass reads them by a path the index does not see); who held it up in the live game is not
  read. A bot's name is its body's 29, told after its
  create (the bodies' definitions carry no 29 at their create).
- A training bot's death is kept out of the kill feed: its 0BE2 starts with #27AB = 1 (the switch other bot bodies,
  0x16BE and 0x171C, set in their records), which 0C18 takes before it posts the line. The range's bots belong in the
  feed, but the line draws their side (name and portrait) blank: the feed (0DEA) takes them from the entity that
  controls the body (STUConfigVarGetPrimaryPossessorEntity, through component 44), and in a run a controller possessing a bot's body (its 44,
  with the bot's hero in 75) changed nothing. Why, and why the plate over the bot shows its name and the line does
  not, is not found.
- A player who kills a training bot or a player is told "Eliminated" (0093.025: the kill sound, and the graphs that act on an
  elimination) with the victim, the attacker, the blow's tags, the final blow and the critical, the credit (0x6B) for a bot's
  death alone, and every other player the death credits is told it with the final blow false, no critical, 0x3D the tags of
  its own last hit on the victim and 0x355 empty (DATA 0x0043 n5: 0x3D -> #510, 0x355 -> #7287; INFERRED: the last hit's
  tags, not every hit's) (after
  LeSqueed's vm-casc-parser commit c6a7e5c6 `combat/events.go`; CODE that the listeners branch on the final blow's false side,
  0x1C7 n131 -> n150, 0x0EEA and 0x0EF0 n16 -> n20; HYPOTHESIS that a player's kill of a player is told as a bot's, refuted by a
  retail kill of a player with no kill sound). The other entries it starts
  on a bot kill are not checked against the live game either: Genji's kill line (01DB n27), D.Va's mech effect
  the beam kills of Moira (0F76) and Echo (1FBD), and 01CA's search around the victim a second after a final
  blow. 0x355 carries the blow's tags (INFERRED the same as 0x3D's). 0x356 is true on the final blow of a solo kill (nobody else
  with credit or an assist) and false otherwise: INFERRED from its only reader, Reaper's Waste Not, Want Not count (0x19 n82 ->
  #7286, n79), refuted by a retail Eliminated with 0x356 true on a kill with an assist. Not sent: 0x142, 0xC9 and 0x45, which
  other entries read; the credit (0x6B) is INFERRED; the attacker is always the player's body, a pet's kill included.
- A walking training bot takes a way over the map's walkable voxels (`nav.Grid.Path`, after LeSqueed's vm-casc-parser commit
  67a72b2d, which took the place of the grid search on the map's collision, `bots.FindPath`): an A* search over the eight
  level neighbours by the client's floor walk's step rule, off corners, the found voxels pulled straight where the
  floor walk stays walkable. A step's cost is the client's path search's (PC build / / /,
  console; `nav/cost.go`): 4 (1 - v) plus the constraints' costs (the Distance Constraint's midpoint length d, CODE), 2 and a random term for transition types 2 and 3, d + 16 from a node inside a volume, f = g + 1.1 h at the step's
  middle, an open node replaced when f is not lower. INFERRED (the classes behind the virtual calls are not read): v (1, or 0
  within the stand radius of the walkable set's edge), the goal's heuristic (the straight distance to the goal), the transition
  types (gap 2, jump 3), the volumes (the boxes of shut doors and cuts, which replace the 1 m freed round a start), that the
  walk's search holds the Distance Constraint, and the random source (a generator seeded by the search's ends). The voxels as
  candidates and the 400,000 voxels of PathLimit stay the server's (HYPOTHESIS, refuted by a retail training bot that walks a
  way this search does not find). A leg with no way (no walkable voxel at an end, or no navigation loaded) goes straight,
  pushed off the walls each step.
- A training bot's changed values go to the clients that have it the tick they change (its hit reaction's strength is
  on for a tenth of a second); another body's values-only changes go at most every eighth tick (LazyTicks), so a value
  on for less than that on a hero's body may not reach the other clients.
- A training bot's shot that strikes a body names it in its end on the watching clients (the flight state's list
  +176), which play their hit by it, and counts its impact (+88): a listed body alone gets only the hit effect, and the
  impact (the contact set's sound for the struck material) plays from the count, as the client's own hit on a body plays
  both. A player's own projectile names none, so a client watching another player's shot strike a body does not play
  that hit.

## gap-comms

The communication wheel, the voice lines, the sprays and the emotes are tested offline only; no run of the game has
shown them (P9). Open:
- 27500's is sent as 0. Another implementation sends the speaker's controller there, a third 0; the client's
  handler only queues the field, so it is not checkable here.
- A worn voice line goes as 27500, once, when the wheel's graph counts the press, as the reference lobby server sends it; another
  implementation sends none and saw the callouts' pulser path play it on both clients in a live session (SAID), so the
  two may sound twice: only a run can show it.
- An empty ring slot reads as null. Another implementation answers the hero's default emote and the logo spray there;
  the client's evaluators were not read.
- The hero pick line: one implementation says stimulus 0x2B 8 ticks after a spawn or a switch, its own notes 0x08 after
  30 ticks, and no graph names 0x2B; it is not sent here.
- Ultimate Status with a full ultimate: the graphs here say stimulus 0x2E7 (0x686 n18, criterion 0x106D), another
  implementation 0x575 (criterion 0x1C2E, which only 0x5AD n24 names); neither is shown against the client.
- The voice draw judges a line's team, map and subject-hero criteria and a statescript identifier that a state of the
  speaker's graphs holds (the held criterion STUStatescriptStateCriteria, `nodes/criteria.go`: 30 nodes, the bodies' 0x202F, the mech
  form's 0x191E, the team body scripts' 0x2841 to 0x2844; HYPOTHESIS that the voice engine reads them, refuted by a retail
  line drawn while no state holds its identifier), held for the bodies and the bots, not for the map objects or made
  entities that hold one (0x0E61). It takes a statescript identifier whose
  m_notActive is set as holding, held or not, as a stimulus's own criteria take it, without its weight (with it, two flagged lines of a
  stimulus kept the best rank between them and its plain lines were never drawn again): of the 2,794 on the lines, none
  names the line's own stimulus, so none is what an ask for it is raised by. 778 of the 4,568 lines with criteria of their own rest on
  what the server cannot judge (an identifier without the flag that nothing holds, another criterion with it, any other
  kind) and are never drawn. Whether the client refuses a flagged line in a context that raises its identifier is not read.
- The entity filters (`STUConfigVarGetEntityPassesFilter`), the team evaluator (`STUConfigVarGetTeam`) and a message entry's `m_filter` are one reading
  of the client's filter test (which the evaluator and the delivery both ask),
  `driver.FilterTest`: the masks from the filter words, then the condition (parameter 8 the candidate), then the tag lists.
  It settles a relation only between teams 0 to 3 or for the entity itself: the free-for-all team, an entity with no team
  and the spectator bit are left unsettled, as are a field the server does not read, a word or tags the world does not
  know and a tag list that is not tags. Unsettled, the filter evaluator answers false (the body's world) or null (a made
  entity's, the mode's), and a message entry fires. The client's rules check after the tags is not read and is taken to
  pass. A body's world knows the words and tags of the players' bodies and entities and the training bots; a made entity's
  knows the words of the made entities that have a pet component (their master's team bit alone) and no tags; the mode's
  none. The team evaluator answers -1 for no entity in every world, and the team of the entity whose word is known; the
  words of a made entity's master's body and of the other players are not given to its world. The target search tests a
  filter with the same test when both entities have a word (a body's and a training bot's, `query.Facts.Word`), gives
  it no tags (a tag list takes everyone) and reads the kinds and relation fields otherwise (kinds 1 for heroes only,
  `query.legacy`, which the client does not do) for any other entity. The 332 keys judge neither the other entities'
  filters nor the wheel's evaluators (the key runner wires only the hero's own word).
- The announcer. The mode's announcer script 0x3F2 runs on the mode entity (0xCBB n70 launches it) and has 42 VoiceLine
  states. 31 are the client's own: 8 of them behind an entry of the server's that leads through a state the server synchronizes
  (the setup's 30 s at 0xCC, its end at 0xD3, the match's start at 0x120: n67, n77, n61 and n63, which the server enters and the
  client's copy follows), the others behind entries the client's own graphs reach (the round's and the match's end, Play of the
  Game, "select your hero" at 0x918) or 0x917, which no attack mode sends. 11 are the server's to say by 27500 (the setup's last five seconds, 60, 30 and 10 s left, overtime, Play of the Game and 0x811). Their entries hear
  the mode graph's broadcasts (0xF4A n102..n106, n220..n224, n228, n229), so a broadcast reaches its sender's own component
  (`modescript.World.Broadcast`); before, none fired and no announcer line was said (live 2026-10-16, King's Row Hybrid). The 11
  lines go as 27500 naming the mode entity, drawn from its definition 0x16B2's set 0x07A000000000001D (read from the install,
  graph data "comms": `graphmap.Mapper.Comms`, `comms.Parse`), to every client that acknowledged the mode entity's create
  (`match.modeSpeak`); offline, the session's replay and the end-to-end King's Row run say the countdown's five lines at the
  setup's end and, in the replay, the 30 and 10 s lines (the 60 s one is skipped there: the session's test command set the time
  to 30 s). Written, not checked live. Open: Play of the Game's 0x122 is sent by 0x282 n22 (`STUStatescriptActionSendClientAutomationGameMessage`, a broadcast when its
  condition holds: `nodes/actions.go`), so that line can be said, not checked by a run; overtime's 0x3D goes to the players' bodies (0xF4A n405,
  `STUConfigVarGameParticipantsBodyList`) and reaches the announcer only if a body graph relays it to the mode entity, which no offline run reached; a
  VoiceLine state ends after its delay and wait, not after its line, so a chain of lines goes on before the client's line
  is over (gap-voice-length); and the lines of a map object that speaks
  (13 graphs with VoiceLine states the server runs, on 135 placed objects of 26 maps whose definition names a voice set) reach the
  match (`objectHost.Speak`) and are sent when the speaker is a player's body, a training bot, the mode entity (the payload's
  checkpoint line is the cart's Criteria, said by the players' bodies; written, not checked live) or the object itself, from its
  definition's voice set (`Match.entitySpeak`; written, not checked live).
- A voice line's wait per team is kept per team number, five of them, as the client's voice history keeps it
  (the team from the speaker's filter bits 23 to 27), so in a free-for-all, where
  every player is team 4, one player's wait holds for all, here as in that code. What retail's server kept is not
  seen.

## gap-projectile-confirmation

The server confirms a predicted projectile (a create of its definition under the client's lease id) only for a volley
that predicts locally (`m_localPrediction`), whose sync resolves to 1 and whose definition is among the first eight its body
leases (`projectiles.Classify`, `Grants`, after LeSqueed's vm-casc-parser commit c6a7e5c6). The counts below are from before
the lease took the class default, the eight definitions and the per-frame ids. Counted from the data by a reading of the resolver and the lease outside the tree, over the 86 volleys of the 32
heroes' graphs (8 rechecked by hand; no test re-derives the counts): 26 projectile volleys are confirmed in full,
Hanzo's Storm Arrow in part and Zenyatta's charged orbs only for a one-orb release; 19 heroes confirm at least one
projectile and 13 none (Reaper, Reinhardt, Winston, Widowmaker, Symmetra, Genji, Lucio, D.Va, Sombra, Doomfist,
Brigitte, Moira, Wrecking Ball). Shown by runs: Cassidy's Flashbang and Soldier: 76's Biotic Field. Not confirmed:
- A volley whose literal stores no definition (`m_entityDef` null: 0x0023 n8 and 0x0DA4 n41 of the d31 cache) names the
  class default 0x0400000000000033 (ids `projectile.default_definition`): the client's constructor stores it in the
  literal (CODE), as menkai read it; it is leased and confirmed like a named one. Gibraltar's tool read it as no entity.
- Predicted hitscan (sync forced to 1 and no speed: Cassidy's Peacekeeper and Fan the Hammer, Widowmaker's scoped shot,
  Ashe's Viper) is confirmed as a projectile is, under the client's leased id, and the entity is deleted 1 s after its
  create (gap-projectile-flight, H6); before, it was leased and never confirmed, which menkai did in its hitscan path.
- A body leases eight definitions (Gamayun's code leases eight; the four before were the server's id layout, kept for the
  first four: `WindowsFirst`). A shot of several projectiles is given that many ids a frame: the lease block's per-frame count
  (component 90's u8) is the power of two at or above the volley's `m_numProjectilesPerShot` (seven when a variable decides it),
  and projectile k of frame f takes the block's first id + f * count + k. HYPOTHESIS for the order: the allocator's walk of the
  blocks unverified (past) and was not read; refuted by a fan whose second projectile the client destroys
  unconfirmed.
- 24 volleys predict nothing (`m_localPrediction` 0). The owner's client never runs such a sync 1 volley: its volley update
  runs a volley only for sync 3 or with the prediction byte set on its own state (CODE). So the server's entity and shot record
  are all that is drawn, and they go to the owner like another client (`FormServer`, a Local shot with no lease and no
  confirmation), as they do for a predicted volley whose definition has no lease block.
  Ashe's Viper) is leased and never confirmed; menkai confirms it in its hitscan path.
- A body leases four definitions (Gamayun's code leases eight): Hanzo's 020D is his fifth and never confirmed.
- 24 volleys predict nothing (`m_localPrediction` 0). Those whose sync resolves to 1 and that keep no entity in a variable
  (Symmetra's charged orb 0x157C pos85, Reinhardt's Fire Strike 0x022A, and 0x00E2, 0x0101, 0x0139, 0x0B97, 0x0B9E,
  0x1517, 0x16DA) now reach every client as the server's copy, the owner's too, through the shot record that names
  it (`projectiles.FiredVolley`, Local), as the others' clients get a predicted one: before, no client got anything and
  the orb hurt unseen (a live run). INFERRED: that the owner's client spawns nothing of its own for them is read from
  the flag alone. One kept in a variable is a thrown entity's (Thrown); the rest still make no entity for any client.
- Ana's Sleep Dart has lifetime 0, so its sync resolves to 2 (shots only), as the client's resolver reads it: its client
  flies its own dart and expects no confirmation. The server flies its damage, and its aura now reaches a training bot
  it hits (gap-statuses).
- 4 projectile volleys resolve to shots only and 9 to none, by design; 20 volleys are hitscan.
A volley that lands as an entity other than the Biotic Field (10 of the install's 11 landing specs: 03E2, 174E, 28B7 among
them) flies and ends as a rocket, and where its first projectile ends the server makes the spec's entity as a made entity
facing the way it flew, which runs the graph the spec names (`m_playScriptOnSpawnedEntity`, 8 of the 10) as a launch whose sender is the
shooter's body (`projectiles.LandingOf`, `combat.Config.Landing`, `match/landing.go`; after LeSqueed's vm-casc-parser commit
c6a7e5c6). HYPOTHESIS for the place, the facing and the launch (the client's spawn record is not decoded; the builder vm
cites, absolute, is of client reference, a record builder of the explosion block's fields, and
falls inside the three-line: the landing record's builder is not found), refuted by a live mine or turret standing
elsewhere than its projectile ended or running its graph without its sender. On a wall it stands on the wall: the rocket
keeps the normal of the wall it hit or stuck to (`Rocket.Normal`), and the made entity's up axis is that normal, its forward
the flight's way flattened onto it (`entities.Entity.Rotation`, `Making.Up`; HYPOTHESIS, as a mine thrown onto a wall is seen
standing out from it in the game; refuted by a recorded landed entity whose create's angles differ). A projectile that ends
on a body leaves an upright entity. Every made entity's create carries its place and angles in a movement block besides the
transform (MEASURED by vm, the 2026-10-13 20:29 session: an entity with a movement component, component 28, is left at the
map's origin by a transform-only create). Whether the owner's client also makes its own entity of a predicted landing, which the
server's made entity would then double, is not read. Before, the server made none; earlier still it opened a Biotic Field
and healed in their place. A projectile ends with no hit once its shooter has another body (a hero or skin change)
or leaves, the drawn shot and the server's rocket together, so the new body is told
of no hit of the old one's; a shot turned back ends so when its deflector or its first shooter, whose drawn shot it
still is, does, and a Biotic Field's canister leaves its field to open all the same. Whether the live game's flew on
is not read.

## gap-projectile-flight

- A player's shot whose volley names no origin of its own and no gun lines it leaves from the eye on the body's axis where
  the body stood at the click (`combat.shotEye`, after LeSqueed's vm-casc-parser commit d26c181e: CODE, the aim record's
  local origin (0, eye, 0) and its lead round((1 - sub-frame/255) * quantum ms) from the setter, sampled from the
  movement state ring. The ring is the client's own of its predicted steps, whose times round to a
  float32 (`commands.KeptTime`) while the click's time is a double: the longer the server has run, the older the states the click
  falls between (by calculation 1 ms at 8 hours, 4 ms at 24 and 11 ms at 66, on average). MEASURED on a clip of
  2026-12-26 and the recording of its match: two of
  four shots a moving Cassidy's client drew on a standing head missed here by 8 and 11 mm with the states before and after the
  command's own step, and all four agree with these (`TestAClickFindsTheStepsAsItsClientKeptThem`). The eye's height
  is the one of the state at the click too. Not ported: in the
  step of a take-off the client keeps the older state's height, where this
  blends it; the jump's velocity is set after that step's move, so its height hardly changes. A landing blends as any other step.

The server's own projectile (`combat.Rocket`) flies as the client's does, from the fields of its volley, which
`combat.ReadFlight` reads once when the volley fires, as the client's `Volley_context_fill` does: so a
graph variable (a speed or a gravity that a SetVar node gives before the throw) is read as it was set, by the VM, and
nothing is named by graph or hero. A null field takes the client's default (the stick block's maximum of 1 stick, its
longest stay of 1 s, its fuse of -1 for none, its pause of the lifetime while stuck set: `Stick.Pause`, CODE and
after LeSqueed's vm-casc-parser commit c6a7e5c6). The stick block's plain int `m_stickToBreakables` (the record's)
decides only an entity with the breakable component 0x39: there 2 sticks and any other non-zero int does not; any other entity,
and an int of 0, sticks by the entity flag `m_stickToTarget` (CODE, the entity hit at;
`Stick.entitySticks`). A body has no 0x39 (MEASURED, the sampler's component lists: a training bot's carry none, a breakable
prop's do), so a body sticks by the flag alone: of the four volleys with an int, 0x157E n30 (2, flag 1) and 0x1517 n8, n20, n33
(1, flag 1) stick to bodies, 0x096A n13 (2, flag 0) and 0x0C19 n7 (1, flag 0) do not (d31 graph cache). Both earlier readings
were wrong for bodies (menkai's: 2 always, 1 never; LeSqueed's: 1 and 2 never). No projectile of this server meets a breakable
prop as an entity, so the int's branch is not reached here. HYPOTHESIS: bit 2 of the hit's flags (the sweep's) is set
for every body hit; refuted by a stick volley that passes a body in a run.

When: a connected player's projectiles fly in that player's command frames (`combat.StepShots` right after each command's
mover step, up to the command's frame: a batch of commands in one tick is several steps, a repeated frame none; a tick
that ran none of the shooter's commands flies one in the tick's update), and a projectile holds still for the tick or the
command it was made in, its lifetime running (`Rocket.idle`, `framed`), after LeSqueed's vm-casc-parser commits 8c1ca779,
cc46c751, 8d080080 and 7d5cbda5. MEASURED there: four rockets and blasts at the shooter's feet exploded a tick later on the
client than a projectile that moved in its first tick, and a blast landing in 13346 of the datagram 13346..13347 pushed the
client at 13347 (the session of 2026-10-18). A hero bot's and a departed player's fly by ticks. HYPOTHESIS: a frame's
component update runs before the statescript that makes the projectile (the client's system order is not read); refuted
by a recorded projectile of a player's that moves in the frame of its shot. Not checked live on this branch.
Where: each projectile leaves along its aim turned into the client's 16-bit yaw and pitch and back (`combat.SpawnAim`, CODE
in vm's reading: an aim steeper than 88.993 degrees leaves straight up or down), keeps its place
in float32 (`place32`) and rests 5 mm short of its contact along its flight (`restAlong`, CODE..), after
LeSqueed's vm-casc-parser commit b8be366c (MEASURED there: rockets fired at pitch 89.000 flew straight down and rested at
2.004999 on a floor at 2.0). That commit's knock rule is not part of this port (group 3's knock item).

Flight: a tick is 0.016 s; gravity (the sum of the volley's gravity motions) is taken off the vertical velocity first and
the move is by the new velocity (`Projectile_ApplyMotion`, `Projectile_FlightStep`); the step in which
the lifetime ends, or the path flown reaches the volley's range, is cut where it ends (`Projectile_ClampLifetimeRange`), so a range is the metres along the path, not speed times lifetime. A hit takes the velocity interpolated to its
fraction of the step. Each step is swept as a straight segment from the old position to the new one, against the bodies'
hit volumes grown by the projectile's radius and the map's triangles, as a ray (the client sweeps a shape of the volley's
radius against the map, so a projectile can graze a corner here that it would hit there, and the reverse). A wall hit
carries the triangle's normal on the projectile's side and the category the volley's thresholds give its y
(`Flight.Category`: at most the lower threshold 0, at least the upper 2, else 1; both thresholds are 0 when null, all but
one volley). HYPOTHESIS H3: which category is floor, wall or ceiling is not read; refuted by a volley with one stick or
explosion flag at 0 that does it on that surface in a run. The client's flag word of the sweep (bit 2 lets a projectile
stick to a world hit) is not read. HYPOTHESIS H1: the launch velocity is the
aim times the speed, in m/s; refuted by a recorded sequence of a projectile's positions whose first step is not speed times
0.016 (the 66 recordings hold none: every projectile line has no positions). HYPOTHESIS H2: gravity acts on y in this
order; refuted by a recorded path whose y does not follow `-g * dt^2 * n(n+1)/2`.

A projectile explodes on a hit only where the volley's explosion block says (its flag for the wall's category, or for an
entity), and where its lifetime or range ends when the expiry flag is set, at the cut step's end; a volley with no
explosion block never explodes by itself, and a hit that does not explode ends the projectile. The copy of the shot that
the shooter's client draws is told as before: it is destroyed with a release when the server's projectile ends
by expiry, whatever the expiry flag says (what a release does to a copy that holds no explosion is not read).

Sticking (`combat.stick`, the client's `Projectile_AttachAtHit`): a hit sticks by the stick block, a wall by
its category's flag and an entity by the block's plain int (2 always, 1 never, else the entity flag), not past the block's
maximum of sticks, and not where the hit explodes. The projectile lies off the surface along the normal by the block's
offset, goes with the body it stuck to (by the offset it had, the body's turn not followed; a body's normal is taken from
its capsule, not its hit volumes) and lets go when the longest stay (`m_stickDuration`, 1 s when null) is over or the body is
gone: velocity zero, an explosion if the detach flag is set, finished once its sticks exceed the block's limit, else it
flies on from rest. The fuse (`m_maxLifetimeOnceStuck`) is a clamp of the lifetime left, to the tick, not a timer: the projectile
expires that long after the stick, which for 1 s is 62 or 63 ticks (HYPOTHESIS H8, refuted by a recorded bomb whose
stick-to-explosion time is outside that); a fuse of 0 finishes the projectile where it stuck with no explosion and the
drawn shot is left to its own bound, because the graph, not the projectile, decides what happens to such a projectile
(which the server does not do: no graph detonates it here); none (null) leaves the lifetime. HYPOTHESES: every body shot at
has the hit-volume component the stick rule is about, and the sweep's flag word lets a world hit stick; either is refuted by
a stick volley that does not stick to a body or a wall in a run. `m_pauseLifetimeWhileStuck` (H5: it stops the lifetime clock while stuck)
and `m_treatSlipperyFloorsAsWalls` and the other flags of the block (H4) are not read.

The stuck state the clients are sent carries the server's stick count (`projectiles.Stuck.Sticks`, the tail's). CODE,
read with static analysis: the state apply marks the copy for its stick handler (run by the update as)
only for a stuck state whose count is above the copy's own; the handler sets when the visual's
`m_stickingKillsEffectComponent` is on, and then turns the copy's flight effect off.
Sent at the baseline's 0, a copy that had not stuck by itself was held stuck with its flight effect on: Hanzo's arrow (0x020B,
launch effect 0x24D, a 5 s stick on bodies and barriers) went on whistling where it hit (user report, 2026-11-22). Not checked
in game yet. Check in game: shoot a player and a barrier with Hanzo; on the victim's and a third client the arrow goes quiet
where it sticks.

A predicted hitscan volley (sync 1 and no speed) is handled by the shot, not by a projectile: the client makes an entity of
the volley's definition under a leased id for each shot and keeps it only if the server creates the same id, and its own
flight is one sweep of the range. The shot is confirmed like a projectile's (from the owner's frames, else 32 ticks
after), the other clients get the server entity and shot record of a projectile's shot (unverified for a hitscan), and the
entity is deleted with a plain destroy `projectiles.HitscanSeconds` after the create. HYPOTHESIS H6: 1 s, the life of the
client's own presentation entity for such a volley; refuted by a live comparison of 0.1, 1 and 5 s in which the shot
sounds, hit sounds and tracers of 1 s are not the best of the three (0.1 s and 5 s were tried with the earlier server and
neither settled it). No projectile flies for it and its damage is the hitscan's: dealt once.

Not yet: there is no bounce. A projectile that would bounce (the volley's bounce block has the flag for the hit) and does
not explode on it stops where it hit and waits for its lifetime, to explode there if the volley says so; the client reflects
its velocity and flies on. The hit does the direct damage once either way. The impact block's int `m_numImpactsWithoutDestroyingSelf` is not
a pierce count: a hitscan ray and a projectile end on the first body they meet, as LeSqueed's vm-casc-parser commit 7590d7a9
reads the client (it took back 7725da36's pierce): Projectile_OnEntityHit ends a projectile at its first body unless
the sweep's hit flag 2 or the sub-record's byte is set, and the one hitscan volley that names 999 (1513 n41) is a
shotgun whose pellets stop on the first body. What sets that flag or byte is not read (the sweep unverified).

A shot of several projectiles, or a hitscan shot of several rays, is laid by its muzzle's spread model (`combat/spread.go`,
after LeSqueed's vm-casc-parser commit c6a7e5c6 `combat/spread.go` and `sfmt.go`): the ring model (`spread_rings`, 19 muzzles,
CODE) puts projectile k on its ring at its share of the spread less the jitter, evenly about the aim; the random model
(`spread_random`, 85 muzzles, CODE) turns each a draw of the client's random table (SFMT-19937
seeded with 1, read back from the dump word for word) within a cone that grows from the muzzle's minimum to its maximum over its
shots; a fan (`STUStatescriptWeaponVolleyLaunchUniformSpread`, CODE) turns projectile k of n by (2k/(n-1) - 1) times
half the spread of the context (+0x20), about an axis turned by `m_angleToRotateInDegrees`; a fan that writes no spread has 15
degrees and one that writes no turn has 90. Its shot records carry the spread too.
Before, every hitscan shot of several pellets took a cone of the server's own (3
degrees, a Mersenne twister seeded by the frame) and every projectile shot a fan. The random model is now the client's to the
bit as the emulator runs it: the seed's four words (the fourth, MWeaponComponentData.m_fixedRNGIndex, is
0 from the component's constructor and changed only by its mirror, which this server does not send: `volleySeed`), the
index (five emulator vectors), the spawn context (the aim quantized to 16-bit yaw and pitch, the
vertical offset, the normalization) and the sampler in float32 (`randomSpread.sample`: seven emulator runs of the
sampler and six of the whole context), its m_spreadProgressOverride (graph 0x254 n25, evaluated with the progress as
parameter 0x33F), and the shot records carry the cone (`ShotRecord.Cone`, reader), so the other
clients spread a random volley's copy as the shooter's client does. What stays: the client's roots start from rsqrtps and
rsqrtss, which the emulator computes exactly (1 over the rounded root) and a processor approximates to 12 bits, so after the
Newton step a lane can differ in its last bit on a player's processor (`rsqrt`); the client's sinf and cosf take an FMA path
on a processor with FMA (the CRT switch), which the emulator cannot run and which can differ in the last place;
the spawner's step of 2 for a remote volley of more than 10 projectiles (its byte not read)
is not modelled, which changes which pellets another client shows, not the server's hits. The float table is
read by the sampler only when the context's byte is set, and every caller writes 0 (which
returns 0, at and; literal 0 at and), so it changes no direction and the server does
not read it. The ring model's own draw within the jitter is left out (HYPOTHESIS). A volley's own direction and origin (`m_overrideAimDir`, `m_overrideLaunchPosOffset` of its
launch object: 17 and 2 of the install's 106 volleys; CODE) replace the aim and the eye (`combat/volleyaim.go`);
the origin's frame (the body turned by the view's yaw at its feet, not read unverified) is HYPOTHESIS.

## gap-test-switches

The switches and the test commands are tested offline only; no run of the game has shown them (P9). Known limits:
a hero bot stands idle and never fires, and a D.Va bot's mech stands beside her pilot, undriven (a bot has no
controller). Not shown by a run: the bot's card fields (taken from its owner's), its slots from 100 in the team list, a
seventh team-list entry when a team is full, and the rule the bots' slots wait for (the client ignores a destroyed
entity's id for 30 seconds), which is said in the sources' comments, not measured.

## gap-account-names

Closed. `account.set` (`new=1`) and `account.create` both check `passwords.Spellings(name)` and refuse creating a second
password record for an existing account under a different letter-case or whitespace spelling, and `ChatCommands` checks
`Admin` across all spellings of the account for any pre-existing multi-spelling stores. A ban on any spelling refuses
every spelling, and a kick ends the account's play under every spelling.

A password sign-in that begins in the same clock tick as a kick or a ban of its account (about half a millisecond
here) is refused, as one begun before the act would be; it fails safe.

## gap-account-live

The admin acts that change an account's profile (`account.give`, `account.take`, `account.balance`, and the event and
challenge acts before them) push the change to a connected client by sending it the live part of its login again
(`content.LiveMessages`) and, for an item given, a 24901 or 24301. Written, not checked live. What is known of how the
client takes it, and what is not:

- The client takes each balance from its own message (24307, 24308, 24309, level 24313) and merges boxes, and
  counts an item as new only when it arrives as a 24901: squeeeezy's measure in his `wip` (7723bb4; the C++ server's
  `docs/platform/LOBBY.md`, "Live updates"). The balance and level fields are signed 32-bit integers, which is where
  the limit of 2147483647 comes from. How the client merges or replaces its full item lists mid-session remains
  unverified live.
- HYPOTHESIS: a client does not drop an item from a list it holds when the list is sent again, so `account.take` shows at
  the client's next sign-in. Refuted by a live session in which an item taken from a connected client is gone from the
  collection at once. The same for boxes taken out (24302 only adds).
- HYPOTHESIS: the menu draws a level up to 9999 and a login with a thousand boxes at once is read; the limits of
  `account.balance` for the level and for the boxes of one act are ours, not the client's. Refuted by a level
  above 9999 drawn right, or a client that fails to log in with a few thousand boxes.
- A grant of more than 400 items is not announced one by one (the outbox holds 4096 frames); the lists carry them.
  Whether the collection shows the items that were not announced before the next sign-in is not known.

## gap-second-game-run

Two games at once have run only with a temporary server change that seats the second account in the first's map match, since `openwatch admin start` seats one (P8, D41). Run 2026-11-07, two clients of one PC at 80 ms, Workshop Expanse, Soldier: 76 and Sombra, each aimed at the other: shots hit, a kill ended a round and the next began, no crash, and each client's movement records against an earlier one read the same as the server sent (5830 and 5908, 0 differences). Not shown by that run: two players' PCs, a match seated by the matchmaker. The same records were compared for a moving cart (Gibraltar Escort, 5895) and a turret and a tire, 0 differences; the tire's movement was seen on screen. Other clients' cooldowns and clips told once were not compared in the client: nothing read `#61` through the variable read the probe hooks, and the clips were not watched. What is tested offline: `openwatch play` registers its game with the
server, by its process, before the game runs (D40), and the server signs in each registered game as its own account.
In a test, two processes of one executable, one registered in the server's process and one through the admin surface,
sign in through the server's login service RPC as their two accounts, while a third that no launcher registered is refused.
Other tests: a game that joins with a password from this PC reaches the lobby beside a registered game, and after
that game ended with its registration left; a registered game logs in to the lobby with a sign-in of its own account
and with none of another's; a registration whose game has ended is dropped, is not listed, and is still found by its
launcher's removal; a registration the server refuses makes no profile. Two players' games in one King's Row match, through
the game server on loopback (`match/twoplayers_test.go`, fake games that acknowledge every datagram and read every frame
whole): each game is told the other's entity, card and body with the other's team word, gets a record of the other's body
in every frame, and both are told the hits, the health, the death's notices, the kill feed's pulser, the respawn and a hero
switch; teammates' shots hurt nobody; a player who leaves goes from the other's game with a "left the game" line, and one
who joins the running match is told of the others and they of him; on the simulated clock with the mode script and its
frames sent, both read the mode's stage and clock alike and each door open after the setup. Open between players: the server stops a body at a teammate's as at an enemy's, where the client may let teammates only
push each other (not read); a pet's hit is told as from its owner's eyes.

## gap-ana-dart

The live finding of 2026-10-14 (no recording): "Ana does too much damage on primary fire". One unscoped Biotic Rifle dart
(0B94 n7) took 152.7 from an enemy player where the graph data gives 70. Two readings added up, both in the damage path:
- The impact's package (m_modifyHealth, amount 70, aura 0x266) was dealt, and its aura was put as well: 0x266's graph 0B96
  plays 0B95, whose ModifyHealth n9 (v476 = 70 for a player's Ana, n21) deals the enemy 70 again (n0 heals an ally 70). A
  package whose aura's graphs hold a ModifyHealth now hands its change to the aura and deals none of its own amount
  (nodes.AuraChangesHealth, combat auraChanges). Over the install's 17 packages with an aura that is the rifle's two
  (0B94 n7, n78), the Biotic Grenade's explosion (0B97 n1, aura 0x267: its package names 50, its enemy script 0C72 deals 60)
  and the Biotic Orb's heal (0F76 n18, aura 0x2C8). HYPOTHESIS (the rule is the server's; no client code deals damage);
  what would show it wrong: a retail dart that takes 140, or a grenade 110. The dart's total of 70 is the game's public value
  at 1.74 (the Biotic Rifle's damage, 70 since the patch of 2017-11-16, dealt over time: the C++ server's
  hero table for 1.74, Ana's Biotic Rifle row, from the game's data and the wiki), so 140 is not expected.
- 0B95's n9 and n0 are one-shots (m_finishStateAfterModification 1, m_loopModification 0) with a period m_overTimeSeconds of 0.5 s inside a Wait of 0.6 s, and
  the state gave its package at every tick it was on (70 at 0.6 / 0.5 = 84). A one-shot with a period now gives its amount
  once over the period (`spreadOnce`); the one-shot field is the node's own, the "once over the period" reading is the
  server's (HYPOTHESIS; wrong if a retail dart takes 84).
- The data says the same for the volleys: an impact or explosion with m_doNotApplyHealthValueChangeToEnemies / ToAllies
  (spawn record impact, explosion) deals none of its amount to the bodies of that
  relation and still puts its aura and push (`HitDef.Unchanged`): the darts' impacts 0B94 rid 7 and 78 and the explosion of
  0B97 rid 1 (both), the Dynamite's impact 14FD rid 16 (enemies). `damagesByItself` (a projectile entity with its own
  ModifyHealth graph and no explosion) is folded into the flags: of the ten projectile volleys whose entity deals its own
  damage, the one whose impact would strike an enemy with an amount is the Dynamite's, which leaves enemies unchanged
  (TestAProjectileThatDealsItsOwnDamageLeavesEnemiesUnchangedOnContact holds the census). `auraChanges` stays: it serves a
  graph's ModifyHealth package (`combat/modify.go`), which carries no such flags; on the volley path the two volleys it
  names (0B94, 0B97) are already unchanged by their flags.
- On a training bot the dart takes 70 too (0B95 n21 gives a bot 70 when the instigator, Ana, is a player; an Ana bot would
  give the bot setting's 30): the bot's own statescript runs the aura and its ModifyHealth reaches combat (wireBotScript
  calls wireDamage, under the statuses switch); with the statuses off the bots no aura is put, so the package keeps its 70.
Open:
- A shot or a projectile meets the bodies its impact's relation bytes reach (`combat/allies.go` `meetable`, after LeSqueed's
  vm-casc-parser commit c6a7e5c6 `combat/allies.go`): the enemies unless `m_modifyHealthEnemies` is 0 (17 of the install's 105 impacts,
  the thrown and placed things, now pass through enemies), and the allies where `m_modifyHealthAllies` is set and the hit has an aura
  (`meetsAlly`), never the shooter; each passes the impact's filter condition (`m_collisionFilter`, 4 of the 106 volleys), evaluated
  by the volley's own statescript with `hit.candidate` the body met and `hit.source` the shooter's body. An ally the dart
  meets takes the package's aura alone, whose graph's friend branch heals (`reachAlly`), so the dart heals a hurt ally and
  passes one at full health. HYPOTHESIS: the meaning of the bytes and that the parameters are the bodies (the client's contact
  / is not read past its component tests); refuted by a retail dart that passes a hurt ally or stops on a full
  one, or a retail Translocator that stops on an enemy. Not checked live.
- Whether the package is spread over the period or given at once is not shown by a run. Check in the game: an enemy's health
  bar after one dart falls by 70 over about half a second.
The storage library and install add-on tool support package construction, application, status and rollback.
The OpenWatch launcher does not invoke the patcher yet, and sign-in does not carry the package digest.
Event selection for one account or all accounts, including the template for future accounts, belongs
to the existing local admin surface. The standalone storage viewer and editor are separate work.

The 2026-10-10 working-tree run shows the Russian Summer Games 2021 badge. Its
"New trophies" view lists skins when event records carry resource GUID
0x0F10000000000178 in, as the operator confirms. Encryption key material
remains absent from 20504. Offline checks are recorded in removed storage-patching notes.

With the regular server's empty key list, the Summer Games 2021 welcome shows its
texts and weekly pictures, and the badge stays after the Collection and after a
match (operator, 2026-10-10, applied build 64cc604378fecbc0b704648bfea55c45). The
patch does not change the main menu graphs. The server records a greeting when it
sends it; this is not proof that the client displays it. Server presets exist only
for 1.74's own celebrations: the added editions (0x200 to 0x216 and 0x300) need
presets that greet before the server can show their welcome. Switching between
events and other catalog entries remain open.

The same test session reports a Practice Range spawn with the camera inside
geometry. An isolated message-alignment comparison is pending; the cause is not
established. Soldier's sprint animation investigation is deferred at the operator's
request.

Weekly challenges are not tied to edition selection. Other editions' trophy lists need
client verification. The catalog records missing screens and scene fallbacks; a missing asset is
not evidence that an edition never had it. Full format coverage requires further storage and client
analysis; graph editing refuses types or fields outside the checked structured-data table.

## gap-guardian-angel-steps

Guardian Angel's MoveTo (0x6E n1) steps in float32 in the client's order (the direction by
rsqrtps and one Newton step). Against the 17 flights of a client recording of 2026-10-17 (frames 2994 to 10309,
fed the client's own place and velocity each step), it gives the client's next velocity to the 1/1024 m/s in all steps
but two outside collisions: frame 5451 (z one float32 ulp past a half step) and 8729 (y about 0.02 of a step, the body
hovering 0.2 m from the target). The hardware's rsqrtss in place of the exact estimate does not change those two. The
flight's snap onto the target and its stuck ending were not reached in that recording: the graph ended every state
first, 0.2 to 1 m out, so those branches are not compared with the client. The first flight of the recording
flew toward another destination than the v431 the recorder read, which is not explained.

## gap-glide-ack-before-apply

Kind: a timing the server cannot see. Session client-game1-20261017-175141 and 20261017-173628: a release of jump in Angelic Descent's glide
(0x71 st1 under the button hold st11) ends the glide's movement mod on the server at the first command whose stamp
(commands.Command.Confirmed, from the acknowledgements of the datagram's last command) reaches the release's frame
(runtime.HeldRelease, match.statescriptMods). Three of the six mid-air releases of client-game1-20261017-173628 agree to the frame; in 4355, 6406
and 6889 the client glides one command longer (5 cm by the end of the fall). The stamp against the client's own CmFD (Y
rows, the command after) is 0 in 1910 commands and +1 in 1961: the client acknowledges a packet it applies only at its next
frame's start about half the time. Task: find what decides it (the client's receive against its frame's apply)
or what the server can measure of it. Session client-game1-20261017-184541: the releases at 3991 and 6372 end the glide on
the server at 3993 and 6374 (the stamps 3991 at 3992 and 6371 at 6372, the client's CmFD 3990 and 6370 there) and on the
client a command later; the uncorrected body stays 4 mm lower and parts by up to 8 cm along the fall until a correction,
and each Guardian Angel pressed meanwhile flies to the destination from the server's place (gap-guardian-angel-destination,
closed).

Session client-game1-20261017-212556 (the owner chunks' send and acknowledgement times and the arrivals of the command datagrams
logged beside the client's Y rows, logs/ack_trace.csv): the client's header carries only the transport acknowledgement (protocol notes
match/ordered-messages.md 1), and the stamp the server gives a command matches the client's CmFD in 47% of commands. The time from
a chunk's send to its acknowledgement splits them: a chunk acknowledged less than about 11 ms after it went out (it arrived late in
the client's frame, after the apply) is applied one frame after the acknowledging one, one acknowledged later in the frame it
arrived (MEASURED: 1 to 9 ms mostly a frame later, 13 ms and over in the same frame). A stamp from that rule matches in 83% of
commands (FITTED, the threshold 11 ms on loopback at about 60 frames a second); the rest is jitter of the client's apply within its
frame that the server cannot see. The rule is not shipped: it is a guess at a network race, which the server's correction of every
body (the final design) absorbs; the trace (OW174_MOVE_TRACE) stays to measure it again.

## gap-flight-ground-contact

Kind: a divergence of the mover. Session client-game1-20261017-173628 flight 4223, frame 4231: from the step after the body meets
the ground in the flight (the mover's flag 0x20000 at 4230) the client's velocity along the ground parts from the
modifier's step by 0.6 mm/s a step, its vertical speed still exact (nodes' TestGuardianAngelFliesEachStepAsTheClientsModifier
stops at the step before). Task: read what the client's flight does to its velocity in ground contact.

## gap-guardian-angel-destination

Closed 2026-10-17: no missing mechanism; the cause is gap-glide-ack-before-apply. Session client-game1-20261017-184541. The
client's second write of 006E #431 and #680 is the server's own destination, which the server's owner frame of the press
carries (#431 outside the sync list by its id, statescript/frames.go writeInstanceVars; #680 in it): it lands in the script
frame whose applier first has a CmFD equal to the press command, in all seven (4057, 4562, 4889, 6076, 6883, 7339,
8486 after the presses 4054, 4559, 4886, 6073, 6880, 7337, 8483), never at the confirmation before it, which a re-run of
the press would follow. The server's movement trace of the session has Mercy 7 mm, 6.5 cm, 8 cm and 1 mm from the client's
body at the presses 4054, 4559, 6880 and 8483, and at the client's place within 0.1 mm at the presses whose
destination the client did not rewrite or rewrote by 1e-6. Replayed with the
live server's own acknowledgement stamps (the trace's confirmed column), the server's body stands where the live server's
did (58.40625, -2, -11.669922 at 4054) and its first write is the client's second to the float: 4054 (60.41584, -1.5,
-6.235919; 9.49369), 4559 (59.441341, -1.5, -5.696835; 14.612341), 4886 (61.479298, -1.5, 0.927834) (MEASURED). So the
client's flight steers to the server's destination from the confirmation on, and the flights' difference in a replay that
puts the server's body at the client's place is that replay's: the live server and its client part only by where the body
stood at the press. A record-and-undo of the statescript runtime (client-prediction.md 3, 4.1) was not built: nothing
measured here needs it. The body parted at a glide's release that ended a command early on the server (3993 and 6374,
gap-glide-ack-before-apply); TestMercysClientHasTheServersGuardianAngelDestination pins that the frame of the press carries
both values.

## gap-free-flight-contacts

Kind: a divergence of the mover's collision. Session client-game1-20261017-175141, Valkyrie (0x10DA st33) with the client's own
modifier ported (freeflight.go): stepped from the client's state each command, 890 of 937 steps give the client's velocity
to 2 mm/s; the other 47 are five runs that each begin with one step 3.7 to 6.4 m/s off where the client meets a surface
and the server's body does not from the same place and velocity, then decay over a few
frames. Task: compare the server's contact solver with the client's at 8772 (y 3.50, the roof the client slides on).

## gap-flight-modifier-order

Kind: a reading not yet checked over every use (local/METHOD.md 4). Session client-game1-20261017-212556, Guardian Angel
in Valkyrie (006E n1 under 10DA st33): the client asks the mover's modifiers for their velocity phase in the list's order
(the insert by: priority within 0.004, then start frame, then id), the free flight's phase
doing nothing after one that took it, the MoveTo's never reading the flag; the server now runs the free
flight's phase first when it comes first (mover.ModOrder, mover.Carry) and the flights 9437 (crouch held) and 9739
(strafing) step to the client's velocity to the float from the client's state (27 and 32 steps; the step after the
recorder's lost line 9752 within 1/1024 m/s), where with the MoveTo alone they parted by 1.5 m/s at the first step.
Both hangs pass the state's m_priority (0 for none) and the frame after the state's begin (the
free flight's, the MoveTo's). Open: the id, which both build from the state and its instance in two layouts
(the MoveTo's with the frame in its low 16 bits); two modifiers of one frame and one priority are ordered by their
states' begin (HYPOTHESIS, refuted by such a pair the client asks the other way round). Task: read the id's parts
(around, 's) and order the tie by them.

Session client-game1-20261017-225041 9460: in Valkyrie's free flight, coming down through an allied training bot's capsule
(0.25 m off its axis), the server's first step against it pushes the body out at 2.15 m/s where the client's pushes at 0.98
(the same-group 1 m/s), both at 1 m/s on the next four steps; the client makes the server's extra move (about 2 cm, mostly up
and along z) five steps later, at 9465, and the bodies rejoin to 0.1 mm. Task: the planes of the server's first contact at 9460
(one more than the bot's?) against the client's at 9465.

## gap-movement-mod-kinds

Kind: an unmodelled class (local/METHOD.md 4). The mover leaves out these movement-mod kinds, which match.statescriptMods
now logs once each instead of dropping them silently: the vector mods (the movement_mod.vector family, STUStatescriptStateMovementModOp_Set_Vec sets the
velocity: Mercy's 023A n78 and n110 at priority 99; vm-transition models the family in mover/velmods.go), and the parameter
types 12 (the probe ring's size factor: 01C7 n159, shared by 32 heroes, from #31210), 23 to 25 and 37. Each is read in
menkai-pro-server-174-public physics/mover/modlists.cpp (effective) and collide_world.cpp 219. Task: a change of its own for
the probe scale; not a Mercy fix. The velocity caps 32 to 35 (its length, horizontal length, vertical part and vertical part
over the jump speed) are modelled now (mover.capVelocity, verified in movement behavior before its vector mods, each
through the intent reader): the stun graph 00CB n2 and 127F n4, which set 32 to 0, stand the body still,
and 1BB6 st24 brakes a dash, as her client's recordings show it (gap-echo-duplicate);
TestTheVelocityCapsHoldTheVelocityAsTheirModsSay, TestEchosFlightBrakesTheDashWithItsCap. Of the others a run of the game
has not shown them; the cap runs on every tick no modifier of the list took the phase (its slot), which the server takes to be every tick.

## gap-teammate-body-group

Kind: an unread rule of the client's solver (local/METHOD.md 4). A body of the moving body's own group pushes it out at most dt x 1 m/s
and clips no velocity (contacts.sameGroupSpeed; menkai physics/dm/world.cpp SolverQuery::for_mover), measured against an allied
training bot (session client-game1-20261017-212556, 6955-6973 and 7943-7962: the client's body moved out from the bot at 1.00 m/s
with its velocity unchanged), so the server gives allied bots that push (match.obstaclesFor). Whether the client puts teammate
players' bodies in one group too is not read: menkai's movers make every body group -1 (none). The server keeps an allied player's
body a hard obstacle, as before; a change would move golden_wire_match from frame 1091 (twelve players). Task: read the group the
client's hero body gets (the body's +group as the mover's factory sets it), or record two clients of one team walking into each other.

## gap-flight-forward-aim

Closed 2026-10-17: no divergence of the aim; the test fed each step the command of the frame before. Session
client-game1-20261017-212556, Guardian Angel in Valkyrie pressed at 9589 with forward held (the flight from 9590). An F row and
the C line of its frame carry the same view (F 9591 and C 9591: yaw -32040, pitch 5479), and the flights 9437 and 9739 step
each F row from its own frame's command; the rows of 9590 had been written with the C line of the frame before (F 9591 with
C 9590's -32101 and 5490, the buttons a frame late too), which gave the 14 mm/s at the first steps where the view turns most.
With each row's own command the free flight hung before the MoveTo gives the client's velocity to the float in all 12 steps
(the last, 9602, whose C line the recorder lost, from its F row's view and the keys of 9601 and 9603), with the server's aim
as it stands (mover.freeFlightVelocity: the command's yaw and pitch through Go's sine and cosine). The client builds the aim
with its own sine kernels and turns it by the body's quaternion (menkai physics/mover/orient.cpp ports both); that
the two agree to the last bit is not shown, only that no step of the three flights lands on another 1/1024 m/s.
What the client reads, for whoever ports its trigonometry (CODE): the wish and its cap (called
with 1.0) are the port's flightWish, the step through off (its global at is 0 and nothing writes it); the
aim (called from on the mover state) is (0, sin -p, cos -p) of the state's pitch (x 2pi/65536, the client's own sine and cosine at and) turned by the body's orientation quaternion (the state's, times the parent frame's when the state's flag 0x1000000 is clear), normalised by rsqrtps and one Newton step.

## gap-jump-step-keys

Kind: an unread rule of the client's step across a jump of its frame counter (local/METHOD.md 4). Session
client-game1-20261017-231502 9524 to 9528 (a hitch: the record went from 9524 to 9528), in Valkyrie's free flight with the
strafe released at the jump (right -127 to 0, forward 127 held): the client's one step changed its velocity by 0.31 m/s,
(-6.278, -2.229, -6.048) to (-5.993, -2.273, -6.160), one acceleration step's worth, where every strafe release of the session
outside a jump changes it by 1.16 to 1.19 m/s on both sides and the server's step across the jump, with the
jump's keys, by 1.19 (-5.375, -2.506, -6.768); with the previous command's keys it does not change. Neither keys give the
client's step, and its place moved one 16 ms step at the new velocity. Every other key change in the free flight of the session
is exact. Task: read what the client's command step does with a command whose frame jumps (its keys, its view and the free
flight's phases), in the command loop around.

## gap-landing-under-the-surface

Closed 2026-10-18: the probe's disc replaced the ray's ground in the air. Session client-game1-20261017-231502 8582 to 8584: a
fall at 9.8 m/s onto a slope whose last air step leaves both bodies 8 cm under the surface (y -2.041); on the landing step the
client's body stood on the ray's face (-1.962891) where the server's took a face 11 cm higher under the swept disc's rim
(-1.852539, its spring 22308 against the resting 23406), as an experiment of the source's (PreferHigherInAir) had the probe
do in the air whenever the disc's ground was more than 2 cm over the ray's. The client sweeps the disc only where the ray
finds no ground (menkai-docs match/PHYSICS.md 4.7, ground_probe), and with the experiment gone the replay lands at the client's
-1.962891; the same rule landed the server's body at once when Valkyrie ended with her feet 16 cm into a slope, where her
client stayed in the air five frames (client-game1-20261017-233336 8759, 0.44 m apart; TestValkyrieEndsWithHerInTheAirUntilSheLandsAsHerClient).

## gap-graph-values-untyped

The graph builder (`internal/game/stu/graphmap`) writes the generic form the shipped graph data had, so that the graphs
made from the install equal it (`internal/game/gamedata/parity_test.go`): an enum becomes its number and a bool its 0
or 1, although the record reader holds both as typed values (`stu.EnumValue`, the schema's field type). The runtime
therefore still cannot tell a bitmask from a bool or an enum from an integer by its value. Owed: carry the schema's
types into the values once the runtime reads the graphs from the install (the switch away from the shipped file).

## gap-graph-roots

The graph builder starts from thirteen graphs it keeps by index (`rootGraphs` in `stu/graphmap/collect.go`): the
previous extractor's hand list (`tools/extract_game_graphs.py`, `ROOT_GRAPHS`), kept so the collection holds what its
data file held. Most of them are reached from the records too (a game mode's graphs, a map's placeables); which ones
only this list reaches is not measured. Owed: build the collection without the list and name each graph it loses, then
read those from a record or record why none names them.

## gap-type-tables

`internal/game/stu/schema/types_174.json.gz` holds the client's structured-data types with field offsets, initializers,
and enum members for the record reader the graph builder uses. Legacy hash-keyed names (`STU_XXXXXXXX`, `m_XXXXXXXX`)
are mapped through `stuhash` where needed while the rest of the code uses `stuname`.

## gap-version-tables

Upstream's PR #67 (LeSqueed, merged as `4234fe17`) brought three version tables: the identifiers the code names
(`data/statescript_ids_174.json`), the class and fields of each role the VM evaluates (`data/statescript_roles_174.json`)
and the numbers only the client holds (`data/client_constants_174.json`), read by `script/ids`, `script/roles`
and `clientconst` and built once into `expr.Names` (DESIGN.md, "The version tables"). Merging it into our line kept one
implementation of each mechanism both sides had; what that leaves open:

- **Entries with no reader.** Where our line answers a class or a message another way, the table's entry was removed with
  its reader: the id `filter.sender` (our message holds are keyed by the sending state, `runtime.SourceKey`, not by a
  board per sender), the client constants `runtime.client_first_instance` (0xFF00, whose own evidence says the place was
  not found; the server's ids stay in 1..`runtime.LastID` = 0x7FFF, the client reading an instance id as a signed 16-bit
  word), and the roles `pawn_field` and `team_slot_count` (STUConfigVarGetPrimaryPossessedEntity and the team size are answered by
  the entities' and the mode script's worlds). The role `everyone_set` keeps a `game_world` field no code reads.
- **Classes answered by our worlds, not by the table.** `expr.evaluateWorldFact` (PR #67) answers a class from the
  context's facts first; the classes our worlds already answer with a cited evaluator (STUConfigVarGetTeam, STUConfigVarIsPointInArea,
  STUConfigVarGetPrimaryPossessedEntity, STUConfigVarIsInternalBuild, STUConfigVarGetEntityBasePosition and the others the merge message lists) keep our answer, and their
  `worldfacts.go` keeps only the facts no world of ours answers. Their fifteen extra `m_entity` classes in
  `expr/asked.go` are asked of the entity's world first, as every asked class is.
- **Hooks with no setter.** `runtime.Component`'s `OthersSee`, `AfterStart` and `Trace`, `State.CheckAt`,
  `Component.CreateSection` and `Names.EntityScale` came with their main and have no caller or setter in their tree or
  ours: they change nothing until a piece sets them. `Mirror` is set by the match on every player's body script (the engine's
  Eliminated also goes to the player's controller, `match/bodyscript.go`), and the mode world answers `PollsEntityVars`
  (`modescript.World`: a mode graph's state that reads another entity's variable reads it again every update), after
  LeSqueed's vm-casc-parser commit 7d35ad25.
- **A native default changed.** STUConfigVarCustomGameLogicEnabled (CustomGameLogicEnabled) answered false on our line; the table's
  `natives.custom_game_logic` answers true. The client's evaluator returns the low byte of the global at
  which the settings initializer sets to 0x101 at (value 1, default 1), so true is the
  client's. Its effect on the answer keys is in the merge commit's message.
- **Derived data in `data/`.** The three tables are values recovered from the client and the install, shipped
  with their evidence; the install holds the graphs and the schema they are checked against, not the tables. They are
  upstream's design and are kept; reading the client constants from the install is not possible (they live in its code).

## gap-install-keys

`internal/casc` reads the keys of encrypted blocks from a keyring file (`local client profile loading`), not from the keyring config
the install itself names. The graph builder gives it none, so the 8 bundles of the text, speech and root manifests that
hold an encrypted block are not read (`gamedata.Source.Unread`). None of the assets the runtime's graphs are made of is
in one, but an asset in such a bundle is not listed and cannot be opened. Owed: read the
install's own keyring config in `internal/casc`, with its owner.

## gap-animation-own-set

An Anim state with no duration of its own, or one under 0.00011920929 s (the client's setup), takes its length
from the blend-tree sets applied on its component by ApplyBlendSet, else from the set its entity's own model names
(`STUModelComponent.m_animBlendTreeSet`), times its m_speedScalar (`script/nodes/animlen.go`, slot 0 of
`runtime.Component.AnimSets`), after LeSqueed's vm-casc-parser commit b1a43d5d. The graph data carries each definition's set
(the modelSets section, `graphmap.Mapper.ModelSets`, from decoder 41 on; MEASURED d41: 177 definitions, every one of the 39 bodies,
each set in the blendSets section; the ball body 0x200B's 0x84A plays its roll-in, 0x1203 st25, for 0.6 s). Open: only a body
script's component is given its own set (`driver.New`, as vm's BodyWorld alone answered it); a made entity that is no body and a
map object keep slot 0 empty, so such an entity's Anim state with no duration and no applied set stays on and warns once. Where
the client's animator looks an alias up among several sets (the order of the applied slots, then the model's) and what it does
with an alias no set answers are not traced (`animLength` says so).


## gap-voice

Voice chat works between the members of a party (shown with two games of one PC: both log in to Vivox, join the
party's channel, unmute and stay in it); not shown across two PCs, nor in a match's team channel. verified against client behavior in its memory
(its file is encrypted on disk) during a run: the voice manager keeps a login task for the player's login service account,
numbered from a counter; the task sends 51400 of the group FB2E5CAC { true, its number} and takes only a
51500 of CEA98618 whose is that number and whose is the account's id (low: the account, high:
0x0100000000000000); any other 51500 is "Unexpected login credentials" in the client's log, which a 51500 sent to
both members of a party showed. A channel is joined by name: 51401 asks, 51501 { number, name,
 {three strings}} answers. The client logs the first of the three strings whole, never the second, and the
third split at "@": the server answers {Vivox server, token, SIP address} (internal/voice), with 0 in, whose
meaning is not known. With `local/voice.json` the lobby signs the tokens (HMAC-SHA256 Vivox access tokens, 90 s);
without it a request is logged and left unanswered.

A join is signed only for a channel of the player's own (MERGE-LEDGER.md G3): the one its client names after its party's
chat channel and, while the game server seats it on a team of a match, the one named after that team's chat channel
{match, 5, team}; any other name is logged by its length and left unanswered. Before, 51401 was signed for whatever name it
carried, and a party's id reaches anyone who browses the group finder (`services/parties.go`, `services/groups.go`,
`lobby/notify.go`), so a made-up 51401 joined a stranger's party voice: the token is the only gate on the voice server. The
client names a voice channel by the standard base64 of the MD5 of its chat channel's 24 bytes (id low, id high, type,
index, little endian; `voice.ChatChannelName`) and numbers it by the FNV-1a hash of the name with the top bit cleared
(`voice.ChannelNumber`), both measured on the 1.74 client (2026-11-07 and 2026-11-08: a team chat's name as its 51401 asked
for it, a channel's number as its log printed it). A 51402 whose number is the team channel's is answered with the team's
members, as the game server pushed them; any other number, as before, with the party's. The team is the one the match
last set (gamehost.TeamChanged), so the channel follows a move the game server made at once; a client asks for its team's
channel only once the lobby joined it to its team's chat channel. Written, not checked in a run of this line: a party's join under the derived name, and team
voice in a match.

With voice on in the client (below), 51400 came and the client took its 51500 ("LoginCredentials 5 0..."); the
Vivox SDK then needs a WinHTTP session, which the policy refused until the request could allow one
(`http-sessions allow`), and the client stopped at an assertion. With the session allowed, the SDK refused the server address at once: 10003, "HTTP Invalid URL" (the SDK's own
vx_get_error_string), for the newer appconfig URL format. SDK 5.18 takes the classic account
management address, `https://<realm>.voice.example.invalid/api2` (answering the classic XML API), so `server` in `local/voice.json`
uses that classic format. With that address and the strings in their order, the SDK resolved the server and
connected, then failed with 10007, "Unable to Connect to Server": the policy had moved its binds to every interface to
loopback, from which no server is reached. With voice settings the request now keeps such binds (`wildcard-binds
allow`); a UDP socket so bound takes datagrams from any address while the game runs, and listen still needs
loopback. With the binds kept the SDK connected and refused the login, 1008 "Invalid Argument", for the account given
as its SIP address. The client's voice library makes the Vivox account `.issuer.<first string>.` itself (the issuer
from the token), so the first string is the player's bare name; as `.issuer.user.` it became `..issuer..issuer.user...`
and Vivox answered 20123, "Access Token Claims Mismatch" (both shown by driving the game's own vivoxsdk.dll from a
test program against the Vivox server: the bare form logs in).

Once in the channel the client reports it every few seconds and takes 51502, which names each member by its
bare Vivox user name (the fourth value of "MemberAdded" in its log) and gives its player; without them the client showed
its party out of voice and took no unmute. A 51402 names the member it asks about at, and the lobby answers with that
member's record only, when the member is in the channel, as retail sends one record right after each member it adds. It
used to send the asker's own record first and push it to the other members unasked; on the 1.74 client (2026-11-13) that
record came 80 to 120 ms before the member did, and the client logged "Member ID update for unknown member". A channel left with no audio from the
client ends in 15 s with 1095, "Server RTP Timeout".

The relay sends voice as Unity's Vivox server does (`voiceserver` `mediaRoom.take` and `pace`, measured 2026-12-05 with
Unity's own voice library on Unity's server: frames held 155 to 174 ms, one packet per 20 ms per listener, two talkers'
frames in one packet, every packet of a listener's stream on one 640-step clock, each talker's timestamps tied to it at
its first frame). It used to send each frame at once as its own packet, first stamped with the time it came (a talker's
network jitter became gaps and overlaps, choppy voice through a host's tunnel, 2026-12-04), then with the talker's own
spacing (#343), which with two people talking gave a listener two packets per 20 ms on two timestamp lines (#354): with two
talking at once, a 1.74 client lost 30 % of one talker's voice and nearly all of the other's (2026-12-05, two clients and
Unity's library as a third talker); paced, both played as steadily as one talker alone. The hold (`voiceHold`, 8 slots) is Unity's; a frame later than it starts
its talker's spurt again. Each call's end logs its voice's arrival jitter (RFC 3550) against its own timestamps, so a
session shows how much its talkers' networks add.

The client joins voice only once the player turns voice on in its options: the game's decision to join the party's
channel waits for four switches of the local player's record (team and party voice, and their auto-join;
"Channel Enabled Flags" and "Auto-Join Enabled Flags" in its log), which were off; set by hand in a running client
they started voice at once, and the options set them. A player who never saved the Voice Chat options gets the game's
defaults (`content` `Settings`: all on), as on retail. Also open: team voice in a match, leaving a channel, and what
 of 51500 and and of 51502 mean (0 is sent). The
launcher adds the voice settings' host names, their addresses at the launch and their address ranges (`allow-net`,
/8 to /32 for IPv4, never loopback or the self-test's address) to the DLL's request; a refused connect in the DLL's
log names a range to add. A game that joins another PC's server takes the network part of the server's settings from
its welcome (row G4: public names and ranges only), and a file on its own PC (no key needed there) wins over it.

Off by default, and what voice widens. Without `local/voice.json` nothing of this runs: the lobby answers no 51400, 51401 or
51402 (it logs them), and the launcher's request to the DLL has no `allow-net`, `http-sessions` or `wildcard-binds` line, so
the DLL refuses WinHTTP sessions, moves every bind to loopback (or the `udp-bind` route) and reaches only the allow-list.
The variable `OPENWATCH_VIVOX_KEY` replaces the file's key only; it does not turn voice on. With the file, the request gains:
the server's host name and `allow_names` (at most 32 names in all), the first eight addresses of each name at the launch,
the `allow_networks` ranges (at most 32, /8 to /32 IPv4 or /32 to /128 IPv6, never one that holds loopback or 192.0.2.1,
checked by the launcher and again by the DLL, every port), WinHTTP sessions (opened without a proxy: the automatic proxy
discovery stays refused), and a bind to every interface that stays one for IPv4 and IPv6, TCP and UDP (over the `udp-bind`
route too), so a socket so bound takes datagrams from any address while the game runs; `listen` and `accept` still need
loopback. Whether WinHTTP's own name lookups and connects meet the DLL's hooks has not been shown in a run on this branch
(the policy's own test, `TestVoiceSettingsWidenOnlyWhatTheyName`, runs the stand-in with the voice lines and shows what stays
refused and what opens, with no network: a documentation range and the machine's own loopback endpoints). `server`, `issuer`, `domain` and
the key are the owner's own Vivox application's; no value of a real one is in the repository or its tests.

A match's players join the chat of their team (MERGE-LEDGER.md G2), {match, 5, team} (`services.TeamChannel`), right
after the match's chat and before their 20600. A 1.74 client in a team chat switches its chat to it and, with voice
settings, joins the team's voice channel, which it names after it; without a type 5 channel it had Match chat only and no
team voice channel, and a member identity for a team channel was dropped as one of an unknown channel (measured on the
1.74 client, 2026-11-07). The game server's team decides, not the roster's: a line in a team's chat reaches only the
players the game server has on that team of that match. The game server pushes every team it sets (gamehost.TeamChanged:
the player's seat, a side the mode applies, a spawn placement, the lobby's commands, a custom game room's move while its
match plays), and the lobby moves the player's team chat at once, a spectator's to none, and with it its team voice room.
Measured on the 1.74 client (2026-11-13, Quick Play on Junkertown): the match moved a player to the other team 14 ms after
its spawn; before the push, the lobby kept it in the old team's chat until a line, its client asked for the old team's
voice channel, which was refused, and team lines and voice reports went by a lineup the lobby fetched and gave up on after
3 s. A game that leaves the match gives up its seat and its team, its player online or not, and a client that goes gives
up its seat (its team stays while its game plays). The team chat is opened on every server, with voice settings or without
(DESIGN.md, the server); without them the server answers no voice request, for a team's channel as for a party's. Open:
a client that logs in again while its game plays has no team chat seat (its team is kept) until its first team line or
the match's next change of its team; the member list of a team's chat names the seats; how a client without voice credentials shows its team tab is not seen in
a run.

With the Vivox cloud the lobby cannot take anyone out of a room: a player removed from a party or moved off a team keeps
hearing that channel until his client leaves it. His tokens are short-lived (90 s) and a new join of the channel is
refused (the lobby signs only the player's own channels); the built-in server takes him out at once (`Server.Leave`).

The built-in provider (`"provider": "builtin"`, `internal/voiceserver`, MERGE-LEDGER row G4; DESIGN.md, "Voice chat") is
shown by Go tests: the frames, the SDP answer and the join's stanzas against what Unity's Vivox realm sent real Vivox
clients (2026-11-07 and 2026-11-08); two test clients that log in and join with the lobby's own credentials, signed with a
key made by `voice.Load`, of which the listener gets the talker's voice frame with the speaking flag and the talker none of
its own (`TestTwoPlayersOfTheLobbyTalkThroughTheBuiltinServer`); the server's start and stop with the lobby, and the
launcher's allow-list. Shown in the game (2026-11-13, two 1.74 clients on one PC, built-in server on loopback): the 1.74
library (5.18) takes the API base with a port (`http://<host>:13729/api2`), the domain `voice.openwatch.invalid` and the
issuer `openwatch`, logs in and joins the party and the team room; a microphone heard from one game in the other, and a
talker on Unity's 5.28 library heard in both games' rooms; team chat both ways, lines kept apart after a team move and
together again after the move back; a quiet team room held for 3 minutes. Not shown:
- a player who joins its own hosting server by one of its PC's own addresses reaches only the first 40 of its media
  ports (the others are refused to the game on this PC). The server gives those last to players who dialed a public address, so
  a call is lost for that player only while the 40 are all taken;
- a call through a router's port forward, and a player that reaches its own host through the router's public address
  (a call takes packets only from the address of its XMPP connection; with hairpin NAT both are the router's);
- a game that joins with `public_host` set to a name whose address changes while the game runs (the launcher allows the
  first IPv4 address the name had at the launch).
- the welcome's voice part with the game: a joiner that has no `local/voice.json` and joins a host whose welcome names
  its voice server (Go tests show the launcher's request it makes).
- two games on one PC: the room's first call ends by itself (a test setup limit; one game a PC, as players run it, is
  not hit). Measured 2026-11-13 in three runs: the game logs "ChannelConnection...
  2 Disconnecting" (1058 is the library's "RTP Timeout", the client's own, unlike 1095 "Server RTP Timeout") and
  "Unexpected channel removal", 15 s after "Connected" with no one talking (its NeverRTPTimeout) or 11 to 15 s after a
  talker left; the other game's call stays, and a game alone in a room never drops. Cause: both games' voice libraries
  pick the same local UDP port for the room (18334 in a party room, 38500 in a team room, the same in both games both
  times) and both get it. The second game's first bind of the port fails ("let through a bind to every interface: UDP
  port 0, failed", "the bind failed with error 10048": the port is not 0, the line names the port only once bound) and
  its next bind of it succeeds ("UDP port 18334, bound"); the server then warns "the calls on UDP 3851 and 3850 both send
  to 127.0.0.1:18334", and the call whose game bound first gets no packet (0 forwarded to it) and ends. Windows allows
  it (measured with plain sockets on the build PC): a second IPv4 bind of a port held for every interface fails with
  10048, an IPv6 bind beside it (dual stack or not) succeeds, and SO_EXCLUSIVEADDRUSE on the first does not stop it;
  datagrams to 127.0.0.1 on that port all reach the IPv4 socket. So the library tries the other address family after
  10048 (which family each game's socket holds is inferred: the DLL's line does not name it). Not fixed: refusing such
  a bind means checking the port in the other family on every UDP bind the policy lets through, the game's own sockets
  included, and whether the library then picks another port is not known. Waiting does not avoid it: in one run the
  second game joined the party room 24.6 s after the first and still took 18334, and the first game's call ended 40 s
  later; in the team room the two games happened to take different ports (31168 and
  38500) and no call ended in 3 minutes. A two-game test of voice audio therefore checks the "both send to" line first:
  without it both calls hold; with it only the second game's call is a result. The server's "both send to" line and the
  DLL's bind lines show when it happened.

## gap-zarya-pr106

Upstream's pull request #106 (opened by JessicaBoom, its commit 4638c43f by LizRollin) hand-codes Zarya and fixes Soldier's Helix
self damage. Here Zarya runs from her graphs (0x0241 to 0x0261), so the PR's behaviours were run as scenarios
(`match/zarya_test.go`, 13 tests) and what failed was fixed at its generic root: a Pet state ends with its entity, a hit an
invincibility keeps off is told to the body's graphs as Blocked (0x00C8), a weapon hit carries no source (graph 0x0256 n22),
a TrackRay with no filter asset meets the bodies its own filter passes, a bot under a push is carried by the flight mover, and the
owner's frames carry #253 when a client-only node reads it. No golden moved. Open, each not run in the game:
- The Graviton Surge's client-visual workarounds of the PR (the parent-held create through Bare/Rest/CreateFor, projectile
  Keep/Free, the switches for the surge and its landing) are not ported: the surge's pull and damage run from the graph, but whether
  the client draws the surge as the PR's create path makes it is unchecked (class c, a created-entity form question).
- A repeating ModifyHealth is spread as a rate over the updates (the surge deals about 18.6 over 3.7 s); whether the client's
  first hit lands at the begin or after one interval is unverified, so the tick of the first damage may differ.
- The PR's per-hero correction of Zarya (`OW174_CORRECT_ZARYA`), its beam shot log and its specs and fight tables are not ported:
  no hero is corrected for its kit (D-decision of 2026-10-14) and facts come from the install's data.
- The beam's entity stage meets a made entity as the upright capsule of its model (`match.madeBody`); a barrier's real shapes
  are the open part of gap-probe-filter.

## gap-pr79

Upstream's pull request #79 (opened by Xref, two commits by ErikTheBorn: NPC bots, puppet commands, a McCree movement fix, CASC
loading) was ported by its features, not its files: it was written on a base that has the hand-written hero modules and its own
CASC and mover code. What came over, each with a test that fails without it: `.bot` by name, prefix, GUID or last three hex digits,
`self`, `list` and `remove` (the host's `SpawnBot` options, `Puppet`, `RemoveBot`), the install's NPC bodies as bots (the graph
data keeps every spawn record; a body no playable hero owns carries `npc`; `Deps.Spawnable` is apart from the playable table;
`.hero` alone gives a player an NPC, one whose body has a mover: a client's pick of one is refused, `Match.pickable`), an NPC's own pools (no base when it runs no 0033), its create carrying only the components its definition
holds (the live failure on 171C: component 123 on the Zomnic, the Shock-Tire, the Zombardier, the Gunship and the Boat, and health
on the Boat), the engine's spawned message and dead flag, the client's ring volley for a server shooter, a soft teammate contact,
the list and element-select evaluators, the TrackTargets pitch flag, a made entity's health read before its frame, and the PC
class registrations in the type table (decoder 50). Open, none of it run in the game:
- Puppet (`.puppet`, `.bot... 1`) is not ported (`ErrNoPuppet`, a chat line of its own). The source forwards the owner's commands
  to a bot while the owner's client keeps predicting its parked hero, corrects that hero always, rebases the bot's script and
  mover clocks to the owner's frame and wires an observer take-over; it was only run for Heavy Assault. Here a possession is the
  graphs' (`match/possession.go`, `attached.go`), the correction corrects only while the server moves the body (decision of
  2026-10-14, no per-state or per-hero rule), and a run of the real client is needed to see the camera and the prediction: the
  right route is the real possession of the bot's body, not the source's.
- The Heavy Assault code of the source (`npcinput.go`, `npcspawn.go`, the charge-catch and pin graphs 1407 and 1408, its
  skeletal pose sampling, `mover/attachment.go` and the correction special case for it) is hero code and a per-hero correction:
  not ported. Our hero graphs run through the VM; `match/attached.go` holds what an Attach state does here.
- A player's NPC attacks on the fire button (`match/npcattack.go`): the Zomnic, the Shock-Tire and the Detonator blow up, the
  Assassin pins the nearest foe within 2.5 m while it is held. Which foe is the server's choice: her AI's target selection is not run.
- An NPC does not fire or think: its input is not synthesised (the source drove only Heavy's), so a hero bot stands idle. An NPC
  vehicle with no mover (the Gunship, the Boat) stands where it was put, a motionless zero-size body (`match/movement.go`); no
  walking physics, and the Boat is not given a health update.
- FindAnimation, an animation's duration and the default spawn (the source's `skeletal` and `driver/animation.go`) are not
  ported: they need an animation reader over the install's animation assets that this tree has none of, and no hero graph here
  waits on one. NPC graphs that wait on a clip's length take no length.
- The NPC outline subscript (graph 0x2206 from 01CF node 179) is not started for an NPC that has no hero body graph; it is a
  client look (team colour, fade) and its index would have to be read from 01CF, not typed in.
- The state STUStatescriptStateDisableFriendlyCollisionResolution is the mover's "ignore friendly contacts" switch, as the source read it: its begin (slot 12)
  clears the mover byte that the mover's init sets and its exit (slot 22) sets it again, and the
  character filter drops the body's own team category from its include while the byte is clear (CODE, 2026-11-17). Its
  two uses are Talon unit graphs (0xCBC n129, 0xF68 n34). Here it is still a no-op and the mover has no such flag.
- The training bots' filter word keeps the viewer's ally bit (`botFilter`, from the port of pull request #36, which measured
  mover disagreement without it); the source drops the bit because the client's Entity_IsHostile treats it as neutral,
  which made an enemy's local tracers ignore allied bots, and relies on the soft contact. With the bit an allied bot's capsule
  has the category 2 that no character's include holds, so a player's mover leaves allied bots out (`obstaclesFor`,
  live 2026-11-17: the Wrecking Ball claw row); the bots' own solve against allied players (`botObstacles`) still takes the
  soft contact. A live check should
  show whether the bit is still needed (three match snapshot tests and the end-to-end rule `rules_bots` pin it).
- The ring volley is the source's reading of the client (the aspect, the second turn, the quantization, the table's index),
  checked here against the dump's table words and the installed graph's data only; the seed's fourth word (the weapon component's
  fixed index) is taken as 0, which the source's own notes call unverified. A player's ring volley stays the approximation: its
  owner's client lays it from its own aim path. The Enforcer's falloff and the Eradicator's part damage are the source's open
  work too.
- A mode graph (0C8E, a ModifyHealth of 400 over time) drained every hero bot's health in about a second on the Practice Range:
  not a missing gate. MEASURED (the graph cache d50, `match.TestAnEnemyBotIsPutOutsideTheSpawnRoomThatWouldKillIt`): the damage is
  0C8E n91 (kind 1, a damage; kind 0 is the heal n35), begun by the team body script's entry for the message 0xB7B (n92 -> n97, held
  off by the variable 9093 that 0x713 and 0x664 set), and 0xB7B is sent by the spawn room's own graph (0D62 n5) to the bodies its
  second scan (n4) finds: the room's TrackTargets with the candidates whose team is not the room's team variable while that is set,
  inside its zone. So a body of another team standing in a room that serves a team takes 400 a second, which is the game's own spawn
  room rule, and `.bot` put every enemy bot 4 m in front of a player who stands in their own room, inside it. Fixed at the placement
  (`botSpot`, `Match.inHostileRoom`): a bot is put on the first spot ahead, up to 40 m further, that is not in a room serving another
  team than its own; an ally in the room is healed by n35 and unhurt, and a body moved into the room still takes the 400 (test
  `TestAnEnemyBotInTheSpawnRoomStillTakesItsDamageAndAnAllyDoesNot`, three bodies). Where the original server would have put such a
  bot is UNKNOWN (retail's own training bots stand in the open); a live check is whether `.bot` in the spawn room now puts the bot
  outside it.
- The source's CASC loading (`internal/game/casc`, `LoadInstalled`), its movement tables from the install, its extra bodies
  file (ours holds all five of its entries and two more), its mover and combat rewrites and its tests and goldens on its own hero
  modules are duplicates of what this tree already reads in another form (`internal/casc`, `gamedata`, the VM) and were not taken;
  the type table of the source was taken (it adds the PC client's registrations, decoder 50), the local asset inspectionverify` and `coverage`
  tools read through the source's own CASC package, so they were not.

## gap-sv1

What the client work of 2026-10-26 found on the server side, read in the install's graphs (graph cache d50) and tried offline in the
match tests; nothing here ran in the game. Where a rule is a HYPOTHESIS it says so.

- Weapon variables for the owner (tested: `TestEveryWeaponVariableTheGraphSyncsReachesTheOwnersClient`, every playable hero). The
  frames already carry them: the clip 0x35, its size 0xC6 and the slot 0x1C are instance variables of the weapon graph, which its
  own `m_syncVars` marks as synced (instance scope, a presence bit each) and its `m_serverOnlyVars` does not keep to the server; the
  current weapon 0x1F is an entity variable the owner's frames carry. AmmoInfinite 0x281C is declared synced by the weapon graphs
  but is written only by a Stack state of an ability that turns the ammo off, so it is unset on both sides until then: the client's
  VM reads an unset variable as no value, which is what the original server's frame also gives (a presence bit only for a variable
  that holds a value). D.Va's pilot weapon graph (0x50A) has no instance on the mech body (she spawns in the mech), so the client sees
  no weapon variables for it. The client's fallback for the clip is therefore not needed for these; if a live HUD still reads no clip
  the cause is on the client's side of the frame.
- Abilities the client cannot end (tested: `TestAbilitiesThatEndOnTheServerEndAndTheOwnersClientIsTold`, four heroes, the owner's
  client view agrees with the server's states). The server ends Tracer's Recall (the Rewinder 0x1A n1 finishes when its history is
  used; what stays on is the cooldown Stack n66), Sigma's and Wrecking Ball's second abilities, and tells the client by the owner
  frames; the owner's networked states agree with the client's view for every hero's two ability buttons (a probe over all heroes, only
  BooleanSwitch states differ, which the client evaluates itself). Widowmaker's grapple did not end: the rope's ChaseVar (0x5A n3,
  toward the model's bone 0x088...1C, the hand; Wrecking Ball's claw 0x14E4 n2 is the only other) was "toward a bone: stands at its
  start" and never arrived; it is now stepped toward the bone's place (`nodes.NodeLocator`, HYPOTHESIS: the client's chase takes the
  bone's place as its destination at each step and arrives within a step; refuted by a recording of the rope's retraction time).
  Bastion's sentry mode and Wrecking Ball's roll last until the player ends them (by design). Not tested: Wrecking Ball's claw
  (graph 0x14E4 is not on button 1 or 2 in the bench) and the ultimates. A probe of every hero's ultimate (charge full, button Q, 25 s)
  left on, apart from the charge graph 0xB8B starting again and the client-only pulsers (STUStatescriptStateClientOnlyPulser): Symmetra's teleporter placement
  (0x156B) and Baptiste's matrix placement (0x1902), which wait for the player; Brigitte's armour pool (0x12C1) and D.Va's mech
  states (0x26A: TrackTargets, ModifyHealth, ContactSet), UNKNOWN whether they should be over by then; Ana's and Echo's ultimates
  began nothing (they need a target).
- The loading and match messages. No graph of the install names a game message 0x0240...066E or 0x0240...0116 (searched
  over every node's fields, as an entry, a send or a held state): the "loading started" and "loaded" messages are not the
  original server's statescript messages, so there is nothing for the server to send, and the client's own broadcast of 0x116 has no
  receiver in any graph. D0A is sent by the mode graphs (0xF4A n470, 0x29A6 n470) from a switch (STUStatescriptStateSwitch n38) over the countdown
  the server sends as the mode entity's v1303 (`Match.sendCountdown`); its receivers 0x1B47, 0x1B60, 0x1B78, 0x1B79, 0x1F12 are
  the client's announcer and music graphs. 6E0 and 6E1 are sent by a client-only plug of the mode's state 64 (a pulser, STUStatescriptStateClientOnlyPulser)
  from the winner the server's graph writes. Both reach the receivers inside the client from the mode graph's states and variables
  the mode entity's frames carry (checked here: the mode entity of an Escort match gives the client its instances, v1303, 10795 and
  10796); nothing is sent by hand. The graph numbers 0x134, 0xB47, 0x17F8 and 0x17C8 of the brief are no graph of this install.
- A hero picked before the map is loaded or the tick after it is the hero the body comes as, in Control (Ilios) and in an Escort map
  (`TestAHeroPickedBeforeTheControllerRunsIsTheHeroTheBodyComesAs`): the gap named in the notes was not found there. Bots do not fill
  the opposing team of a mode that expects it: open (no automatic fill; `.bot` adds one by hand).
- Component 114 of the game mode entity carries as its field 2 (`modeComponent`) the game setup's ruleset, never the queue
  card: a mission's story ruleset, the card's premade ruleset in any other match, 0 where the setup names none (the Practice Range
  from its own menu, a custom game, a map loaded by `.map`). The client's game struct getter replaces by field 2 when
  the two differ, so equal values keep the setup's ruleset (`TestTheModeEntityCarriesTheGameSetupsRuleset`). The other fields (the
  u64s, the s32, the f32s, the u32 and the u8s) are still not written.
- The hero select MapInfo slot's inputs (read from graph 0x288B). The presenter n51 and every writer of its inputs but one are
  client-only nodes, so the server never has them (unset on the server is right): 8975, 6999 and 7643 are the parameters of the
  mode's held message 0x71D (client-only senders in 0xCE4, 0xD0B, 0xD76, 0xEC2, 0xF4A n275, 0xF60, 0xF73, 0x112A, 0x1A59, 0x29A6; the
  parameter expressions read the mode entity's variables such as 10795, which the frames carry), 3933 and 9503 come from the held
  messages 0x700 and 0x701 (and the countdown v1303), 10274 from the message 0x6A3, 17598 and 12939 from SetVar nodes of the graph.
  The one server-run writer, n68, is on and holds true in a Control match. Read by the graph but written by no graph of
  the install: the entity variable 1970 (scope entity, read by the view model of five presenters), 25837, 25225 and 31550: the
  engine or the client supplies them, UNKNOWN where. STUConfigVarInMatchmakingSkirmish (the instance flag word whose bit 1 is Skirmish) occurs only in
  client-only presenter nodes (0xF75 n2, 0x288B n51 and n162): the client's own value, no server answer. The class has no role
  entry in `data/statescript_roles_174.json`. Whether the client has the mode graph's held-message states on when the hero select
  opens can only be seen in the game: the log of the client's graph host would show the 0x71D delivery.

## gap-sv2

What the server work of 2026-10-27 (hero select and HUD data for the client) did and did not settle. Tested offline in the match,
matchmaker and handlers packages; nothing here ran in the game or against the client.

- Bots on the opposing team (tested: `TestAnAITeamOfTheQueueCardIsFilledAndTakesNoPlayer`, `TestTheOperatorsFillTakesTheEmptySeatsAndAPlayersJoinTakesABotsPlace`,
  `TestAFreeForAllIsNotFilled`, matchmaker `ai_test.go`, handlers `fillspec_test.go`; three cards at levels 1 to 3 over a Control, an
  Escort and a Hybrid map). The data: each queue card (0C7) lists `m_teamLimits`, entries `STURulesetQueueTeam` with a team (`STUGameRulesetTeamTeamSpecific.m_team`)
  and a level (`m_fillTeamWithBots`); of the install's 190 cards only the three Play vs AI cards (0x...70, 71, 72) name an AI team (team 1, levels
  1, 2, 3), and the deathmatch cards' entries name team 4 with level 0. local asset inspection writes `data/game_queue_ai_174.json`; the
  matchmaker's rules carry the AI team, size the human seats without it and start the match with `AI` and `Fill` in the spec. The match
  puts a bot on each empty seat of the AI's team once the mode has written its spawn tags (a bot put earlier stood at the wrong place
  in Escort and Hybrid), at the team's waiting point, and a player joining a filled team takes a bot's place. Open: the mix of roles
  (two tanks, two damage, two supports: HYPOTHESIS, the role queue's own slots), the 1.4 m spread and the 10 s wait for the tags are
  this tree's, not read from a file. The level is carried on the bot and its card; the bot's play does not read it, UNKNOWN
  what the original varied with it. Whether the hero select's team list in the client then shows the bots as retail does can only be seen in the
  game. `gap-sv1`'s "Bots do not fill the opposing team... open" is superseded by this.
- Component 114 (MECGameMode). The server writes what the data and the match give: field 1, the mode GUID, and field 2, the game
  setup's ruleset (gap-sv1). The other 17 fields (kinds from `world.componentKinds` 114 and the client's reads, offsets from the component's
  base: the u32 list, three more u64, the s32, two f32, the u32, nine u8) are not written: UNKNOWN what they hold. No file of the install names them (the field-name hashes are not in the
  hash tables of the tools), the only reader of the card at found from the mode entity's accessor is the function at
  and menkai-docs name only the mode and the preset GUIDs. They stay absent (presence bit off), which the client reads as
  zero; nothing derived from the match is written for them, as writing a guess would be a hand value.
- The entity variables 25837, 25225, 31550 and 1970 of the hero select (evidence: `openwatch.names` and the dumped graphs 0x288B and
  0x297C). They are MyGroupId (0x0D80...64ED), GroupId (0x0D80...6289), PlayerIsRoleQueue (0x0D80...7B3E) and HeroSelectScreen
  (0x0D80...07B2). No graph writes them: 0x288B and 0x297C only read them (presenters n51, n162, n274, the player card n18 and n22/n24/n25
  conditions) and declare 1970 (with the shared variables 2114, 2438, 13161, 940 and others) in a `STUStatescriptStateClientOnlySharedVars` node, which the codec test
  names ClientOnlySharedVars, a plain state with no write. The client's own code writes GroupId and MyGroupId: the native code calls the
  presenter's SetVar with 0x0D80000000006289 at, and
  and with 0x0D800000000064ED at. So the client is the source of those two and the
  server provides none. PlayerIsRoleQueue and HeroSelectScreen: no writer found in the graphs or in the native SetVar calls searched;
  as a ClientOnlySharedVars entry the client holds them, UNKNOWN which code sets them. The server writes none of the four.
- The ultimates (tested: `TestEveryUltimateEndsOrLeavesOnlyWhatTheDataKeeps`, every playable hero, a full charge and the ultimate
  pressed with an enemy and an ally bot in front of the body, 35 s, compared with a control run of the same hero with nothing pressed,
  plus the aura count and the owner's networked states against the client's view). Every ultimate that starts ends or leaves only what
  the data keeps: Brigitte's armour pool (0x12C1 n6) is held by a Wait of 30 s in the data (n23) and is gone after it; D.Va's mech states
  (0x26A: TrackTargets, ModifyHealth, ContactSet) are gone, and her one-second poll Wait (n133) and its BooleanSwitch (n134) restart
  by themselves (the client evaluates a BooleanSwitch itself, so the networked-state check leaves it out); Baptiste's matrix and
  Symmetra's teleporter wait for the primary fire and, with a tap a second after the ultimate, begin and end (the teleporter after about
  12 s); Lucio's Sound Barrier ApplyAura (0x73A n0) stays on with no end plug in the data but holds no aura (the body's aura count
  equals the control run's); Doomfist's filter of the targeted entities (0xC51 n94, server-only, no end plug) stays on and writes a list
  variable only itself reads; Mei's and Orisa's pulsers (STUStatescriptStateClientOnlyPulser) are the client's. The idle fidget graph 0x2C5 and the
  charge graph 0xB8B starting again are not the ultimate's. Nothing was changed in the runtime: no ultimate was found that failed to
  end. Not covered: Echo's Duplicate needs an enemy hero in the crosshair and did not start with the bots in front (the charge was not
  spent), UNKNOWN whether it ends. Ana's ultimate started (the charge was spent) and left nothing on.
- Wrecking Ball's claw (graph 0x14E4, n2 the chase toward the claw bone). Not verified to end: the claw was thrown (n1, button 29 = the
  command bit 0x02, after the ability's start cooldown of about 4 s has passed; a press inside it lapses) but on a flat floor, and
  with four walls round the body, it ended in 4 to 6 frames as a miss (n3 reads variable 435, the hit) so the rope (n47) and the chase
  (n2, begun when the rope ends) never began. The graph's catch also tests the hit entity's surface against 0.766 (n111) and the aim
  pitch: what a hit needs here is UNKNOWN. The chase itself is the same class and field as Widowmaker's rope chase (0x5A n3), which
  the server steps toward the bone's place (gap-sv1), so it should end alike: HYPOTHESIS, not run. After Wrecking Ball's ultimate
  nothing of 0x14E4 stays on.

## gap-sv3

Follow-up of `gap-sv2` (2026-10-27). Tested offline in the match, matchmaker and handlers packages; nothing ran in the game.

- Bot fill, hand values replaced (tested: `TestTheFillWaitsForTheModesSpawnTagsAndForNothingElse`, the fill tests, matchmaker `rolemix_test.go`,
  handlers `fillspec_test.go`). The 10 s wait is gone: the mode's graph is read when it starts (`modescript.SpawnTags`), and when it
  writes the spawn tags the fill waits for the write of both teams (CODE: the write is the mode's own), else it does not wait. The 1.4 m row is
  gone: each bot takes a point the way the spawn manager's PickEntity does (`nodes/pick.go`, client) from the first phase's tagged
  candidates, a random start and the first free point. The 2/2/2 mix is gone: the role slots are the card's own, else the mix most cards of the
  team's size give (`matchmaker.RoleMix`), carried in the spec (`Roles`). The Play vs AI cards list no slots, so the result is still 2/2/2 for
  six: HYPOTHESIS that the role queue's slots are what the original used (no reader found). The level: `VersusAIDifficulty` is read only by
  UI presenter graphs, no gameplay graph or mode reads it, so it is carried and has no consumer; UNKNOWN whether the original AI varied by it.
- Component 114: a static analysis pass over the client's readers found only the mode and card readers (kinds from `world.componentKinds`). The field
  hashes map to no name in any table, and no reader of the u32 list, the three u64, the s32, the two f32, the u32 or the nine u8 was proven to
  give them a meaning. They stay absent (presence bit off, read as zero), UNKNOWN. The client is heavily complex there (unverified, encrypted
  pointers), so a live check (a recorded retail 114 component) is the way to name them.
- Echo's Duplicate does not start with an enemy in front, and the cause is found (tested:
  `TestEchoDuplicateStartsWithAnEnemyHeroInTheCrosshairAndEnds`). The ability's TrackTargets filter (graph 0x19EB n27, n217) takes the kind
  0x40000 (`m_acceptBitmask`), the player kind, but the server's bodies carry `BodyKind` 0x14041, so no body passes (MEASURED: candidate word
   fails the kind mask). 56 graphs name the kind, among them Sombra's 0xC9B and the graph 0x2535 nine heroes share, so those
  searches are empty too. Settled in gap-sv4 (the bodies of players now carry the kind); the test no longer shims the bodies.
- Wrecking Ball's claw (tested: `TestTheClawCatchesAWallAndItsRopeEnds`, a vertical wall in the collision library, four subcases). A hit needs
  a surface whose normal Y is at most 0.766 (a vertical wall passes; n111) within the claw's range; then variable 435 is set, the rope (n47, 113,
  29, 30, 86, 90) runs and the chase ends in about 6 frames like Widowmaker's hook. A miss goes to n96, which begins the same rope as the claw's
  return and ends in about 12 frames. Nothing of 0x14E4 stays on. Live check: swing at a wall and at open sky, watch for the rope and the pull.
- Risks: the fill now waits for the mode's tags, so a mode whose graph never writes them waits for nothing (it does not wait); a mode that
  writes them late delays the bots until then. The roles are the same six as before for the three AI cards.

## gap-bot-skill

The Play vs AI levels do something now, by the server's own design and not the stock server's (no asset reads a level for a bot's behaviour:
`gap-sv3`). `internal/game/match/botskill.go` holds one table of numbers per level: reaction, perception lag, anticipation, turn rate, aim drift,
fire cone, projectile lead, target grace and hold, retreat health and strafe. All of it is HAND TUNED, none MEASURED. Fillers on the players' team
play at the card's level too. A test command's bot has no skill and aims as before. Tested offline in the match package; not yet played in the game.

- Lead reads the volley the bot fired last (`combat.LastVolley`), so there is none before its first shot, and an ability's volley changes it until
  the next primary shot.
- A filler's own aim is replaced; an aim or a fire request its graphs give is left alone, so a hero whose graphs aim for it does not get these numbers.
- Abilities and ultimates are pressed from the table `heroTactics` (`botdecide.go`), on buttons assumed from each hero's usual kit: checked headless only that they are pressed and that an ultimate's charge falls, not that each does what it should.
- Whether a skipped server tick makes a bot walk less: a bot's command has one frame per update, so a server that skips ticks may slow its bots. Not measured.
- Team plans (`botpost.go`, levels 2 and 3): HAND TUNED, checked in the headless simulator only. A corner is what the map's rays say from 1.5 m over the floor, at spots 2 m apart; barriers, made entities and doors are not in them, and the stage and watch points come from ways with no shut doors.
- Melee and short-range heroes walk on to the objective until a target is inside `fightShare` of their AI's engage reach. At the objective they strafe
  in place, and do not chase a target out of reach.

## gap-sv4

Follow-up of `gap-sv3`'s kind 0x40000 finding (2026-10-27). Tested offline in the match package; nothing ran in the game.

- What the kind masks are (MEASURED over the install's 1051 graphs, `m_acceptBitmask` of every filter): a bitmask over the filter word the
  client reads from the candidate (component 26: PassesMasks, client, `word & kinds`, `0x3FFFFFFF` any; the word is the
  entity's), tested with the required (`m_requiresBitmask`) and forbidden (`m_rejectBitmask`) masks and the relations. Bits in use: 0
  (555 uses, heroes), 6 (132, a body with health: barriers, turrets, heroes), 7, 15, 16 (the shot trace's class key 0x10000, client
  Trace_Cast -> TargetTrees_SweepClass), 18 (0x40000, 77 uses in 54 graphs), 19 (0x80000, 44 uses in 24 mode graphs), and the team bits
  23 to 27. No filter forbids bit 18; two require it with team bit 23 (`m_requiresBitmask`), so it sits in the same word as the team bit.
- What bit 18 is: the player kind. The client's own session builder gives its player entity 0x10040001 with the team bit (Gamayun's note
  on client; protocol notes 3.3: every player entity is sent 0x00040001 | team), and the hero graphs'
  filters that name it (Echo's n27, n217, Sombra's 0xC9B n128, 0x2535 n70) also forbid the dead bit and take enemies only, so they test
  a body, which is where the dead bit is set (Character_dead_flag_changed). The mode graphs' point and flag searches name it for
  the players. A body no player controls (a training bot: no possession, `botNoticeCreate`) is the one 0x14041 was measured on
  (Gibraltar's bot word), which is why that value lacked the bit.
- The server's rule was right and the words were not: the evaluation (`runtime.PassesMasks`, `query.Passes`) follows the client's; a
  player's body now carries `match.PlayerKind` 0x40000 beside `BodyKind` 0x14041 in every component 26 it is sent (create, own and remote,
  the conceal update) and in the facts the filters read (`Player.kindBits`). The wire changes by that one bit. Tests:
  `TestAPlayerKindSearchFindsTheEnemyHeroAheadAndNeitherAllyNorSelf` (nodes of three graphs run from the bodies of Echo, Sombra and
  Reaper: the enemy ahead is found, the ally and the asker are not; it fails with the bit removed), `TestAPlayersBodyCarriesTheKindTheFiltersNameAndABotDoesNot`,
  `TestEchoDuplicateStartsWithAnEnemyHeroInTheCrosshairAndEnds` (no shim). The shot pass-through tests and the casts' tests still pass.
- Why the wire bit and not a server-only reading: the client runs the same scan for what its own graphs predict (Echo's Duplicate is the
  owner's own ability), taking its candidates by the class word, so a server that found the enemy while the body lacked the bit would
  disagree with the client's prediction.
- Open: HYPOTHESIS that a training bot lacks the bit (Echo cannot copy a range bot; refuted by a retail range). HYPOTHESIS that the extra bit
  in the client's class word changes nothing else: the client's other sweeps by class key (shots, key 0x10000) do not name it, and its own
  player entity carries it; a live check of shots, hits and team colours on a body is the way to confirm. The offline key-replay pawn filter is left
  without the bit (the recorded keys' goldens). The bit 19 (0x80000) kind of the mode graphs is not read: mode graphs find their
  entities by the pawn search (`nodes.pawnTargets`), which does not test kinds on the bodies. Live check: Echo, full charge, an enemy hero
  in the crosshair, press the ultimate (it must start); Sombra's stealth near an enemy (detected); the kill feed and shots unchanged.

## gap-client-wave-server-gaps

What the client waves of 2026-10-27 (hero select, projectiles, firing look, Play cards) found the server has to send or do, collected
from the client's docs (HERO_SELECT.md "Server gaps", PROJECTILES_AND_HITS.md section 8, FIRING_LOOK.md, PLAY_CARDS.md). Each line
is a gap, not a plan: none is implemented here, because the client side of each is not proven (the client docs' "Unproven" tables
say what would settle it). Done from this list: the hand-written controller frame no longer carries v31435 (the stock never
replicates it; the client's H flow keeps it itself), and the client's `{1442: open}` bag of game message 1360 is pinned for both the
hand-written controller (`heroselect.WantedOpen`) and a graph controller (entry n1199 binds param 1442 to v2438), in
`match.TestTheOpenOrCloseBagDrivesAGraphControllersOpenFlag` and `TestBothReadersTakeTheClientsOpenBag`.

Hero select (client `docs/HERO_SELECT.md`):
- Per-hero availability. The stock evaluator (client, answers of `STUConfigVarIsHeroPlayable` and `STUConfigVarGetHeroPoolDenylist`) asks the controller's hero
  table (virtual method) and compares a value; the table's source (hero pool, ownership, role limit, teammates' picks) is not read yet
  (both functions are complex), so the message or variable the server must send is UNKNOWN. Until then the client shows every hero
  playable and the server sends nothing for it.
- The hero pool blacklist (`EF0582A6`, v8429 of 288B n613): the match rules' blacklist; the client class is unanswered.
- Team rows: the slot presenters n428 and n498 of 288B (`GroupId`, `IsRoleQueue`, `PlayerType`, `HeroRole`, `PartyRole`) and the 134F
  posts of 288D need the roster: component 29 (BattleTag), party and role per player. `PlayerIsRoleQueue` (v31550) has no writer found.
- Hero preview: the map entities that carry the tags `06C:0xD60000000000008` and `...05` (the stage place) and the controller's team
  filter. The client reads no entity tags yet.

Projectiles and hits (client `docs/PROJECTILES_AND_HITS.md` section 8):
- A flown shot's end, explosion and bounce are the client's prediction; the server's projectile state is what ends the real one.
  If the server ends a shot earlier or elsewhere than the client stepped it, the client's detonation has already played: both sides
  have to evaluate the same records (`gap-projectile-flight`).
- An impact carries no surface material from the server; the client takes it from its own scene (03A index), so a map object with no
  collision gives none.
- Per shot, what the client cannot derive: the bounce physics numbers and which of the three wall categories is the floor.
- The held end events (of the projectile state) are not decoded on the client; what the server must send for them is open.

Firing look (client `docs/FIRING_LOOK.md`): no server gap is named. Its open items are client-side (per-shot weapon-entity effects of beam
weapons, data flows 0x6B, 0x5E1 and 0x655 left unfed, sound gating by effect tracks, Tracer's lingering effect).

Play cards (client `docs/PLAY_CARDS.md`): 39802 needs no change for Play vs AI (the client holds the three AI cards in its own table at
 and sends 44100 for them; `TestAPlayVsAIClickIsTakenWithoutTheLoginListingTheCard`). Open: the 44100 key's,
and values for groups and special states (solo values match the capture), and the stock Play cards' existence rule (Quick Play,
Competitive, Arcade, Experimental, Game Browser presenters of B7C), which the client still appends itself.
## gap-soldier-kit
Soldier: 76's kit runs from his graphs (0x254 rifle and Helix Rockets, 0x255 Sprint, 0x257 Biotic Field, 0x259 Tactical
Visor) and is shown offline (`internal/game/match/soldier_test.go`, `internal/game/script/driver/soldier_test.go` and
`abilities_test.go`); left open:
- Sprint's running pose (PROOF.md): cause found and fixed, not yet seen live. The owner's client recordings of the tutorial
  (2026-10-20 23:19, 2026-10-21 00:56 and 01:25) show its own mover at 5.5 m/s through every sprint while the body moved
  8.2 m/s: the client walked and the server's records dragged it on, a glide with the walk's animation. The body's shared
  server-only list (the union of its graphs' m_serverOnlyVars) held 1002, which the kill blow's subscript 0x1D8 keeps to the server,
  so the sprint's speed bonus (0x255's 1002, which that graph syncs) never reached the client; a variable an instance's graph
  syncs now goes for that instance (driver.ServerOnlyIn), as the branch 7-bastion/sombra did for a flight's speed.
- The rifle's spread: the server traces each shot along the aim, where the client spreads it by its own random numbers
  (m_recoil, unread); a shot at the edge of a body may hit on one side only.
- A Helix Rocket's push on its shooter lands on its fire frame plus the server's flight ticks plus one (the branch
  7-bastion/sombra's measured rule); where the client's rocket goes off a frame apart, one correction follows.
- The Tactical Visor aims at the middle of the target's height (its hard point 1 is a bone the server does not read).
- Hit agreement against bots: the server's BotVolumes (from the graph VM's static clip, `match.botPose`) differ from the
  client's physics shapes (from the client's animated body). At spread the server hits rays the client misses, or vice versa.
  MEASURED (spread.go, run 20261102-160657): at 25 m the server dealt 12 hits to the client's 10. MEASURED (autotest
  2026-11-15, Soldier primary at a passive Roadhog hero bot 4 m ahead): 4 client hits, 8 server hits, UNREG=0 (all client
  hits agreed). MEASURED (Go bench, a deleted diagnostic test, level aim, ViewDelay 0): a Roadhog player (BodyVolumes) is
  18/18 at 4, 10 and 25 m; a held Practice Range training bot (body 0x400000000001403, BotVolumes: 7 spheres/capsules, torso
  r 0.48 at 1.37 m) is 10/18 at 4 m, shot 1 and shots 12-18 missing, though the unspread aim hits both its capsule and its
  volumes. CODE: BotVolumes poses one clip (`HitVolumes(model, botPose)`), BodyVolumes the layered pose
  (`LayeredHitVolumes`); `bots.pose_graph` is the training bots' graph, so a hero bot takes `entityClip`. DATA (0x0254 n25):
  the muzzle's shots to full spread is 9, min/max read vars 229/230 through an expression on var 2337; the graph's only
  writers of 229/230 (n10, n11) set 0, so where the nonzero cone comes from is not read. HYPOTHESIS: the extra server hits
  are spread rays that the server's single-clip bot volumes catch and the client's drawn bot does not. Not proven for the
  Roadhog hero bot (not benched), and not ruled out: a ray or seed difference (`tools/hitagree.py` by_shot would tell).
## gap-track-ray
The TrackRay state (`nodes.trackRay`, `query.Trace`) casts its ray at every update of its state and keeps the entity, the
point and whether it met one; the client's parent class (runtime, cast slot 55) calls
complex code that is not read. INFERRED: the entity met is the first candidate whose capsule the ray's own capsule
(m_collisionExpandDist) touches before any wall, its own entity and m_contactableSourceEntityOverride/m_sourceEntity passed through. Not written: the hit's
detail (m_out_CollisionPartLabel, which a hero beam's ModifyHealth hands on as its hit location), its distance (m_out_VisualContactableHandle) and normal
(m_out_VisualPos), read by the client's presentation only. Not modelled: the frame history the server's copy keeps when
m_rewindTargetsIfPlayerControlled is set (the other bodies are seen where the owner's client saw them instead, as for the target searches), and
the outputs' clear at the end is read from slot 23 without proof that slot 23 is the end. The hero beam's
filter (0x157C st100, st101: any kind, none of 0x14) takes allies: a teammate in front holds the beam, whose damage
combat then refuses. Measured offline only (TestSymmetrasBeamRampsItsDamageOnAnEnemy and the beam's range and wall test);
no recording shows the server's target against the client's.
## gap-placement-probe
The placement probe STUStatescriptStateFindGround (`nodes.placeProbe`: a teleporter's exit, a photon barrier, and five other graphs) and
the owner's spot STUStatescriptStateValidatePlacement (`nodes.placeHere`, outside D.Va's graph) are INFERRED from their fields' values: the probe
takes the view's ray to its reach (m_searchDistMax), ground where the surface is no steeper than m_verticalHalfFOV, else a fall of
m_walkbackDelta from where the ray ended, backed off a wall by m_worldCollisionNormalPullout; nearer than m_searchDistMin or where m_posCondition is false it
is no good. The room over the spot (m_reciprocalLOSPullUpHeight, m_skirtWidth, m_skirtLength and the cast filter) is not tested, nor the
probe's room; with a step count (m_searchRetryAngleStep: 3 in the teleporter's) the fall marches back from the ray's end a fall's
length at a time and takes the first ground (MEASURED: on the Practice Range's collision, the aim of a live placement the
server refused, rec9 frame 9927, finds the top at y 11 where the client placed it; the march itself is INFERRED). The
Join (STUStatescriptAndGate, runtime/join.go) is not wired: a teleporter whose exit's spot the server refuses still makes its
pads from the entrance's way alone, the exit at the world's origin (live, 14:43:38); wired, a recorded key (key-0042-1,
graph 01EC) lost its agreement, so it waits. The
client's probe is not read: its tick only calls and, the state machinery's queued and
direct runs, and the probe's own math sits behind the class's virtuals, not found. The owner's spot is the owner's feet; its cast ahead (m_clearanceCheckHeight, m_initialFindCastValidateAgainstNormalToleranceDeg) and its
no-room plug are not modelled. Desync risk: the owner's client draws its own preview and plays the cast where its probe
found a spot; where the server's finds none (or another) the server refuses (or places elsewhere) what the client
showed. Without the map's collision (the recorded keys' replays, a match while its map loads) both stay plain states,
as before they had a model (`nodes.MapWorld`). Not shown by a run.
## gap-pet-weapon-ai
A made entity with a weapon component (`entities.Config.Aim`, `match.petAim`: a turret) holds the nearest living enemy
body within the reach its fire graph keeps in #1648 and in a clear line, and presses primary fire while it holds one,
which the turret's fire graph waits on; STUConfigVarGetAITarget of itself answers that target. All INFERRED: the game's AI is
server code the client does not have, and its choice (nearest, or the first in range; the bots, and a pet's own targets
such as enemy turrets) is not read; no target is taken while its projectile flies, nor while its graphs build it up (a
ChaseVar into #639 short of 1: 0x157F st4, 0x18E; `match.building`, INFERRED from the graph turning on the rest of the
turret only at 1). A turret's damage while its owner is dead is dealt (INFERRED from the game: turrets outlive their
owner). The pets one master keeps of a definition are capped by its pet component's m_maxNumPetsThisType
(derived from local install metadata via `entities.Set.keepPets`, e.g., a turret's 3): a new one takes the oldest away unless its maker
says no: m_clobberOldestPetThisType on a Pet state or SpawnPet action, m_clobberOldestPet on a landing spec, naming false
(DATA: SpawnPet 12 true, 2 false, 8 absent; Pet 2 true, 3 false, 6 absent; every landing spec that names it, 11, true).
A maker that says no keeps the oldest, and its new pet is not made at the limit (`entities.Set.petsFull`): INFERRED from
the limit's name, as no field says. An absent field clobbers, as before: no client code reads it (neither class has a
client implementation), so its default is not stated (Uprising's 0x0DA4 n63 makes a second 0x1A8F with none).
The component's m_petMasterView is not read. Every pet of a hero its master no longer plays goes on the change
(`entities.Set.swapped`); no field names it (console registrations searched: Swap, ChangeHero,
HeroChange, OnHeroChange, HeroSwap; none on a pet, m_respawnOnHeroChange is StateHero's), so the rule is INFERRED from a player's
report that the dragons 0x02BA go. One whose pet component sets m_deathGeneratesCombatEvent dies as a killed one (its
graphs play its going), any other is taken away at once: by the flag's name, INFERRED (no client reader of).
A master also plays the hero of a made body of its own it controls (`entities.Set.controlsBodyOf`, Echo's Duplicate copy,
issue 243): that hero's pets stand while it controls the body and go when the controls come back. INFERRED that retail ends
them at the Duplicate's end. INFERRED, unverified against retail: a pet a copy leaves through a projectile is made by Echo's
own body (`combat.Rocket.Body`), so it is of her own hero and may outlive the Duplicate.
## gap-made-body-hits
Shots hit a made entity whose definition has a ray-cast receiver and a weapon or a character mover (`match.PetTargets`:
a turret, a teleporter's pads), as a capsule of 0.5 m by 1 m at its place: the models' own hit shapes are not read, so a
turret is a larger target than the game's and a pad a taller one. A barrier (a receiver without either) is hit only when
the runtime pet-wall table gives it a wall: a box at its place turned by its yaw (`combat.Target.Box`), which stops its
master's enemies' hitscan rays and projectiles (the nearest target along them) and takes their damage, while its
master's allies' shots pass. Only the photon barrier (0x26B0) has one, of an INFERRED size (1000 m across, 200 m high,
0.2 m thick: a wall across the map); the others (Reinhardt's 0x011A and the rest with receiver 0x0E9000000000002A) still
block nothing, as a held barrier stands where it was made (gap-made-entities). Not stopped by the wall: beams and the
statescript's own rays (query.Trace, TrackRay), a projectile that passes through enemies (combat.HitDef.PassesEnemies),
and splash, which reaches bodies behind it; splash within reach of it hurts it (its Gap). The made entities whose
definition has a movement component (flag V or R) get a movement record at their place and yaw, as a static object's
(`match.madeMovements`); a thrown one keeps its projectile's records.
## gap-thrown-entity-copies
A thrown entity a made entity follows (`match.MakeThrown`: a translocator's beacon, a turret) reaches its thrower's client
as its projectile, with the made entity's statescript under the same id, and the other clients once its projectile came
to rest (`entities.Entity.Landed`), as a create of the made entity where it rests. Those clients keep the projectile's
own copy too (under their own id), so they hold two entities at the spot, the copy without the server's statescript.
Owed: remove the other clients' copies when the made entity's create goes, or give the made entity their ids. The
thrower's client gets its copy too (its sync ShotsOnly once read as "the owner flies its own", rounds 8 to 11: with no
copy her client held the made turret at its place but set no transform for it, rec10). Made entities and server copies
are created in their master's or shooter's skin theme (`entities.Config.Skin`, `projectiles.ConfirmRecordSkinned`), as
bodies are: with a skin on, her pads, turrets and orbs drawn in the base look were invisible to her, and showed with it
off (live, round 12). The user's skin theme (0A5 2D0F) overrides 6 models and other assets of her kit and no entity
definition (its STUSkinRuntimeOverride list: MEASURED from the install), so the definitions stay; INFERRED that the
client applies the theme the create names to the made entity. A predicted projectile's confirm create (its lease id) is
still sent in no skin. The shot records of server copies (`projectiles.FlushRecords`) go after the tick's statescript
frames, which carry what a copy's look is drawn from (a charged orb's #5292, 0x157C pos85's visual data flow); INFERRED
that the client reads it as the record arrives. The charged orb is still drawn small at every hold on her client (live, rounds 9 to 13). MEASURED (rec13,
2026-10-19 17:52, 20 orbs): her client holds the release's #5292 (0.14 to 1) from the frame its charge state 45 ends, 1
to 4 frames before the copy's create; the copy (0x26F1: no statescript, components 1 3 4 22 25 26 50 76 97) holds no
float in components 3, 4, 22, 76 and 97 (0x400 bytes each) nor in its transform that differs with the hold, its
transform's scale 1 on all; its look is its visual component's effect (0x23B6, and its child entity 0x2EF's effect
0x3DF), which the install reader cannot decode. On the server (bench) the owner frame of the release tick carries
st43 and #5292 together, then the create, then the shot record. A state's listed values (m_remoteSyncVars_Dynamic, m_remoteSyncVars_Prereqs:
7236 states in 790 graphs) are each one of its graph's m_syncVars, which the frames already carry; the
client's state reader as decoded has no block of its own for them. Protocol and behavioral testing established that a volley's begin
keys a volley record by entity, instance id, m_states index and a volley counter (low byte); a
record of that key that is still alive is reused as it is, and only a new one
evaluates the visual's fixed data flow, its m_answer (#5292) in the volley state's own instance at that moment.
A copy finds its record by the key its shot record gives (instance, state, volley counter; the 6-bit activation is not in it) only
when its projectile first builds its look, setting each data flow value on the visual; with none it builds the look with no data flow.
A record is released after the volley state ends and its holds clear (or after 700 counts).
MEASURED (rec15, 2026-10-19 18:44, 17 orbs): her key's low byte is the last plus one at
every begin (1, 2, 3; never cleared between orbs), and 1 to 3 frames after it the server's frame set it back to 1
through the payload's counter; the copy's shot record
named that record, re-made after her #5292 was set or long gone, not hers. The server now keeps the counter as her
client does (`nodes.WeaponVolley.Volleys`: the last plus one at each begin, its low byte, 0 after 255 as the key's
byte wraps) and its frames' payload and shot records carry it, for every volley. Not modelled: the clears
that start the client's count again (none seen in rec15); INFERRED that the copy now finds her record (no run has shown the orb's size). The
looks fed this way (a volley visual's m_fixedDataFlow): Symmetra's orb, Moira's orbs (0x10E4 n20 and n21, #5292),
Sigma's (0x1BBB n9, an expression), graph 0x139 n122 (#5292, its hero not found) and Mei's (0x5E6 n35, a constant).
## gap-symmetra-teleporter
The teleporter's pads live 10 s (runtime pet-lifetime metadata, `entities.Set.expire`), until they die, or until their
owner cancels them (0x1571 st53, 0FC0); at the end each gets 0x3F, its graph's own going (its owner told by 0x53, its
effect, its destroy). The 10 s are INFERRED: 0x1571 pos76 sets #215 = 10 times ruleset #15701, which no 1.74 ruleset
schema holds (read as 1) and no graph reads, and the pads' timer graph 0x25B4 takes a duration as #215 from the engine's
0xAA9, which the server does not send (their timer bar is not shown); the engine's own timer is not read. Not modelled: the push at the exit's spot as it is cast
(STUStatescriptStatePhysicsExplosion, 0x1571 st33 and st46) and every other physics blast; a pad's own end on the
threshold STUStatescriptStateCharacterMoverInterference (0x157D st25, 0x158E st22: a hysteresis on #6864, which the engine sets); the exit's yaw for the
one teleported (m_worldYawDegrees is the body's own in the data). A hero uses it by interact (button 30, 0x15F5 st0): the
auto-use path (st5) needs #7614e (CanUseTeleporter), which only pets hold: her turret (0x157F st14, from its begin)
goes through on its own. Its 0x1647 pos1 moves the made entity (`entities.Config.Teleport`, `match.teleportMade`,
`combat.Combat.MoveThrown`): one at rest settles onto the surface below the exit's place (the 0.51 m lift, 0x15F5 n3,
is for a body to fall) and every client's copy gets a projectile state there falling onto it, the thrower's and the
observers' copies by their ids and a client holding the made entity's own create by its id; one in flight flies on from
the exit with its velocity, its facing not turned to the exit's. INFERRED: what the client does with a teleported
turret's copy is not read, and no run has shown it; the turret's own 0x1647 effects are not checked on the clients. A
made entity's velocity (roles entity_velocity, 0x15F5 n19's lead) is still, as a body's world answers it; it read null
on a made entity's world and the turret's destination was no place. The one teleported
is moved by the server (mover.HoldAt, then a settle record, as a teleport state with no length): an uncorrected hero's
client gets its new place one round trip after its interact press. A live run (before the pads had movement records)
teleported once only; the server takes her through again each time she comes back onto the entrance (walking or put
there, three times in a row, offline), so the cause is not found on the server: INFERRED to be the clients' own copy of
the entrance's search (0x157D st0, run on the client too) standing at the world's origin with its pad. Not shown by a run.
The exit opens its portal (0x158E st24, effect 0x2446, a remote state the clients take) and takes allies back only once
its switch st17 holds: its own #699 and its entrance's, read across entities, which a made entity's world now polls every
update (`entities.entityWorld.PollsEntityVars`); read once, the exit stayed shut. Its #1625 (the entrance) comes from its
maker's body variable, which 0x1571 does not sync: the clients follow the server's state.
A teleport (any statescript teleport, `mover.HoldAt`) raises the body's break counter (movement state +12) in its records,
the other clients' and its owner's, read as the client's sign that the place is discontinuous (`world.Movement.Break`):
INFERRED from the field's reading; no run has shown a client restart a body's history on it, and the 0x1647 action
STUStatescriptActionBlockRewinding that raises the client's snap time (pos12, after the teleport) runs only on a client that runs 0x1647 itself.
The teleport's effects (0x15F5 st10, STUStatescriptStateForEachTarget, read as following m_doByProxyPlug once for each of its targets: INFERRED
from its 18 uses) run on the server; the remote actions of an instance another entity's graph launched on a body go to
its owner's client too (`runtime.Component.launchedByOther`), as its client cannot predict them. A client runs such an
action only on an instance it has: the entrance's search stopped 0x15F5 in the tick she was teleported out of it, and
every frame dropped the effects; an instance that is ending itself (a state on whose finish a StopScript follows: 0x15F5
st9, 0.5 s) is now left to end when its target leaves (`nodes.endingItself`). Not shown by a run: that the clients play
them (their place is 0x15F5's #10534 and #431, synced variables the frame of the effects carries).
The pads' definitions (0x26F2, 0x272D) have a character mover, the only made entities here that do: one is made on
the floor below its place (`entities.Config.Ground`, `match.madeGround`, within 50 m), as it falls there. The entrance
placed in a jump (0x1571 pos70 at her feet, allowed once a ray finds ground within 2 m under them, pos79) stood in the
air; the exit's 0.05 m lift (pos3) goes with it. INFERRED: the client's copy falls there rather than appearing on the
floor (its fall is not sent), and how far a mover falls before the client gives up is not read.
## gap-biotic-kit
Moira's kit (graphs 0F76, 10B3/10B4, 10E4 with 10FF/1100 and 1101/1102, 0F7C, 1007) runs from her graphs; the server
pieces it needed are generic and each rests on a reading the client did not confirm:
- A volley's hit definition's byte flags m_modifyHealthEnemies (clear: its projectile goes through the bodies it meets and strikes
  none) and m_collideWithAllies (set, with a healing package: it heals each ally it passes, once) are read from the data alone
  (combat.HitDef: the healing spray 0F76 n19, the healing grenade 1932 n58 and the orbs 10E4 n20 and n21); the client's
  projectile code that tests them (hit definition) is not read. The grenade's direct heal and the thrown
  turret 16C5 n3, the other clear m_modifyHealthEnemies, follow the same rule untested.
- A bounce whose physics (STUStatescriptWeaponProjectileRicochet) writes no restitution keeps the part into the surface whole, and with
  m_allowFloorRicochets set the part along it whole (combat.motionOf); a projectile no gravity pulls does not come to rest on the
  ground. Only the orbs write neither share; the readings follow the live game's orb, which comes back off walls and
  floors, not the client's bounce code. The orb's sphere against the map is a ray (it writes no m_collisionExpandDist_Environment); the client's
  sphere for it is not read.
- STUStatescriptStateModifyProjectile scales its entity's projectile by m_movementScale while it is on (an orb's 0.275 with targets in range): the
  client's begin and end write the projectile component's; how its step reads (the
  distance, not the velocity a turn carries) is INFERRED.
- A ModifyHealth that is no rate but names a period (m_overTimeSeconds) gives its amount spread over the period
  (nodes.modifyHealthState): the spray's heal over time (10B3 st4, 35 over 2 s) and, untested, Ana's dart (0B95, 0.5 s).
- The source of a heal or a damage (the package's m_sourceProjectile, an orb) is told what it gave with the healer's and the
  shooter's messages (match.tellSource), which spend the orb's pool (300 healing, 200 damage); INFERRED from the orbs'
  graphs.
- A body that holds a PhaseOut state (Fade, Wraith Form, Recall, Shadow Step, Translocate, Cryo-Freeze, Thaw) is no enemy
  combat hits (combat/status.go, above); the engine's own test of it is not read, and the searches of the graphs still
  read IsPhased (#530e).
- The beam's energy (#87, synced) rises 3 for each "damage dealt" with the tag 0x3BF (0F76 n48: 3 x the update's seconds,
  STUConfigVarGetCommandFrameDuration = the update's milliseconds x 0.001, evaluator, / 0.016). A ModifyHealth rate's hits are told
  once each damage tick of 0.2 s (combat.damageTick: the message and the hit marker; its health still goes each frame), so
  the beam refills 15 a second; told each frame it refilled about 190. The tick is INFERRED (the client's ModifyHealth
  state is the base class, the cadence is the server's): from the beam's own 0.2 s reckoning of its time and energy. It
  applies to every rate (Winston's Tesla Cannon's hit markers, the orbs' auras, a turret's beam). A live recording of
  the meter while beaming, and of a beam's damage numbers, settles the tick.
- Fade: her client begins it only when the server's frame finishes its timed stage (0F7C st1), a round trip after the
  server, so she is corrected (heroes "walked"): her client is put on the server's path through each fade, which may show
  as a pull at its start under latency. Not measured: whether the client's replay of a correction takes the fade's mods for
  the replayed frames (if not, the records correct her every frame of the fade); the mover's own Fade (speed +2.5, jump
  speed +6, character collision off) and her not solid to others (STUStatescriptStateInvisible m_hideModel) are read from the data, not a
  recording. A client and server recording of a fade (forward held, one with a jump in it, one through another player)
  with the owner's predicted states per command frame and the server's records settles both.
## gap-echo-duplicate
Kind: a part of a kit not shown by a run (local/METHOD.md 4). Echo's Duplicate (19EB) makes the copy (match/duplicate.go):
its create of the target's hero body (n205; STUConfigVarGetEntityDefinition and STUConfigVarGetEntityHero answered by driver.BodyWorld.Identity) gives her
player a new body of the target's hero where she stood, with that hero's graphs, weapons and kit and 1544 launched as n155
gives it (its cast lock, its fast charge #342), the controller moved to it. Her own body is kept as the client's graphs
keep it: not destroyed, out of combat, its statescript running on her commands with none of her input, its frames to every
client's observer, her own too (a ghost), so 19EB goes on: its countdown (#215), the controller's HUD of 25B5 (its message 11CC), its
outro, and its poll of the copy (n14 to n13). The copy ends when 19EB ends its create state (n41's abort, a tenth after the
recovery's second that follows the countdown, or after it sees the copy depleted: #33688 and message 0x11, which the server
gives a copy whose health ran out, as the engine does to a spent body), and she is in her own body again where the copy
stood, with her health, cooldowns and ultimate state as she left them, the copy destroyed for every client and her client
given one record of her place. TestEchosDuplicateMakesHerTheEnemyHeroAndGivesHerBack, TestEchosDuplicateEndsWhenTheCopyDies. Back in her body she is drawn
again: the copy's id leaves her graphs' known entities and the create's variable (#38) is cleared, so 19EB n19 (the copy
valid) ends the hiding n11 (STUStatescriptStateInvisible); with the id still known and #38 unchanged, and no body world polling an
entity's validity, she came back invisible on every client (live, 2026-10-18). TestEchoIsVisibleAgainAfterDuplicate. While she plays the copy her client is an observer of her kept body as the others are
(observers.Adopt, from a full frame, its Play effects as RM items) and the body is not predicted: her client runs nothing
of it then, and round 5's owner frames with RM items still showed nothing of 19EB on her screen (live, 2026-10-18); back
in it the watch ends and it is predicted again. TestHerClientObservesHerKeptBody. Its statescript gets none of her
buttons: 19EB reads none while the copy is on, and with them the copy's Shift also ran her Flight on the hidden body,
which moved it and desynced (live, 2026-10-18). TestTheCopysButtonsDoNotRunHerOwnKit. Her client takes a chunk of an
entity only when it ends past the highest it applied of that entity, whichever stream it came in (the entity's receiver
compared at and raised at: MEASURED in the client), so the watch numbers its chunks on
from the body's owner stream, and back in the body the owner stream begins again from a full frame past the watch's
(BodyScript.Restart). Round 6 numbered the watch from 1, under the owner stream's hundreds, and her client dropped every
chunk of it: none of 19EB reached her screen (live, 2026-10-18). On her client the copy's effects all hang on those chunks
(the graphs' flags): n73 (32B9, remote 16) and n193 (33FE, remote 41) are the kept body's RM items, 1544 plays neither;
the copy's countdown HUD is client-only (19EB entry n67, st41 on #38, st42 sending AA9 to the body her player possesses,
1544 entry n23, st18, presenter st17) and needs #38 in the kept 19EB's variables; n146's 11CC (remote 28) is an RM item.
Every way out of a copy undoes the watch, gives her own hero and ultimate back to the next body and removes the kept body
(dropDuplicate: a pick, a respawn, a round's return, a leave); a copy killed outright (a kill volume) waits for the
respawn. TestEveryWayOutOfACopyLeavesNothingBehind. Her client applies an H = 0 frame of a body it controlled before:
the receiver is the Statescript component's, and the frame loop applies every accepted chunk
a remote one on an entity in owner mode first turning it to remote mode (with 0: the
flag cleared, each instance's prediction reset), an owner one turning it back (MEASURED in the client; what the
mode change keeps of a client-only state is not read). On her client the copy's countdown HUD runs from the kept 19EB's
client-only st41/st42 (AA9 to the pawn of #9737, STUConfigVarGetEntityCurrentPossessable: the body her player possesses, the copy) into 1544 st18
and st17, all from values the frames carry (#38, #9737 her player's entity by STUConfigVarGetPrimaryPossessorEntity), so nothing of it is the
server's to send; n73 and n193 are RM items. While she plays the copy every client that has the kept body, hers too,
gets its record where the copy is (keptMovements: 19EB st88, STUStatescriptStateForwardModifyHealth, links the two and the clients hold it there),
so she comes back where the copy stood with no slide (live, 2026-10-18: the return "a bit weird").
TestHerKeptBodyGoesWithTheCopy. The return keeps the graph's order (measured on the bench against 19EB): at the
countdown's end (st31) the outro (st47, its animation st48) and the recovery (st36: 33FE, 322F) begin and #536 is
cleared, st10 begins, its st27 aborts the create 0.1 s later and the copy goes with the controller back to her, and the
hiding (st9) ends the next tick. The client recording of 2026-10-19 (recorder8) shows her client keeps them: at the
copy's create (frame 3180) her kept body leaves owner mode, its 19EB stays with st41/st42 on, #38 the copy, and the
copy's 1544 holds st17/st18 with AA9's #215 counting down. What it did not show was 25B5's presenter: 25B5 ran on her
body (STUConfigVarGetEntityController was an identity on the server, so ControllerEntity, #29180, was her body), where its st0 (the player of
the local possessed body is its own entity) is false: #699 0 from frame 2379, st1 never on through four 11CC (frames
3162, 4179, 4706, 5722). STUConfigVarGetEntityController is now the player of the context's own body (STUConfigVarGetPrimaryPossessorEntity's answer), and a graph
whose every node is the client's launched on a player's entity is held in the player's own component (launchTarget) and
sent in its controller frame, so 25B5 runs on her player's entity as ControllerEntity names it and 11CC goes there.
TestHerDuplicateScreenRunsOnHerPlayersEntity. At her return her client took the body it was given control of from the
body's create state for one frame, her spawn point, before the next frame's record (F 4184 and 5728: the camera went
there and snapped back): her mover goes on from the copy's stepped states (mover.Continue), settles on her newest command
at the return, and the controller's move back with the copy's destroy waits for the frame that record can go in
(handBack, sendHandBack). The record her client takes is of a frame at or after the one it took control in: round 10's,
of the newest frame the packet's could carry (one before), was not taken, and she stayed at the create state under the
floor (client recording 2026-10-19 15:14, F 4699 on). Round 9's, made by hand from the kept mover, carried her cast's
input fields and a frame past the packet's (log 14:42:47: "a state of frame 6754 cannot go in packet frame 6753"), and
her client held her at the return spot whenever she stood (14:41, F 6876 to 6918, the stall notes from command 6766).
TestHerReturnHandsHerBodyBackWhereSheIs. The move back waits for that frame, which leads the server's by the link's delay, with a second's cap (handBackWait):
0.1 s was shorter than the delay on a hosted server, the move went alone and she was at her spawn point for a frame
(live, 2026-10-19); each move back is logged with the frames it waited, a warning when the cap sent it without its record.
TestHerReturnOnAHostedServerStillGoesWithItsRecord. Her targeting HUD (the enemy the ultimate will copy) is her client's: 19EB st17 (she is the
local body, PrimaryAction would stack, #156 at PowerMax, not Recovering), st53, the target search st19/st97 and the
presenters st54/st98, all client-only, under st101 (remote 47) under st20, a switch on her health pool 0 (STUConfigVarGetEntityHealth) above
0 (n24). The server answered the pool for no graph of Echo's, so st101 stayed off and none of the chain ran on her client
(client recording 2026-10-19 15:44: 19EB never held 17 to 20, 53, 54, 97, 98 or 101); the pool is answered for 19EB now
(specs.json natives). TestHerDuplicateTargetingRunsWhileSheLives. Not shown: that 32B9, 33FE and 11CC's 3230 play on her
screen (a recording with the effect hooks on, E rows, shows them).
Her client takes a record of the body it takes control of only when the record is of the frame it took control in or a
later one, and seeds the body from its ring A otherwise, which holds only the body's create state (tick 0xFFFFFFFE) at its
spawn point: at the first return of the client recording of 2026-10-20 00:30 the record went with the move back (log
00:32:01, "with its record after 1 frames"), her client was past its frame, seeded A0000101 from (54.57, 1, 42.15) (P 5710
ring A; F 6704 at 54.56 0.62 42.15, flags without the world frame's) and fell under the floor with no record after it (F
6704 to 6860, y -19.8); at the second the record was of its frame (F 9270 twice, the second the record's, flags) and she went on from the copy. Records of her newest commands now follow the move back for returnRecordsFor
(followHandBack), so one of a frame past the one her client took control in comes within the link's delay; the move back's
log line names the settle frame and her newest command. PROVEN: the seed (P rows) and the two records' outcomes; INFERRED:
the frame rule (it fits both returns and rounds 8 and 10). Not shown live: whether the frame or two before the next record
still shows her spawn point. TestHerReturnHandsHerBodyBackWhereSheIs, TestHerReturnOnAHostedServerStillGoesWithItsRecord.
Her Flight (1BB6) parted from her client in every recording with a press (rec9 2469, 5109;
rec10 2792, 4921; rec16 4524; rec11, rec13 and rec15 have none), and no round changed the mover (rounds 4 to 17 and #70
leave freeflight.go, velocity.go and mods.go as round 3 had them): her commands replayed on the bench from her velocity at
each press ended 0.7 to 2.3 m from her client. Two causes, each measured against her client's speeds: the free flight's
friction took its part per speed with her own run speed, 5.5, where her client takes the flight's component's, 8 (1BB6
st6; 1.32 m/s a frame off the dash at 39.25 where hers lost 1.74, (39.25 - 9) * 0.35 * 8 + 3 * 8 = 108.7 a second); and
the cap (st24's mod 32, the OpMinimum of #28952 that st25 chases from 30 to 8 in 0.1 s) acted with the chase's value of
the statescript's last frame, where her client's is that of the frame before (20.98 and 17.46 at 4537 and 4538, the
server's 17.46 and 13.94), so the server braked the dash a frame early. With both (mover.ownRun, Mod.next) the replays
of 2469 and 2792 end within 0.12 m of her client; 5109, 4921 and 4524 within 0.6, 0.5 and 1.0 m, each from one frame
where her client ran two command steps on one statescript frame and kept the cap's value of the frame before (4539:
17.46 kept, no brake at 16.70), which the server, stepping the statescript every command, does not. PROVEN: the friction
(her speeds to 0.01 for 13 frames); INFERRED: the cap's frame (it fits all five presses, the client is not read).
TestEchosFlightBrakesTheDashWithItsCap. LIVE 2026-11-15 (autotest, FrameRateCap 400): every frame that tells the two apart had her client at the chase's value of three statescript frames back (Echo_ability1 5 of 5 runs, 14.94 unbraked at the cap's last frame; an air dash 18.53 and 16.70 unbraked at its last two), so a held state operation now acts with the value of two script frames before the one before its tick (mover.pushLag); the 21:46 recording's 4537 and 4538 stay at two frames back, which the server no longer matches. INFERRED: a phase between her client's statescript clock and its command frames that the server does not see; not yet verified in client runs. TestEchosFlightCapActsAsHerLiveClient. The client recording of 2026-10-20 00:30 (the build with both) replays the same:
the press 6885 to her speeds within 0.01 m/s for 9 frames (3959 from a start 0.4 m/s off hers), both 0.7 m off after 1.2
s, the rest from frames her client kept the
cap's value two statescript frames back (26.11 unbraked at the cap's third frame, 20.06 at its fifth); the press 8054 of
the recording of 01:18 ends 0.6 m off for the same. Echo was never corrected (no correction in specs.json): nothing pulled
her client back, and the others saw the server's body. She is corrected now ("always", as the heroes whose movement the
mover follows): her body's state goes to her client each frame, and the frames her client kept an older cap value are
pulled back to the server's. TestEchoIsCorrectedEveryFrame. A record of the body she is handed back waits for the
controller's move back (match.RemoteMovements).
While she plays the copy her kept body stood at her spawn point on her own screen (live, 2026-10-20 01:18): her client's
ring A of it held its create state only (P 4634 to 5637, tick 0xFFFFFFFE) though the server sent its records where the
copy is (keptMovements), and 19EB st9 (the hiding) was on in her client's frames of it; the other clients have it there
and hidden. A break of the kept body's history (its mover's Break, sent in keptMovements) changed nothing (client
recording 2026-10-20 01:54: P 6371 to 7373, ring A still the create's only). Her body's create put its state one frame
back from 0xFFFFFFFF (world.CreateOptions' default), tick 0xFFFFFFFE in every recording of her body, where a remote body's
create puts it at the tick (placedCreate: "every later record is newer"): no record of her body was ever newer than its
create, so its ring A never took one, and once her client stopped controlling it, it drew it from that ring, at the
create's place. Her body's create is now at the tick (ownBodyCreate), as a remote body's; the transcripts' frame totals
and chains changed with its bytes, nothing else (golden_*.txt, vibration_hold_lines.tsv). TestHerBodysCreateStateIsAtItsTick.
PROVEN: the create's tick (P rows) and the rule (placedCreate's measured note); INFERRED: that her client then takes her
kept body's records and draws it with the copy, hidden as on the others; not shown live. Every own body's create is
stamped so now (spawn, respawn, pick, the copy). With it her kept body went with the copy on her client, and filled her view:
Echo's wing across the copy's arms (live, 2026-10-20 02:27, Duplicating Symmetra), though 19EB st9 (STUStatescriptStateInvisible, m_firstPersonInvisible
and m_thirdPersonInvisible set) was on in her client's frames of it. In the data m_firstPersonInvisible is set on the hides of bodies no one plays
(19EB n11, a sticky bomb's 22B8 n1, which her client hides) and clear on a hero's hides of its own body (Fade 0F7C n32,
Recall 001A n2, the stealth 0C9B n85). The state's client code (round 22, MEASURED in the dump): its runtime object
(factory, dispatch tables) calls UpdateHide from its begin, end and value change; that reads
the node's fields (m_detectionRadius, -1 when the node has none;!m_firstPersonInvisible;!m_thirdPersonInvisible),
asks for ticks only with a fade of 0 or more, then runs every hiding state of the entity
(third-person visible &=!m_thirdPersonInvisible, not solid |= m_hideModel) and sets the model's visibility from it
. 19EB n11 has no fade, so her client hides the body once, at the state's begin, and never again until a
value or the end; a sticky bomb's 22B8 n1 (fade 0) hides it every frame. The kept body's records are at the copy for
every client (the 50 m keptBelow workaround is gone). Her client still draws it, and the hide never takes there: in the
two-client recording of 2026-10-20 13:19 (recorder23) the observer's client set the model's hiding bits (component 1
0x8000 and bit 45, which the visibility setter sets) at the copy's start, frame 4198, and held them
to the return, 5205, while her client cleared them at 4198 (her body from first person to third) and never set them,
through four begins of st9 (4208, 4238,...; and 2678 to 2859 in the 13:13 recording); the state rows (c47+19EB09,
119EB09, 219EB09: on, its context the instance, fade -1, both hides set, no spared entity, the same flags) are the same on
both clients. So it is not a show after the hide, and neither a later begin (round 22's 10-frame hold) nor a begin again
(round 23's every 30 frames) changed it: both are gone. MEASURED in the client: the setter's other callers (the
"firstPerson.ModelGuid" component's tick and view function) AND the hiding states in
as the hide does; both walk the hiding states of the entity's Statescript component (its
lists by class), which a state enters at its begin only when its instance's
flag 0x400 is clear ([inst] bit 10); 0x400 marks an instance whose states the client predicts: set
when the instance is made while its component predicts ([inner]) and for the instances made by a frame
(flag 8) at each prediction's start, cleared at its end for those, by the instance's
confirmation and by the component's reset (asked through). But
0x400 was clear on both clients (two-client recording 2026-10-20 15:13, recorder24's c47+319EB09 of A0000101:
on hers, on the observer's, the list of hiding states there on both): the one difference is 0x40000, which the
client sets on an instance whose entity has component 29 (the entity's mask), or whose
entity's component 43 names one that has it; a parented instance made by a frame takes its parent's. Her body, made by
her own body's create, lacks components 29, 44, 45, 84, 85 and 137, which a body made by another player's create
(PlayerPath) has (both recordings' D mask rows: AC8889740001A 888A000304095100 4000 for an own body, AF888B740001A
888A000304395100 4200 for another's); where the client reads 0x40000 for the hide was not found. So her client loses her
body with the copy's create and gets it a frame later as another player's body (remoteKept: placedCreate, its frames an
observer's from the create's arrival, numbered on past her owner chunks), as the other clients have it; back from the
copy it loses that one and gets her own body's create, with her state where the copy stood, ahead of the controller's move
back in its frame (sendHandBack), its owner frames held for that create (BodyScript.AwaitCreate) and its records after it
(the round 19 to 24 records of the body before the move back, restoreRecords, are gone with the body they placed).
TestEchosDuplicateMakesHerTheEnemyHeroAndGivesHerBack, TestHerClientObservesHerKeptBody,
TestBackFromACopySheWalksAndHerRecordsFollow, TestHerReturnHandsHerBodyBackWhereSheIs. INFERRED: that the hide takes on
the body so made, as on the observer's, and that the return off an own create is as clean as the copy's own start; NOT
shown live. The possession's primary entity (c44+D0) is the copy with control and view (client recordings round 18 to
21), so the body is not kept drawn as her primary.
The body word's concealment bits do not hide it: the test that reads them (comp 25's word, as the
word of component 26) takes bit 8 and bit 9 (with neither it answers false at once; bit 9
skips its ally branch; bit 8 with the ally test and the caller's flag set sets that flag), and has two callers: a wrapper that answers it as is (the condition STUConfigVarIsEntityInvisible) and
which goes on only with the flag (and its own word's bit 4) set. Nothing there draws or hides a model. Sombra's
stealth hid her from the enemies' screens with bit 8 because her graph asks the condition itself, in client-only states
(0C9B n10 and n120, which drive her look, and #7982, which n85's hide reads); 19EB asks it only in its target searches
(n19, n21, n96, n97, n191: a concealed body is no target), and its hide n11 reads no such value. MEASURED in the client's
code and the data; the hide is the state's (above).
Still open: her client takes a training bot for a target (19EB st19/st21's filter: not #11264, not in DisabledHeroes, not
IsClone #28985, the kind 0x40000 a bot's filter word carries here, BodyKind) and runs the whole ultimate on its own, while
the server makes no copy of a body that is no hero's (client recording 2026-10-19 14:41: #536 C0001017 at 4480, st31 to
st47 with no copy, no "duplicates" in the log); whether a training bot is a target on retail is not known. 1544's parameter 0x8A3 is a zero velocity; the copy wears her own
skin of that hero; the node classes STUStatescriptActionUXAddCombatLog and STUStatescriptActionInstanceEvent have no model, and STUConfigVarGetEntitySlot, STUConfigVarGetPlayerAtSlot and
STUConfigVarIsHeroPlayable answer null; whether retail gives her back when the copy is killed outright is not known. Round 2's
hero switch destroyed her body and with it 19EB, so the HUD and the return never reached her client live (2026-10-18).
## gap-projectile-fuse
At the blast the copies are destroyed, each destroy holding an alive state at the stuck place with a release count of
one (projectiles.Detonated, ReleaseAt), from which the client's destructor plays the explosion it has not played
(the copy's held explosions, then one more at the state's place while the count is ahead; the impacts are
's, the +88 count, held hits played or, for a finished state far from them, dropped). Round 2 destroyed them at
the blast with a finished state and showed the bombs stuck for the fuse with no explosion; round 3 sent the release on
its own, stamped ReleaseAhead frames on, and destroyed them a second later, and live no bomb showed at all (2026-10-18),
cause not found. TestADetonatedProjectileIsDestroyedWithItsRelease. A recording that settles it: one Sticky Bombs volley
at an enemy player 8 m off, on the shooter's client and the victim's, with the server's log; per bomb id (the lease id
0xA01xxxxx on the shooter, the SeenFirst 0xA00Cxxxx copy on the victim): every datagram's entity block for that id
(create, ch2 projectile states with their frame and baseline and the decoded record: alive or finished bit, position,
+88, +176 struck list, +256 count; destroy), the client's own frame counter when each arrived, and the client copy's
flight state over those frames (held events count with their types, played impacts, played
explosions, its and its 22B8 statescript states 1, 2 and 4, and when its D3F71FCF begins).
Live, 2026-10-19 (screenshot of a volley stuck on a training bot): one small bomb shows at the bot's base and none where
they hit, while they still deal damage. The server's stuck places are where the shots meet the bot, at their height
(a ray at 0.8 to 2.2 m meets the bot's box at that height: measured on the bench), and every bomb of a volley fired at a
still aim sticks at the same place (one trace along the aim; the volley 1C36 st0 names no spread). On the client a copy
that did not find the body itself takes a listed body's hit from the state (FlightState_ReleaseEntityHits, and
its hit: the state's place plus an offset the entity's own call gives), and 22B8 draws the stuck bomb from its
landing (05D4, ParentEntity #1359: st1's 31EA when STUConfigVarIsEntityViewedFirstPerson of it holds, else st4's 3263 at bone 0x7D of
STUConfigVarGetLocalPlayer1PEntity). A copy compares a state's frame with its flight state's: an earlier one is kept at
 and only runs the releases, one of that frame is merged into a
copy of it, a later one becomes its flight state (MEASURED in the client). Her copies met the bot
themselves and rode it, local to it, until the server's stuck state came; stamped at the tick (round 14: bomb A0100BCB, local
at 3030 and 3031, the world's at 3032, client recording 2026-10-19 21:46) or a frame before it (round 15: bomb A01010A5,
local at 4279 and 4280, its held hit released and the world's at 4281, client recording 2026-10-20 00:30) the state was later
than the flight state and took the bomb off the bot to the server's place in the world. The flight state is the create's,
of the frame the bomb fired in (INFERRED from both rounds: a copy's frame does not run on with its flight), so the owner's
stuck states are now of the frame before the shot's. And each bomb but the sixth was confirmed with the sixth's id too: the
volley's state reports every shot, and the sixth's report frame gave its lease id to every shot before it (log 00:32:46,
"confirmed as A010253F A010254F" and three more), so the sixth bomb took the first's stuck state in flight (A01010B5 from
41.43 to the bot at 4281, two frames after its create) and went with the first's blast (X 4340 with A01010A1); a report's
frame now goes to no shot before a later shot of it (Projectiles.laterShot), and Hanzo's arrows lost the same doubles
(golden_hero_fights.txt). TestAStuckProjectileTellsEveryCopy, TestEchosStickyBombsAreEachConfirmedOnce. Not shown: why no
bomb shows on her screen. Every bomb's transform reached the bot and stayed until its blast (A01010A9, AD, B1 at 46.5 3.6
10.9 from 4282 to 4348..4355), so they are there; what draws them is 22B8's: the landing 05D4 hides the bomb (st0) and its
client-only st2 shows 31EA on it (st1, #1359 valid) or 3263 at bone 0x7D of STUConfigVarGetLocalPlayer1PEntity (st4, #1359 not), and the
recorder reads no state of a bomb's 22B8 (no Q or W rows: its script component is not read) and no effect (E rows off).
The client recording of 2026-10-20 01:18 (recorder18) read them: every bomb of her volleys holds 22B8 as instance 1 (17
states, Statescript dispatch tables of this build) from its create, and no state of it began, through the landing and the fuse
to the blast (no Q row; #1359 never set): no landing reached her copies, they did not send themselves one when they met
the bot (K: each held its own hit), and the bomb went from her screen where it stuck. The engine sends the landing
(05D4) to a projectile entity's graphs; for a thrown beacon the server runs them on a made entity under its id. Each of
her copies of a stuck bomb is now a made entity under its id that runs 2CBA's graphs, gets 05D4 with the body it stuck
on (#1359) and goes to her client as an observer's frames (combat.ProjectileLander, match.ProjectileStuck): st0, st5 and
st15 on, over the client-only st2 with st1's 31EA or st4's 3263; it goes with the projectile. The other clients' copies
(the server's shot records) get none of it. TestEchosStuckBombsTakeTheirLandingOnHerClient (instance 1, as on her
client). INFERRED: that her client takes an observer's frames for a copy of its own and runs 22B8's client-only states
from them; not shown live.
## gap-lease-per-frame
Kind: a reading of the client not shown by a run (local/METHOD.md 4). A predicted volley of several projectiles a shot
(19E5 st3, and D9E's three) is leased that many ids a frame (component 90's perFrame; the client's allocator
 keeps the frame's ids left and gives none past them, so with one a frame Tri-Shot showed one projectile
on her screen), its windows LeaseSpan over that count frames so the ids fit the body's span; each projectile is a Shot
by its index, confirmed by its own id, and the other clients get one shot record naming an entity of each.
TestEchosTriShotIsThreeProjectilesOnTheClients, TestARingVolleyIsOneShotRecordOfEveryProjectile. A run of the game has
not shown it.
## gap-track-ray
Kind: an inferred reading (local/METHOD.md 4). The TrackRay state (STUStatescriptStateTrackRay, 32 graphs) writes only the
entity its line meets, m_out_Entity of its m_target: of the candidates its filter takes, the nearest along a line from its
start (the eye) along its direction for its length, against their capsules grown by its m_collisionExpandDist, with no map between
(query.Ray). Its other outputs (where the line ended, whether it met the map, its normal) and the flags m_useInstigatorTeamColor,
m_allowRollforthToUseCachedResults, m_rewindTargetsIfPlayerControlled, m_forceOutputPointToRayCenterLine and m_trackAttemptedShot are not read, and the client's tick (dispatch tables, slot 0x1B8)
was not followed; its codec sends nothing, so only the server's own uses of the entity depend on it (1FBD n22's damage).
TestEchosFocusingBeamBurnsFiftyASecond.
## gap-ring-muzzle-jitter
Kind: a random draw the server cannot share (local/METHOD.md 4). A ring muzzle (STUStatescriptWeaponVolleyLaunchShotgun) of more than one projectile
lays them as the client's model does without its random parts: the second turn of up to m_jitter degrees and
the random turn of the ring a negative m_overrideRotationInDegrees asks for (combat.ringed). Tri-Shot (19E5, no jitter, turn 0) is exact by
the model; the shotguns' projectile volleys among the users differ by their jitter, and a single projectile keeps the aim.
TestARingMuzzleLaysItsProjectilesRoundTheAim.
## gap-axis-facts
Kind: an inferred reading (local/METHOD.md 4). STUConfigVarGetEntityForwardVector and STUConfigVarGetEntityLeftVector of the body itself answer its level forward
(sin yaw, 0, cos yaw) and left (cos yaw, 0, -sin yaw) axes (driver.BodyWorld.Fact); the forward one as the pose graphs
read it, the left one's sign from 1BB6 n37 (the right throttle times its negation is a dash to the right). They were
null before in every graph but the pose graphs; with them the hero fights golden's Winston leaps on his ability presses
(peak 3.09 m, where the null left him standing) and keeps no target in his Tesla Cannon's reach (0FE reads the left
axis); it moved (golden_hero_fights, golden_hero_movement, vibration_hold_lines.tsv rebuilt). The client's evaluators
(takes a row of the entity's transform) were not followed to the row.

- A body's hit pose (match.entityPose): the last begun StateAnim whose clip is a pose, at the time since it began (by its speed,
  clamped to the clip), with the last begun delta clip added over it, else the base stance. DATA: a clip whose header word has bit 2
  holds offsets (277 of the 2,402 clips of the 32 heroes' sets, among them the idle fidget of 19 of 21 heroes, graph 0x2C5 n51);
  read as a pose it put the crit at 0.05-0.6 m for as long as it played. HYPOTHESIS: the composer (past its first block) is complex, so the sum, the time and no blending in or out are inferred; a hard point is still in the
  clip's first frame, and a base stance has no time (no walk cycle in the hit volumes). A crouched body keeps its crouched volumes.
  Since 2026-11-15 (DECISIONS D48) a player's body's records carry its biped block (world.BipedPose: the stride phase in bytes 107
  and 108 of the animation state, /), and its hit volumes are posed at that phase as the record
  carries it (match.recordStride, arena.BodyVolumes; stride_hit_volumes_test.go). LIVE before (runs 20261115-050731, -051638,
  -052401): with no block the client's hit-test capsules held the walk loop's first frame. LIVE after (run 20261115-112716
  w0_soldier, a strafing Soldier bot): his leg capsules cycle with the walk (capsule 6 from -0.57 to +0.39 m along z over the
  shots), every client hit lies within 1.2 cm of the server's posed volumes, and the unreg rows (Soldier, Cassidy, Widowmaker,
  Roadhog on that bot) have no unregistered hit. Not modelled: the updater's turn spring, parameters 0xB6 and 0x5DA and the
   blend go as the reset (the server poses with them so too); training bots (bots.Bot) send no block and stay at the first
  frame on both sides. NOT CHECKED: that the drawn skeleton does not snap (b0 is clear, so the drawn updater takes only the
  sub-state's from the record, INFERRED), and whether the retail owner's own records carried the block.
  CODE (static, static analysis): the rewind re-poses each body from the two movement records around its time (caches a pose per record tick, decodes the block). LIVE (run 20261115-060945, Hand
  Cannon): a pellet's shape lists follow the drawn walk; their path is unchanged. CODE: no test skips the re-pose. The
  projectile sweep opens no rewind scope: the scope calls and have no caller in
  (hitscan opens one through), so a flight meets the bodies as the physics world holds them (`combat/rockets.go`
  shownTo). LIVE 2026-11-19 (Hand Cannon at a Roadhog bot walking at the shooter): 66 server pellet hits, all in client hit
  windows, none on one side only. The threaded-batch test is not called for these pellets.

## gap-beam-updates

Kind: a hypothesis (the class is server-only). A lasting ModifyHealth state (m_loopModification) with an update rate that a
TrackTargets state begins in its own subgraph, with that tracker's m_out_Targets as its m_healthPoolOwner, gives its first
update when it begins and then one per update, and nothing at its end (`nodes.modifyHealthState` `scanned`, `Tick`,
`endOfLasting`). Any other lasting state gives its first update one update after its begin; at its end it gives its part
update where m_finishStateAfterModification is set, else only the whole update that falls due in its end frame. DATA: of the
54 lasting states with a nonzero rate (static analysis instances), 8 sit in their tracker so: Winston's beam 0xFE n37 (in n25, #468;
rate 2, 0.1 s), 0x44 n79, 0xA7 n2, 0x1C9 n38, 0x65E n4, 0x1007 n27 and n29, 0x2B72 n7. Moira's beam 0F76 n50/n51 begins in a
BooleanSwitch (n227, n75), Echo's Focusing Beam 0x1FBD n22 in a Stack (n106), the healing orb 1102 n0 and the health pack
0x79 n0 in no state. Before, every lasting state gave its first update one update after the begin and the end paid the part
update: Winston's first damage came 0.1 s after the press, and each release was one more small hit and one more hit sound
(0x1C7 n120) a few ticks after the last. Given at the begin for every lasting state, Moira's beam took 60 in a second for its
50 (#11984), Echo's beam 51.3 for 42.5 and the orb healed 66.6 a second for 65; with no end payment for every lasting state,
the orb gave a bot it passed one payout fewer and the heal 0xC8E n35 (400 a second) lost the update of its end frame.
static analysis: the class has no dispatch tables and no native read of m_updateRate or m_loopModification; its rate enum
STUStatescriptModifyHealthUpdateRate has TrackTargets' values (VERY_FAST 0, FAST 1, MEDIUM 2, SLOW 3, VERY_SLOW 4; alternate-platform names),
whose first scan is at its begin. DATA hint: Moira's 0F76 n48 gives 3 energy a "damage dealt", which a paid part update gave
for a tap shorter than an update. A one-shot over its period (Ana's dart, the Repair Pack) keeps its first update at its begin
and its end payment. NOT CHECKED in game. Refuted by a retail Winston beam whose first damage comes an update after the press
or that hits at its release, or a retail Moira beam whose first damage comes at its lock. Tests: `match/beamend_test.go`,
`match/moira_main_test.go`, `match/echo_main_test.go`, `match/moira_orb_viewers_test.go`.

## gap-hit-scale

Kind: a hypothesis from data (the message is server-only; no retail recording). "Damage dealt" (0012.025) carries in 0x724
the scale the damage modifiers put on the hit: the dealer's damage dealt and the target's damage taken (`combat.damage`,
`scaleHits`, `paramHitScale`). Graph 0x1C7 picks its hit sound's variant from it: above 1 the amplified pair (0x2891 crit,
0x2893 body), 0 the pair of a hit that dealt nothing (0x2892, 0x2894), else the usual pair (0x183B, 0x206). DATA for 0:
0x1C7's entry n155 (message 0x11A4: victim, tags, critical, no amount) sets the amount and #2101 to 0 before the same
path, and Sigma's Kinetic Grasp (1D02 n85) plays 0x2894 to the shooter whose projectile it took. Before, 0x724 was always
1. A damaging hit that an invincible state refuses tells the shooter 0x11A4 (`combat.tellHitInvincible`,
`guidname.MessageHitInvincible`, an owner message): 0x1C7 plays the no-damage sound for it only on a victim whose global
#28981 is set, which only StateStacks under a StateInvincible set (the training bots' DD0 n34 and 2535 n45, BD8 n46; graph
scan 2026-11-22), so a hero held invincible stays silent. HYPOTHESIS that the engine sends it for every refused hit and for
none other (a phased or sheltered target, a hit a modifier takes to 0). NOT CHECKED: that above 1 is a boosted or amplified
hit (Mercy's boost, Nano Boost, Discord Orb), and whether the ruleset's damage scale (`Config.Scale`, left out) counts.
Refuted by a retail recording of a boosted hit with the usual sound, or of a silent hit on an invincible training bot.
Test: `match/hitscale_test.go`.

## gap-pellet-dealt

Kind: a hypothesis from a server bench (no retail recording, no client code read). The direct hits and blasts of one shot's
projectiles on one body are told to the shooter's statescript as one "damage dealt" (message 0012.025), summed, with the
tags of all, once no projectile of the shot flies or 6 ticks (0.1 s) after the first hit, and before an "Eliminated" of that
body (`combat.tellDealt`, `sendHeldDealt`, `pelletTicks`). A hitscan shot's pellets were dealt once per target already
(`combat.strike`). Before, each hit told one, and graph 0x1C7 played its hit sound (n120) once per hit: bench 2026-11-22, 5
Hand Cannon shots at a body 8 m off played it 55 times, Roadhog's Scrap Gun 55, Reaper's hitscan shotgun 5, and each
Hypersphere twice in one tick (direct 25, implosion 30; Pharah's and Junkrat's direct and blast the same). A hint against it:
Sigma's 187F counts direct hits by a tag only the direct hit carries (n20, 0x6FF), which reads as two events; the union of
tags keeps that count. NOT CHECKED: that the retail server tells one per shot; that the client does not drop a second like
sound in one frame by itself; that 0.1 s holds every pellet of a shot at long range. The damage numbers and the hit marker
are not changed. Refuted by a retail recording with one hit sound per hit. Tests: `match/pelletdealt_test.go`.

## gap-flight-view-delay

Kind: a static reading of the client (static analysis, no live run). A flight the owner's client predicts casts at the other bodies at each step's frame less the view delay of its launch (`Combat.firstHit`, `launchViewBack`). Not ported, each a case that differs from the client:

- A view delay over 250 ms: the client softens the pose (re-sampled at t + (delay - 0.25), within 0.1 m of it, for a body with component 31). The server's rewind has no softening, for hitscan either.
- The rewind's floor (plus unless the 0x7800000 masks share a bit): what raises it is not read. The server's floor is its history's oldest entry.
- A flight in a threaded batch (test on flight and) casts with no rewind on the client, against bodies where it draws them, about the same pose. The server does not tell it apart.
- A blast and a flight a deflector turned are judged at the present. HYPOTHESIS for the turned one (`Combat.reflect`): no client predicts it; the client's turn is not read.

Check in game: at 100 ms or more of ping, fire Hanzo or Pharah at a strafing target and hit it on your screen; the health must fall.

## gap-body-poses

Kind: a port with its tests, no live run. A body stops a player where that player's client poses it, from the records it was sent (`Match.obstaclesFor`, `sawBodyRecord`, after Boi's retribution commit 85981347), and it is shown the velocity of the step it made when blocked (`mover.ShownVelocity`, remote records only: the owner's own record is not given it). Check in game: two clients at 100 ms or more of ping walk into each other and hold; neither may snap back.

## gap-seen-view

What a player's client drew, as the server tests it. A shot, a volley's fields, a target search and a body's push are tested with the
others where the client drew them (`Combat.seen`, `Match.searchView`), also for a pet the player drives and for a made entity
with health that moved or turned, its tilt too (`combat.MadePlacer`; `shiftedHull`, `Target.Turn`). Three limits:
- A made entity's hit volumes stand under its whole rotation as its shapes do (`Match.MadeTargets`). INFERRED: the model holds both; no
  stream at a tilted barrier and no shot at a moving one has been compared with a client.
- A RayCast and a TrackRay that a player's own body runs in his command test the others where his client drew them, as they do a shot
  (`Match.inCommandView`, `driverCollision.RayHitEntities`, `Match.rayEntities`): a body by the shapes its filter tests (`Match.castBodyHit`; a ray with no filter asset by its capsule), and a made entity moved but not turned (`Match.seenMade`). Unit-tested
  (`TestARayInACommandMeetsAMovingBodyWhereItsClientDrewIt`, `TestACastWithHitVolumesFollowsTheVolumesNotTheCapsule`). A bot's and a made entity's own rays test the present. This may be kinder to the caster than retail: see the INFERRED below. MEASURED for the RayCast, on Swift Strike and Chain Hook in the game,
  with a temporary stack scan for the scope's dispatch tables: 0 of 1013 of the client's casts ran inside a rewind
  scope, 999 from the state's update and 14 from the action's, where the same scan found all 21 scopes as they opened. INFERRED
  for the TrackRay: its cast does not go through, so that scan did not see it; its tick and casts and construct no
  scope, and it ticks in the loop as the RayCast state does. INFERRED: the server ran the same node code, so it had no rewind there
  either; a retail server has not been seen. The client's RayCast hit the floor (7 of the action's 14, a Chain Hook aimed down), yet answered no hit
  for a bot standing on the line where the server's met it (Swift Strike, one cast), so its answer is not what these casts are held to. The client's
  answer to the Chain Hook's TrackRay has not been read. Before this change, testing as the client drew the others differed from the present in 1 of 6 casts at a bot
  crawling at about 0.05 m/s across a Swift Strike (`walk=0,1`: a throttle out of 127), so that run says nothing of a target at full speed. A Chain Hook has been compared only at a standing bot, where the two cannot differ (12 casts, one met it).
- The ray states' outputs are bound as the client binds them (`nodes.trackRay`, `nodes.rayCastState`; begins): a frame gives the
  binding and the value under it (`driver.writesByTime`). MEASURED, game runs of a hit and a miss at 100 ms: #1B0 and #1B2 of graph 0x1C8 hold one
  binding on both sides, and a miss's return start #497 is the same on both.
- The bake of a TrackRay's slot 5 is measured on one graph only. On Chain Hook a miss bakes the begin's answer (#1B0 has the bits of #2926) and a hit the
  ray's end in the frame it hit (the bits of #1AF), and `nodes.trackRay` does so for every graph. The getter reads a second set
  through the variable's cached value; what marks the variable dirty on a hit is not read. HYPOTHESIS for the other 24 graphs that name
  m_out_VisualPos; what would refute it: one of them differing at the state's end. m_out_VisualContactableHandle, which the client's begin gives a state reference,
  is not written by the server (11 graphs).
- Still different on a Chain Hook at a standing bot, in the game at 100 ms: the surface normal #1B2 where the hook meets the bot (the server's body
  shape is not the client's), state n115 one frame late after the hit and n158 at the end of the pull, and #B64/#B65 under their stacks (client's base
  unset, server's base set; readers get the stack's top). Not followed.
- A Chain Hook that catches in a frame with an update inside it (an event due at ms 8) leaves one real ss_rollback row: the
  caught head #431/#432 and the TrackRay's normal #434 are the head at that update on the client (0.41 m short at 60 m/s), the
  frame's last ms on the server. MEASURED (autotest 20261114-183407 frames 2391 and 3106, the whip agent's scan probe on): the client's own run scanned at the frame's last ms with the server's head (scan now=38271, head 19.79063, the
  bot found); the row's value is its rerun of the frame, whose TrackTargets (n17) scanned at the rerun's first update, ms 8,
  with its chase restored to the begin (raw #431 21.96768) and n17 first on the update list. CODE: the update
  scans mid-frame only while is -1 (the begin sets it and scans; every scan sets it to the frame;
  the payload read slot 43 does not touch it). CODE (2026-11-15): the rerun's -1 is the undo's begin again. The
  undo of a frame that ended a state (case 1) begins it again through, which calls slot 23
  with edx 2; a state begun while a packet is applied gets edx 1 (inst bit 10). The
  TrackTargets begin sets to -1 for both and scans only for any other value (`jbe`), and the
  TrackRay begin casts whatever the value. So the catch frame's rerun re-begins the chase n136, the
  TrackRay n137 and n17, and n17 scans at the frame's first update. INFERRED: the retail server ran each frame once with
  edx 0, as this one does (`nodes.trackTargets.due`); matching the rerun would need the server to know in frame K whether the
  chain ends within the client's predicted frames, which it learns only later. These rows are classed inherent by
  `tools/desync_visible.py` (Graphs.rebegun): a row whose differing variables are named by a TrackTargets chain that ended in
  that frame, unless the TrackTargets' own list or count differs. Hooks caught in a frame with no update inside it have no
  head row (frames 3832, 4522).
- MEASURED (autotest 2026-11-15, Workshop Expanse, a passive Roadhog bot strafing or crouch-walking across the aim line at
  5 to 14 m, 8 hooks per run, state trace on): at 0 ms the server caught 5 and the client 6. At 100,15,0.01 both caught 7.
  Every flight end (catch or miss) leaves one real row at back 1. At a catch the client's baked #432 (the pull's start, n137
  slot 5) was a point about 0.5 m in front of the eye in 9 of the 12 catches both sides made, and the server's was the head
  at the catch (2 matched, 1 differed in the normal #434 only).
  The standing-bot catches of 20261114-113044 baked the frame's #431 instead. Why the rerun's bake differs between the two
  is not read (UNKNOWN; the getter recasts when or differ from the read's). At a miss the server's
  #432/#1175 is the head at the range end, read by the server-only blast state#69, and the client's is the begin's answer.
  Open, real: frame 3782 (0 ms, crouch-walk at 11 m). The client's TrackTargets listed the bot (#375 L1, client head
  (23.43, 1.00, 7.30), the bot's bone 1D drawn at (24.08, 0.78, 7.34)). The server's never did, so the flight ran to its
  range and the bot kept its health. No seen-miss line was logged (`Match.noteSeenMiss`), so the server found nobody
  either as drawn or now. Cause UNKNOWN: the server's head and bot place at that frame were not logged.
- A shot and a rocket follow the records the client received: its acknowledgements name the frames it lost, those leave its rings
  (`Match.FrameLost`), and `combat.seenBy` tests the place its ring gives. Acknowledgements are the client's word, so that place counts only
  within `seenDrift` (0.6 m) of the server's kept place at the view tick; further off, the kept place counts. A frame the client has not yet
  acknowledged as lost is still in its ring, so a shot fired inside that round trip uses the kept place's line. Measured with simulated
  clients, 2026-11-07, 2 matches, 40 s, loss each way 0 to 10%: of 17,971 frames dropped the server was told of 17,956, the other 15 in the
  run's last moments, and of none that was not dropped. Over 99% of tests differ from the kept place by under 40 cm at any loss, and 0.09 to
  0.27% pass `seenDrift`, 0.05% or so by over 3 m at any loss (INFERRED a respawn or teleport: the same at no loss, none looked at singly). A datagram the client got out of order counts as lost
  when a later one is acknowledged first, which those clients never did. Not run against a real client under loss.
- Shots against the client's own hits, MEASURED 2026-11-07 in the game (`tools/hitagree.py`), bots walking at full speed across the aim line, one PC, a 100 ms floor (`server/latency.go` holds only what the server sends; the link's own round trip was 13 to 18 ms), no loss:
  Soldier 69 client hits, 67 agreed, 2 client only, 0 server only; Pharah 6 client hits, 5 agreed, 1 client only, a short run that ended when a bot died. The misses are not explained: on Soldier's 2 the server lists no distance
  to the target (`gap -1.000`), which fits a different ray (recoil, spread) or the tool's pairing of a hit with a shot by time. HYPOTHESIS, not followed: 3 shots are too few to say which.

## gap-first-write-blanks

The client's first predicted write of a variable since the entity turned local undoes to no value (runtime.WriteLog), and a
correction sent before the server saw that write cannot carry it for the write. Corrections carry the outputs of the volleys
whatever changed (driver deltaBuild.volleyOutputs), which ended the reload the client requested on the first shot of a life
(autotest fight_check at 80 ms, 2026-11-06, Soldier and Tracer). One row per first shot remains there: the client's #53 with
no value at one frame back, with no reload and no state differing. Other variables still blank for about a round trip at the
same ping, among them Reinhardt's AnimID #1025, Toggle #2137 and Targets2 #468. No effect of those is measured. Carrying every
held variable took 67 KB per client per second against 43 in TestPerfFight and filled the datagrams, so it is not done. Why
the client's re-run of a frame leaves such a variable blank is not read. Nothing here is checked with two players on two PCs.

## gap-retribution

The Archives mission Retribution (mode 0x25, map 0x79F) is hosted with its mode graph 0x100B, the story heroes, the Talon foot units
as bodies, brought by the map's directors on their own graphs (`match/encounter.go`, gap-archives-encounter-runtime) and the spawn requests (gap-archives-legacy-spawn-requests); its objectives, cinematics, finale and the units' own behaviour are the game's mission code,
which the install does not hold. docs/RETRIBUTION.md lists what is read, what is INFERRED and what is missing. Every unit is a made
body on its made controller, as on the other two missions, deciding by its controller's graphs on the game's navigation (package
nav); the AI-player units and the server's own unit AI that played them (`match/unitai.go`) are deleted (PLAN-2 step 4.4), the
mode graph's hero too (0x100B n207). The hero select's skin picker and Classic skin had the cause of
gap-uprising-mission (component 114 field 2 = 0 wiped the story ruleset 0x8D in the client); field 2 now names 0x8D, and the
remaining client inputs are the ones listed there. To be seen by the owner: the Blackwatch appearances at the hero select, with no
skin picker.

## gap-archives-ai-requests

What the client settles of the AI request states the Archives missions' units and controllers run, and what it does not
(2026-11, verified in client behavior reference; the integration review's leads, docs/research there):

- AIMoveDesire's events (`nodes.aiMove`, `driver.AIEngine`): CODE which plug each code follows ('s jump table:
  1 m_onPathFindFailed with the failure counter, 2 m_onPathFound clearing it, 3 m_onPathFollowArrived, 4
   m_onPathFollowFailed; the field registration names the offsets). Not settled: when 2 and 4 are
  raised. No client code posts them (no call of the event post outside the statescript and mission-flow code): the walk
  that raises them is the server's. The server raises 1 and 3 for the training bots; the Retribution units do not run the AI
  engine (gap-retribution), so their graphs' m_onPathFound (Trooper 0x102F n16, Enforcer 0x13EA n14) never runs.
- AIMoveDesire's request (`driver.AIEngine.Intent`): CODE the setup takes m_secondsPerUpdate 1 s by default and never
  under 0.2 s, m_secondsPerRepathOnFailure 1 s and never under 0.5 s, m_overrideArrivalRadius 0.5 m by default; the server does the same (the Assassin's 0x1158 n2 authors 0 s, which the server read as never
  solving again). m_overrideSampleSize (STUConfigVarAISampleSize m_size 0 in all four instances) and m_priority
  are stored and read by no PC code after (the path service is alternate-platform metadata): not read. The Assassin's
  m_secondsPerRepathOnFailure (0x1158 n2, a STUConfigVarInt with no m_value) is 0, so the floor's 0.5 s holds: the state's
  default there, the float 3.0, is for an STUConfigVarFloat alone (`schema.PathHolds`).
- AIFaceAim (`nodes.aiFireState`): CODE the request maker makes a request only when the controller's targeting
  component's table (bucket count, entries, buckets, keyed by an int) holds a 160-byte weapon
  record whose field is m_weaponID under the channel m_aimChannelToFace (client reference), else the state aborts. Not
  settled: how the table is filled and so what its key is. The component's constructor only sizes it; the readers
  are all the client code that touches it: the fill is the server's. The server does not make the
  check (it would rest on an inferred seed and key) and keeps the face-aim on.
- STUStatescriptStateTether (`nodes.aiMover`): CODE it takes no event (slot 18, as its helper 's, is
  the shared `ret 0`); begin and end are its own. The server's codes 1 and 2 have no client
  counterpart and nothing raises them.
- STUStatescriptStatePathGoal_AtTarget (role `ai.face_point`, field m_targetLoc): the client has no code for the class
  (no-dispatch tables-found); its name says a path goal (where to go), while the engine reads it as the point the pawn faces while it walks
  (`AIIntent.Face`). Not changed: taking it as a goal changes every mode's bots' walks, and the role key is shared.
- What Retribution's unit graphs ask of these (DATA): the Trooper's 0x102F n16 AIMoveDesire wires m_onPathFound to n70, n75 and
  n225 (a Condition, a SetVar, a Condition) and m_onPathFindFailed to n140; the Enforcer's 0x13EA n14 wires m_onPathFound to n46
  and n51; the Enforcer's 0x13E9 n1 is the mission's one AIFaceAim, and the Assassin's 0x1158 n102 its one
  PathGoal_AtTarget. Stage 2 (the units running their own AI graphs) needs each settled for these first.
- The role table's keys: 19 `ai.*` keys of `data/statescript_roles_174.json` read as other kinds than their classes' names say
  (`ai.fire` is STUStatescriptStateAIFaceAim, `ai.mover` STUStatescriptStateTether,...); the classes and fields in the table
  are right, the keys are not renamed (shared code; the decision is the coordinator's).

## gap-archives-ai-counts

STUConfigVarGetNumAIBotEntities and STUConfigVarGetNumAISpawnDataEntities (2026-11): the mode world answers them from the match
(`modescript.AIFacts`, `match/aicounts.go`). INFERRED, server-only: neither class has a field (STUConfigVarIntBase, size
0x10) and the client builds no record for either (no PC dispatch tables, no alternate-platform metadata record, no string beyond the
registration's; expr's NoRecordClasses), so the counting rule is the server's and is read from the names and the data:

- GetNumAIBotEntities counts the entities that carry STUAIBot (component 92), the mark the client's STUConfigVarIsEntityAIBot
  tests (CODE, console). The data puts it on the AI controllers only: every controller a body names for an AI
  (a hero's m_aiController, a unit's m_defaultController: 52 definitions) has it, no body has it. So the AI teammates count,
  and every team: the class has no team argument. The match counts its AI players (each one controller), the training bots'
  controllers and the made entities whose definition builds 92.
- GetNumAISpawnDataEntities counts the units that carry the mirrored MECAISpawnData (FC5232C8: m_spawnJobID,
  m_ownerEncounterID, m_sourceEncounterID, m_sourceFightIdx, m_sourceSpawnMakeupIdx), which only a spawn job fills. The match
  counts the made units of a spawn job (entities.Entity.HasSpawnJob); a unit a graph's CreateEntity made without a job
  (Uprising's 0xD1C, Storm Rising's AI teammates 0x1952, Retribution's 0x100B n207) has none. Which of the unit's two
  entities holds the component is not read (the runtime component that embeds it, constructor, has
  no component index found); the count is the same either way, as the two go together (below). The server sends no
  MECAISpawnData to a client (`specs/unit-ai.md` C7).
- A dead unit counts until its controller goes. DATA: the unit body's 0x0E62 destroys the dead unit's body (n6) and then its
  controller (n92, GetEntityController of the owner), 8 s after its death (n8 #478 -> n7), or 4 s while the master's #14603 is at
  least 9 (n88 -> n89). The server carries that end out (2026-11; it took a dead unit away 3 s after its death by a hand
  timer before): an AI player's body script hands its graphs' DestroyEntity of the body or of the player entity to the
  match, which takes them away at the end of the frame (`match/destroys.go`; the frame's end is the developers' statement,
  architecture talk 00:45:12, not read from the client), so the count drops at 8 or 4 s, at the controller's destroy. A made
  unit body (Uprising on the earlier restoration) whose graphs destroy their owner is no longer ended by its health
  component's m_deathCleanupTime (7.5 s; `entities.GraphsTakeItAway`); the made set carries a DestroyEntity out at once, not
  at the frame's end, and the controller goes with its pawn (`Set.remove`), not by n92. An AI-player unit is taken away by its
  graphs alone (`match.takeDeadUnits`): the hand dead time for a body whose graphs destroy no owner is deleted (2026-11-22),
  as it acted on no unit of the three missions. Of the install's NPC heroes only the plain NPC body 0x11F8 and 0x25C3 hold no
  owner destroy (they run the hero body graph 0x33, whose death is a respawn), and no mission brings them. The made set's
  m_deathCleanupTime for such a made body (`entities.BodyDeadTime`) stays. Every unit body (Nulltrooper, Slicer, Eradicator,
  Detonator, Trooper, Sniper, Heavy Assault, Assassin, Enforcer) runs 0x0E62, and a hero body a wave made (Uprising's Bastion
  and OR14s) runs 0x0D1D, played on it by 0x0D1C n12, which destroys its possessor (n13) and then itself (n12) 8 s after its
  0x3E (n17 -> n14) when it carries tag 0x100 or 0x369. The hand switch that made a wave's hero an AI player
  (`Settings.HandUnits`) is deleted: Uprising's Bastions and OR14s are made bodies, which run 0x0D1D.
- What reads them: 0x100B n289 / n306 (Retribution) and 0x197B n187 / n200 (Storm Rising) stack them onto the synced #14603 and
  #14726; #14603 is read by 0x128A n57 (an entry whose longest is over ends while it is at most #14606, 10) and 0x0E62 n88;
  #14726 by no graph of the install (1,586 graphs searched). 0x128A runs nowhere: `stepEntry` models n57 with the same count.
- A unit a payload script's CreateEntity makes (2026-11, `match/rostermaker.go`): the node names a roster id
  (m_aiEcologyRosterEntryID) and a job (m_spawnJobID, an int as MECAISpawnData) and no hero or definition (0x113F n9,
  0x13CE n4). INFERRED from the names (the client reads neither field: static analysis field-uses, within the index's 92%): the roster id
  is an entry of the active ecology's m_roster (the latest STUStatescriptStateAISetActiveEcology still on), its bundle's m_hero
  gives the body, the bundle's m_specificController (else the body's m_defaultController) the controller that possesses it, and
  the ecology's m_ecologyWideBodyScripts / m_ecologyWideControllerScripts with the bundle's m_bodyScripts / m_controllerScripts
  are added to the body's and the controller's graphs, after their own (HYPOTHESIS: last; the game's order is not read). The
  made body carries the job (`entities.Entity.SpawnJob`) and counts once for GetNumAISpawnDataEntities; its controller carries
  none. That the body is the entity holding MECAISpawnData is INFERRED (the component's index is not found, above); nothing is
  sent to the client for it. No graph of the three missions reaches this yet: the payload scripts run on 0x862, which no graph
  sends (the spawn service's, `specs/spawn-service.md` A3).

## gap-archives-legacy-spawn-requests

The old form of a spawn request (2026-11, `match/spawnlegacy.go`): an STUStatescriptStateRegisterSpawnRequest with no
m_spawnRequest whose payloads are m_availableEncounters (ten of the data, all Retribution's: 0x105C n148, n158; 0x128A n10,
n24, n28, n31, n58, n61, n62, n64). The one spawn service runs it (it returned early on it before, and Retribution's own request
service, which read only the new form, is deleted). The client builds no spawn request and none of the records it names, so
the allocator is the server's; every rule of it is INFERRED from the fields' names and the authored values:

- A payload is drawn by the weights while the living cost of the request's units is under m_requestedSpawnCost, read once as
  the request begins (0x105C n148's is a draw of two or three hundred), and no payload of the request is being made. A unit
  costs its roster entry's bundle's m_spawnCost.
- The payload's own script (m_spawnScript: 0x113F, the Assassin's 0x13CE) makes it: the service plays it on the request's
  entity (the one whose graph registered the request) and sends that instance message 0x862 with the job (.483), one handle per
  black door it drew (.491), the naked units' roster ids (.4B1) and places (.490);.48F has no reader and is left out. No
  graph, record, placeable or client code sends 0x862 (specs research B1, absent once), so the sender is the server's. The
  script's ActivatePvESpawner of the job opens a drawn door (its units come at its end point by the one maker); the units its
  CreateEntity makes with the job are the request's; its EncounterSpawnsComplete ends the payload. 0x113F n5 compares the
  handle list with 0 and runs n3 once with no handle when the payload has no door: the service ignores a handle of none.
- Waits: m_spawnDelayMin..Max after a payload ends (and before the first with m_startJobInCooldown); m_spawnPostFillDelayMin..Max
  once its living cost reaches the request (m_onBudgetFilled followed once per fill); 0.1 s at least between tries, 1 s when no
  place is found (the server's own floors).
- Each completed payload's cost counts toward m_finishAfterSpawnOverCost. The request finishes at a positive bound. The
  middle fights of director 1422 on All Heroes give 0x128A a positive #12660 and #13760 true, so the request sets a positive
  finish bound with m_useEncounterCostTowardBudget false. Separate encounter budget accounting is still open. A request
  whose requested cost is 0 brings nothing.
- Naked slices: walkable points m_minFlow..m_maxFlow metres of walk from m_flowType's source (else the players' centre), the
  slice's m_extraConstrainedMin/MaxFlow narrowing it (-999..999 on every payload); m_rejectUnpreferred keeps to the window;
  m_preferLOS puts the points a living player sees from 1.5 m first. Black-door slices: a map placeable with
  STUAIPvESpawnComponentInstanceData whose required ruleset identifiers are set, the least used by the request first, only those
  with m_restrictToAISpawnRequests under m_onlyConsiderAISpawnRequestBlackDoors; the door plays its first harness's performance
  and the units come at its end point. A request does not keep to its fight's black-door subset (gap-archives-encounter-runtime:
  the subset's doors are the fight's own). m_restrictSpawningAreas (0x128A's #13686, which the directors' fights override, and
  n55's own reference) names AI hint volumes by entity reference; the area is the hint volume's
  STUECAIHintVolumeInstanceData m_area (DATA: every placeable those references name is one). Naked places and black doors keep
  to those areas.
- A request whose state ends while its payload is being made keeps that payload's units until the payload ends.
- m_availableSpawnPayloads is null on every request of the data and is not read.

## gap-archives-encounter-runtime

The map directors' own graphs (2026-11, PLAN-2 step 4.2, `match/encounter.go`, directorGraph). A director placeable's
STUECAIEncounterInstanceData names m_encounterScript (0x1289), m_otherScripts (0x129C, 0x1295, 0x1297, 0x1452), m_triggerArea and
m_fights (STUAIEncounterFight, each with its script 0x128A or 0x1429 and overrides). The server starts those scripts on the
placeable's entity with the graph's public schema and the overrides, each read as a reference (a list stays a list). Four states
of them have no client code (no implementation record; the role table's requests and marker), so the runtime's part is INFERRED:

- STUStatescriptStateAIEncounter follows m_encounterTriggerHit once an activation sees a living player of team 0 in the
  director's m_triggerArea. m_disableTriggerArea (null on every director), m_isAToBEncounter and
  m_inheritBotsFromPreviousEncounters are not read.
- STUStatescriptStateAIRequestAndStartFight: the director's fights of the m_fightTypeID type, not m_debugSuppressThisFight, not
  spent (m_useOnlyOnce), drawn by m_fightWeight on the match's stream; m_fightID into m_out_foundFightID; the fight's script
  started on the director's entity. When the fight's STUStatescriptStateAIFight ends, its script is stopped, the request finishes
  and m_fightFinished is followed; m_noFightFound when none serves. A request that ends first stops its fight.
- #12970 (the fight's script) and #12969 (the director's entity) hold the living units the fight's spawn requests brought; no node
  writes either and 0x128A reads both (n46, n34, n39).
- STUAIFightConstraint_BlackDoors with m_defaultActivateEntireSubset (set on all 23 of the data) opens the doors of its
  m_blackDoorSubset whose required ruleset identifiers the mission set as the fight starts: each door's first harness, or, where
  m_requiredBlackDoors names performances (2195's fight 11 alone), m_num doors of the subset playing each; the doors' units
  come as a manual activation's do and are the fight's (#12970). The fight's requests do not keep to the subset: every subset
  door of the data has m_restrictToAISpawnRequests 0 and the requests that draw black-door payloads (0x128A n24, n28) set
  m_onlyConsiderAISpawnRequestBlackDoors, so a request held to the subset could open none (it so opened none before). The
  fight's m_blackDoorStaggerParams is not read.
- m_debugSuppress on a director: the runtime takes no director so marked (410, "Encounter End Room"), and nothing else starts it.
- STUAIFightConstraint_SmartObjects: each STUAISingleSmartObjectConstraint draws m_num smart objects (STUAISmartObjectInstanceData)
  carrying its m_tag in m_objectLevelTargetTags, not m_debugSuppress, whose m_constraintsForSpawn the mission meets (difficulty
  window, the spawning system's ruleset identifiers) and whose m_chanceToSpawn, drawn once a match, let it in. Required and
  bonus draws keep the smart object's placement inside the director's m_encounterArea. This reading is inferred from tags
  reused by separate encounters (0x4CB on the initial road, docks, town square and gallery entrance; 0x4A3 on the road, docks
  and inside the gallery). A connected actor can enter from outside the area. The draw is random on the match's stream, or
  the farthest from the director's placeable with m_furthestMatchInsteadOfRandom (set on none of the data).
  Their entities go into the fight script's m_scriptArray (0x3241, #12865) as its launch values. A fight whose requirement finds
  fewer than m_num is not drawn.
- STUStatescriptStateAISpawnSmartObjectLocs: at each spawn location its handles' smart objects name (m_connectedEntityRefs) whose
  m_constraintsForSpawn the mission meets and whose m_chanceToSpawn (drawn at each spawn) lets it, the actors of the performance
  its definition names (STUAISmartObjectSpawnLocationComponent m_spawnPerformanceID, in the ecology's m_spawnPerformances), each
  after the actor's m_spawnDelay plus the location's m_extraSpawnDelay (-1 on the specials' spots: read as none), made by the
  one maker at the location's place and facing, with the actor's m_extraBodyScripts, the ecology's arrival graph as a door's
  actors have it, and the location's m_scripts with their overrides. m_out_Entities holds the living ones; the state finishes
  once every actor came; one that ends first brings no more. Not read: the location's m_targetTags, the smart object's
  m_spawnEntityOnMapStart, m_objectInteractionLocations, m_optionalExtraExclusionAreas and m_suppressUnitSpawnsBotCountLimit,
  the state's m_forTeam (the maker's team 1).
- STUAIFightConstraint_GameRuleSet (m_gameRuleSetConstraint's m_requiredRulesetIdentifiers) and _Difficulty
  (m_difficultyConstraint's window) let a fight be drawn only when the mission meets them, as a smart object's
  m_constraintsForSpawn does. A suppressed constraint asks nothing.
- STUAIFightConstraint_BonusSmartObjects: each STUAIBonusSingleSmartObjectConstraint adds, after the fight's requirements drew,
  up to m_num smart objects of its m_tag that serve and that no constraint of the fight took, into its m_scriptArray, when the
  mission meets its difficulty window and ruleset identifiers, m_chanceToAddBonus (drawn at the fight's draw) lets it, and the
  mission's players number from m_minValidFightCardinality to m_maxValidFightCardinality. A bonus never stops a fight being
  drawn. The cardinality as the number of players is a guess from the name: the data sets 0 to 255 on all but director 618's
  three bonuses, which ask the All Heroes rule 0x27CA, never held in the Story; another reading (the fight's place
  in its director's order) would differ only there.
- A smart object's spawn location may bring a vehicle (its performance's actor is the gunship's or the boat's bundle), which comes
  by its own graphs (gap-archives-vehicle-path). The runtime takes every director of Retribution's map but 410, which the data
  suppresses (m_debugSuppress) and nothing starts. The hand director that played them before is deleted (2026-11, PLAN-2 step 4.7).
- A fight's line: 0x128A n41 asks its stimulus (#10122) of the pool #14247 that n52 fills with the bodies of filter flag 0x80000;
  the server's search facts give every body that flag (INFERRED in match/flags.go, as the flag directory already did).
- An entity reference by UUID in a script's overrides (STUConfigVarEntityReference {m_entityRef}) is the map placeable of that
  UUID, the server's or a client's own (a vehicle's location hands its 0x1412 and 0x13A8 their waypoints so); a list of them
  (STUConfigVarArray) is the list of their entities (a fight's #13686, its AI hint volumes).
- The bodies a spot's actor makes with its own graphs (a vehicle's riders) are counted as the activation's units (#12970,
  m_out_Entities): INFERRED, they come with no spawn job of the request.
- The shared readers runtime.Component.PublicSchema and entities.Overrides read a list entry as its first item (expr.Evaluate);
  the encounter runtime reads its scripts' entries itself (schemaEntries) and leaves them as they are.

## gap-archives-vehicle-path

The vehicles' path state (2026-11, PLAN-2 step 4.5, `match/retribution35.go` stepPathMovers; specs research B4, B4b).
STUStatescriptStateDropshipMover is a plain state in the client (alternate-platform metadata record: no behaviour slot of its own), so
the server moves the vehicle: the gunship's 0x11E0 n15 along #13777 / #13778 at #1002, which the spawn location's 0x1412 writes
from its overrides; the boat's spot graph 0x13A8 along #13255 at #1002. A pulse into m_startApproach starts the way in from the
spline's first waypoint, one into m_startRetreat the way out (nodes/dropship.go counts them); each way's end follows
m_onFinishedApproach or m_onFinishedRetreat, m_onNearDestination fires once at m_onNearDestinationDistance, and the bound outputs
are written. The vehicle's riders are made by its graphs (CreateEntity m_aiHeroBundle, resolved as the ecology's roster entry of
that bundle) and held by their Attach at the vehicle's hard point (m_parentHardPoint) until their graph lets go.
INFERRED (no client code, no field; B4 absent, once): the pacing (10 m/s/s into the way's end and out of its start, never under
2 m/s), the vehicle put at the spline's first waypoint as its way in starts, its facing along the way, the meanings of
m_out_OnApproachOrDropoff (true from the way in's start until the way out's) and m_out_TurnValue (the yaw's change a second);
that a bundle is made as its roster entry; the Attach's hard point as the parent model's node in the world (the configure's
hard-point path unverified, not read). Not read: m_bankScale, m_pitchScale, m_breathingScale, m_rotationRate (the vehicle stays
level).
OPEN: the boat's riders are let go over the water at its way's end (0x13A8 aborts their 0x13AA; their controller's 0x144D moves
toward #13266, the boat); the map's collision has no water surface, so one that steps off falls (the bench: two of three).
Nothing in 0x13A8 ends the boat; 0x1547's own mover (started by 0xAF1, which no graph sends) and its retreat (#13043 0x32F8, no
writer: B4b) do not run, so the boat stays at its way's end. A spawn flight (spawn_flight.go, the spawn service's) is still moved
by its own rule.

## gap-archives-ai-client-code

The unit AI states for which the client has code (2026-11, batch U4 of `specs/unit-ai.md`; static analysis `class`, `twin`, `emu`):

- AIOrientationBasic and AIOrientationMouseSimulation (`driver/ai_orientation.go`): ported. CODE the record each begin files on
  the pawn's component 86 (begin, builders /, end), its defaults (rates pi, priority 9999:
  client constants `ai.orientation.*`) and the list's order (emulator vectors in the test). INFERRED: what the server
  makes of the top record. No client code reads the list (the client reference's only accesses of on the component
  are its constructor, destructor, filing and take-out; the console's the same and a re-filing; bounded by the
  index's coverage), so the turn at most the yaw rate a second (`driver.Turn`) is read from the field names. A mouse record
  (kind 2) holds no number and its consumer is not in the client: the server turns such a pawn as before.
- The facing of a walking unit with no target is that turn at the record's yaw rate (the made path's head `madehead.go`); before, it snapped to the way it walked in one frame. A made unit with a basic record now
  aims at its rates too (Uprising's Nulltrooper 0x0D7C n30 2 and 3 rad/s, Slicer 0x0D7B n12 12, Eradicator 0x0D9F n33 1.5 and
  12, Detonator 0x0ECF n4 1 and 12): before, one whose states named no engage or aim-along rate turned its aim at once. Which way a unit with no target and no face
  request wants to face (the way it walks) is still the server's choice, INFERRED (DefaultAIFacing below).
- DefaultAIFacing (`driver/ai_facing.go`): ported. CODE: the begin (slot 25, a changed config, the same)
  writes max(0.1, m_chaseRate) and m_faceDesiredVelocity to its entity's component 86 (setter), the
  end the component's own 5.0 and false (constructor); no stack (emulator run from:
  0.1 for an unset rate; constants `ai.facing.*`). The data's two nodes, 0x0DA4 n19 and 0x0C93 n26, are 20 and true; 0x0DA4
  is a graph of the Detonator's body (0x187E), so a made body keeps the record its own graphs write
  (`entities.Entity.facing`; its other AI states still ask for nothing) and a controller's engine the one its graphs write.
  INFERRED: no client reader of was found in the client reference (the float loads and byte accesses at those
  offsets belong to other objects), so the server's reading is from the names: with the flag set, a pawn with no target and
  no aim along a way turns toward the way it walks at most the chase rate in rad/s (made path `turnMadeHeads`, bot path
  `orientedYaw`); without it the turn stays as before. Seen headless: the Detonator turns toward its walk faster than its
  orientation's 1 rad/s and never over 20 (`TestUprisingDetonatorFacesItsWalkAtItsChaseRate`). Open: a bot-path pawn's own
  body graphs' record is not kept (no unit of the three missions has one).
- Steer: already the client's (`mover/turn.go`, a type-7 mover controller, fills m_accel, m_decel, m_maxRate in
  degrees times 0.017453292; writes the mover's rate to m_out_currentRate). Masterless made bodies apply the same turn state
  while charging (0x1408 n20). INFERRED: the server's AI supplies the lateral axis by projecting the requested movement
  against the body's current facing.
- OverrideAIName: a presentation state the client runs itself (begin files the m_overrideName text with the
  STUAIBot component of m_onEntity; end takes it out; the name builder of
  STUConfigVarGetEntityName reads that component). The server's part is to run it and send it on: it does (`PresentationState`;
  Uprising's OR14 arrival snapshot shows 0x0D1D's s2 OverrideAIName on and its controller 0x196C sent). The ordinary units
  have no override (0x0D1D's n6 / n11 are behind the switches n77 / n78): their names come from 's other component
  lookups, not read.
- MoveMutatorMirrorTarget (`driver.Mirror`, `match.mirrorPush`): ported. CODE: the shared begin (console)
  files the object its slot 55 makes on component 88; slot 56 fills m_target, m_scale and m_delay (console) into its setter; its update (object; console) samples the target's movement
  state component at the world's time less m_delay and writes m_scale times the sample's velocity, in m/s (no
  factor of the unit's speed). INFERRED: the server keeps every body's velocity of the last 3 s and takes the last at or before
  that time (`trackVelocities`; the component's own sampling is not read), and the push, a share of the unit's speed, is
  added as the other mutators' (the summing loop not found). Tested on hand cases (`TestTheMirrorMutatorCopiesItsTargetsVelocityOfTheDelayAgo`).
  The data's six nodes (0x06FE n54, 0x0CC1 n28, 0x0CD9 n33, 0x0D45 n11, 0x0DCB n28, 0x0DE9 n33) name the AI target and take
  m_scale and m_delay from variables; their values on the server are not checked.
- The marker states, verified in client behavior; none has a computation the server lacks:
  - DisableRagdollReset (0x0E20 n112): the begin and end count up and down of the entity's health
    component, whose one reader is the death's model reset (skipped while the count is above 0 and the entity has
    component 86): the client's presentation of a dead AI body. The server keeps the state as a request nothing reads, which
    is all it has to do; the client takes the count from its own run of the state.
  - SuppressMovementPrediction (0x1408 n7, 0x1407 n11, 0x007D n7): the begin and end file and take out an id
    on the entity's possessable component list, which the client's own movement prediction reads: the
    client's; the server has no prediction to suppress.
  - DontStickyProjectilesToBones (0x0DA4 n67): its begin and end (slots 23 / 24, /) count a flag of the
    statescript component that the client's projectile code reads to stick a projectile to its entity rather than to
    a bone. Left: the server sticks no projectile to a bone (gap-grapple: no bone is written), so there is nothing for the flag
    to turn off; next step, with bone attachment.
  - DrawDebugSphere (0x102F n230, 0x13C3 n123): its begin draws only when the debug flag is set: nothing.
  - DropshipMover (0x11E0 n15, 0x1464 n4, 0x1547 n42, the boats and gunships): no runtime code on either build (the PC class
    has stubs only; alternate-platform metadata holds only the plain state's functions and), so
    it is server-only, not a port: the vehicles' movement stays the server's (`absence` rows checked).
- MoveMutatorAvoidEdges (`driver.EdgeAvoidance`, `match.edgeWatch.avoid`): ported. CODE: the fill (console)
  reads m_lookaheadDistance, m_width, m_weight (unset 2, 2, 0), m_updateBotPositionDiff (unset 1) and m_updateRate as the
  seconds between casts (0.016666668, 0.05, 0.1, 0.2, 0.5; 0.2 for another value), the object (dispatch tables) keeps them from; its update (console) counts the time down and, when it runs out or
  the goal or the pawn moved, walks the navigation's floor (ported as `nav.Grid.WalkFloor`) ahead by the
  look-ahead and then half the width to each side, and pushes (1 - half / nearer) x weight along the side when exactly one
  side stops nearer than half the width (constants `ai.avoid_edges.*`). Tested on cases derived by hand from the listing
  (`TestTheEdgeMutatorPushesAsTheClientsUpdate`) and on the data (the Detonator's 0xD80 n2 reads 2, 2, 1, 0.2 s, 1).
  HYPOTHESIS: the walk's true return is a stop short (WalkFloor's T < 1). As the code reads, the push goes toward the
  nearer stop; the loop that adds the mutators' up is not found (as for the separation, whose update writes the
  way away from the neighbours to the same place), so that sign is the code's and not checked against a consumer. INFERRED:
  the goal compared at is the move's destination (its input's builder is not found), and the push is a share of the
  speed (the client multiplies by the speed), as the other mutators here.
- FindGrapple (`nodes/findgrapple.go`, `driver.BodyWorld.FindGrapple`, `nav.Params.admits`): ported. CODE: the begin and
  the timer event 1 run: the search (console) and, finding nothing, a retry after
  max(0.05, m_recheckPeriod) s (x 1000 to ms). The search needs m_findLedgeAngleDegrees and m_findLedgeRange above 0
  and the entity's character mover, fills the finder's parameters (range, angle x 0.017453292, m_findLedgeVerticalBias,
  1 unset), the kill-volume flag, the markup spheres (entities tagged 0x0D600000000006B4, radius 3, rule 2) and m_constraints
  (sphere: centre, radius, m_acceptInsideRadius as rule 1 or 0; line of sight: from the candidate moved by m_from to m_to), and
  calls the ledge finder (console), already ported as `nav.Grid.Find`; on a ledge it writes m_hangPos (the
  candidate's, nav.Result.Anchor), m_ledgePos (its point, Candidate) and m_attachPos (the wall hit, Hit) and finishes
  . The constraints are tested on the candidate's point less 0.6 m up right after its range ('s loops;
  `TestTheFinderConstraintsAreTheClients`, cases derived by hand). Correction: the console's, taken earlier for a
  ledge finder with no PC twin, is the growth of a vector of 48-byte records (the constraint list). HYPOTHESIS: the sight
  casts' filter word 0x10810040 is stood for by the map's hull cast. Seen headless: on Retribution's navigation, 2 of 52
  searches between the high sniper spots with her angle, range, bias and two of her spheres find a ledge
  (`TestARetributionSnipersSearchFindsALedgeToGrappleTo`). Open: the relocation itself. Her body runs 0x142C, but n39's
  subgraph never begins on the server in 30 s (no press of its button 35 by her AI 0x1127 was seen). The hand-written
  stand-in that moved the AI-player Sniper (stepGrapple) is deleted with those units, so a made Sniper does not grapple; next
  step, find what in 0x1127 presses button 35 and why the engine does not, then let 0x142C's grapple (n41 on) carry her.
- MoveMutatorFormation (`driver.Formation`, `match.formation`): ported. CODE: the fill (console) reads
  m_leader and m_ignoreBeyondDistance (unset none and 0); the update (object; console),
  with the leader within the distance, pushes along (own end - own place) - (leader's end - leader's place) made a unit
  vector, an end being the last point of the entity's path on its movement component, its place with none.
  Tested on cases derived by hand from the listing (`TestTheFormationMutatorKeepsTheLeadersOffset`). The data's one node is
  Retribution's Trooper 0x102F n87 (5 m, the leader a variable). INFERRED as for the other mutators: the push is a share of
  the speed and is added to the walk (the summing loop and its use of the base fields m_priority, m_squelchLowerPriority,
  m_projectionScalarAgainstDesiredVelocity and m_additionalSpeed are not found). The leader is looked up among the match's
  players and units on the bot path (`followPush`); a made unit's formation pushes nothing (no made unit's graph has one).
  The state is registered as a request of the AI family (`nodes.aiStateClasses`, the role table's ai.request_5D3D3F51; its
  begin is the bot preference begin, end), so 0x102F n87 makes the request `driver.MoveMutators` reads.
- SetMoverPosition (`mover/setposition.go`, `driver.BodyScript.SetPosition`): ported. CODE: the shared mover-modifier begin
   hangs class 5 (kind getter; case 5: every phase the mover's own but
  the before-move step), the configure (console) writes m_position to and m_updateVel to
  ; the step puts the body at the point and, with the flag and a step over 1.1920929e-05 s, sets the velocity to the
  displacement over the step held to 100 m/s; the move then places the body there instead of sweeping. Not read:
  m_constraint's rule (the data's one node, 0x0F68 n22, names none). The data's use is the units' arrival: its
  m_position is STUConfigVarGetWorldSpacePosition of #10632 by an offset from #10819, #10820, #10822 and #10823, the last the
  arrival Anim's m_out_MainTranslation, which the server does not write; a point the server cannot answer as a vector hangs
  nothing (the client would take its default point), so the arrival's root motion waits for the Anim's root outputs to be
  written (no hand root track remains).
- DisableFriendlyCollisionResolution (`nodes/friendly.go`, `match/friendly.go`): ported. CODE: the begin writes 0 to
  m_targetBody's character mover, the end 1; the mover's collision filter, the one reader, then
  takes the body's own team out of its include, so no pair of that team collides. The server leaves such a pair out of the
  obstacles of a player's body and of a training bot's (`Match.unresolved`); the units' bodies are not solved against
  each other at all on the server, so in the missions (0x0F68 n34, the arrival of Retribution's and Storm Rising's units)
  the change is seen only against a body of the units' team.
- ActionAISayChat (`nodes/aichat.go`, `match/aichat.go`): the server says the line. CODE: the Execute (dispatch tables
   slot 10) evaluates m_alliesOnly, m_sender and m_text and posts "<sender's name>: <text>"
  (console) on channel 6, 5 with m_alliesOnly; it is the client's own posting, run by an RM item (the
  runtime type 's parent is the action type that tests). The server sends no AI controller's
  script, so it posts the line by message 25804 { sender, text asset} (the same entity lookup,
   for the text, the same on channel 6) to every player. INFERRED: that 25804 is the line's way (the four
  data nodes, 0x456 n56 to n59, are all m_alliesOnly false, channel 6), an allies-only line to the sender's team alone, and
  the text in its default form (25804 formats with flag 1; the node's m_subjectGender is not sent). Seen headless: a Play
  vs AI filler told 0x45 says the text its draw #7531 names (`TestAPlayVsAIBotsChatLineIsSentAfterTheMatch`). Open: in
  that run the winners' fillers speak too: n53 compares #7525 with STUConfigVarGetTeam(owner) of the controller, which the
  fillers' world does not answer as the lobby team the test gives; who sends 0x45 at a real match's end (0xCBB n68) and
  with what team value is not checked.

## gap-replay-compression

The whole match's reel file (DESIGN.md "Replays: the whole match") is written uncompressed (header flag 0x02 only). The
client reads a compressed body (flag 0x01, everything after the sections) as zstd with flag 0x08 and as
zlib without it (zlib 1.2.11 inflate, windowBits 15 + 32). The kill cam can go zlib compressed (`reel.Compress`,
on by default, switch OW174_KILLCAM_ZLIB off sends it as written; MEASURED 2026-11-28, two games on one PC: 6 kill cams of 95-111 KB
went as 16-18 KB and played); the whole match's file is not compressed. MEASURED in the
12-player fight of e2e TestPerfFight: about 4 MB a minute on disk. At the 128 MiB cap (`match.ReplayMaxBytes`), the recorder
keeps the complete frames that fit. The replay stops at about 32 minutes in a fight like that.

## gap-replay-client

The whole match's reel is proven by Go tests: it reads back as the client's reader takes a reel (servertest.ReadReel: header,
section, frame numbers, steps, every record to its length), its snapshot frames create every live entity as the reels' own
snapshot head does, and over a Play of the Game's ticks each body carries the statescript chunks and movement a reel cut from its
own player's views carries (`match.TestEachBodyInTheReplayIsWhatItsOwnPlayersReelHolds`; for the star that reel is the Play of
the Game itself). MEASURED 2026-11-12 on the two-player bench before that rule: a body taken from the other player's views
carried that client's remote chunk stream (chunks 12 to 14 where the Play of the Game held 3 to 5).

Seen in runs of the game (2026-11-12): a recorded Quick Play match plays from the Replays tab on a second account that imported
it, with the player list, first person as a player with his weapon and HUD, the kill feed (the dead body's 01CF to the mode's 0DEA, no notice), a -20 s seek and LEAVE GAME. Before the shooter's reels took his shots as the
other clients get them (projectiles/reels.go, `match.TestTheShootersReelsHoldHisShotsAsTheOtherPlayersClientDoes`), a Soldier's
Helix Rocket and Biotic Field did not show in the replay, nor in his Play of the Game or a kill cam cut from his views: his views
held only his own client's predicted copies (no movement, no shot record on his body) and the field on his canister. Since,
seen in runs (2026-11-12): the rocket flies and explodes in the Play of the Game, the Top 5 highlight and the replay, first and
third person; the Biotic Field too once the form the other clients get, which his reels take, placed it (gap-made-entities:
its create had no movement block, so it showed on no other client either). Other classes the owner's client predicts are not checked one by one: a driven pet's (D.Va's mech) owner
frames are not left out of its driver's reels (`reelRecords` strips the player entity's, the body's and the mode's only).

Seen in runs (2026-11-12, two accounts): the Play of the Game, the Top 5 highlight and a replay that follows a player show
that player's own hit markers, kill marker and ELIMINATED text with its On Fire score (his messages in his player entity's and
body's records, `match.cutReel`, `reel.Frame.Carried`), on the star's client and on another's; a bot's kill cam shows the
bot's hit markers and ELIMINATED, and none of its victim's "eliminated by" or damage indicator. The voice lines a player's client
was sent go into his reels with the rest (match.reelMessage), and a replay that follows him plays them (seen
2026-11-12: a wheel "Hello" heard; before, only its animation). So does a highlight played from the menu (seen 2026-11-12). In the in-match Play of the Game and a kill cam
a line plays only when its stimulus allows it there, by the client's design: MEASURED in live client observations
(2026-11-12, comparing a wheel "Hello" in the end-of-match Play of the Game and in the same play as a Top 5
card), the reel's 27500 reached the replay world's voice queue in both, and the processor dropped it in
view state 8 (the in-match kinds 1 and 2) because the stimulus's flag is 0; the menu plays in state 9, where
that check does not apply. 657 of the 1998 stimuli have it set: Soldier: 76's ultimate lines (0EE..34D, 0EE..490) and two
of Cassidy's three (0EE..1D5, 0EE..487) do, so those are heard in-match; the wheel's "Hello" (0EE..1CF) does not, so it is
silent there as in the stock game. Writing another stimulus into the reel's copy would change what the stock game does.
Followed in a replay, a bot carries its messages, but not its own hit and kill sounds: those are its body script's owner frames (observers.ownReel), and
a bot has no client to build them for.

A spray shows in a Play of the Game and a Top 5 highlight since the game over preloads every player's cosmetics (25013,
`match.preloadHeroes`, `reel.PreloadHeroes`): seen 2026-11-12 on the star's client and another's, the floor empty before and
the spray at its spot after the kill, as in the replay. Before, it showed in the replay only: the spray's state and its hit
were in the reel, and the client gives a spray up when its asset is not loaded,
which only 25012 and 25013 preload. A highlight played later from the menu has no preload of its own
(nothing reads the highlight file's hero list for it, READ); whether its spray then shows is not seen. A kill cam plays during
the match, its cosmetics loaded live (not checked one by one).

Open question: the camera of an emote in a Play of the Game or a highlight. Live the player turns his third-person camera
around his hero while he emotes; the emote graph 0x23A locks the body's yaw and pitch on the server (n5 view lock, its bounds
0), so his movement records and the other clients' view of him stay still, and the camera's turn is client-only state (n6
STUStatescriptStateOrbitCamera, n91 the animated camera) that no reel channel carries. A reel seen from him therefore shows the emote from a
fixed camera. Not known: what the stock game showed there (a scan of the retail 2017 reels for a 0x23A window and that body's
yaw would show whether its records turned), and whether the client sends the free aim during the emote (an eventlog `view`
line with a changing yaw while the body stands still would show it). Writing that aim into the reel's own body record would
also turn the replayed hero (untested). In the Replays tab the viewer turns the camera himself, as a spectator does.

Not shown on the 1.74 client: that an entity whose source viewer left (destroyed in one frame, created again by another viewer
in the next) shows again without a fault. The in-game check: a 5v5 Quick Play with bots, three minutes or more with kills;
Career > Replays shows the row; VIEW plays from the first spawn; follow a player in first person through a fight (Soldier: 76
firing his rifle and a Helix Rocket, a Biotic Field on the floor), compare it with the same moment in the Play of the Game;
+20 s and a timeline click; LEAVE GAME returns to the list.

## gap-highlight-menu-playback

Today's Top 5 (`match/highlight.go`, DESIGN.md "Replays") is sent in the message set a client run played from the menu on
2026-11-08: 25015, 25014 for every player with a body, and a kind 3 reel keyed by the highlight's UUID whose section holds the
same hero list; the card was listed (hero, title, NEW) and the 12.88 s clip played in full after the intro, then the Highlights
screen came back. That run's reel was written by another server, with a compressed body (header flags 0x0B: compressed, section,
zstd). This server writes its reels uncompressed (flags 0x02), as the kill cam and the Play of the Game are, and those play in
the match; that the menu's viewer takes an uncompressed reel is HYPOTHESIS, refuted by a Top 5 card that shows the loading
logo and goes back to the menu. Then a compressed body is the next thing to try; it is not written. Also not shown on a client:
- the hero list in the reel's section: the run above had it there and in 25014; retail files (OW2) hold a count of 0 in the
  section and the list only in the highlight file's body, which the client fills from 25014 (INFERRED that either is enough);
- as the score's category GUID (the card's title), as the player's pose at the play (the Play of the
  Game's intro pose; the run above sent the spawn point, forward +Z and up), and the sprays in HeroData (the run above
  sent none and played; retail files carry them, and this server sends them since 2026-11-12);
- a highlight's own messages kept out of the reels (`untapped`): a 25015 in a reel's notices is not known to do anything, and
  `match.reelMessage` still lets 25013 to 25018 into the reels for other senders;
- the wait for the Play of the Game's send (`highlightWait`, 30 s after the game over) on a mode whose end sends none.
The in-game check: two accounts in Quick Play, each gets a kill; after the match Career > Highlights > Today's Top 5 lists one
card for each (hero, title, NEW); a click shows the intro, then about 12 s in first person that end about 2 s after the play,
then the Highlights screen; after a restart of the client the card is still listed.

Seen in a run of the game (2026-11-09, an earlier build of this work with the same highlight code): a Top 5 card and a Recently Captured card both play from the menu in the uncompressed form (flag 0x02) with the hero list in the section. Still not shown: a card after a restart of the client, and the intro pose against retail.

## gap-highlight-capture-request

Recently Captured is answered in the retail form (`match/highlightcapture.go`, DESIGN.md "Replays"), but no client has sent the
request to this server yet. What stands on the client alone (a static read, not run): the capture key sends ClientOutInstance
21622 and reads the answer 25018. The game's instance schemas confirm both
layouts (21622 { i32, i32, f32, f32, i32, bool, string, entity}, 25018 { i32,
 i32, u64[2], bools}), and the wire index of 21622 is ClientOutInstance's (offset 22). An earlier
reading named 25700 to 25707 for the request; 25700 is the card vote here (`match.CardVote`). Open:
- what 21622's, and hold (INFERRED: the two f32 a window; every accepted request
  logs them). The capture is the requester's last 12 s whatever they say (`captureTicks`);
- that 25015 must follow 25018 (INFERRED from the code: 25018's opens a request that the kind 3 reel of its UUID completes,
  25015 opens the pending highlight the reel is stored in); a card listed twice would refute it;
- that a round is a playing phase of the mode (the mode's playing message, `captureRound`), and the limits' counting when a
  capture is refused or its cut finds nothing (counted as given);
- the capture key's default binding: not found in the install's data; read it from Options > Controls before the test.
The in-game check: in a match press the capture key; "Highlight requested!" shows, then "Highlight received!" within a second;
the fourth press in a round shows "Highlight limit reached!"; after the match Career > Highlights > Recently Captured lists the
captures, and one plays the 12 s before its press from the player's own view.

Seen in a run of the game (2026-11-09, an earlier build of this work with the same highlight code): the capture key (F9) sends 21622 with -1, 12.0, -10.0, 0 (INFERRED: the window's length and its start before the press); the capture is listed and plays. One press was followed by a second 21622 8 s later (HYPOTHESIS: the client asks again when "Highlight received!" does not come in time); not settled.

## gap-decals-on-entities

Seismic Slam's landing V and ring (cosmetic 0x1B69, effect 0x1DB6) and its landing cracks (0x1C9A) draw on the floor and
on map props such as Dorado's parked car, but not on the Dorado payload (entity definition 0x2738). Observed in
live testing on 2026-11-12; no server-side cause was found.
- The decals are deferred decals. The projection queries the map's static receiver tree (scene+632, built
  from the map chunk at load) and adds the deferred decal once. The payload is an entity of the map's ENTITY chunk
  (0x80000000 | its index), whose model the client builds as an entity, so it is not in that tree: neither its cells nor
  its list of 142 map-level models (tree) hold anything at the payload. That list is filled only by
  (its one caller, the tree's load): it walks the map chunk's model records ([chunk +776]) and adds the
  instances of type 1, dynamic map models, which TargetsDynamic decals reach. No entity is ever added, and the payload's
  definition 0x2738 is an ENTITY chunk object, not one of those records.
- The second query (over the scene's entity quadtrees, visitor, run when the query word has 0x20 and
  0x80) is the decal path onto entities: it takes entries whose render object byte has 0x01 (copied into the
  quadtree entry's byte at and, tested again by the visitor /), an entity with
  hit volumes. is the byte's only writer, and 0x01 is passed only at in the hit-volume builder
  after it counts at least one hit shape (none jumps past it). The model setter builds the
  hit-volume list [component ] (props.ModelHitShapes) only when the model's word +312 has bit 4; MEASURED, 2 of 1856
  model components had it (the hero bodies). The payload's model
  0x0D000000000026EF has no hit volume and no impact model (and King's Row's 0x209A neither; 71 of the 1061 definitions
  with a model have some: heroes, turrets, barriers), so the ring's skinned and dynamic targets are bodies, and no data
  the server sends gives the payload any.
- Hand cannon impact marks show on the car roof and the floor and nothing on the payload, so the payload takes no decal
  of any kind. The shots do not pass through it: the client's own world-hit handler names the payload entity
  at its tank top (y 2.92, normal up), spawns the impact effect 0x300000000000A16 into the same scene as the floor's
  (which shows), and projects its decals at the hit point (6.0, 2.95, 6.16), where no receiver is found. The server's
  shot rays (category 0x40, sweeps 0x18 and 0x58) also stop on the payload's mesh.
- Ruled out, each with no change on screen: the payload render object's dynamic bit (0x40000000000, set every frame by
   while its model plays animations) forced off; its quadtree entry's bit 0x10 forced on; its receiver group
  bit 0x4000 forced on; the decal's RespectsContactContext bit cleared; the outline render mode blanked.
- The V's box is 3 m along the up axis (effect 0x1DB6's constant curves: 3.0, 4.5, 6.0 and the 3.75 offset), anchored
  at the landing point. On the payload's tank top (2.98, the client's own finder agrees) the street is 3.17 m below,
  out of the box. Raising the extent to 12 m in memory drew the V on the street around the payload, still not on it.
- The effect's context byte (written only through) does not open another path: for templates with 0x400
  (the ring 0x7FF, the cracks 0x7D3) value 1 drops the entity targets and adds the receiver-less deferred decal at once
  2 drops the dynamic and opaque targets, 3 the static and opaque ones. The receiver-less decal is the one
  the 12 m test drew on the street and not on the payload.
- INFERRED from the client code and the install's data above: the retail client draws the same (no slam decal on the
  payload body); refuted by a retail capture showing the V, ring or cracks on it. The slam's other effects play there:
  MEASURED, the client spawns the same eight effects (0x1C9A, 0x1BA9 twice, 0x1DC4, 0x1E66, 0x24BB, 0x005, 0x21BC) into
  the same scene for a slam on the payload and one on the floor; what shows on the floor is 0x1C9A's decals.

## gap-doomfist-moving-platforms

Two tester reports, 2026-11-25, with no logs: "no slam VFX on moving platforms sometimes" and "ult cam sent above the sky
box when trying to land on moving platforms". Benched on Dorado's payload cart while it moves (a second attacker pushes
it: Meteor Strike phases Doomfist out, so he alone does not), `match/doomfist_cart_test.go`.

- Seismic Slam. Every slam that lands on the moving cart begins its impact on the server: 0xB27 #59 = 3 (n24 after the
  jump n1, n25 after the dive n18), then the wave s44 (n95, effect 0x1DD9) 7 or 8 ticks later, the same as on the street
  (20 ground slams and 12 air slams in the exploration, 8 in `TestDoomfistsSlamsOntoTheMovingCartBeginTheirImpact`).
  The air slam's finder st6 (n15) is on for 12 to 23 ticks, so the client's own finder runs. So the report is the decal
  case of gap-decals-on-entities: the V, the ring and the cracks are deferred decals, and the cart takes none. "Sometimes"
  is a slam that lands on the cart against one that lands next to it. Not changed. Only a retail capture can settle it.
- Meteor Strike. Not reproduced on the server. The body never leaves the map. Its highest point is the column's reach
  (0xC51 n70, 10 m, or 20 m while the button 29 is held, n63 #10906). Every record that names the cart keeps a place in
  the cart's frame (`TestMeteorStrikeOntoTheMovingCartKeepsTheBodyInTheMap`). A loop was found. The landing casts (n124,
  n123) give #431 as a world point at the press (n125). Then the cart carries the body away from it. The switch n87
  (`#10906 || distance(owner, #431) > 0.5`) reads the owner's place, so it is polled every update. It begins WaitForServer n180 and the teleport n9 to #431 again each time the body is 0.5 m away: up to 5
  times in 1.3 s on a cart at 1.5 m/s. In the air (the cart gone from under #431) the teleport holds the body there
  until the dive n28 ends (n27: velocity cap 0), and it pulls him back up while he falls, until the ability ends.
  INFERRED: the retail client and server run the same loop. The graph and the poll are the client's, and the client's
  teleport puts a world point into the parent's frame as the server does. Each new begin of n9
  restarts the client's view slide (payload reader: the path's end offset is the old end less the new).
  earlier tooling recorded a view that slid from the world's origin when n9 began again (2026-10-30). That is a lead for the
  camera, not a proof.
- Game test, 2026-11-25 (`tools/autotest/dm2_meteor_cart.txt`, King's Row's cart pushed by an `ally,follow` Reinhardt;
  7 runs, 0 and 120 ms; OW174_TPTRACE and OW174_STATE_TRACE; screen grabs through the aim's end, the teleports and the
  landing). The sky view did not show. What did:
  - The loop is live. Run 6 c1 (120 ms): the teleport began 4 times in 1 s, each to the same world point. From the
    landing on, the body's records are in the cart's frame ((0.50, 0.90, 1.01), then 0.5 m further back each re-begin).
  - Every client begin read the payload's start (tptrace `mirror after... got 1`, from = the body). Nothing slid from
    the origin.
  - The landing point differs where the cart rolled into the phased body (the body is no obstacle then, and the cart
    does not carry it during the aim). The sphere (0.7 m) starts 0.58 to 0.61 m from the cart. The client's #10971 is
    then bit-equal to the start #7138, and the server's is the cart-face contact. The client's ray (#10973) meets the
    cart 0.18 m under the start, and the server's meets it 0.74 m under. So #431 is 0.24 m higher on the server (run 7
    frame 8084). INFERRED: the two carts were not in the same place.
  - Run 5 f3: the cart rolled over the aimed point, and the aim camera was inside the cart's mesh (black backfaces).
  - Volskaya's moving platform (the testers' "moveable thing that goes around the map": placeable 89, entity 0x800001DB,
    a 138 m loop at y 2.29 between the points, 5 m/s; `tools/autotest/dm3_meteor_volskaya.txt`, match.snapshot now lists
    the path followers). Two Meteor Strikes ridden from it, aimed with right click held (zoom out, #10906) and landed
    with both buttons down, and one without right click, at 4 ms. Each landing began the teleport once. The views were
    normal: the zoomed-out aim beside the factory's walls, and then the ride under the overpass.
  - `tools/autotest/dm4_platform_onto_volskaya.txt`, 120 ms, the same platform. Seismic Slam: 8 slams from its deck. The
    7 that landed on the deck began the impact (0xB27 states 36 to 68, then the wave 32/33/37/38 6 or 7 ticks later), and
    the client showed the burst and the blue cracks on the deck in each (faint in two: debris in front, an overhead beam).
    The eighth, aimed ahead as the platform turned, left the deck and fell into the pit beside the track: no landing, so no
    impact; the client predicted the same (no move_mismatch row). So on this platform, unlike Dorado's payload, the cracks
    show. A slam that lands on the deck was never seen without its effects.
  - Meteor Strike, put ahead of the platform and aimed while it drove under (right click held). Two of three aims looked
    normal and landed on it. In the third, cast under the station roof, the rise stopped at the roof (y 6.1, the station
    floor 2.2), and the aim camera, above the body, showed the roof's top as a flat blue plane for about 0.5 s while the
    platform passed. The client's camera does that from the body's place, which the server and client agree on after the
    rise. That cast came 0.2 s after an admin teleport, so the rise itself began 1.2 m apart (a test artifact).
  - The client poses the platform about 0.65 m (130 ms) behind the server's tick at 120 ms: `match.clock` already poses
    path followers at that view time for each command, so the bodies agree. Only match.snapshot (the admin view) gives the
    tick's pose.
  - Next: a capture from a tester (map, platform, when the view leaves: in the aim or after the landing, ping), or the
    server's inputs recording of such a match.
- Fixed 2026-11-26: the column's height over a platform that passes under it. In dm3 z1 the hover over Volskaya's pit was
  60 move_mismatch rows (frames 5018-5077): the client's feet at 17.389, the server's at 14.859. Platform 0x80000534
  (placeable 1332, one of the six followers on the pit loop) passed under the column. The client's floor cast
  (+ 1 = 21 m below the middle) met its deck at y 1.9 and the body rose to the ceiling. The barred query is not the
  cause: a DLL probe of and its cast showed it false at every call of the pass, with its cast on the
  pit floor (-4.16). The server's casts met only the objects the tick asked for, those within 6 m of feet 19 m up. Class
  13's step now asks for the objects within its casts' reach (`topDownStep`, `TestTopDownStepMeetsAnObjectFarBelow`).
  Game check, dm3 at 4 ms: z1's hover had 0 rows, and the run had 240 move_mismatch rows, down from 311. Open: after the
  platform has gone, the server stays up, because the pit floor is out of the 21 m reach from 17.4. The recorded client came
  down at 5078, but it had been corrected to the server's 14.859 at every snapshot of the pass. With the server up, the
  client agreed until the landing (no row).
- Fixed 2026-11-26: a rider's spring on the pit platforms. Of dm3's 240 move_mismatch rows, about 215 were spring rows
  31 frames each time a platform tilted. The client loops the platforms' idle animation (definition
  0x516: 12 cm of bob and 2.3 degrees of tilt on node 1 over 2 s) and keeps the rider in that node's frame. Past about
  1.2 degrees of tilt its rider at local z 1.65 drops 11 cm onto the deck's bevelled edge. The server held the mean pose
  (`graph.Store.IdlePose`), so its deck stood still. Move dump `OW174_MOVEDUMP=6185:6245`, run 20261126-141047: the
  client's node frame follows the loop at the match clock to 3.5 mm RMS. The server now loops a carrier's idle animation
  (`graphmap.idleClipOf`, decoder 117; `match.solid.idleAt`). Its rays meet the node-hung shapes in their node frames
  (`collision.ObjectBody.Frames`). A loop that stands apart from the mean pose keeps the mean pose (`idleNearMean`).
  Tests: `TestAnIdleLoopPosesTheFramesAtTheClocksTimeInTheLoop`, `TestARayMeetsAShapeWhereItsNodeFrameHasIt`. Game check,
  dm3: 68 move_mismatch rows, down from 246; spring rows 38, down from 215 (run 20261126-145625). Open: the spring
  rows left agree on the place and differ in the spring's last bits (3 steps of its 1/32768 grid) and in the speed by
  about 0.007 m/s, for up to 9 frames where a tilt begins or ends. Not the loop's phase: replayed with the loop's clock
  shifted, 0 ms matched the client best (240 of 266 frames exact), the same within 0.5 ms either way, and 1 ms or more moved
  the drop by a frame. Next: the client's sampling of the clip, or the hull's lag behind the node frame
  (`hullLagOf` for doors).

## gap-slam-onto-breakable

Tester report, 2026-11-26: "slam cancels over breakable objects". From 2026-11-26 (late) to 2026-12-06 the server did what the
client code does: the dive went on to the point and the impact played in the air. From 2026-12-06 to 2026-12-07 the stop
below was the default (the user, 2026-12-06: "i dont think its in the client code but its how its supposed to be"). Since
2026-12-07 the client's way is the default again (the user: "it shouldnt stop when the prop breaks").
`openwatch admin switch OW174_FLIGHT_LOST_GROUND on` turns the stop on.

- The fault (game runs 20261126-152247 and -155019 at a 150 ms round trip, and the bench): an air Seismic Slam aimed onto
  one of Dorado's planters (model 0x25AD, definition 0x1233) ended in the air at the planter's top, and Doomfist then fell
  1 to 3 m. The finder (0xB27 n15) puts #431 on the planter's top. The dive's PhysicsExplosion n145 (30 Hz, radius 2, prop
  damage 30) breaks the planter through `match.blastProps` 3 to 8 ticks before the MoveTo n18 comes to #431. n18 then arrived
  at a point in the air, n25 set #59 = 3, and the impact played there.
- Why the client's way is the default (CODE): the client's flight ends only at the destination or when it makes
  no progress. A flight that follows an entity keeps its last destination when the entity's frame is not found (leaves the point as it is without a matrix). The client's blast cannot break the planter (see "Ruled out" below),
  so only the server breaks it, and the retail server runs the same flight code. The finder's filter (ray type 0x10C, reject
  tag 0x0D60000000000354) does not skip the planter: that tag is on definitions 0x15E6, 0x15E7, 0x1E9B, 0x1FDA and 0x3DCF.
- MEASURED that the client agrees: run 20261126-152247 (worktree agent-a24f9fd7fdad9f148, a server with no stop) slammed
  onto the planter after the teleport at frame 6545. The dive's blast broke the planter (15:24:21.709) and the impact broke
  3 props (15:24:21.967). The client's prediction gave no movement row from frame 6571 to the next teleport. The only
  rows are at the dive's start, before the break. The slam before it has the same row.
- Not the client's yet: the finder's m_out_surfaceEntity (#1883). The client writes the entity id of any object the
  finder's hit names (-: `[hit + 0xB0]`, written through), and the invalid entity only when the
  hit has no object. The server writes a carrier only (`nodes.placementAim.holdTick`). For a planter, whose
  break is a placeable bit and not a moving frame, the flight is the same either way.
- The stop, off by default (`OW174_FLIGHT_LOST_GROUND on` turns it on): `mover.StopOnLostGround`. A held MoveTo flight to a fixed point (no m_destinationEntity) that stood on a breakable prop that stands still (no route, no riders: King's Row's looping 0x1A5D props and the carrying breakables of Storm Rising and Rialto fly on) when
  it was hung (`mover.propUnder`: a small sphere swept down against the map objects there meets a shape with
  `contacts.StaticShape.Prop`) stops when no ground is under that point (`pullGroundLost`: the probe's map ray, and the same
  sweep). Only a prop: a flight to a point on the payload cart that rolls on or on a made entity that expires (an ice wall's
  piece) flies on, as the client's does (Graviton Surge, the grapple, Swift Strike; `TestAFlightStopsForLostGroundOnlyWhenABreakablePropBroke`). The MoveTo then takes its abort (n18's m_onAbortPlug), which the graph made for this case.
  n127's MovementMod keeps the dive's anim and blast, and starts the impact (n121) when the body lands (n123: #417). If he
  does not land, n119 stops the ability after 5 s. The client's own flight ends only at the destination or when it
  makes no progress. So the owner's client, which sees the planter whole until the server's break reaches it, predicts the
  arrival and is corrected. Game run 20261126-165703 (dz9, a1): the dive starts at frame 6149, the planter (placeable 1964)
  breaks at about 6166, n18 aborts at 6168 into n127, and the impact plays on the street at 6206. The abort costs one movement
  episode of 2 rows (6168 and 6170: the client still has the pull block, 0.78 m) and 3 trigger-only state rollbacks at 6175
  and 6176. The real rollbacks of the window are at the dive's start and the impact.
- Tests: `TestAnAirSlamOntoADoradoPlanterLandsOnTheStreet`. Its `client` case runs the default and wants the impact in the air
  (y 2.73 over the planter's foot at 1.83). Its `lost-ground` case sets the switch on and wants the impact on the street (y -0.02).
- Not done: a retail recording of an air slam onto a planter. Case a2 of dz9 (planter 385 near (-8.4, 11.3)) does not abort
  (runs 20261126-165703 and -181637). Its screenshots show why: the finder's target is on the street beside the planter, not
  on the planter. The MoveTo ends at that point and the impact plays on the street (run 181637: MoveTo 6839 to 6872).
- Ruled out: keeping physics blasts off the planters. The client's blast (include 0x1100) meets a breakable part
  only if its category is 0x100 or 0x1000 (builder at: m_wholeBodyType, m_server, model
   bit 4). The planter's made parts and Storm Rising's arrival gate 0x2F73 both leave m_wholeBodyType and m_server
  unset. The gate must break by its own class-10 PhysicsExplosion (`TestAStormRisingGateKickedOpenBreaksByItsBlast`), so the
  data does not tell the planter from the gate.
- A second difference, now closed: the server measured a blast's break distance to the prop's whole AABB, the client
   to the closest point of each zone's body. MEASURED: the dive's blast at (-18.46, 4.88, -4.25) broke
  the planter 1.23 m from its box while every shape was over 2 m away. The server now measures to the closest point of the
  prop's collision shapes (props.go `blastGap`, `contacts.Gap`; `TestABlastBreaksAPropByItsShapesNotItsBox`). The planter
  breaks 2 ticks later (feet at 4.08, not 4.88), still 4 ticks before the dive comes to the rim, so this alone does not
  end the in-air impact; the stop (switch `on`) does. HYPOTHESIS: a zone's body is the prop's collision shapes; refuted by a blast the client's
  prop takes beyond them. A solid with no shapes keeps its box (a test's own panel; none of Dorado's 443 props).
- Aiming over a standing breakable prop, now closed: on Rialto's first point the server's finder cancelled air slams that
  the client took over the quay's breakable railing (definition 0x1F31, bit 176; user, 2026-12-07: "it's when ur on the same
  level as the fence it cancels when it shouldnt"). MEASURED in live testing (2026-12-07) on the
  FindGround update: the client's finder found the terrace behind the railing, (76.58, 3.77, -11.49), every frame,
  and none of its casts made an entity decision on the railing. The server's view sweep met the railing's top rail, the
  candidates and samples beside it found no floor, and the release cancelled the slam. The view sweep now passes the standing
  breakable props' shapes (`placement.Cast.PassProps`, `contacts.StaticShape.Breakable`); the samples' down sweeps still meet
  those with a scene shape (below), so a slam aimed onto a planter's top still finds it. `TestAnAirSlamOverRialtosCanalRailingFindsTheTerraceBehindIt`.
  HYPOTHESIS: the client's view sweep passes every breakable prop, through the finder filter's reject mask 5 on the
  prop bodies' scene word; which bits of a breakable's word are set is not read. Refuted by a client slam that stops on
  the face of a standing breakable prop with nothing behind it.
- Aiming at the top of a standing breakable prop, closed 2026-12-08 (user: "doomfist still can't slam into breakable it
  cancels his slam"). The view sweep passed the prop, but the candidates' sweeps, the sight rays and the fit
   still met it: the floor at its foot was hidden by it or had no room beside it, and the release cancelled the slam.
  MEASURED, autotest 20261208-174848-sl2 (r2), Rialto's balcony railing 0x1F2F (bit 43): the client's ring sat on the floor
  at the railing's foot and the client dived (rows 5388..5390 carry the pull block) while the server cancelled; run
  20261208-175630 with the fix: both dive. Those casts now pass the standing props too (`placement` passProps; a ray's
  `PassProps` is cast on the world with `objectLayer.skipProps`); the samples' drops still meet them (the planter's top). A bench
  sweep of the air slam aimed at every standing prop's top on 8 maps from 4 sides: 172 aims the prop cancelled before, 7 after.
  `TestAnAirSlamAtABalconyRailingFindsTheFloorAtItsFoot`. HYPOTHESIS as above, for these casts too.
- The point on a railing's top edge, closed 2026-12-23 (user: "doom slam into props he sometimes instead of phasing lands on
  top"). MEASURED, a live Rialto match played again from its recording: at tick 150425 a slam's point was on the top edge of
  railing 0x1F2F (y 5.79), its impact played there in the air and Doomfist fell 1 m. A sample's down sweep had met the railing.
  The samples' sweeps and the rays now pass a prop none of whose shapes has the scene category bit 0x01
  (`placement.Cast.PassUnscened`, `contacts.StaticShape.Unscened`, `collision.Scene`); the same slam then ends on the floor
  behind it. INFERRED from the data: railings 0x1F31 and 0x1F2F, which every cast of the client's finder passed, have shapes in
  the categories 0x175A only, and planter 0x1FDF, whose top it took, has 0x01 too; the client's test is not read. Refuted by a
  client slam onto such a railing's top edge. `TestNoAirSlamAimsOntoARailingsTopEdge`. The finder is shared, so this holds for every
  ability aimed with it (`placement.FindAim`: Shadow Step, Ice Wall, Symmetra's teleporter, D.Va's matrix, Sigma's Flux), not the slam
  alone: none of them takes a point on such a railing or loses its sight to one. Not checked against the client for those.

## gap-air-slam-late-landing

The owner frames near a change the owner's client makes by itself go as acks (C = 0), though they change something: the
landing window (`driver/landing.go`, after earlier tooling's driver/delta.go). A is a MoveTo flight's arrival, or the begin
of a held ability that a timer the client runs frees; L is how far behind its owner frames the client steps
(Stream.ApplyLead). A frame with a CmFD in [A - L, A - 1] goes as an ack, its changes held (Stream.hold) until a later
data frame carries them. The client undoes every predicted record at a C = 1 frame and its replay steps no mover
so a C = 1 frame from before A that it applies after A took the
landing back (earlier tooling, 2026-10-31 19:26 under OW174_FRAME_BURST 4: the landing on at A and A + 1, the flight again at
A + 2). INFERRED: that retail sent no C = 1 frame there; no 1.74 capture shows it.
- A/B in the game: `openwatch admin switch OW174_LANDING_HOLD 0` turns the window off (the frames go by the plain rule,
  Stream.mayAck and ownerUnchanged); `openwatch admin switch OW174_FRAME_BURST N` sends the owner frames N at a time in
  one datagram, as a slow link does (TestTheLandingHoldSwitchTurnsTheWindowOff).
- Open trade-off, not changed: an ack tells the client its prediction held, so a state only the client predicted (a press
  the server refused, a hit or a landing only its own collision found) stays on its screen until the next C = 1 frame, at
  most the ack run (AckRun, 20 command frames, 320 ms; shorter on a long lead). With every frame C = 1, as on main before
  this port, a C = 1 frame undid it a round trip later. A C = 1 frame on each button edge would undo a refused press at
  once, but one read late takes a predicted landing back (above), so pressing during a slam would bring the late landing
  back.
- Owner frame size, MEASURED 2026-11-12 against main (a temporary bench: every hero on the Practice Range, 650 ticks over
  primary, secondary, both abilities and ultimate, every chunk acknowledged at once): no hero's owner chunks are larger,
  8.33 M bits against 11.66 M in all (-28.5%). Baptiste, D.Va, Orisa, Symmetra and Zarya get no acks (a value of theirs
  changes every frame), the same bits as on main. The key replays (TestTheKeysKeepTheirPins) give the same counts on main
  and this branch for every hero and graph.
- Not game-checked on this branch: the window, the burst switch, and the acks with any hero but Doomfist.

## gap-uprising-mission

Uprising's story (docs/UPRISING.md) plays from its own graphs; what the server adds where the client holds no code is INFERRED:
- the units: a CreateEntity of a hero (`m_aiHero`, 0xD1C n13) makes the hero's body on its controller (the body's default or
  the node's m_controllerDef: 0x1AA1, 0x196B, 0x196C), which runs its own graphs (0xD80, 0xE5C...) on the AI engine (the
  earlier restoration; the hand switch that made each an AI player of the server's AI, `Settings.HandUnits`, is deleted).
  The engine's answers to the AI states are the server's (the board's U1 to U4). MEASURED: 0xE5E's server-only watch hides
  the server's copy of every unit body for its whole life by the controller's #10147 (0xD80 stacks it true 0.1 s in), so the
  server counts the body as no obstacle; whether the game's server did the same is open. A made body's create
  (`madeHost.BodyCreate`) carries the master player's skin only, so the OR14s and Bastions come without the skin their wave
  names (0xD1C's m_aiSkinTheme, kept on the entity): `TestUprisingsFinalYardIsWonOnceItsOR14sFall` fails on it;
- the point finder with no registered places samples the map's walkable set within its radius and cone
  (`nodes/pointfinder.go`, `match.walkableAround`); a match without the map's navigation finds no point, and its waves make
  nothing there; the scorers other than the distance envelope score nothing;
- the hero select's start once every player picked (#8613), as for Retribution.
Seen live before the fix, cause found: the hero select offered the skin picker and showed the hero in its Classic skin (0x288B n61
hides the picker when the client's STUConfigVarGetOverriddenSkinThemeForHero, evaluator over, finds the
ruleset's forced skin for the local player's team). The mode entity's component 114 field 2 was 0 on this path and in Retribution:
the client's game struct getter compares it with the setup's and on the difference calls
which clears the ruleset and stores the 0 into, so the lookup found no ruleset. Now field 2 is
the setup's ruleset in every match (`gameModeCreate`; `TestTheModeEntityCarriesTheGameSetupsRuleset`). What the server sends at the
select is each source the client reads (`TestUprisingsHeroSelectSendsEverySourceOfTheStorySkin`,
`TestEveryMissionsHeroSelectNamesTheRulesetThatForcesItsSkins`: field 2 and the story ruleset, whose team 0 forces each
story hero's skin; the player's entity with filter bit 23, team 0). The forced skins of the three missions are each in their hero's
m_skinThemes, which requires (DATA, every STUHero record read by static analysis). The install's resource graph loads the
ruleset 0x61 (and Retribution's 0x8D) through the front end's queue card package 077:DA alone
(`TestTheStoryRulesetsAreHeldOnlyByTheQueueCardPackage`); static analysis read that the match set-up's release does not drop 077:DA,
so the tree's residency model, which releases it, is contradicted there. Open, the client's: whether the ruleset is resident at the
select (looks it up through, which loads nothing on a miss), the select's hero variable #14152 (client-only) and
whether the local player entity is the 20302 entity. To be seen by the owner: the story heroes in the mission's appearances at the
hero select, with no skin picker.
Open: the payload's loss by damage, the yard's time-out, the doors, the voice lines, the objective UI and the end screen are not
checked (UPRISING.md's timeline rows 18, 20, 23-26), and nothing of it is seen in a run of the client.
Uprising with every hero (mode 0x1A) plays the same graphs. Open: a run of the client. Its challenge Glass Cannon doubles the
players' damage (0x2539) and cuts their health to 0.35 (0x2537).
The lava of Molten Cores (0x2535 n0) is not checked.
## gap-storm-rising

Storm Rising plays from its hero select to its win on the bench (docs/STORM-RISING.md, timeline). What is inferred or missing:
the server's PvE spawning system (match/pve_spawning.go, the earlier restoration's; the hand path's match/pvespawn.go now serves
Retribution alone) is the server's own reading of the data, the client having no code for it: the highest-cost table its
activation and required tags admit, bounds on what lives, requests ending with their lifetime, places by the nearest living
player's straight distance capped at 80 m; the A-to-B tracker is that distance to B. Two readings of the hand service are not
the earlier one's, each a skipped test with its finding: the flow begins every card at once (Config.EveryCard,
`TestStormRisingBeginsWithItsFirstCard`), and 0x1B31 n2 spawns in the first second of play rather than once the players come
within its flow window (`TestStormRisingsStreetEncounterBringsItsUnits`). Not done: the vehicles' flights and the
units they carry (they appear at the spawner), the spawn performances and black doors, the requests' extra controller and body
scripts' answers (below), volume-restricted requests whose volume tag no placeable carries (0x770, 0x70C), the
cinematics, bonuses, end board and challenge cards, and every live check.

The units are made by the one maker as made bodies on made controllers (match/pve_spawning.go `makeSpawnUnit`). INFERRED, the
server's own, with what stands near it in the data: the unit is of team 1 and carries its request's job, as a payload script's
CreateEntity names it (0x113F n9: m_explicitSpawnTeam 1, m_spawnJobID); a black door the graphs open
(ManuallyActivateBlackDoors) is a job of its own; a spawn flight's riders are kept at their seats and put down at its stop on the
ground under the seat (the vehicle's 0x11E0 ropes not run, U11); `m_useEncounterCostTowardBudget` false keeps a request's units
out of its lifetime budget (all 75 new-form requests set 1; the 0 ones are the old form's literal budgets 800 / 600 / 400);
STUConfigVarGetAIOwningSpawnFountain is the fountain the unit's request named (m_srcSpawnFountain). WAITING (entities, not the
match): the made entities' world does not ask its host for that class, so 0x193E n47 on a unit's controller reads no value
(`madeHost.SpawnFountain` is ready); and the fountains 0x1B31 names (FindEntity of tags 0x06F3, 0x06F4) are on no placeable the
server makes. The Heavy Assault's minigun now fires at range (`TestInstalledStormRisingHeavyAssaultFiresAtRange`). The
controller's melee distance uses the target's last known position (see `gap-ai-perception`); an empty answer made out-of-range
melees interrupt the weapon. A gunship's rider put down at the stop falls
through the drop-off floor (`TestInstalledStormRisingGunshipFollowsMapRouteAndDropsPassenger`); a made Assassin hears no
knockback (combat's KnockbackReaction is for players only).

The hand stand-ins keyed on Storm Rising's mode and graph numbers are gone; the data decides: the ambush (0x162B on the unit's
controller by its request's dispatch, 0x1B31 n1: n24 sight, n27 facing, n21 the AISoundListener, n13 the allies' alert), its
hold while the garage card runs (0x162B n41 on #20971, which 0x1279 n4's StateStack holds), the hearing of a projectile (every
made controller's sound listeners hear each flight and impact, match/made_hearing.go), the staging order (0x19BD on the
controller, 1B31 n84's 0xC69) and the flights for a vehicle slice of any request. Keys still in the code: the line-up's #7747 gate
(lineup.go) and the card refresh's wait (visibility.go), both on the Storm Rising mode.

## gap-burst-raycast

`STUStatescriptActionBurstRaycast` (slot 9; console) has no implementation: the server leaves the action
as it was. Its two users are graphs 0x16DD n27 (the outside pseudocode names it the turret builder's graph) and 0x240D n31,
each two rings and a sphere of rays (DATA, the shapes `STUStatescriptBurstRaycastRing` and `...Sphere`). What is proven in the
listing: the ray count is the integer reader on the word at a base index, from m_minRays to m_maxRays; every draw of a ray takes the index (ray << 16) + base and the radius
draws the base itself, and the readers keep the low 14 bits, so every ray of every shape draws the
table's one word at base & 0x3FFF; the sphere's rays climb by the golden angle and the client's own asin, the
ring's by bounded draws about 2 pi / n. What is open, so the proven part does not stand alone: the base is the dword
of the object the action's third argument's virtual slot returns, and that object is not named
(STUConfigVarGetFixedRNGInitialIndex, the likely reader of the same index, has no runtime on either build); the segment each
point is cast along (m_castFilter, m_startPosWS, m_losPosWS) and the layout of the hits written to m_out_attachData were not
read; which side runs it is INFERRED (the graph is a hero's synchronized graph, so the owner's client predicts it and the
server runs it too, as the developers' talk says the same script runs on both); has no emulator vectors (static analysis
`emu` cannot set an xmm register). Task: name the context class the action runner passes as its third argument, then read
the cast and the output.

The sub-volley's indices are ported (`combat.burstSeeds`): the weights' base
uint16(5 * w28 + 41 * w) ^ wD8, the volley's seed uint16(0x83 * w) ^ wD8. What the projectile's words and and the
getter 's word are is open (the getter divides by zero when its caller is outside the image, so `emu` cannot run
it): the server takes as the projectile's frame and the other two as 0. No block of the install draws from the weights'
base (one-value ranges, no share of the velocity).

## gap-ai-navigation-facts

The navigation facts an AI controller's graphs ask (`driver/ai_nav.go`, `nav/islands.go`) have no client code (no PC dispatch tables,
no runtime record on the console: the unit AI specification's absence rows), so every answer is the server's, INFERRED from
the class names, their fields and the graphs that ask:

- Islands: the walkable set's parts that the floor walk's step joins (a neighbour column at the same height, one voxel up or
  down), both ways, with no bridge, drop or jump; a node is a leaf of the walkable set (about 1 x 1.4 x 1 m). On Storm Rising's
  map the streets are joined by drops and jumps, so the step alone leaves four large islands (13,758, 9,718, 6,661, 4,887
  nodes); the drops and jumps of `MovementAspect_JumpDown/JumpUp` are U2. Whether a voxel is on the main island is DATA, not
  the flood: its tactical volume's island is one of the map's m_mainIslandIDs (`nav/tactical.go`; the test
  STUConfigVarGetClosestMainIslandSurface makes, PC), so a street of Storm Rising that the step leaves on an island
  of 222 nodes is main ground.
- `GetTacticalVolumeID` / `GetTacticalVolumeCentroid`: the map's tactical volume of a point by the client's lookup (PC
  after the normalization) and the centroid the data holds; that these classes answer with it (and no value for a point
  in no volume) is INFERRED. `TrackFlowProgress` writes the volume of its m_out_position (which place is INFERRED).
- `AICantBeClassifiedToPathArea`: the body stands in no walkable voxel by the client's locate. A body at a wall's
  foot can stand a voxel off the set; the unstick behaviour 0x0C83 counts it only while its pawn's searches or walks fail.
- `AITestNoPathStuckOnSmallIsland`: from an island of at most m_maxIslandNodeSize nodes to a place off it (no m_pathTo: no
  way). The unit of 12 (0x0C83 n17) is not stated anywhere; nodes as leaves are the reading.
- `AIFindDirectionToMainPathIsland`: the enum's order (0 none, 1 forward, 2 forward-left, 3 forward-right, 4 left, 5 right, 6
  back-left, 7 back-right, 8 back) is read from the buttons 0x0C83 n6 presses for each case; the look out m_distanceIncrement
  metres at a time to m_maxDistance, the eight ways in that order, the column's walkable voxel within Nearest's height.
- `GetAIDestination`: the place the host walks the controller's move to; `GetAIPathDestinationPos`: the end of the way the
  host found for the move (dropped when a search fails or a walk gives up); `AIHasSquadDestination` false and
  `GetAISquadDestination` no value: the server forms no squads.
- An AI's press of a move key (FORWARD 7, BACK 8, LEFT 9, RIGHT 10) is full throttle that way (`driver.MoveKeysThrottle`): no
  command bit or action byte names those buttons, so a player's move keys reach the server as throttle.
- `IsPositionOnMainPathIsland` of a mission body (the incapacitation graph 0x125E) is a point on one of the map's authored main
  islands where nothing kills (`missionGround`). Read as safe ground alone, it left a player downed on a ledge or a roof beside
  the way, where no teammate gets to him.
- `GetAIOwningSpawnFountain` (Storm Rising 0x193E n47: 11,684 unanswered asks) is not answered: the fountain is the spawn
  service's to record (`STUECAISpawnFountain`, component 139; `MECAISpawnData`, U9), and the one graph that asks it tests it
  against its local #18872, which no dispatch of 0x1B31 overrides (they override #4993 alone), so an answer changes nothing
  there today.

## gap-ai-path-constraints

What an AI unit's data asks of its way (`nav/rules.go`, `nodes/aspect.go`, `driver/aspects.go`, `match/ai_rules.go`) has no client
code (no PC dispatch tables, no runtime record on the console for `STUStatescriptStateMovementAspect_JumpDown`, `_JumpUp`,
`STUStatescriptStatePathConstraint_DistanceFromTarget`, `_AvoidFear`, `_Distance`, `_BehindWallUpDown`, `PathGoal_BehindWallUpDown`,
`PathGoal_TacticalVolume`, `AIUseSingleGroundRay`, `AIIgnoreStaticObstacles`, `AIIgnorePointLocker`), and the map's navigation is a voxel
grid with no link records (`STUAIPathData` {m_cellData, m_cellBytes, m_collisionCRC, m_pathDataVersion}: no drop, jump or ladder
kinds), so every reading is the server's, INFERRED from names and fields:

- `m_maxJumpHeight` of a JumpDown that is on bounds how far down a gap's landing may lie, of a JumpUp how far up a jump may land.
  A walker with an AI whose data names no JumpUp still takes the 0.7 m rise (two voxels) the mover walks up; one that names no
  JumpDown drops one voxel. When two of one class are on, the latest decides; a controller's graphs decide over its pawn's.
  Uprising's units hold theirs in body graphs (0x0D1D n110, 3 m; the hero bodies' 0x08B6 n20, 99 m, while the controller's
  #32581 is unset): both are on for an OR14 or a Bastion, and which came last decides.
- A walker with no AI data (a filler bot, Retribution's hand-driven units, a hero bot) keeps the stand-ins: `BridgeDrop` 12 voxels
  down, `JumpRiseTop` 4 up. `BridgeColumns` and `JumpColumns` stay stand-ins for everyone (no data names a reach), as do the walk's
  clearance radius of 0.5 m and its jump presses (`Match.hop`: 0.6 to 1.7 m), so a way that rises more than the mover can jump (the
  Assassin's 5 m) is followed only as far as the walk gets.
- The search expands one gap edge per way out of a voxel: a landing first, a jump only where no landing is found that way. With a
  deep drop allowed a ledge the walker could jump up to can hide behind a landing below it (seen on Retribution's map with 99 m down
  and 5 m up); next step: expand both.
- A distance-from-target constraint (m_usage PATHFIND) is the upright cylinder of m_radius round m_targetPos, m_height up and down;
  a step into it costs its length times one plus an extra cost growing from m_minExtraCost at the rim to m_maxExtraCost at the
  centre; m_rejectInside keeps the way out and a start inside it has no way (CONSTRAINT_INITIAL_REJECTION, a value of the enum
  `STUAIPathFindFailureReason` the client registers). A way is searched again only when the goal moves, the walk sticks or a door
  changes, not when the constraint's target moves.
- Not read yet: `PathConstraint_AvoidFear` {m_fearCostMultiplier 2 or 10, m_agentTeam} needs a fear map (the enum
  `STUAIPathDataAnnotationType` names FEAR, FEAR_TIME, STATIC_FEAR; where the server takes fear from is not known);
  `PathConstraint_Distance` has no field of its own beyond m_pathingParentStateIndices; `_BehindWallUpDown` (the Trooper 0x102F n169,
  n190: m_extraCost 5, m_refPoint the target, m_wallUpDown 0) and `PathGoal_BehindWallUpDown` (n189, m_maxPreference 15) need a cover
  test against a wall; `AIUseSingleGroundRay` and `AIIgnorePointLocker` are filed
  as requests and read by nothing.
- `AIIgnoreStaticObstacles` (the Detonator's 0xD8D n14, the one graph with it): the way is cut by the doors alone, not by the other
  objects marked for the re-cut (`pathCutsOf`), so the Detonator walks up to the payload it blows up at. That a shut door is no
  static obstacle is INFERRED.
- The made route's destination goals (`match/made_ai_goal*.go`): `PathGoal_PreferZone` takes m_rejectOutside, a flat normal with
  m_forcePlaneNormalToXZ, and m_extraOutsideConeAngleDegrees as a zone within 90 + cone / 2 degrees of the normal (INFERRED: the
  cone's reading); `PathGoal_LOS` looks from the destination's ground raised by m_eyeOffset (1 m with none) to m_lineOfSightPoint
  (else the target) within m_maxDistance, and refuses a destination with no line when m_rejectFailure is set (`driver.SightGoal`).
  Not read: m_highFreqSampleRadius / Min, m_highSampleFrequency, m_castRadius, m_useVoxelCast, m_ignoreEntities (sampling and the
  ray's shape), m_rejectOverAbsolutePitchDegrees (null in every instance). `PathGoal_HintVolume`'s penetration, entity, team and
  pitch fields are read by nothing (the made route has no hint goal; the point search keeps its tag-only reading).
- `PathGoal_TacticalVolume` (0x0D8F n92 / n93, 0x0C0E n13 / n31, 0x0FF3 n4: all reject the unpreferred with a preference of 1):
  on the made route a destination in a volume of m_volumeID / m_volumeList earns m_maxPreference, another is refused
  (`match/made_ai_goal_score.go`); the reading is INFERRED from the fields. `PathGoal_TacticalVisibility` in the point finder is
  read by the volumes' visibility of the data (`nodes/tacticalvis.go`: fail off the main islands, a source sees a candidate at
  m_minimumVisibilityValue or more, m_preferenceAdjustPerVolumeOrEntity per source that sees it); how the inputs combine is
  INFERRED. A mode world answers it only once the host hands it the map's navigation (`modescript.Config.Navigation`).
- Partial ways: the search ends a way that cannot reach its goal at the searched voxel nearest it, and only a search with no way at
  all raises the move's search-failed event. The client registers failure reasons that suggest the server's search failed
  instead (NO_PATH_FOUND_FULL_EXPLORE, NO_PATH_FOUND_MAX_COST, GOAL_INITIAL_REJECTION), which would raise event 1 for an unreachable
  goal; kept as it is (the conservative choice) and written here.
- The mirrored `MECAIMovement.m_curTraversalType` (a byte) is not sent; no PC code reading it is found (static analysis `field-uses
  MECAIMovement --ecs --offset 0x78`: no native access in the index, which sees 92% of the code with function pieces counted).

## gap-ai-controller-shown

Every AI's controller reaches the clients as the client links it to its body, by one mechanism: the training bots' controllers
(`botCreates`), the AI players of a hero no player picks, the mission units of Retribution and Storm Rising
(`npcControllerCreate`, `showAIPossessor`), and the made bodies' controllers of the earlier path (`entities.Set.tellPossession`).
The controller's create carries no component 44; its body goes in 44's three slots by an update once the client has the body.
The client files its possessor table (body -> controller, DB742151) and sets the body's possessor only from 44's "after a
field" listener (CODE; it compares the new primary slot with the held one at and sets 43), which
the update walker runs and a create does not. An AI player's controller is its body's controller definition (m_defaultController,
when the client builds it with 92 and 44) with 26, 75 = the hero and 92 = the hero, as a training bot's; a body that names none
keeps the name-only player entity.

The kill feed reads it (DATA and CODE): a unit's body graph 0x0C18 sends 0x765 at its death only when #10155 is false (n16;
the bodies' overrides: 0 for the Sniper and the Heavy Assault, unset for the Assassin, 1 for the Trooper, the Enforcer, the
Nulltrooper, the Slicer and the Eradicator; the Detonator, Bastion, the OR14 and the other units run no 0x0C18), and the mode's
0x0DEA n4 names the victim by GetEntityName of #11866 = DB742151(body) (the builder reads the controller's 92 at
 and asks the world's naming service) and portrays it by GetHeroIcon of GetEntityHero (component
75 at, else 123). INFERRED: that the naming service gives the unit's own name and that GetHeroIcon has an icon for the
unit heroes 0x1B8, 0x1BA, 0x1BB (neither run); that the centre "ELIMINATED <name>" (0x1FC0, the 25005 victim's GetEntityName),
which read the name-only entity's 29, reads the same name from 92, as it does for the training bots' "Training Bot".

RISK: an earlier round gave the units a possessing player entity and no unit was drawn; a later one sent each unit's controller
with 44 inside its create and was taken back with no reason written. With 44 by an update the client now links the body to the
controller, so the body's 0x0E5E (Stack n9, client-only Watch n16 -> SetGameHideState n17) reads the client's controller's
#10147. The graphs that write it (0x0D80 and 0x142A n20, 0x0E5C n9, none client-only, n20 syncing it to remote clients) run on
the server only: no statescript chunk of a controller is sent (`checkUnitShown`), and a remote instance runs none of its states
on the client. The bodies' creates are unchanged (26 and 51, the same definitions and flags; the snapshots).

The arrival 0x78A (0x0D1C n60, to DB742151(#38)) was never sent on the hand path, where Uprising's units were AI players
(0x0D1C's #9647, the reveal its launch gives, was unset on every wave instance there); that path is deleted with
`Settings.HandUnits`, and Uprising's units are made bodies on their made controllers. Whether n60 sends it on that path is
not checked here.

To be seen by the owner: the feed line with a special's name and portrait ("PLAYER [Cassidy] -> [portrait] SNIPER"), no
line for a Trooper or an Enforcer, "ELIMINATED TROOPER" in the centre, every unit still visible, the arrival animations.

## gap-ai-perception

What a unit sees and whom it picks (unit AI specification C4, batch U3). The per-target table of a controller's AI fire control
(component 70) is read by the client's evaluators of AICanSeeTarget, AITargetNotVisibleTime
AITargetVisibleTime, GetNumVisibleAITargets (bits 0
and 18) and GetClosestAITarget; nothing in the PC build writes it. alternate-platform metadata does (no PC
twin; its offsets are the PC's less 0x10): (the candidates) -> (the writer: health fraction
the IsAlliedTo byte by, two team bytes, the pass's seconds added to the visible clock
 in state 1 or the not-visible one in state 2); / switch the state and zero both clocks;
 erases the records a pass did not reach. The server keeps it (`driver.AIEngine.Perceive`, `expr.AITargetRecord`, now
with the health fraction, which the health selector reads as the console's score does) and every class reads it where
a controller's engine perceives (the made controllers of Uprising, the AI players of Storm Rising; Retribution's hand units and
the Play vs AI fillers keep their own reading). Not yet ported: the team bytes, the dead byte, the sight test of up to five points re-run every 0.15 to 0.3 s, and the health score's own form (rejects on the fraction
clamped to the selector's range, where the server rejects on the raw share; its fields are not mapped). INFERRED,
the server's own, from the classes' names and fields:

- A record is made for every candidate the host lists, seen or not (console calls with no sight test;
  dda31956d), and kept while the host lists the entity (a living foe, an ally when no DoNotPerceiveAllies state is on, an
  entry of a LimitedAIPerceptionList); a record never seen holds the place the host lists it at (INFERRED: the console stores
  the place only on the switch to visible), and its not-visible time runs from its making; is the seconds since last seen,
  0 while seen; the seconds seen without a break. Refuted by a client whose table drops an unseen record, or a graph that
  reads as something else (the Sniper's 0x1127 n51 tests "> 2" of its target).
- The candidates of a pick are the records, seen or not, rated by the selectors and filters of the engage state's slot
  (m_targetingID): the data's TargetSelectorCanSee (a bonus for a seen candidate) and CanSeeTargetFilter (rejecting an unseen one)
  would mean nothing if only seen foes were candidates, so the earlier "a foe is a candidate only while seen" goes. Two that
  score alike: the nearer. With no selector on, every candidate scores 0 and the nearest is taken (stand-in, unchanged in kind).
- AlliesTargetFilter rejects a candidate of the pawn's team at m_rejectAllies; CanSeeTargetFilter an unseen one at
  m_rejectCantSee; TargetSelectorInFOV rates the cosine off the pawn's facing between m_fovBelowDotMinScore and
  m_fovAboveDotMaxScore and rejects below m_rejectBelowDotValue (only the ally Cassidy's 0x0C40 n65 uses it).
- DoNotPerceiveAllies (0x142A n7, 0x0D80 n7, on while the global #7556 is 0): allies are left out of the perception. In the three
  missions it is on for every unit, so no unit perceives an ally.
- SuspendAIPerception: while one is on the pawn sees nothing and a made controller takes no new record (its records stay, their
  not-visible time grows); before, the made path kept its target and the AI-player path dropped it.
- The perception range (console, ported on the made route: `entities.perceptionPass`): a candidate farther than the
  newest OverridePerceptionRange state's m_perceptionRange (10000 with none) is not listed, so its record goes.
  While a SuspendAIPerception request is on, the range is the default: the suspension keeps its records at any range (INFERRED).
- An engage state aims and fires at a target unseen for less than its m_aimAtUnseenTimeLimit (unset on 18 of the units' 20 aim
  states: never at an unseen one; the Heavy Assault's 0x1251 n26 0.5 s). Not read: m_aimAtLastKnownPosAfterTimeLimit (aim at the
  record's place after the limit; 0x1251 n26, the Sniper's 0x1138 n39 with a limit of -2).
- STUConfigVarAIPropPosition, position type 0 (LastKnownPosition), reads the perceiver's stored target position (INFERRED
  from the registered enum name and the per-target table, whose position the console's writes). Position type 1
  (LastDetailedSeenPosition), used by 0x1122 n89, still has no server answer.

Stand-ins that stay (no data): the perception radius (an AI player's 40 m `aiSight`; a made unit has none: its pick takes
from the whole table since b0841283b, where it took no candidate beyond its engage state's reach), the sight ray's ends (the pawn's eye or middle to the target's middle, past
barriers for a made unit: OnlyPerceiveChestHardpoint, on for seven unit types, is read by nothing, as the hard points a unit
without it perceives are not named in the data), a concealed body (hiddenFrom) seen by none. A phased target: the hosts' Foes
leave out a player whose IsPhased (#530, stacked inside the PhaseOut states) is set, as before; an ally of a PhaseOut of m_type
ENEMY_AND_FRIENDLY is left out of a unit's allies (combat's rule). An invincible target stays a candidate: no filter or
selector of the data names damageability, and combat refuses its hits (m_evenIfInvincible).

AI-player sight (`botSight`) uses the console perception cast's filter 0x0690000000000017 (calls, which
loads the asset). Barrier receiver 0x0E9000000000002A passes this cast for both teams. Zarya's Particle Barrier
(0x13F4) uses that receiver. Her graph 0x0244 n8 makes the barrier, n9 runs 0x0256 on it, and 0x0256 n40 marks the barrier
AIUntargetable. On Zarya's body, 0x0244 n20 applies invincibility, and n23 adds tag 0x2EF. Some ability checks reject targets
with this tag (Zenyatta 0x0BBB n60 and n66, and slot 2 selectors in 0x0C40 n43, 0x0C5B n70 and 0x10D1 n47). The AI player's
perception samples one point on the body. The console can check five hard points.

Not modelled: AddBaseTeamPain (Uprising 0x0D1D n7, n10, n20, n22: m_teamPain 1000 to 2500 of the unit, defending team 0: a base the
players' team's TargetSelectorTeamPainFrom would read; which team index 0 is was not read), AIRegisterThreatPosition (Detonator
0x1804 n16, no field; the threat the AvoidFear path constraints would read: path constraints, batch U2), the record's
bits as the client sets them (the hosts' KindHost: a player's body and a bot are characters and participants, a made body a
character).

## gap-navigation-recut

The navigation re-cut (`match/pathcuts.go`, `nav.Grid.IslandsAround`): what the map's doors, breakables and marked objects take
out of the walkable set while they stand. Stated: the developers say the path data system rebuilds the walkable surfaces where a
door opens or a breakable breaks, on server and client (the architecture talk, 00:48:15). DATA: the marks are the components
STUScriptedPathdataInvalidateComponent, STUIdlePathdataInvalidateComponent, STUInferredPathdataInvalidateComponent,
STUMovingPathdataInvalidateComponent (no instance of Moving in the three maps) and a breakable's m_invalidatePathdata (0 on
0x23ED and 0x2F73). CODE: the client keeps no logic in the components (static analysis absence: no runtime record, no dispatch tables); its
Scripted state and force action file the entity for its path data system
which re-bakes its own grid. INFERRED, the server's rule (the re-bake itself is not read):

- An entity with a mark takes out the box round each hull that stops a mover, widened by 0.25 m about and 1 m under, as it stands;
  a box that holds no walkable voxel is left out. Broken, gone or switched off, it takes nothing, at once (0xF65 re-cuts 2 s after
  the kick, n47 -> n46: the server's cut goes at the kick).
- A Scripted entity whose collision animation holds an alias stands, for the cut, in the last pose of that alias's clip, and cuts
  only when that pose leaves its hulls where the model's own pose has them (a box round a single hull cannot keep a doorway open in
  it: Uprising's gate 0x17B6 is one mesh with the same box open and shut). So a door's leaves are not cut while it stands open.
- Idle, Inferred and Moving: the hulls as they stand, built again when they move. When the client's Idle and Inferred re-bake
  is not read ('s branches for components 54 and 52).
- The force action (Uprising 0x0D4B n59, 0x0D57 n190; Storm Rising 0x1954 n129/n131/n133) still does nothing on the server: the
  cut follows the hulls without it. Next step: read 's Scripted branch for when a forced entity's pose
  is taken.
- Storm Rising's arrival doors 0x301A hold no walkable voxel within their hulls: the map's navigation stops at the street, so the
  cut cannot open a way there (`TestStormRisingsArrivalDoorsHoldNoWalkableVoxel`). Storm Rising's gates 0x2F73 (graph 0x1CB7,
  breakable, no mark) stand on 46 to 449 walkable voxels and are not cut: the data marks them for nothing.
- Message 0x844 (received by 0xF65 n29 and 0x1CB7 n29: the door plays the clip its alias param names over the duration param,
  and a voice line) has no sender in the data (`message-flow --unsent`: no variable sender either) and its id is in neither the
  PC image's nor the console executable's bytes (0x741, a sent message, is found in both by the same search). A server-only
  message; its receivers re-cut nothing and hold no #1926, so it is not what lets units out of a door: the server does not
  raise it. INFERRED: the original's spawn service told a door the clip of a unit's arrival through it; 0x7C8, which the server
  sends as 0xF68 n7 does, opens the door already.

## gap-unit-names-and-plates

What the client draws over a unit, read to the end (CODE and DATA; the board, "Names and health bars"):

- The plate is graph 0x0D24 on the body (0x0C18 plays it for a unit, with #14680), every plate state client-only: its presenter
  (state 35, presenter 0x5912) stands while #17852 (an entity other than the local view, not invisible); its visible property
  (0x27A3) is #17850 = #8807 (ForceNameplateVisible) or #9374 or, when STUConfigVarEntityNameplateVisible(body) (console
  : the body's component 43 and its frame stamp, which the native plate pass console writes
  for the bodies the 44 of a component-75 entity names, within STUGenericSettings_Nameplates' range 15 and pixel share), a team
  test. Its name binding 0x1D0 is #17476 = #8812 or GetEntityName(DB742151(GetPetMaster(body) or body)), the controller through
  the possessor table. Its bar is STUStatescriptStateUXHealth (state 51, data entity the body, presenter 0x00C7) while #17548 (the
  local view passes filter 1, or the master's #9539) and #17549 (EntityDamagedRecentlyByLocalPlayer with 5 s, among others) and
  not #31382; the fraction #154 = 1 - #6036, or 0x125E's downed pools.
- The name builder and the naming service (driver.EntityName): an AI's controller is named by its 92's hero,
  that record's m_externalName. Both paths now send it: an AI player's controller (aiControllerCreate) and a made controller
  (entities.Entity.aiHeroComponents); no name of the server's own goes into #8812 (archives.nameTexts removed).
- The server answers STUConfigVarGetEntityName by that order and STUConfigVarHasHighlightStat with no value where the entity's
  record has no component 64.

Open, and INFERRED:
- A unit's body holds no STUPossessableComponent in the data (the playable heroes' bodies, Bastion's, Orisa's, the pets and
  the tutorial's guide do), so the native range test never stamps it and EntityNameplateVisible is false for a unit; no graph
  sends 0xC3C (`message-flow --unsent`) and neither executable holds the id. The plate's visibility therefore still rests on
  the server's own 0xC3C (plateMade, plateUnits, botfire: INFERRED rules), as before; whether the stock server sent 0xC3C or a
  component 43 in a unit's create is not known.
- Not modelled in the server's GetEntityName: the statescript variable 0x0D80000000002FCD (only graph 0x3023 n10 writes it), an
  OverrideAIName name on 92 (the client runs that state: Uprising's 0x0D1D for its tagged bodies), 92's number (never
  sent) and the training hero's numbered name; INFERRED that the client option keeping a whole BattleTag is off.
- The unit's component 29 that plateUnits still sends to a Retribution unit's body (step 5 of the builder for GetEntityName of
  the body itself; the plate does not read it) is the server's own.

## gap-assassin-interrupt

The Assassin's pin (her body's 0x1157 n23) has no timer in the data; it ends when her AI lets go of button 36 (0x1158: #59 = 3,
#14004 = true), on three inputs: 40% of her most combined health lost since her attack began (n21's #13565, n20), message 0xAA3 (0x1460 n34 -> n33 -> 0x1158 n84 -> n87 -> n88; sent by knockback abilities'
graphs, Lucio's 0x0ECA n6 and 0x0CCE n35) and message 0x83A (0x1460 n31 -> n32 -> 0x1158 n83 -> n87 -> n88).

0x83A is raised by no graph of the data (`message-flow 83A`: receivers only, 0x1460 n31, Mercy's 0x006E, the shared hero graph
0x023A n74, Reaper's 0x0075, 0x13AA) and is not emitted by client-side asset graphs. So the original server raised it itself, as it raises 0x3E and 0x11. INFERRED from its receivers (an interrupt every
hero hears, Guardian Angel's flight among them): a movement interrupt the server gives a pushed character. A made body (a unit
on its made controller) is sent 0x83A itself on a push of nonzero impulse (`combat.knockedMessage`, before the carried test, so
the attached Assassin reacts too), and its body graph 0x1460 relays it to its controller as the data does
(TestAMadeBodyPushedIsToldItWasKnocked, TestAMadeAssassinPinsAndAKnockOnHerFreesTheVictim); a player's own body is not sent it.
The AI-player Assassin's hook (`match/unit_interrupt.go`) went with those units and combat's interface for it with them. So a teammate's quick melee, whose ModifyHealth carries m_knockbackRings, frees the pinned player
(TestARetributionTeammatesQuickMeleeFreesThePinnedPlayer); the pinned player's own does not (0x1177 holds his #33 at priority 0x15
and his weapon gate #3772 false; TestARetributionPinnedPlayersOwnQuickMeleeDoesNotFreeHim). A stun needs no 0x83A: Cassidy's
Flashbang (0x01E9 n7) explodes with the aura 0x04A...79, whose graph 0x0228 plays the stun 0x224E on its owner on message 0x0F
(n1 -> n7), and 0x224E n33 stacks the target's #33 at priority 0x0C4...15 (level 20 in its 024 record) above the pin's own #33
(0x1157 n12, 0x0C4...02, level -10), so the pin's state n23 ends without her letting go (no blink). The server does this on a made Assassin, and the same for
sleep (Ana's Sleep Dart: aura graph 0x0BDE, then 0x224E), a freeze (Mei's stream: 0x0B77, 0x05E7, then 0x224E) and a hook
(Roadhog's 0x01C9, whose n1 stacks #33 at 0x0C4...15 itself): `match/combat_interrupts_test.go`, each failing with a made
body's strike aura not put (the hook's excepted), beside a bench where the pin holds with nothing done. The earlier "open"
reading aimed at the made entity's place (`entities.Set.Place`), which during the pin stays where she was made while her
mover, which combat hits, is on the victim; aimed at her mover the Flashbang stuns her. 0x0E20 n101 (on 0xAA4)
reaches no #33 stack (a ChaseVar and movement mods only). 0x83A from a stun stays the original server's, unread.

## gap-unit-cover

Where an AI-player unit fought from (`match/aicover.go`, deleted with those units, PLAN-2 step 4.4: a made unit's place is its
controller's graphs' path goals). The client and the data hold no cover scoring (research A5, absent once): the 0x13C3 search the rule once cited is the Assassin's own and the graph runs it (n64 FindEntities, tags 0x54F, no
distance, count or sort; n63 TeleportTo her onto #2235[0] when her cut-scene's #14018 falls; the action PC, console
appends in the world's order). The server now leaves her there: its own table of where her cut-scene's clip left
her (1.3 m off the one Rialto entity tagged 0x54F) is gone. Tag 0x508 (definition 0x176, 191 placeables on Rialto) is read
in the data only by her blink's TrackTargets filters (0x13C3 n53, n68, n118). INFERRED: "first" in a search is the server's entity order (the client's world arrays are not read; one entity carries 0x54F
on Rialto, so the order decides nothing there).

## gap-map-data

Since decoder 108 the graph data keeps every component instance data of every entity placeable of every map, in the generic
form (`graph.Store.Placeables`), every area with its shapes (`MapAreas`), the map asset's record (`MapRecord`) and, as
numbers, the placeables of the other kinds and the client props' `STUModelComponentInstanceData` (`MapCounts`). Nothing in the
server reads the new data yet: the AI hint volumes, dampening areas, idle path-data invalidators, parametric movers, automation
waypoints, level-placed AI metadata, the vehicle spawner systems and the target tags' own areas are held and not acted on.
Open:
- The map record is not STU and its words are not named past (the map's entity), (an asset: a model on most
  maps, an entity definition on Storm Rising's, 0x303E) and the barred height. `STUMap`'s flags (`m_pathdataInvalidateEnabled`,
  `m_disablePathDataBuilding`, `m_replayEnabled`,...) are in no asset of the install; which word of the compiled record holds
  each is not settled (the client copies 0x13C bytes; the readers of the copy are not traced).
- Storm Rising's entity (003:303E, graph 0x1CF7: a lighting override on message 0xDA6) is kept with its graph; no server
  code makes it. Not checked whether the client makes it itself.
- The placeables of kinds 10 and 12 to 14 (chunks 0x0C, 0x0E to 0x10; the client makes a scene component and one unnamed
  component for each), the lights, the effects and the models are counted only:
  none carries instance data, and they are not named past that.
- The in-place reader does not read hash maps or arrays of strings; none occurs in any map's instance data of the install
  (`TestNoInstanceDataClassOfAnyMapIsDropped` reports them map by map), and two entity chunks the install lists are in no
  manifest (0xEEE, 0xF14).

## gap-ai-behaviour-and-aim

How a unit's controller chooses what to do, whom to shoot, how it aims and when it fires, read from the data by the AI engine
(`driver/ai*.go`, `nodes/ai.go`, `entities/`). Every value below the data does not hold is INFERRED, each with what stands near it.

Behaviour choice (`nodes.aiBehaviour.measures`, `nodes.PickBehaviour`, `driver.AIEngine.Choose`). No client code: static analysis `absence`
of STUAIBehaviorUtilityFactor and STUAIBehaviorComponent finds no PC dispatch tables and no alternate-platform metadata record, only their typeinfo
getters; `field-uses` finds no native read of m_globalUtilityCap, m_utilityFactors, m_preConditions, m_currentUtility,
m_maxNormalizedClamp or m_currentScoreInertiaBonus. The client's own behaviour code only takes the select
(event 2: m_behaviorActiveSubgraph, STUAIBehaviorComponent = the state) and deselect (event 1: the subgraph ends,
m_onBehaviorDeactivated, clears). Absent once (a second agent's check is wanted). INFERRED from the names:

- A factor counts only while its m_factorPrecondition holds; its value is m_currentUtility / m_maxExpectedUtility, clamped to
  [m_minNormalizedClamp, m_maxNormalizedClamp] where set (no clamp where unset); the utility is the product, at most
  m_globalUtilityCap. Data: 70 behaviours, 101 factors (23 preconditions, 13 lower and 22 upper clamps), caps 1, 0.95,
  0.98 (0x06FE n45), 0.99 (0x0C88), an expression (0x0C0E).
- The behaviour running now scores its utility plus the controller's m_currentScoreInertiaBonus (0.1 on all 51 controllers), at
  most its cap. If clipping the bonus ties the scores, higher authored utility wins. Storm Rising's 0x19BD n1 can then
  stage a Trooper while its 0x162B n18 (0.94) ambush is running. Other ties keep the running one, else the first that came on.
  Sums in float32 (the data's type): the Trooper's 0x102F n1 running (0.7 + 0.1) ties n50 (0.8) and keeps on.
- OPEN: m_factorBehavior (FACTOR_ALWAYS 0, FACTOR_POSITIVE_ONLY 1 on 5 factors, FACTOR_NEGATIVE_ONLY 2 on 12; on a unit of the
  missions only 0x06FE n45, the OR14 and the yard Bastion) is read as FACTOR_ALWAYS: neither "only raises" nor "only while the
  precondition fails" fits 0x0C7F n2 and 0x06FE n45. m_suppressDuringWarmup (3, AI heroes' 0x0340, 0x0B50, 0x0BA7) is not read.
- The engines made in `match` (a training bot's controller, `botai.go`; a hero bot's or an AI-player unit's, `herobrain.go`)
  take their definition's inertia bonus too (`match.brainEngine`).
Target choice (`entities/targetselect.go`). The selectors and filters have no client code (the role table's evidence: no impl
record, the shared plain state). INFERRED from the names, beside what gap-ai-perception lists:

- RangeEnvelopeTargetFilter (14 nodes): a candidate beyond m_rejectBeyondRange or within m_rejectWithinRange is no target of
  the slot (8 m on 0x00CE n7, 25 m on 0x0DE7 n30, 30 m on three, 10, 45 and 80 m once, two expressions; the near bound 0).
- TargetSelectorSeenTime (0x0BBB n47, 0x0C5B n46): seen, 0 rising to m_maxScore over m_timeForMaxScore seconds in sight;
  unseen, m_maxScore falling to 0 over m_timeFromMaxScoreToNoScore seconds since last seen.
- TargetSelectorHealthPercentage's m_rejectUnderPercentage (one node, 0.75): a candidate under that share is rejected.
- The selectors' weights are summed as they stand (the scripted bonus's m_scriptedModifier 1 to 1000, the Range ramps' 0.01
  to 20, a Property's m_modifierIfTrue -19 to 10000): a held entity named by a ScriptedBonus is one candidate among others on
  the made path. The bot path (`match/botengage.go`, `match/botskill.go`) still lets `driver.AIEngine.KeepsTarget` keep the
  held entity whatever the others score (not this package's files).
- Not read: PetMasterTargetFilter (the hero pets' 0x0070, 0x00CE, 0x0191, 0x153A; not in the role table, so no request) and
  AddBaseTeamPain (Uprising 0x0D1D n7: m_teamPain 1500, m_attackerEntity the owner, m_defendingTeamIndex 0; older mission
  instances 1000 to 2500): no node runs the state (`script/nodes/ai.go` lists it as an AI state with no action) and the
  combat's accumulator is per enemy body, not per defending team. Team pain itself follows the data's settings
  (STUGenericSettings_AITeamEnemyDamageKillData 0x0CA...128: cap 2400, decay 20 a second, +100 for a kill, the kill's bonus
  kept 90 s; no client reader, typeinfo getters only), read by `combat/teampain.go`; how the four combine is INFERRED there
  (decay per second since the last hit, the bonus per kill younger than the timeout, the sum held at the cap).
Aiming and firing (`entities/ai.go` pawnEdges, eyeOf; `driver.AIIntent`, `driver.Engagement`):

- A face-aim fire request with m_onlyIfTargetKnown (all 24 of the data's) presses only while the controller holds a target in
  the request's aim channel and sees it (CODE, the request's own test). The server holds a target for each slot
  that an engage state names, but component 70 tells the clients the main slot only (`Match.fireTargets`): the Witch's staff
  0x006B n6 asks for slot 1 on the client too. Not ported: the facing side of the same test (the match turns a made pawn to its target whether or
  not the request holds).
- An engage state holds its press until the dot product of the pawn's aim with the way it wants to aim reaches the fire
  tolerance (`driver.Engagement.AimTolerance`; the made host answers `entities.AimHost` from its head). CODE, the console
  build's: the tolerance is cosf(angle), cos 10 degrees when that is not positive. INFERRED: that the angle
  is m_targetAngleEpsilonRadians (7 of 82 aim states set it: 0.034, 0.5235, 0.05235), that an unset one takes the factory's
  10 degrees (every Archives unit's aim state), and the comparison's form (the reader of the stored cosine is not found:
  research A1, A1b).
- An engage state's m_minRange (8 on 0x0C7C n17) and m_extraFireCondition (the Heavy Assault's 0x1251 n26 / n29: global
  #9134) hold its press on the made path as `driver.AIEngine.EngageFire` holds the filler's: nearer than the minimum, or the
  condition set and false, no press. The aim states have no client code (static analysis `absence`), so the reading is the names'.
- A unit's sight ray starts at the eye hard point its controller names (STUAITargetingComponent m_eyeHardPoint, 9 of 31
  controllers) where the host places it, else 1 m up the pawn (stand-in, unchanged).
- SuspendAIFiring is the data's own rule (turrets 0x0070 n12, 0x0191 n8 hold the fire input until deployed); the engine
  presses nothing it holds.
- An engaged made pawn's aim turns by alternate-platform metadata turn (`driver.AimTurn`) at its engage state's
  m_yawRadiansPerSecond / m_pitchRadiansPerSecond (INFERRED from the names: the begin that fills the aim object is in neither
  build). An AimLead state aims at the point alternate-platform metadata solves (`driver.AimLeadPoint`): the speed is the
  pawn's weapon graph local the identifier names (10000 when absent), an unset m_leadTargetMultiplier is 1 (INFERRED).
  A made volley's m_aimID selects a fire-control entry (CODE). Its direction uses the state's m_forWeapon
  matching the entry's m_weaponID. The weapon directions share the pawn's turn lag (INFERRED).
- A made shooter's aim point on its target (`match/madefire.go` aimPoint) is the client's (alternate-platform metadata only): the first of
  the perception record's five hard points (0x01, 0x12, 0x14, 0x1F, 0x20; record constructor) whose line from the
  eye meets nothing (perception update by, filter 0x0690000000000017), else the target's place plus 1 m
  . INFERRED: the client re-tests the slots at most every 0.2 s while the target is seen and one at a time on a
  distance-scaled period while it is not; the server tests them each time it aims. The line meets the map and the map objects'
  solids, not the bodies (whether filter 0x...17 meets a body's capsule is not read).
- Not read, and why: AimBallistic (11 states, all in hero AI graphs; console, its quartic and the
  unread cubic): its role is a request, not an engage, so no made unit aims or fires by it. The aim restriction
  (STUAIAimRestrict) is set by none of the data's aim states. AIFaceVector.m_vectorPS (25 states),
  m_aimShouldInheritOrientation, m_aimAtLastKnownPosAfterTimeLimit and the "do not turn" byte of the aim object
  (no named source) are not read.

Timings. The wait between a unit's attempts is graph logic where the data has it: 0x06FE n51 (the OR14 and the yard Bastion)
sets #955 to tuning 0x1A86 + rand x max(0x1A87 - 0x1A86, 0) and waits it out; the made controller answers the tuning from its
profile (0.1 and 1.5 at Normal). No Talon unit's graph reads 0x1A86/0x1A87, though their profiles hold them. A made
controller presses the button its fire control names for the weapon (m_logicalFireButton) and holds it while its engage
state's conditions hold: no burst length is in the data, the weapon's own graph sets the rate and times the burst (the
Trooper's rifle 0x102E: the volley n60 under the wait n54 on local #13213; TestARetributionTroopersVolleyIsOffBetweenBursts on a
made Trooper). The hand path's burst 0.8 s and pause 1.2 s are deleted with the AI-player units.

The Sniper. Her controller graph 0x1127 n1 moves her (envelope 0 to 30 m round her target, rejecting outside, a line of sight
of preference 15); the made path runs it. The hand rule `archives.Perched` (she never walks) is deleted with the AI-player
units.
## gap-surgical-strike-paths

The challenge Surgical Strike is the client's filter on a hit (`combat.onlyCriticalsCode`): a unit's 0x2535 hands the engine the
code value 0x255B (n10 on #28295 -> n9), and the hit routine (slot 12 of the table) makes a hit on a region
whose multiplier is 1.0 strike no one. That table is the handler the projectile component's step runs every component 50
with (stores it and calls per component, flagging its; alternate-platform metadata builds it,
alternate-platform metadata), and, the only code that applies a struck region's multiplier, has for its one
caller; so the server applies the filter to the hitscan rays (`combat.pelletHits`) and to a projectile's direct impact
(`combat.rocketDamage`; TestSurgicalStrikeFiltersAProjectilesDirectImpact). A direct call of slot 12 from the step was not
found (the console's, and their callees to depth 4 in and
: no client check; the client reference hides its indirect calls), so the route into rests on the
multiplier's one caller. Not traced: the explosions, beams and melee, which take no critical; on the server they hurt a unit as
on any other card. The id is loaded at one place in each build (PC, console); an id computed at run time
is not seen by that search. A Trooper takes its critical on this tip: Cassidy's shot at its head 140 (70 at the body), a
Genji shuriken's 58.
## gap-unit-hit-reactions

A unit's hit reactions (STUStatescriptStateAIHitReactions: the Trooper's 0x1231 n6, the Sniper's 0x14D1 n10, the Heavy Assault's
and Nulltrooper's 0xE54 n32, the Eradicator's 0xE75 n5, the Enforcer's 0x142F n4) run on its body and the server picks a reaction
and sends 0x77A (`combat/hitreact.go`). The state class has no client code (no PC dispatch tables, no alternate-platform metadata record; static analysis
`absence`), so the pick, the hold time, the do-not-react filter and the distance window (m_distance as the attacker's distance:
0x35B3 within 6.5 m, the data's only window) are the server's reading of the field names (INFERRED). m_alsoIgnoreDeathReacts is
true on all three entries: the client's default function (CODE) writes it; the second decode of the data and the
second reading zero-fill it. Not read yet:
- m_forAIController (GetPrimaryPossessorEntity of the owner on every unit): no graph hears 0x77A on a controller (receivers 0xE20,
  0xE54, 0xE75 only), so what the controller is told, if anything, is not in the data.
- m_maxDamageHistoryTime: only 0x2596 (0.5 s, Range 20 to 21, a death) on every unit; whether the range then counts the damage of
  the last 0.5 s or something else is not known.
- m_extraEffects (the Trooper's 0x255F only: 0x217C zone LEFT 1, 0x228C zone RIGHT 2, no part label): 0xE20 n4 hears 0x77A's
  0x565 as the effect (n84 begins n83 STUStatescriptStateEffect with it), 0x56D as its m_parentBone and 0x41B as the world place
  n85 makes local to that bone. The server sends none of the three: which side a zone means and which bone are not in the data.
- 0x404, the hit's part labels (0xE20 n4 -> #9571, read by its FindAnimation searches n34, n35, n41, n52 as m_hitPartLabels):
  now sent with the labels of the regions a ray or a projectile's impact struck (`combat.Package.Struck`), found before the
  damage (TestAUnitsHitReactionNamesThePartStruck). A region with no label (a Trooper's body volumes) and a blast or a graph's
  package send none, so 0xE20 then searches with #9571 as it was.
- STUAIHitReaction m_priority (0 or 2 on every unit, STUAIHitReactionPriority) is not read; the pick ranks by m_triggerPriority.
## gap-spawner-performance-reuse

A spawner plays a one-shot performance (STUAISpawnPerformance m_oneShotPerformance) once and any other not again until
m_delayBeforeReuse seconds after it last did (`match/pve_spawning.go performanceReady`). INFERRED from the field names: no client
code reads either field and no graph names them. Whether "once" is per spawner (as here) or per match, and whether the delay runs
from the performance's start (as here) or its last actor, is not known.


## gap-held-volley-window

A server-run shooter's weapon volley (a made entity's, a training bot's: `observers.VolleyHolder`) is told on to the other
clients past its end, through the command frame after the one it ended in, which carries the shot records of its last shots
(`observers.volleyHeld`). That the client needs the volley on when a record arrives is the client's (key, replay
 through, see `entities.Entity.HoldVolleys`); the length of the hold is INFERRED from when this server
sends a record (the frame after the statescript frame that fired it): whether the client keeps a volley's record after the
state's end, so that no hold past the end is needed, is not read. Held for good before, a made Trooper's rifle (0x102E
state 23) stayed on in every client's copy between its bursts and after its death.

## gap-lineup-hud-hide

At a mission's line-up the server holds the HUD's hide, message 0x717, so the TEAM SCORE panel is not drawn before play
(`match/lineup.go stepLineupHide`). INFERRED, the server's own step: the original's frames show Storm Rising's line-up without
the panel twice and Retribution's without it in one recording and with it in another, while every graph and screen on the
panel's path is the same bytes in every build read; no graph of the data holds 0x717 at a line-up. The hold is the mode's
stage graph's own remote send of 0x717 with nothing under it (0x100B n224, 0x197B n167, uid 674; the data begins it only at the
end), begun out of its place in the graph from the moment the mode holds the line-up message 0xA0F until the play stage. What
it hides (DATA): the whole HUD (HUD_Root, through #1844 false at priority 0x15), the panel's own gate, the hero HUD, the
in-world root; the line-up's own screen stays (0x288B #1962 is held true by 0xAA2 while the line-up camera runs), and the
chat box is not in HUD_Root. Not seen: whether the client begins a remote state whose parent case is off as it does one in
place; that is for the owner's eyes. A mission without 0xA0F (Uprising's ordinary hero select) gets none: there 0x717 would
hide the select's own screen (0x288B n124, #7265).

## gap-proxy-exit-holder

The proxy's exit (STUStatescriptStateProxyExit, `script/nodes/proxyexit.go`) begun in the element its proxy numbers begins its
node in the instance that holds the element, and its end ends it there; elsewhere it follows and ends its m_exitSubgraphPlug.
The client's begin and end queue each holder an event of kind 0 or 2 at the node; that these
begin and end the node's state there is INFERRED (the consumer of those events is not read), and the server runs them at once
instead of queueing them. A for-each scope counts as numbered by its for-each's m_doByProxyPlug (the client's family begin
 numbers the children it makes; the server's scope carries no number). The one use, 0x2535 n91, broadcasts 0x114D,
which no graph of the data waits for.

## gap-network-sweep

A real game behind a bad network on one PC (`openwatch admin setting OW174_NET_SIM PING,JITTER,LOSS`, `server/netsim.go`),
2026-11-14 on glorp-heroes, kit scenarios of Tracer, Genji, Reinhardt, Doomfist, Soldier: 76, Lúcio and Junkrat (one batch
session each, correction `always`), profiles 0,0,0 / 60,4,0 / 100,15,0.01 / 150,30,0.03. MEASURED:
- Episodes do not grow with the network: all 7 kits 718 / 712 / 706 / 686 episodes, real 45 / 33 / 31 / 34, move_mismatch
  rows 20 / 35 / 37 / 32. Rows do: a misprediction is a row per frame in flight.
- No command frame is lost at 3% loss: each datagram carries every unacknowledged command (3 a datagram at 0 ms, 13.5 at
  150 ms; CODE: the client's send buffer, 32 entries, is trimmed only by the server's ack), and
  `commands.Queue` takes the copies. No command was dropped by `commands.Pace`, none had its view delay limited.
- The clock steering holds under jitter: the newest command came 2 frames before its tick at arrival (sd 0.2 to 0.4 frames)
  at every profile, 1 at 0 ms. The command's Extra is the round trip plus one or two frames plus the 20 ms interp: 36, 115,
  164 and 223 ms. The client resyncs its clock only when a packet frame passes it (tick = packet + min(16,
  RTT frames)); otherwise the dilation alone moves it.
- Hits agree: a Soldier: 76 firing at a Roadhog bot strafing at about 2 m/s, 30 shots a profile: the client's recorded hits
  and the server's are the same shots at every profile (6, 7, 6, 7 hits, no client-only or server-only hit). Few hits: it
  shows no rewind error of the size a wrong view delay would make, not a small one.
- Fixed 2026-11-14 (game-checked at 0,0,0 and 100,15,0.01, kit_doomfist, taps, held fire, dz3 punch replay):
  - Doomfist's Rocket Punch hold end (`Match.endServerOnlyAhead`) read the client's lag from the newest datagram's
    acknowledgement (`Stream.Lag`), but a chunk a datagram acknowledges first may have come in the poll that sent it, after
    its commands' steps (`BodyWorld.AppliedAt`): at 100,15 the client's first own frame was one before the window (one move
    row, 1.75 against 17.5). The window now counts from the chunk the datagram before acknowledged (`Stream.HoldLag`).
    After it, 8 tap and held punches at 100,15: no hold-end row; at 0 ms none either (the window is one frame wider there,
    frames the client already took as records). The 2026-11-11 test (`TestDoomfistsTapPunchServerOnlyEndsWithinTheClientsLag`)
    sets the lag and still passes.
  - REMOVED 2026-11-15: that window shortened the dash itself by the client's lag. A tap's dash is 9 to 10 frames and the lag
    at 100,15 was 8 to 10 (server log, 7 to 8 frames a tap run without the drive): the tap went 1.88 m instead of 6.30 (lag
    8; 0 m at lag 9), and live 0 of 10 taps hit a Roadhog 6 m ahead (still) or 5 m ahead (crouch-walking) at 100,15, 1 of 2 at
    3.5 m, against 8 of 8 at 0 ms. The dash's drive and gravity are the graph's server-only states (0xD06 n76 st42, n80 st44),
    so the server moves the body by its graph at every lag (`TestDoomfistsTapPunchReachesAsFarBehindASlowLink`). Cost: behind
    a slow link the client still predicts its last lag frames of the dash without the drive and is corrected to the server's
    records at the end of each punch (move rows, the body pulled forward). restepAtHoldEnd (the hold's frame alone) stays.
  - CHECKED 2026-11-15 (A/B live, Workshop Expanse, one build with the rule and one without, same tree otherwise): the rule
    could act only where a server-only STUStatescriptStateMovementMod state hangs mods on the body (`mods.go` ServerOnly; Mover.EndServerOnlyBefore
    ends nothing else): in the install only 0xD06 (Rocket Punch, pos 76 st42, 80 st44, 148 st74) and the Workshop facing
    graphs 0x1DAC/0x1DB2. Pin holds without such a state (Reinhardt 0x7D, 0x83, 0x1C9, 0xCCE, 0x1407, 0x1408, 0x292F) and
    Tracer's rewinder 0x1A were never changed by it; Seismic Slam and Rising Uppercut have no hold. MEASURED at 100,15,0.01
    (ability moved lines): with the rule a tap went 0.00 m (0 of 4 hits on a Roadhog 6 m ahead), a full punch 16.91 m; without
    it 3.55 m to the hit, 6.30 m and 19.98 m with nobody ahead, the same as at 0 ms (where the rule still cut 0.24 m:
    6.06 and 19.74, with the same move rows as without it: 10 and 10 in the no-target row). Charged and full punches hit 4 of 4
    in both; slam and Charge (0 of 4, no wall) are the same in both builds, as are their move rows.
  - The extra rows are inherent: the client keeps no prediction of a pinned frame, and once its own Wait n10 timer ends the pin,
    each record it takes is followed by a replay of the commands after it without the server-only states, so the driven frames E - lag + 1.. E - 1 compare wrong (live:
    client 1.75 against 17.5, the body 13 cm behind each frame; none at E, none at 0 ms). Only a server that drops the
    drive, which cuts the dash by the lag, avoids them. The server log's "server-only move" lines (`eventlog.ServerOnlyMoved`)
    name the driven frames, and tools/desync.py `replayed_unpinned` leaves out a move_mismatch at one inside a pin window:
    at 100,15 14 of 27 tap rows and 18 of 32 miss rows, every one of the dash-end rows.
  - Doomfist's 0xD0A n68 (the 0.05 s Wait n66 begins when the shot's made-entity #1752 changes) went off on his client at
    every refire behind the network: a C = 1 frame with a CmFD before the shot, applied after it, undid the watcher's begin,
    and the client's replay never writes #1752 (no projectile spawn). The frames within the lead of the timers of a graph that
    watches an owner-run volley's made-entity variable now go as acks (`deltaBuild.landing`, `BodyScript.watchesMade`: 0xD0A
    and 0x1C36 in the install); a frame that begins a state there still goes as data (s120's fire anims). Held fire at
    100,15: 6 rows to 0; kit_doomfist 3 to 0.
  - Meteor Strike's 0xC51 n109 (a BooleanSwitch on STUConfigVarIsAboveKillVolume, the barred way 50 m down, begun from the Wait n68's finish
    through n81 and n149) was never sent: a switch on an untrusted native stays out of the owner's frames (sendsState). The
    client took it off at the C = 1 frame of its begin: an ss_same row at 0 ms, an ss_rollback at 100,15. The server's
    timeline of C51 was the same at both (state trace, n68 18 frames, n12 62), so the lag only turned the row from same to
    rollback. The query reads the body's place and the map's barred volumes, both the client's, so it is a trusted native
    now (`TrustedNative`). Kit and ult runs at 0 ms and 100,15: no n109 row. 0xB2F n82 (the mech's point) asks it too and is
    sent now as well; the D.Va tests pass, not game-checked.
- Left, seen only behind the network:
  - A press shot of the Hand Cannon still loses n68 once (one maybe row at a press, in 2 of 4 runs with a press at 100,15). The
    client's replay makes no entity (no projectile spawn, so no write of #1752 again; the undo leaves the variable, it is in
    no record), so any C = 1 frame with a CmFD before the shot that the client applies after the shot ends what the watcher
    began. Those frames went out before the server could know of the press: a frame sent later than one way before the
    client's step of S reaches it after S, and the command S reaches the server one way after that step, so every such
    frame left during that round trip. Holding them as acks would mean holding every frame of the body while the gun is
    ready. The lever is the C bit itself: a body's frames with data are all C = 1 (driver rollback.go, "A body is predicted
    from its owner's input every frame"); a C = 0 frame with data would apply on top without the undo. Whether retail sent
    C = 0 frames with data for a body is not known (no capture).
- The switch is a switch, not an environment variable: the socket reads it on every datagram (`Config.NetSim`), so a batch
  plays its rows under different networks in one session, and the server's log says each value it takes. It is never kept
  across a restart (`app.kept`): a server that started behind a network nobody set in its run spoiled other agents' runs.


## gap-thickcast-map

A RayCast with `m_castRadius` meets the map's triangles as a plain ray from the sphere's centre (`match/casts.go`
rayHitEntities: `RayHit` with no radius); only the hero bodies are widened by the radius. The client sweeps the sphere
(mode 0) and keeps a hit at fraction 0. MEASURED (live kit_doomfist 20261115-014542 and
-014646, Meteor Strike landing 0xC51 n124, 0.7 m sphere from #7138 = body position + 0.7 straight down): the body position
is 2^-15 under the floor (the spring grid, now on the server too), so the sphere starts 3e-5 into the floor; the client's
#10971 (and #431 from it) is (x - 1 ulp, 0.01, z - 1 ulp), the server's ray gives (x, 0, z). One real row a landing; the
landing itself (its move rows) now agrees. Not read: the client's contact point for a start hit (where the 0.01 comes).

Closed in the code 2026-11-15. CODE: the cast's query (no points at, count 0) takes the radius at
 unshrunk; hands it on as a splat to, whose descriptor
for the scene sweep -> holds start, end, the points and count, the rotation
the radius and 0.005; the broadphase widens its boxes by
the radius (no points). That broadphase is the probe's sweep (`contacts.SceneSweep`), so a cast with a radius now
sweeps a sphere through the map's triangles (`World.CastEngine`) and the standing map objects (`match/casts.go` mapSweep;
the breakable props left out for a filter that passes them, as the ray did), a shape it starts in contact with met at 0. The
0.01 is the triangle's own 1 cm radius (`contacts` skin): the contact point is the triangle's witness pushed out by it, and
`TestAThickCastSweepsItsSphereThroughTheMap` gets y = floor + 0.01 for the Meteor landing's start. MEASURED (live kit_doomfist
20261115-044615): the landing's #10971 and #431 are bit-equal to the client's (y 0x3C23D74A, x and z to the last bit), no
longer a differing entry. Not game-checked: a sphere beside a wall's edge (the Go test covers it). INFERRED: (1 for a
cast, the descriptor's) is the take-a-touching-shape flag; the 0.005's role is not read. Open: a cast
that names no filter asset still meets the map as a ray (`driver.BodyWorld.CastRay` asks `RayHit`, which has no radius).

## gap-career-stats

The career profile is the career the matches played keep in the profile (`Profile.Career`): per category (1 Quick Play, 2 Play
vs A.I., 4 Arcade, a competitive season's (season << 16) | 3; by the match's card, `content.CareerMessages.CareerCategory`), per
hero and per stat. Every stored stat is kept the way its STUStat says (m_updateType 0 Sum, 1 Maximum, 2 Minimum; m_timeframe 3
Lifetime, 2 Match, 1 Life, 6 Run; written into the graph data, `Store.StatKind`; MEASURED with `tools/statdump --list`: 447
lifetime totals, 145 bests of one game, 32 of one run, 8 of one life, 1 lowest): the match's stat events add to every stat of
their m_primaryEvent (`stats.Record.Event`), the result carries each hero's totals, bests and lowest (`gamehost.HeroResult`),
and the lobby adds the totals and keeps a best when higher and the lowest when lower. What the client derives (446 stats:
ratios, per 10 minutes, sums, differences and the all-heroes totals) is never sent; All modes is never written, the client
adds the categories up itself. The events raised: final blows, eliminations, solo kills, critical hit kills, assists, deaths,
environmental kills and deaths, all and hero damage, damage taken, critical hits, healing done and received, shots fired, hit
and missed, time on fire, time played, medals, cards, the objective's (the graphs' own; Objective Time and Kills below),
and the game played, won or tied on
the hero played longest. A best of one run (frame 6, all 33 of event 67: only a graph's TrackStat raises them) is the highest
amount one TrackStat gave, not the match's sum: the graphs track a whole run at once (Zenyatta's 0x017B tracks a Transcendence's
healing once at the end of the ultimate, Multikill - Best is one TrackStat of the multikill's count), so Transcendence Healing -
Best and the achievement read from it (1500 in a single use) are of one use (`stats.keepOf`, runBest). A player's damage to
itself or its own pet (Junkrat's mine, Pharah's rocket at her feet) is no damage done: neither All Damage Done nor Hero Damage
Done counts it, the health it takes is still Damage Taken (`combat.dealtStats`; INFERRED from the stats' names, no retail
record read, refuted by a retail board whose damage done moves after a hero hurt only itself). The all-heroes list (owner 0x02E00000FFFFFFFF) gets its own bests from the whole match. Each map keeps
its games entered, won, tied and left. A custom game, the Practice Range, the Tutorial and an operator's map count in none (no
card). A player who leaves a queue match before its game over (not dropped) has its numbers filed with the game played and no
win (a design choice: no retail record of a leaver's career), without experience; a guest of a custom game counts its match as
a custom game. MEASURED (Ryzen 7 9800X3D): a damage hit raises its events in 225 ns with no allocation, building a match's
stat table 17 us, filing a result 3.3 us a player, the categories of a career with every hero played 0.39 ms (twice at login).

Seen in the game (2026-11-13): a Quick Play match from the queue (Eichenwalde, lost) filed into the account and shown under Quick
Play (Time Played 1 MINS, Games Played 1, Games Lost 1); an operator match (Hanamura, Soldier: 76 then Mercy) whose result
logged Soldier: 76's eliminations, final blow, solo kill, critical hit kill, death, 200 hero and all damage, 200 damage taken, 5
critical hits, 60 shots and 6 hits, 92 s, a game played, 2 medals (one gold), and its bests of one life and one game; an
earlier build's career showed Weapon Accuracy 10% made by the client from the shots.

Open:
- The end summary's career best (25801/25802 entries and: the "CAREER BEST!" banner) is not filled; both stay 0.
  MEASURED 2026-11-13 (four probes): the banner showed only on Objective Kills, with 0.5 and 5 at a match value of 0,
  never on Eliminations at 1 against 0 nor on Hero Damage at 200 against 100; its rule is not known. Settled only by reading
  the presenter or by more probes. The career average is filled: MEASURED by the same probes, a nonzero makes
  the hero page print "CAREER AVG: " and under the stat, by the stat's display type (a fraction as a fraction: 47
  printed 4700%). The lobby hands each player its career in the match's category (`gamehost.PlayerSpec.Career`,
  `content.CareerMessages.Before`) and the match sets to the stat GUID (what it means past nonzero is not known) and
   to the average from the install's stat assets (`match.careerAverages`, `graph.Store.Derivation`): a total over the
  owner's Games Played, a ratio as the career's ratio, 25801's over all the heroes; a best, a lowest and a total of one game
  get none. Seen in the game with a real career (2026-11-13, a second Quick Play match from the queue): every stat of the
  hero page carried its "CAREER AVG" from the account's career (0 for the counts the first match left at 0), Kill Streak - Best
  none; the career then read 2 games played and 2 lost under Quick Play. The averages a retail client shows for the same career
  are not compared.
- Objective Time (event 44) and Objective Kills on Escort, Hybrid, Assault and Control: no graph of a point or a
  payload raises them; only Capture the Flag's body script 0x0DAA does (MEASURED: the mode 0x0230000000000007 is the one
  asset that names it, `tools/refs.py`; gdump of the d104 data). What the graphs give the bodies on an objective, each
  second there (no stat counts any): the point 0x0E8E gives its takers 17 while no owner is on it (pos 73) and, while
  contested, its takers 41 (pos 76) and its owners 42 (pos 75); the payload 0x1225 gives its pushers 22 whenever
  they are by it (pos 207) and, while contested, its pushers 41 too and its defenders 42 (pos 214, 215). An owner alone
  on a point and a defender alone by a payload get nothing. The career counts each second of 17, 22, 41 or 42 as
  Objective Time, once a tick (`stats.Record.ObjectiveTime`). An elimination credit is a 46 when the credited player or
  the victim was on an objective within 16 ticks (`stats.Record.OnObjective`, `combat.objectiveKill`), after 0x0DAA's own
  rule for the flag (pos 5 to 8: an enemy's Eliminated while the owner or the victim holds it). On an objective is a time
  event that tick or the objective's own list of the bodies on it naming the player's body (`Match.markObjectivePresence`,
  ids objective.*): a point's living bodies in its zone by team (0x0E8E 9836/9837, from each body's aura 0xF00, kept only
  while the mode holds the point unlocked, empty at its capture) and a cart's attackers and defenders in its reach (0x1225
  6815/6816), the lists the contest reads, contested or not. So a defender alone on a point is on it for a kill, though he
  gets no time there. INFERRED: retail's engine counts objective kills by these lists; refuted by a retail board whose
  objective kills leave out a defender's kill from an uncontested point, or count only final blows. Objective time for a
  defender alone on the objective stays uncounted (no graph names it; a retail board whose objective time moves then
  refutes that). The 16-tick grace is a HYPOTHESIS. Match CF63 (2026-11-17, Eichenwalde A, a defender's Death Blossom on
  four bots) counted 1 of 4: replayed offline with the bots' logged places, only the first bot stood in the zone (the
  other three 0.1 to 1.5 m past the box's side, `objectivekills_test.go`), so the contest ended with its death; the three
  later kills now count by the defender's place on the point. Match AA1C (the payload, a kill at 01:57:51 with no 22, 41
  or 42 for 10 s around it): 22 runs whenever a pusher is listed, contested or not (the same log at 01:57:08 to 12 has 22
  and 41 together), so neither body was in the cart's reach then; the places are not logged, so that is INFERRED. Found by Quick Play matches on Eichenwalde (2026-11-16, Soldier: 76): a minute on point A
  and the payload with enemies on it filed no 0x...31D; the first fix counted only 41 and 42, and a match alone on the
  point and the payload (82BF: 17, 18 and 22, never 41 or 42) still filed none. Tested offline (`stats` and `combat`
  tests). Whether this server runs 0x0DAA in Capture the Flag is not checked.
- Not counted: Score (event 15; whether the On Fire score is it is not checked), Defensive Assists (48; the server has no such
  credit), Games Backfilled (65; the server does not know a backfill), a map's disconnects, reconnects and attack and defence
  lines (no result carries them).
- A player whose game dropped and never came back gets a leaver's result once the drop is final, at the game over or when
  the match ends with its last player gone (`match.finalDrops`): its career up to the drop filed, the game played and not
  won, no experience; the lobby counted the leave at the drop. An account that rejoined has no result for its dropped
  entry: the rejoin took its numbers (`keepStats`) and is noted as any player. Tested offline (`TestADropThatNeverRejoinsIsALeaverOnceFinal`).
- Each role queue's season wins the profile sets (`Wins`) are added to the running season on one hero of the role, but only
  the ones the season's career does not hold already (`content.CareerMessages.matchesWon`): a played match's win is in the
  career and, where the lobby counts queue wins too, in `Wins`, and shows once.
  Two counters for one fact: nothing in the server writes `Wins` or `Matches` (only a profile file or the template sets
  them) while the career counts every win, and the competitive records read them (`content.WinsOf`, `MatchesOf`: the
  placement and season counts). Retiring them for the career changes the competitive records, so it is left to the rank's
  own work (competitive SR), not done with the progression step.
- Whether the Competitive line (key 3) wants a season's numbers too is not checked: they go to the season's key only.
- Endorsements read the career but are not here: the unmerged branch `player-progression-and-more` (b503c05ff) has them.
  The achievements are (gap-achievements).

Open, found in review (not changed, each needs a retail reference first):
- A hero's career average is its total over its own Games Played, and Games Played goes to the hero played longest (event
  25 on one hero), so a hero often played second gets a high average, and one never played longest gets none. Whether retail
  counts a game for every hero played is not known.
- An event queue's card is ranked (`content.Ranked.Rank` answers for it), so such a match is filed in the running
  competitive season. Whether retail kept competitive event modes apart is not known.
- A projectile that bursts counts one shot at its launch and one per fragment, and the parent never hits, so accuracy reads
  a little low for those weapons.
- "Weapon Accuracy - Best in Game" keeps the highest of any game, also one of a single shot (100%). Whether retail needs a
  number of shots first is not known.

## gap-achievements

The achievements, after Boi's `player-progression-and-more` (b503c05ff), on this line's career. They are the 154
STUAchievement records of the 1.74 install (`data/lobby_achievements_174.json`, made by local asset inspection: ids,
rewards, criteria and numbers, no text of the game, D7); 28001 lists them all (the retail capture's list, 1240 bytes
with nothing earned) and the earned ones, and 28002 names one as it is earned, which the client adds and shows
(`content/achievements.go` has where the client reads both). The career profile carries the viewed player's
earned ones at, a field the client describes with the same struct as 28001's entries; that the Achievements tab of
the Career Profile reads it is INFERRED. Earned, an achievement is kept on the profile (`achievements`, with when) and its
reward reaches the client as an unlock. What earns them:

- The 130 statescript criteria: a queue match reports each one as soon as a graph asks for it for a player (its body, own
  entity or made entity: `match/achievements.go`, `gamehost.Progress`), and the lobby earns it at once (handlers
  `GameProgress`). MEASURED (the graph data of the target build): 121 are in the graphs the server runs; one is seen end to end
  on the bench, Reaper's, from a real Death Blossom that kills four hero bots (`TestDeathBlossomsFourKillsMeetItsAchievement`).
  Whether each other graph's own count reaches its Criteria action in play depends on that hero's or mode's graph running
  as the client's does (gap-hero-runtime, gap-modes).
  The graphs count only while the match plays, as retail's do: Reaper's 0x44 counts a kill toward its criterion (n46 ->
  n45 -> n41) only while his entity variable 7059 is on, which the body graph 0xBA4 stacks (n11) only under the mode's
  playing message 0x694 (n13 -> n27, until 0x713). So a Death Blossom in a Hybrid map's setup meets nothing. Seen live
  2026-11-16 (Quick Play, Eichenwalde): four admin-placed bots killed by one Death Blossom at 18:09:07, the playing message
  up only at 18:09:23, no criterion; the bench repeats it and earns the criterion once the match plays
  (`TestDeathBlossomInTheSetupMeetsNothingAndOnceTheMatchPlaysItDoes`). The Practice Range holds 0x694 from its start. Storm Rising's nine (its six and three
  of the Archives challenges) are in graphs 0x194D, 0x1951 and 0x197B, which its mode graph 0x19A3 plays from an STUAIMission;
  the collector finds them through the installed mission definition (`TestStormRisingsMissionScriptsAreCollectedWithTheMode`).
  The criteria have a trigger-contract test. The individual cards and career totals still need playthrough checks
  ([ACHIEVEMENT-TRIGGERS](ACHIEVEMENT-TRIGGERS.md)).
- The six stats of one game (a kill streak of 20, four Pulse Bombs, Venom Mine kills, Teleporters destroyed, teleported
  allies, Transcendence healing) are judged from the player's result (`gamehost.Result` heroes' totals and bests), so at
  the game over or the leave, not at the moment, and only where the combat or a graph's TrackStat counts the stat.
- The career ones (100 games won, 50 medals, 21 post-game cards, a win on 12 maps, and the distinct-owner ones) read the
  career the results file (`Profile.Career`, the categories of their modes added up, below), so there is no second count. A derived total the
  career does not keep is read through the stat it sums, named in the data file ("of": Games Won 0x...099 is the maps' Map
  Wins 0x...08D, the medals 0x...374 the heroes' 0x...373, the cards 0x...376 the heroes' 0x...375; MEASURED with
  `tools/statdump`). The nine distinct ones that count heroes are of PvE modes (Junkenstein, Uprising, Retribution, Storm
  Rising): they earn only where those modes' graphs TrackStat their stat into the career.
- The level ones and 50 unlocks of one hero are judged at login (listed in its 28001, no notice) and whenever the level
  or the unlocks change: after every result (a custom game's and the Practice Range's too, which file no career but pay
  experience) and after a change outside a match, which reports to the same step (`progression.OfProfile`, handlers
  `ProfileChanged`): an operator's account.balance, account.give and account.take, a box opened and a purchase. An online
  player gets 28002 and the reward at once, an offline one finds them saved.
- A game with a friend: a queue result while the player's party holds one of its friends.
- Custom games, the Practice Range, an operator's map and the Tutorial earn nothing (no card, as the career).
- The modes: 77 achievements say "in Quick or Competitive Play" in their description (66 statescript ones, the 9 stats,
  a win on 12 maps and the game with a friend) and count only in Quick Play (its two cards) and competitive play: a
  criterion met, a result judged or a career category summed in Arcade or Play vs A.I. does not count for them
  (`catalog.Achievement.Modes`, `content.QueueMode`; a criterion carries its match's card, `gamehost.Progress`). The
  scope is data: local asset inspection reads it from each achievement's English description (the install's string) into
  `"modes"`, because the STUAchievement record has no mode field for a statescript criterion (its category and
  subcategory are the tab's groups: Capture the Flag and Bounty Hunter share the maps' group with World Traveler). Of the
  stat criteria, `m_sumUnrankedAndRankedContexts` 1 on 100 wins, 50 medals and 21 cards says the same and the dump checks
  they agree. The other 77 (an arcade or PvE mode's own, the level ones, 50 unlocks of one hero) count in every mode:
  only their mode's graphs and stats raise them. Retail's own rule beyond the text is not on record; refuted by a retail
  profile that earned one of the 77 in Arcade or vs A.I.

One step takes every match report into the profile (`internal/progression`, `Rules.Apply`): a result, the criteria met
during a match and the leave of a queue match before its result. Its order is fixed: the career, then the experience with
its levels and boxes, then the leave history, then the achievements, which read the career and the level as they stand
after the match (a level or the hundredth win the result gives earns in that same result). The lobby saves the profile
once after it and sends only what the outcome lists, in the order 24304, 20813, then 28002 and the rewards (handlers'
`progression.go`). A result and a leave are kept on the profile by their match (`Profile.Reported`, the last 32), so the
same report sent again, by a repeat or after a restart, changes nothing. A player whose lobby link is gone keeps every
report: its profile is read from the registry, the report applied and saved, nothing is sent, and the next login lists
what it earned and carries its leaver meter. Tested offline (`progression` tests: the order, a leaver, a
custom game, the Tutorial, a repeat, a criterion once; handlers: an offline player's result, criterion and leave saved,
the messages' order).

Open:
- The second field of an earned entry (an i64): the server sends the Unix time it was earned; what the client reads
  it for was not found (INFERRED).
- Seen in the game 2026-11-16 and 11-17: the list (tab 15/154 after the runs), the notice, the rewards (sprays) and
  the career profile's tab; what a live match did not earn is gap-achievements-live.

## gap-achievements-live

Seen in game 2026-11-21 and 11-22 (Quick Play and the arcade modes that play, one PC, admin-placed bots): 97 of the 154
achievements earned in a live match with their notice, each with a screenshot in the pull request that brought them;
with Pay Up (earned, no screenshot) and the 11-17 runs (levels, career counts, a friend in the group) 107 in all. Every
achievement of a hero, a map, Quick Play and the arcade modes that play (Capture the Flag, Snowball Deathmatch,
Retribution, Freezethaw, Bounty Hunter) is in them. What is left:

- Freezethaw's custom 1v1 now counts the room AI and uses the authored round setup countdown (0x1A59 n127) when the
  duel intro subscript (n94) is missing. The bench verifies both countdown variables on the wire and the transition to play
  with a human and one room AI. The retail client's first-round HUD still needs a visual check.

The arcade and PvE achievements of modes that do not play (Junkenstein, Archives, Lucioball, Uprising, Yeti, Storm
Rising, Snowball Offensive) wait for their modes. Each mode's triggers, and what its builder must make happen, are in
[ACHIEVEMENT-TRIGGERS](ACHIEVEMENT-TRIGGERS.md), with a contract test per mode that runs its real graph. Refuted for any
one of these by a live match that earns it.

## gap-silence-flag

A silence (`account.silence`) shows in the client as its own silence box in place of the chat input (07C/6C67 with the
time left, 6C68 for ever): slot 4 of the client's restriction table (41604 of jam group 0x48151833, `content.Restrictions`),
sent with the login and with each push of the profile, and cleared by 41605 when the silence is lifted or runs out
(`handlers.endSilence`; the client keeps its chat shut until it is told). Shown in the 1.74
client on 2026-11-20. Each refused line also gets the sentence as a red line of the server's own (`handlers.tellSilence`),
and the admin's reason a red line at each login and when the silence is set. The client's silence popup (07C/6CDC,
"FOLLOWING MULTIPLE REPORTS OF ABUSIVE CHAT...", with ACCEPT) comes from 20811 (`content.SilenceFlag`), sent
with the login right after 20813 and with each push of the profile. The client shows it once a game start: at the login
of a game started while silenced, and at once for a silence set while it plays (both shown 2026-11-20). The image reads
the same flag as a refusal of the client's own General lines, but a live silence did not stop the client sending one;
the lobby refuses it. is sent off (it makes the client refuse every line). and are sent on: the client
copies the whole message over its lobby status, and with off push to talk opens no mic and Sound > Voice Chat Mic
Volume is greyed, with off Voice Chat Volume is greyed (shown in the 1.74 client 2026-11-25). and are
not known and are sent 0 (their readers in DESIGN.md, Sanctions). Before 20811 was found, the bools of
20500, 20808, 20814 and 20825 were tried for the popup, and none shows it.
- The reason line at the login goes once the menu is taken to be up (3 s after the login); a game that still plays its
  intro then loses it. The silence box and the popup do not depend on it.
- The silenced client still shows its own typed line in its chat box (its own echo); no one else receives it.
- A silenced player's team voice is not signed nor answered, and the built-in voice server takes it out of its team's room
  at once and refuses the join tokens of that room it was given before. On the Vivox cloud, whose rooms the lobby cannot
  touch, a player already in its team's channel stays in it until it leaves, and a join token it was given before the
  silence works until it expires (`token_seconds`, 90 s by default).

## gap-competitive-leaves

Leaving competitive matches early (`handlers/competitive.go`, `lobby.Settings.LeaveRules`): a leave is a loss (one match
more, 50 rating less in the queue played) and the season's next step of 15 minutes, 1 hour, 8 hours, 20 hours, then a
ban for the season; 10 matches played to their result forgive one leave; a new season starts the count again. The
ladder and the rating are what players measured on retail after patch 1.52; the forgiveness and the safe leave's minute
are this server's values (INFERRED, no source gives them).
- A player booted for inactivity leaves as a dropped game does (`server.runner.idleBooted`): REJOIN MATCH takes it back to
  its team and role, and its leave counts as a dropped game's. INFERRED that retail let such a player rejoin. Only a ranked
  match's idle boot is a drop: elsewhere it stays a plain leave. The boot is the server's own sending home, so it cancels no
  ranked match (the early-leave cancel, #339, #752).
- A dropped game is a leave at once; a rejoin does not take it back. Retail took no leave from a player who rejoined in
  time (INFERRED).
- A game that drops right after a kill cam is a leave like any other. Some kill cams made the client leave by its error
  leave (live 2026-11-28: 12 competitive suspensions and a ban for the season in one night); the cause, a reel's
  create of an entity the respawn's cut left in the replay world, is removed by `OW174_KILLCAM_FRESH` (on by default). A
  forgiveness of any drop within 15 s of a kill cam was tried and removed (review of #283): a player could die and close the
  game to leave a ranked match free.
- Retail cancelled a match that a player left at its start, for everyone. A Blizzard designer wrote in 2018, as players
  quote him, of the first 30 seconds of game time; players in May and October 2020 give 60 seconds, one of them from the
  time the attackers' doors open. Reports of later seasons give another rule, a leave before the leaver dealt damage or healing. The
  game server cancels a ranked match a player leaves or drops out of before its doors first open or in the 60 s of play after that
  (`server.earlyLeave`, `match.Match.PlayedFor`, #752; INFERRED from those posts), a player whose game never connected
  too: the others go home with no leave and no rating change
  (`gamehost.Left.Cancelled`; the match files no result for the players still in it, `match.Match.Cancel`), the leaver takes its leave
  and its leaver's result, whether it left by the menu or its game dropped. The
  others see no text saying why: no 20304 reason for a cancel is known. A game that crashes while loading cancels the match
  too, with no wait for it to reconnect.
- A competitive match one of whose teams every player has left ends after 15 s with a win of the other team, which goes to the
  menu with no end screens (`match.endWithoutTeam`, #679). INFERRED from players' reports of retail, which disagree on the win;
  the 15 s are theirs for a match that lacks several players, and leave a dropped player time to rejoin. A player of the
  team that stayed who leaves in those 15 s, or whose game drops, gets no leave, no loss and no result (#788, the server's own
  rule: no source says what retail did). No text says why the
  match ended. An unranked match is cancelled at the leave (`match.teamEmptied`).
- The rating and the match count change only by leaves: no match result changes a rating on this server.
- A leave also files the leaver's result in the career, a game played and lost (gap-career-stats), and counts in the leave
  history every queue keeps (the leaver meter, 20813): the queue's record, the career and the leave history each count it
  once. A match played to its result is the one whose result the profile took (`progression.Resulted`), so a leaver's
  result does not make its leave a completed match.
- A ban for the season locks the competitive cards with slot 8 of the client's restriction table
  (MultipleSuspensionCompBan, `content.Restrictions`), whose text is the client's own for a ban during three or more
  seasons (7C8A): no slot of the table is known for a ban of one season. The client lets a suspended player queue; the
  lobby refuses the queue (44202 and a line of its own).
- A suspension set while the party already searches does not take it out of the search.
- A group leave of a competitive match in play is refused and taken as the leader's own Leave;
  whether retail refused it the same way, or took the party out, is not known (INFERRED). After the game over it takes
  the party out: the end screen offers it (live 2026-12-06, match 1324).

## gap-sanctions-password

A ban and a suspension are flags of the password record (`internal/passwords`). An account with no password (a game of
the server's own PC that plays any name) cannot be banned or suspended; a silence and a competitive suspension are in the
profile and hold for every account. A banned or suspended account that joins with `join` and proves its password is let
through the proof, and its game's login service logon is refused with the client's own login screen of a banned or a
suspended account (login service errors 0x34 and 0x35, `rpc.Refusal`, D46); a wrong password is refused at the proof as for
any name. A joined game kicked by the ban or the suspension shows the code's screen at once, as it opens a new stream
by itself, and again at each LOGIN: its launcher signs in again (D45) and the logon is refused (shown 2026-11-20). A
game of this PC kicked so shows it too. `play` refuses to start the
game of a banned or suspended account. The launcher's own window says nothing of the ban: the screen is the client's.

## gap-sanction-letters

The client's letters (STUPlayerNotification, asset type 0EB) work: `account.letter NAME TYPE` keeps a letter in the
profile, the login sends the profile's letters in 43000 of jam group 0xAFBE5037 (`content.Letters`, read in the 1.74
image 2026-11-20: its handler pushes each element into the list GetPlayerNotificationsCount counts), and the client's
login popup graph 0xC75 shows the first after its other popups (case 7 of its switch, after the AADC, hardware, silence,
ranked reward, new player and 9144 cases) in graph 0x12A5, with the letter's own screen and text. Its OK sends 43100 of
jam group 0x1D80BD86 { id, 0EB} and shows the next one; the server then drops the letter from the profile, so
it does not come again (`handlers.letterRead`). Shown in the 1.74 client on 2026-11-20 for the abusive chat warning (a
test build, then `account.letter`), then for a thanks and a warning in one login: the thanks first, the warning after its
OK, both read by 43100, none at the next login. The types the server gives (`content.LetterTypes`):

| Type | Letter | Header / body (07C) | Screen (05A) | Days |
| --- | --- | --- | --- | --- |
| 1 | thanks for a report, one player | 7657 / 7588 | 5F7 | 90 |
| 3 | thanks for a report, several players | 7656 / 75D7 | 5F7 | 90 |
| 0x10 | thanks for a report of cheating | 10B5F / 10B60 | 76B | 90 |
| 2 | warning for abusive chat | 7658 / 7589 | 5FD | 90 |
| 4 | warning for inactivity or sabotage | 7659 / 765A | 5FD | 90 |
| 6 | warning to avoid as teammate (count 25, cooldown 7 days) | 823A / 823B | 5FD | 7 |

Not given: 5 (a permanent competitive ban, 76AA / 76AB) has no screen in the 1.74 data, and 7, 8, 9, 0xC, 0xD and 0xE are
acknowledged by the client at once with no text (m_autoAcknowledge: the handler sends the 43100 at once). Not known: each
element's list of string pairs (sent empty; the texts show without it), and 43001 of the same group (its handler
does not touch the list). Not done: a letter given while the player plays is not sent at once, as the login popups run
only at the login (not tried live); the server gives no letter by itself (no rule from player reports, no thanks sent to
reporters, as the server keeps no reports); a letter's count and cooldown (m_countForNotification,
m_notificationCooldownDays) are not used. A letter's text is fixed per patch; only a patched string table
(`internal/casc/custom.go`) changes it, for every player. A free text goes as a line of the server's own
(`account.say`). Before 43000 was found, these were tried as the carrier and showed no letter: 20508 (empty and with four
sets of its fields), 20824, 58600, 58603, 56301 and 60404.

## gap-workshop-moves-statuses

Workshop movement and button actions, statuses and Event Ability (docs/WORKSHOP.md 3l, 2026-11-25). The server side is tested
on benches. Open and fixed:

- Fixed 2026-11-25: Apply Impulse, Press Button (Jump) and Start Accelerating moved the player on the server but not on his
  own screen in correction mode Server. MEASURED in the game (tools/autotest/ws1_workshop_moves.txt, Soldier: 76 on Workshop
  Expanse, 100 ms round trip): before the fix, no record of his body went and his screen showed no rise for any of the three;
  in mode Always the client was corrected (the record of the impulse's frame +10 m/s, of the jump's frame +5.72 m/s), and
  through Start Accelerating every record for 1 s was 0.64 m/s (one frame of the thrust) above his prediction, so his client
  does not run the thrust. Start Holding Button (Primary Fire) fired on his screen in both modes.
- Cause. CODE: the client makes its copy of a server-made instance from the server's frames, and that copy runs no
  EntryPlayScript (Init queues only the entries whose passes; EntryPlayScript's answers false).
  The bench shows that the instances of 0x1381 and 0x137B do go to the owner's client. 0x137B's ActionMovementMod hangs
  only from that entry. 0x1DAA's thrust (STUStatescriptStateAccelerate n3) runs in a per-target section (bench); INFERRED from
  the game run (his client ran no thrust): the client makes that section only from a state its copy began. The client has no runtime for STUStatescriptStateAIPressButton (0x1381), so a
  pressed Jump is the server's alone. So the owner takes these moves only from his body's movement records, as a knock.
- Fix: the executor marks its instances (runtime.Instance.ServerRun). A PlayScript launch and a per-target section pass the
  mark on. The movement actions' entries of such an instance are then ServerOnly, its thrusts are ServerRun, and a button the
  server pressed that the command lacked is noted (mover.ServerPressed). The owner gets his body's records until one of the
  frame after the move went (mover.ServerPushedUntil, match correctionPlayer.ServerMoves). MEASURED after the fix (same
  run): in mode Server the records of the impulse (+10 m/s), the jump (+5.72 m/s) and the thrust (64 records) went, his
  screen rose for each as in mode Always, and the real statescript episodes of those blocks (21 before) were gone. PERF_FIGHT's
  sums did not change. INFERRED: retail sends the record every frame, so the owner sees these moves about one round trip
  late, as here.
- Open: through Start Accelerating every record is one frame of thrust above the client's prediction, so his client is
  corrected each frame (as in mode Always before). Not checked: whether retail's client runs the thrust itself.
- Start Accelerating's Max Speed: MEASURED in the game, Start Accelerating(Up, 40, 10) took the body past 10 m/s (18.7 m/s
  after 1 s) on the server and in the client's prediction alike. CODE (mover/thrust.go): the thrust's drag cancels
  the acceleration only at a speed of S^2 along the vector, S the state's m_terminalVelocity. Not checked: what value the
  Workshop's Max Speed gives S, and if retail stops near 10 m/s.
- Not changed (same gap, hero graphs): a graph that another body launches on a player and that moves him from its
  EntryPlayScript (Rocket Punch's 0xD07 n58, 0xE7D n5, 0x1537 n196) also reaches the victim's client only through his
  records. In mode Server none goes (bench: the punched player moved 5.7 m with no record). The ServerRun mark is the
  Workshop's alone. A fix would mark such entries from runtime.Component.LaunchedByOther; it changes those victims'
  corrections, so it needs its own check.
- Phased Out does not refuse a Damage with a Null damager (combat phasedFrom needs a damager of the other team). The text
  says "avoids all enemy attacks" (0DE...C469). INFERRED: retail is the same.
- Burning has only client effects on the server (0x1C4B n46 to n50): no damage over time.
- Event Ability is set only for a hit whose package names a loadout. It is null for the Workshop's own Damage, for healing
  (Player Dealt / Received Healing), for knockback and for a final blow. INFERRED: the stock value uses the same loadout
  button.
- The floor credit of Unkillable (tellFloored) is not given for the Workshop's Damage on the mode world.

## gap-match-memory

A match keeps some records by entity id and does not remove them when the entity goes. Each list stops growing only when the
ids wrap, so a long match or session holds more memory than a short one. MEASURED 2026-11-25 with `TestPerfFight` (one match,
12 players, 10 minutes of fight, a hero swap every 5 s; a reflective count of what the server reaches) and the load run.

- `placing` (match/objects.go, `standingTurn`): for each viewer, the match keeps the last movement record and the first tick of
  each made entity the viewer saw. The entries of a gone entity stay. The fight adds about 80 entries per viewer per minute, about
  0.5 KB each: about 30 MB per hour for a match of 12 players. The limit is the made-entity id range (`entities.Span`, 262144 ids),
  about 1.5 GB for 12 viewers. If the match removes the entries of gone entities, an id that comes back after the range wraps gets
  its first second of records again (`due`), where now it does not. That changes the game, so it is not done. MEASURED in the
  hour load run below (`standingTurn.sending`): 9.5 MB at minute 5 and 126 MB at minute 55 for 4 matches, about 35 MB per match
  each hour.
- `velocities` (match/mirror.go, `trackVelocities`): the samples of an old body (after a hero swap or a respawn) stay, up to 3 s of
  them, about 6 KB for each old body: about 12 MB per hour in the fight. `velocityAt` can still read them, so they are not removed.
  MEASURED in the hour load run: 2.5 MB at minute 5 and 27 MB at minute 55 for 4 matches, about 7 MB per match each hour.
- Fixed: `attachedSeen` (match/attached.go) held up to 1024 gone movers alive, with their histories and engine bodies, about
  100 KB each, until its clear. Its key is now a weak pointer: the same memos and the same clear, without the movers. `madeSolids`
  and `madeCasts` (match/made.go, `stepMade`) now drop the entries of gone entities: they are caches, and an entry made again is
  the same. The record of a handover's component 44 (match/possession.go, `sendSlots`) held the handover through its `Stream`,
  and so the pets of the handover, gone ones too, with their statescripts. The kill cam keeps that record (`reel.alive.changes`,
  up to 32 for each entity and viewer). The record now holds only the acknowledgement fields (`slotsAck`).
- Fixed: `criteria` (match/criteria.go) kept each state of `STUStatescriptStateCriteria` (nodes/criteria.go) that holds an
  identifier for an entity, until the state ends. The states of a gone body's statescript never end. Thus the list held the whole
  statescript of each gone body alive: its instances, states, component and snapshots. This was the largest part of the growth in
  the load run, and it was what kept the growth left after the three fixes above (MEASURED, 4 matches: the walk reached 82 more
  components through this list at minute 20 than at minute 5). CODE: `statuses.go` gives `m.criteria.hold` to the graphs as
  `World.Criterion`, and nodes/criteria.go `HoldCriterion(..., h.State, true)` is let go only when the state ends. The states are
  now weak pointers: the same identifiers stay held for the same entities, but the list keeps no state alive. In `TestPerfFight`
  (10 minutes) the instances now stay at about 910 after minute 4 (before: 1082 at minute 4, 1352 at minute 8).
- MEASURED 2026-11-25, the four fixes are exact: a build with HEAD's attached.go, criteria.go, made.go and possession.go and a
  build with the fixes (the rest of the tree the same) ran back to back. `PERF_FIGHT=20` gave the same sums in both
  (`67ca9f37525ce949 cb3d8704e7517aeb 999a709dd594301d c4b15dfa0eeb8613`). `TestReplayInputsProbe` on a live input log gave
  byte-identical output in both (13,159 lines).
- MEASURED 2026-11-25, load run of 4 matches in real time (`tools/capacity.py run --matches 4`). Server heap after a collection,
  without the test clients, at minutes 5, 15, 25, 35:
  - no fix (41 minutes): 2129, 2505, 2659, 2816 MB. The collector's CPU rose from 20 s to 346 s per 5 minutes, and the skipped
    ticks from 284 to 2187 per 5 minutes.
  - the three fixes, not `criteria` (26 minutes): 2156, 2167, 2399 MB.
  - the four fixes (60 minutes; also 2272 and 2280 MB at minutes 45 and 55): 2017, 2345, 2340, 2348 MB. The heap is flat after
    minute 15. The collector's CPU stays at 20 to 28 s per 5 minutes. Ticks: mean 5.34 ms, p99 25.5 ms, p99.9 83.5 ms, 0.18% over
    16 ms, 0.27% skipped, worst pause 9.3 ms (the three fixes: 7.24 ms, 21.3 ms, 108.5 ms, 0.29%, 1.62%, 2.4 ms).
  - The heap that the match goroutines made is 1120 MB at minute 5 and 1375 to 1452 MB from minute 15 on: about 350 MB for each
    match. The process's working set stays at 7.91 to 7.98 GB from minute 29 to 58, and the runtime's sys goes from 7750 to 7941
    MB in the hour. INFERRED: that size is the collector's target from the tuning (internal/app/tuning.go), not the live heap.
  - After the four fixes, only `placing` and `velocities` (above) still grow over the hour: +97 MB and +19 MB from minute 15 to 55.
    The rest goes up and down with the bodies that are alive (their snapshots: -155 MB from minute 15 to 55).
  - The test clients still grow, from 37 MB at minute 5 to 259 MB at minute 55 (`servertest.View`, `readCreate`). That is the
    harness, not the server.
- The other lists that grow in the fight are game state with a limit: the parked bodies of the heroes a player played, the states
  a graph makes when they are first used, the highlight reels (one for each player), the kill-cam rings (10.5 s) and the engine
  orders (`maxOrders`, 4096). `heldLists` (match/filters.go) keeps a gone entity's tag list until the ids wrap, but it is small:
  about 2,000 tags for each match each 20 minutes.

## gap-tick-lag

What makes a tick late, and what was ruled out. MEASURED 2026-11-25 with `tools/capacity.py` and `TestPerfFight`
(internal/game/e2e/perf_fight_test.go), on a 16-thread PC.

- The compact reel keys (observers/reelkeys.go) took the live heap of 16 full matches from 6.9 GB to 3.9 GB, and at GOGC 200 the
  collector then ran twice as often. 16 matches for 60 s, two rounds each: with the keys, 6.36 and 6.39% of the ticks over 16 ms,
  16.75 and 17.54% skipped, 0.43 collector cores, worst pause 3.52 ms; without them 4.93 and 4.81%, 15.99 and 15.63%, 0.34 cores,
  0.75 to 1.18 ms. The old snapshots were memory the collector had to keep room for, so it ran less. At GOGC 400 with the keys:
  4.35 and 4.24% over 16 ms, 14.92 and 15.24% skipped, 0.19 cores, 19.6 GB of process memory (the old build at 200: 4.82%, 15.83%,
  0.35 cores, 21.2 GB; the keys at 300: 5.01%, 16.40%, 0.27 cores, 15.6 GB). So `gameGCPercent` is 400 (internal/app/tuning.go).
  Past the soft limit (half the RAM, or `--max-ram`) the limit decides.
- The slowest 1% of ticks (16 matches) have no single cause: the script VM is in 36% of their CPU, commands 33%, combat 23%,
  observers 23%, the recording 12%, reel cuts 11% (inclusive, so they overlap). No function takes more than 5%.
- Not reproduced: an overload spiral, where a late tick takes the commands that piled up and so makes the next one later.
  `PERF_FREEZE=N,AT,SECONDS` holds the datagrams of the first N games of the bench from second AT for SECONDS, then releases them
  at once. The tick that takes them costs about 0.37 ms per held command and the ticks after it are back on time: 33 ms for 1 game
  held 1 s, 113 ms for 4, 275 ms for 12, 280 ms for 4 games held 3 s. The runner skips missed ticks (`nextTickAfter`), so it does not
  run them all to catch up.
- Not a cause: the input log. `PERF_FIGHT_INPUTS=on` has the bench write it as a live match does. On main the release tick took
  221 ms without it and 224 to 230 ms with it. This branch writes it through a buffer, flushed once per tick.
- Not a cause: main seemed faster than this branch in the bench. Main's bench ran 11 of its 12 heroes without a statescript
  (fixed in 888c3936a). With that fixed, HEAD and this branch take the same time: 9.81 to 9.85 ms against 9.82 to 9.84 ms a tick.
- The bench's sums part from HEAD's after about 40 s: the hero select freeze fix (match/select.go, controllergraph.go) sends
  0x1399 to the owner of a refused pick, twice in the 50 s fight. Intended; the rest of the fight is the same until then.
- MEASURED 2026-11-26, six exact cuts of tick CPU and allocations, from a CPU and memory profile of `TestPerfFight`: the fall
  look-ahead keeps each made entity's obstacles from its first step to its last (`Match.fallLeft`, `peekMade`; not for an
  entity whose script evaluates what plays, as `raysOnlyAnswer`); a character obstacle's shape goes on the heap only when no
  shape of the last list takes it (`contacts.SetObstacles`); a node reads its `m_hideModel` and `m_gameMessage` once
  (`graph.Node.HidesModel`, `GameMessage`; the sync.Map of `runtime.messageNamed` is gone); a field read keeps its compiled
  config var (`expr.Reading`); `Observers.Update` stamps the watches a viewer still sees in place of a map of them; and two
  appends that boxed or grew again (`groundShapes`, `nodes.sourceItems`). `PERF_FIGHT=120`, two runs each, the same 24 sums:
  mean 10.10 and 10.06 ms a tick before, 9.64 and 9.64 after; p99 20.24 and 19.97 before, 18.39 and 17.62 after; 20,172
  objects a tick before, 19,138 after. Left: a bit writer that truncates for `FrameFitBreaks` (about 0.3%), the graph-keyed
  sync.Maps of the statescript package (about 0.6%), and the VM's reevaluation (its reads note what they read, so not exact).
- Fixed 2026-11-26: the fall look-ahead (`mover.fallPeek`) put the mover back but kept its physics side as the look-ahead
  left it: the body's round budget (`CharacterBody.Budget`, which a squeezed move halves), the order of its contacts and their
  warm-start caches, and the map objects asked for round the landing it guessed (`Mover.near`, with the place and reach of
  the ask before it, so the next tick's `meet` did not ask again). The next real step started from a state the client, which
  runs no look-ahead, never has. Now the body is kept (`CharacterBody.Keep`, the look-ahead runs on copies of its contacts)
  and put back with the objects (`Put`). MEASURED: the same 24 sums in `PERF_FIGHT=120`, mean 9.64 ms a tick, 19,159 objects
  (19,138 before): it changes nothing in that fight; a squeeze in the air or a fall past the ask's reach beside a map object
  could differ, now as the client steps it. Tests: `TestABodyPutBackGoesOnAsOneThatNeverMoved`,
  `TestFallFramesLeftIsTheTickTheFallLands` (the map objects).
- MEASURED 2026-11-26, real time (`tools/capacity.py run --matches 8 --seconds 90`, `LOAD_EVENTS_EVERY=12`, 16 threads, the
  laptop in its quiet power mode), this tree at GOGC 400 against HEAD (3cf466137) at its 200, alternated, the same
  load_test.go on both: mean tick 6.92 and 7.30 ms against 7.52 and 7.63; ticks over 16 ms 0.24 and 0.32% against 0.53 and
  0.60%; skipped 0.55 and 0.77% against 1.09 and 1.29%; late p99 19.0 and 22.8 ms against 23.5 and 27.0; collector 0.10 and
  0.11 cores against 0.18 and 0.17; process memory 11.9 and 12.5 GB against 13.7 and 14.1. p99.9: 34 and 46 ms against 32
  and 53. Trap: HEAD's own load_test.go gives most players no body (a hero pick spawned none in that run; this tree's gives
  each its hero), so a run with each tree's own test file compares a light load with a full one.
- MEASURED 2026-11-26, the spikes (same runs, Ryzen 9 9955HX3D, 16 cores 32 threads, quiet mode): one match alone ran 3.94 ms a
  tick, worst 16.0 ms, 0.02% over 16 ms, none skipped, began late at most 12.5 ms; eight ran 6.95 ms, worst 25.4, 0.19% over,
  0.53% skipped, late at most 41.8 ms, while the process used 6.3 cores of 16. The same tick costs 76% more beside seven other
  matches with cores to spare: the spikes come from sharing the processor (clocks under the power cap, the two dies' caches,
  the scheduler), not from a match's own work. At the server's own limit (`gameMemoryLimit` 8 GiB) eight matches ran 0.41%
  over and 0.88% skipped, the collector 0.18 cores and twice a window: past the limit it collects more often, so a host of
  eight matches is smoother with more (`--max-ram`).
- MEASURED 2026-11-26, memory (`PERF_FIGHT=120 PERF_HEAP=dir`, heap after a collection every sixth step): 1.2 to 1.33 GB live,
  most of it read once a process for every match (the graphs 437 MB, of which `data.readShared` maps 220 MB; map collision
  187 MB; aim sheets 144 MB) and 240 MB the test's own (its fake network keeps every datagram: `bytes.Clone` under
  `e2e.wireNet.WriteTo`, the one owner that grows steadily). A match's own is about 130 MB (observers 100 MB, movements, entity
  records in flight), steady: no leak. The shared maps are `data.Object` (`map[string]any`), a group of eight slots even for
  a few keys; a smaller form would change the type every reader of the graph data uses, so it stays.
- MEASURED 2026-11-26, the ultimates and the threads. `PERF_FIGHT=120 PERF_FIGHT_ULTS=off` (a fight with no ultimate pressed,
  its own sums), two runs each: 8.88 and 8.89 ms a tick without, 9.82 and 9.80 with, 1,963 KB against 2,207 KB a tick. The
  fight's twelve players each press theirs every 8 s, so a real match pays a few percent. Most of the cost is the fall
  look-ahead of bodies the ultimates keep in the air (`mover.fallPeek` 3.4 s without, 5.5 s with), then made entities
  (`stepMade`), target searches and the observers. Threads (`tools/capacity.py run --matches 8 --seconds 90`, `GOMAXPROCS`
  8, 16, 32, two runs each, quiet mode): 16, the default (half the logical cores), ran 0.27 and 0.25% of ticks over 16 ms,
  skipped 1.03 and 0.53%, the worst 34 and 29 ms; 8 ran 0.75 and 0.76% over, skipped 1.25 and 1.64%, the worst 71 and 49; 32
  ran 0.42 and 0.22% over, skipped 1.62 and 0.58%, the worst 50 and 41. The default stays.
- MEASURED 2026-11-26, the laptop's performance power mode (`tools/capacity.py run --matches N --seconds 90`, `LOAD_EVENTS_EVERY=12`,
  16 threads, 32 GiB limit, one run each, this tree): 8 matches 5.93 ms a tick, 0.02% over 16 ms, 0.07% skipped, the worst
  20.6 ms, 4.8 cores; 12 matches 6.17 ms, 0.05%, 0.17%, the worst 22.4, 7.8 cores; 16 matches 6.59 ms, 0.78%, 1.23%, the worst
  52.8, 10.6 cores and 21 GB of process memory. In the quiet mode the same 8 matches skipped 0.53 to 1.03%: the quiet mode's
  power cap, not the code, made most of the spikes there. 16 is under the capacity guard's 2% (`maxSkipped`), so the guard
  takes them all; a host of 12 to 16 needs `--max-ram` over the 8 GiB default.
- MEASURED 2026-11-26, four more exact cuts. The fall look-ahead's second peek (the keys let go) is left out where no throttle,
  jump or crouch is held and the first peek read no step delay (a step reads nothing else of its command: `readCommand`,
  `aim`, `carrierLead`), and otherwise stops at the first peek's landing; its restore hands the checkpoint's own lists back
  (`restoreOnce`). `diffSnaps` skips a table two snapshots share (one `settle` found identical, which refuses every value the
  diff could find unequal to itself). `link.Cipher` seals into one buffer and opens in place. `PERF_FIGHT=120`, the same 24
  sums: `fallPeek` 5.65 s to 3.02 s, `diffSnaps` 3.03 s to 2.39 s, 2,207 KB and 19,064 objects a tick to 2,092 KB and 17,988.
  Tests: `TestFallFramesLeftIsTheSoonerOfBothPeeks`, the link package's known-answer vectors and `FuzzOpen`. Real players hold
  a direction in the air more often than the fight's, so the peek cut gives less there. What is left is flat: the graph VM's
  reads and reevaluation (each read about 1%), the observers' snapshot clones (`Replica.settle`, about 13% of the bytes), and
  the collector marking the shared graph data, which at the server's GOGC 400 is about 0.1 cores for eight matches.

## gap-avoid-teammate

Avoid as Teammate works from the client's player menu (`handlers/avoid.go`, seen in the client 2026-11-26 with
poked records; the server's own answers not yet tried in game, test plan in the PR):

| Id | Way | What |
| --- | --- | --- |
| 22208 / 22209 of 0x75D32AE2 | C>S | avoid / take the avoid back: { { PlayerID, BNetAccountID, platform}}, copied from the clicked player's record. The menu sends 22209 when its entry is checked |
| 20821 of 0x1A9879A4 | S>C | the avoid list, the same element per player (field names from the client's print of it, 20823). The stores it in the lobby status; the menu checks Avoid as Teammate when either id equals the record's, and the Social panel lists the players under "Avoided Teammates" (07C/82E4) while the list is not empty. It has no time: an avoid's end is the server's |
| 20816 of 0x1A9879A4 | S>C | one player record into the client's cache, which also adds a Nearby Players entry; sent for each avoided player at sign-in only, before that first 20821 and each followed by 20817 to take the Nearby Players entry away (`restoreAvoids`). A later 20821 (an avoid, its end) goes alone: the menu offers Avoid only for a player the cache has |
| 20822 of 0x1A9879A4 | S>C | { id}: "[name] will no longer be matched onto your team for 7 days." (07C/8184; the 7 is the client's own) |
| 20803 of 0x1A9879A4 | S>C | codes 113 (a friend), 114 (the list is full, the text names the client's 3), 115 (cannot be avoided now), red lines in the system feed |

The server takes an avoid only of a player met in a match within 7 days (`accounts.HasMet`, kept at each game's Joined),
not of a friend, at most 3 at a time, for 7 days (D49). The list goes at the login, after each change and at the next
presence refresh after an avoid ends. The matchmaker never puts the two on one team, in a new match and in a backfill
(`gamehost.RoomInfo.Accounts`, plus the players who may rejoin); custom games, free for all, a rejoin and the.team1 and
.team2 commands are not changed. The fifth different avoider within 7 days gives the avoided player letter 6, at most
once in 7 days (gap-sanction-letters); the client's data has 25 for this letter
(m_countForNotification), this server uses its own number (`accounts.AvoidLetterCount`). Not known: when the client
shows 834B ("Avoid as teammate has been temporarily disabled"), which no code references (UI data only), and the Career
Profile dropdown's route (not tried). Not done: the platform field is sent 0, as the 22208 of this server's records has it.

## gap-group-96

The group (`world.GroupComponent`) tells the client which objects are a player's own in a free-for-all, where everyone is on
one team. The server sends it only in a free-for-all: on each player, on each placed object and field of a player, and on the
player's own copy of a thrown object. Its wire layout (one entity id) is taken from the beta, not read from the 1.74 client;
the in-game checks on #285 are the evidence.

- Not sent for thrown objects the client builds without a group (Tracer's Pulse Bomb, Ashe's Dynamite, Echo's Sticky Bomb):
  they have no place for it. Their look does not depend on it: the Pulse Bomb's warning marker is coloured by the bomb's team,
  so its owner sees it red in every mode.

## gap-fog-of-war

With `OW174_FOG` on, a client gets no movement record of an enemy its player can neither see nor hear (`match/fog.go`, #774), so
a cheat that reads the game's memory has no new place to draw. Off by default: not tried in a game.

- **Still sent:** every enemy within 25 m, one that shot or used an ability in the last second (an ultimate: 4 s), a revealed one, one
  under half its health to Sombra (Opportunist), and everyone to a dead player, a spectator and a player who looks down from above (Meteor Strike). A
  body left standing while its player steers another (Junkrat with his RIP-Tire) is always sent. The creates carry a place, and so do the statescripts, the projectiles, the effects and
  the entities that are no body (a turret, a thrown object). Health and the ultimate's charge go as before.
- **Not a help against an aimbot:** who is in sight is sent.
- **Chosen, not read from the client:** the 25 m, the margins, the times and the place of the third person camera (3 m behind the eye
  and 1 m over it).
- **A late record:** the server looks along 10 of 75 lines a tick, so an enemy that comes into sight at once (a blink, a teleport)
  can be shown a few ticks late, and later still for a player far from the server. An enemy of whom only a narrow strip shows
  between two walls can stay hidden longer: 4 s in one of 266 cases in a recorded match.
- **Objects hide nobody:** an enemy behind a closed door, the payload or a player's wall is sent.
