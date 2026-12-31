# Map objects: what the port rests on

The map objects, the mode script, the carriers, the breakable props and the kill volumes come from ow-private-server's
later development (MERGE-LEDGER.md, row D11; DESIGN.md, "Map objects and the mode script"). The comments in the code say
what each part does. This file holds the findings that several of them rest on, each with what kind of finding it is:
**read** in the client by the source, **measured** by the source in a run of its own server with the game, or a
**guess** (HYPOTHESIS in the code). None of it has been seen in a run of OpenWatch (KNOWN-GAPS.md, gap-match-rules).
The source's own notes are `docs/MAP_OBJECTS.md`, `docs/KILL_VOLUMES.md` and `docs/CLIENT_PARENT_CHANGE_RE.md` at
ow-private-server@adcd74e1ac, which are not in this repository; what is said here to be read or measured is said
there.

## The parent frame of a rider

- **Read** (in the beta build's ground probe; the 1.74 step makes the same calls). The client's mover makes the entity
  under a body its parent when the entity has the carry marker (component 0x4D; flag `C` of `graph.Store.Flags`)
  and a movement, idle-animation or platform component. The movement state then names the parent's entity and a
  sub-index and holds the body's place in the parent's frame, and the mover takes the body along with it.
- **Measured.** The frame is that of the model node the part under the feet hangs on, and the sub-index is that node:
  with the place kept in the entity's own frame, the client's place and the server's differed by the node's height on
  the payload cart (0.76 m) and on a car (0.8 m) and agreed on the lifts, whose node is the entity's origin. So
  `mover.Carrier` is asked for a node's frame (`match.nodeFramePose`: the node's place in the model, scaled and turned
  with the object, and the node's own turn first), and the frames come with the shapes (`collision.Library.ObjectFrames`).
- **Measured.** The client has the parent one to two ticks after the server's ground probe finds the carrier and is
  still in its frame two ticks after the ground is gone, on the ground or in the air. The server takes the parent at
  once and gives it up after two ticks (`mover.parent.attach`, `mover.parent.detach`, `mover.parent.in_air` in data/client_constants_174.json): replayed over the source's
  recordings, its parent is the client's to the tick or a tick early at 19 of 31 ride starts, and to the tick at 10 of
  23 ride ends, within a tick at the other 13. The payload cart is not explained by it (the client had it 2 to 14 ticks
  before the server).
- **Read.** When the state leaves a parent's frame, the client adds the parent's velocity to the body's. The server
  adds what the carrier moved the body by in its last tick (`mover.carrierVelocity`): a jump from a rising lift leaves
  it faster by the lift's speed.
- **A guess** (INFERRED in the code). A statescript's move of a carried body (a dash's step, a relocation) does not
  change the parent: the source read that the client changes the link in the mover's step alone, when the step's ground
  probe names another entity or sub-index, and that a state's place is read and written through the parent's matrix.
  What the client's move state itself does with the link was not read. So the server keeps the parent through the move,
  works the place in its frame out again from where the body now stands (`mover.scriptMoved`), and lets the probe end
  the parent two ticks after the body has left the carrier, as after a step off.
- **Measured.** On a lift the client's spring offsets go to 0 after a change of parent. The server clears the body's
  spring three ticks after one (`mover.SpringZeroAfter`): replayed over the source's two recordings it lowered the
  spring's error a little at the ride starts (0.0316 to 0.0301 m and 0.0421 to 0.0416 m) and left the ride ends where
  they were or a little lower.
- **Measured.** The client shows an object that a graph moves (a lift, the cart) from the records it is sent, about
  late (on lifts at 8.8 m/s: 20 and 34 ms). The client draws it at its render time, the tick's time less its lead and its
  interpolation delay, which every command carries (`commands.Command.Extra`); its shapes, and the frame a rider
  is kept in, are the object's pose that view lag behind, between the two records around it (`match.Match.refresh`). A path
  follower is moved by the client from its own clock at the same time: `match.clock`, the tick less the stepped command's
  view lag (the client's interpolation delay of 20 ms, match.interpolation_delay, before any command came; the 0.103 s
  measured by menkai's server was one session's lead plus that delay).

