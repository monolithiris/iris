// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"math"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stats"
	"slices"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/vec"
)

// Rocket is a projectile in flight.
type Rocket struct {
	Shooter Combatant
	// Accuracy is whether this projectile can still turn its shooter's counted shot into a hit.
	Accuracy bool
	// Body is the body that fired it, or turned it back. When the player has another body now (a hero change) or is gone, the rocket
	// ends without a hit, and its drawn shot is taken away: one that has no
	// shooter ends with it.
	Body uint32
	// Maker is the body whose graph fired it, the maker of the entity it leaves where it lands: the driven pet's when the
	// controls drive one (Echo's copy), else Body (0: Body).
	Maker    uint32
	Team     int
	Position Vec
	// Direction and Speed are what it had at the gun, or at the body that turned it back: for the shot log and the drawn shot.
	// Velocity is how it moves now, in m/s, gravity taken in.
	Direction Vec
	Speed     float64
	Velocity  Vec
	// Flight is its volley's flight, read when it was fired.
	Flight Flight
	// Left is the seconds it has to live: its lifetime less the time flown.
	Left   float64
	Direct *HitDef
	Blast  *HitDef
	// Shot is its predicted projectile: told when it ends; nil for none.
	Shot *projectiles.Shot
	// Definition is the entity definition its volley names (0: none), whose target tags a deflection's filter tests.
	Definition uint64
	// Leaves is the entity its volley leaves where it lands (projectiles.LandingOf); its definition 0 for none.
	Leaves projectiles.Landing
	// LeavesOn are the landing spec's contact flags (landingContacts): by world-hit category (0 ceiling, 1 wall, 2 floor), then an
	// entity's; left is set once it has left its landing (leave), at a contact or at its end.
	LeavesOn [4]bool
	left     bool
	// LeavesUp is the landing spec's m_orientToHitNormal (m_orientToHitNormal, names_174; null false): the entity it leaves stands on the
	// surface it ended on (its up along the hit normal), else upright (s173).
	LeavesUp bool
	// Burst is what its volley fires when it ends a certain way (burst.go); nil for none.
	Burst *burstBlock
	// Normal is the normal of the wall it hit last, on its side (zero: none yet, or a body): the surface the entity it leaves
	// stands on.
	Normal Vec
	// Filter is the cast filter asset its volley meets the made entities by (castFilter).
	Filter uint64
	// Flown and Path are the seconds and the metres it has flown; Path is what its range is held against. Sticks counts its sticks,
	// which the gravity after a stick asks for.
	Flown, Path float64
	Sticks      int
	// Resting: it lies where it came down until its lifetime is over (fly).
	Resting bool
	// Stuck: it is attached, for Hold seconds more at most. Carrier is the entity it moves with (0: a wall), CarrierOffset its
	// place from that entity's feet.
	Stuck         bool
	Hold          float64
	Carrier       uint32
	CarrierOffset Vec
	// carrierFramed is a Carrier that is a map object (ObjectFrames): CarrierOffset is then the place in its frame, turned with it.
	carrierFramed bool
	// On is the map object the wall hit that ended its flight is on (rocketHit.object; 0: none): what it leaves there rides it.
	On uint32
	// Index and Count are its place in its volley (0 of 1 for a single projectile); Aim is the shooter's aim, Start
	// where it began: what the shot log needs.
	Index, Count int
	Aim, Start   Vec
	// pellets is the shot it left with when that shot fired more than one projectile (shared by them all; its own, made at its
	// first hit, for one): their direct hits and blasts on a body tell one "damage dealt" (heldDealt).
	pellets *pelletShot
	// Random is its random index (the client's projectile +0x74): clientRandomIndex of the volley's seed, the shot's number
	// and Index (the spawner 0xAE43F0 at 0xAE44C0, into the spawn parameters' +0x60, copied at 0xD6E9BB); its wobble draws by it.
	Random uint16
	// near is the nearest it came to each enemy's hit volumes, in metres, by entity (the shot log's).
	near map[uint32]nearest
	// brushed is the enemy it passed closely and did not meet (noteBrush).
	brushed *brush
	// Entity is the server's run of the graphs of its projectile entity (Definition; 0: none); exploded says its end was an
	// explosion, which the entity is told (ProjectileEntities.Ended).
	Entity uint32
	// SpeedScale is the share of its speed it moves at (the client's projectile +0x1B0; 1 unless its entity's projectile
	// speed state says otherwise, speedScale): the step is velocity * dt * SpeedScale (0xD7045F..0xD704AD), the velocity kept.
	SpeedScale float64
	exploded   bool
	// fusedByGraph: its entity was told of its stick and runs its fuse and its end in its own graph (fusedByItsGraph).
	fusedByGraph bool
	// showAtEnd: its entity was kept from the clients during the flight, as no record names it and it has no mover (unseenInFlight); it is shown where the flight ends.
	showAtEnd bool
	// passed are the entities it hit and flew on through (HitDef.Pierce), in order: none of them is met again, as the
	// client's hit list (+0xD0 of the projectile, 0xD79F00) keeps them.
	passed []uint32
	// through are the entities its flight passed through so far (PassArena), whose dealt modifiers its direct hit takes.
	through []uint32
	// explosions is how many times it exploded and flew on (Explosion.Max; the client's count at +0x1D0, 0xD74E30).
	explosions int
	// bounces is how many wall bounces it made (Bounce.Max; the client's count at projectile +0x128).
	bounces int
	// age is the ticks since the tick it was made in (the client's now +0xD8 less its spawn frame +0x48); settled and
	// armed are the settle block's (Flight.Settle): settled once a slow contact settled it (+0xD1), armed the age it arms
	// at (+0x1D4 less the spawn frame).
	age     int
	settled bool
	armed   int
	// idle is set while the projectile has not yet had its first tick: the client's projectile of a shot is made in the
	// frame of the shot and first moves in the next, so the server's holds still for the tick it was made in, after
	// LeSqueed's vm-casc-parser commit 7d5cbda5 (MEASURED there: a rocket that hits the floor under its shooter and a blast
	// that does, four of them, each explode a tick later on the client than a rocket that moved in its first tick did). The
	// client's side, in vm's reading: the projectile component's update (0xD6FC80, called through the thunk 0xB24E20 in slot
	// +144 of the component system's vtable 0x26104F8, whose slot +136 is the creation 0xB22900) moves a projectile by the whole time step
	// it is given from the position its creation left, and does nothing for one whose active byte (+118, set by the creation)
	// is 0. HYPOTHESIS (gap-projectile-flight): a frame's component update has run before the statescript that makes the
	// projectile (the system order is not read).
	idle bool
	// gone is set once a graph moved the rocket's entity away (displaced): the flight moves it no more.
	gone bool
	// removed is set once it is out of flight (remove).
	removed bool
	// framed is set for a projectile of a shooter whose commands fly it (CommandStepper); frame is the shooter's command
	// frame it has been flown up to, target the frame it is owed, ranSince whether a command flew it since the last tick.
	framed   bool
	frame    int
	target   int
	ranSince bool
	// viewBack is how many frames behind each step its shooter's client casts at the other bodies (launchViewBack)
	viewBack float64
}

// CommandStepper is a shooter whose projectiles fly in its own command frames, as its client's predicted ones do: the
// client's projectile update runs once a frame of the owner's, whatever the server's tick is doing (a datagram of two
// commands moves it twice). A projectile of such a shooter has the frame of the commands it was flown up to; a command
// of frame F flies it F - frame steps (a batch of commands is several, a tick's repeat of a frame none), and a tick that
// ran none of its shooter's commands flies it one and counts a frame, so a stalled client's shots go on with the world
// and its next commands do not fly them twice. A hero bot's and a departed player's fly by ticks. After LeSqueed's
// vm-casc-parser commits 8c1ca779, cc46c751 and 8d080080.
type CommandStepper interface {
	StepsByCommands() bool
}

func byCommands(p Combatant) bool {
	s, ok := p.(CommandStepper)
	return ok && s.StepsByCommands()
}

