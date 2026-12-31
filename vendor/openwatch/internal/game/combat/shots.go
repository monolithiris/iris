// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/vec"
)

// Command is told of one command frame the player's body script ran: its shots hit.
func (c *Combat) Command(p Combatant, command commands.Command) {
	command = c.clampCommandAim(p, command)
	c.probeAim(p, command)
	script := p.Script()
	if d, ok := p.(Driver); ok {
		if drive, driving := d.Driving(); driving { // the driven body's script ran the input: its shots count, the own script's do not
			if script != nil {
				script.Comp.Shots = nil
			}
			script = drive.Script
		}
	}
	if script == nil {
		return
	}
	shots := script.Comp.Shots
	script.Comp.Shots = nil
	dead := c.IsDead(p) && !blasts(p)
	for _, s := range shots {
		if dead && !firesWhileDead(s.State) { // a dead owner's shot leaves only from a volley that fires while dead
			continue
		}
		c.shoot(p, command, s)
	}
}

// clampCommandAim enforces +-89 degree pitch limits and any active mover ViewLock, Steer,
// or movement-mod view constraints on both main view aim and sub-frame click aim.
func (c *Combat) clampCommandAim(p Combatant, command commands.Command) commands.Command {
	var mv *mover.Mover
	if d, ok := p.(Driver); ok {
		if drive, driving := d.Driving(); driving {
			mv = drive.Mover
		}
	}
	if mv == nil {
		if b, ok := p.(Bodied); ok {
			mv = b.BodyMover()
		}
	}
	return mv.ClampCommand(command)
}

// A KeptStep is the state one command frame's step left the body its controls act on in: its place, and the break counter that
// marks a move no blend crosses.
type KeptStep struct {
	Frame, Break int
	Feet         Vec
}

// A PoseKeeper keeps those states, back 0 the newest step's: a shot of a click inside the frame leaves from the body as it stood at
// the click (shotEye). EyeKept is the eye's height over the feet at share of the way from the state older back to the one newer
// back. A combatant without it fires from where its body is.
type PoseKeeper interface {
	StepKept(back int) (KeptStep, bool)
	EyeKept(older, newer int, share float64) float64
}

// shotEye is where a player's shot leaves from when its volley names no origin of its own and no gun lines it: the eye on
// the body's axis, where the body stood at the click. After commit d26c181e (combat/shots.go).
//
// CODE (the 1.74 dump, as that commit read it): Volley_shoot takes every shot's origin, a
// projectile's and a hitscan ray's alike, from the shooter's aim record, which places: the
// record's local origin (+0x10) through the transform of the body's movement state (component 0x1C), its presented state
// when the record's lead (+0x30) is 0, else its state ring sampled at the presented
// tick's time less the lead, which finds the states on either side of that time and blends their positions
// linearly. The setter
// writes the local origin as (0, eye, 0), with no horizontal place (the eye: the mover's here, as
// eyeOf), the lead as commands.Command.ClickLead, and the direction from the click's yaw and pitch (commands.Command.Aim).
//
// The ring is the client's own of the steps it predicted: each step's state is stored in it before the frame's volley
// samples it, at commands.KeptTime of its frame, a float32, while the click's time is a double. So the click falls between other
// states than the ones around its own frame, by about 1 ms 8 hours after the server's start and 11 ms after 66 (feetAtClick).
// MEASURED on a clip of 2026-12-26 (frames 14782841 to 14782990, 66 hours): two of four shots the client drew on a standing head
// passed it by 8 and 11 mm from the states before and after the command's step, and all four agree with the client from these.
//
// The eye's height is the click's too: the setter samples the same ring at the same time (the current state only when that
// gives none) and takes the eye height of the state it gets, so a shot of a crouching body leaves from
// the height the body had at the click.
func (c *Combat) shotEye(p Combatant, command commands.Command) Vec {
	feet, height := c.eyeAbove(p)
	if keeper, ok := p.(PoseKeeper); ok && p.Quanta() > 0 {
		if lead := command.ClickLead(p.Quanta()); lead > 0 {
			at := float64(command.Frame)*float64(p.Quanta())*1e-6 - lead
			if then, older, newer, share := feetAtClick(keeper.StepKept, at, p.Quanta(), c.cfg.WholeShare); older >= 0 {
				feet, height = then, keeper.EyeKept(older, newer, share)
			}
		}
	}
	return Vec{feet[0], feet[1] + height, feet[2]}
}

// feetAtClick is where the client has its own body at a time in seconds, from the steps it kept (CODE 0xC5BB80, 0xC5BEE0, 0xC64F50): the
// blend of the newest step kept at or before it and the one after, the newest or the oldest itself past either end, and the older one
// alone across a break. A step whose time rounds to the time of the one before was never kept (0xC5B640 answers 4). older and newer
// are how far back the two steps are and share the way between them; older is -1 when no step is kept.
func feetAtClick(kept func(back int) (KeptStep, bool), at float64, quanta int, whole float64) (feet Vec, older, newer int, share float64) {
	var next KeptStep
	var nextTime float64
	newer = -1
	for back := 0; ; back++ {
		step, ok := kept(back)
		if !ok {
			return next.Feet, newer, newer, 0
		}
		time := commands.KeptTime(step.Frame, quanta)
		if before, ok := kept(back + 1); ok && commands.KeptTime(before.Frame, quanta) >= time {
			continue
		}
		if time > at {
			next, nextTime, newer = step, time, back
			continue
		}
		if newer < 0 || step.Break != next.Break {
			return step.Feet, back, back, 0
		}
		switch share := (at - time) / (nextTime - time); {
		case share <= whole:
			return step.Feet, back, back, 0
		case share >= 1-whole:
			return next.Feet, newer, newer, 0
		default:
			return Along(step.Feet, vec.Sub(next.Feet, step.Feet), share), back, newer, share
		}
	}
}

// field is a volley field as a number: def when the volley names none or it evaluates to nothing.
func field(state *runtime.State, name string, def float64) float64 {
	cfg := state.Node.Field(name)
	if cfg == nil {
		return def
	}
	return number(state.Evaluate(cfg, false), def)
}

// countsForAccuracy is whether a volley's shots count for the shooter's weapon accuracy: its m_countsTowardsAccuracy, which the volley
// builder copies to the volley record's +0x121 and the fired-shot event takes from there.
// HYPOTHESIS: the event's flag is the accuracy stat's; 131 volleys set it (primary fire), Tracer's
// Pulse Bomb (0x34 n1) and other thrown or ultimate volleys do not.
func countsForAccuracy(state *runtime.State) bool {
	return accuracyFlag(state.Node, func(cfg any) expr.Value { return state.Evaluate(cfg, false) })
}

// accuracyFlag is a volley node's m_countsTowardsAccuracy: a constant read from the data, else evaluated.
func accuracyFlag(n *graph.Node, eval func(any) expr.Value) bool {
	cfg := n.Field("m_countsTowardsAccuracy")
	if cfg == nil {
		return false
	}
	if v, ok := expr.Constant(cfg); ok {
		return expr.Truthy(v)
	}
	return expr.Truthy(eval(cfg))
}

// viewTick is the tick a hit test draws the shooter's targets at: the command's frame less the view delay, no more than the
// rewind cap (Config.RewindCap).
func (c *Combat) viewTick(p Combatant, command commands.Command) float64 {
	return float64(command.Frame) - c.viewDelay(p, command)*1e6/float64(p.Quanta())
}

// viewDelay is the command's view delay in seconds, held to the rewind cap.
func (c *Combat) viewDelay(p Combatant, command commands.Command) float64 {
	delay := command.ViewDelay(p.Quanta())
	if c.cfg.RewindCap != nil {
		if most := c.cfg.RewindCap(); most > 0 {
			delay = min(delay, most)
		}
	}
	return delay
}