## The ground probe in the air

- **Measured.** In the air, as on the floor, the ground is the ray down's where it finds walkable ground; the swept disc's
  ground is taken only where the ray finds none (`mover.probe`). The source preferred the disc's when it was more than 2 cm
  higher (`PreferHigherInAir`, for a jump onto the sloped front lip of a car); its notes say that the rule did not give the
  client's landing there and that over 25 recorded landings the mean error went from 0.2835 to 0.2912 m. Gamayun's
  17:25 session on the Practice Range (frame 12060, a landing at 14.5 m/s) put the client's body on the floor the frame it
  landed, where the preference stood it 0.09 m high (their c3a69236); the rule is removed. The client's probe does not
  prefer the swept disc over the downward ray.

## The world-frame flag

What changes on the wire: every movement record of a corrected hero's own body, sent to the player who moves it, has bit
24 of the state's flag word set (`correction.WorldFrameFlag`, 0x01000000), on every map and whether or not the body has
a parent. The body's create and the records other players are sent do not carry it, and name no parent either: another
player's client is given a carried body's place in the world (`match/solids_flag_test.go` holds all of this).

- **Read.** While a state has a parent, the client keeps its orientation and velocity in the parent's frame. At a
  change of parent it converts the position and the velocity into the new frame and not the orientation (the beta
  build's conversion took the orientation too), so until the next step writes the aim again the view is the aim turned
  by the carrier's rotation.
- **Read.** With bit 24 set, the client's getter of the world orientation returns the stored one without the parent's,
  and its getter and setter of the velocity pass it through without the parent's matrix and velocity. The place stays
  in the parent's frame. The client copies the flags of a state it is given, and none of its own steps was found to
  clear this bit. So with the bit in every record the client's prediction carries it too, and the yaw and the velocity
  of a record are the world's (`correction.Movement`).
- **Measured.** Without the bit, at each of 66 changes of parent on nine carriers the view's yaw differed from the aim
  by the carrier's rotation for 10 to 15 ms; with it, played on the lifts, the cart and the cars, the flash was gone.
- **What it leans on.** The client compares a record with its own state of that frame field by field, the flags among
  them (package `correction`). Were the bit cleared by a step of the client that the source did not read, every record
  would differ from the prediction and re-place the body. That is why it wants a run of the game here before it is
  called shown.

## What the client builds for a model

- **Read and measured.** The client hangs the physics bodies of a model whose definition has the idle-animation
  component on the bones' animated pose, not on the model's bind pose: on one car the bodies stand 0.33 m lower than
  the bind pose gives. The server reads the mean of each bone's tracks in the definition's idle animation from the
  install for that (`graph.Store.IdlePose`, `internal/game/anim`; DECISIONS.md, D7).
- **Measured.** The client plays the idle animation as a loop on its own clock, and a rider keeps its place in the frame of
  the node as the loop has it. Volskaya's pit platforms (definition 0x516) bob 12 cm and tilt 2.3 degrees on node 1 every
  2 s; the client's node frame follows the loop at the match clock less the command's view delay (dm3 move dump,
  2026-11-26). The server poses the node frames of an object that carries riders by the loop at that clock
  (`match.solid.idleAt`), with the placeable's `m_playbackRate` and `m_startFrame`. The capsule and the rays (the ground
  probe among them) meet each shape on a node in that node's frame (`collision.ObjectBody.Frames`). Objects that carry no
  one keep the mean pose.
- **Measured.** Of the 62 carriers with an idle loop, 24 keep their node frames near the mean pose (within twice the loop's
  sway and 2 cm, `match.Match.idleNearMean`). The other 38 are mostly cars and trucks whose loop is the component's
  two-bone bake. Read as the bones' own values, that bake stands 0.3 to 2.1 m from the mean pose, so those keep the mean pose.