// StepShots flies the projectiles of p up to the command frame its body just ran, at once, right after that command's
// mover step: the client flies its predicted projectile once a frame of its own between the mover's steps (the projectile
// update 0xD6FC80 in vm's reading), so an explosion that lands in a command of a datagram of several pushes the body from
// the frame after that command, not after the datagram's last (MEASURED in vm, session of 2026-10-18: a Concussive Blast
// landing in 13346 of the datagram 13346..13347 pushed the client at 13347; flown after the whole datagram, the server's
// push began at 13348). The projectile the command made holds still, as its client's first moves in the frame after the
// shot's; a tick that ran none of its shooter's commands flies it in the tick's update (Update).
func (c *Combat) StepShots(p Combatant, frame int) {
	rockets := append(c.stepping[:0], c.rockets...) // the ones in flight now, not those their flights make
	c.stepping = nil                                // its own while it flies them
	for _, r := range rockets {
		if r.Shooter == p && r.framed && !r.removed {
			r.ranSince = true
			r.target = max(r.target, min(frame, r.frame+commands.MaxCommands))
			c.flyTo(r)
		}
	}
	clear(rockets)
	c.stepping = rockets[:0]
	c.sendHeldDealt(0)
}

// flyTo flies a framed projectile the steps it is behind its target frame.
func (c *Combat) flyTo(r *Rocket) {
	for r.frame < r.target {
		r.frame++
		c.fly(r)
		if r.removed {
			return
		}
	}
}

// nearest is the closest approach to one body: how far from its surface, and how far along the flight.
type nearest struct {
	gap, along float64
	name       string
}

// ProjectileCarries is a ProjectileEntities that holds a sticking throw's entity back from the clients no record names it to, until it stops.
type ProjectileCarries interface {
	CarryFor(id uint32, slots []int)
	Landed(id uint32, at Vec)
}

// ProjectileRiders is a ProjectileEntities whose entity that stays where its flight ended on a map object (Rocket.On: the payload
// cart) rides that object from then on (entities.Set.Adopt).
type ProjectileRiders interface {
	Ride(id, object uint32)
}

// ObjectFrames is an arena that knows where a map object stands now and how it is turned (x, y, z, w): the frame a projectile
// stuck on it keeps its place in (stick, attached). False for an entity that is no map object.
type ObjectFrames interface {
	ObjectFrame(entity uint32) (origin Vec, rotation [4]float64, ok bool)
}

// ProjectileEntities is the server's run of the graphs of a flown projectile's entity (the client runs them itself on its own
// copy), after LeSqueed's vm-casc-parser commit 9563c797. The match implements it with its made entities.
type ProjectileEntities interface {
	// Make creates the projectile entity. An assigned ID shares the owner's prediction.
	Make(maker uint32, definition uint64, at Vec, leased bool, assignedID uint32) (id uint32, ok bool)
	// RunsGraphs is whether the definition is an entity the world knows with graphs of its own.
	RunsGraphs(definition uint64) bool
	// Move puts it where its projectile now is.
	Move(id uint32, at Vec)
	// Show tells the clients of it from now on: a projectile's entity no client made a copy of (its volley's shots are
	// ShotsOnly records, which carry no projectile entity) that stays when its flight is over.
	Show(id uint32)
	// Ended tells it its projectile ended at a place, with its explosion (exploded) or without; it goes after its graphs
	// have run on that.
	Ended(id uint32, at Vec, exploded bool)
	// Stuck tells it its projectile, of a volley that never explodes, stuck at a place (to the entity parent, 0 for a
	// wall); it stays.
	Stuck(id uint32, at Vec, parent uint32, normal Vec)
}

// ProjectileFlights is what a ProjectileEntities may also answer: being told its projectile's flight is over, every way a
// flight ends by itself (a hit, a stick, range, lifetime, an explosion), after Stuck or with Ended. A stop with no flight end
// (the shooter left, its entity removed) tells it nothing.
type ProjectileFlights interface {
	// direction is the way it flew; zero for one that stuck, which keeps the turn the stick gave it.
	FlightOver(id, parent uint32, direction Vec)
}

// ProjectileSpeeds is what a ProjectileEntities may also answer: the share of its speed a projectile entity moves at now (its
// projectile speed state, nodes.ProjectileSpeed; the client's component +0x3AC, copied into the projectile's +0x1B0 by the
// flight step 0xD6FD02..0xD6FD27).
type ProjectileSpeeds interface {
	SpeedScale(id uint32) float64
}

// ProjectileMovers is what a ProjectileEntities may also answer: whether a projectile's entity has a movement component (component
// 28), so the clients can be told where it goes. A made entity without one stays on every client at the place of its create.
type ProjectileMovers interface {
	Moves(id uint32) bool
}

// ProjectileLives is what a ProjectileEntities may also answer: whether a projectile's entity is still in the game. A graph's
// DestroyEntity (STUStatescriptActionDestroyEntity, scriptedit: "Removes {m_entity} from the game"; Moira's orb 10FF n6) takes the entity out, and
// with it the projectile it is: the flight ends with no explosion and no hit (fly).
type ProjectileLives interface {
	Lives(id uint32) bool
}

// ProjectileComponents is what a ProjectileEntities may also answer: the statescript component a projectile entity runs (nil:
// none), which is told what it does as a source (tellSourceHealed: Moira's orb counts what its aura gave).
type ProjectileComponents interface {
	ComponentOf(id uint32) *runtime.Component
}

// ProjectileDisplaced is a projectile entity world that tells whether a graph moved the entity.
type ProjectileDisplaced interface {
	Displaced(id uint32) bool
}

// speedScale reads the share of its speed the projectile moves at this tick from its entity (1 without one).
func (c *Combat) speedScale(r *Rocket) {
	r.SpeedScale = 1
	if s, ok := c.cfg.Projectile.(ProjectileSpeeds); ok && r.Entity != 0 {
		r.SpeedScale = s.SpeedScale(r.Entity)
	}
}

// displaced tells that a graph put the server's entity of a projectile somewhere else (Symmetra's teleporter took her thrown
// turret): the flight no longer drives the entity (it would put it back on the entrance), it stays where it was put.
func (c *Combat) displaced(r *Rocket) bool {
	if r.Entity == 0 {
		return false
	}
	if r.gone {
		return true
	}
	if d, ok := c.cfg.Projectile.(ProjectileDisplaced); ok && d.Displaced(r.Entity) {
		r.gone = true
	}
	return r.gone
}

// followEntity puts the server's entity of a projectile where it is now.
func (c *Combat) followEntity(r *Rocket) {
	if c.displaced(r) {
		return
	}
	if r.Entity != 0 && c.cfg.Projectile != nil {
		c.cfg.Projectile.Move(r.Entity, r.Position)
	}
}

// endEntity tells the server's entity of a projectile that the projectile ended where it is (ProjectileEntities.Ended).
func (c *Combat) endEntity(r *Rocket) {
	if r.Entity != 0 && c.cfg.Projectile != nil {
		// before Ended: the end may run the entity's graphs at once
		c.keepMadeThrough(r.Entity, r.through)
		if !r.fusedByGraph { // one whose graph runs its fuse ends itself after it (fusedByItsGraph)
			c.cfg.Projectile.Ended(r.Entity, r.Position, r.exploded)
		}
		if r.showAtEnd {
			if l, ok := c.cfg.Projectile.(ProjectileLives); !ok || l.Lives(r.Entity) {
				c.cfg.Projectile.Show(r.Entity) // its graphs' states from the end on (Sigma's 0x18B7, 1EB9: Wait 3, blasts) at the end's place
			}
		}
		r.Entity = 0
	}
}

// flightOver tells the server's entity id of a projectile that its flight is over (ProjectileFlights), with what it stuck to.
func (c *Combat) flightOver(r *Rocket, id uint32) {
	if f, ok := c.cfg.Projectile.(ProjectileFlights); ok && id != 0 {
		direction := r.Direction
		if r.Stuck {
			direction = Vec{}
		}
		f.FlightOver(id, r.Carrier, direction)
	}
}

// entityGone says the server's entity of a projectile was taken out of the game by something other than the flight's end
// (ProjectileLives).
func (c *Combat) entityGone(r *Rocket) bool {
	l, ok := c.cfg.Projectile.(ProjectileLives)
	return r.Entity != 0 && ok && !l.Lives(r.Entity)
}

// end takes the projectile out of flight and ends the server's entity of its volley where it is, with no explosion.
func (c *Combat) end(r *Rocket) {
	r.exploded = false
	c.endEntity(r)
	c.remove(r)
}

// Rockets are the rockets in flight.
func (c *Combat) Rockets() []*Rocket { return c.rockets }

