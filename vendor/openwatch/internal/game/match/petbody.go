// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/comms"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/nodes"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
)

// The body pets: what a SpawnPet with a body definition makes (entities.Entity.Body). The made entities make and show them,
// and here the match adds what no one else knows. A pet's master is the player whose entity spawned it.

var _ entities.BodyHost = madeHost{}

// masterOf is the player with this own entity, nil for none.
func (m *Match) masterOf(entity uint32) *Player {
	for _, p := range m.players {
		if !p.gone && p.entity == entity {
			return p
		}
	}
	return nil
}

// petYaw is the pet's yaw in the commands' units, 65536 to a turn.
func petYaw(e *entities.Entity) int { return int(math.RoundToEven(e.Yaw * 65536 / (2 * math.Pi))) }

// Mover makes the pet's mover where the pet is, with the values of its body and the physics category of its master.
func (h madeHost) Mover(e *entities.Entity) *mover.Mover {
	var mv *mover.Mover
	if p := h.m.masterOf(e.Master); p != nil {
		mv = p.MoverFor(e.Definition, [3]float64{e.Position.X, e.Position.Y, e.Position.Z}, petYaw(e))
	} else {
		mv = h.m.masterlessMover(e)
	}
	if mv != nil {
		mv.SetObjects(h.m.liveObjectsFor(e.ID))
		mv.SetCarrier(h.m.carrierFunc())
		mv.SetInherit(h.m.inheritedShare)
	}
	return mv
}

// WireBody gives a body pet's script what the body of its master has: the natives, the states withheld from the client, its
// filter
// word and the match's reach (wireScript), the master's the player the reach is for. What its kit moves and hides is the pet
// itself (scriptBody): its dashes and rewinds walk its own mover, the one the master's controls step while driving it and the one
// the master's client predicts them on (s84: Echo's copy of Tracer was corrected back when its Blink walked Echo's parked body),
// its movement actions hang on that mover, and its concealment is its own word (entities.Entity.ConcealBits).
func (h madeHost) WireBody(e *entities.Entity, script *driver.BodyScript) {
	m := h.m
	script.World.Withheld = m.deps.Settings.Withheld
	if p := m.masterOf(e.Master); p != nil {
		m.wireScript(script, scriptBody{p: p, pet: e})
		script.World.Filter = m.petFilter(p) // after wireScript: the pet's own word, not the master's body's
		// The master's saved settings and hero options, as their own body takes them (s121: D.Va's mech runs her Boosters
		// 0x47E, whose n58 picks hold or toggle by #12259 on the mech; without them the mech held the default).
		script.TakeSettings(p.settings)
		m.applyHeroOptions(p, script)
		return
	}
	m.wireWorld(script)
	if mv := e.Mover(); mv != nil {
		// TrackSlamming (for example 0x1408 n9) probes with the body's
		// own mover, including the map's current collision.
		script.World.WallAhead = mv.WallProgress
	}
	// A TeleportTo of its own graphs moves it (driver.BodyWorld.Teleport; TrackBody puts its mover there): the client runs the
	// class as the base action, which moves nothing (nodes.Placer), so the server's word is the only move. A roster-made
	// Assassin's arrival blink is one (0x13C3 n31, to the point tagged 0x508 that n68 found within 40 m of her target): with no
	// server moves she stood where she was made for the blink's seconds and then walked.
	script.World.ServerMoves = true
	if !m.deps.Settings.NoComms && m.deps.Comms != nil {
		script.World.Speech = m.speakFor // her own lines (madeSpeak), timed by their length
	}
	script.World.Drive = m.petDrive(e)      // its graphs' AutoInput and facing (petdrive.go)
	script.World.FindTagged = m.firstTagged // its dash's marker (0x992 n2: the entity of the tag 0x2BE gives, petdrive.go)
	if m.junkensteinMode() {
		// The Witch's staff heals her controller's slot 1 alone (0x006B n6 and n7). Not in the missions: a Trooper's rifle would wait
		// for its target's word (0x102E n85), which the server does not keep (docs/RETRIBUTION.md, 0xA25).
		script.World.AI.FireTarget = m.made.FireTarget
	}
	script.World.RotationOf = objectHost{m}.FacingOf
	script.World.PlaceOf = objectHost{m}.PlaceOf // and that marker's place (0x992 n2 STUConfigVarGetEntityPosition -> 5974, n6's override point)
	// Its target tags and the filter facts the match knows, as a player's pet has them (wireFilters, no viewer): without the tag
	// router the guide's ApplyTargetTags 0956 n6 (0x1D2 on herself) held nothing, so the player's look search 0xB40 n24 (all of
	// 0x1D2) never found her and step 1 (0xB55 n24, the body's 0x1790) never ended (tu7).
	m.wireFilters(script, nil)
	// Its dashes (nodes.BodyMover): the tutorial's guide blinks to the marker 0x992's dash (STUStatescriptActionBlink pos 6) is given as its
	// override point (m_overrideDstPos, the client's +0xD8 -> controller +0x50: the body is put there, motion.go Blink). A pet with a
	// mover walks it as a player's body does (wireKitMoves); one without is put at the point (or at a rewind's place) at once.
	// INFERRED (shortcut): the blink's own seconds and a dash with no override point (a search along the facing) are not stepped.
	script.World.Moves = func(k driver.KitMove) {
		if d := m.madeDrives[e.ID]; d != nil && m.masterOf(e.Master) == nil && e.Mover() != nil && k.Dash != nil && k.Dash.Override != nil {
			d.dashOverride(*k.Dash.Override, k.Dash.Distance) // from main (entities.DashTo, petdrive.go)
			return
		}
		if mv := e.Mover(); mv != nil {
			if k.Dash != nil {
				if k.Dash.Override != nil && !mv.OnMap {
					// off the map (no collision yet) she is put at her marker, on its plane (from main: entities.Set.Put, Floor nil)
					mv.StandAt(k.Dash.Override[1])
					mv.Relocate(*k.Dash.Override)
					return
				}
				mv.Dash(mover.Blink(*k.Dash))
			} else {
				mv.Rewind(k.To, k.Hold)
			}
			return
		}
		switch {
		case k.Dash != nil && k.Dash.Override != nil:
			m.madeSet().Move(e.ID, expr.Vec3{X: k.Dash.Override[0], Y: k.Dash.Override[1], Z: k.Dash.Override[2]})
		case k.Dash == nil:
			m.madeSet().Move(e.ID, expr.Vec3{X: k.To[0], Y: k.To[1], Z: k.To[2]})
		}
	}
}