- **Measured.** There are two kinds of idle animation: one stores offsets from the bind pose, the other the bones' own
  local translations and rotations, which replace the bind values. `props.pose` tells them apart by whether an
  animation's keys are nearer the bind translations than zero, judged over all its bones; a pose marked `Stored` (a
  clip's samples, which are the bones' own translations and rotations by construction) is of the second kind whatever its distance. Set against the running
  client's physics bodies by the source: 829 of 1,045 shapes of Hollywood within 6 cm, and the trucks of Volskaya,
  which are of the second kind, to 1 cm.
- **Read and read from the install.** A physics part hangs on a bone of the skeleton chunk (mskl). The bone's MSTU
  record (STUModelJoint) holds no m_parentNameId, only m_parentBone, a reference, and many bones are in the skeleton
  chunk alone. The client's ragdoll-part builder finds the part's m_boneID among the skeleton's bone ids
  and puts the body at that bone's entry of the instance's pose array, in the model's frame (subtracting
  the skeleton's model-space bind pose from it). INFERRED that the array is the chained pose. The server chains every bone through the skeleton chunk with its locals there
  (`props.structured.nodes`), and a number names a bone before a hard point: every part of the install hangs on a bone,
  188 on a number a hard point has too. Read so, the rig's bone frames are the skeleton's chain on all 5,126 bones with
  parts, and 62 placed definitions whose parts stood outside their model's bounding sphere are now inside it. Eichenwalde's
  high gate leaves 0x16B8 hang their body-only hulls on bones 140 and 141 under the leaves 106 and 105; read as roots,
  those hulls stood in the open gateway.
- **Measured.** The first and the seventh field of a shape's flags give mask bits 2 and 0, not 0 and 2: a hull with
  the first off and the seventh on has the mask 0x039b on the client (`props.flagBits`). Neither bit is one the mover
  or the shots test.

## The entities the server creates

- **Measured.** The client keeps the entities the server creates in a scene of their own beside the map's: neither
  the type bits of the entity's id, nor a placeable create in place of a definition create, nor a create sent before
  the map is loaded moved one into the scene of the map's own entities. So the static objects' creates may go out as
  soon as the connection is up (`match.sendStaticsEarly`).
- **Read and measured.** A weapon's trace meets the map's own scene and, of the other entities, only those whose
  class word holds bit 16; the word's low 48 bits are the replicated filter component (26). The server gives that
  word (0x10000) to every object whose shapes stop shots, and to a door only while its hulls stand where it is shut, as
  the client tests a door where it stood shut (`match.objectCreate`, `stepDoorWords`; the hulls are the clip's pose, below). Seen by the source on the cars
  of Hollywood and the trucks, platforms, lifts and doors of Volskaya.
- **A guess.** A health pack pad is created with bit 29 in its word, the kind an EMP's search asks beside the heroes'
  bit 6 before its condition treats a target with the pack tag 0x29C as a pack; refuted by a retail pad create whose
  component 26 lacks bit 29 (KNOWN-GAPS gap-object-kinds). The other objects get no kind bit.
- **Measured.** An object the client draws from the heroes' movement component (flag `V`: the doors, the carts, the
  lifts) or from a physics body (`R`) stands at the origin without a movement record. Seen on Volskaya's doors, which the
  source sent one in every datagram.
- **Read and measured.** Such an object is drawn at the scale of its movement state (the state's scale float,
  reference 1.0, earlier misnamed the move-speed scale here), not at the map's: the client applies the placeable's scale
  at the create and then draws the piece from the state. The tutorial's spawn door (map scale 0.625) stood
  at about scale 1, too big for its frame, until its records carried 0.625 (live, 2026-10-21). Every standing object's
  record carries the map's uniform scale (`match.placedMovement`, `world.Movement.Scale`).