// fly is a projectile's tick as the client's own copy makes it: gravity, then the move, cut where the lifetime or the range ends.
// The first enemy or wall on the way is hit; whether it explodes, there or at the end of its flight, is the explosion block's to
// say for each kind of hit.
func (c *Combat) fly(r *Rocket) {
	defer c.followEntity(r)
	if !r.idle {
		r.age++
	}
	if c.fused(r) {
		return
	}
	switch {
	case r.Shot != nil && (r.Shot.Ended || r.Shot.Orphaned()):
		c.logShot(r, "ended with its drawn shot")
		c.end(r)
		return
	case c.entityGone(r):
		c.logShot(r, "ended: its entity was removed")
		r.Entity = 0 // gone: nothing to tell
		c.stop(r)
		return
	case r.Body != 0 && r.Shooter.Body() != r.Body:
		c.logShot(r, "ended: the shooter has another body")
		c.stop(r)
		return
	case r.Resting:
		c.rest(r)
		return
	case r.Stuck:
		c.attached(r)
		return
	}
	if r.idle { // the tick it was made in: it holds still and its lifetime runs (idle)
		r.idle = false
		r.Left -= Tick
		r.Flown += Tick
		if r.Left <= epsilon {
			c.expire(r)
		}
		return
	}
	c.speedScale(r)
	m := r.plan()
	if m.fraction <= 0 {
		c.expire(r)
		return
	}
	// The step's targets, one list for the deflections and the hits: made again only after something ran that may move or end a
	// body (a deflector's graph, a hit passed through).
	room := targetRoom.Get().(*[]Target)
	all := c.appendTargets((*room)[:0])
	defer func() {
		clear(all) // no body is kept by the room
		*room = all[:0]
		targetRoom.Put(room)
	}()
	best := c.firstHit(r, m, all)
	checkDeflectors := true
	for {
		if checkDeflectors {
			if by := c.projectileDeflector(r, m, best, all); by != nil {
				if c.deflected(r, by) {
					c.logShot(r, "deflected")
					c.eaten(r)
					return
				}
				checkDeflectors = false
				all = c.appendTargets(all[:0]) // turned back (reflect)
				m = r.plan()                   // the deflector sent it on from in front of itself: the tick starts there
				best = c.firstHit(r, m, all)
			}
		}
		if !best.found || !best.body || !r.passesThrough(best) {
			break
		}
		r.through = c.passesOn(r.through, r.Shooter, m.from, m.direction, best.t)
		c.passThrough(r, best, m)
		if r.Flight.bouncesOn(best) {
			c.projectileTravel(r, m, best)
			c.bounceOffBody(r, best, m)
			return
		}
		all = c.appendTargets(all[:0])
		best = c.firstHit(r, m, all)
	}
	c.projectileTravel(r, m, best)
	c.noteNear(r, m, best.found)
	if best.found {
		r.through = c.passesOn(r.through, r.Shooter, m.from, m.direction, best.t)
	} else {
		r.through = c.passesOn(r.through, r.Shooter, m.from, m.direction, m.length)
	}
	r.On = 0 // what it ends on: the map object of this tick's wall hit, nothing in the air or on a body
	if best.found && !best.body {
		r.On = best.object
	}
	if !best.found {
		r.settle(m)
		if m.ends {
			c.expire(r)
		}
		return
	}
	explodes := r.Flight.explodesOn(best)
	how := fmt.Sprintf("wall, category %d (normal y %.2f)", best.category, best.normal[1])
	if best.body {
		r.brushed = nil // it met a body: no near miss when it ends later (stuck, resting)
		how = "hit entity " + hex32(best.enemy.Entity) + volumeNote(best.head)
	} else if explodes || !r.Flight.bouncesOn(best) {
		c.logBrush(r, how)
	}
	point := r.hitAt(m, best.t)
	if explodes {
		point = c.blastPoint(r, m, best, point)
		r.Position = point
	}
	if r.Burst != nil && r.Burst.on(best) { // after the hit's own handling, with the velocity it left (0xD7548F, 0xD7A452)
		defer c.burst(r, point)
	}
	// the server's impact point, beside the client copy's (entxf) in a row: which face the volley's sweep met
	eventlog.Logf("projectile entity=%08X filter=%#x category=%#x at=%.3f,%.3f,%.3f %s", r.Entity, r.Filter, c.sweepCategory(r.Filter), point[0], point[1], point[2], how)
	if !explodes && r.settleOn(best) {
		c.fuse(r, how+", settled late")
		return
	}
	if !explodes && r.Flight.sticksOn(best, r.Sticks) {
		c.stick(r, best, point, how)
		return
	}
	if !explodes && r.Flight.bouncesOn(best) && !best.body {
		// A wall bounce: the velocity the bounce block gives (Bounce.response), then the count (0xD78A82); past Max the
		// projectile finishes there as a hit that does not explode (the finish vcall +0xB0, no explosion vcall).
		r.Velocity = r.Flight.Bounce.response(r.Velocity, best.normal)
		r.bounces++
		if r.bounces <= r.Flight.Bounce.Max {
			c.logShot(r, how+", bounces")
			c.damageOnHit(r, best, point, false)
			r.On = 0
			return
		}
		how += ", bounces used up"
		c.logBrush(r, how)
	} else if !explodes && r.Flight.bouncesOn(best) {
		// A body bounce outside the pierce count is not modelled (gap-projectile-flight): the projectile stops where it hit
		// and waits for its lifetime, so that it still explodes where the volley says it does when that ends.
		c.logShot(r, how+", rests")
		r.Velocity, r.Resting = Vec{}, true
		c.damageOnHit(r, best, point, false)
		return
	}
	if explodes {
		how += ", exploded"
	}
	c.logShot(r, how)
	if r.Shot != nil {
		var struck uint32
		if best.body {
			struck = best.enemy.Entity
		}
		c.projectiles.Landed(r.Shot, point, explodes, struck)
	}
	if !best.body {
		r.Normal = best.normal
	}
	r.exploded = explodes
	if !explodes {
		c.keepStopped(r)
	}
	c.landed(r)
	c.damageOnHit(r, best, point, explodes)
}

func (c *Combat) projectileTravel(r *Rocket, m move, hit rocketHit) {
	if hear := c.cfg.ProjectileTravel; hear != nil {
		to := m.to
		if hit.found {
			to = Along(m.from, m.direction, hit.t)
		}
		hear(r, m.from, to, hit.found)
	}
}

// settleOn is the settle block's contact (0xD73CB0, Flight.Settle): on a hit whose category or entity byte is set, a projectile
// not yet settled whose velocity at the hit is at most the block's Slow settles and arms at its fuse age, or at this hit's when
// that is past; it reports whether it then finishes here at once (a late settle with Delay <= 0).
func (r *Rocket) settleOn(hit rocketHit) bool {
	s := r.Flight.Settle
	if s == nil || r.settled || (hit.body && !s.Entity) || (!hit.body && !s.World[hit.category]) {
		return false
	}
	if vec.Dot(r.Velocity, r.Velocity) > s.Slow*s.Slow {
		return false
	}
	r.settled = true
	fuse := s.fuseTicks()
	if fuse >= r.age {
		r.armed = fuse
		return false
	}
	r.armed = r.age
	return s.Delay <= 0
}

// fused ends a settled projectile once its armed age plus the block's Delay has passed, with its explosion. HYPOTHESIS: the
// reader of the armed frame (+0x1D4) is not found (no other access in a rizin scan of 0xD40000..0xDB0000); taking it as the
// frame Delay counts from is the reading under which 0xD73CB0's own "late and Delay <= 0 -> finish now" is the zero case.
func (c *Combat) fused(r *Rocket) bool {
	s := r.Flight.Settle
	if !r.settled || s == nil || float64(r.age-r.armed)*Tick < s.Delay-epsilon {
		return false
	}
	c.fuse(r, "settled, fuse")
	return true
}

// fuse finishes a projectile where it is (0xD73CB0's end: 0x18262E0, +0xD4 = 1, the finish vcall +0xB0), exploding as an
// expiry does (Explosion.Expiry). HYPOTHESIS: the finish vcall +0xB0 is the end Projectile_Expire 0xD74EC0 closes with after
// its explosion vcall +0x80, which 0xD73CB0 does not call; the expiry flag stands in for whatever explodes it (all 4 real
// blocks' volleys have an explosion block).
func (c *Combat) fuse(r *Rocket, how string) {
	explodes := r.Flight.Explosion != nil && r.Flight.Explosion.Expiry
	if explodes {
		how += ", exploded"
	}
	c.logShot(r, how)
	if r.Shot != nil {
		c.projectiles.Landed(r.Shot, r.Position, explodes, 0)
	}
	r.exploded = explodes
	c.landed(r)
	if explodes && c.blast(r, r.Position, Target{}) {
		r.countHit()
	}
}