// BodyCollision implements entities.BodyHost: the collision a body's script casts against.
func (h madeHost) BodyCollision() driver.Collision { return h.m.scriptCollision() }

// BodyStarted has the pet's script hold the mode's message of the moment, as every script the match starts must.
func (h madeHost) BodyStarted(e *entities.Entity) {
	if s := e.Script(); s != nil {
		h.m.gate(s)
		if body := h.m.deps.Graphs.Bodies()[e.Definition]; body.NPC && body.Hero != 0 {
			s.Comp.SendMessage(h.m.deps.Names.AI().Spawned, nil, e.ID) // as startBodyScript tells the body of an NPC hero
		}
	}
}

// BodyCreate is the create of a pet the other clients see as a body: placed where its mover is, its movement at rest, its
// master's team
// word with the body kind, the hero and the skin its creating graph names (else its master's), beside the pet's own components.
func (h madeHost) BodyCreate(e *entities.Entity, components world.Components, origin int) (*world.Record, error) {
	m := h.m
	position, yaw := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}, petYaw(e)
	if mv := e.Mover(); mv != nil { // a pet whose master is no player can lack one, and stands where it was made
		position, yaw = mv.Position, mv.Yaw
	}
	var skin gamehost.Skin
	master := m.masterOf(e.Master)
	if master != nil {
		skin = master.skin
	}
	if theme := e.SkinTheme(); theme != 0 {
		skin = gamehost.Skin{Theme: int(theme)} // the graph's own choice over the master's, as a plain entity's create (entities.Entity.Create)
	}
	rest := m.deps.restOf(e.Definition)
	state := &world.Movement{
		Position: position, Yaw: yaw, Gravity: m.deps.gravityOf(e.Definition), Spring: [2]int{rest, rest},
		InputFrame: world.FramePtr(world.NoInput),
	}
	components = append(components, m.petBodyComponents(e.Definition, h.BodyWord(e), e.Hero)...)
	if master != nil && m.petHasHeroComponent(e.Definition) {
		// Omit PlayerPath on player-owned playable bodies so remote clients resolve GetPrimaryPossessorEntity
		// through component 44 to the player controller (as bodyCreate does) instead of to the body pet itself.
		return m.placedCreateAs(origin, bodyFlags, e.Definition, state, skin, components)
	}
	if master == nil && (m.waves != nil || m.junkensteinMode()) && m.made != nil {
		if _, controlled := m.made.ControllerOf(e.ID); controlled {
			// PlayerPath adds component 29 and its dependency 44 to the body. The plate
			// (0x0D24 n52) then reads the body as its own possessor.
			return m.placedCreateAs(origin, bodyFlags, e.Definition, state, skin, components)
		}
	}
	return m.placedCreate(origin, e.Definition, state, skin, components)
}

// petFilter is a body pet's filter word (BodyWorld.Filter) as its create says it (BodyWord, petBodyComponents): the master's team
// and the body kind, without the player kind of the master's own body (bodyFilter); its concealment bits are its states' own.
func (m *Match) petFilter(p *Player) uint64 {
	if m.deps.Settings.NoComms {
		return 0
	}
	return p.teamBit() | BodyKind
}

