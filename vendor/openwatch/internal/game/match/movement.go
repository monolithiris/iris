// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"openwatch/internal/game/contacts"
	"os"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// NewBody is the next body id, at the spawn point, where the new body is created. Ids cycle through the player's 255.
func (p *Player) NewBody() {
	nodes.FinishTimedStats(compOf(p.bodyScript))
	// The old body's pets, and the control it had of one, end with it.
	p.m.retireBodyPets(p)
	p.body = p.entity | (p.body&0xFF)%255 + 1
	// A new body starts without possessions.
	p.held = heldBodies{}
	p.mover = p.newMover()
}

func yawUnits(degrees float64) int { return int(math.RoundToEven(degrees * 65536 / 360)) }

// newMover is the body's mover at the spawn point, on the map's collision (a flat floor while that loads), with the
// hero's values. It collides as its client's does: with what stops its own team's physics proxy (some props stop one
// team only, as on Blizzard World), both in a free-for-all.
func (p *Player) newMover() *mover.Mover {
	if mv := p.MoverFor(p.keyedBodyGUID(), p.spawn.position, yawUnits(p.spawn.yaw)); mv != nil {
		return mv
	}
	// An NPC definition with no STUCharacterMoverComponent (a vehicle) stands where it was put: the commands step no mover
	// for it (TakeCommands), and the place holder has no size, no speed and no spring, so no walking physics is invented.
	return p.m.deps.Movers.New(p.spawn.position, yawUnits(p.spawn.yaw), p.m.collisionWorld(), mover.MoverData{}, p.moverCategory())
}

// MoverFor is a mover for a body at a place and a facing, made as newMover makes one; nil for a definition that has none.
func (p *Player) MoverFor(body uint64, position [3]float64, yaw int) *mover.Mover {
	category := p.moverCategory()
	data, ok := p.m.deps.Movers.Find(body, p.m.deps.Log)
	if !ok {
		return nil
	}
	return p.m.deps.Movers.New(position, yaw, p.m.collisionWorld(), data, category)
}

// moverCategory is the category of the map the player's body collides as: its team's proxy bit, or the common one in a
// free-for-all.
func (p *Player) moverCategory() int {
	if !p.m.maps.FreeForAll && (p.team == 0 || p.team == 1) {
		return [2]int{collision.Team0, collision.Team1}[p.team]
	}
	return collision.Mover
}

// stepOracle (tests only, s61 TestStepOracleProbe) sees each command of a player's body before its step; nil in a match.
var stepOracle func(p *Player, mv *mover.Mover, command commands.Command, seconds float64, tick int)

// movement is the body's movement state for other players' clients, as the client's own mover writes it: their
// animation plays idle, run, crouch or a jump from it. A movement key counts as held while the last command with
// throttles is less than 0.1 s old, so a standing body carries the tick of that command. Ticks are the
// server's, like the records' frames.
func (p *Player) movement() *world.Movement {
	state := p.m.movementOf(p.mover, p.ownBodyGUID(), p.m.combat.IsDead(p))
	state.Aim = p.m.unitAim(p)
	return state
}

// shownMovement is the record other players' clients get of this body this tick. Bodies move before the frames are made, so it is one
// record for all of them, which nothing writes: each viewer's reel keeps it for reelKeep ticks. A player's body is shown as its
// command of the frame shownDelay frames before the tick left it (shownAt), else as it is now.
func (p *Player) shownMovement() *world.Movement {
	if p.record == nil || p.recordTick != p.m.tick {
		p.recordTick = p.m.tick
		p.record = nil
		if p.driven() == nil { // while a pet is driven the kept records are the pet's (petMovements)
			p.record = p.shownAt(p.m.tick - p.m.shownDelay())
		}
		if p.record == nil {
			p.record = p.builtMovement()
		}
		p.record = p.aboardNow(p.record)
	}
	return p.record
}

// aboardNow is the record of a rider of a flown ship (builtMovement keeps its place in the ship's frame) in the world, where the ship's
// newest record has that place: the others' clients draw the two at one time. The body itself stands where the ship was at its
// client's time (Match.viewLag), over a metre behind at the 9 m/s of the escape dropship.
func (p *Player) aboardNow(r *world.Movement) *world.Movement {
	if r.Parent == nil {
		return r
	}
	out := *r
	out.Parent = nil
	if at, rotation, ok := p.m.carrierAtFunc(p.quanta)(r.Parent.Entity, r.Parent.Key, math.Inf(1)); ok {
		out.Position = rotateVec(rotation, r.Position)
		for k := range at {
			out.Position[k] += at[k]
		}
	}
	return &out
}

// builtMovement is the body's record for the others as it stands now.
func (p *Player) builtMovement() *world.Movement {
	r := p.movement()
	r.Velocity = p.mover.ShownVelocity(world.TickSeconds)
	if parent := p.mover.Parent(); parent != 0 && p.m.flown(parent) {
		r.Parent, r.Position = &world.Parent{Entity: parent, Key: p.mover.ParentSub()}, p.mover.Local()
	}
	if body, _, _ := p.strideOf(); body == p.body { // a parked body has none: the stride is the driven pet's
		r.Biped = p.m.bipedPose(p) // other clients' rewinds pose the body from it (the owner's records carry none)
	}
	return r
}