func (c *Combat) shoot(p Combatant, command commands.Command, s runtime.Shot) {
	state, shotNumber := s.State, s.Number
	node := state.Node
	origin := c.shotEye(p, command)
	yaw, pitch := command.Aim()
	direction := Aim(yaw, pitch)
	if liner, ok := p.(ShotLiner); ok {
		aimID := int(field(state, aimIDField, 0))
		if o, d, lined := liner.ShotLine(gunPoint(p, state, aimID), aimID, origin); lined {
			origin, direction = o, d
		}
	}
	if o, ok := ownOrigin(state, p.Feet(), yaw); ok { // the volley's own origin and direction (volleyaim.go)
		origin = o
	}
	asSeen(p, c.viewTick(p, command), func() {
		if d, ok := ownDirection(state); ok {
			direction = d
		}
	})
	direct := NewHitDef(state, node.Field("m_projectileImpact"))
	if direct != nil && s.Tagged {
		direct.Tags = s.ImpactTags // as they were when the shot left (runtime.Shot.Tagged)
	}
	if direct != nil {
		direct.ContactSet = c.contactSetOf(state)
	}
	flight := ReadFlight(state)
	c.noteVolley(p.PlayerEntity(), flight)
	if c.weaponSounds == nil {
		c.weaponSounds = map[uint32]weaponSound{}
	}
	c.weaponSounds[p.Body()] = weaponSound{at: origin, tick: c.tick}
	if flight.Speed != 0 {
		c.launch(p, command, s, direct, flight, origin, direction)
		return
	}
	cone := c.recordCone(state, shotNumber)
	switch projectiles.Sync(state) {
	case projectiles.ShotsOnly: // no projectile carries the shot to the other clients: they get its record
		c.projectiles.ShotSeen(p, state, int(command.Frame), origin, direction, cone)
	case projectiles.Predicted:
		// The client makes an entity for a volley of speed 0 too and keeps it only when the server creates the same one, which
		// this confirmation does. The hitscan code below deals the damage: the server flies no projectile.
		if guid, ok := projectileDefinition(state); ok {
			c.projectiles.FiredHitscan(p, state, int(command.Frame), guid, &origin, &direction, cone)
		}
	}
	if direct == nil || direct.Amount <= 0 {
		return
	}
	// Every hitscan volley of the install writes its range (m_projectileRange: 27 of 27, 8 to 400 m, MEASURED by
	// commit 477b996b), so a volley without one is not the install's: it is logged and its shot reaches
	// nothing (Range stays for the training bots' aim point alone).
	reach := field(state, "m_projectileRange", 0)
	if reach <= 0 {
		if w := state.Inst.Comp.Warn(); w != nil {
			w.Once("volley-range", "a hitscan volley (%s) writes no range m_projectileRange: its shot reaches nothing", state)
		}
		return
	}
	pellets := max(1, int(math.RoundToEven(field(state, "m_numProjectilesPerShot", 1))))
	rays, ringed := c.serverRays(p, state, direction, pellets, shotNumber)
	if !ringed {
		rays = c.shotRays(state, direction, pellets, shotNumber)
	}
	c.logRays(p, state, origin, direction, c.viewTick(p, command), shotNumber, rays)
	definition, _ := projectileDefinition(state)
	view := shotView{origin: origin, reach: reach, view: c.viewTick(p, command), projectile: definition, filter: c.castFilter(state),
		unsynced: unsynced(state)}
	hits, reflected := c.pelletHits(p, direct, view, rays, true)
	hit := c.strike(p, direct, hits, int(command.Frame))
	c.countShot(p, view.view, hit)
	if !hit {
		c.noteNearMiss(p, command, view, rays, state)
	}
	if countsForAccuracy(state) {
		landed := 0
		for _, h := range hits {
			landed += h.pellets
		}
		for i := range rays {
			p.Stats().Shot(i < landed)
		}
	}
	// A deflector that sends a ray back fires it as its own, now, from its eye along its aim, with the shot's reach. HYPOTHESIS (gap-deflection)
	// : the reach,
	// and that a ray sent back is not sent back again (another deflection takes it, notified, with no second reflection).
	for _, back := range reflected {
		sent := direct.deflectedBy(back.by.Body(), back.rays[0])
		again, _ := c.pelletHits(back.by, sent, shotView{origin: c.EyeOf(back.by), reach: reach, view: float64(c.tick),
			projectile: definition, filter: view.filter},
			back.rays, false)
		c.strike(back.by, sent, again, c.tick)
	}
}

// logRays writes a player's hitscan rays to the matrix log, to hold against the client's own (dll/probes/hitprobe.h).
func (c *Combat) logRays(p Combatant, state *runtime.State, origin, aim Vec, view float64, number int, rays []Vec) {
	if !eventlog.On || sideOf(p) != "client" {
		return
	}
	for _, target := range c.enemies(p) {
		if !eventlog.Rays {
			break
		}
		shown := c.seenBy(p, target, view)
		track := ""
		for shift := -6; shift <= 70; shift++ {
			at := c.seenBy(p, target, view-float64(shift))
			track += fmt.Sprintf("%d:%.3f:%.3f:%.4f;", shift, at.Feet[0], at.Feet[2], at.Yaw)
		}
		eventlog.Logf("track ent=%d seed=%d number=%d view=%.3f %s", target.Entity, shotSeed(state), number, view, track)
		for i, v := range shown.Volumes {
			eventlog.Logf("volume ent=%d seed=%d number=%d i=%d yaw=%.4f feet=%.3f,%.3f,%.3f head=%v r=%.3f a=%.3f,%.3f,%.3f b=%.3f,%.3f,%.3f", target.Entity, shotSeed(state), number, i, shown.Yaw,
				shown.Feet[0], shown.Feet[1], shown.Feet[2], v.Head, v.Radius, v.A[0], v.A[1], v.A[2], v.B[0], v.B[1], v.B[2])
		}
	}
	for place, ray := range rays {
		if !eventlog.Rays { // the ray alone with its gaps (eventlog.Rays)
			eventlog.Logf("ray seed=%d number=%d place=%d origin=%.3f,%.3f,%.3f aim=%.5f,%.5f,%.5f dir=%.5f,%.5f,%.5f age=%.2f near=%s", shotSeed(state),
				number, place, origin[0], origin[1], origin[2], aim[0], aim[1], aim[2], ray[0], ray[1], ray[2], float64(c.tick)-view, c.nearestOnRay(p, origin, ray, view, 0.025))
			continue
		}
		eventlog.Logf("ray seed=%d number=%d place=%d origin=%.3f,%.3f,%.3f aim=%.5f,%.5f,%.5f dir=%.5f,%.5f,%.5f age=%.2f shifts=%s near=%s", shotSeed(state),
			number, place, origin[0], origin[1], origin[2], aim[0], aim[1], aim[2], ray[0], ray[1], ray[2], float64(c.tick)-view, c.shiftedHits(p, origin, ray, view), c.nearestOnRay(p, origin, ray, view, 0.025))
	}
}

// shiftFrom and shiftTo are the view shifts shiftedHits tries, in ticks: positive is an older view than the command says.
const shiftFrom, shiftTo = -6, 18