// BodyWord is the word a body pet's create says (petBodyComponents), as it is now.
func (h madeHost) BodyWord(e *entities.Entity) uint64 {
	var team uint64
	if p := h.m.masterOf(e.Master); p != nil {
		team = p.teamBit()
	}
	if index, given := e.TeamIndex(); given {
		team, _ = h.TeamWord(index)
	}
	kind := BodyKind
	if e.Definition == guidname.EntityTutorialGuide {
		// The guide reaches the jump marker before the player's 0B5E search accepts kind bit 0.
		kind &^= 1
	}
	if body := h.m.deps.Graphs.Bodies()[e.Definition]; e.HasSpawnJob || body.NPC && body.Hero != 0 && !entities.IsPet(e.Record) {
		kind |= AIKind
	}
	return team | e.ConcealBits() | kind | h.m.petKind(e)
}

// petKind gives PlayerKind to driven hero bodies. Echo's 0x19EB filter uses that bit to find D.Va's mech and other heroes.
func (m *Match) petKind(e *entities.Entity) uint64 {
	if e.Driven && m.petHasHeroComponent(e.Definition) {
		return PlayerKind
	}
	return 0
}

// petBodyComponents are what a body pet's create carries beside its own components: the master's team word with the body
// kind (26) and, for playable bodies whose definition has STUCharacterBodyComponent, the
// hero (123). NPC creates omit 123, as the player-owned NPC and training bot
// creates do. The stock Uprising retest still showed invisible NPCs.
// Junkrat's RIP-Tire 003:039C is a body pet without one: a create naming 123 made the client's update body reader
// find the component's bit clear in the entity's
// mask, log 0x40134 "Failed to deserialize component update" through and crash (w86,
// 2026-10-29 17:04).
func (m *Match) petBodyComponents(definition, word, hero uint64) world.Components {
	components := world.Components{{Index: 26, Values: []any{word}}}
	if m.petHasHeroComponent(definition) {
		components = append(components, world.Component{Index: 123, Values: []any{hero}})
	}
	return components
}

func (m *Match) petHasHeroComponent(definition uint64) bool {
	npc := m.deps.Graphs.Bodies()[definition].NPC
	def, known := m.deps.Graphs.Definition(definition)
	_, bodyHasHero := def.ComponentFields[heroClass]
	return !npc && (!known || bodyHasHero || def.Has(heroClass))
}

// MoveBody moves a body pet that no one drives by one frame, as TakeCommands moves a player's body: with the values of its
// definition, the map's collision and the other characters in its way but its master, and a command that has no input and
// keeps the view. So it falls and lands as a player's body does.
func (h madeHost) MoveBody(e *entities.Entity, frame int) {
	m, mv := h.m, e.Mover()
	p := m.masterOf(e.Master)
	if mv == nil {
		return
	}
	quanta := int(retailQuanta) // a pet no player is master of steps at the retail frame (petdrive.go)
	if p != nil {
		quanta = p.quanta
	}
	data, ok := m.deps.Movers.Find(e.Definition, m.deps.Log)
	if !ok {
		return
	}
	mv.Use(&data, m.collisionWorld())
	mv.NoViewControls = m.deps.Settings.NoSteering
	command := commands.Command{Frame: uint32(frame), Yaw: mv.Yaw, Pitch: mv.Pitch, Subframe: commands.NoSubframe}
	if e.Died() {
		// Approximate the fall of an airborne NPC corpse with the shared mover.
		// Keep gravity and the existing impulse after the controller stops.
		mv.Step(command, float64(quanta)/1e6, m.tick)
		return
	}
	if _, _, _, _, held := m.attachment(e.Component()); held { // an Attach holds it on its parent, as a player's body (attached.go)
		m.holdAttached(mv, e.Script(), nil)
		return
	}
	command = m.steered(e, command)
	command = m.madeAIMoveCommand(e, command)
	if forward, right, ok := driver.MoveKeysThrottle(m.made.PressedButtons(e.ID)); ok {
		command.Forward, command.Right = forward, right // a press of a move key moves the pawn that way, over the walk's throttle
	}
	if m.pawnDriven(e) {
		command.Forward = 127 // the AI's drive of a pawn it holds: the key held all the way forward
	}
	_, controlled := m.made.MovementIntent(e.ID)
	if d := m.madeDrives[e.ID]; d != nil && p == nil {
		// A controller drives the pawn through the mover whether it walks or stands: its turn toward a target is a command too.
		// Left to the drive, a standing Nulltrooper fired at a target behind it while its body kept the yaw it was made with.
		d.movedByCommands = controlled || mv.SteeringAt(frame)
		if !d.movedByCommands {
			d.step(float64(quanta) / 1e6) // its own drive walks it (from main, petdrive.go): its mover only holds the place
			return
		}
	}
	if p != nil { // a pet no player is master of meets no body (the bodies seen are a viewer's: obstaclesFor)
		mv.SetObstacles(slices.DeleteFunc(m.obstaclesFor(p, command), func(o contacts.Obstacle) bool { return o.Entity == e.ID }))
	}
	mv.SetNavigation(m.navigation())
	mv.Step(command, float64(quanta)/1e6, m.tick)
	m.keepSteerRate(mv, e.Script())
}