// shownRecord is a player's body's record for the others as one command's step left it.
type shownRecord struct {
	frame  int
	body   uint32
	record *world.Movement
}

// shownKept is how many of a body's records keepShown keeps: a few more than the delay the switch may set.
const shownKept = 8

// keepShown keeps the record for the others of the body the commands step, as the command of the frame left it: the player's own,
// or the pet the controls drive (D.Va's mech, Echo's copy), whose commands come as unevenly. Only a client's: a bot's commands
// come on the tick.
func (p *Player) keepShown(frame int) {
	if p.bot != nil || !p.hasBody || p.m.shownDelay() == 0 {
		p.shownRing = p.shownRing[:0]
		return
	}
	body := p.steeredBody()
	if n := len(p.shownRing); n > 0 && (p.shownRing[n-1].body != body || p.shownRing[n-1].frame >= frame) {
		p.shownRing = p.shownRing[:0] // another body, or the frames went back
	}
	record := (*world.Movement)(nil)
	if d := p.driven(); d != nil {
		record = p.m.shownPet(d.pet)
	} else {
		record = p.builtMovement()
	}
	p.shownRing = keptShown(p.shownRing, shownRecord{frame: frame, body: body, record: record})
}

// keptShown is the ring with the record added, its newest shownKept kept.
func keptShown(ring []shownRecord, r shownRecord) []shownRecord {
	ring = append(ring, r)
	if over := len(ring) - shownKept; over > 0 {
		ring = append(ring[:0], ring[over:]...)
	}
	return ring
}

// shownAt is the steered body's record as its newest command of a frame at most at left it, while a command of a later frame has
// come (the body's newer place is known, so the others are shown the older one on time); nil to build it now: no command past at
// came (the client is behind, so nothing would come later), or the one kept at or before at is older than shownKept frames
// before at (a pause in the commands: the body may have been moved since without one, as a respawn moves it).
//
// Why: the server steps a command when its datagram comes (TakeCommands), and the time dilation keeps the client's newest command
// at the packet frame (CommandLead 0), so a frame's command comes right about its tick, before or after the tick's records are
// made, and a datagram that waits for the match's thread (live 2026-12-07: p99 25 to 34 ms) comes a tick or two later. The record
// of a tick then held no step, one or two of that body's, and the others' clients, which pose it from its records by their ticks
// (no extrapolation), drew it stopping and jumping (user, 2026-12-07: "u can see players lag/jitter in movement").
// Retail ran a command at its tick with the client a frame ahead (lifecycle.go CommandLead), so its records held one step each.
func (p *Player) shownAt(at int) *world.Movement {
	if n := len(p.shownRing); n == 0 || p.shownRing[n-1].body != p.steeredBody() {
		return nil
	}
	return shownIn(p.shownRing, at)
}

// shownIn is shownAt's answer from a body's kept records.
func shownIn(ring []shownRecord, at int) *world.Movement {
	n := len(ring)
	if n == 0 || ring[n-1].frame <= at {
		return nil
	}
	for i := n - 1; i >= 0; i-- {
		if r := ring[i]; r.frame <= at {
			if r.frame < at-shownKept {
				return nil
			}
			return r.record
		}
	}
	// Every kept frame is newer than at (the commands jumped ahead): the oldest kept, not the body now, so the others are not shown
	// it a step forward and then back (review of #406).
	return ring[0].record
}

// movementOf is the movement state the other clients get of a body, by its mover, its definition and whether it is dead.
func (m *Match) movementOf(mv *mover.Mover, body uint64, dead bool) *world.Movement {
	tick, has := mv.InputTick()
	// The record's frame is the match's tick: that frame must go as the default, or the client would not read
	// +34/+35.
	var inputFrame *int
	if mv.Throttles() != [2]int{} || (has && tick >= m.tick) {
		// moving now: the state's own frame
	} else if !has {
		inputFrame = world.FramePtr(world.NoInput)
	} else {
		inputFrame = world.FramePtr(tick)
	}
	flags := uint32(mv.Flags())
	if dead {
		flags |= 0x2000 // combat.Dead
	}
	spring := m.springOf(mv, body)
	velocity := mv.Velocity
	if m.waves != nil { // the mission's rule alone: a match of main's keeps main's record, byte for byte
		velocity = mv.ShownVelocity(world.TickSeconds)
	}
	return &world.Movement{
		Position: mv.Position, Yaw: mv.Yaw, Pitch: mv.Pitch, Velocity: velocity, Flags: flags,
		Throttles: mv.Throttles(), InputFrame: inputFrame, InputThrottles: mv.InputThrottles(), AirTicks: mv.AirTicks,
		Gravity: mv.GravityScale(), Spring: spring, SpringSpeed: mv.SpringSpeed(), Climb: mv.ClimbBlock(), Ledge: mv.LedgeBlock(), Pull: mv.PullRecord(),
		Rolling: mv.RollRecord(), Rope: mv.RopeRecord(),
		Break: mv.Break(),
	}
}