// passesThrough reports whether the projectile flies on through the body it hits: it neither explodes nor sticks there, and
// the entities it has hit, this one counted, are not more than its impact's pierce count (HitDef.Pierce, the client's
// 0xD7A3AC..0xD7A3DD) and the entity's answer to its cast lets a pierce through (Target.EndsPierce), or its bounce block has the
// entity byte: CODE, 0xD79F99..0xD79FDE runs the entity bounce 0xD77B80 when
// the bounce record (spawn record +0x88) has it (+0x27) and then skips the finish whatever the count (bounceOffBody).
func (r *Rocket) passesThrough(hit rocketHit) bool {
	if r.Direct == nil || ((len(r.passed)+1 > r.Direct.Pierce || hit.enemy.EndsPierce) && !r.Flight.bouncesOn(hit)) {
		return false
	}
	if r.Flight.sticksOn(hit, r.Sticks) {
		return false
	}
	return !r.Flight.explodesOn(hit) || r.explosions+1 <= r.Flight.Explosion.Max
}

// bounceOffBody is the entity bounce the client's entity hit runs (0xD79F00 at 0xD79FD9 -> 0xD77B80): the same response as a wall's with the hit's normal,
// then the count: past Max the end calls run (0xD78A82: vcall +0xB8, finish +0xB0, no explosion). The body stays on the hit list (+0xD0, r.passed), so it is
// not met again on the way out. Before this the server kept the velocity, so a thrown device flew on through a body where every client's copy turned.
// The record bytes +0x2C and +0x2D, which change the count for an entity (0xD78A72), are null in the 15 volleys with the entity byte.
func (c *Combat) bounceOffBody(r *Rocket, hit rocketHit, m move) {
	point := r.hitAt(m, hit.t) // as a wall bounce: from the contact, not from where the tick began
	grow := 0.0
	if hit.grown {
		grow = r.radius()
	}
	normal, ok := hit.pose.faceMet(m.from, m.direction, hit.t, grow)
	if !ok {
		normal = hit.enemy.SurfaceNormal(point)
	}
	r.Velocity = r.Flight.Bounce.response(r.Velocity, normal)
	r.bounces++
	if r.bounces <= r.Flight.Bounce.Max {
		c.logShot(r, "hit entity "+hex32(hit.enemy.Entity)+", bounces")
		return
	}
	c.logShot(r, "hit entity "+hex32(hit.enemy.Entity)+", bounces used up")
	if r.Shot != nil {
		c.projectiles.Landed(r.Shot, point, false, hit.enemy.Entity)
	}
	c.keepStopped(r)
	c.landed(r)
}

// passThrough deals a hit the projectile flies on through and keeps the entity off its later hits; the flight goes on
// from where it was in the same step.
func (c *Combat) passThrough(r *Rocket, hit rocketHit, m move) {
	r.passed = append(r.passed, hit.enemy.Entity)
	r.brushed = nil // it met a body: no near miss
	c.logShot(r, "hit entity "+hex32(hit.enemy.Entity)+volumeNote(hit.head)+", passes through")
	point := place32(Along(m.from, m.direction, hit.t))
	c.damageOnHit(r, hit, point, false)
	if r.Flight.explodesOn(hit) {
		r.explosions++
		if c.blast(r, point, hit.enemy) {
			r.countHit()
		}
	}
	if r.Burst != nil && r.Burst.on(hit) { // the entity hit 0xD79F00 bursts whether or not it finishes (0xD7A437)
		c.burst(r, point)
	}
}

// explodesOn is the explosion block's flag for the hit, an entity's or that of the wall's category; no block is no explosion.
func (f Flight) explodesOn(hit rocketHit) bool {
	block := f.Explosion
	return block != nil && hit.flagged(block.Entity, block.World)
}

// bouncesOn is the same for the bounce block.
func (f Flight) bouncesOn(hit rocketHit) bool {
	block := f.Bounce
	return block != nil && hit.flagged(block.Entity, block.World)
}

// flagged is the one of a block's flags that is about the hit.
func (hit rocketHit) flagged(entity bool, world [3]bool) bool {
	if hit.body {
		return entity
	}
	return world[hit.category]
}

// countHit makes the rocket's shot a hit for the shooter's weapon accuracy, when its volley counts for it. Each projectile is
// a shot of its own, counted when it was fired (shots.go launch, burst.go), so a volley of several (Doomfist's Hand Cannon,
// Genji's shuriken) counts as many shots and a hit for each one that lands.
func (r *Rocket) countHit() {
	if r.Accuracy && r.Body == r.Shooter.Body() {
		r.Accuracy = false
		r.Shooter.Stats().Hit()
	}
}

// damageOnHit deals a hit's damage, which is one hit for the shooter's accuracy however many bodies it reached.
func (c *Combat) damageOnHit(r *Rocket, best rocketHit, point Vec, explodes bool) {
	if c.rocketDamage(r, best, point, explodes) {
		r.countHit()
		if sideOf(r.Shooter) == "client" {
			c.Agreement.VolleyHits++
		}
	}
}

// expire ends a projectile whose lifetime or range ran out: it explodes where it is when its explosion block says so
// (Projectile_Expire, RVA 0xD74EC0).
func (c *Combat) expire(r *Rocket) {
	c.logBrush(r, "at the end of its flight")
	explodes := r.Flight.Explosion != nil && r.Flight.Explosion.Expiry
	if explodes {
		c.logShot(r, "expired, exploded")
	} else {
		c.logShot(r, "expired")
	}
	if r.Flight.Explosion == nil && r.Entity != 0 && c.cfg.Projectile != nil && c.cfg.Projectile.RunsGraphs(r.Definition) && c.answersItsStop(r.Definition) {
		// A volley with no explosion block never detonates, so its expiry is the stop its entity's graphs wait for, as its
		// stick is (stick): message detonated with no parent, and the entity stays where it stopped for its graphs to end it.
		// CODE: Projectile_Expire 0xD74EC0 calls the projectile system's +0x98 at every expiry (0xD75085..0xD75096, before the
		// optional explosion block's 0xD79250 and the finish +0xB0), as the attach calls +0x88 (0xD7913B). DATA: Orisa's Halt!
		// orb 0x0CCC has no way into its pull but messages 0x3F (the re-press) and detonated 0x5D4 (n0, n24), its volley
		// 0x0CCB n8 has no explosion block, a stick block and range 100 (m_projectileRange), and the stock orb pulls where its
		// flight ends. HYPOTHESIS that +0x98 is the server's detonated: refuted by an expired orb that does not pull in a run.
		c.cfg.Projectile.Stuck(r.Entity, r.Position, 0, Vec{}) // no surface: its turn stays
		c.keepStopped(r)
	}
	if r.Shot != nil {
		c.projectiles.Expired(r.Shot, r.Position)
	}
	r.exploded = explodes
	if r.Burst != nil && r.Burst.Expiry { // 0xD750AD: after the explosion block's, before the finish; it reads the velocity the finish clears
		c.burst(r, r.Position)
	}
	c.landed(r)
	if explodes && c.blast(r, r.Position, Target{}) {
		r.countHit()
	}
}

// ProjectileStops is what a ProjectileEntities may also answer: whether the definition's graphs take a flight's stop (detonated or flight ended).
type ProjectileStops interface {
	AnswersStop(definition uint64) bool
}

// ProjectileWaits is what a ProjectileEntities may also answer: the definition's graphs start nothing before a message and take the stop
// (waitsForItsStop).
type ProjectileWaits interface {
	WaitsForStop(definition uint64) bool
}

// answersItsStop says an expired flight's entity stays for its graphs to end: only graphs that take the stop can answer it. Moira's orbs (0x10FF,
// 0x1100) take neither message and end only by their spent count, and a pet has no life bound (entities: IsPet), so kept they stood for good where
// the flight ended, their aura hurting all in reach, after every client's flight had finished at its lifetime (0xD74EC0's finish +0xB0).
func (c *Combat) answersItsStop(definition uint64) bool {
	if s, ok := c.cfg.Projectile.(ProjectileStops); ok {
		return s.AnswersStop(definition)
	}
	return true
}

// rest is a tick of a projectile that lies where it came down (Resting, fly).
func (c *Combat) rest(r *Rocket) {
	r.Left -= Tick
	r.Flown += Tick
	if r.Left <= epsilon || math.IsInf(r.Left, 1) { // one with no lifetime has none to wait for (the gap path above)
		c.expire(r)
	}
}