// pawnDriven reports whether the pet's script holds it as its AI controller's pawn now: a state of the ai role kind "pawn"
// (STUStatescriptStateAIForceThrottleAccel, STUStatescriptStateAIForceThrottleAccel; B.O.B.'s 0x1537 n179 under the charge's MovementMod n9) is on. The
// class has no client implementation, and the AI states that have one only file requests with the entity's AI components
// (nodes/ai.go): the client never moves a bot (docs training-bots 10.1, 11.1: the server's AI feeds the character
// mover an input). What the controller feeds is HYPOTHESIS (gap-made-entities), though the class's name agrees: the forward
// key held all the way, as the training bots' walker holds its keys (bots.Bot.Goal), in the pet's facing, since the charge's
// controller graph 0x153A names no move target (no STUStatescriptStateAIMoveDesire) and the charge's own mods only scale the ground
// acceleration and deceleration (indexes 1, 4).
func (m *Match) pawnDriven(e *entities.Entity) bool {
	script := e.Script()
	if script == nil {
		return false
	}
	ai := m.deps.Names.AI()
	for _, inst := range script.Comp.Instances() {
		for _, st := range inst.States() {
			if !st.Active {
				continue
			}
			if spec, ok := ai.Spec(st.Node.Class); ok && spec.Kind == "pawn" {
				return true
			}
		}
	}
	return false
}

// TrackBody hands the pet's mover what its script has on after the frame, as TakeCommands does for a player's body.
func (h madeHost) TrackBody(e *entities.Entity, frame int) {
	mv, script := e.Mover(), e.Script()
	if mv == nil {
		return
	}
	mods := map[mover.ModKey]mover.ModSpec{}
	var pushes []mover.StatePush
	var thrusts []mover.Thrust
	if script != nil {
		if to, moved := script.TakeMove(); moved { // a TeleportTo of its graphs this frame (driver.BodyWorld.Teleport)
			mv.Relocate(to)
			mv.Discontinue() // a jump: each client starts the body's place over there, as after a player's TeleportTo
			e.Position = expr.Vec3{X: expr.F32(mv.Position[0]), Y: expr.F32(mv.Position[1]), Z: expr.F32(mv.Position[2])}
		}
		mods, pushes = statescriptMovement(script.Comp, mv)
		thrusts = statescriptThrusts(script.Comp)
	}
	mv.TrackMods(mods, frame)
	mv.TrackStatePushes(pushes, frame)
	mv.TrackThrusts(thrusts, frame)
	if script != nil {
		trackControllers(mv, script)
		if d := h.m.madeDrives[e.ID]; d != nil && !h.m.deps.Settings.NoSteering {
			mv.TrackSteer(d.kitView.turn(script.Comp), frame)
		}
		// the free flight and the top-down view as on a player's body (TakeCommands): a pet released from a player's controls
		// kept the flight its driver's Boosters (0x47E n62) had hung after the state ended (s149: the mech of a Self-Destruct
		// while boosting, whose 0xB2F 842 ends 0x47E's ability n4 (#9570 && !#842e), flew on level for its 3 s, no fall)
		trackFlight(mv, script)
		trackTopDown(mv, script)
	}
	h.m.keepLate(e)
}

// petMovements are the movement records of the body pets this client has had for a frame or more: a pet's first record
// comes a frame after its create, as another player's body's does. The pet the viewer drives has none: his client predicts
// it,
// and a record of it is a correction (package correction), which correctionPlayer sends. They are appended to updates.
func (m *Match) petMovements(viewer *Player, updates []*world.EntityUpdate) []*world.EntityUpdate {
	if m.made == nil {
		return updates
	}
	for e := range m.made.Each() {
		if !e.Body || e.Mover() == nil || !viewer.seen.has(e.ID) || !viewer.seen.seen[e.ID] || viewer.driving == e ||
			viewer.handover != nil && (viewer.handover.pet == e || viewer.handover.left == e) {
			// He predicts this pet himself, so he gets a correction for it.
			continue
		}
		s, late := m.madeShownOf(e), m.lateShown[e.ID]
		if s.pet == nil {
			if p := m.driverOf(e); p != nil {
				s.pet = p.shownAt(m.tick - m.shownDelay()) // as a player's own body (shownMovement)
			} else if late != nil {
				s.pet = shownIn(late.ring, m.tick-m.shownDelay())
			}
			if s.pet == nil {
				s.pet = m.shownPet(e)
			}
		}
		u := viewer.remote.update(e.ID, s.pet)
		u.Relative = true
		if late != nil && late.by == viewer {
			u.Movement = m.shownPet(e) // who let go of it had it on their own screen where it is now, not shownDelay late
		}
		m.sawBodyRecord(viewer, e.ID, u.Movement) // the client's ring of the body's records (bots_seen.go)
		if m.driverOf(e) != nil && viewer.fog.keepsBack(u) {
			continue
		}
		updates = append(updates, u)
	}
	return updates
}