// pose is the own body's state in its create and first record: only the pose, the crouch and the spring steps. The client
// moves its own body itself. It carries the world-frame flag (correction.WorldFrameFlag) as every record of the owner's state
// does, after commit c6a7e5c6 (match/movement.go): the client copies the flags of the state it is
// given and its own steps keep the bit, so its prediction keeps the velocity and the orientation in the world while a carrier
// is its parent, as the server's mover does. Without the bit the velocity getter and setter turn by the
// parent's matrix and add or take off its velocity, and the orientation getter adds the parent's turn, which the
// change of parent does not convert: the view was the aim turned by the carrier's node for the tick after a boarding
// (the camera shift on a door's sloped leaf, which carries: its definition has the movement and the carry marker). MEASURED in
// 's session 2026-10-14 22:22: the client's states carried 0x1000000 only from a correction to the next create.
func (p *Player) pose() *world.Movement {
	mv := p.mover
	flags := uint32(correction.WorldFrameFlag)
	if mv.Crouched() {
		flags |= uint32(mover.Crouched)
	}
	return &world.Movement{Position: mv.Position, Yaw: mv.Yaw, Pitch: mv.Pitch, Velocity: mv.Velocity, Flags: flags,
		Spring: p.m.springOf(mv, p.ownBodyGUID()), Break: mv.Break()}
}

// springOf is the spring offsets' steps a record of the body carries: the mover's, or the rest steps while it has none (a mover
// that has not stepped yet, as at the create). The steps count from the bottom of the range: the client's step leaves the state's
// steps as the fraction of its offsets in the mover's range, so a body standing at offset 0
// carries the rest steps; left at 0 they decode to the range's bottom, and the owner's walk from the create sank that far (2.5 m,
// clamped by its ground probe to the floor under the spawn) and the other clients' collision and hit shapes sat under the feet.
func (m *Match) springOf(mv *mover.Mover, body uint64) [2]int {
	if spring := mv.Spring(); spring != [2]int{} {
		return spring
	}
	return m.restSprings(body)
}

// restSprings are both spring offsets' steps of a body of the definition at rest (Deps.restOf).
func (m *Match) restSprings(body uint64) [2]int {
	rest := m.deps.restOf(body)
	return [2]int{rest, rest}
}