- **A guess.** One record a second keeps a standing piece where it is, as it keeps a resting training bot shown (the
  bots' bodies have the same movement component). So an object that only stands gets its record in every datagram of
  its first second on a client and then once a second (`match.standingTurn`); the cart and the lifts keep theirs in
  every datagram.

## The collision of a door

- **Read.** A door's graph (0xD32) never waits for an animation: every Anim state has its seconds in the graph (variables 0x7F0 and
  0x7F3, default 2, four definitions 10) and the collision states (`STUStatescriptStateScriptedPathdataInvalidate`) have neither duration nor
  finish plug. The client hands such a state's alias to the animation component, which poses the object's hulls by the alias's clip,
  and nothing at the state level undoes the push when the state ends; the component restarts the clip only for an alias that differs
  from the one on top of its list, so a second order to shut a door that is shut changes nothing. So the pose of a
  door's hulls is the clip of the alias last pushed, at the time since it was pushed (`mapobjs.Runner.CollisionClip`), held at the
  clip's end. HYPOTHESIS that the first push, the closing alias at the graph's first frame, also plays the clip from its start (the
  hulls begin apart and close over 2 s; the panels' own Anim snaps to the end pose through its start time, the collision state has
  none); refuted by a recording of a map's first seconds that shows a pawn blocked in the doorway at once.
- **Read from the graph data.** The state that plays the opening alias (0x0C80000000000011) begins, after an order to open, when its
  wait ends: the order's delay (0x9CB, default 0) plus the panels' seconds (0x7F0 or 0x7F3) less the variable 0x1B7F (written once at
  the start, read only here), 1 s for a default door; the closing alias (0x15) the same the other way round. A door begins shut,
  playing the closing alias at the graph's first frame. HYPOTHESIS that 0x1B7F is a lead of one second the designers took off the
  visual duration, so the collision starts while the panels are still moving; refuted by a recording that shows a pawn blocked or
  freed at another time than that arithmetic says.
- **Written, not checked live.** The server builds the door's shapes from the clip's pose every tick (`match.solid.repose`,
  `collision.Library.ObjectShapesPosed`): the bodies, the shots and the rays meet the hulls where the clip has them, and the tick
  constants that stood for one 0.6 s door of the C++ notes (12 and 88 ticks) are gone. C++ saw `route_doors` (session 13: the
  route's doors opened and shut as the cart passed) and `gate_collision` (session 15: the gate's rubble rose in the doorway and
  collided) in the game, built from the 006's frames; that the baked samples give the same hulls is not shown.
- **Read from the install.** The clips, their lengths and the poses they put on the hull bones are in the definition's own component
  (`stu/graphmap` `clips`, `graph.Store.ClipOf`; DECISIONS.md, D7): the opening clips last 2.0 s on 63 of the 114 definitions that
  have them, 1.17 s on 11, 0.33 s on 8, 10 s on 7, 15 s on 5 and 14 s on 2.

## Kill volumes

- **The data.** A kill volume is a placeable with a damage-area component, whose instance data holds the uuid of an
  area of the map's chunk 0x0A (a list of oriented boxes in world coordinates, the chunk that holds the control
  points' zones too), an amount and two bytes: 64 on 47 maps, with the amounts 100 (52), 9000 (4), 9999 (1) and 0 (7);
  one (placeable 154 of map 0x736) names an area that the chunk does not hold, and has no box. They are read from the
  install with the graph data (`graph.Store.KillVolumes`).
- **Read.** The kill is the server's: no rule in the client kills in one. The client's query does read the
  instance: it loops the entities with one (class `0x6E7ED1C2 (STUECDamageAreaInstanceData)`) and counts those whose enabled flag is set,
  whatever the amount. `STUConfigVarIsAboveKillVolume` (Meteor Strike's pit test, D.Va's Self-Destruct) and the top-down view's floor ask it.