// AimPoint is where a line from a shooter first meets an enemy's body or a wall within reach, its end when nothing is in
// the way: what a training bot's guns converge on.
func (c *Combat) AimPoint(shooter Combatant, from, direction Vec, reach float64) Vec {
	best := reach
	for _, target := range c.enemies(shooter) {
		if t, _, ok := target.Trace(from, direction, best); ok && t < best {
			best = t
		}
	}
	if wall, ok := RayWorld(c.cfg.Arena.Collision(), from, direction, best); ok && wall < best {
		best = wall
	}
	return Along(from, direction, best)
}

// rocketHit is what a projectile meets first in a tick: at t along its step, an enemy's body (head: its head volume)
// or a wall.
type rocketHit struct {
	t     float64
	enemy Target
	// pose is the body as the step cast at it (shownTo): where a projectile that sticks takes its place on the body from
	pose  Target
	body  bool // a body, else a wall
	ally  bool // the body is one of the shooter's allies (meetable), which takes the hit's aura alone
	head  bool
	crit  float64 // the head's crit table (Target.traceCrit)
	found bool
	grown bool // taken by the radius cast, the thin ray missing it (blastPoint)
	prop  bool // a made rigid body (PropLander), met as a wall
	// normal and category are a wall's alone: its triangle's normal, on the side the projectile came from, and what Flight.Category
	// makes of the normal's y.
	normal   Vec
	category int
	// object is the map object whose face the wall hit is on (0: the map's own face): a moving one (the payload cart) carries what
	// lands or sticks on it (Rocket.On).
	object uint32
}

// radius is the projectile's own radius, which its sweep meets bodies with.
func (r *Rocket) radius() float64 {
	switch {
	case r.Direct == nil:
		return 0
	case r.Direct.Reach.Enemies:
		return max(r.Direct.Radius, r.Direct.ImpactRadius)
	}
	return r.Direct.Radius
}

// firstHit is the nearest body it meets (meetable, out of all, the step's targets) or wall within the projectile's step (a segment:
// gravity bends the flight, but not within a tick).
func (c *Combat) firstHit(r *Rocket, m move, all []Target) rocketHit {
	var best rocketHit
	grow := r.radius()
	if m.length <= epsilon {
		return best
	}
	allies := projectileMeetsAllies(r.Direct)
	met := c.metRoom[:0]
	c.metRoom = nil // its own while it casts
	bodies := append(c.meetableMade(c.meetable(met, all, r.Shooter, r.Direct, allies), r.Shooter, r.Direct, allies, r.Filter), c.bouncesOffEnemies(r, all)...)
	bodies = slices.DeleteFunc(bodies, func(found meetBody) bool {
		return slices.Contains(r.passed, found.Entity) || (r.Entity != 0 && found.Entity == r.Entity) || r.passesCharacter(found.Target) ||
			(!found.ally && r.Direct != nil && r.Direct.Contact.PassesEnemies) // the sweep's query leaves the enemies out (Contact)
	})
	// Each body as the step casts at it (shownTo), once for both casts, and how far its feet are from the step: a body whose
	// reach (Target.reach) the step passes beyond is met by neither cast.
	shown := c.shown[:0]
	c.shown = nil                  // its own while it casts
	gaps := make([]float64, 0, 16) // on the stack for up to 16 bodies
	end := Along(m.from, m.direction, m.length)
	for _, found := range bodies {
		s := c.shownTo(r, found.Target)
		shown = append(shown, s)
		gaps = append(gaps, SegmentDistance(s.Feet, m.from, end)-s.reach())
	}
	defer func() {
		clear(shown)
		clear(bodies)
		c.shown, c.metRoom = shown[:0], bodies[:0]
	}()
	take := func(found meetBody, pose Target, t float64, head bool, crit float64) {
		best.t, best.enemy, best.pose, best.body, best.head, best.crit, best.found = t, found.Target, pose, true, head, crit, true
		best.ally = found.ally
	}
	// The thin ray first, walls and bodies alike: CODE, the sweep 0xD75500 casts with no radius (0xD75F7C), then with each radius of the impact record (0xD762CD, 0xD76469)
	// and takes such a hit only if its distance plus that radius is less than the best's (0xD76343..0xD76359, 0xD764E6..0xD764FC). A projectile flying straight into a body
	// therefore stops on the body's surface and not a radius ahead of it, and the radius only catches what the ray misses. CLIENT (run 20261103-011734, entxf of the flights):
	// Mine (radius 0.2) stops 0.53 m from Roadhog's axis at chest height, Steel Trap (0.3) 0.48 m, on his 0.6 belly; grown they stopped at 0.90 and 0.98.
	for i, found := range bodies {
		if gaps[i] > reachSlack {
			continue
		}
		if t, head, crit, _, ok := shown[i].traceCrit(m.from, m.direction, m.length, 0); ok && (!best.found || t < best.t) {
			take(found, shown[i], t, head, crit)
		}
	}
	if wall, normal, object, ok := rayWorldHitOn(c.cfg.Arena.Collision(), m.from, m.direction, m.length, c.sweepCategory(r.Filter)); ok && (!best.found || wall < best.t) {
		best.t, best.enemy, best.body, best.found = wall, Target{}, false, true
		best.normal, best.category, best.object = normal, r.Flight.Category(normal[1]), object
	}
	if lander, ok := c.cfg.Arena.(PropLander); ok {
		// a made rigid body meets the projectile as a wall does: it lands on the body, which takes its push (rocketDamage)
		if at, normal, hit := lander.LandAlong(m.from, m.direction, m.length); hit && (!best.found || at < best.t) {
			best = rocketHit{t: at, found: true, prop: true, normal: normal, category: r.Flight.Category(normal[1])}
		}
	}
	if grow > 0 {
		// the radius cast answers its nearest hit, which is then held against the thin ray's best: a grown hit is not
		// measured against another grown hit plus the radius (a barrier's volume 0.21 m ahead lost to its holder's arm at 0.47)
		var near meetBody
		var nearPose Target
		nearT, nearHead, nearCrit, met := 0.0, false, 0.0, false
		for i, found := range bodies {
			if gaps[i] > grow+reachSlack {
				continue
			}
			if t, head, crit, _, ok := shown[i].traceCrit(m.from, m.direction, m.length, grow); ok && (!met || t < nearT) {
				near, nearPose, nearT, nearHead, nearCrit, met = found, shown[i], t, head, crit, true
			}
		}
		if met && (!best.found || nearT+grow < best.t) {
			take(near, nearPose, nearT, nearHead, nearCrit)
			best.grown = true
		}
	}
	if !best.body {
		reach := m.length
		if best.found {
			reach = best.t // a body behind the wall it met was not passed
		}
		for i, found := range bodies {
			if !found.ally {
				c.noteBrush(r, m, reach, found.Target, shown[i], gaps[i], grow, "")
			}
		}
		c.notePhased(r, m, reach, all, grow)
	}
	return best
}

// blastPoint is where a projectile that explodes on hit explodes: at hit for a thin-ray hit or a wall, and for a body met only
// by the radius cast, where the thin ray from that contact meets the body within one more step. LIVE 2026-11-14 (knockprobe on
// 0xD6DC70, hitprobe on 0xD79F00): Zarya's alt fire met a bot grown at x 10.030 and burst at the thin hit 9.779, Soldier's Helix
// grown at 9.983 and burst at 9.698; the server burst at the grown contact, and its self push differed (move_mismatch +0x94).
// The burst point fed into knock.go's velocity gives the client's push to 1e-3 (INFERRED: the client stops on the grown contact
// and bursts on its next step's thin hit; the frame came out the same in these runs).
// shortcut: the thin ray is tested against the grown hit's body only, and a ray that misses it keeps the grown contact; cast it
// at everything the next step meets when a burst is seen elsewhere.
func (c *Combat) blastPoint(r *Rocket, m move, hit rocketHit, at Vec) Vec {
	if !hit.grown || !hit.body {
		return at
	}
	if d, _, ok := c.shownTo(r, hit.enemy).TraceGrown(at, m.direction, m.length, 0); ok {
		return place32(Along(at, m.direction, d))
	}
	return at
}