// TakeCommands implements server.Player: it moves the server's copy of the body. Without a body the client moves
// nothing either.
func (p *Player) TakeCommands(input []commands.Command) {
	m := p.m
	if m.pause.on {
		return // a paused game's clock stands (Pause): what comes is not played
	}
	if p.bot != nil && m.mapLoading() {
		return // the map's collision still loads: a bot's step now walks through the walls (mapLoading)
	}
	seconds := float64(p.quanta) / 1e6
	m.takeHandover(p, input)
	drive := p.driven() // nil: the own body
	data, ok := m.deps.Movers.Find(p.bodyGUID(), m.deps.Log)
	if !ok {
		return // a body without a mover does not move
	}
	mv, _ := p.steered()
	mv.Use(&data, m.collisionWorld())
	mv.SetCarrier(m.carrierFunc())
	mv.SetInherit(m.inheritedShare)
	mv.SetCarrierAt(m.carrierAtFunc(p.quanta)) // where his client poses a carrier it places from records, for the probe's lead
	self := p.body
	if drive != nil {
		self = drive.pet.ID
	}
	mv.SetObjects(m.objectsFor(self))
	mv.SetEntityFrames(m.entityFrames) // the frame a rope's anchor on an entity is kept in (a map object, a body, a made one)
	mv.SetPureWorld(m.raysOnlyAnswer)  // a probe whose ground goes unused leaves out the asks that only make it
	mv.NoViewControls = m.deps.Settings.NoSteering
	mv.KeepCutPull = m.deps.Settings.Body.Get(bodyscript.EnvKeepCutPull, "") != "off" // read each datagram
	mv.StopOnLostGround = m.deps.Settings.Body.Get(bodyscript.EnvFlightLostGround, "") == "on"
	m.recordDatagram(p, input)
	if p.bodyScript != nil && p.bodyScript.Stream != nil && len(input) > 0 {
		p.bodyScript.Stream.Commanded(int(input[len(input)-1].Frame)) // after the datagram's acknowledgements (ApplyLead)
	}
	received := m.tick // the tick the commands came in at (they are stepped at once; seeCommand)
	fresh := p.queue.Take(input, p.paced)
	p.meter(fresh)
	// the datagram's last command frame: the body's script notes the acknowledgement it carried there (driver.Command.Datagram,
	// after commit ba77661b)
	datagram := 0
	if len(fresh) > 0 {
		datagram = int(fresh[len(fresh)-1].Frame)
		p.finishDeathKillCamExit(datagram)
	}
	for i := range fresh {
		m.flushBodyFrame(p)
		before := p.lastCommand
		if before != nil && fresh[i].HasClick && m.deps.Settings.Body.Get(bodyscript.EnvClickCheck, "") != "off" {
			// the input recording (recordDatagram) keeps what the client sent
			off, held := fresh[i].HoldClick(*before)
			m.combat.NoteClick(p, off, held)
		}
		c := &fresh[i] // Queue.Take copies the admitted commands.
		command := *c
		if i > 0 && i == len(fresh)-1 {
			// Keep only the final command after a multi-command batch.
			last := command
			c = &last
		}
		p.lastCommand, p.cmdTick = c, m.tick
		m.watchFacing(p, command)
		m.afkCommand(p, command)
		if p.spectator() {
			m.spectatorCommand(p, c, before)
			if p.spawned && p.out != nil {
				// the view target the command chose, before the camera's graphs read it (055A n50): a datagram of many commands
				// ran them all before the tick's showWatched, and the switch kept the branch of the old target
				m.showWatched(p)
			}
			m.cameraCommand(p, c, before)
		}
		if p.controller != nil {
			m.controllerCommand(p, command)
		}
		if p.hasBody {
			mv, script := p.steered()
			dead := m.combat.IsDead(p)
			if drive != nil {
				dead = drive.pet.Died()
			}
			if !dead {
				mv.SetObstacles(m.obstaclesFor(p, command))
				mv.SetNavigation(m.navigation())
				m.seeCommand(command, received) // the objects where the client has them for this command's step (Match.clock)
				if script != nil {
					script.Comp.StartLaunched() // what another entity launched on the body begins before its step
					if p.stepsServerOnlyMods() {
						// a mod a state began between the dummy bot's frames acts in this step, as the mover's tick runs before the
						// statescript of its frame: the Workshop's Set Facing (0x1DB2 n22 -> n21) holds its aim mods for one command
						// frame and ends them in the frame's script, after which they were never seen. A player's client gets such
						// a state later and predicts it from the frame it arrives in; the other bots keep the players' timing.
						mods, _ := statescriptMovement(script.Comp, mv)
						mv.TrackMods(mods, int(command.Frame)-1)
					}
					if placed, ok := script.TakePlaced(); ok && eventDist(placed, mv.Position) > 0.001 {
						// a state the client runs put the body there after the last step (driver.BodyWorld.PlaceOwn); its
						// client's records never move it themselves, so the move goes out flagged, without a replay. Already
						// there (Reaper's Shadow Step 0x1408: a TeleportTo put him there the frame before) is no second move.
						mv.Relocate(placed)
						mv.Discontinue()
					}
				}
				var before *mover.Checkpoint
				if script != nil && script.ServerMovesNow() {
					before, _ = mv.Checkpoint()
				}
				if stepOracle != nil {
					stepOracle(p, mv, command, seconds, m.tick)
				}
				budget0 := mv.RoundBudget()
				mv.Step(command, seconds, m.tick)
				if traceBudget {
					m.logf("budget trace: %s frame=%d tick=%d budget=%d->%d parent=%X local=%.5f,%.5f,%.5f", p.name, command.Frame, m.tick,
						budget0, mv.RoundBudget(), mv.Parent(), mv.Local()[0], mv.Local()[1], mv.Local()[2])
				}
				m.keepSteerRate(mv, script)
				p.holdCheckpoint = before
				if drive == nil {
					m.stallJump(p, mv, script, int(command.Frame))
				}
			} else if drive == nil {
				m.stepDeadBody(mv, command, received, seconds)
			}
			if script != nil {
				p.pushes = nil
				p.inCommand = true
				m.bodyCommand(p, script, mv, command, datagram)
				m.restepAtHoldEnd(p, script, mv, command, seconds)
				m.hangPushes(p, int(command.Frame))
				if drive != nil {
					m.parkedCommand(p, command, datagram)
				}
				p.inCommand = false
				if pet := p.released; pet != nil { // the controls left the pet in this command (releaseControl)
					p.released = nil
					m.releasedPetFrames(p, pet)
					m.slotsAfterRelease(p)
				}
				if mv, script = p.steered(); script != nil {
					if moved, ok := script.TakeMove(); ok {
						mv.Relocate(moved) // a state moved the body (a dash)
						if dead && drive == nil {
							m.movedOffWorldKill(p)
						}
					}
					if script.TakeJump() {
						mv.Discontinue() // a TeleportTo: the owner's client takes the state without a replay
					}
					m.holdAttached(mv, script, p) // an Attach holds the body on its parent (attached.go)
				}
				if script != nil {
					trackControllers(mv, script)
				}
				if f := int(command.Frame); f <= p.unsureUntil {
					if mv, _ := p.steered(); mv != nil {
						mv.Unsure(f) // the client may have stepped it on the body it controlled before (takeHandover)
					}
				}
				m.combat.Command(p, command)
			}
		}
		m.recordCommand(p, command)
		m.traceVM(p, command)
		if p.bot == nil { // the move trace is a client's movement
			m.traceMove(p, command)
		}
		// its projectiles fly up to this command's frame, as its client's predicted ones do (combat.StepShots), after
		// commits 8c1ca779, cc46c751 and 8d080080
		m.combat.StepShots(p, int(command.Frame))
		mv, script := p.steered()
		if script != nil {
			trackFlight(mv, script)  // a free-flight state on: the mover flies the body (mods.go)
			trackTopDown(mv, script) // a top-down view state on: the mover runs class 13 (mods.go)
		}
		// The movement mods and velocity operations the statescript has on act on the mover from the next frame on. While the end
		// of a state the client does not end itself is in flight, the client predicts with that state still on and the states its
		// end begins not yet begun, and runs the body's other states itself (BodyScript.EndInFlight): the mover holds only the
		// mods that end changed until the command whose datagram acknowledged the chunk that carries it (BodyScript.HoldEndMods),
		// after commit 085b1968.
		var thrusts []mover.Thrust
		var mods map[mover.ModKey]mover.ModSpec
		var pushes []mover.StatePush
		if script != nil {
			thrusts = statescriptThrusts(script.Comp)
			mods, pushes = script.HoldEndMods(statescriptMovementInto(script.ModRoom(), script.Comp, mv))
			// an end let go on an undecided apply frame: the client may have kept the mods a frame longer (D44)
			if cause, ok := script.TakeEndUndecided(); ok && !mv.ModsAre(mods, pushes) {
				script.CorrectUndecided(cause)
			}
		}
		mv.TrackMods(mods, int(command.Frame))
		mv.TrackStatePushes(pushes, int(command.Frame))
		mv.TrackThrusts(thrusts, int(command.Frame))
		m.trackView(p, mv, script, int(command.Frame))
		p.keepShown(int(command.Frame))
	}
}