// driverOf is the player whose controls drive the pet; nil for none.
func (m *Match) driverOf(e *entities.Entity) *Player {
	for _, p := range m.players {
		if !p.gone && p.driving == e {
			return p
		}
	}
	return nil
}

// shownPet is a body pet's record for the others as it stands now.
func (m *Match) shownPet(e *entities.Entity) *world.Movement {
	r := m.petMovement(e)
	if p := m.driverOf(e); p != nil {
		r.Velocity = e.Mover().ShownVelocity(world.TickSeconds)
		if body, _, _ := p.strideOf(); body == e.ID {
			r.Biped = m.bipedPose(p)
		}
	}
	r.Aim = m.wireAimOf(e)
	return r
}

// madeShown is what every viewer's record of a made entity shares in one round (Match.frameRound): Update moves the made entities
// before the frames, and nothing writes a record once it is queued.
type madeShown struct {
	round int
	pet   *world.Movement // a body pet's record (petMovements)
	// record is the record of one that is no body (madeMovements), as an Attach that holds it for a viewer does not change it, made
	// when has is false; none: it gets none. sent is its copy the viewers it goes to share, made when the first one does.
	record    world.Movement
	has, none bool
	sent      *world.Movement
}

// madeShownOf is the made entity's madeShown of this round.
func (m *Match) madeShownOf(e *entities.Entity) *madeShown {
	if m.madeShownRound != m.frameRound {
		m.madeShownRound = m.frameRound
		if len(m.madeShown) > m.made.Len() { // let the entities that went go
			for gone := range m.madeShown {
				if m.made.Get(gone.ID) != gone {
					delete(m.madeShown, gone)
				}
			}
		}
	}
	s := m.madeShown[e]
	if s == nil {
		if m.madeShown == nil {
			m.madeShown = map[*entities.Entity]*madeShown{}
		}
		s = &madeShown{}
		m.madeShown[e] = s
	}
	if s.round != m.frameRound {
		*s = madeShown{round: m.frameRound}
	}
	return s
}

// shownMade is the madeShown of a made entity that is no body, with its record (madeMovements): a viewer for whom an Attach holds it
// takes the record's velocity, aim and pose.
func (m *Match) shownMade(e *entities.Entity) *madeShown {
	s := m.madeShownOf(e)
	if s.has {
		return s
	}
	s.has = true
	velocity, flying := m.vehicleMoving(e.ID) // round 35: a mission's vehicle on its way (retribution35.go)
	if !e.HasMover() && !flying {
		s.none = true
		return s
	}
	q := e.Rotation()
	yaw, tilt, roll := world.EulerUnits([4]float64{float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])})
	record := world.Movement{Position: [3]float64{e.Position.X, e.Position.Y, e.Position.Z}, Yaw: yaw, Tilt: tilt, Roll: roll, Break: m.madeBreaks[e.ID]}
	record.Velocity = velocity
	if ball := m.rigidBodies[e.ID]; ball != nil {
		record.Velocity = ball.velocity
		if ball.turn != ([4]float64{}) {
			record.Yaw, record.Tilt, record.Roll = world.EulerUnits(quatMul64(ball.turn, [4]float64{float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])}))
		}
	}
	record.Aim = m.wireAimOf(e)
	record.Pose = m.madeAimPose(e, record.Aim)
	if layer := m.madeLayer(e); layer.Present {
		record.Pose = layer
	}
	s.record = record
	return s
}

// madeMovements are the movement records of the made entities that are no body (a Sentry Turret 0x2658, a teleporter, a barrier,
// Junkrat's mine 0x00AE, Graviton Surge 0x03E2, a CharacterMover pet that is no body) that the client builds with its movement
// component 28 (Entity.HasMover = clientcomp.HasMovement: the class switch and the registry's dependency masks, so
// STUMovementStateComponent itself and every class whose index adds 28: 31 CharacterMover, 32 STUSimpleMovementComponent, 33 STURigidBodyMoverComponent, 34
// STUParametricMovementComponent, 39 STUMirroredAnimComponent, 53, 86, 121; until mv1 only 39 and 34 got records). One record kind for all of them: the
// record is the component-28 state whatever component added it (create block and records fill the same state; held through
// an Attach, madeHeldRecord). The client presents an entity it does not predict from that component's ring at its render time
// (Entity_present_movement Clock_render_time MoveRing_sample_at_time: the two entries around
// the time, with one entry that entry, no extrapolation), so one that never got a record stands
// at the map's origin although its create named its place (the live Sentry Turret, w86 2026-10-29), and one that moves without
// records stands where its last record put it (Reinhardt's Barrier Field 0x11A, held by graph 0x96 n5's Attach to its master's
// bone 0x8C: the server moved it with Reinhardt, the client drew it where it was raised, user report 2026-10-31). Each stands
// where the server has it from the frame after its create: in every frame while it moves (its place or turn differs from the
// client's last record of it, as objectMovements sends a routed object's), in its turn while it only stands (standingTurn:
// every frame of its first second, then once a second). They are appended to updates.
func (m *Match) madeMovements(viewer *Player, turn standingTurn, updates []*world.EntityUpdate) []*world.EntityUpdate {
	if m.made == nil {
		return updates
	}
	for e := range m.made.Each() {
		if e.Body || e.Unshown() || !viewer.seen.seen[e.ID] {
			continue
		}
		s := m.shownMade(e)
		if s.none {
			continue
		}
		record := s.record
		held, isHeld := m.madeHeldRecord(viewer, e)
		if isHeld {
			held.Velocity, held.Aim, held.Pose = record.Velocity, record.Aim, record.Pose
			record = held
		}
		if (m.tick+int(e.ID))%objectSettleTicks == 0 {
			eventlog.MadePlace(m.madePlaceOf(viewer, turn, e))
		}
		due := turn.due(e.ID)
		if !turn.moved(e.ID, record) && !due {
			continue
		}
		turn.sending(e.ID, record)
		state := s.sent
		if isHeld {
			sent := record // the heap copy only for a record sent: &record put every entity's on the heap, sent or not
			state = &sent
		} else if state == nil {
			sent := s.record // one for every viewer
			s.sent, state = &sent, &sent
		}
		u := viewer.remote.update(e.ID, state)
		u.Relative = true
		updates = append(updates, u)
	}
	return updates
}