// shownTo is the body t as a step of the projectile r casts at it: as the shooter's client has it for the frame the step starts from
// (r.frame counted it already), the frame's time less the launch's view delay (launchViewBack, 0xDAF32F). What it hits is the body as it
// is now. A projectile with no view delay (a bot's, a departed player's, one no client predicts) meets it where it stands.
// CODE: the client's projectile sweep 0xD75500 casts in a rewind context: 0xD8E540 (at 0xD75704) fills its time record and 0xDA9BA0
// (at 0xD75717) opens it (record at +0xD820), and the cast 0xBEEEB0 takes it. Each candidate the cast meets goes through 0xBED870,
// which calls 0xDABF10 (at 0xBEDC1F) before the narrow test 0xBF1EC0 (at 0xBEDFE5); 0xDABF10 poses an entity with a movement
// component (28 or 98) at the context's time from the records the client received (0xDAC610, 0xDABBF0, 0xDAE900). LIVE 20261107-1032
// (Hanzo on moving bots): 7 of 20 arrows the stock client stuck in a body (entpos parent = the body) dealt no damage, the shooter in
// agreement (no move rows).
func (c *Combat) shownTo(r *Rocket, t Target) Target {
	if r.viewBack <= 0 {
		return t
	}
	return c.seenBy(r.Shooter, t, float64(r.frame-1)-r.viewBack)
}

// rocketSight is the frame of a projectile's blast sight test (blastObstruction for bodies, madeSight for made entities in madeSplash):
// its blockers and each target as the test takes it, in the frame its last step met the world in (shownTo). The blast point is where that step met the world as the shooter's client
// had it, so the made entities that stop it (blastBlockers) and the bodies and made entities it reaches are taken there too, each with the others.
// Taken where they stand now, an enemy's barrier carried forward over the view delay stood between the shooter and the point, and
// the blast reached its holder behind it (a Reinhardt walking his barrier into Pharah's rockets took their splash); with the barrier
// rewound and its holder not, a holder close behind a barrier walked forward at a long view delay stood past it, level with the
// point (Brigitte at 200 ms took 200). Only the sight: how far a body is (the splash, the push's reach) stays its present gap. The
// shooter's own body is not rewound (its client has it where it is). A stuck projectile rides its carrier as it is now, so its
// blockers and bodies stay where they stand.
// shortcut: a stuck projectile let go (detach) bursts in the rewound frame, as detach clears Stuck first; give it the frame of now if
// a let-go burst is seen to pass a moving barrier.
func (c *Combat) rocketSight(r *Rocket) ([]Target, func(Target) Target) {
	if r.Stuck {
		return c.blastBlockers(r.Shooter), func(t Target) Target { return t }
	}
	blockers := c.blastBlockers(r.Shooter)
	for i, m := range blockers {
		blockers[i] = c.shownTo(r, m)
	}
	return blockers, func(t Target) Target {
		if sameShooter(t, r.Shooter) {
			return t
		}
		return c.shownTo(r, t)
	}
}

// rocketDamage deals the direct hit and, when it explodes, the blast. It reports whether either reached anybody: the two are one
// hit for the accuracy.
func (c *Combat) rocketDamage(r *Rocket, best rocketHit, point Vec, explodes bool) bool {
	hit := false
	if r.pellets == nil {
		r.pellets = &pelletShot{} // its direct hit and its blast on one body tell one "damage dealt" (tellDealt)
	}
	c.dealing = r.pellets
	defer func() { c.dealing = nil }()
	// props: the direct hit on one it landed on (the blast around it is blast's, as for every explosion). A body it landed on
	// (PropLander) takes one push: the blast's when the projectile explodes with a physics strength (its PropBlast, which
	// pushes the body it ends on as every body in its reach), else the impact's
	if !best.body {
		blasts := best.prop && explodes && r.Blast != nil && r.Blast.Props.Strength != 0
		breakImpactProps(c.breaker(), r.Position, r.Direction, best.t+0.05, r.Direct, !blasts)
	}
	// an impact the body takes only at a critical region strikes no one (onlyCriticalsCode): no amount, aura or push on it; a
	// blast still goes off
	struck := best.body && (best.ally || !c.strikesNoOne(best.enemy, best.head, best.crit))
	if struck && best.ally && r.Direct != nil {
		// an ally the projectile met by its contact bytes takes the hit only where the impact reaches allies
		if r.Direct.Reach.Allies {
			c.reachAlly(r.Shooter, best.enemy, allyAmount(r.Direct, r.Direct.Amount), r.directPackage())
			hit = meetsAlly(r.Direct)
		}
	} else if struck && r.Direct != nil && r.Direct.Reach.Enemies && r.Direct.Unchanged.Enemies {
		c.strikeUnchanged(r.Shooter, best.enemy, r.directPackage())
		c.knockDirect(r.Shooter, best.enemy, r.Direct, r.directPackage(), r.Entity, &point)
		hit = r.Direct.Aura != 0
	} else if struck && r.Direct != nil && r.Direct.Reach.Enemies && r.Direct.Amount > 0 {
		// a direct hit at the head is critical, as for a bullet
		multiplier := r.Direct.Critical(best.crit)
		critical := multiplier > 1 && best.head
		amount := r.Direct.Amount * r.Direct.Scale(r.Path+best.t)
		if critical {
			amount *= multiplier
		}
		pkg := r.directPackage()
		region := best.enemy.RegionAt(r.Position, r.Direction, best.t+regionSlack, r.Direct.Radius)
		if region != 0 {
			pkg.Struck = []uint64{region}
		}
		c.damage(r.Shooter, best.enemy, amount, critical, pkg, c.tick, false)
		c.partHurt(r.Shooter, best.enemy, region, amount, pkg.Tags)
		c.knockDirect(r.Shooter, best.enemy, r.Direct, pkg, r.Entity, &point)
		hit = true
	}
	if explodes && c.blast(r, point, best.enemy) {
		hit = true
	}
	return hit
}

// blast deals the explosion's damage around a point to the bodies in its rings that its relation bytes reach (Reach) and that
// it sees (blastObstruction), to the barriers in their way, and to the props that break within its last ring, wherever the
// projectile explodes (a hit, its expiry, a detach): an enemy that is not phased takes its amount by their scalar, an ally
// the package's aura alone (reachAlly) when it is not phased or the explosion reaches phased allies (HitDef.PhasedAllies), the shooter its share of it (OwnShareOr, the table's default where the explosion
// names none), after the others' hits; true when it hurt an enemy. After LeSqueed's vm-casc-parser commits f62fc71a,
// f5b22fd8, a293810a (the shooter's share) and a2142871 (the damage's sight test), combat/sticky.go blastDamage.
func (c *Combat) blast(r *Rocket, point Vec, impact Target) bool {
	blast := r.Blast
	blockers, view := c.rocketSight(r)
	obstruction := func(t Target) (blastBlock, bool) { return c.blastObstruction(point, view(t), blockers) }
	c.knockAround(r, point, func(t Target) bool {
		_, blocked := obstruction(t)
		return !blocked
	})
	breakBlastProps(c.breaker(), point, blast) // the physics blast, whatever the damage
	breakScriptedProps(c.breaker(), point, blast)
	if blast == nil || blast.Amount <= 0 {
		return false
	}
	hit := false
	pkg := r.blastPackage()
	var own []Target // the shooter's share goes after the others' hits
	var blocked blastBlocks
	var impactHolder uint32
	if blast.Reach.Enemies && !blast.Unchanged.Enemies && impact.Hull != nil && c.isMadeBarrier(impact.Entity) && !c.allied(r.Shooter, impact) {
		// The impact and explosion carry separate damage. The nearest contact charges the blast once.
		blocked.add(blastBlock{target: impact})
		if c.invincibleUnder(impact.Holder, impact.Keeper) {
			impactHolder = impact.Holder
		}
	}
	for t := range c.eachTarget() {
		if c.vitalsOf(t).Dead() {
			continue
		}
		self, ally := sameShooter(t, r.Shooter), false
		if !self {
			ally = c.allied(r.Shooter, t)
		}
		switch {
		case self && !blast.Reach.Self, ally && (!blast.Reach.Allies || c.phased(t) && !blast.PhasedAllies),
			!self && !ally && !blast.Reach.Enemies:
			continue
		}
		scalar := blast.Splash(t.Gap(point))
		if scalar <= 0 {
			continue
		}
		if !self && !ally && c.phased(t) {
			if _, hit := obstruction(t); !hit {
				c.noteRefused(r.Shooter, t, blast.Amount*scalar, refusedPhased)
			}
			continue
		}
		if stop, hit := obstruction(t); hit {
			if !self && !ally && !blast.Unchanged.Enemies {
				blocked.add(stop)
			}
			continue
		}
		switch {
		case self:
			own = append(own, t)
		case ally:
			c.reachAlly(r.Shooter, t, allyAmount(blast, blast.Amount*scalar), pkg)
		case blast.Unchanged.Enemies:
			c.strikeUnchanged(r.Shooter, t, pkg)
		case t.Entity == impactHolder && c.refuses(pkg, t.Entity):
			// The blast is already on the barrier hit by the projectile.
		default:
			blocked.noteHolder(c, r.Shooter, pkg, t)
			c.damage(r.Shooter, t, blast.Amount*scalar, false, pkg, c.tick, false)
			hit = true
		}
	}
	if blast.Reach.Enemies && !blast.Unchanged.Enemies {
		c.madeSplash(&blocked, r.Shooter, r.Filter, point, func(distance float64) bool { return blast.Splash(distance) > 0 },
			blockers, view)
	}
	hit = blocked.damage(c, r.Shooter, pkg, func(distance float64) float64 { return blast.Amount * blast.Splash(distance) }) > 0 || hit
	if share := blast.OwnShareOr(c.ownShareDefault()); share > 0 {
		for _, t := range own {
			c.damage(r.Shooter, t, blast.Amount*blast.Splash(t.Gap(point))*share, false, pkg, c.tick, false)
		}
	}
	return hit
}