// stepDeadBody steps a dead player's own body (no driven pet) one command with no input, so a body killed in the air falls and
// lands. The client's character mover has no dead gate: its update steps the state and only then
// hands the dead bit 0x2000 of the movement record to the ragdoll; the one other reader of the bit in
// the state's flags word skips a not-ground-under check, not the step. Left unstepped, the body's record
// hung where it died and Mercy's resurrect icon with it, while the ragdoll lay on the floor (F-2464). The step keeps the body's
// velocity at death, its yaw and pitch, and meets no other character's body. INFERRED: a dead hero's client feeds its mover no
// input (the command's keys and view are not read here), as an NPC corpse is stepped (MoveBody). The objects are posed at the
// command's own time (seeCommand), as for a live step: a body on a payload or a lift met them where the previous command had them.
func (m *Match) stepDeadBody(mv *mover.Mover, command commands.Command, received int, seconds float64) {
	mv.SetObstacles(nil)
	m.seeCommand(command, received)
	idle := commands.Command{Frame: command.Frame, Yaw: mv.Yaw, Pitch: mv.Pitch, Subframe: commands.NoSubframe}
	mv.Step(idle, seconds, m.tick)
}

// skippedEvery is the fewest match ticks between two of a player's capped catch-up lines (noteSkipped): about 5 s.
const skippedEvery = 312

// noteSkipped logs a command whose catch-up the cap cut short (driver.PlayerCatchUp): skipped missed frames of the player's script
// did not run. At most one line per player every skippedEvery ticks; a bot's cap (driver.ServerCatchUp) is not logged.
func (m *Match) noteSkipped(p *Player, skipped int) {
	if skipped <= 0 || p.bot != nil || (p.skippedAt != 0 && m.tick-p.skippedAt < skippedEvery) {
		return
	}
	p.skippedAt = m.tick
	m.logf("%s (slot %d): a gap of %d command frames, the last %d run and %d skipped (driver.PlayerCatchUp)", p.name, p.slot,
		skipped+driver.PlayerCatchUp, driver.PlayerCatchUp, skipped)
}

// GridTick is told, before each datagram, the tick the server's grid had reached when it came (server.GridTicker): a stall
// holds the match's tick back while the clients' frames go on with real time, so their commands' pace is judged against it.
func (m *Match) GridTick(tick int) { m.gridTick = max(m.gridTick, tick) }

// packetTick is the tick a client's commands are judged against: the match's, or the grid's when a stall holds it back.
func (m *Match) packetTick() int { return max(m.tick, m.gridTick) }

// paced reports whether a command is within the client's pace (commands.Pace); one past it is dropped, its lines logged
// the first time and then at each power of two.
func (p *Player) paced(c commands.Command) bool {
	tick := p.m.packetTick()
	if p.pace.Admit(c.Frame, tick) {
		return true
	}
	if n := p.m.paced.Hit(p.name); n > 0 {
		p.m.logf("%s's command of frame %d is past its pace at packet frame %d, dropped (%d so far)", p.name, c.Frame, tick, n)
	}
	return false
}