// madeLayer is the animation state of a made entity the client makes a parent (Carries), while a clip plays: what the client's mover reads
// its bone by. CLIENT (cf1, DEFAULT mode, runs 20261102-125526, -125734, -134126): the parent frame reads
// bone 105 at 0.543 under a rewind scope and at 4.41 outside it. The rewind's writer is: the pose of the
// history entries around the time, from, one pose per hash of the record's animation state, evaluated with
// that state's parameters, and a record with no state answers the parameters' zeros. Ice Wall's set 0x34A reads 0x1F and 0x2E:
// its branch takes clip 0x32A3 when 0x2E is not 0 and the one-frame 0x333D, the low pose, when it is. So the first layer names the alias and its phase.
func (m *Match) madeLayer(e *entities.Entity) world.AimPose {
	if m.deps.Objects == nil || !m.deps.Objects.Carries(e.Definition) {
		return world.AimPose{}
	}
	return playingLayer(m.entityScript(e.ID))
}

// wireAimOf reuses the same completed movement aim for each viewer.
func (m *Match) wireAimOf(e *entities.Entity) world.AimPoints {
	if aim, ok := m.madeWireAim[e]; ok {
		return aim
	}
	aim := world.NewAimPoints(m.madeAimPoints(e))
	if m.madeWireAim == nil {
		m.madeWireAim = make(map[*entities.Entity]world.AimPoints)
	}
	m.madeWireAim[e] = aim
	return aim
}

// madeAimPoints are a made pawn's aim points (world.Movement.Aim): for each entry of its controller's fire control, the way from
// the hard point the entry names (aimFrom) toward what the controller aims the pawn at (madeGun.aim: its engaged target, else its
// aim-along state, else its facing). The stock client takes the weapon aim of a pawn whose controller has the fire control
// (component 70) from these points, never from the record's facing (CODE per training-bots.md 15.2 item 2, the
// weapon aim system, junk code in our dump). The head's pose is another thing: madeAimPose. Nil for an entity no made
// controller with a fire control plays.
func (m *Match) madeAimPoints(e *entities.Entity) [][3]float64 {
	points := m.made.FireControlPoints(e.ID)
	if len(points) == 0 {
		return nil
	}
	g := &madeGun{m: m, e: e}
	aim := make([][3]float64, len(points))
	for i, hp := range points {
		d := g.weaponAim(m.aimFrom(e.ID, hp, m.combat.EyeOf(g)), i)
		aim[i] = [3]float64{float64(float32(d[0])), float64(float32(d[1])), float64(float32(d[2]))}
	}
	return aim
}

// madeAimPose is what the aim parameter updater of a made pawn takes from its movement state (world.AimPose), for a pawn whose
// set has that updater (0x996, Torbjorn's turret; animset.Set.AimUpdater) and whose controller aims it: the first aim point in
// the pawn's own frame, up and to the left positive (the grid's drivers scale parameter 0x88, yaw/pi*pi, by -1/pi and 0x89 by
// -2/pi: Biped's aim pitch is 0x14 with up positive after the same -2/pi).
//
// A dead pawn's pose says so (Dead, parameter 0x8A: the updater sets the block's byte +0x28 from the third number and the
// getter answers category 0x0280000000000004 for it), whether or not it still aims: set 0x996's root item (uniqueID 78,
// category 004, aliases 0x0C8..80996050 and 0x0C8..02, clips of about 1 s) is the turret's break, which the client plays only on it.
func (m *Match) madeAimPose(e *entities.Entity, aim world.AimPoints) world.AimPose {
	if !m.deps.Models.HasAimUpdater(e.Record.GUID) {
		return world.AimPose{}
	}
	if e.Died() {
		return world.AimPose{Present: true, Dead: true}
	}
	if aim.Count == 0 {
		return world.AimPose{}
	}
	q := e.Rotation()
	// Aim points are in world space, but the pose angles are relative to
	// the chassis, including its tilt when resting on a slope.
	d := turnByQuat([4]float32{-q[0], -q[1], -q[2], q[3]}, aim.Points[0])
	turn := math.Atan2(d[0], d[2])
	pitch := math.Asin(math.Max(-1, math.Min(1, d[1])))
	return world.AimPose{Present: true, Yaw: float32(turn / math.Pi), Pitch: float32(pitch / (math.Pi / 2))}
}