// ownShareDefault is the share of an explosion's damage its shooter takes when the explosion names none (expr.Names
// Volley().OwnShare, the table's combat.own_share_default); 0 with no tables, where nothing is read.
func (c *Combat) ownShareDefault() float64 {
	if c.cfg.Names == nil {
		return 0
	}
	return c.cfg.Names.Volley().OwnShare
}

// Deflector is a player whose body may have projectiles turned away (a shield or a deflection ability).
type Deflector interface {
	// Deflects reports whether a projectile of the given entity definition (0: none) that flies from one point to the other
	// meets it (the deflection's filter tests the definition's target tags), and the share of the segment (0 to 1) where.
	Deflects(from, to Vec, projectile uint64) (float64, bool)
}

// DeflectNotifier is a deflector whose statescript is told of each projectile it took (the graph reacts to it).
type DeflectNotifier interface {
	DeflectedShot(amount float64, instigator uint32)
}

// Reflector is a deflector that sends what it deflects back along its aim; the other deflectors take it away. Whether a
// deflection reflects is its state's data (no destroy flag: nodes.DeflectBox.Reflects).
type Reflector interface {
	// ReflectAim is the direction a deflected projectile leaves in, false when this deflector only removes them.
	ReflectAim() (Vec, bool)
}

// projectileDeflector chooses the nearest box up to the first contact (stock 0xD7727D). The enemies are taken out of all, the
// step's targets. The registry replaces an equal-distance choice (0xD7BCA0). A box stands where the step meets its body (shownTo): the
// sweep 0xD75500 asks the registry in the rewind scope it casts at the bodies in, as for a hitscan ray (deflectionOn). Whether the
// deflection is on, and its turn, are the present ones.
func (c *Combat) projectileDeflector(r *Rocket, m move, hit rocketHit, all []Target) Combatant {
	limit := 1.0
	if hit.found {
		limit = hit.t / m.length
	}
	var nearest Combatant
	room := targetRoom.Get().(*[]Target)
	enemies := c.enemiesIn((*room)[:0], all, r.Shooter)
	for _, target := range enemies {
		if d, ok := target.Player.(Deflector); ok {
			from, to := m.from, m.to
			if r.viewBack > 0 {
				if shift, shifted := c.SeenShift(r.Shooter, steeredEntity(target.Player), float64(r.frame-1)-r.viewBack); shifted {
					from, to = vec.Sub(from, shift), vec.Sub(to, shift)
				}
			}
			if at, took := d.Deflects(from, to, r.Definition); took && at <= limit {
				nearest, limit = target.Player, at
			}
		}
	}
	clear(enemies)
	*room = enemies[:0]
	targetRoom.Put(room)
	return nearest
}

// deflected tells the selected deflector and reports whether it absorbed the projectile.
func (c *Combat) deflected(r *Rocket, by Combatant) bool {
	if r.Direct != nil {
		c.noteDeflected(by, r.Direct.Amount, r.Shooter)
	}
	if rf, ok := by.(Reflector); ok {
		if aim, ok := rf.ReflectAim(); ok {
			c.reflect(r, by, aim)
			return false
		}
	}
	return true
}

// reflect makes the projectile the deflector's: it goes on from just in front of them along their aim, with the rest of
// its life. The shooter's predicted shot, on the clients that saw it, ends where it was turned. Its hits then carry the
// deflected tag (guidname.IdentifierDeflectedTag), which Their Own Worst Enemy (0x3A3 n112) looks for in the kill's tags.
func (c *Combat) reflect(r *Rocket, by Combatant, aim Vec) {
	r.Direct, r.Blast = deflectedHit(r.Direct), deflectedHit(r.Blast)
	eye := c.EyeOf(by)
	r.Shooter, r.Body, r.Maker, r.Team = by, by.Body(), steeredEntity(by), by.Team()
	r.Accuracy = false // the deflector did not fire this shot
	r.brushed = nil    // whom the old shooter's flight passed is no near miss of the new one
	r.viewBack = 0     // the view delay was the old shooter's. HYPOTHESIS: no client predicts the turned flight (the client's turn is not read)
	r.Direction = aim
	r.Velocity = Vec{aim[0] * r.Speed, aim[1] * r.Speed, aim[2] * r.Speed}
	r.Position = Along(eye, aim, reflectedAhead)
	if r.Shot != nil { // the clients that see the shot see it turn: the same entity gets the new position and velocity
		c.projectiles.Turn(r.Shot, r.Position, r.Velocity, c.tick)
	}
}

// deflectedHit is a copy of a hit definition (nil: none) whose package carries the deflected tag once. The volley's other
// projectiles share the definition, so it is not changed in place.
func deflectedHit(h *HitDef) *HitDef {
	if h == nil || slices.Contains(h.Tags, guidname.IdentifierDeflectedTag) {
		return h
	}
	d := *h
	d.Tags = append(slices.Clip(h.Tags), guidname.IdentifierDeflectedTag)
	return &d
}

// reflectedAhead is the metres in front of the deflector's eye a reflected projectile starts at (past the deflection's boxes).
const reflectedAhead = 1.2

// landed: the projectile ended (hit, range, lifetime): the predicted one's release follows.
func (c *Combat) landed(r *Rocket) {
	id := r.Entity
	c.endEntity(r)
	c.flightOver(r, id)
	c.remove(r)
	if r.Shot != nil {
		c.projectiles.Flown(r.Shot, r.Flown)
	}
	c.leave(r)
}

// leave makes the entity the projectile's volley leaves (its landing spec) where the projectile ended: landed (hit, range,
// lifetime) or stopped where it stuck (a stick block with fuse 0, stick). Only the first projectile of a volley leaves it, and
// the Biotic Field's entity is the projectiles' own.
func (c *Combat) leave(r *Rocket) {
	if r.left {
		return // left at its contact already (stick)
	}
	r.left = true
	normal := r.Normal
	if !r.LeavesUp {
		normal = Vec{} // the spec does not orient its entity to the hit normal: it stands upright (s173)
	}
	if r.Leaves.Definition == guidname.EntityField && r.Index == 0 && r.Shot != nil {
		c.projectiles.FieldLanded(r.Shot, r.Position, normal, c.tick) // the projectiles open it there (s162)
	}
	if leaves := r.Leaves; leaves.Definition != 0 && leaves.Definition != guidname.EntityField && r.Index == 0 && c.cfg.Landing != nil {
		maker := r.Maker
		if maker == 0 {
			maker = r.Body
		}
		c.cfg.Landing(maker, leaves, r.Position, r.Direction, normal, r.On)
	}
}

// eaten ends a projectile a deflection took (Defense Matrix): it is gone where it was taken, with no landing. Not landed: its
// leave made the volley's landing entity there (Graviton Surge's field 0x3E2 opened at the matrix) and its flight end told the
// projectile's own graph that it had landed, so an eaten ultimate still acted (s116, the user's report: the kill feed showed the
// eat). The drawn shot ends at once with no release (stop). The deflector's graph has had its event
// (noteDeflected). HYPOTHESIS: the client's deflector registry (the sweep's call at 0xD77288) destroys the taken projectile's
// entity, which runs no impact; refuted by a stock eaten Graviton Surge that still opens its field.
func (c *Combat) eaten(r *Rocket) {
	c.stop(r)
}