// meter is a diagnostic: it logs how many command frames the client advances per wall-clock second. At the full rate
// (1e6 / quanta) the client's simulation keeps up; less means it runs in slow motion. A hero bot has no client. The second is
// the match's (the server's clock: the machine's on a live server, the run's in a test, so a test logs the same lines each run).
func (p *Player) meter(fresh []commands.Command) {
	if len(fresh) == 0 || p.bot != nil {
		return
	}
	now := p.m.now
	first, last := int(fresh[0].Frame), int(fresh[len(fresh)-1].Frame)
	if p.meterAt == 0 || first <= p.meterFrame {
		p.meterAt, p.meterFrame = now, last // the first window, or the client restarted
		return
	}
	if elapsed := now - p.meterAt; elapsed >= 2 {
		rate := float64(last-p.meterFrame) / elapsed
		full := 1e6 / float64(p.quanta)
		mode := ""
		if r := p.modeRemote; r != nil && r.stream != nil {
			// a client that stops applying the mode entity's chunks stops acknowledging them (the parkour froze for its player
			// after its third checkpoint while the rules ran on, live 2026-11-09)
			mode = fmt.Sprintf("; mode entity chunks sent %d, acknowledged %d", r.stream.Last(), r.stream.BaseLast())
		}
		if p.bodyScript != nil && p.mover != nil {
			// Mercy's Guardian Angel (0x6E): its states on, beside what ssscan reads of the client's (the parkour froze its
			// player in a Guardian Angel the server did not fly, live 2026-11-09)
			for _, inst := range p.bodyScript.Comp.Instances() {
				if inst.Graph.Index != 0x6E {
					continue
				}
				var on []int
				for _, st := range inst.States() {
					if st.Active {
						on = append(on, st.Index)
					}
				}
				mode += fmt.Sprintf("; body %08X at (%.2f, %.2f, %.2f) Guardian Angel (0x6E) states on %v", p.body,
					p.mover.Position[0], p.mover.Position[1], p.mover.Position[2], on)
			}
		}
		p.m.logf("%s: client sim %.1f command frames/s (full rate %.1f, %.0f%%)%s", p.name, rate, full, 100*rate/full, mode)
		p.meterAt, p.meterFrame = now, last
	}
}

// obstaclesFor are the other characters' bodies the player's body meets for the command it steps: the bodies of the other players
// that stand in the world and of the training bots its client has alive, posed as the client poses them for that command
// (bodyAsSeen, botAsSeen: from the records it was sent, at the command's frame less its view delay; a body killed beside the player
// stays solid until the record the client poses it from is dead), as the client has them in its physics world (an enemy's body stops this
// one, a teammate's is of its soft group: it separates from this one and stops nothing, Obstacle.Friendly). A player who drives a pet is the pet's body there. The map's objects the mover asks for itself, by
// the reach of each move (objectsFunc). The next call writes over the list.
func (m *Match) obstaclesFor(p *Player, command commands.Command) []contacts.Obstacle {
	out := m.obstaclesScratch[:0]
	m.obstaclesScratch = nil // a call made while this one runs gathers in a list of its own
	for _, o := range m.players {
		if o == p || !o.hasBody || o.gone {
			continue
		}
		mv, script := o.steered() // the body a player's controls drive is in the physics world, not the one they left parked
		entity := o.body
		if d := o.driven(); d != nil {
			entity = d.pet.ID
		}
		seen, posed := m.bodyAsSeen(p, entity, command)
		if posed && seen.dead || !posed && m.combat.IsDead(o) {
			continue // its client has it dead (a body killed beside the player stays solid until the record that says so)
		}
		if script != nil && m.heldBy(script.Comp, p.body) {
			continue // a body an Attach holds on this one is no obstacle to it (attached.go)
		}
		if notSolid(script) && !o.hero.NPC { // a unit's body hides itself on the server alone (0xE5E n14)
			continue // a fading body is out of the others' way (invisible.go notSolid)
		}
		if mv.Values().CharacterCollision == 0 {
			// a body whose mover passes characters (mod 22, the switch +0x14d9) is in no one's way, as a pet's and to a bot
			// (petObstacles, botObstacles). Before, Genji's Swift Strike (0x1DB n68 sets mod 22 to 0) shoved an enemy player
			// on its line 12 m ahead of it (match test, 2026-11-20).
			continue
		}
		body := mv.Capsule()
		if posed {
			// where the server has the body now is the view delay ahead of where the client stops against it, which made every step
			// beside a moving player a misprediction of the owner's client (after Boi's retribution commit 85981347); the capsule is
			// built at the posed feet, as the client builds it, not shifted there in float32 (a shift rounds twice)
			body = mv.CapsuleAt(seen.at)
		}
		body.Friendly = !m.maps.FreeForAll && p.team == o.team // the team's bodies are one soft group (contacts.Obstacle.Friendly)
		body.Entity = entity                                   // its contact keeps its place from tick to tick (contacts.SetObstacles)
		if body.Friendly && m.unresolved(p.body, entity) {
			continue
		}
		out = append(out, body)
	}
	out = append(out, m.petObstacles(p, command)...)
	for _, b := range m.bots {
		seen, ok := m.botAsSeen(p, b, command)
		if !ok || seen.dead {
			continue // its client has no body of it, or has it dead
		}
		if m.friendlyBot(p, b) {
			// an ally's body is in no one's way on the player's client: its filter word carries the spectator bit (botFilter), which
			// gives its capsule the category 2 that no character's include holds (0x1081, 0x1481, 0x1499).
			// LIVE 2026-11-17 (WreckingBall_secondary, Practice Range bots C0001006 and C0001000): the client's ball rolled through
			// both with no contact while the server's was pushed off them
			// (soft contact, touch 0x20000, 6 mm up), a 0.3 m drift and spring rows at each landing; with them left out both agree.
			continue
		}
		if g := m.guns[b]; g != nil && !g.failed && g.script != nil && m.heldBy(g.script.Comp, p.body) {
			continue
		}
		if data, ok := m.deps.Movers.Find(b.Body, m.deps.Log); ok {
			body := m.deps.Movers.StandingCapsule(data, seen.at)
			body.Priority = m.botPriority[b] // a bot of lower priority does not stop this body (characterPriority, mover.outranks)
			body.Entity = b.Entity
			if body.Friendly && m.unresolved(p.body, b.Entity) {
				continue
			}
			out = append(out, body)
		}
	}
	m.obstaclesScratch = out
	if len(out) == 0 {
		return nil
	}
	return out // the mover copies it (Mover.SetObstacles)
}