// shiftedHits says, per enemy, whether the ray meets it at each view from shiftFrom to shiftTo ticks older than the command's
// view: the shift whose hits are the client's is how far the rewind is from what the client tested (tools/hitagree.py).
func (c *Combat) shiftedHits(p Combatant, origin, ray Vec, view float64) string {
	var b strings.Builder
	for _, target := range c.enemies(p) {
		fmt.Fprintf(&b, "%d:", target.Entity)
		for shift := shiftFrom; shift <= shiftTo; shift++ {
			if _, _, ok := c.seenBy(p, target, view-float64(shift)).Trace(origin, ray, 200); ok {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}
		b.WriteByte(';')
	}
	return b.String()
}

// nearestOnRay is how near the ray comes to each enemy's hit volumes as the shooter saw them, in metres (0 inside one), sampled
// every step metres (2.5 cm for the full lines), with where the enemy was shown and how much of its speed lies across the view: how
// narrowly a shot hit or missed.
func (c *Combat) nearestOnRay(p Combatant, origin, ray Vec, view, step float64) string {
	const reach = 60.0
	var b strings.Builder
	for _, target := range c.enemies(p) {
		shown := c.seenBy(p, target, view)
		// Only the stretch of the ray that passes the body's bounding sphere is sampled (a body's volumes stay well inside
		// height + radius + 1 m of its middle); a ray that keeps outside it gets its gap to the sphere, a lower bound. Sampling
		// the whole 60 m took the server over a third of its time for D.Va's pellets (2026-11-05).
		middle := Vec{shown.Feet[0], shown.Feet[1] + shown.Height/2, shown.Feet[2]}
		bound := shown.Height + shown.Radius + 1
		closest := max(0, min(reach, vec.Dot(vec.Sub(middle, origin), ray)))
		nearest := math.Inf(1)
		if miss := vec.Length(vec.Sub(middle, Along(origin, ray, closest))); miss > bound {
			nearest = miss - bound
		} else {
			for along := max(0, closest-bound); along < min(reach, closest+bound); along += step {
				nearest = min(nearest, shown.Gap(Along(origin, ray, along)))
			}
		}
		fmt.Fprintf(&b, "%d:%.3f:%.3f:%.3f:%.3f:%.3f;", target.Entity, nearest, shown.Feet[0], shown.Feet[1], shown.Feet[2], vec.Length(vec.Sub(target.Feet, shown.Feet)))
	}
	return b.String()
}

// countShot counts a hitscan shot of a player with a client (stats.Agreement).
func (c *Combat) countShot(p Combatant, view float64, hit bool) {
	if sideOf(p) != "client" {
		return
	}
	c.Agreement.Shots++
	if hit {
		c.Agreement.Hits++
	}
	if float64(c.tick)-view > History {
		c.Agreement.OldViews++
	}
}

// nearMissEvery is the fewest match ticks between two of a shooter's near-miss lines (noteNearMiss): about 2 s.
const nearMissEvery = 125

// nearMissGrow is how close, in metres, a ray of a missed shot passes an enemy's hit volumes as rewound for a near-miss line.
const nearMissGrow = 0.15

// noteNearMiss logs a hitscan shot of a player with a client that struck no enemy while a ray passed within nearMissGrow of one
// as rewound for it (seenBy at the view tick), with the nearest view from 3 ticks newer to 8 older at which the ray meets that
// enemy. Diagnostic for the no-reg reports of the 2026-11-28 session: a replay of that match found the rewind where the clients
// were sent the bodies, so only a live line can show more. It changes nothing a client gets. At most one line per shooter
// every nearMissEvery ticks; the extra traces run only on a miss while a line may go out.
func (c *Combat) noteNearMiss(p Combatant, command commands.Command, v shotView, rays []Vec, state *runtime.State) {
	if c.cfg.Log == nil || sideOf(p) != "client" {
		return
	}
	who := p.PlayerEntity()
	if at, ok := c.nearMissAt[who]; ok && c.tick-at < nearMissEvery {
		return
	}
	target, ray, ok := c.nearMissOf(p, c.enemies(p), v, rays)
	if !ok {
		return
	}
	if c.nearMissAt == nil {
		c.nearMissAt = map[uint32]int{}
	}
	c.nearMissAt[who] = c.tick
	name := fmt.Sprintf("%08X", target.Entity)
	if target.Player != nil {
		name = target.Player.Name()
	} else if target.Bot != nil {
		name = target.Bot.Name
	}
	c.cfg.Log.Infof("[game] %s: %s's shot (%s) missed %s by under %.2f m as rewound: command frame %d, match tick %d, view tick %.2f (view delay %.0f ms); %s",
		c.cfg.Arena.Label(), p.Name(), state, name, nearMissGrow, command.Frame, c.tick, v.view, command.ViewDelay(p.Quanta())*1000,
		c.missReason(p, target, v, rays, ray))
}

// missReason is viewThatMeets, and where the ray meets the target as rewound, what took it (stopOf).
func (c *Combat) missReason(p Combatant, t Target, v shotView, rays []Vec, ray Vec) string {
	met := c.viewThatMeets(p, t, v, ray)
	if met != metAsRewound {
		return met
	}
	if c.phasedFrom(p, t) {
		return met + ": " + refusedPhased
	}
	return met + ": " + c.stopOf(t, v.origin, rays, ray)
}

// rayStop is what took a ray of a shooter's own hitscan shot (pelletHits): the nearest body it may hit on the ray (entity 0:
// none), how far out, and what stopped the ray short of striking it, and where.
type rayStop struct {
	entity uint32
	ally   bool
	body   float64
	by     stopKind
	at     float64
	face   collision.TriInfo // the map's face that stopped it, for stopWall
}

type stopKind uint8

const (
	stopNone stopKind = iota
	stopProp
	stopDeflector
	stopWall
	stopNoOne
)

// stopRay notes on the last ray of the shooter's own shot (on) that stopped it short of the body it met.
func (c *Combat) stopRay(on bool, by stopKind, at float64) {
	if !on || len(c.rayStops) == 0 {
		return
	}
	if s := &c.rayStops[len(c.rayStops)-1]; s.entity != 0 {
		s.by, s.at = by, at
	}
}

// stopOf says what took a ray that meets the target as rewound, from what the shot's pelletHits noted of it.
func (c *Combat) stopOf(t Target, origin Vec, rays []Vec, ray Vec) string {
	i := slices.Index(rays, ray)
	if i < 0 || i >= len(c.rayStops) {
		return "not noted"
	}
	s := c.rayStops[i]
	if s.entity == 0 {
		return "no body this shot may hit was on the ray (the target dead or not one it meets)"
	}
	what := ""
	if s.entity != t.Entity {
		what = fmt.Sprintf("a nearer body %08X (ally %t) %.2f m out met the ray first", s.entity, s.ally, s.body)
		if s.by == stopNone {
			return what
		}
		what += ", then "
	}
	switch s.by {
	case stopProp:
		return what + fmt.Sprintf("a physics prop %.2f m out stopped it, the body %.2f m out", s.at, s.body)
	case stopDeflector:
		return what + fmt.Sprintf("a deflector %.2f m out took it, the body %.2f m out", s.at, s.body)
	case stopWall:
		at := Vec{origin[0] + ray[0]*s.at, origin[1] + ray[1]*s.at, origin[2] + ray[2]*s.at}
		return what + fmt.Sprintf("the map %.2f m out from (%.2f, %.2f, %.2f), at (%.2f, %.2f, %.2f) (object %08X, 0 the map's own; mask %#x surface %#x) stopped it, %.2f m short of the body",
			s.at, origin[0], origin[1], origin[2], at[0], at[1], at[2], s.face.Object, s.face.Mask, s.face.Surface, s.body-s.at)
	case stopNoOne:
		return what + "the body takes only critical hits there"
	}
	return what + "it met the body and dealt no damage"
}

// nearMissOf is the first of the targets that a ray passes within nearMissGrow of as rewound for the viewer's shot, and that ray.
func (c *Combat) nearMissOf(p Combatant, targets []Target, v shotView, rays []Vec) (Target, Vec, bool) {
	for _, t := range targets {
		shown := c.seenBy(p, t, v.view)
		for _, ray := range rays {
			if _, _, ok := shown.TraceGrown(v.origin, ray, v.reach, nearMissGrow); ok {
				return t, ray, true
			}
		}
	}
	return Target{}, Vec{}, false
}

// metAsRewound is viewThatMeets' answer for a ray that meets the target at the shot's own view.
const metAsRewound = "the ray meets it as rewound"

// viewThatMeets says at which view, nearest the shot's first, the ray meets the target as the viewer's client was sent it; for a
// ray that does not meet it as rewound, also how far it passes the target's volumes then and how far the target moved in the
// tick before (a ray that meets a view a tick off a target moving more than it missed by tells nothing of the view's timing).
func (c *Combat) viewThatMeets(p Combatant, t Target, v shotView, ray Vec) string {
	met := "no view from 3 ticks newer to 8 older meets it"
	for _, older := range []int{0, 1, -1, 2, -2, 3, -3, 4, 5, 6, 7, 8} {
		if _, _, ok := c.seenBy(p, t, v.view-float64(older)).TraceGrown(v.origin, ray, v.reach, 0); !ok {
			continue
		}
		if older == 0 {
			return metAsRewound
		}
		met = fmt.Sprintf("a view %d ticks older meets it", older)
		if older < 0 {
			met = fmt.Sprintf("a view %d ticks newer meets it", -older)
		}
		break
	}
	// how far the ray passes the target's volumes as rewound, to a millimetre (it passes within nearMissGrow)
	shown := c.seenBy(p, t, v.view)
	low, high := 0.0, nearMissGrow
	for range 8 {
		mid := (low + high) / 2
		if _, _, ok := shown.TraceGrown(v.origin, ray, v.reach, mid); ok {
			high = mid
		} else {
			low = mid
		}
	}
	moved := vec.Length(vec.Sub(shown.Feet, c.seenBy(p, t, v.view-1).Feet))
	return fmt.Sprintf("%s; as rewound the ray passes %.3f m from its volumes, which moved %.3f m in the tick before", met, high, moved)
}

// strike deals a hitscan shot's hits as the shooter's, one hit (marker, number) per target and shot: an ally takes the
// package's aura alone (reachAlly), an enemy the damage; it reports whether an enemy was hit.
func (c *Combat) strike(p Combatant, direct *HitDef, hits []*pelletHit, frame int) (struck bool) {
	for _, h := range hits {
		pkg := direct.Package
		pkg.Through = h.through
		pkg.contactPoint = &h.point
		if h.ally {
			c.reachAlly(p, h.target, allyAmount(direct, h.damage), pkg)
			continue
		}
		struck = true // also an enemy that takes none of the amount: the package hurts it (Ana's scoped dart)
		if direct.Unchanged.Enemies {
			c.strikeUnchanged(p, h.target, pkg)
			c.knockDirect(p, h.target, direct, pkg, 0, nil)
			continue
		}
		for _, part := range h.parts {
			if part.region != 0 {
				pkg.Struck = append(pkg.Struck, part.region)
			}
		}
		critical := p.Stats().Value(guidname.StatCriticalHits)
		c.damage(p, h.target, h.damage, h.critical, pkg, frame, false)
		for _, part := range h.parts {
			c.partHurt(p, h.target, part.region, part.amount, pkg.Tags)
		}
		if h.crits > 1 && p.Stats().Value(guidname.StatCriticalHits) > critical {
			// the damage counted one critical hit for the target; every pellet at its head is one
			p.Stats().Event(stats.EventCriticalHit, float64(h.crits-1))
		}
		c.knockDirect(p, h.target, direct, pkg, 0, nil)
	}
	return struck
}

// knockDirect pushes an enemy a direct impact struck by the impact's own package (HitDef.Knock), unless the body is phased from
// the shooter (a phased body refuses another's package, its push too: phasedFrom). The knock is the shooter's push with the
// dealt package's ability and tags, as a blast's is (rockets.go blast): a fall after Whole Hog (0x1C6 n33, tag 0xA20) is
// Roadhog's environmental kill, which Hog Wild (0x1EF n6, n33) counts. source is the projectile's entity, 0 for a hitscan;
// landed is where the projectile landed (nil for a hitscan).
func (c *Combat) knockDirect(shooter Combatant, t Target, direct *HitDef, pkg Package, source uint32, landed *Vec) {
	if direct == nil || direct.Knock == nil || c.phasedFrom(shooter, t) {
		return
	}
	k := *direct.Knock
	if k.ofShot { // about the projectile where it landed (shotKnockOf); a shot with none pushes only along its own direction
		if landed != nil {
			k.Centre, k.centred = *landed, true
		} else if !k.Directed {
			return
		}
	}
	k.by, k.pusher = knockBy(shooter, "direct impact"), shooter
	c.knock(t, k)
	if !sameShooter(t, shooter) && !c.allied(shooter, t) && c.knockScale(t) > 0 {
		c.RecordPush(nodes.PushRecord{Victim: t.Entity, Instigator: shooter.Body(), Loadout: pkg.Loadout, Source: source, Tags: pkg.Tags})
	}
	c.tellKnocked(shooter, t)
}

// shotView is where a shot's rays start, how far they reach, the tick the shooter's client drew its targets at, the
// entity definition the volley names for its shot (0: none), which a deflection's filter tests, and the cast filter asset its
// rays meet the made entities by (castFilter).
type shotView struct {
	origin     Vec
	reach      float64
	view       float64
	projectile uint64
	// unsynced: the volley's sync mode is 3 (unsynced): no deflection takes its rays.
	unsynced bool
	filter   uint64
}

// reflectedRays are the rays of a hitscan shot one deflector took and sends back along its aim, one shot again: a target takes
// one hit and one push of them, as of the shot itself.
type reflectedRays struct {
	by   Combatant
	rays []Vec
}

// pelletHit is what one target takes of a shot's rays; ally: one of the shooter's allies, which takes the aura alone.
type pelletHit struct {
	target   Target
	point    Vec // the first pellet's contact in the victim's frame
	damage   float64
	critical bool
	ally     bool
	through  []uint32 // the entities its rays passed through on their way to it (PassArena)
	pellets  int      // its rays that reached it
	crits    int      // of those, the critical ones (at the head)
	parts    []partDamage
}

// partDamage is what a shot's rays did to one part of a body.
type partDamage struct {
	region uint64
	amount float64
}

// addPart adds a ray's damage to the part it struck.
func (h *pelletHit) addPart(region uint64, amount float64) {
	if region == 0 {
		return
	}
	for i := range h.parts {
		if h.parts[i].region == region {
			h.parts[i].amount += amount
			return
		}
	}
	h.parts = append(h.parts, partDamage{region, amount})
}

// pelletHits traces each ray against the bodies the shot meets (meetable: the enemies and the allies it has something for)
// as the shooter saw them and adds up the damage per target, in the
// order the targets were first hit. A ray an enemy's deflection takes first (deflectionOn) hits nothing; the deflector is told
// and, when its box sends it back and reflects allows it, the ray is returned to be fired again as the deflector's.
func (c *Combat) pelletHits(p Combatant, direct *HitDef, v shotView, rays []Vec, reflects bool) ([]*pelletHit, []reflectedRays) {
	var hits []*pelletHit
	var reflected []reflectedRays
	var deflectors []Target
	if !v.unsynced {
		deflectors = c.deflectorsOf(p)
	}
	byEntity := map[uint32]*pelletHit{}
	allies := shotMeetsAllies(direct)
	candidates := c.meetableMade(c.meetable(nil, c.targets(), p, direct, allies), p, direct, allies, v.filter)
	if reflects {
		c.rayStops = c.rayStops[:0]
	}
	for _, ray := range rays {
		var best struct {
			t      float64
			target Target
			head   bool
			crit   float64 // the head's crit table (Target.traceCrit)
			region uint64
			point  Vec
			ally   bool
			found  bool
		}
		for _, found := range candidates {
			shown := c.seenBy(p, found.Target, v.view)
			if t, head, crit, region, ok := shown.traceCrit(v.origin, ray, v.reach, 0); ok && (!best.found || t < best.t) {
				best.t, best.target, best.head, best.crit, best.region = t, found.Target, head, crit, region
				best.point = shown.toBody(Along(v.origin, ray, t))
				best.ally, best.found = found.ally, true
			}
		}
		limit := v.reach
		if best.found {
			limit = best.t
		}
		if reflects {
			stop := rayStop{}
			if best.found {
				stop = rayStop{entity: best.target.Entity, ally: best.ally, body: best.t}
			}
			c.rayStops = append(c.rayStops, stop)
		}
		if stopper, ok := c.cfg.Arena.(PropStopper); ok {
			// a physics prop the shooter's client meets first (its create's shot-candidate word) stops the ray there
			if at, hit := stopper.PropAlong(v.origin, ray, limit); hit {
				best.found, limit = false, at
				c.stopRay(reflects, stopProp, at)
			}
		}
		if by, at, ok := c.deflectionOn(p, deflectors, v, ray, limit, best.found); ok {
			if best.found {
				c.stopRay(reflects, stopDeflector, at)
			}
			best.found, limit = false, at
			c.noteDeflected(by, direct.Amount, p)
			if rf, ok := by.(Reflector); ok && reflects {
				if aim, ok := rf.ReflectAim(); ok {
					i := slices.IndexFunc(reflected, func(r reflectedRays) bool { return r.by == by })
					if i < 0 {
						i = len(reflected)
						reflected = append(reflected, reflectedRays{by: by})
					}
					reflected[i].rays = append(reflected[i].rays, aim)
				}
			}
		}
		breakImpactProps(c.breaker(), v.origin, ray, limit, direct, true)
		if !best.found {
			continue
		}
		if wall, face, ok := rayWorldFace(c.cfg.Arena.Collision(), v.origin, ray, best.t); ok && wall < best.t {
			c.stopRay(reflects, stopWall, wall)
			if reflects {
				c.rayStops[len(c.rayStops)-1].face = face
			}
			continue
		}
		if !best.ally && c.strikesNoOne(best.target, best.head, best.crit) {
			c.stopRay(reflects, stopNoOne, best.t)
			continue // the ray strikes no one (onlyCriticalsCode)
		}
		critical := best.head && !best.ally
		multiplier := direct.Critical(best.crit)
		amount := direct.Amount * direct.Scale(best.t)
		if critical {
			amount *= multiplier
		}
		entry := byEntity[best.target.Entity]
		if entry == nil {
			entry = &pelletHit{target: best.target, point: best.point, ally: best.ally}
			byEntity[best.target.Entity] = entry
			hits = append(hits, entry)
		}
		entry.damage += amount
		if best.target.Hull != nil {
			best.region = c.seenBy(p, best.target, v.view).RegionAt(v.origin, ray, best.t+regionSlack, 0)
		}
		entry.addPart(best.region, amount)
		entry.through = c.passesOn(entry.through, p, v.origin, ray, best.t)
		entry.pellets++
		if critical && multiplier > 1 {
			entry.critical = true
			entry.crits++
		}
	}
	return hits, reflected
}

// onlyCriticalsCode is the code value a body's state hands the engine to take a hit only where it is critical: 0x2535 n9
// (STUStatescriptStateForCodeSynced 0x255B true) while the mode's #28295 is specified (n10), which the challenge Surgical
// Strike's ruleset 0xFD sets. CODE: the hit of a volley on an entity asks it of the entity (:
// false for an entity with component 57, else the code value's truth), takes the multiplier of the region struck (
// : the crit info's tag group or m_damageMult, 1 where none) and, the two true and the multiplier 1.0 (against
// the float 1.0), clears the hit's entity for the impact: the ray
// strikes no one. The id is loaded at that one place in the client and in the. is slot
// 12 of the table, the handler the projectile component's step runs each component 50 with, and the handler that applies
// a struck region's multiplier,
// has for its one caller: a projectile's critical (a Genji shuriken's at a unit's head) is taken there, so a
// projectile's direct impact is filtered as a ray is (rocketDamage). The explosions, beams and melee are not traced to
// (gap-surgical-strike-paths).
const onlyCriticalsCode = 0x0D8000000000255B

// strikesNoOne says a hit on the target at a region (head, with that crit multiplier) is cleared of its entity: the target
// takes only criticals (takesOnlyCriticals) and the region's multiplier is 1.0 (none, or 1).
func (c *Combat) strikesNoOne(t Target, head bool, crit float64) bool {
	return c.takesOnlyCriticals(t) && !(head && crit > 0 && crit != 1)
}

// takesOnlyCriticals says the target's statescript hands the engine onlyCriticalsCode true.
func (c *Combat) takesOnlyCriticals(t Target) bool {
	v, ok := nodes.CodeValueOf(c.targetComponent(t), onlyCriticalsCode)
	return ok && expr.Truthy(v)
}

// deflectorsOf are the shooter's enemies whose bodies may turn a shot away (Deflector), each as the body its controls drive
// (steeredEntity): a Deflector's boxes stand on that body (match's Player.Deflects), D.Va's in her mech.
func (c *Combat) deflectorsOf(p Combatant) []Target {
	var out []Target
	for _, target := range c.enemies(p) {
		if _, ok := target.Player.(Deflector); ok && target.Entity == steeredEntity(target.Player) {
			out = append(out, target)
		}
	}
	return out
}

// steeredEntity is the body a player's controls drive: the pet it drives (D.Va's mech), else its own.
func steeredEntity(p Combatant) uint32 {
	if d, ok := p.(Driver); ok {
		if drive, driving := d.Driving(); driving {
			return drive.Entity
		}
	}
	return p.Body()
}

// deflectionOn is the nearest of the deflectors whose deflection takes a ray of a hitscan shot before limit (the first body
// it meets, else its reach), and how far along the ray: the ray ends there and hits nothing. walled says the limit is
// already a body's before the first wall; else a deflection behind the first wall takes nothing.
//
// CODE: the client gives a hitscan volley's projectile record
// its range (m_projectileRange into record +0x50; its lifetime, below 1.19e-5 for every hitscan volley, into +0x4C: the builder
// and), and its update takes such a record one step of its whole range through the
// projectile sweep and ends it. The sweep locks the deflector registry (system 41
// ) and asks it of the step, and a deflector met puts its entity in the hit.
// So a hitscan ray meets the deflections as a projectile's step does (deflected): the same boxes, filter and notice.
// HYPOTHESIS (gap-deflection) that the nearer of a box and a body takes the ray (the sweep's order of the two is not read).
//
// The box stands where the shooter's client drew its body, as the bodies do (seenBy): the deflector's move since the view tick
// (SeenShift) is taken off the ray. Only the move: the box's turn since (the aim the boxes follow, Player.Deflects) is the present
// one, so a deflection swung onto the ray in the view delay still takes it. CODE: the sweep asks the registry inside the rewind scope it opens at the
// shot's time, and the
// query walks the registry's deflectors and reads their entities'
// components then. INFERRED: inside it the deflector stands at the
// shot's view time, as a remote body is posed at the tick less its smoothed lead and interpolation, the view the command claims.
// Tested where it stands now, a deflector walked onto the ray in the view delay took shots its shooter saw pass it (live
// 2026-12-04: 101 near misses that met their target as rewound, a deflector metres in front of it taking the ray). A projectile's
// deflection is rewound the same way (projectileDeflector).
// Whether its boxes are there at all is the server's present, as is whether a made entity's shapes meet a cast (MadeTargeter): only
// places and poses are rewound. Blizzard, GDC 2017: Dan Reed on Overwatch's scripted weapons (odSBJ49rzDo, 38:00: for what has no
// historical data, the variables and states of remote entities and the data other components give for health and filtering, the server
// "was never rewinding it on our behalf"), Tim Ford (8QHHVpBiG-I, 41:01: "we favor the shooter most of the time unless the victim does
// something to mitigate that shot"). MEASURED on a retail clip (lUWQzKk0S0Q, 2018): a Widowmaker's shot leaves with Genji not yet
// deflecting on her screen, and is deflected 7 frames of 60 Hz later. INFERRED for the barriers and for a shield just ended: neither talk
// names them, and no clip of one was found. So a shot can be stopped by a shield its shooter does not see yet, and hit past one he
// still sees.
func (c *Combat) deflectionOn(p Combatant, deflectors []Target, v shotView, ray Vec, limit float64, walled bool) (by Combatant, at float64, ok bool) {
	nearest := 0.0
	end := Along(v.origin, ray, limit)
	for _, d := range deflectors {
		from, to := v.origin, end
		if shift, shifted := c.SeenShift(p, d.Entity, v.view); shifted {
			from, to = vec.Sub(from, shift), vec.Sub(to, shift)
		}
		share, took := d.Player.(Deflector).Deflects(from, to, v.projectile)
		if took && (by == nil || share*limit < nearest) {
			by, nearest = d.Player, share*limit
		}
	}
	if by == nil {
		return nil, 0, false
	}
	if !walled {
		if wall, met := RayWorld(c.cfg.Arena.Collision(), v.origin, ray, nearest); met && wall < nearest {
			return nil, 0, false
		}
	}
	return by, nearest, true
}

// noteDeflected is what a deflector is told of a shot it took: what it would have done goes to its statescript
// (DeflectNotifier), with the shooter. The board's reflected-damage stat is the deflector graph's own TrackStat, run from
// that notice (nodes.Deflect.Deflected), after commit 898279bc, which took out the engine's add of
// the stat 0x08600000000002CF: with both, each deflected shot counted twice.
func (c *Combat) noteDeflected(by Combatant, amount float64, shooter Combatant) {
	if n, ok := by.(DeflectNotifier); ok {
		n.DeflectedShot(amount, shooter.Body())
	}
}

// launch starts a projectile shot: the owner's predicted one is leased (package projectiles), the server flies its own.
func (c *Combat) launch(p Combatant, command commands.Command, s runtime.Shot, direct *HitDef, flight Flight, origin, direction Vec) {
	state, shotNumber := s.State, s.Number
	if sideOf(p) == "client" {
		c.Agreement.Volleys++
	}
	node := state.Node
	speed := flight.Speed
	lifetime := flight.Seconds()
	blast := NewHitDef(state, node.Field("m_projectileExplosion"))
	cone := c.recordCone(state, shotNumber)
	if blast != nil && s.Tagged {
		blast.Tags = s.BlastTags
	}
	if blast != nil {
		blast.ContactSet = c.blastContactSetOf(state)
	}
	var shot *projectiles.Shot
	made := uint32(0) // the server's own entity of the first projectile, made below unless made here
	// the entities the volley makes are made by the body whose graph fired it: the pet the controls drive (Echo's copy of Sombra
	// throws the Translocator beacon from its own 0x0C19, whose n8 asks that the beacon's owner be GetOwner, the copy)
	maker := steeredEntity(p)
	definition, named := projectileDefinition(state)
	if eventlog.On && sideOf(p) == "client" {
		eventlog.Launched(definition, speed, flight.G(0)) // the matrix's client projectile speed check
	}
	// each are the entities and shots of a volley whose every projectile is its own made entity (eachIsItsEntity).
	var each []uint32
	var eachShot []*projectiles.Shot
	if named && c.eachIsItsEntity(state, definition, &flight) {
		for range max(1, int(math.RoundToEven(field(state, "m_numProjectilesPerShot", 1)))) {
			if id, ok := c.cfg.Projectile.Make(maker, definition, origin, false, 0); ok && id != 0 {
				each = append(each, id)
			}
		}
		if len(each) > 0 {
			eachShot = c.projectiles.FiredAsEach(p, state, int(command.Frame), definition, lifetime, origin, direction, each, cone)
			for i, id := range each {
				c.cfg.Projectile.Show(id)
				c.carryFor(id, eachShot[i], &flight)
			}
			shot, made = eachShot[0], each[0]
		}
	}
	if named && len(each) == 0 {
		count := int(math.RoundToEven(field(state, "m_numProjectilesPerShot", 1)))
		// A volley whose made entity is the drawn shot gets a shot record naming it while the volley state lives, or its component 50
		// stays inert (projectiles.bindOwner): it is made and shown from the throw.
		carried := c.carriedToItsStick(state, definition, &flight, count)
		if carried || c.drawnByItsEntity(state, definition, &flight, count) {
			var assignedID uint32
			// The made entity takes the ID its owner's client predicted its copy under (OwnerLeaseID), so it confirms that copy and is
			// one projectile there, as on every other client. Under an ID of its own it was a second projectile of the definition
			// beside the owner's copy: Echo's Sticky Bombs 0x2CBA were each drawn twice on her own screen (Ashe's Dynamite 0x2533 had it).
			if !c.projectiles.NoOwnerCopy(state) {
				assignedID = c.projectiles.OwnerLeaseID(p, definition, int(command.Frame))
			}
			made, _ = c.cfg.Projectile.Make(maker, definition, origin, true, assignedID)
			if assignedID != 0 && made == 0 {
				return
			}
		}
		shot = c.projectiles.FiredBound(p, state, int(command.Frame), count, definition, lifetime, &origin, &direction, made, cone)
		if made != 0 {
			c.cfg.Projectile.Show(made)
			c.carryFor(made, shot, &flight)
		}
	}
	if shot == nil && projectiles.Sync(state) == projectiles.ShotsOnly {
		if named && c.cfg.Projectile != nil && c.cfg.Projectile.RunsGraphs(definition) {
			// A ShotsOnly volley whose projectile is an entity with graphs of its own (Symmetra's Sentry Turret 0x157E n30 ->
			// 0x2658): that entity is the shot's projectile on every client (projectiles.FiredAs), shown from the throw, so the
			// clients fly and stick the turret they then keep; a record naming no entity left the client a turret it never drew.
			made, _ = c.cfg.Projectile.Make(maker, definition, origin, false, 0)
			if made != 0 {
				shot = c.projectiles.FiredAs(p, state, int(command.Frame), definition, lifetime, origin, direction, made, cone)
				c.cfg.Projectile.Show(made)
			}
		}
		if shot == nil {
			// a ShotsOnly projectile volley sends its shots as the hitscan's do (fire): no projectile entity carries it
			c.projectiles.ShotSeen(p, state, int(command.Frame), origin, direction, cone)
		}
	}
	accuracy := countsForAccuracy(state)
	damaging := (direct != nil && direct.Amount > 0) || (blast != nil && blast.Amount > 0)
	// A volley of several projectiles a shot flies them all in the client's pattern of its muzzle (shotRays): the first is the one
	// the owner's client predicted.
	count := int(math.RoundToEven(field(state, "m_numProjectilesPerShot", 1)))
	rays, ringed := c.serverRays(p, state, direction, count, shotNumber)
	if !ringed {
		rays = c.launchRays(state, SpawnAim(direction), count, shotNumber)
	} // each projectile's start, as its client's (SpawnAim)
	// A volley that leaves an entity where it lands (but the Biotic Field, which the projectiles open) flies its first projectile
	// to leave it, damaging or not.
	leaves, _ := projectiles.LandingOf(state)
	burst := c.readBurst(state)
	damaging = damaging || burst != nil
	var pellets *pelletShot
	if len(rays) > 1 {
		pellets = &pelletShot{}
	}
	parts := c.projectiles.Split(shot)
	for i, ray := range rays {
		own := (*projectiles.Shot)(nil)
		if i < len(parts) {
			own = parts[i]
		}
		if i < len(each) {
			own = eachShot[i]
		}
		// A volley whose projectile is an entity with graphs of its own (Symmetra's Sentry Turret 0x157E n30: sync 0, no damage,
		// no landing spec; its projectile 0x2658 is the turret that sticks) flies its first projectile too: the owner's client
		// makes nothing for a sync-0 volley (projectiles.Fired returns nil), so the server's entity is the only one.
		ownGraphs := (i == 0 && named && c.cfg.Projectile != nil && c.cfg.Projectile.RunsGraphs(definition)) || i < len(each)
		if damaging || own != nil || ownGraphs || (i == 0 && leaves.Definition != 0 && leaves.Definition != guidname.EntityField) {
			r := &Rocket{
				Shooter: p, Body: p.Body(), Maker: maker, Team: p.Team(), Position: place32(origin), Direction: ray, Speed: speed, Velocity: Vec{ray[0] * speed, ray[1] * speed, ray[2] * speed},
				Flight: flight, Left: lifetime,
				Direct: direct, Blast: blast, Shot: own, Index: i, Count: len(rays), Aim: direction, Start: origin, Definition: definition, Leaves: leaves, LeavesOn: landingContacts(state), LeavesUp: landingOrients(state),
				Filter: c.castFilter(state), Accuracy: accuracy, Burst: burst, pellets: pellets,
				Random: uint16(clientRandomIndex(shotSeed(state), shotNumber, i)),
			}
			if byCommands(p) { // flown in its shooter's command frames from the next one (StepShots)
				r.framed, r.frame, r.target = true, int(command.Frame), int(command.Frame)
				r.viewBack = launchViewBack(p, command, c.viewDelay(p, command), state)
			} else {
				r.idle = true // it holds still for the tick it was made in
			}
			if i > 0 && i < len(each) {
				r.Entity = each[i]
			} else if i == 0 && made != 0 {
				r.Entity = made
				r.showAtEnd = r.Flight.Stick == nil && c.unseenInFlight(made) // carried for the named clients alone (carryFor)
				if own != nil {
					own.FinishBound = r.showAtEnd && r.Flight.Explosion != nil
				}
				madeEntityVar(state, r.Entity, c.ownersID(own))
			} else if i == 0 && definition != 0 && c.cfg.Projectile != nil { // its own entity's graphs run on the server too
				r.Entity, _ = c.cfg.Projectile.Make(maker, definition, origin, own != nil, 0)
				if own != nil && r.Entity != 0 && c.cfg.Projectile.RunsGraphs(definition) && !c.graphRunsFuse(definition, &r.Flight, r.Flight.Stick) && !c.waitsForItsStop(definition) {
					// fx3: an entity with a mover is shown from the throw, so what its graph plays in flight reaches every client, not only
					// after a stop (HYPOTHESIS, client unverified); the clients' copies still end with the shot. One without a mover is shown
					// at its end (unseenInFlight). DATA (s181, every m_projectileEntity): the no-mover definitions with graphs that come here are
					// Baptiste's grenade 0x29AD (1C26), whose flight the records' copies draw; the others (0x020D, 0x2CBA, 0x034F, 0x1E60,
					// 0x1E61, Sigma's 0x18B7) are made above, named or drawn (carriedToItsStick, drawnByItsEntity); 0x0045 comes here.
					if c.unseenInFlight(r.Entity) {
						r.showAtEnd = true
					} else {
						c.cfg.Projectile.Show(r.Entity)
					}
				}
				madeEntityVar(state, r.Entity, c.ownersID(own))
			}
			c.rockets = append(c.rockets, r)
			if accuracy {
				p.Stats().Shot(false) // each projectile is a shot; it counts as a hit when it lands on someone (countHit)
			}
		}
	}
}

// unseenInFlight says a projectile's server entity that no shot record names must not be shown during its flight: it has no
// movement component, so no client can be told it moves. CODE: unnamed, its component 50 stays inert (+0x76 clear:
// returns; only sets it, from a record), and the place a client draws it from is that flight
// state's, the create's place. Sigma's Accretion 0x18B7 (0x1BBB n9; graph 1EB9, whose
// Start blasts n60 and searches n77) stood as a second rock at her hand on every client while her copy flew (s161b; it is now
// the drawn shot, drawnByItsEntity). It is shown where the flight ends (Rocket.showAtEnd), or at its stop (stick, keepStopped).
func (c *Combat) unseenInFlight(id uint32) bool {
	m, ok := c.cfg.Projectile.(ProjectileMovers)
	return ok && !m.Moves(id)
}

// launchViewBack is how many frames behind each step of its flight a projectile's shooter's client casts at the other bodies: the view
// delay of the launch, whole milliseconds and no more than the time of its frame, for a volley the client predicts, else none. CODE: the
// flight entry's +0x70 (: min(round(1000 * delay), 16 * frame), and 0 unless m_localPrediction is set and the shooter is the local
// player), fixed at the launch. delay is the launch's view delay held to the rewind cap (Combat.viewDelay).
func launchViewBack(p Combatant, command commands.Command, delay float64, state *runtime.State) float64 {
	if !projectiles.Classify(state).Predicted {
		return 0
	}
	ms := float64(p.Quanta()) / 1000
	if ms <= 0 {
		return 0
	}
	return min(math.Round(1000*delay), ms*float64(command.Frame)) / ms
}

// waitsForItsStop says a client-copied projectile's entity is first shown where it stops (stick), not from the throw: its graphs run nothing
// in flight, so nothing is lost, and this entity, unnamed in any record and with no movement component, stays
// on every client at the place of its create. Hanzo's Sonic Arrow 0x020D/0x0149 (graph 0x00C3, entries only 0x5D4 and 0x3F): shown from the
// throw, its sonar's effects (n18 0x2FE, n15 0x295) played at his bow while the server's search stood where the arrow landed.
func (c *Combat) waitsForItsStop(definition uint64) bool {
	w, ok := c.cfg.Projectile.(ProjectileWaits)
	return ok && w.WaitsForStop(definition)
}

// drawnByItsEntity says a volley's first projectile is shown by the server's made entity, named in the shot record. Either a held-hit bomb
// whose graph runs its fuse (Echo's Sticky Bomb 0x2CBA), or a one-projectile volley with no owner's copy (m_localPrediction off) whose entity runs
// graphs: Moira's orbs 0x1E60/0x1E61, Orisa's Halt! 0x172C, Hanzo's 0x34F, Sigma's Accretion 0x18B7, which are all there are (data sweep,
// and Ball's mines, the Translocator and the turret, whose every projectile is its entity: eachIsItsEntity, FiredAs). CODE: named, its component 50 reads its
// owner, which flow 0x6B's provider and the team getter read (all these effects' renderers swap on that flow: the orbs'
// 0x1F8E, 0x1F7C, tethers 0x1F8F, 0x1F90, 0x1F7D, 0x1F7E), and it flies: leaves an unnamed one, and the place
// the client draws a projectile entity from is that flight's state. So an unnamed one stands where it was made, and all that
// starts at it stays there: the orbs' tethers (STUStatescriptStateBeamEffect in 0x1101/0x1102, from #40, the sender of the aura: this entity). A second
// entity, the bare copy showOthers makes instead, carries the look but no tether.
// Sigma's Accretion 0x18B7 (0x1BBB n9, graph 1EB9) is of the same kind with an explosion, which its client plays from the finish the shot's
// end sends the entity (Projectiles.end). Drawn by a bare copy instead, her own client drew the rock at its first-person scale for the whole
// flight: the copy ran no 1EB9, whose networked n12 (ChaseVar #154 0 to 1 in 0.25 s) holds n22 (ClientOnlyController), whose client-only
// n16/n13-n15 set that scale (STUConfigVarFirstToThirdPersonScaleFactor * 0.38) and n8 (DataFlowMapping, owner) blends it to full (user,
// 2026-12-07: "sigs rock being too small and going too fast on the players view not what other people see"; sg1/sg2 grabs: about 1 m
// against 3 m).
func (c *Combat) drawnByItsEntity(state *runtime.State, definition uint64, f *Flight, count int) bool {
	if projectiles.Sync(state) != projectiles.Predicted || c.cfg.Projectile == nil || !c.cfg.Projectile.RunsGraphs(definition) {
		return false
	}
	return (c.projectiles.NoOwnerCopy(state) && count <= 1 && !c.eachIsItsEntity(state, definition, f)) ||
		(count <= 1 && c.graphRunsFuse(definition, f, f.Stick))
}

// carryFor keeps a made entity whose flight ends in a stick from the clients its shot's records do not name (entities.Set.CarryFor). A flight with no
// stick and a movement component (Moira's orbs, Hanzo's 0x34F) stays shown to all: nothing says when it stops, and its entity may run its effects
// all through the flight.
// One with no movement component (Sigma's 0x18B7) is carried too, as an unnamed client would draw it still at the throw (unseenInFlight), and
// shown to all where its flight ends (Rocket.showAtEnd).
func (c *Combat) carryFor(id uint32, shot *projectiles.Shot, f *Flight) {
	carries, ok := c.cfg.Projectile.(ProjectileCarries)
	if !ok || shot == nil || (f.Stick == nil && !c.unseenInFlight(id)) {
		return
	}
	var slots []int
	for _, named := range slices.Concat(shot.BoundIDs, shot.SeenIDs) {
		if named[1] == id {
			slots = append(slots, int(named[0]))
		}
	}
	carries.CarryFor(id, slots)
}

// carriedToItsStick says the one projectile of a volley sticks and its made entity runs graphs, so the entity is named in the shot record too:
// a no-mover entity (no component 28, no movement records) moves on a client only by its component 50, which is inert until a record names it
// (bindOwner) and which the record must name while the volley state lives. Named, it flies and sticks by and Stuck records carry it on
// a moving foe. Unnamed it stood at its create (Pulse 0x0045's 8 m warning, 0x0C1B CO n7/n8; Sonic's 0x020D). A volley whose flight explodes it
// (an explosion and a fuse after the stick) is not carried: a client plays the blast on the release of a copy (Projectiles.end), and a bound
// entity gets none, so the copy is the drawn shot and the entity is not shown in flight (unseenInFlight). Bound next to the copy, the entity
// was a second projectile of the same definition on every client: Tracer's Pulse Bomb 0x0045 drawn twice. One that stays stuck (fuse 0) is
// never exploded by its flight: its graph plays its blast (Junkrat's Concussion Mine 0x0F9B, 0x096B n23/n24/n28, set off by its owner), so it
// is carried, the one projectile on every client; left to the general path it was the copy plus its shown entity, two mines on each client.
func (c *Combat) carriedToItsStick(state *runtime.State, definition uint64, f *Flight, count int) bool {
	return projectiles.Sync(state) == projectiles.Predicted && c.cfg.Projectile != nil && c.cfg.Projectile.RunsGraphs(definition) && count <= 1 &&
		f.Stick != nil && (f.Explosion == nil || f.Stick.Fuse == 0) && !c.projectiles.NoOwnerCopy(state)
}

// eachIsItsEntity says every projectile of the volley is a made entity of its own, as Symmetra's turret is (FiredAs): its owner makes no copy
// (m_localPrediction off), the definition runs graphs, and the flight stops for good at its stick (fuse 0, no explosion block), after which only the
// graph goes on. DATA (all volleys with no owner's copy): Wrecking Ball's mines 0x2578 (0x1517 n8, n20, n33: 6, 8 and 1 a shot) and Sombra's
// Translocator 0x1575 (0x0C19). Each mine's graph 0x151A arms, floats and explodes on its own; with one entity per volley and bare copies for
// the rest, 12 of 15 ran nothing and the 3 that ran were never named in a record.
func (c *Combat) eachIsItsEntity(state *runtime.State, definition uint64, f *Flight) bool {
	return projectiles.Sync(state) == projectiles.Predicted && c.projectiles.NoOwnerCopy(state) && c.cfg.Projectile != nil &&
		c.cfg.Projectile.RunsGraphs(definition) && f.Explosion == nil && f.Stick != nil && f.Stick.Fuse == 0
}

// madeEntityVar writes the server's own entity of the shot to the volley's made-entity variable (m_out_ProjectileID) in place of the
// placeholder the volley wrote when it began (nodes.WeaponVolley.madeEntity), so the graph's later reads of it reach the entity
// whose graphs run: Orisa's Halt! 0x0CCB n31 asks whether #5875 exists and n26 sends it message 0x3F, which the orb's graph
// 0x0CCC n0 takes to begin its pull (n4 -> n1 -> n12 -> n19 -> PhysicsExplosion n11). No entity (0) leaves the placeholder.
// owners is the id the owner's client gave its own copy (ownersID, 0 for none): the owner's frames carry that id for the server's
// (runtime.Component.SetOwnerID, driver's ownersMadeVars).
func madeEntityVar(state *runtime.State, id, owners uint32) {
	if id == 0 || state == nil || state.Inst == nil {
		return
	}
	state.Inst.Comp.SetOwnerID(id, owners)
	if target, ok := expr.Lvalue(state.Node.Field("m_out_ProjectileID")); ok {
		state.Inst.WriteNextFrame(target, true, expr.Entity{ID: id}) // queued, as the client's spawn write (WriteNextFrame)
	}
}

// ownersID is the id the owner's client gave its own copy of the shot's first projectile: the id of its lease for the frame it
// fired in, which the volley's callback
// writes into the made-entity variable on that client. 0 for a shot its client makes no leased copy of (a server
// shooter's, a Local one).
func (c *Combat) ownersID(shot *projectiles.Shot) uint32 {
	if shot == nil || shot.Server || shot.Local || shot.Player == nil || c.projectiles == nil {
		return 0
	}
	if ids := c.projectiles.LeaseIDs(shot.Player, shot.Definition, shot.Frame, shot.Count); len(ids) > 0 {
		return ids[0]
	}
	return 0
}

// projectileDefinition is the definition the volley's projectile entity names, or the class default a literal that stores
// none stands for (projectiles.NamelessDefinition); false when it names none.
func projectileDefinition(state *runtime.State) (uint64, bool) {
	entity, _ := state.Node.Field("m_projectileEntity").(data.Object)
	if def := entity["m_entityDef"]; def != nil {
		if asset, ok := state.Evaluate(def, false).(expr.Asset); ok && asset.GUID != 0 {
			return asset.GUID, true
		}
	}
	if nameless := projectiles.NamelessDefinition(state); nameless != 0 {
		return nameless, true
	}
	return 0, false
}

// contactSetOf is the low word of the contact set the volley's projectile definition shows its hits by (Package.ContactSet):
// its STUProjectileVisualComponent m_contactSet (the rifle's 0x3D4: 0x012000000000030D), 0 when it names none.
func (c *Combat) contactSetOf(state *runtime.State) uint16 {
	definition, ok := projectileDefinition(state)
	if !ok || c.cfg.Graphs == nil {
		return 0
	}
	e, _ := c.cfg.Graphs.Definition(definition)
	return uint16(data.GUID(e.ComponentFields["STUProjectileVisualComponent"]["m_contactSet"]))
}

// blastContactSetOf is the contact set a victim of the volley's explosion is told (Package.ContactSet): its projectile
// definition's m_explosionGetHitContactSet (Pharah's rocket, Junkrat's grenade, Helix: 0x0120000000000015), else its
// m_contactSet. HYPOTHESIS from the field's name that retail names it in a blast's 25000: with 0 a splash victim heard no
// impact (player report 2026-12-04, "you can't tell when you are being hit").
func (c *Combat) blastContactSetOf(state *runtime.State) uint16 {
	definition, ok := projectileDefinition(state)
	if !ok || c.cfg.Graphs == nil {
		return 0
	}
	e, _ := c.cfg.Graphs.Definition(definition)
	visual := e.ComponentFields["STUProjectileVisualComponent"]
	if set := uint16(data.GUID(visual["m_explosionGetHitContactSet"])); set != 0 {
		return set
	}
	return uint16(data.GUID(visual["m_contactSet"]))
}

// muzzleSpread is a fan muzzle's m_spread in degrees, 15 when it writes none (the model's +0x28); 0 for any other muzzle.
func muzzleSpread(state *runtime.State) float64 { return fanField(state, "m_spread", 15) }

// muzzleRotation is a fan muzzle's m_angleToRotateInDegrees in degrees, 90 when it writes none (the model's +0x2C;
// the Eradicator's 0x0D9E n14): how far the fan's axis is turned about the aim from the horizontal "right" of the view (90: the
// axis is the view's vertical, so the fan opens sideways; 0 would open it up and down).
func muzzleRotation(state *runtime.State) float64 {
	return fanField(state, "m_angleToRotateInDegrees", 90)
}

// gunPoint is the hard point a ShotLiner's shot leaves from: for a bot, the fire-control entry the volley's m_aimID (+0x118) names,
// else the volley's muzzle. CODE: the volley's start evaluates m_aimID into the volley's +0x1F8 only when the
// shooter is a bot, and Volley_shoot takes the shot's origin from the aim record of that id
// ; the bot branch of the weapon aim sets record i's origin to entry i's hard point.
// INFERRED: an entry that names no hard point (the common hero bots' 01853) leaves the muzzle; the client's reading of that case
// was not read. OPEN: id 0 is the same code path, so entry 0 should win over the muzzle too, but Torbjorn's turret
// (entry 0 hard point 0x01, muzzle variable #6973 between its barrels) then loses every other shot in
// TestTorbjornsTurretShootsAnEnemyInRange; not understood, so id 0 keeps the muzzle.
func gunPoint(p Combatant, state *runtime.State, aimID int) uint64 {
	if bot, ok := p.(FireControlled); ok && aimID != 0 {
		if point := bot.FireControlPoint(aimID); point != 0 {
			return point
		}
	}
	return MuzzleHardPoint(state)
}

const aimIDField = "m_aimID"

// MuzzleHardPoint is the hard point the volley's first muzzle names (m_projectileLaunch's m_muzzles, an
// STUStatescriptWeaponVolleyMuzzle's m_hardPoint, evaluated now: a training bot's weapon 0BA3 names its variable #1B3D,
// which its graph turns between the two guns' hard points before each volley); 0 for a volley that names none. After
// commit 3f81ba07.
func MuzzleHardPoint(state *runtime.State) uint64 {
	muzzle, _ := state.Node.Field("m_projectileLaunch").(data.Object)
	muzzles := data.Lst(muzzle["m_muzzles"])
	if len(muzzles) == 0 {
		return 0
	}
	cfg := data.Obj(muzzles[0])["m_hardPoint"]
	if cfg == nil {
		return 0
	}
	if hard, ok := state.Evaluate(cfg, false).(expr.Asset); ok {
		return hard.GUID
	}
	return 0
}

func fanField(state *runtime.State, name string, def float32) float64 {
	muzzle := muzzleOf(state, stuname.STUStatescriptWeaponVolleyLaunchUniformSpread)
	if muzzle == nil {
		return 0
	}
	return float64(ringFloat(state, muzzle[name], def))
}

// fan is the directions of count projectiles of one shot, as the client lays them (its spread model for the fan muzzle,
// STUStatescriptWeaponVolleyLaunchUniformSpread, for the model's slot 6, which the client's projectile aim solver
// applies to each projectile of a shot): the axis is the aim crossed with the world's up (the horizontal right of the view;
// (1,0,0) when the aim is vertical), turned about the aim by rotation degrees; projectile k of n is the aim turned about
// that axis by (2k/(n-1) - 1) * spread/2 degrees (0 when n is 1). So the projectiles are spread evenly over spread degrees
// in all, the first at one edge of the fan, the last at the other, and for a rotation of 90 degrees the middle one on the
// aim. The first is the one the owner's client predicts. The turn is right-handed (Rodrigues).
func fan(aim Vec, count int, spread, rotation float64) []Vec {
	if count <= 1 || spread == 0 {
		return []Vec{aim}
	}
	axis := vec.Cross(aim, Vec{0, 1, 0})
	if vec.Dot(axis, axis) < 1e-6 {
		axis = Vec{1, 0, 0}
	} else {
		axis = vec.Normalize(axis)
	}
	axis = turnAbout(axis, aim, rotation*math.Pi/180)
	out := make([]Vec, count)
	for k := range out {
		angle := (2*float64(k)/float64(count-1) - 1) * spread * 0.5 * math.Pi / 180
		out[k] = turnAbout(aim, axis, angle)
	}
	return out
}

// turnAbout is v turned about the unit axis by angle radians, right-handed (the client's Vector_RotateAxisAngle).
func turnAbout(v, axis Vec, angle float64) Vec {
	cos, sin := math.Cos(angle), math.Sin(angle)
	along := (1 - cos) * vec.Dot(axis, v)
	side := vec.Cross(axis, v)
	return Vec{
		v[0]*cos + side[0]*sin + axis[0]*along,
		v[1]*cos + side[1]*sin + axis[1]*along,
		v[2]*cos + side[2]*sin + axis[2]*along,
	}
}

// volleySyncNone is the WeaponVolley sync mode m_synchronization (STUWeaponSynchronizationType, stock +0x220) whose shots make no projectile entity:
// mode 3, "none".
const volleySyncNone = 3

// unsynced reports whether a volley writes sync mode 3 (volleySyncNone). Such a shot has no projectile entity, and the
// client's deflection take test hands the projectile's ENTITY to the state's filter (m_filter, +0x120, vcall
// +0x150; its one mask m_acceptRelativeBitmask = 2 asks for an enemy entity), so no deflection takes it: HYPOTHESIS (hk11), the filter's
// answer for an absent entity is not read. MEASURED (graph cache): 3 of the install's 107 volleys write mode 3 (0x44 n36,
// 0x45 n0 Death Blossom, 0x304 n29); every weapon a Defense Matrix or Deflect is known to take writes 0 or 1. Refuted by a
// retail Death Blossom that a Defense Matrix or Deflect stops.
func unsynced(state *runtime.State) bool {
	return state != nil && int(field(state, "m_synchronization", 0)) == volleySyncNone
}

// firesWhileDead reports whether a shot's state is a volley whose shots leave though its owner is dead (nodes.WeaponVolley).
func firesWhileDead(s *runtime.State) bool {
	v, ok := s.H.(interface{ FiresWhileDead() bool })
	return ok && v.FiresWhileDead()
}
