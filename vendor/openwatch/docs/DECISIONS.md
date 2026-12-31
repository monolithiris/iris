# Decisions

Each decision gives the options, what is good and bad in each, the recommendation and why, and the default the work
goes on under. Decisions marked **user** are the project owner's to change; the work follows the default until then.

## Settled by the project owner

- **License.** OpenWatch Snapshot License, Version 1.0 (`LicenseRef-OpenWatch-Snapshot-1.0`, source-available non-commercial). See [component terms](LICENSING.md).
- **Retail launch with one DLL.** The game is started in retail mode and one DLL is loaded into it at launch. The
  game's executable is never modified, on disk or as a copy. Tournament mode is not built.
- **Seven additions are in scope:** separate settings files; the game kept off Blizzard's hosts; passwords, kick and
  ban; a small local admin surface; the fake client; test switches and commands; a second game on one PC.

## D1 (user). Licence wording

- OpenWatch uses the OpenWatch Snapshot License, Version 1.0 (`LicenseRef-OpenWatch-Snapshot-1.0`), with the consent of the OpenWatch, Gamayun, and ow1-revival copyright holders. Permissive third-party components retain their original licenses as documented in `NOTICE` and `LICENSES/`.

## D2 (user). The base

The base is the source whose structure the master adopts; other sources' parts are ported into it. Scored by
evidence: shown by a run of the game here, then its own tests passing here, then fewer assumptions, test cover,
clarity and fewer dependencies.

| Source | Run of the game here, as it stands | Its tests here |
| --- | --- | --- |
| ow-private-server `go/` | sign-in, main menu, Practice Range, hero select, spawn, movement, fire, killed by a bot, respawn, leave, exit; the client's command rate at 100% | 71 of 71 packages pass |
| Gamayun | sign-in, main menu, Practice Range, hero select, spawn, movement, fire, leave, exit; the game held at 31 frames a second | its `data/` is not in its repository; with another tree's data 38 of 43 packages pass |
| reference lobby server (MIT) (Python) | as Gamayun, at the client's frame cap; map collision absent here (flat floor) | 706 pass, 9 skip |
| menkai (C++) | not run: its match server needs a data folder gathered by.NET tools that would have to be downloaded | 2,512 pass, 421 skip without that data folder; one platform test fails |
| Gibraltar | not run: its route answers the sign-in with its own client module, a second DLL | 23 of 23 packages pass |
| glorp-1.74 | not run: built from ow-private-server's launcher and Gibraltar's packages | 40 of 40 packages pass |
| ow1-revival | not run: its own route patches the executable | its MIT lobby copy: 301 pass, 1 fails |

- **Recommendation and default: ow-private-server's `go/`.** It plays furthest here as it stands and all its own
  tests pass here. It is MIT. Its shortcomings are known and listed in the ledger: a shallow hero runtime, no match
  end, no password, four external dependencies.
- **Runner-up: Gamayun.** Its codecs, link and float arithmetic carry the most vectors (made by its Python
  ancestor) and it has one dependency; but the data its
  tests were made with is not in its repository and could not be matched here (its vectors want 448 graphs; the data
  files at hand hold 373, 393 or 760), so its tests do not all pass here, and it keeps the login service stream open.
- **What would have changed the choice:** Gamayun's own data made reproducibly from the user's install with its tests
  passing here; or recorded client data showing another source's runtime correct where the base's is not (the
  hero runtime is decided capability by capability in any case).
- **Two limits of that evidence.** Every source that reaches the menu does so by replaying the same recorded retail
  session (the base's lobby will not start without it; Gamayun's data loader requires it; menkai ships it), which
  OpenWatch never ships (D7): the login content is rebuilt whatever the base, so this does not change the ranking,
  but it is work the base does not bring. And the base's run used a flat floor for collision (its collision loads
  only from a remembered game path, not from the flag that run used): movement on real collision is still to be shown.
- One language for the server: Go.

## D3 (user). Which Gibraltar

- **Was the default: the public repository at `ccc8a8563c`.** Nothing of any private tree entered OpenWatch.
- **Decided by the owner:** Gibraltar's later development, past its public export, is taken where it beats OpenWatch:
  its code and its data measured from the client, each file cited in the ledger by the commit it came from
  (`Gibraltar@<commit>`, which may name a commit not yet in the public repository). Its notes, run records and research
  files are not taken. The owner holds the rights to Gibraltar's code, which its public repository licenses under MIT.

## D4 (user). The line between the server and an extra

- **Default:** in scope is what the client asks of a server in normal play, plus the seven additions. A project's
  other inventions (overlays, other DLLs, full dashboards with game art, operator give/take commands, tunnels,
  research probes, bridges between two servers) are extras, left out and listed in the ledger with their source.

## D5 (user). Listening and hosting

- **Default:** every listener binds 127.0.0.1 unless a host option is given. The host option refuses to start
  without password sign-in.
- The sources' lobby handshake keys its encryption with an all-zero key, so its stream keys follow from the two
  nonces it sends in the clear, and the game link's keys travel inside that stream; over a network both links can be
  read and any account name can be claimed. The client takes those keys from the login service referral and checks the
  server's proof with one of them, so OpenWatch issues four random keys per sign-in (DESIGN.md, hosting).
- **Explicit experimental hosting is enabled for remote testing.** The host must name its source URL; password
  sign-in remains mandatory; internal login service and admin listeners stay on loopback. Joiners reuse the host they
  dial for sign-in for lobby and game. `--advertise` is ignored (compatibility). What has run, and what is open,
  is in KNOWN-GAPS.md, gap-hosting.

## D6. How a hosted server offers its source (LICENSE Section 2)

- **A sentence in the README only.** Good: no code. Bad: players of a hosted server are not offered the source by
  the server itself.
- **The server tells each player where the source is.** The host option requires `--source-url` and refuses to start
  without one. The launcher displays it and the server prints it at startup. Keep that URL current.
  This implementation requires the option for both unmodified and modified public deployments per LICENSE Section 2.
- **The server serves its own source.** Good: nothing separate to publish. Bad: larger binaries to ship and build.
- **Recommendation and default: the server tells each player where the source is**, reinforced across CLI, HTTP headers/endpoints, launcher UI, and [README.md](../README.md).

## D7 (user). Game-derived data

The base reads 26 data files at run time, all derived from game metadata or traffic. In the sources, nearly all of
them were made with external tools not included in this repository.

- **Make each file on the user's PC from their own install.** Good: nothing taken from the game is shipped. Bad:
  needs extractors (a CASC/TACT reader and readers for each asset type) that no source provides in runnable form;
  large new work.
- **Ship functional data, never content.** Ship message layouts, identifiers, numeric tuning and the shape of the
  game's state machines; never strings, descriptions, art, recordings of live traffic, account data or content keys.
  Good: what every source does, minus what is not functional; the server works at once. Bad: functional data is still
  taken from the game.
- **Recommendation and default: ship functional data, never content; make locally whatever an extractor in the
  sources can already make from the install** (map collision at run time; the health-pack pads, which the match reads from
  the graph data the server makes from the install, below). Never shipped in any case: the recorded retail session files (they hold a real account id, Blizzard host names and voice-chat tokens),
  the content keys recorded from live traffic, game art and strings. Each file's origin and decision goes in the ledger.