// petObstacles are the body pets no player drives (B.O.B., 0x1536 n11) as the player's client poses them for the command
// (bodyAsSeen: their records reach the client's ring as another player's body's, petMovements): its physics world has them as
// characters too. MEASURED (kit sweeps 2026-11-13/14, Ashe's ultimate): without them the client's Ashe met the B.O.B. it
// made beside her (move flag 0x20000, pushed 1.5 cm) while the server's met nothing, five move_mismatch rows a cast.
// A driven pet is its driver's body above, and a pet stepping leaves itself out (MoveBody).
func (m *Match) petObstacles(p *Player, command commands.Command) []contacts.Obstacle {
	if m.made == nil {
		return nil
	}
	var out []contacts.Obstacle
	for e := range m.made.Each() {
		mv := e.Mover()
		if !e.Body || mv == nil || m.drivenPet(e) || mv.Values().CharacterCollision == 0 {
			// a pet whose mover passes characters (mod 22, the switch +0x14d9) is in no one's way, as a bot's (botObstacles). LIVE
			// 2026-11-18 (Ashe_ultimate): B.O.B. stands made on Ashe's feet with its collision off for the ~32 frames of its throw;
			// met there, the server's Ashe was pushed out 0.47 m (soft contact, 1/64 m a frame) while her client stayed (0.58 m row).
			continue
		}
		seen, posed := m.bodyAsSeen(p, e.ID, command)
		if !posed && p.bot == nil && p.seen.seen[e.ID] {
			// no record of it yet: its client has it where its create put it (the ring sample writes no pose for an
			// empty ring). LIVE 2026-11-15: D.Va's pilot met her new mech (touch 0x20000, +0x24 the mech) in the frames before
			// any record of it while the server's met nothing.
			// shortcut: the server's place now stands for the create's; keep the create's place if a body moves before its first record.
			seen, posed = seenPose{at: mv.Position}, true
		}
		if !posed || seen.dead {
			continue // its client has no record of it yet, or has it dead
		}
		body := mv.CapsuleAt(seen.at)
		body.Friendly = !m.maps.FreeForAll && m.madeTeam(e) == p.team
		body.Entity = e.ID
		out = append(out, body)
	}
	return out
}

// drivenPet reports whether a player's controls drive the pet now (its body is that player's in obstaclesFor).
func (m *Match) drivenPet(e *entities.Entity) bool {
	for _, o := range m.players {
		if d := o.driven(); d != nil && d.pet == e {
			return true
		}
	}
	return false
}

// priorityOf is a mover's character priority, 0 for none.
func priorityOf(mv *mover.Mover) int16 {
	if mv == nil {
		return 0
	}
	return mv.Priority()
}

// eyeHeight is how far over the feet the player's eyes are: the body's standing or crouched eye (mover.MoverData,
// STUFirstPersonComponent).
func eyeHeight(p *Player) float64 { return eyeHeightOf(p.mover) }

// eyeHeightOf is the same for any body's mover (a driven pet's): the stance's eye, the spring's offset and the offset a
// statescript state gives it, as the client's eye height adds them (mover.EyeHeight).
func eyeHeightOf(mv *mover.Mover) float64 { return mv.EyeHeight() }

// eyeOf is where the player's eyes are: the feet plus the eye height of the body, lower when crouched.
func eyeOf(p *Player) [3]float64 {
	f := p.mover.Position
	return [3]float64{f[0], f[1] + eyeHeight(p), f[2]}
}

// stepsServerOnlyMods reports whether the body's step keeps the server-only movement mods as the server's own tick has them: a
// Workshop dummy bot's, which no client predicts and which only the server-only branches of Set Facing 0x1DB2 n18 and Start
// Facing 0x1DAC n31 turn (their aim mods 28-31, for a target whose 0x5C89 is set: dummyBotVar). Its step takes a mod begun
// between its frames (TakeCommands) and is not run again without the server-only mods at a hold's end (restepAtHoldEnd). Every
// other body, a player's and the other bots' (fillers, custom-game AI, test bots), is stepped as a client predicts it.
func (p *Player) stepsServerOnlyMods() bool { return p.bot != nil && p.bot.dummy }