// madeHeadAim answers STUConfigVarGetAIFacingVector of a made entity (driver.EntityFacts.HeadAim): the way the head its aim parameter updater
// poses points in the world, nil for an entity whose set has no such updater.
// CODE: finds the updater on the animator of component 0x27 (+0x748) and reads its
// block's +0x30 and +0x34, which sets from the record's pose (madeAimPose) as yaw*pi and clamp(pitch)*-pi/2;
// turns the identity about x by +0x34 and then about y by +0x30 and gives row 2, (sin yaw cos pitch,
// sin pitch, cos yaw cos pitch) in the entity's frame, which then turns by the rows of the entity's transform
// (component 1). HYPOTHESIS: a frame with no aim (or one that sends the first layer instead, madeLayer) reads the angles 0 (the
// block's init clears them; the client keeps the last ones, which the server does not track).
func (m *Match) madeHeadAim(e *entities.Entity) *expr.Vec3 {
	if !m.deps.Models.HasAimUpdater(e.Record.GUID) {
		return nil
	}
	v := headAimOf(e.Rotation(), m.madeAimPose(e, world.NewAimPoints(m.madeAimPoints(e))))
	return &v
}

// headAimOf is madeHeadAim's direction for an entity turned by rot whose record carries pose.
func headAimOf(rot [4]float32, pose world.AimPose) expr.Vec3 {
	var yaw, pitch float64
	if pose.Present && !pose.Dead {
		yaw = float64(world.PoseValue(pose.Yaw)) * math.Pi
		pitch = float64(world.PoseValue(pose.Pitch)) * math.Pi / 2
	}
	local := [3]float64{math.Sin(yaw) * math.Cos(pitch), math.Sin(pitch), math.Cos(yaw) * math.Cos(pitch)}
	d := turnByQuat(rot, local)
	return expr.Vec3{X: expr.F32(d[0]), Y: expr.F32(d[1]), Z: expr.F32(d[2])}
}

// turnByQuat turns v by the rotation q (x, y, z, w): v's coordinates on the rows of q's matrix.
func turnByQuat(q [4]float32, v [3]float64) [3]float64 {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	// t = 2 * (q.xyz x v); v + w*t + q.xyz x t
	tx, ty, tz := 2*(y*v[2]-z*v[1]), 2*(z*v[0]-x*v[2]), 2*(x*v[1]-y*v[0])
	return [3]float64{v[0] + w*tx + (y*tz - z*ty), v[1] + w*ty + (z*tx - x*tz), v[2] + w*tz + (x*ty - y*tx)}
}

// madeHeldRecord is the movement record of a made entity an Attach of its own statescript holds on a parent the viewer has (Reinhardt's
// Barrier Field 0x11A, graph 0x96 n5 on his bone 0x8C at (0, 0, 0.2)), as the client's own Attach writes the movement state: the
// type-8 modifier's ground phase sets the state's parent to the entity and the sub-index (
// the sub-index is the bone the configure read, +0x24), the offset as the place in that frame and an identity
// rotation. The client composes such a state through the parent's matrix, which for a sub-index is the bone's matrix
// in the parent's live pose, so
// it is drawn with every turn the parent's animation gives the bone (the barrier hold's aim grids over the pitch, set 0x44 alias
// 0x73, bs2), which the server's own pose (frame 0 of one clip) does not have. The record's yaw is the Attach's own (m_overrideYawInDegreesPS,
// degrees), local to the parent. False when no Attach holds it or the viewer does not have the parent (the world record then).
func (m *Match) madeHeldRecord(viewer *Player, e *entities.Entity) (world.Movement, bool) {
	script := e.Script()
	if script == nil {
		return world.Movement{}, false
	}
	for _, a := range nodes.ActiveAttachments(script.Comp) {
		if a.Parent == e.ID || !(a.Parent == viewer.body || viewer.seen.has(a.Parent)) {
			continue
		}
		return world.Movement{Position: [3]float64{a.Offset.X, a.Offset.Y, a.Offset.Z}, Yaw: int(math.Round(a.Yaw * s16PerDegree)),
			Break: m.madeBreaks[e.ID], Parent: &world.Parent{Entity: a.Parent, Key: uint32(a.Bone)}}, true
	}
	return world.Movement{}, false
}