- **Applied to the statescript graphs:** they are no longer shipped. The server makes them from the player's install
  at its first start (`internal/game/gamedata`: the install's content manifests read with the STU reader and mapped by
  `stu/graphmap`, 9 s on the development PC the first time) and keeps them in `local/cache`, named by the install's build and the
  reader's version, so a later start, and every test binary of a run, reads one file. `data/game_graphs_174.json.gz` and
  its Python extractor are gone; what is left shipped is what the install does not say (the STU type table, the extra
  bodies' file). The ruleset defaults come from the install too (the graph data's `rulesets` section), and so does each map's first entity (the
  `firstEntities` section: the number of records of its lights chunk plus that of its areas chunk, `stu/graphmap/firstentity.go`;
  `data/game_maps_174.json` no longer holds it). A start without the install's data is refused, unless a data pack made from an install earlier is there: `openwatch
  data build` makes, from the player's own install, the graph data, every map's collision and the physics of the map
  objects' models (their collision shapes and the nodes those hang on, `props.Rig`: no model, texture, sound or string),
  and `openwatch serve --pack <folder>` runs from it alone (`internal/game/datapack`). Like the collision caches it is the
  player's, made on their PC, and never in the repository (`docs/KNOWN-GAPS.md`,
  gap-graph-install). An add-on that reads the install may also have its own data in the pack (user, 2026-10-19: a
  pack is made "from what each host wants"): its manifest's optional `data` hook is run by `openwatch data build` for
  every enabled add-on, into `addons/NAME/` of the pack, and a server with the pack and no install, or started with
  `--pack` (which reads that pack alone), gives that folder to the add-on as `{gamedata}` (`addons/README.md`, `docs/DESIGN.md`, add-ons).
  A build writes only into a folder that is a pack and removes only the add-on folders it made (marked), so
  `data build --pack <the OpenWatch folder>` is refused and never deletes the add-ons installed there (an independent
  review of 2026-10-19 showed it did). The core knows no add-on and the folder
  is the add-on's own format; it is data made on the player's PC, and not in the repository, like the rest of the pack.
  Earlier builds wrote `event_presets` from install add-ons into this folder. This feature was removed (D42).
- The login and menu content the sources take from the recorded session is rebuilt message by message from
  functional data (DESIGN.md, "Login content"); event content that needs keys only a live service gave stays locked.

**The tables of the map objects.** The map objects, the mode script, the carriers, the breakable
props and the kill volumes (MERGE-LEDGER.md, row D11) read ten tables that the base's later development makes from the
install. The health-pack pads are rows of one of them too, and the server does not read those rows: by the default above
the pads come from the install, from the graph data the server makes there at its first start (`graph.Store.Placed`, the
placeables of each map's entity chunk that run a graph: 766 pads on 61 maps, the table's rows exactly, on all 350 maps and
modes of the maps' file), where the first pad table, made by its own extractor, read 629 on 45 maps (only the maps with a
chunk key in `collision_props`, and by definition, 0xFC2 and 0xFC3, which left out the 137 pads of 0x1C89 and 0x1C8A). By the
same default, what an extractor can make would be made on the player's PC.

- **Make them on the player's PC at the server's start.** Good: nothing more that is taken from the game is in the
  repository. Bad: the extractor in the tree (`cmd/extract-objects`, gone now) made several of the ten and read others to do it; those came from
  external asset-extraction programs not in the tree and not required of a
  player, and for one of them the tree had no script at all.
- **Ship the five only those tools make, and make the other five at start.** Good: the larger part (95% of the shipped
  bytes) comes from the player's own install. Bad: two ways for one kind of data to reach the server; a start reads
  every map of the install; and made beside the tree's graph file the objects' table is not the shipped one (below), so
  the match would have to be looked at again with it.
- **Ship all ten.** Good: a match has its objects at once and the same on every PC; every value in the tables is
  functional data as this decision draws the line. Bad: 1.29 MB more that is taken from the game is in the repository
  (7.5 MB as JSON), and one table is of a kind that was not shipped before: `idle_poses`, numbers worked out from
  animation files.
- **Recommendation and default at the time (superseded: the reader below took the place of every table): ship all ten**, `idle_poses` among them. The pad table of the local folder,
  its extractor and its start-up step are gone; the pads come from the install's graph data (above), and the pad rows of
  `map_objects` are not read.

Nothing of the ten ships any more: the last table, `map_breakables` (81 maps, 20,924 slots, 292 definitions with zones), went with the
reader below.

- **Read from the install instead, one table at a time.** A table that a reader of the install gives row for row no longer
  ships, so none of the ten does now. The routes (the waypoints with the cubic that leaves each and an up vector, the payloads'
  start waypoints and the path followers) come from each map's entity chunk in the graph data the server makes from the
  install (`props.Routes`, kept by `stu/graphmap` as the cache's "routes" section, `graph.Store.Routes`): on the 62 maps
  the removed `map_routes` covered, its 2,716 waypoints, 39 payloads and 757 followers value for value (a -0 the table
  wrote as 0), and 8 maps more that are not in `game_maps` (checked once against the table in the
  history). The kill volumes (each damage area's place, mode identifier, amount, two flag bytes and the boxes of the
  area it names) come from the same chunk and the map's area chunk, opened by its GUID (`stu/graphmap`, the cache's
  "killVolumes" section, `graph.Store.KillVolumes`): the removed `map_kill_volumes`' 64 volumes on 47 maps value for
  value, and none on the other maps; three of its four volumes without a box get theirs, since their maps' area
  chunks were missing from the removed `map_area_keys`, whose 67 rows each name the chunk the GUID opens
  (checked against the table before it was removed). The models of the definitions whose model the server reads (the ones it makes and the breakable
  props) are each definition's `STUModelComponent.m_model` with the content key of the model's file (the cache's
  "definitions" section, `graph.Store.ModelOf`), which the collision library reads the file by: the removed
  `object_models`' 728 definitions and 637 models, model and content hash alike (checked against the table before it was removed). The idle poses are
  the mean of each bone's position and rotation keys in the animation a definition's
  `STUMirroredIdleAnimComponent.m_idleAnimation` names (`internal/game/anim`, the cache's "idlePoses" section,
  `graph.Store.IdlePose`): the removed `idle_poses`' 71 definitions, 41 animations and 484 position and 305 rotation
  means, each within 1e-5 of the table's five decimals (checked against the table before it was removed). An object that carries
  riders plays the same animation as a loop instead (the cache's "definitions" section, "idleClip", `graphmap.idleClipOf`, read by
  `graph.Store.IdleClipOf` and posed each tick by `match.solid.idleAt`): the file's keys of the bones the collision hangs on, else the
  component's baked server pose (`m_gameDataAnimation`), with the file's frame rate for a placeable's `m_startFrame`. The clips a door's collision plays are in
  the definition's own flat data (`STUMirroredPropAnimComponent`): for each alias its graph plays, the clip's file, its length and the
  translation and rotation of each bone the collision hangs on, sampled over the clip (the panels of most doors slide; the
  Control maps' gates swing) (the cache's "definitions" section, "clips",
  `graphmap.clipsOf`, read by `graph.Store.ClipOf`: the pose of a bone at a time is linear between the samples and
  held at both ends, `graph.Clip.PoseAt`); the length is the animation file's own header duration field in every clip of six doors checked, so no
  animation file is opened for a door. What each of those definitions is made of
  (the flag letters the objects' code asks about) is read from its components with the model (`graph.Store.Flags`): the
  removed `definition_components`' letters on all 854 definitions the objects, statics and breakable props name, but the
  platform letter `P`, which no definition had and which is dropped (checked against the table before it was removed). The objects and the statics are the
  entities the maps' entity chunks place for the server (`graph.Store.Placed`, with the scale, and `Statics`, the cache's
  "statics" section: the placeables that run no graph), the graphs of each with the definition's variables and the map's over
  them (`graph.Store.GraphsOf`), built by `mapobjs.LoadTable`: the removed `map_objects`' 5,787 objects on 87 maps with their
  10,498 variable values, and `map_static`'s 2,312 statics, all but 7 rows whose mode identifier no mode of their map lists
  (checked against the tables before they were removed); the install gives 1,091 objects more on those maps (547 of them statics of the table, whose graph was not
  among the 22 the table was cut) and, on 6 Workshop maps, 2 placeables each that the table's maps never covered. What the
  match creates for the clients (the objects with a model that it does not host, and the statics) is the same on the 87 maps
  (a diff of the creates of every map and mode before and after). `definition_graphs` was only the extractor's input and went
  with it. The breakable props are the placeables of each map's entity chunk that own bits of its field of breakable zones
  (`stu/graphmap`, the cache's "breakables" section, `graph.Store.Breakables`), with, for each definition they name, whether the
  client alone breaks it or it cannot break (the flags K and X) and the health of the zones of its model (`props.ModelZones`, in
  the definition's record: `graph.Store.ModelOf`), built by `breakables.FromStore`: the removed `map_breakables`' 20,924 slots on
  81 maps field by field, its 887 lists of zones, and the zone the runtime keeps for each bit (checked against the table before it was removed); the install
  gives 14 maps more with 1,465 slots, 785 of them for the server to break, so the collision cache is read as version 9 (10
  since it keeps the out-of-world solids too: MAP-OBJECTS.md, "Kill volumes"). 167
  slots on 15 maps share their first bit with another, and the removed table's order of those gave the runtime a zone that the
  chunk's order does not; the zone's health is now the one most of the slots of the bit have (HYPOTHESIS in
  `breakables.NewState`, equal to the table's on all 15 maps).

- **Functional data.** Every string in the ten is a hexadecimal identifier (a definition, a graph, a variable, a tag, a
  mode identifier, a waypoint's uuid, a file's hash) or one of the flag words; everything else is numbers and booleans.
  No name, no text, no art, no recording. The hashes (`ckey`, `ekey`) name files of the player's install, as the ones
  `collision_keys_174.json` and `collision_props_174.json` already hold for the maps; they decrypt nothing and are not
  the content keys of the never-shipped list, which are the decryption keys recorded from live traffic. Nothing of
  that list changes.
- **`idle_poses`, the new kind** (no longer shipped: read from the install, above). For each bone an idle animation of an animated map object moves (484 entries) it
  holds the mean, the least and the greatest of the keys of the bone's position track, in metres, and for 305 of them
  the mean of the rotation track as a quaternion; no key frame and no track is kept. The server reads the two means, in
  one place: the collision library puts an animated object's collision shapes, and the frames of the nodes a rider is
  kept in, on the bones' idle pose instead of the model's bind pose (`props.pose`, through `ModelShapesPosed` and
  `ModelNodeFrames`). Without the table the shapes of those 71 definitions stand on the bind pose (the extractor's
  note: on one car 0.33 m too high); nothing else is lost.
- **Nothing is made again.** `cmd/extract-objects` (the last of what made the tables) is gone with its table: the server reads the
  maps' first entities, the breakable props, their models and the definitions' flags from the graph data it makes from the
  install (`graph.Store`), at its first start.

## D8. The login service stream and the frame rate

- Shown here: with the published relay, while the login service stream stays open the game runs at 31 frames a second
  by its own counter (the relay's 30 ms receive wait); a server that closes the stream once the sign-in and the lobby
  referral are done keeps the client at its full command rate.
- **Default:** the server closes both streams the client opens (the first after the referral, the second, a logon
  only, after its logon), and the DLL's receive wait is measured at 30 ms and at 0 before either is kept or changed.
- Replaced by D32: with this relay's receive, which does not wait, the closes made the client sign in again.

## D9. Checks this machine cannot run

- Go's race detector needs cgo and a C compiler for cgo; none is installed and installing one would be a download.
  **Default:** the gate runs without the race detector here, and the gaps file says so.

## D10. Driving the game in proof runs

- Proof runs that need play (the Practice Range, abilities, leaving) send mouse and keyboard input to the game's own
  window, only while it is the foreground window, and capture that window to read its state. Evidence of behaviour is
  taken from log lines and counters, never from a picture alone.

## D11. One server process

- **The base's two processes** (lobby and game server, joined by a loopback control socket). Good: shown working.
  Bad: the socket listens on whatever address it is given, has no authentication, and the lobby uses whatever answers
  there first, so another program can take over match control.
- **One process**, the base's lobby-to-game-server contract kept as an interface inside it (as Gamayun runs).
  Good: no control socket to attack; one program, one command. Bad: a change to a shown-working layout; the game
  server's memory settings must be kept for the whole process.
- **Recommendation and default: one process.**

## D12 (user). Where accounts and passwords are made

- **Only on the server's machine**, through the local admin surface. Good: a password or verifier never crosses a
  network; simple. Bad: a remote player cannot register or change their own password; the host does it for them.
- **Also remotely**, the new verifier computed in the player's launcher and sent over the sealed sign-in channel.
  Good: self-service. Bad: more to build and prove; account creation open to the network must be rate limited.
- **Recommendation and default: only on the server's machine.**

## D13. The local-peer model

- Processes of the same user on the same PC can already read the game's memory, so OpenWatch does not try to defend
  against them; it still gives them nothing for free: the launcher's login service forwarder accepts only the connection
  of the game it started, the lobby admits only a client that proves the sign-in key, and the admin socket needs a
  per-run token.

## D14. Static checks in the gate

- **staticcheck at its defaults, as the base's CI names it** (its pinned version, built from module source).
  Good: the base's own choice. Bad: measured here, it reports 104 findings in the base: 91 unused-code, 7 in the
  correctness class, 2 of a dubious construct (SA9004), 4 naming-style (two of which would rename `bits.EOF` and every
  use of it).
- **Defaults without the two naming rules** (ST1011, ST1012). Good: every defect check stays on; no API renames in
  ported code. Bad: two style rules off.
- **Also the base's lint ratchet** (golangci-lint, which reports only code changed since a revision). Good: more
  rules. Bad: a large extra dependency; its ratchet design suits pull requests, not a tree built from ports.
- **Recommendation and default: the defaults without the two naming rules.** Every finding in the correctness and
  unused-code classes is examined as its package is ported: a defect is fixed and the fix named in the ledger; dead
  code is removed.

## The design review

One adversarial review of the design found thirteen problems; each was checked against the sources before acting.

| # | Finding | Checked | Done |
| --- | --- | --- | --- |
| 1 | The base reaches the menu only by replaying a recorded session that is never shipped | Holds (its lobby will not start without the file, which names Blizzard hosts); but every source that reaches the menu needs the same file, so the base's ranking stands | Login content rebuilt as scheduled work; D2, D7 |
| 2 | One fail-safe rule for the whole DLL makes the network policy fail open | Holds | The policy fails closed: the game is not resumed unless every hook is in |
| 3 | The ported policy misses paths (inbound sockets, socket creation, WinHTTP proxy calls, specific-interface binds, Vivox's late load, a character-class "numeric" test) | Holds, except one cited import: the client does not import a connect-by-name call (those are hooked anyway) | Full hook set listed; P3 drives the occasional paths |
| 4 | The lobby-to-game-server control socket is open | Holds | One process; the socket is removed (D11) |
| 5 | "Passes its keys" let a weak runtime pass | Holds | P7 requires every judgeable state change reproduced; what the keys cannot judge is named |
| 6 | P6 softened "the client's error log stays empty" | Holds | The brief's wording restored |
| 7 | No throttle on password guesses, no tamper-evident audit, account creation and password change unspecified, channel integrity unstated | Holds | Throttle and lockout; hash-chained audit; creation and change on the server's machine only (D12); AES-GCM channel with counters |
| 8 | Loopback ports open to other local programs | Holds | D13 |
| 9 | Only one of the client's two login service streams is closed | Holds | Both closed; P5 measures after both |
| 10 | The base's run used a flat floor for collision | Holds | Noted in D2; P6 asks for real collision |
| 11 | The gate does not check the ledger and notices | Holds | Added to the gate in the test plan |
| 12 | No race detector and no compensating review | Holds | A lock audit in the phase-8 safety read |
| 13 | The frame-rate measure was not named | Holds | P5 names the game's own counter and the server's count of command frames |

## The launcher and the DLL

Decisions D20 onward. The DLL holds the relay and the network policy and nothing else (the owner's words); the launcher
starts the game suspended, loads it and decides whether it may run.

The DLL also holds the runtime-configured Warden guard (`dll/warden.cpp`, #807).

### D20. Hooking the exports of system DLLs

- **MinHook, vendored.** Good: small, widely used, and the same code already runs in two of the sources' DLLs; it patches
  only the first bytes of an export of a system DLL, inside the game's process. Bad: third-party code (a trampoline
  builder and an instruction-length decoder) inside the DLL.
- **Hooking code of our own.** Good: no dependency. Bad: new code in the riskiest place, to be proven against the start
  of every hooked export on every Windows build.
- **Hooks in the game's import table.** Good: no code is patched. Bad: it changes the game's image, which the owner's
  words forbid, and the game's own import table holds almost nothing (it resolves its calls at run time), so most calls
  would not be seen.
- **Recommendation and default: MinHook**, the copy Gibraltar carries without its patch-writer extension. It is pinned by
  its ledger row (source commit and path), its licence and copyright notices are in [NOTICE](../NOTICE), and attribution is in [CREDITS.md](../CREDITS.md) and [NOTICE](../NOTICE). The build compiles its
  C files with the DLL's.

### D21. The game starts no other program

- **Refuse every process start.** Good: the helper programs in the client's folder (crash reporters, an embedded
  browser) would be separate processes with network access of their own that the DLL cannot police; refusing keeps them
  off the network too. Bad: if play needs a helper, it stalls; a run shows whether any start is tried, and the log names
  each one.
- **Allow named helpers.** Good: nothing needed is lost. Bad: each is a process outside the policy.
- **Allow all.** Good: the simplest. Bad: a child process bypasses the policy.
- **Recommendation and default: refuse every process start**, logged by name. The refusal is widened only on evidence
  from a run.

### D22. The relay

- **The published relay, rewritten with a build check.** Good: its way of working is shown here (the client reached the
  Practice Range through it in three runs); the build check makes it leave a client of another build alone. Bad: the
  addresses are those of one build.
- **A relay for any build.** Bad: nothing in the sources finds these objects without the build's addresses.
- **Default: the first.** Before it swaps anything the relay compares the image's header (time stamp, size, check sum)
  and every slot of the byte stream's and the TLS stream's method tables with the locally prepared client profile (`local/client_profile.json`), which
  is read read-only from the user's own client executable file; a test runs the same check against that file. The machine type and the
  entry point are not compared: a game started suspended has them as the file has, but its own start-up code rewrites
  them (and parts of the data directories) in memory as soon as the loader has run in the process, which loading the DLL
  starts; the header was read before and after to see this, and the time stamp, the size, the check sum and both tables
  are the same after. On any difference the relay swaps nothing, leaves the game as it is and the log says which value
  differed; the launch goes on. A swapped stream's target is logged by name and port, never its bytes.
- **The scan was measured and changed (D29).** The published relay scans the heap every 8 ms for ever; on the client a
  scan took 340 ms once its heap had grown to 2.5 GB.

### D23. The relay's receive wait

- **30 ms, as the published relay waits.** Shown here: with the stream left open by the server, the game ran at 30 to 31
  frames a second by its own counter. Bad: that.
- **0, no wait.** Good: the receive returns at once. Bad: a client that polls in a tight loop may use a processor core for
  it; nothing here has measured that yet.
- **Default: 0.** The setting is in the launcher's request. The server keeps the client's stream open (D32), which
  relies on the receive not waiting. The proof run for the frame rate (P5) measures it by the game's own frame counter
  and by the server's count of client command frames.

### D24. What the launcher checks of the game

- **The executable's size and SHA-256 against the manifest's line for it.** Good: the relay and the settings change rest
  on the bytes of this build, the executable is the file the DLL is loaded into, and the check reads one file. Bad: the
  other files of the install, such as the voice DLLs the game loads from its folder, are not read at launch;
  `tools/client.py verify` checks all of them on demand. A file swapped between the check and the start is not caught,
  which D13 puts inside the user's own trust.
- **Every file of the install against the whole manifest at each launch.** Good: complete. Bad: about 26 GB read each
  time.
- **No check.** Bad: the relay would act on a client it was not made for.
- **Default: the first.** The launcher refuses any other file with a message that names the difference, and starts nothing.

### D25. The order of a launch, and what the launcher writes into the game

- The launcher checks the executable, starts it suspended in its own folder, changes the two settings names in its memory,
  loads the DLL by running `LoadLibraryW` in the game (the launcher's own address of it, since system DLLs are mapped at
  one address in every process of a boot), finds the DLL in the game's own list of loaded modules, writes the request
  block, runs the DLL's start function in a second thread of the game, reads the answer, and lets the game run only when the
  start function returned 0 and the answer says the whole hook set is in force. Otherwise the game is ended, and has not
  run an instruction of its own.
- **Into the game's memory the launcher writes:** the DLL's path, the request block (the log path, the destinations and
  names the game may reach, the relay's port and wait: no secret) and the two settings names. Under the game's folder it
  writes nothing.
- **Loading the DLL after the game has started to run** (what the sources do) cannot put the policy in force before the
  game's first instruction, so it is not used.
- `openwatch play --check-only` does everything up to the answer and then ends the game instead of letting it run: it shows
  that the executable, the DLL and the policy are right without the game running a single instruction of its own.

### D26. The game's language argument

- The client shows a black screen when it is started without a language its build has installed, so the launcher passes
  `--tank_Locale` as two of the sources do: the Windows user's language when the install's `.build.info` lists it, else a
  language with the same first two letters, else `enUS`. `--locale none` passes nothing and `--locale CODE` passes that
  code.

### D27. What the DLL's log holds

- **One line per event, and the counts every five seconds when they changed.** The start (its commit, the number of
  destinations and names allowed), the policy (hooks installed, the self-test), the relay (the build check and why it was
  refused, each swapped stream's target by name and port, each pipe opened and closed by the server), each refusal by name
  or address (the first time and then at each power of two of its count), and a line of the counts of the policy and the
  relay. Good: the log is the evidence for the proof runs, and the counts show how often the client asks its stream for data.
  Bad: a log that grows; it grows only with new events and with changes of the counts.
- **Never:** a payload byte, a password, a token or an account name. The relay logs lengths and counts only.
- **Default: as above.** The launcher's tests read the log for each refusal the stand-in game's routes meet and check that it
  holds no payload, command line or folder (DESIGN.md, the network policy).

### D28. The tests that start a stand-in game and load the DLL into it

- **What happened.** The gate ran the launcher's tests that start a stand-in program suspended, load the DLL into it and
  call the start function: the steps the launcher takes with the real game. Microsoft Defender's behaviour monitor ended the
  test program each time (six runs in a row; its finding was Behavior:Win32/DefenseEvasion.A!ml) and removed it, so the
  package's tests failed as a whole. Nothing in the code was changed to get past the finding.
- **Allow the build folders in Defender.** Good: the gate runs every test every time. Bad: a machine-wide setting that needs an
  elevated session and is the machine owner's to make, and it would hide real findings in those folders.
- **Run those tests only when asked** (`OPENWATCH_GATE_INJECTION=1` in the gate's environment). Good: no machine-wide change,
  and every other check runs on every commit. Bad: the gate's line says `injection tests: off (D28)`, and those steps are not
  covered by the gate until someone turns them on.
- **Rewrite the launcher so the monitor does not see these steps.** Refused: that is hiding from a security product, and the
  steps are the ones the design needs, written the plain way.
- **Default: run only when asked.** The tests stay in the tree and skip without `OW_INJECT_TESTS=1`. P1 and the close (phase 8)
  need a run with them on at HEAD, or the finding recorded in KNOWN-GAPS.md (`gap-launcher-injection-tests`); whether to allow
  them on this machine is the owner's call.

### D29. How often the relay scans the client's heap

- **What was measured.** The relay finds the client's login service stream objects by scanning every private writable region of
  its heap up to 128 MB. In a run of the real client the heap was 7 MB for the first five seconds (a scan took 1 to 2 ms) and
  2.5 GB in 5,474 regions after that (a scan took 340 ms, the longest 411 ms), and the published relay's scans follow each
  other with 8 ms between them: one processor core busy and about 7 GB a second read from memory for the whole session.
- **Keep the published relay's scans.** Good: nothing new. Bad: that load, for a program whose job is to stay out of the
  game's way (P5).
- **Scan in bursts when the client dials, and slowly between.** The policy tells the relay of every connect it lets through;
  the relay scans every 8 ms after a dial of the login service port (the client makes its stream objects when it dials), for 3
  seconds at most and until a quarter of a second after it swaps a stream, and otherwise sleeps 16 times as long as its last
  scan took, at least 8 ms and at most 5 seconds. Good: while the
  heap is small the scans are as fast as the published relay's, and with a large heap the load falls to a few per cent. Bad:
  new code joining the policy's connect hook to the relay; a stream made without a dial of that port is found only by the
  slow scan, up to a few seconds late.
- **Find the stream object when it is made, by a hook on the client.** Refused: an inline patch of the game's code,
  which the owner's words forbid.
- **Default: the second.** The launcher gives the DLL the port the client dials (`bnet-port`); without it the relay scans as
  the published one does. The log counts the dials and each scan's time, so a run shows the effect; the effect on the
  client's frame rate is measured with P5.
- Changed by D33: between dials the relay scans only while a dial waits for its stream.

### D30. The voice component's late load

- **Watch the loader and refuse the voice component's start when its DLL loads.** Good: voice is refused once, by name.
  Bad: a hook on the loader, which is more code in the riskiest place, and it gives nothing the socket, name and HTTP
  hooks do not already give.
- **Leave it to the socket, name and HTTP hooks.** They patch the system DLLs' own code, so a library the client loads
  later is caught as well: the voice component imports Winsock and WinHTTP, and every call it makes to either meets them.
  Good: nothing new. Bad: a voice attempt is refused call by call (each logged) and not once, and no run has driven voice
  chat yet (gap-policy-paths).
- **Default: the second.** The design review's finding that the ported policy missed the late load is met this way, not by
  a watch on the loader.

## The server's local listeners

### D31. Which local connections the server takes

- **What was found.** A review of the sign-in found that the login service stall, the login service RPC and the lobby counted
  their connections by address only, and every program on the PC shares 127.0.0.1 with the game: four slow local
  connections held all of the lobby's handshakes (shown by a test), and 32 held all of the stall's or the RPC's slots,
  so the game could not sign in. A local program could also make the RPC allocate about 59 MB with one Connect listing
  190,000 services, before any identity check.
- **Count a local connection by the program at its other end.** Good: a misbehaving program uses up only its own share.
  Bad: per-program caps in each listener, and programs are cheap to start, so a determined one still crowds out the game.
- **Take a local connection only from a game the server serves**, found by the process at its other end as the
  login service sign-in already finds it (a process of the game's executable, or a game on the launcher's roster when it
  starts several), before a byte of the connection is read. Good: no other program holds a slot, so the caps protect the
  game; one rule for the three listeners and the sign-in. Bad: a look-up of the system's connection table for each
  connection; a local program that is not the game cannot use the listeners (none needs to).
- **Leave it, as D13 trusts the user's own programs.** Good: nothing to build. Bad: any program can lock the game out.
- **Default: the second.** Each refusal is logged the first time and then at each power of two, counted by the refused
  program. Also: a Connect listing more than 64 listeners or services is refused (the game lists two and three), and a
  lobby connection that has not logged in within 30 seconds of its handshake is closed. A lobby connection from another
  address, as when hosting, is counted by its address as before.
- Changed in part by D40: the listeners take any process of the game's executable, registered or not, and the account
  is the login service sign-in's, by the game's registration. The launcher's roster is gone.

## The login service streams

### D32. The server keeps the client's login service stream open

- **What was found.** With the server closing both streams (D8), the client took each close for a lost login service
  connection: it sent "leaving the game" to the lobby and signed in again, 2 to 7 times in a run, and
  once showed "unable to log you in" before the menu. The base's server also closed its stream a second after the
  referral, and its client did not sign in again: by then the client had gone further in its own steps after the login
  (the base sends recorded content this server does not). A run with every stream kept open had one sign-in in six and
  a half minutes, no leave message and no error screen, and the client sent a keep-alive every 21 seconds; its frame
  counter read 297 to 302 in hero select and in a match (the game's cap is 300), as in a run with the streams closed,
  and the server counted the client's command frames at the full rate.
- **Close both streams (D8).** Good: no stream for the relay to serve. Bad: the loop above.
- **Close only the first.** Good: one stream fewer. Bad: still a leave message and a second sign-in in every run.
- **Keep every stream open, and end a signed-in one only when it has sent nothing for two minutes.** Good: one sign-in,
  no leave, no error screen. Bad: the relay serves the stream for the whole session (the client polls it once a frame,
  and each poll returns at once) and the server keeps one connection per game; a relay that waits on its receive, as
  the published one does for 30 ms, would hold the game's frame rate down (D23).
- **Default: the third.** The RPC's sign-in time (30 seconds) bounds only the sign-in.
- Shown at 51512e6, the commit of the change: one logon in five minutes, 14 keep-alives answered, no leave message, no
  error screen, and the relay scanned twice in the whole run (D33).

### D33. The relay scans only while a dial waits for its stream

- **What was measured.** In two runs of the real client the relay saw eight dials of the login service port, and each dial's
  stream was swapped 69 to 339 ms after it, inside the burst that follows a dial. The slow scans between dials found
  nothing more, and each read about 4.4 GB of the client's heap in about 0.7 s, every 5 s or so for the whole session:
  about 0.12 of a processor core, 248 scans in a 22-minute run. With the stream kept open (D32) the client dials once.
- **Keep the slow scans between dials (D29).** Good: a stream made without a dial the relay is told of is still found, a
  few seconds late. Bad: that cost for the whole session, for nothing in any run.
- **Scan only while a dial waits for its stream.** The relay counts the dials it is told of and the streams it swaps; it
  bursts after a dial as before, keeps scanning at the slow pace while a dial's stream has not been swapped, and with
  every dial's stream swapped it does not scan until the next dial. Good: no scan once the client's stream is swapped.
  Bad: a stream whose dial the policy's connect hooks do not see is never swapped (the client would then not reach the
  server, and the relay's log would show no swap); a dial that makes no stream keeps the slow scans going, as before.
- **Default: the second.** Without a dial port (`bnet-port` absent) the relay still scans as the published one does.

### D34. States whose value the server cannot give

- **What was found.** The encoder now writes every state class the client's codec table has a layout for, but for
  three classes that heroes use the runtime cannot give a value the client needs: the spray (every hero: its hit on
  the wall), the delayed switch (Reinhardt, Mei, Sigma: its side) and the teleport (Sombra, Doomfist: its due time).
  Each value's interoperability behavior was verified against client protocol expectations.
- **Send them with zeros, as Gamayun and menkai do.** Good: the client learns when each state goes on and off. Bad:
  with no hit the client takes the spray it placed off the wall, the delayed switch is forced to its false side, and
  the teleport ends at half its length after the frame.
- **Keep them unsent while they are on.** Good: the client keeps its own prediction of them, as it did before. Bad:
  their switching on and off and their timers do not reach it.
- **Default: keep them unsent,** each to be sent once the runtime models its value (the delayed switch first, from
  Gamayun's node; the spray needs a ray cast against the map; the teleport's due time depends on the client's
  interpolation time, which the server does not know). KNOWN-GAPS.md, gap-statescript-payloads.

## Password sign-in, the admin surface, kick and ban

### D35. The password sign-in's form and its limits

- **Carry the password proof inside the login service RPC** (a service of its own on the relay's pipe). Good: no new port.
  Bad: the proof would travel on a pipe that is plaintext by design before any sealing, and a game on another PC needs
  its streams sealed anyway.
- **TLS with a pinned certificate.** Good: a known protocol. Bad: a certificate to make, keep and pin; it proves the
  server, not the player's password, and a certificate store is machine-wide.
- **A small service of its own:** one connection proves the password (SRP-6a, package srp) and gets a session; each of
  the game's login service streams then opens a connection of its own that names the session and a channel index and is
  sealed under keys of both (package securechan). The login service RPC that serves joined games takes the account from
  the channel and nothing the game sends. Good: a fixed binary form of a few messages, one port, the RPC unchanged.
  Bad: one more listener.
- **Default: the third,** on TCP 13726 (127.0.0.1 unless hosting). Limits: 8 connections being read per source and 256
  in all, counted before a byte of a connection is read; 10 starts a minute per source and per account name, known or
  not, the source's limits met before a name is counted, and at most 4,096 keys counted at once (a source's or a
  name's starts, failures and lock: a sign-in is let in only while there is room for its own and for what a failed
  proof of it and of every sign-in in progress may add, so a failure is always counted; while there is none, every
  start is refused); 4 sign-ins in progress per source; 5 failed proofs in a minute lock the source and
  the name out for 5 minutes; a failed proof is answered after 250 ms, doubling with each failure in the minute up to
  4 s; 10 s for a whole sign-in and for a channel's opening, from the connection's start; sessions live 24 hours, 4 per
  account (the oldest ends), 1,024 in all; 8 channels per session, an index used once, and a channel counts only once
  its first frame has proved its keys. A source is the peer's IP address, an IPv6 one counted by its /64, which one host
  holds whole. Every refusal, whatever its reason, is the same one byte to the launcher; a refusal by a limit comes
  before the challenge, so its timing tells it from a failed proof, though not an unknown or banned name from a known
  one. A banned or suspended account's right password passes the proof, and its game's login service logon is refused
  (D46).

### D36. The local admin surface

- **A loopback TCP port and a per-run token in a file only the server's user reads.** Good: one small protocol, a
  command line client, no web page. Bad: a token file to keep and clean up.
- **A named pipe with an access list.** Good: no port. Bad: Windows-only code and an access list to get right.
- **Commands typed into the server's own console.** Good: nothing to authenticate. Bad: `openwatch play` keeps no
  console for that, and scripts cannot drive it.
- **Default: the first.** A free loopback port; its address and a token of 32 random bytes in `local/admin.json`,
  written at start and removed at stop; one JSON request per connection; acts run one at a time. An act that changes
  something (an account's password, a ban, a kick, an admin flag, a test switch, a test command) is appended to the
  audit log first, with only its named arguments, and runs only if that succeeded; the log's head is then written to
  `local/audit_head.txt` and to the server's log, and compared at the next start. A password is typed into
  `openwatch account` on the server's machine (twice, never shown); the command makes the verifier with 600,000
  iterations and sends only that, over loopback, so the password never leaves the command. The command does not ask
  the server to prove itself: a program of the same user that took the port of a server stopped without removing its
  file would get the next request, which D13 leaves to the user's own trust (such a program can read the records file
  itself). The folder of those files is the user's alone (D39).
- **The map every queue plays is one more act, `map.set`** (`openwatch admin map`, and `.forcemap` in chat for the
  players allowed the chat commands; `.map` loads a map for the player and its group). It is the choice the base's dashboard made
  through the matchmaker's forced map, which nothing called once the dashboard was left out (D4). It names a map by id,
  whole name or a part of one name (a name that several maps share, as the two Numbani, means the one the game plays), and `none` takes it off (`random`, `off` and `default` are accepted as aliases; with no map forced each card plays its own maps, picked at random among its pairs that are on). The act of the admin surface is audited like the other
  acts that change the game; `.forcemap` typed
  in chat sets the same choice through the matchmaker and writes no audit entry, as no chat command does (the chat log
  has the command's name and how it ended). It is kept across a restart (user, 2026-10-17) in `local/operator.json`, with the server-wide
  players-to-start and the settings (DESIGN.md, "The local admin surface"); the queue cards' own players-to-start stay
  in `matchmaking.json`, as the base kept them.

### D37. Kick and ban

- **A kick** revokes the account's login service sign-ins, closes its login service streams (the local games' RPC and the
  joined games' RPC), ends its password sessions with their channels, and ends its lobby session with the client's own
  text for a session that login service's services ended. **A ban** marks the account banned, so that the login service
  logon of every game of that account, joined or of this PC, is refused (a joined game's launcher proves the password
  first, D46), and kicks it with the client's own text for a banned account. **A suspension** does the same
  until its time is over, with the client's own text for a suspended account; it then ends by itself. A ban replaces a
  suspension. **`account.ban-ip` is a ban that bars addresses** (#756; `account.ban` bars none): those the account
  signed in from within the last 7 days, and each new one it signs in from later. From a barred address no account is made and no other account
  signs in; the banned account still gets its own screen. An address many players share (a private network, a tunnel, a
  relay) is never barred. Lifting the ban lifts its addresses, which are kept in `local/barred_addresses.json`. This is
  the server's own rule, not retail's.
  Both keep the admin's reason in the record, which the player is not shown. A login service logon refused
  for a ban or a suspension is answered with its error code alone (0x34 banned, 0x35 suspended), so the client shows
  its own login screen for it in place of "DISCONNECTED". **A new password** for an
  account that has one ends its play as a kick does, so that nothing the old one opened outlives it. A password
  sign-in under way when the account's sessions are ended gets no session: its proof is refused like a failed one.

### D38. Joining a server

- `openwatch join` signs in with the account's password, then holds the game's login service dial on 127.0.0.1:1120 and
  takes its relay's pipe on 127.0.0.1:21120 (apart from a server's ports on the same PC), lets through only the game it
  started (by its process id), and carries each pipe into a new channel of the session. The game may reach those two
  loopback ports and the lobby and game server the authenticated welcome names. The launcher selects the local IPv4
  route for a remote game's UDP socket; the DLL uses that interface for UDP while TCP and the ordinary default
  remain on loopback. The allow-list still restricts destinations. See gap-launcher-join for client acceptance limits.

### D39. The local folder's access list

- **Leave the folder's inherited list.** Good: nothing to write. Bad: on a drive whose root lets every signed-in
  account modify its files (a second drive's default), any account of the PC reads the admin surface's token and the
  password records, and can rewrite them and the audit log.
- **Give each secret file a list of its own as it is written.** Good: only those files change. Bad: every writer must
  remember it, and a file another account planted earlier, or a folder whose list another account can change, stays
  open.
- **Default: the folder.** At each start the server gives `local` an access list of its own, kept from inheriting, that
  lets in only the user and the system and that every file and folder in it inherits; it does not start when it cannot,
  or when the folder, the password records, the audit log, its kept head or an address file belongs to an account
  other than the user, the system or the administrators. `openwatch admin` and `openwatch account` do not trust an
  address file that such an account owns. On other systems the folder's mode is 0700.

### D40. Two games of one PC

- **The launcher registers each game with the server, by its process, before the game runs.** It names the game's
  process id and account while the game is still suspended: in the server's own process when it started the server,
  else through the local admin surface (D36) as an audited act, whose entry holds the account as asked (none: the
  server's own). The server keeps the process's start with the registration. The listeners still take any process of
  the game's executable (D31); the login service sign-in names the account: a registered game's own, none for a process no
  launcher registered while a game is registered, and the server's account while none is. A registered game logs in to
  the lobby only with a sign-in of its own account; a game that joins with a password signs in by its password (D38). A
  registration whose game has ended is dropped. The account is spelt as its password record spells it. Names are one
  account's when they are alike once their letters are lower-cased and the spaces round them taken off, as the
  account's id and profile take them: a ban on one is a ban on all, a kick ends all, and one running game plays the
  account whichever of them it is registered under. Good: two games of one executable, each with its own account,
  named by the process the system's table gives and not by anything a connection says; a process id given to a later
  process is not taken for the game. Bad: a launcher must reach the server before its game runs; a game started
  without its launcher's registration signs in as no account while another game is registered.
- **A server port per game.** Each game dials login service on a port of its own and is signed in by the port. Good:
  nothing to register. Bad: any program of the PC can connect to a port, which D31's check of the process exists to
  stop; more ports to allow and to keep clear.
- **A copy of the executable per game.** Each game runs from a path of its own, and the path names the account. Good:
  nothing to register. Bad: a copy of the client for the user to make and keep apart from the install.
- **Default: the first.** An account plays one running game and a process one account; the registration of a game
  that has ended gives way to the next. `openwatch play` registers its game and takes it off once the game has ended,
  and a refused registration ends the game before it runs.

### D41. Proving two games in one match (P8)

- **Run two games of one PC at once**, each with its own account, in one match. Good: the proof the item asks for.
  Bad: two clients at once on the PC where the proofs are made, which have so far run one game at a time.
- **Two PCs**, a game on each. Good: two clients without sharing a PC. Bad: it proves a game that joins another PC,
  not two games of one PC, and hosting for another PC has not been run on this line (gap-hosting).
- **Leave P8 open, its server side tested with stand-in games**: processes of one executable registered with accounts
  of their own sign in through the server as those accounts, and one that no launcher registered is refused. Good:
  the registration and the sign-in run in the gate. Bad: two clients of one PC in one match are not shown.
- **Default: the third**, until the first is chosen. gap-second-game-run says what is tested and what is not.

## Add-ons that change the install

### D42. An add-on that changes the game's install (historical; superseded)

> **Status:** Superseded. Install-modifying add-on support was removed before public release; OpenWatch never modifies the player's local game client installation.

A storage patch (an external install add-on: a new archive, active `.idx` files rewritten at the same
size, a new build config, `.build.info` last) changes the install the launcher otherwise never writes (D24, P4, P12).
OpenWatch ships no game content (D7); such a patch is an add-on of its author's, and the core decides only how it is
let near the install.

- **The add-on applies and reverts by itself, the core trusting it.** Good: no code in the core. Bad: a crash in the
  middle of a non-atomic `.idx` rewrite leaves a broken index the next game reads (the client's TACT strings name a
  repair marker, `data/CASCRepair.mrk`, which login service would answer by repairing toward a build its CDN does not
  have); nothing checks what the patch wrote, or that its revert put everything back.
- **Apply before each game and revert when it ends.** Good: the install is the original between games. Bad: two long
  writes per game, and a game killed with the launcher leaves the patch on anyway.
- **The core runs the add-on's hooks and keeps its own record (default).** The change is on the install while the
  add-on is enabled (the user's choice, 2026-10-16): enabling applies, disabling reverts. The core takes a record of
  the install before the apply (every file's size and time; the metadata and what the add-on declares it modifies
  hashed and copied), keeps a journal of every step, refuses an apply whose change falls outside what the manifest
  declares, and puts back from its own copy what a revert left different, so a misbehaving or dead add-on cannot
  leave the install broken unseen. The full check of every file against the install's manifest runs on enabling, on
  demand and when the quick check of a launch finds a difference; the quick check runs at every launch (the user's
  choice, 2026-10-16). Good: what the add-on does is checked from outside it, and a cut is finished at the next
  start. Bad: the core cannot put back a file it did not copy (a rewritten archive): such a change is refused, or ends
  in needs repair until the user removes what differs; the game started outside OpenWatch while the patch is on reads
  the patched install, which is the patch's purpose; the full check reads the whole install (about 28 GB).
- **The full check keeps a record of what it read, and later ones read only what changed (user, 2026-10-16, after the
  switch of an optional events add-on took 83 s before its 20 s apply).** Alternatives: hash everything each time (83 s at every
  switch, the fault), or drop the full check at a switch and leave only the explicit one. Chosen: the record `install-check.json`
  (path, size, time, SHA-256 per file, tied to the install's folder and its active build key, at most 30 days since
  every file was last hashed), a switch hashing again only the files whose size or time moved, the files it has not
  seen, the storage's metadata and what an installed add-on says it modifies; `openwatch addons verify` ignores the
  record and is the full read. Good: the second check took 20 ms on the user's install. Bad, and the reason it is
  enough: size and time are what the quick check of every launch already trusts for the archives; a rewrite that keeps
  both (a tool that sets the time back by hand) or damage under the file system is seen only by `verify` or by the
  30-day limit. Without a record, the first full check is started by itself in the background when the server starts
  and when the launcher opens (only when an install add-on is installed and the install has its manifest), and a
  switch that comes while it runs waits for it.
- **The record is kept per install, outside the OpenWatch folder (user, 2026-10-19, after the hosting PR's CONNECT.md told
  a player to update by replacing the whole OpenWatch folder).** Until then the journal, the snapshot, the install's
  manifest, the full check's record and each add-on's `{state}` were in the OpenWatch folder's `local/addons`. A
  replaced or deleted folder then left the install changed with no record to put it back, and two OpenWatch folders on
  one install each kept a record that could contradict the other. Alternatives: inside the install (refused: the core
  writes nothing of its own there, and `target` refuses a core folder inside it), or the old place with a warning (the
  fault stays). Chosen: one folder per install, `%LOCALAPPDATA%\OpenWatch\install-record\<SHA-256 of
  casc.InstallPath(install)>`, the layout and the key of TripleFault's `userStorageRoot` and `storageStateDirectory`
  (`cmd/openwatch/storage_state.go`, PR 70), so that every OpenWatch folder that points at the install, by whatever
  alias or letter case, finds the same record. It is a sibling of his `OpenWatch\storage`, not inside it: `casc`'s
  `readDescriptor` refuses a state folder that holds a file it did not write. The root is replaced by the environment
  variable `OPENWATCH_INSTALL_RECORD` (the tests, the end-to-end run and an odd machine), not by a flag like his
  `--storage-state`: the one value has to reach the server, `play` and `join`, the commands of `addons` and `admin`, the
  first check the server starts as a program of its own, and the launcher window's quick check, and a test that has
  none refuses the real folder. The lock files lie beside the folder (`<key>.journal.lock`, `<key>.check.lock`), so the
  one lock of the install is shared by every OpenWatch folder and every program: one writer at a time, and the second is
  told which process holds it and what it does. What an older version left in `local/addons` is moved once, by the first
  program that reads the record, into the folder of the install its journal names: copied into a temporary folder beside
  the new one (each file hashed on both sides), renamed into place, and only then the old folder removed, all under the
  install's lock (`internal/addons/legacy.go`); `casc.PrepareState`, which imports a legacy patch journal in the same way,
  was not used because it reads `casc`'s own journal, not this one. A cut between the rename and the removal leaves two
  identical places, and the next program only finishes the removal. An old and a new record that are not the same are
  never settled by guessing: the move is refused with what each says and which folder to delete, and the old folder is
  not read again. Good: the record outlives the OpenWatch folder and is one for the install. Bad: one install has one
  change at a time, and the record is the install's while `addons.json` and `addons/` are the folder's. **An OpenWatch
  folder that does not have the add-on installed at all (no `addons/NAME`: a folder just replaced to update, as CONNECT.md
  says, or a second folder on the install) and finds the install changed by NAME in the record leaves the change on
  (user, 2026-10-19).** It does not revert it at `play`, `join`, `serve` or `addons prime`; it says in one line, on the
  console and in `logs/addons.log`, that the install has NAME's change and that `openwatch addons off NAME` reverts it from
  the core's own copies (which works from such a folder); it offers none of NAME's events (its catalog and its joined
  games' package id come from the add-ons it has installed); its quick check does not flag the install, because the
  record explains the change; and it refuses to apply another add-on over it, with the same way out. Why: reverting
  there would cost every update of the folder a revert and a re-apply of up to 20 minutes, and two folders on one
  install, one with the add-on and one without, would apply and revert in turn. The alternative, taking the change back
  whenever a folder's enabled add-ons differ from the record, keeps the install as that folder's add-ons describe and
  was not chosen. What stays as it was: an add-on that is installed in the folder but not enabled is applied-but-disabled,
  and disabled means reverted, from its own revert and the core's copies.

Only one such add-on may be enabled: `.build.info` names one build. A test may run hooks only on an install under the
temporary folder. DESIGN.md, "Add-ons that change the install", has the details; gap-install-addons what is not shown.

The server offers the lobby events such an add-on adds (its `event_presets` file) only while the journal says it is
applied: the core's own record of the install, not the add-on's word. A server started with `--pack` has no journal to ask
(a host with no install, or told to read only the pack): `openwatch data build` copies the presets and writes the id of the
package (`casc.PackageID`) into the add-on's folder of the pack, for every enabled add-on that names `event_presets`, and
the server offers from there the events of the add-ons whose folder holds both, to the games whose sign-in id is that id
(a game of the host's own PC: when its journal says that add-on's package is applied); the pack is made for the players'
installs, so the condition is that the add-on is enabled when the pack is built, not that it is applied on the maker's PC
(user, 2026-10-19). It runs one of them for a client only when that
client's own install has the change, decided per client at its sign-in (the user's decision, 2026-10-19: TripleFault's
per-player filter, `Patched`, adapted to this record): a game of this PC has it whenever the journal says applied, since
the install is this PC's; a game that joins from another PC says the id of its add-on's package in the first frame of
its sign-in channel (OWS3), and the server counts it when that is the id of the package of the add-on it has applied.
The package is the file the add-on's manifest names in `package` and the id is `casc.PackageID` of it, the digest the
legacy package package carries, which is the same on every PC by construction and the value TripleFault's launchers send. A
digest of the journal's record was not used: it hashes files of that PC's install (`.build.info`, the rewritten `.idx`),
and that they come out equal on two PCs that applied one package is unmeasured. Zeros, another id, an add-on that names no package or a package that cannot be
read count as not having the change; the id is the game's own word, so a game that lies only changes what it is sent
itself, and it is judged once, at its sign-in. A stock 1.74 event runs for every client (gap-install-addons). A client
without the change whose event is an add-on's is not left without one (the user's decision, 2026-10-19): it is shown
1.74's own edition of the same celebration type (`EventDef.Kind`; the add-on's `lunar_2019` is a Lunar New
Year, so it sees `lunar`), the first preset of that Kind in `catalog.EventPresets`, and no event when 1.74 has none of that
Kind. The admin acts that switch events say how many connected players lack the change and what they see instead.

TripleFault's PR 62 (merged into their main as 233fe508) decided the same subject the other way: its D42 had the
launcher apply the package (`data/openwatch.res`, shipped with releases beside the program) before every game, `play`
and `join`, keep the original metadata in `local/storage`, and the server offer the package's editions only to a game
whose launcher registered the package's id. That is the second option above, with the install patched outside the
core's record; merging their main kept this decision and removed that launcher path (`cmd/openwatch/storage.go`,
`internal/app/patch.go`, the `patch` of a game's registration). Their remote-hosting commit d7b6307d (merged as
ae2ca62c, PR 70) went further along that path: a persistent journal per install under `%LOCALAPPDATA%` that `play` and
`join` keep (`--storage-state`, `cmd/openwatch/storage_state.go`), and the applied package's id carried in the first
frame of every password-sign-in channel, which the server compared with its own package for the sign-in
(`IssuePatched`, `Session.Patched`). Merging it kept this decision again: the launcher keeps no patch journal and no
`--storage-state` (the core's own record, above, is kept in the same user folder layout, per install), and the server has no `.res` of its own to compare with. What is taken is the protocol, because
their launchers speak it (OWS3, `internal/signon`), and the consumer chain in this decision's form (2026-10-19:
`IssuePatched`, `channelPatched`, `Session.Patched`, `catalog.ActiveEvent`'s `patched`), with the add-on's package
named by its manifest in place of a `.res` beside the program, and `join` sending that package's id when the add-on is
applied on its PC. And `internal/casc`, theirs file for file (D43): any journal an install add-on
reads is checked in full (its install, every backup, the original build) before
it is trusted. What stays of the former path, and is still true: OpenWatch ships no game content (D7) and no storage-patching tool. One event runs for an account
at a time; the admin surface switches an account, or every account and the template of new accounts, from one event
to another, and the event it had stops.

## The storage reader

### D43 (user). One storage reader

Two readers of the install's storage grew from the base's `internal/game/casc`: ours read the install by its own metadata
(build info, keyring, encoding table, manifests, bundles) for the graph data, and TripleFault's PR 62 moved it to
`internal/casc` and made it read and write the storage for the event patch, opening it to other programs (`pkg/casc`,
which their tools repository builds on). The user's choice (2026-10-17): theirs is the only reader. What only ours had
is on `internal/casc` now: the install's own keyring read at the open (`installKeys`), the framed BLTE block, a file by
its encoding key from the indexes read once (`Install.ReadEncoded`, the map collision's object models), the build
number from `.build.info` alone (`BuildNumber`) and a loose asset's content key (`Manifest.ContentKey`). The install as
the graph builder reads it, an asset by GUID over the text, speech and root manifests with their bundles indexed once,
is `gamedata.Source`, the shape of LeSqueed's PR 63 (`native-data-reader`, built on `internal/casc`), so that PR applies
over it. The graph data made through it is byte for byte the data made through the former reader.

Two readers of the structured data (STU) stay, each for what the other cannot do without loss:

- `internal/game/stu` (with `stu/schema` and `stu/graphmap`) decodes structured-data classes from the player's local
  install into the records the server's graph data is made of; its callers
  are `gamedata`, `stu/graphmap` and the end-to-end rules.
- `internal/casc` is a read-only storage reader; storage writing and cross-build asset patching have been removed.

### D44 (user). When the owner is corrected

The owner's decisions of 2026-10-14, 2026-10-18 and 2026-10-19 (D43 and D44 on the vm-casc-parser line, ported after
LeSqueed's vm-casc-parser commit c6a7e5c6):

- The owner's client is put in the server's state of its own body by one switch, `OW174_CORRECTION`, which
  `openwatch serve --correction` sets as the server starts and the admin surface's settings change while it runs
  (`correction.Mode`, read in every frame).
- **`server`** (the default, the switch not set): only while a movement the client cannot predict moves the body
  (`driver.BodyScript.ServerMoves`): a server-only state of the role table's `server_move` family, a state of its
  `server_position` family (the pin marker, the rewinder: the client holds the body for the server's states), or a node the
  client does not run moving the body (a TeleportTo). No hero is corrected for its kit. A local server for testing runs it, so
  every difference between the server's mover and the client's prediction stays in sight.
- **`always`**: in every frame, once the client has the body, as retail did. A server played over a network runs it, so a
  command lost or late puts the client back on the server's body; a record equal to the client's prediction does nothing.
- **`off`**: never; each client keeps its own prediction.
- `always` is not a fix for a desync: a difference seen under `server` is a gap in the server's mover, found and fixed there.
- The one other case (2026-10-19): a choice of the client that nothing it sends tells the server (the frame it applied a chunk
  in, when the datagram that acknowledges it ends one frame after the chunk's frame) may be corrected; anything the server can
  derive must agree instead. The server keeps its own estimate and the owner is corrected (`BodyScript.ServerMoves`) from the
  frame the choice acts in until the client has acknowledged a chunk built after it; each such correction is logged with its
  cause (`[correct]`). An acknowledgement two or more frames after the chunk's frame is decided and corrects nothing. Its
  consumer on this tree: the end of a state the client does not end itself (`BodyScript.EndInFlight`), after LeSqueed's
  vm-casc-parser commits 085b1968 and 6cd3d1ce (gap-correction-per-state).
- The grapple's begin (2026-10-21): an undecided apply frame of the begin keeps the server's estimate and corrects nothing
  (`nodes.grapple` recache; since 2026-11-13 the grapple casts from the throw's start and reads no apply frame, KNOWN-GAPS
  gap-grapple). In the 2026-10-21 07:04 session every hook's begin was undecided on a local server (the owner
  corrected at each) and the client let its hook go while the server pulled the body; in the 07:19 session with the switch
  `off` the hooks held. vm's consumer of the frame after the estimate (LeSqueed's vm-casc-parser commit 9dc94f71) is left out.

### D45. A joined game signs in again after its session is lost

The game shows "unable to log you in" and a LOGIN button when its login service stream ends. LOGIN opens a new stream. The
launcher carries it in a new channel of its session. Before this, the server refused that channel when it no longer knew
the session (a restart, a kick, the session's life, or 8 channels used), and the game stayed on its login screen until
the player started it again from the launcher.

- **Keep the sessions in memory only (before).** Good: no keys on disk. Bad: every restart of the server leaves every
  joined player on the login screen; only a new start of the game gets in.
- **The launcher keeps the password for the game's run and signs in again when the server refuses a channel.** Good:
  LOGIN works after any lost session, with the same proof as the first sign-in; a ban or a new password still refuses
  it. Bad: the password stays in the launcher's memory while the game runs (it was cleared after the sign-in).
- **The server keeps its live sessions in a file while it is stopped.** Good: a restart is not seen by the player, with
  no new sign-in. Bad: the session keys are on disk while the server is stopped (mode 0600 in `local`, as the password
  records; the start reads the file and removes it).
- **Cap the open channels, not the channels ever opened.** Good: a game that loses its stream many times signs in again
  each time. Bad: a session can hold more used indexes (capped at 1,024).
- **Default: all three changes.** A restart keeps the sessions (`local/signon_sessions.json`). A crash loses them, and
  the launcher signs in again. A kick ends the session. The game dials again at once, so for 10 s after an end the
  account's sign-ins are refused before the challenge, as a limit refuses them; the game then stops at its login screen,
  and LOGIN signs in again, as retail allows (measured 2026-11-20: without the hold a kicked game was back in the menu
  0.7 s later). The hold tells that an account was kicked in the last 10 s, as the other limits tell what they count
  (D35). A new password refuses that sign-in; after a ban or a suspension it passes, and the game's logon gets the
  client's own screen for it (D46). A session holds 8 open channels and 1,024 used indexes; an index is used once, also across a restart.

### D46. A banned joined game is shown the client's ban screen

A banned or suspended account's launcher was refused at the password proof like a wrong password (D35, D37), so its
launcher said only "The sign-in failed.", and a joined game kicked by the ban showed "TIME OUT COMMUNICATING WITH
LOGIN SERVICE SERVICES." at LOGIN. The client has its own login screens for a banned account (login service error 0x34) and a
suspended one (0x35), which the server's login service logon already sends (`rpc.Refusal`), for a game of this PC.

- **Refuse at the proof (before).** Good: every refusal is the same byte; nobody learns that an account is banned.
  Bad: the banned player sees only a failed sign-in, which reads as a wrong password, not the retail screen.
- **A status byte of its own for a ban, sent only after the proof passed.** Good: the launcher can say why. Bad: a new
  byte in the sign-in's form, which older launchers do not know; the launcher's text is not the client's screen.
- **Let the right password pass and refuse the game's login service logon.** Good: the client shows its own screen, as
  retail did; only someone who proved the account's password learns of the ban, which retail also tells them; a wrong
  password, and an unknown name, get the same byte after the same delay as before, so a name still cannot be probed.
  Bad: a banned account gets a password session, a welcome and the clean-install policy, so a ban no longer ends the
  launcher's part at the proof.
- **Default: the third.** The first reply of a banned or suspended account is its own record (`passwords.FirstReply`).
  The session it gets carries channels to the login service RPC, whose logon is refused with 0x34 or 0x35 alone
  (`refuseBanned`); a refused logon is issued no sign-in, so the RPC gives it no referral to the lobby and no key the
  lobby or the game server takes. The welcome holds addresses only, the same for every account, and the policy is the
  install's file list, which every joiner gets. A suspension that has ended signs in.

### D47. A letter waits in the profile until the player's OK

The client has its own letters (a warning, a thanks for a report; asset type 0EB): the login popups show the list 43000
fills, and the OK of one sends 43100 with its id (gap-sanction-letters). The server must choose when a letter is sent and
when it is gone.

- **Send a letter once and forget it.** Good: nothing to keep. Bad: a game closed before its popups ran never shows it.
- **Send the letters at each login until the client's OK of each.** Good: the letter shows however the game
  ended, and goes only when the player read it, as retail's "until ACCEPT". Bad: a list in the profile and a handler.
- **Also send a letter at once to a player who plays.** Good: none, as the login popups run only at the login; the list
  would hold it twice at the next login of the same game. Bad: a second copy to read.
- **Default: the second.** A letter is kept in the profile (`letters`, `accounts.AddLetter`) and sent with each login in
  43000, before the login popups; the OK removes it (`handlers.letterRead`, which takes only an id and type the profile
  holds). An id is the time the letter was given in milliseconds, so a late OK of an old letter names no new one. A
  letter of a type the player has not read yet is refused (the client's letters allow no duplicate), and so is a 17th;
  a letter past its days (the client's own m_notificationLifetimeDays) is no longer sent.

### D48 (user). The biped block in the movement records

The owner's decision of 2026-11-15, option A of two: a body's movement records carry its biped updater's animation block
(`STUAnimParamUpdater_Biped3P` inside the record's animation state), as
the retail server sent it, "because it is a retail thing". Option B was to send no block and keep the hit volumes at the walk
clip's first frame, where the client's rewind poses a body with no block.

- The block carries the stride phase the server keeps (`world.BipedPose`, `match.bipedPose`), the category word, the stop time
  and the input and ground ticks of the updater's sub-state; the rest as the updater's reset. A record against a reference sends
  only the bytes that changed (about 5 bytes a tick for a walking body).
- The hit volumes a shot meets are posed at the same phase as the record carries it (`arena.BodyVolumes`, `recordStride`), so
  the server's hitscan and the client's rewind agree. What the drawn body and the projectiles meet is unchanged.
- Only a body whose set names the biped updater has the block, chosen from the set's data (`animset.Set.BipedUpdater`), not
  from a hero list. The aim variant (STUAnimParamUpdater_Biped_NPC) is in no set of 1.74. The owner's own records carry none.

### D49. How an avoid holds in the matchmaker

A player avoids up to 3 others for 7 days (the client's own numbers, gap-avoid-teammate). Retail's first version had no
cap and no time, and one much avoided player could not find games; the cap and the time were its answer.

- **An avoid holds however long the queue waits.** Good: the player is never put with a player it avoids, as retail
  said; three slots and seven days bound what one player can do. Bad: a player avoided by many waits longer, most on a
  server with few players.
- **An avoid gives way after a wait.** Good: no long waits. Bad: the avoid does not hold when it matters most, and the
  player is told a broken promise.
- **Default: the first.** An avoid is kept for team placement both ways (who avoids and who is avoided), so the two can
  only be opponents. Players in one party play on one team whatever they avoid: the party chose that, and a party is
  never split. Only a player met in a match within 7 days can be avoided, so new accounts cannot avoid a player they
  never played with to give it the avoid letter (a spectator meets no one). Custom games, free for all and a rejoin of
  one's own match are not changed. The wait estimate reads the same avoids, so it does not promise a match the avoids
  keep from starting.
- A backfill keeps apart the match's players whether or not they are in the lobby, and the players who dropped and may
  rejoin (on their teams), so a Rejoin does not put an avoided player next to them.
- Moves the players make themselves are not checked, on purpose: the room commands.team1 and.team2 and a custom game
  room's moves. The player chose the team; an avoid limits only what the matchmaker chooses.
- The avoid letter comes at most once in 7 days, and only an avoider not already counted gives it.

## Hit tests

### D50 (user). How far back a hit test draws the others

- **What was found.** Players are hit after they reach cover on their own screens ("hits behind walls", 2026-12-07). A
  shot, a predicted projectile's flight and a command's cast are tested where the shooter's client drew the others: the
  command's frame less the view delay its client claims (`combat.viewTick`, `launchViewBack`, `match.inCommandView`). The
  claim is the client's lead plus its interpolation, about its round trip plus 35 ms, held only to the round trip plus
  200 ms (`server.ViewDelayMargin`, a sanity bound). The client has a limit of 250 ms (first read as none,
  corrected 2026-12-29): past it, it draws and tests a player's body ahead by the rest. Live 2026-12-07
  03:02: claims of 93 to 267 ms, round trips 59 to 231 ms. A target is hit up to the shooter's view delay plus its own
  one-way time after it took cover.
- **The whole claim (as before).** Good: every shooter hits what his screen shows. Bad: the target pays for the
  shooter's ping; a 230 ms shooter hits targets 300 ms after they hid.
- **A fixed cap on the rewind, whatever the ping.** Good: a target is never hit more than the cap after it hid; a
  shooter under the cap loses nothing; one number to tune. Bad: a shooter over it sees hits the server does not take,
  and must lead by the rest.
- **A cover check** (refuse a rewound hit on a target the shot's line cannot reach now). Good: only shots into cover
  lose. Bad: a second cast for each hit; a target that steps out and back is treated by where it is, not by fairness.
- **Default: the client's own limit, 250 ms** (`OW174_REWIND_CAP`: MS or `off`; 200 ms until 2026-12-29, when the user asked to
  follow retail's netcode). It applies to hit tests only: the shot's
  targets, a predicted projectile's flight and a command's cast, search and ray (`match.cappedCommandView`): a search
  or ray that hurts is a hit test too. Moves and the graph's own place reads keep the whole claim
  (`match.commandView`), as the bodies a move meets, the platforms it stands on and a flight aimed from a place read
  (Mercy's Guardian Angel destination) must be where the client had them. A hard point a ray aims at takes the cast's
  capped view (`inOwnCommandView`), so the aim and the body it tests agree. An ally (Ana's dart, Guardian Angel's pick)
  is held to the cap like an enemy: a shooter over it may miss an ally at the edge of a range. Accepted: over the cap a
  search picks at the capped tick and the graph's place reads test the pick at the whole claim, so Guardian Angel's range
  test (4 < d < 40) may refuse an ally the pick kept at the 40 m edge, or the reverse. A shooter loses
  nothing under about 215 ms round trip, and over it his client leads for him.

## Other players' bodies

### D51 (user). When a body's record for the others is taken

- **What was found.** Other players' bodies stopped and jumped on screen ("u can see players lag/jitter in movement",
  2026-12-07). The server steps a command when its datagram comes (`TakeCommands`), and the time dilation keeps the client's
  newest command at the packet frame (`OW174_COMMAND_LEAD` 0), so a frame's command comes right about its tick: before or after the
  tick's records are made. A datagram that waits for the match's thread comes a tick or two later (live 2026-12-07: p99 25
  to 34 ms). A tick's record of the body then held no step, one or two, and the other clients pose it from its records by
  their ticks with no extrapolation. Bench: a walker whose commands come two in a tick and none in the next is
  shown 0 and 0.176 m a tick. Retail ran a command at its tick with the client a frame ahead, so its records held one step each.
- **Run each command at its frame's tick, as retail did.** Good: retail's timing. Bad: the core of the command intake and the
  step changes; every timing the server matched to the client moves; high risk of new desync until checked in a game.
  **Built 2026-12-29 behind `OW174_COMMAND_LEAD` (1 or more), off by default until it is played**: a datagram waits at the
  connection until just before the tick of its newest command (`server.Client.waits`), so the intake and the step are as they
  were, and the shown delay below is a frame less for each frame of lead. In recordings of live matches, 90.8 % of the ticks
  had one command a player, and 99.0 % had with a lead of 1.
- **Show the body as a command a few frames back left it.** Good: the simulation is unchanged; only the others' records and
  what follows from them (their hit tests by the records, their moves against the body) move later. Bad: the others see the
  body later by the delay; a body moved with no command (a respawn) is shown by the old records for the delay.
- **Default: the second, 2 frames** (`OW174_SHOWN_DELAY`, 0 to 6; 0 is the old way). The record of tick N is the body as its
  newest command of a frame at most N - 2 left it, kept when that command was stepped (`Player.keepShown`, `shownAt`). The body
  as it is now is shown instead while no command past N - 2 has come (the client is behind), when the kept one is more than
  8 frames older, for a bot, and for a pet the controls drive. Bench: the walker above is shown 0.0881 m every tick.
- **Hit tests follow the lag.** A shooter's client draws the record of its view tick, which shows the body the delay
  earlier, so the hit test reads the place kept that many ticks before (`combat.Config.ShownLag`, `seenBy`). Only a client's
  shot: a bot or turret aims at the body where it is now and is tested there. Without it a
  dash (over about 19 m/s: 0.6 m in 2 ticks, past `seenDrift`) was tested where the server had it, 2 ticks ahead of the
  drawing. A tick whose record is built now (the client behind) is still read the lag back: its place comes from the
  viewer's records when they are within `seenDrift`, so only the turn and stance are 2 ticks old then. The rewind cap
  (D50, `OW174_REWIND_CAP`) holds the view delay alone; the lag comes on top, as the shooter's client drew the body that
  much earlier, so a kept place can be read up to the cap plus the lag back (200 + 32 ms).
- **Accepted: the rest is not delayed.** States, health, effects and a death go at their tick, so they lead the movement
  by the delay (32 ms): a death shows with the body 2 frames short of where it died. A hit's effects play on the
  entity, where its client draws it. Delaying the whole entity was not done: health and states feed the HUD and the
  predictions of the others.

## Workshop dummy bots

### D52. Whether a dummy bot follows its hero's AI

Create Dummy Bot's own text says the bot "will only move, fire, or use abilities if executing Workshop actions" (DATA,
0x0DE000000000CA6B). The Practice Range's training partner is made by the same action (0x265F n5). Before this, the
partner ran her hero's AI controller and moved, aimed and fired as it asked (a228d5c87), which players saw as a bot that
fights back.

- **The bot takes its AI's requests.** Good: the training partner and Workshop dummies look alive. Bad: against the
  action's own text, and a Workshop script that moves or turns its dummy fights the AI for the body.
- **The bot takes none of them.** Good: matches the text; Workshop actions alone move it. Bad: the training partner
  stands still unless a Workshop action moves it.
- **Default: the second.** The controller still runs and only its requests are dropped (`match/herobrain.go`
  heroBrainOf). INFERRED: the text says what the bot does, not how stock stops it; whether stock's AI controller runs on
  a dummy at all is not read from the client.