// restepAtHoldEnd runs the command's tick again when the statescript of its frame ended the hold of the body (the pin marker, a
// server-only movement state: BodyScript.ServerMovesNow) and a server-only mod or velocity operation acted in that tick. The
// server ticks the mover before it runs the statescript of the frame, so its tick of that frame had them; the owner's client
// steps that frame itself (its hold is over) and never has them, and its compare took
// the server's record of that frame as a misprediction: Doomfist's Rocket Punch end, graph 0xD06's server-only n76/n80 (the
// forward drive and the gravity x10), dz3/dz4/dz5 (+0x18 1.75 vs 17.5, +0x24 one frame behind). The tick is run again from the
// mover as it was before it, with those operations ended before the frame (Mover.EndServerOnlyBefore). Only when the client ended
// the hold itself in that frame: an end a server-only state caused (BodyScript.EndedByServerIn) reaches the client later, and it
// holds the frame (below).
func (m *Match) restepAtHoldEnd(p *Player, script *driver.BodyScript, mv *mover.Mover, command commands.Command, seconds float64) {
	before := p.holdCheckpoint
	p.holdCheckpoint = nil
	if before == nil || p.stepsServerOnlyMods() {
		return
	}
	frame := int(command.Frame)
	acted := before.ServerOnlyActs(frame)
	if script.ServerMovesNow() || !acted {
		if acted && eventlog.On {
			eventlog.ServerOnlyMoved(frame)
		}
		return
	}
	if script.EndedByServerIn(frame) {
		if eventlog.On {
			eventlog.ServerOnlyMoved(frame)
		}
		// the hold ended because a server-only state aborted a state the client runs (Rocket Punch's hit, 0xD06 n166 -> n10):
		// the client does not end it in this frame, holds the body through it and takes the server's record of it (no
		// prediction of F, live 20261107-1032 at 32397, 39668, 40134, 45203, 48316), so the tick of F keeps the server-only
		// movement and F+1 is the first frame without it on both sides (TrackMods ends the mods at F+1). INFERRED from that
		// playtest: the client's reader of its pin frame was
		// not found; the reconcile only compares and drops ended mods.
		m.logf("%s: the hold of the body ended in frame %d by a server-only state: the client holds the frame too, its tick keeps the server-only movement",
			p.name, frame)
		return
	}
	mv.Restore(before)
	mv.EndServerOnlyBefore(frame)
	m.logf("%s: the hold of the body ended in frame %d with server-only movement on: the frame's tick runs again without it", p.name, frame)
	mv.Step(command, seconds, m.tick)
	m.keepSteerRate(mv, script)
}

// traceBudget (OW_BUDGET_TRACE=1) logs each command step's adaptive round budget (mover +0x14E4) before and after the step.
var traceBudget = os.Getenv("OW_BUDGET_TRACE") != ""

// shownLag is how many ticks the others' records of an entity trail it (combat.Config.ShownLag): the shown delay for a client's
// own body or the pet it drives (keepShown keeps its records), 0 for anything else (a bot's, a made entity's). 0 too for a viewer with
// no client (a bot, a turret, none): it aims at the body where it is now, not at a record (review of #406).
func (m *Match) shownLag(viewer combat.Combatant, entity uint32) int {
	v, ok := viewer.(*Player)
	if !ok || v == nil || v.bot != nil {
		return 0
	}
	for _, p := range m.players {
		// a body with no kept record of its own yet (a new body before its first command) is shown as it is now
		if n := len(p.shownRing); p.hasBody && p.bot == nil && n > 0 && p.shownRing[n-1].body == entity && p.steeredBody() == entity {
			return m.shownDelay()
		}
	}
	if late := m.lateShown[entity]; late != nil && late.by != v {
		return m.shownDelay() + late.ahead
	}
	return 0
}

// keepLate keeps the record of a pet its player let go of (giveBack), after its step of this tick: the others go on seeing it
// shownDelay late. Shown as it is now from the release on, D.Va's boosting mech hopped 0.77 m ahead at a Self-Destruct.
func (m *Match) keepLate(e *entities.Entity) {
	late := m.lateShown[e.ID]
	if late == nil {
		return
	}
	// The driver's commands may be ahead of the tick: every step is a frame of its own all the same. Behind it by more than shownDelay the
	// others saw each step at once (shownIn): the command that lets go, which runs before the tick counts on, is shown so too, and the
	// set's step of the same tick a tick later.
	frame := max(m.tick-max(m.shownDelay()-1, 0), late.ring[len(late.ring)-1].frame+1)
	late.ring, late.ahead = keptShown(late.ring, shownRecord{frame: frame, body: e.ID, record: m.shownPet(e)}), frame-m.tick
}

// shownDelay is how many frames behind the tick a player's body is shown to the others (bodyscript.EnvShownDelay, shownAt).
func (m *Match) shownDelay() int {
	return bodyscript.ShownDelayFrames(m.deps.Settings.Body.Get(bodyscript.EnvShownDelay, ""), m.CommandLead())
}