- **Guesses.** That any amount but 0 kills and an amount of 0 does nothing; that the feet are what is tested. The
  server kills the player outright (`Combat.Kill`: every pool, both forms of a hero that has two), players only.
- **A guess, written and not checked live.** The Practice Range has no damage area. `match.outOfBoundsFloor` kills a hero
  whose feet are on a surface only characters collide with and that is marked not walkable (mask `0x1A`, surface bit 1). Live
  session 2026-10-15 (build 9267ef2d) showed the first version of the rule never fired: a body that drops past the east
  fence lands on the clip slope at (94.6, -8.4, 10.7) (mask 0x1a, surface 0x1, measured with `RayHit` on the installed
  collision), cannot stand on it, slides down it in the air and rests on the slab at y -11 (mask 0x1b9f, not clip-only), and the
  rule had asked for a standing body. It now asks only for the face the body's own ground probe met (`mover.Underfoot`, which
  the probe meets in the air too, after LeSqueed's vm-casc-parser commit c0369669), against the team proxies and the clip bit of the
  client-constants table (`match.kill_floor.clip_bit`). The walkable clip slopes (Dorado's spawn
  exit) stay safe by the surface bit (the C++ server's notes on death and respawn).
- **Measured, live 2026-11-03 (match FC87 and three more): the rule's deaths lie out of the field.** Every "invisible not-walkable" death (Doomfist at (38.4, -3.3, 24.2), Tracer and a player at x 28..39, z 24..34, y -3..-7) is past the field's curb at z 23.4 (mask 0x111a, under 1.5 m) on the ditch's clip slope (tri 122106, mask 0x1a, surface 1, falling away from the field towards -x +z), 5 m under the field's floor (y 2.0) and 6 m over the visible snow (y -9.3), off the navigation's walkable set (`nav.Grid.LocateFloor`); the falls of 14.4 and 21.5 m end in the western ravine (y -12, -19). Not a false kill by place; the rule itself is still ours (no damage area, no out-of-world solid on the Range, no client rule). It stays the Range's: 83 of the 94 maps' collision caches hold 20 to 3,156 up-facing not-walkable clip-only triangles (the slopes that keep heroes off roofs and walls), so on another map it would kill in bounds.
- **The out-of-world solids, every map that has them.** The maps' collision chunks hold closed convex boxes whose triangles'
  mask is `0x0002` alone (`collision.OutOfWorld`): no living hero's query has that bit, so nobody collides with them, and they
  lie under the drops out of the playable area, 154 on 61 of the 76 playable maps, among them every map with drops and no
  damage area (King's Row, Hanamura, Dorado, Numbani...). The cache keeps them (version 10), the world makes them solids
  (`collision.Solids`). **What they are** (read, #761): bit `0x0002` is `m_spectator` of the shape's `m_collideWith`
  (STUDominoFlags, packed by 0x17A8FC0), and the mover's filter (0xC363F0) gives that category to a spectator's body alone. So
  they are the floors of the spectator's camera. The client's own query for a kill volume (0xC1F280) reads the damage areas and
  the barred height, not these. A body that falls through one lives; one that then stands in it or under it dies
  (`Mover.TakeOutOfWorld`), so that nobody is left alive on the rocks of a pit, and so does one 18 m under its top, in the air too
  (both INFERRED, ours): at Nepal's Sanctum and Shrine and at Necropolis the map's own kill lies up to 236 m deeper, later than a
  push counts, and under Oasis' University a body rests on a slope it cannot stand on. On the other maps measured the map's own kill
  comes at most 17.1 m under the top. Before #761 the feet's entry killed, up to 11 m too high
  (Necropolis). **Measured**: the same count per map as the source's reading on all 74
  maps with a chunk; no spawn point and no legit recorded position of the 66 recorded matches is inside one. The live session of
  2026-10-16 on King's Row, where a hero fell through the slab at y -11.2 alive and died on landing 111.8 m down while the game
  kills much higher (the user), is ended by the barred height (-18) now.
  **Not every one is under a drop.** Junkenstein's Revenge has four of 5 by 5 by 9 m, one round each
  spawn wall (`0x0254`, graph `0x00F6`) of the units, on the map's main path island. The server destroyed units there. A made
  body on the main path now lives in such a solid (`Match.solidOnMainPath`), and so does a player's NPC. Heroes still die there: no data
  shows if they should.
- **The barred height, every map (s150).** A body whose capsule middle is under the map record's barred height dies
  (`Match.underBarredHeight`): the barred-height float of the map's 002 asset (`graph.Store.BarredHeight`; -10 on the Practice Range,
  -12 on Lijiang, -8 on Busan, -18 on King's Row), under which the client's barred-way query bars every point as it bars
  a damage area (Meteor Strike's graph takes that answer as a pit, 0xC51 n109 -> n115 -> n114). The client reads the height
  nowhere else. Census of every hosted map: no spawn point and no walkable floor joined to the spawns lies under it. **A guess**
  (HYPOTHESIS: the kill is the server's). It replaced the fall-distance rule (`fellTooFar`, 18 m / 12 m onto clip-only), which no
  data held.
- **A safety floor, every map.** The mover used to hold a body that fell 100 m below the map's lowest triangle at that depth and
  never kill it. It still holds it (`Mover.FellOut`) and the match kills it. The depth is ours.
- No run of any game has shown a kill volume or an out-of-world solid at work in OpenWatch.

## Breakable props

- **Read.** The client breaks a prop's zone when its bit in the map's field goes from 1 to 0, and nothing restores a
  bit. The server owns the field and sends changed bytes in the fifth section of the frames.
- **Guess, the user's report of retail (dm1).** A source that hits through a target search (TrackTargets whose list feeds a damaging
  ModifyHealth) also takes the ModifyHealth's amount off every intact prop in the search's volume, once an activation or once a period,
  in sight, at level 3 (`nodes.trackTargets.strike`, `match.strikeProps`). The client cannot show this rule either way: it has no class
  for ModifyHealth. Its two paths to a zone (from a physics blast, and from a physics shot or an impact) take nothing from
  a melee: the quick melee's and the hammer's blasts carry prop damage 0 (graphs 0x43 n43/n64, 0x48), and the 252 contact sets carry no
  numbers. A retail recording of a melee on a fence that stands refutes it.
- **Read, what reaches a zone by source (graph cache d69).**
  | source | path | breaks |
  |---|---|---|
  | hitscan, projectile hit | volley impact m_physicsImpulse, level m_damageClass (default 3) | 70 of 107 volleys carry an impact or blast; the other 37 (Junkrat's frag and mine parts, Wrecking Ball's guns, flash, sticky and similar) do nothing to a prop |
  | explosion | volley blast m_physicsDamageOverride, else m_physicsExplosion | flat within the last ring |
  | movement, ults | PhysicsExplosion m_damageOverride | above 0: Swift Strike, Combat Roll, Guardian Angel, Charge, Fire Strike 200/100, Earthshatter, D.Va boost, Wrecking Ball, Sigma, Orisa, Ashe, Brigitte. 0: Blink, Jump Jet, Winston's leap and 93 others push only |
  | physics beam | STUStatescriptStatePhysicsImpulseRay (0x241 Zarya, 0xF76 and 0x1007 Moira, 0x157C, 0x1FBD) | its strength along the ray |
  | melee, hammer, flail, punch, Winston's and Moira's search beams, Reaper's Blossom, Rip-Tire and the like (80 pairs) | the search rule above | the amount |
  | turrets, bots | the same paths from their own graphs | as their nodes say |
  | body contact, knockback | none in the client or the data | never |
- **Read, the props.** 22389 slots on 95 maps: 16722 the server breaks, 5667 flag K (the client alone breaks them, from its own blast and impact paths: the server's field and this rule do not reach them). Health 1 to 40 on most. Levels: 16605 at 0, 12 at 2, 27 at 3, 58 at 10 and 20 at 11: a level 11 zone is above every hit in the data (the highest level any node names is 10), so it never breaks. Prop kinds have no name in the data. No bit is restored in a match: the field is made at the match's start (`startProps`), so a broken prop stays broken across rounds (inferred for stock: nothing in the frames restores a bit).
- **Read, the props a graph makes.** A placeable can set the definition its graph makes (an override that is an
  STUConfigVarEntityDefinition). Black Forest's spawners 0x1B92 make the doors 0x1B43 of the mega health pack's room this way
  (graph 0xF14 n3). The extractor reads the model and the zones of such a definition (`graphmap.madeDefinition`): 31
  definitions, of which only 0x1B43 has zones (4, health 25, 1, 1, 1, level 0). The match makes it a prop solid with a zone of
  its own and no bit (`match.startMadeProp`). The clients learn that it broke by its component 118 (mask 0xF), in an update and
  in a later create. At message 0x801 the spawner makes the door again when STUConfigVarIsBreakableAtFullHealth is false
  (0xF14 n2); the server answers it from the zone (`objectHost.AtFullHealth`).
- **Read, what a broken prop leaves standing.** Every physics part of a breakable model is an STUBreakableShape with two
  body types (STUBodyType: 0 none, 1 dynamic, 2 kinematic, 3 static): m_wholeBodyType while the zone is whole (default 3)
  and m_brokenBodyType once it broke (default 1). The client builds the parts of a broken zone again (skipping parts
  of broken type 0) with category 0x80 for a static body, 0x1000 for a kinematic one and 0x100 for any other or with
  m_server 0. The type it tests there is the broken-body-type byte of the model's part record;
  INFERRED that it is the parts' m_brokenBodyType. The mover meets the first two
  categories only. The server keeps a part of broken type 3 standing where it stood (`props.structured.remainsBroken`,
  `match.standRemains`): 90 placed definitions on 78 maps have such a part, 5,141 slots. Not a kinematic part (its
  animation moves it), and not the parts of a prop that runs a graph: Storm Rising's arrival gates 0x2F73 keep both parts
  static by their data, yet graph 0x1CB7 kicks them open and the clients swing them, which the server does not play, so
  such a prop still leaves nothing (INFERRED that the client's static parts follow its animated bones). Numbani's 0xE97 by the spawn
  rooms keeps its whole body (type 3), so a hero standing on it stays up when it is shot; Black Forest's fence 0x16B3
  keeps only a hull the shots meet, and its door 0x1367 keeps nothing.
- **Guess.** A prop with several damage zones breaks by its first: which of its bodies belong to which zone is not in
  the data the server reads. The client's model records name each zone and list its first part and part count:
  INFERRED to be that mapping.
- **Read from the install.** The props, their bits and the health of their zones come from the install's graph data
  (`stu/graphmap`, `breakables.FromStore`; DECISIONS.md, D7), not from a table.
- **Guess.** 167 slots on 15 maps share their first bit with another (30 on map 0xAFE at bit 0). The zone of a bit has one health:
  the one most of the slots of the bit have, the larger when the same number have each (`breakables.NewState`). The bit may be
  a group's, one break for all its props. A recording in which one of such props breaks and its neighbours do not refutes it.

## What a run of the game has shown

Of OpenWatch: nothing of the above. Of the source's server, by its notes: on Volskaya the spawn walls stop the right
team, the doors stand in their places, open when the match begins and animate, the HUD's state and clock run, and a
dash is stopped by a gate and by a shut door; the client's shots meet the objects named above; the lifts, the cart and
the cars carry, without the flash. Its notes say what no run had shown when the port was taken: the doors of Dorado, of
a Control map and of the Practice Range; the kill volumes; the tilt and roll in the objects' records; and the payload's
rules, the control points and a Control round, which its tests run with no game.