// heldInsideItsOwnHull reports whether a made character's static hull contains the parent an Attach holds it on: the character movers
// with a static part are 0x90B and 0x3D10 (data). Reinhardt's barrier 0x11A has no character mover. settleOwnHulls acts on it.
func (m *Match) heldInsideItsOwnHull(e *entities.Entity, parent [3]float64) bool {
	if m.deps.Collision == nil || !slices.Contains(e.Record.Components, characterMoverClass) {
		return false
	}
	s, ok := m.madeObstacleOf(e)
	if !ok {
		return false
	}
	for k := 0; k < 3; k++ {
		if parent[k] < s.low[k] || parent[k] > s.high[k] {
			return false
		}
	}
	return true
}

// madeSpeak is a made entity's line (the tutorial's guide, asked by her own graphs or the step graphs): its definition's voice
// set gives one (none when the comms table names no set for the definition), which goes as 27500 to every client that has
// the entity. It answers the line's length, as the speaker's VoiceLine state waits for it (nodes.TimedSpeaker). From main
// (madebodies.go madeSpeak).
func (m *Match) madeSpeak(e *entities.Entity, s nodes.Speech) (float64, bool) {
	if pawn := m.made.Get(e.Pawn); pawn != nil {
		e = pawn // a controller has no voice: 0xCBF n1 asks the Zomnic's for the moan of its body's set
	}
	master := m.masterOf(e.Master)
	team := query.NoTeam
	if t, given := e.TeamIndex(); given {
		team = t
	} else if master != nil {
		team = master.team
	}
	if m.maps.FreeForAll && team != query.NoTeam {
		team = freeForAllTeam
	}
	theme := uint64(e.SkinTheme())
	if theme == 0 && master != nil {
		theme = uint64(master.skin.Theme)
	}
	var held []uint64
	if master != nil {
		held = m.criteria.of(e.ID, master.entity)
	} else {
		held = m.criteria.of(e.ID)
	}
	var set uint64
	if m.waves != nil && !m.earlier() && m.deps.Comms != nil {
		set, _ = m.waves.mission.VoiceSet(m.deps.Comms.Tags[e.Definition])
	}
	if set == 0 && e.Component() != nil {
		set = activeVoiceSet(e.Component(), e.ID)
	}
	return m.speakAsk(e.ID, e.Name(), s, comms.Ask{
		Speaker: e.ID, Body: e.Definition, Team: team, Stimulus: s.Stimulus, Now: m.now, Map: m.maps.MapGUID,
		Subject: m.heroOf(s.Subject), SubjectGender: m.genderOf(s.Subject), Held: held, Theme: theme, Set: set,
	})
}

// entitySpeak is madeSpeak of an entity of the definition and team: a map object (speakFor).
func (m *Match) entitySpeak(id uint32, definition uint64, team int, name string, s nodes.Speech) (float64, bool) {
	return m.speakAsk(id, name, s, comms.Ask{
		Speaker: id, Body: definition, Team: team, Stimulus: s.Stimulus, Now: m.now, Map: m.maps.MapGUID,
		Subject: m.heroOf(s.Subject), SubjectGender: m.genderOf(s.Subject),
	})
}

func (m *Match) speakAsk(id uint32, name string, s nodes.Speech, ask comms.Ask) (float64, bool) {
	var said comms.Said
	var ok bool
	if s.Stimulus != 0 {
		said, ok = m.voice.Say(ask)
	} else {
		said, ok = m.voice.SayCriterion(ask, s.Criterion)
	}
	if !ok {
		return 0, false
	}
	message := comms.VoiceMessage(id, s.Subject, 0, said.Stimulus, said.Key)
	sent := 0
	for _, viewer := range m.players {
		if viewer.out == nil || viewer.gone || !viewer.seen.has(id) {
			continue
		}
		viewer.out.QueueReliable(messages.VoiceLineID, message)
		sent++
	}
	m.logf("%s says line %s of stimulus %s, to %d clients", name, hex(said.Key), hex(said.Stimulus), sent)
	return said.Seconds, true
}

// madePlaceOf is a made entity's place as the viewer has it, for the once-a-second matrix line (eventlog.MadePlace): the
// server's place, the last movement record the viewer was sent, and its master's place (sh4: the matrix and the DLL saw
// nothing about where a pet is drawn).
func (m *Match) madePlaceOf(viewer *Player, turn standingTurn, e *entities.Entity) eventlog.Place {
	p := eventlog.Place{Entity: e.ID, Definition: e.Definition, Viewer: viewer.slot,
		At: [3]float64{e.Position.X, e.Position.Y, e.Position.Z}}
	if last, sent := turn.sent[e.ID]; sent {
		p.Drawn, p.Sent, p.HeldBy = last.Position, true, last.HeldBy
	}
	if master := e.MasterEntity(); master != 0 {
		if at, ok := m.entityPlace(master); ok {
			p.Master, p.MasterAt = master, at
		}
	}
	return p
}