// remove takes the projectile out of flight.
func (c *Combat) remove(r *Rocket) {
	c.rockets = slices.DeleteFunc(c.rockets, func(x *Rocket) bool { return x == r })
	r.removed = true
}

// stop ends a projectile with no hit, its drawn shot with it at once and with no release; a Biotic Field's shot keeps
// its own life.
func (c *Combat) stop(r *Rocket) {
	c.end(r)
	if r.Shot != nil && r.Shot.Spawn != guidname.EntityField {
		c.projectiles.Drop(r.Shot, c.tick)
	}
}

// Left ends the projectiles of a player who left the match: they hit no one after.
func (c *Combat) Left(p Combatant) {
	for _, r := range slices.Clone(c.rockets) {
		if r.Shooter.Slot() == p.Slot() {
			c.logShot(r, "ended: the shooter left")
			c.stop(r)
		}
	}
}

// HealArea heals the healer and their teammates (everyone's own team in a free for all is theirs alone) whose body is
// within radius of centre (unverified: to the body's capsule).
func (c *Combat) HealArea(healer Combatant, centre Vec, radius, amount float64) {
	for target := range c.eachTarget() {
		ally := !c.cfg.Arena.FreeForAll() && target.Team == healer.Team()
		own := target.Player != nil && target.Player.Slot() == healer.Slot()
		if !own && !ally {
			continue
		}
		v := c.vitalsOf(target)
		if v.Dead() {
			continue
		}
		if target.Gap(centre) > radius {
			continue
		}
		heal := amount
		if !c.cfg.NoMods {
			heal *= ModScale(scriptComponent(healer.Script()), c.targetComponent(target), true, nil, healer.Body(), target.Entity)
		}
		given := v.Heal(heal)
		if given <= 0 {
			continue
		}
		healer.Stats().Event(stats.EventHealing, given)
		v.recordHeal(healer, c.now, given)
		if target.Player != nil {
			target.Player.Stats().Event(stats.EventHealed, given)
		}
		c.tellHealed(healer, target, given, FieldHealTags)
		c.Award(healer, onfire.Earned{Event: onfire.HealingDone, Amount: given})
		c.tellTarget(target, v)
	}
}

// knockAround pushes the bodies an explosion at point reaches by its relation bytes (Reach: its enemies, its allies, its shooter's
// own body) with its package's knockback (Push), each once, when it is within the explosion's last damage ring and the blast sees
// it (inSight). The shooter's own push is scaled by the block's m_selfKnockbackScalar (Push.Scale): the push the client gives its own body
// for its own projectile (Explosion_ApplyKnockbackLocal 0xB333F0, the vector 0xD6B3C0), which does nothing for another body; that
// the server pushes the others by the same vector at a scale of 1 is HYPOTHESIS (gap-graph-damage; after LeSqueed's vm-casc-parser commit c6a7e5c6,
// combat/knockback.go knockAround; refuted by a recorded push of an enemy by a rocket that differs from it). MEASURED (session
// S70, 2026-10-18 18:35, Practice Range, frame 7072, read by that commit): a body on a 6 cm rail fired a rocket that burst on the
// floor below it, the rail between the burst and her middle; her client took no push. That the shooter's own body is reached
// only by Self is HYPOTHESIS (gap-graph-damage) as Reach is.
func (c *Combat) knockAround(r *Rocket, point Vec, sight func(Target) bool) {
	if r.Blast == nil || r.Blast.Push == nil || r.Shooter == nil {
		return
	}
	reach, outer := r.Blast.Reach, r.Blast.outerRadius()
	for t := range c.eachTarget() {
		k := *r.Blast.Push
		switch {
		case sameShooter(t, r.Shooter):
			// a scale of 0 is no push at all, not the floor of the vertical part alone: the client's 0xB333F0 returns when the
			// block's float +0x44 is 0 (0xB33460..0xB3346A -> 0xB34310). LIVE 2026-11-14 (Sigma's Hyperspheres, scale 0): the
			// server's (0, 1, 0) self push gave a move_mismatch row a blast, his client took none.
			// A non-predicted projectile (Shot.Local): the owner's client runs no predicted copy, so
			// Explosion_ApplyKnockbackLocal (0xB333F0) never runs and the mover takes no self push.
			// LIVE 2026-11-16 (Sigma's Accretion, localPrediction off, scale 1): 12 real desync rows
			// per rock because the server pushed and the client did not.
			if !reach.Self || k.Scale == 0 || (r.Shot != nil && r.Shot.Local) {
				continue
			}
		case c.allied(r.Shooter, t):
			if !reach.Allies {
				continue
			}
			k.Scale = 1
		default:
			if !reach.Enemies {
				continue
			}
			k.Scale = 1
		}
		if t.Gap(point) <= outer && sight(t) && !c.phasedFrom(r.Shooter, t) {
			k.by, k.pusher = knockBy(r.Shooter, fmt.Sprintf("blast of %08X at %.2f,%.2f,%.2f", r.Entity, point[0], point[1], point[2])), r.Shooter
			c.knockFrom(t, k, point)
			// An enemy's knock is the shooter's push, as a damage package's is (Modify): a fall after Concussive Blast or a
			// Concussion Mine is the shooter's environmental kill, with the blast's ability as the kill feed's icon. Seen in
			// game 2026-11-17: Pharah's blast put a bot over Eichenwalde's wall and its death was its own.
			if !sameShooter(t, r.Shooter) && !c.allied(r.Shooter, t) && c.knockScale(t) > 0 {
				c.RecordPush(nodes.PushRecord{Victim: t.Entity, Instigator: r.Shooter.Body(), Loadout: r.Blast.Loadout, Source: r.Entity, Tags: r.Blast.Tags})
			}
			c.tellKnocked(r.Shooter, t)
		}
	}
}

// passesCharacter reports whether the projectile flies through this hero body: its stick block leaves m_detachFromDeadEntities clear
// (Stick.Characters), so a hero carrier never holds it (CODE: the attached step 0xD7FEB7..0xD7FF1B lets go of a carrier whose
// filter word, component 25 +0x58, has bit 0x10), and its hit on the body does nothing else (no direct amount, no
// explosion on an entity). USER FACT 2026-11-01: Symmetra's Sentry Turret (0x157E n30) thrown at an enemy passes through him
// and flies on until it sticks to the world. HYPOTHESIS (gap-projectile-flight): the client's resume of the flight after the
// release (0xD79180 and the sweep 0xD75500) is obfuscated, the pass-through is taken from the user's observation; bit 0x10
// is set by FilterBits_SyncFromComponent26 (0xB8B020 -> 0xB8BEB0, a component 57 lookup) and a body is taken to carry it.
// Only a block that sticks to the body at all lets go of it: CODE, the entity hit 0xD79F00 attaches (0xD79F94) only when the
// block's entity byte m_stickToTarget (+0x2B, 0xD79F7C) is set (entitySticks); without it no attach happens and the finish rule
// 0xD7A3AC..0xD7A3DD ends the projectile at the body once its hits pass the pierce count (pj5 census: Genji 0x0304 n6/n29,
// Torbjörn 0x1683 n29/n32, 0x025F n1 carry a block with the byte clear).
func (r *Rocket) passesCharacter(t Target) bool {
	st := r.Flight.Stick
	if st == nil || st.Characters || t.Hull != nil || !st.entitySticks(false) {
		return false
	}
	if d := r.Direct; d != nil && d.Amount > 0 {
		return false
	}
	return r.Flight.Explosion == nil || !r.Flight.Explosion.Entity
}

// Passed are the bodies on the projectile's hit list (the client's +0xD0, 0xD79F00).
func (r *Rocket) Passed() []uint32 { return r.passed }

// blastPackage is the explosion's package with the entities the flight passed through (Package.Through): an ally rocket's
// blast past Baptiste's Amplification Matrix takes the matrix's dealt modifiers, as its direct hit does (directPackage).
func (r *Rocket) blastPackage() Package {
	pkg := r.Blast.Package
	pkg.Through = r.through
	return pkg
}

// directPackage is the direct hit's package with the entities the flight passed through (Package.Through).
func (r *Rocket) directPackage() Package {
	pkg := r.Direct.Package
	pkg.Through = r.through
	return pkg
}
