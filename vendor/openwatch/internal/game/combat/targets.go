// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"iter"
	"math"
	"slices"
	"sync"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/vec"
)

// Target is a body that can be hit: a player's, a training bot's or a body pet's, in its model's hit volumes or, for a model
// with none, as a capsule.
type Target struct {
	Entity uint32
	Team   int
	Feet   Vec
	Height float64
	Radius float64
	Eye    float64
	// Volumes are the body's hit volumes in its own frame, turned by Yaw (radians); none: the capsule above is the body, its
	// head from HeadBelow under the eye up.
	Volumes []Volume
	Yaw     float64
	// Turn is the whole rotation (x, y, z, w) of a body with more to it than Yaw: a barrier held at a bone tilts with its holder's aim. All
	// zero: about +Y by Yaw. Set, it is the body's frame and Yaw is only the way it faces.
	Turn      [4]float64
	HeadBelow float64
	// HeadCrit is the crit multiplier of the head of a body without volumes: its definition's crit table at the identifier
	// table's critical region (combat.critical_region), the part label the capsule's head stands for. 0: none.
	HeadCrit float64
	// Player is the player whose body it is (nil for a bot), Bot the bot (nil for a player). A body pet has its master as Player,
	// for the team and the credit, so a master who drives is there twice: as the pet, and as the body left behind, whose Pet is
	// false.
	Player Combatant
	Bot    *bots.Bot
	// Pet says the body is a pet's: its health, its statescript (PetScript) and its death are its own, and a hit on it does not
	// hurt, deplete or kill Player.
	Pet       bool
	PetScript func() *driver.BodyScript
	// Master is whose pet a made entity is (MadeTargeter: the player entity), 0 for a body: its strikes reach the entity through a
	// Phase Out (ownsMade).
	Master uint32
	// Mover takes the target's knockbacks; nil for a training bot.
	Mover *mover.Mover
	// Hull is where a ray first meets a made entity's model shapes within reach (MadeTargeter), and where it leaves a hit volume
	// it starts inside; nil for a body, which is its volumes or its capsule.
	Hull func(origin, direction Vec, reach float64) (distance float64, ok bool)
	// HullGrown is where a projectile of the radius grow first meets the made entity's hit volumes, each grown by it as a body's
	// are (TraceGrown), and where it leaves one it starts inside; nil when it has none. Its model's physics shapes stay thin, as the walls do in the projectile sweep.
	HullGrown func(origin, direction Vec, reach, grow float64) (distance float64, ok bool)
	// EndsPierce reports that a made entity's answer to the shot's cast (the receiver result, MadeTargeter) lacks the bit 0x2:
	// a projectile that hits it finishes there whatever its pierce count. CODE: the projectile's entity hit takes the
	// sweep's answer and, with hits to spare, still
	// finishes (+0x361 = 1) unless it bounced or the answer has 0x2. MEASURED (receivers): a barrier answers a
	// foe 7 (0x2: Fire Strike, pierce 999 and the default filter, flies through it) and 1 to the filter 0x...123 (Mei's stream,
	// pierce 99: it stops at an enemy's barrier). A body's answer (receiver 0x16: 13) is not applied (false): Fire Strike's
	// pierce goes through bodies in retail, so the bodies' value in the sweep is not the receiver's alone (not read).
	EndsPierce bool
	// Holder is the entity an Attach holds a made entity on (a barrier at its holder's bone), 0 for a free one: a shot meets it where
	// its holder is rewound to (heldSeen).
	Holder uint32
	// Keeper is the state that keeps a made target alive.
	Keeper *runtime.State
}

// MadeTargeter is an arena whose made entities with health a shot's cast meets at their model's shapes (a barrier, a turret),
// after commit c6a7e5c6 (combat.PetTargeter, match/pettargets.go): the ones the cast filter asset
// counts for the caster (the body that fired), each a Pet target with its master's team and its Hull; not those that
// meet no cast now.
type MadeTargeter interface {
	MadeTargets(filter uint64, caster uint32) []Target
}

// MadePlacer is an arena that says where the made entities a shot's cast can meet stand, each tick: their places are kept as a body's
// are, so that a shot meets a moving barrier where its shooter's client drew it (seen).
type MadePlacer interface {
	MadePlaces() []Target
}

// SeenPlacer is an arena that knows a body as one player's client has it, from the records that reached that client: what its client
// drew at viewTick. False when it knows nothing of that body for that player.
type SeenPlacer interface {
	SeenFeet(viewer Combatant, entity uint32, viewTick float64) (Vec, bool)
}

// SeenRecorder is a SeenPlacer that also says which records the viewer's client posed the body from at viewTick: the ticks of the
// two it blended and the later's share (from == to: that one whole). The client's sampler blends the whole movement state, not the
// place alone: the orientation (+80, nlerp the short way: both, set by
// ), the aim pitch (+66) and the place by the share, and the flag word (+0, the crouch 0x2 among it) from the earlier record
// ; within match.record_whole_share of one record that one whole. The step's rewind keeps the whole
// sampled state for the entity.
type SeenRecorder interface {
	SeenRecords(viewer Combatant, entity uint32, viewTick float64) (from, to int, share float64, ok bool)
}

// seenDrift is how far, in metres, a client's records may put a body from the server's kept place and be believed. Which records
// arrived is the client's word (its acknowledgements), and a client that claims to have missed them would get to shoot where a body
// was. 6 lost frames in a row at a turn, at 5.5 m/s, come to about 0.5 m.
const seenDrift = 0.6

// seenBy is seen, at the place the viewer's own client drew the target (SeenPlacer): a frame lost on the way to one client leaves it a
// straight line over the gap, which the server's place of that tick is not. A body the viewer's own client knocked is rewound
// like any other: CODE, that client's knock puts the push in the victim mover's push array
// , and the one drain of that array, takes only the local player's possessable
// , so the client never runs its knock on another body and draws it from the records behind its view
// delay. Testing such a body where it was now (PR #283) missed a moving or air-strafing one by the view delay's travel.
func (c *Combat) seenBy(viewer Combatant, t Target, viewTick float64) Target {
	floor, floored := 0.0, false
	if comp := c.targetComponent(t); comp != nil { // STUStatescriptActionBlockRewinding raises the earliest sample time.
		floor, floored = float64(comp.RewindFloor), true
	}
	if t.Holder != 0 && len(c.history[t.Holder]) > 0 {
		if floored {
			viewTick = max(viewTick, floor)
		}
		return c.heldSeen(viewer, t, viewTick)
	}
	// a record of tick N trails the kept places by the shown lag: the body the viewer drew at viewTick is the one kept lag ticks
	// before, which a fast body (a dash) is more than seenDrift from
	lag := 0
	if c.cfg.ShownLag != nil {
		lag = c.cfg.ShownLag(viewer, t.Entity)
	}
	if floored { // the kept place read, lag ticks under the view, stays at or over the floor (review of #406)
		viewTick = max(viewTick, floor+float64(lag))
	}
	shown := c.seenAt(t, viewTick-float64(lag))
	placer, ok := c.cfg.Arena.(SeenPlacer)
	if !ok || viewer == nil {
		return shown
	}
	// A target with a Hull keeps it where seenAt shifted it: none takes this path, as SeenFeet knows bodies and training bots and a Hull
	// is a made entity's that is no body (MadeTargets). One that did would need shiftedHull to the place and turn set here.
	if feet, known := placer.SeenFeet(viewer, t.Entity, viewTick); known && vec.Length(vec.Sub(feet, shown.Feet)) <= seenDrift {
		if records, ok := placer.(SeenRecorder); ok {
			if from, to, share, ok := records.SeenRecords(viewer, t.Entity, viewTick); ok {
				shown = c.heldPose(shown, from-lag, to-lag, share)
			}
		}
		shown.Feet = feet
	}
	return shown
}

// heldPose is the target turned and in the stance of the records its viewer's client posed it from (SeenRecorder): the turn blended
// between the kept ticks from and to by share, as the client blends the records' orientations, and the height, eye and hit volumes of
// from, whose flags (the crouch) the client's blend keeps. Unchanged when either tick is no longer kept.
func (c *Combat) heldPose(t Target, from, to int, share float64) Target {
	a, b := c.keptAt(t.Entity, from), c.keptAt(t.Entity, to)
	if a == nil || b == nil {
		return t
	}
	t.Yaw = a.yaw + math.Remainder(b.yaw-a.yaw, 2*math.Pi)*share // the short way round, as seenAt
	t.Turn = blendTurn(a.turn, b.turn, share)
	t.Height, t.Eye, t.Volumes = a.height, a.eye, a.volumes
	return t
}

// keptAt is the body's kept entry of the tick, nil when none is.
func (c *Combat) keptAt(entity uint32, tick int) *historyEntry {
	history := c.history[entity]
	history = history[max(0, len(history)-History):]
	if i, found := slices.BinarySearchFunc(history, tick, func(e historyEntry, tick int) int { return e.tick - tick }); found {
		return &history[i]
	}
	return nil
}

// VolumeArena is an arena that knows a training bot's hit volumes: its body's model's (graph.Body.Model, package models) under
// the pose its graphs have it in, in the body's frame. A bot it gives none is its mover's capsule. After
// commit 3f81ba07.
type VolumeArena interface {
	BotVolumes(b *bots.Bot) []Volume
	// BodyVolumes are the hit volumes of a player's body or a body pet (the entity, of the definition body) under the pose its
	// graphs have it in, in its frame; none: its mover's capsule.
	BodyVolumes(entity uint32, body uint64) []Volume
	// CrouchedVolumes are the hit volumes of a crouched body of the definition whose eye sinks by drop; none: BodyVolumes.
	CrouchedVolumes(entity uint32, body uint64, drop float64) []Volume
}

// Segment is the capsule's segment (from the feet to the top, a radius in from both ends).
func (t Target) Segment() (Vec, Vec) {
	x, y, z := t.Feet[0], t.Feet[1], t.Feet[2]
	return Vec{x, y + t.Radius, z}, Vec{x, y + max(t.Radius, t.Height-t.Radius), z}
}

// targets are the bodies that can be hit: for each connected player in the world the pet they drive and then their own body (one
// left behind can be hit too, as far as its graph's holds let it), then the body pets nobody drives, then the bots. The order
// counts: a search by slot takes the first match, which is the driven pet.
func (c *Combat) targets() []Target {
	return c.appendTargets(make([]Target, 0, c.targetCount))
}

// eachTarget walks targets() from a list of the room's, which goes back when the walk ends: a loop that keeps no target after
// it. A walk inside the walk takes a list of its own. MEASURED 2026-12-19, e2e TestPerfFight at 60 s: a list a call was 47 MB
// of the fight's allocation.
func (c *Combat) eachTarget() iter.Seq[Target] {
	return func(yield func(Target) bool) {
		room := targetRoom.Get().(*[]Target)
		list := c.appendTargets((*room)[:0])
		defer func() {
			clear(list) // no body is kept by the room
			*room = list[:0]
			targetRoom.Put(room)
		}()
		for _, t := range list {
			if !yield(t) {
				return
			}
		}
	}
}

// targetRoom are lists for eachTarget, fly and projectileDeflector: a pool, as combat may be asked from more than one goroutine.
var targetRoom = sync.Pool{New: func() any { return new([]Target) }}

func (c *Combat) appendTargets(found []Target) []Target {
	for _, p := range c.cfg.Arena.Combatants() {
		if !(p.HasBody() && p.Spawned() && p.Connected()) {
			continue
		}
		entity, definition, feet, crouched := p.Body(), p.BodyGUID(), p.Feet(), p.Crouched()
		var own *mover.Mover
		if b, ok := p.(Bodied); ok {
			own = b.BodyMover()
		}
		mv, pet := own, false
		var petScript func() *driver.BodyScript
		if d, ok := p.(Driver); ok {
			if drive, driving := d.Driving(); driving {
				entity, definition, feet, crouched, mv, pet = drive.Entity, drive.Body, drive.Feet, drive.Crouched, drive.Mover, true
				petScript = func() *driver.BodyScript { return drive.Script }
			}
		}
		if t, ok := c.capsule(Target{Entity: entity, Team: p.Team(), Player: p, Pet: pet, PetScript: petScript, Mover: mv},
			definition, feet, crouched); ok {
			found = append(found, t)
		}
		if pet { // the body left behind
			if t, ok := c.capsule(Target{Entity: p.Body(), Team: p.Team(), Player: p, Mover: own}, p.BodyGUID(), p.Feet(), p.Crouched()); ok {
				found = append(found, t)
			}
		}
	}
	for _, pet := range c.pets() {
		bp, ok := pet.(BodyPet)
		if !ok || bp.PetDriven() {
			continue
		}
		feet, body, crouched, stands := bp.PetBody()
		if !stands { // most made entities are no body: their masters are not looked up
			continue
		}
		master, has := c.combatantOf(bp.MasterEntity())
		team, teamKnown := -1, false
		if has && master.HasBody() && master.Spawned() && !master.Gone() {
			team, teamKnown = master.Team(), true
		} else {
			master = nil
		}
		// A graph-created hero can be owned by the game mode. Its authored
		// component-26 team gives it the same body target as a player's pet,
		// without requiring a fictitious player owner.
		if own, ok := pet.(interface{ TeamIndex() (int, bool) }); ok {
			if index, given := own.TeamIndex(); given {
				team, teamKnown = index, true
			}
		}
		if !teamKnown {
			continue
		}
		var mv *mover.Mover
		if m, ok := pet.(interface{ Mover() *mover.Mover }); ok {
			mv = m.Mover()
		}
		if t, ok := c.capsule(Target{Entity: pet.Entity(), Team: team, Player: master, Pet: true, PetScript: pet.Script, Mover: mv},
			body, feet, crouched); ok {
			found = append(found, t)
		}
	}
	volumes, _ := c.cfg.Arena.(VolumeArena)
	for _, b := range c.cfg.Arena.Bots() {
		data, known := c.cfg.Movers.Find(b.Body, c.cfg.Log)
		if !known {
			continue
		}
		t := Target{Entity: b.Entity, Team: b.Team, Feet: b.Position, Height: data.StandHeight, Radius: data.StandRadius, Eye: data.Eye,
			Bot: b, Yaw: botYaw(b), HeadCrit: c.headCrit(b.Body)}
		if volumes != nil {
			t.Volumes = volumes.BotVolumes(b)
		}
		found = append(found, t)
	}
	below := c.headBelow()
	for i := range found {
		found[i].HeadBelow = below
	}
	c.targetCount = len(found)
	return found
}

// headBelow is how far under the eye the head of a body without hit volumes starts (the client-constants table's
// combat.head_below, through Names; 0 without names).
func (c *Combat) headBelow() float64 {
	if c.cfg.Names == nil {
		return 0
	}
	return c.cfg.Names.HeadBelow()
}

// critsOf is the crit table of a body's definition (CritTableOf on the combat's graph data), read once per definition.
func (c *Combat) critsOf(body uint64) CritTable {
	if table, read := c.crits[body]; read {
		return table
	}
	if c.crits == nil {
		c.crits = map[uint64]CritTable{}
	}
	c.crits[body] = CritTableOf(c.cfg.Graphs, body)
	return c.crits[body]
}

// headCrit is the crit multiplier of a body's capsule head (Target.HeadCrit); 0 without names.
func (c *Combat) headCrit(body uint64) float64 {
	if c.cfg.Names == nil {
		return 0
	}
	return c.critsOf(body)[c.cfg.Names.CriticalRegion()]
}

// capsule gives a target its place and the size its definition has standing or crouched. False when the definition has no mover,
// and so no capsule.
func (c *Combat) capsule(t Target, body uint64, feet Vec, crouched bool) (Target, bool) {
	data, known := c.cfg.Movers.Find(body, c.cfg.Log)
	if !known {
		return t, false
	}
	t.Feet, t.Height, t.Radius, t.Eye = feet, data.StandHeight, data.StandRadius, data.Eye
	t.HeadCrit = c.headCrit(body)
	if crouched { // the radius stays the standing one
		t.Height, t.Eye = data.CrouchHeight, data.EyeCrouched
	}
	if volumes, ok := c.cfg.Arena.(VolumeArena); ok && t.Mover != nil {
		t.Yaw = float64(t.Mover.Yaw) * 2 * math.Pi / 65536
		if crouched {
			t.Volumes = volumes.CrouchedVolumes(t.Entity, body, data.Eye-data.EyeCrouched)
		}
		if len(t.Volumes) == 0 {
			t.Volumes = volumes.BodyVolumes(t.Entity, body)
		}
	}
	return t, true
}

// vitalsOf is the target's health, made at full the first time it is asked for.
func (c *Combat) vitalsOf(t Target) *Vitals {
	if v := c.vitals[t.Entity]; v != nil {
		return v
	}
	var v *Vitals
	if t.Pet {
		for _, pet := range c.pets() {
			if pet.Entity() == t.Entity {
				pools, _ := pet.PetPools()
				return c.vitalsFor(t.Entity, pools)
			}
		}
	}
	if t.Bot != nil {
		v = NewVitals(t.Entity, t.Bot.Health, 0, 0)
	} else {
		pools := t.Player.Pools()
		v = NewVitals(t.Entity, pools[0], pools[1], pools[2])
	}
	c.vitals[t.Entity] = v
	c.vitalOrder = append(c.vitalOrder, t.Entity)
	return v
}

// VitalsAt is the health record of a body, a training bot or a pet that can be hurt now (a target), made at full when it has
// none yet, as the first hit makes it; nil for any other entity. A graph that asks a target's health before anything hurt it
// reads it full: before, the answer was none, which a switch on it (Zenyatta's Orb of Discord 0x176 n16 "the target's health
// <= 0") took without polling it, so it never saw the target die.
func (c *Combat) VitalsAt(entity uint32) *Vitals {
	if v := c.vitals[entity]; v != nil {
		return v
	}
	for t := range c.eachTarget() {
		if t.Entity == entity {
			return c.vitalsOf(t)
		}
	}
	return nil
}

// VitalsOf is the health of a player's body, made at full when it has none yet.
func (c *Combat) VitalsOf(p Combatant) *Vitals {
	if VitalsByList {
		return c.vitalsByList(p)
	}
	// The record of the first target targets lists for the player, found without making the list: the scripts ask it of a bot's own body
	// thousands of times a second, and the whole list (with every body's hit volumes) was 7% of a match's update. Only the player's own bodies
	// come first in the list with the player as theirs; the list is made after all only when none of them is a target (a pet, say).
	for _, o := range c.cfg.Arena.Combatants() {
		if o.Slot() != p.Slot() || !(o.HasBody() && o.Spawned() && o.Connected()) {
			continue
		}
		entity, body, pet := o.Body(), o.BodyGUID(), false
		if d, ok := o.(Driver); ok {
			if drive, driving := d.Driving(); driving {
				entity, body, pet = drive.Entity, drive.Body, true
			}
		}
		if _, known := c.cfg.Movers.Find(body, c.cfg.Log); known {
			return c.vitalsOf(Target{Entity: entity, Team: o.Team(), Player: o, Pet: pet})
		}
		if pet {
			if _, known := c.cfg.Movers.Find(o.BodyGUID(), c.cfg.Log); known {
				return c.vitalsOf(Target{Entity: o.Body(), Team: o.Team(), Player: o})
			}
		}
	}
	return c.vitalsByList(p)
}

// vitalsByList is VitalsOf by the whole list of targets, as it was.
func (c *Combat) vitalsByList(p Combatant) *Vitals {
	for t := range c.eachTarget() {
		if t.Player != nil && t.Player.Slot() == p.Slot() {
			return c.vitalsOf(t)
		}
	}
	return nil
}

// VitalsByList makes VitalsOf make the whole list of targets, as it did: for the tests that show the shortcut finds the same record.
var VitalsByList bool

func sameShooter(t Target, shooter Combatant) bool {
	return (t.Player != nil && t.Player.Slot() == shooter.Slot()) || t.Entity == shooter.Body()
}

// enemies are the living bodies the shooter may hit: not their own, not an ally's (everyone's an enemy in a free for
// all).
func (c *Combat) enemies(shooter Combatant) []Target {
	all := c.targets()
	found := c.enemiesIn(all[:0], all, shooter) // kept in the list of all, which is this call's own: each is written at or before the one read
	if len(found) == 0 {
		return nil
	}
	return found
}

// enemiesIn are enemies out of the list all, appended to found.
func (c *Combat) enemiesIn(found, all []Target, shooter Combatant) []Target {
	ffa := c.cfg.Arena.FreeForAll()
	for _, t := range all {
		if sameShooter(t, shooter) {
			continue
		}
		if !ffa && t.Team == shooter.Team() {
			continue
		}
		if c.vitalsOf(t).Dead() {
			continue
		}
		found = append(found, t)
	}
	return found
}

// allied reports whether a body other than the shooter's own is on the shooter's side: its team, outside a free for all;
// in a free for all only the shooter's own pets, and for a pet's fire (a turret's, B.O.B.'s) its owner. A made entity of
// no team (Ashe's Dynamite) is no player's ally.
func (c *Combat) allied(shooter Combatant, t Target) bool {
	if c.cfg.Arena.FreeForAll() {
		if t.Team < 0 {
			return false
		}
		if t.Pet {
			return ownsMade(t, shooter)
		}
		owner := shooter.PlayerEntity()
		return owner != 0 && t.Player != nil && t.Player.PlayerEntity() == owner
	}
	return t.Team == shooter.Team()
}

// seen samples the target from the server's history with its rewind floor applied.
func (c *Combat) seen(t Target, viewTick float64) Target {
	return c.seenBy(nil, t, viewTick)
}

// seenAt samples the server's history between two kept ticks, or takes the oldest or newest outside them.
func (c *Combat) seenAt(t Target, viewTick float64) Target {
	history := c.history[t.Entity]
	history = history[max(0, len(history)-History):] // the newest History (Update's room holds up to twice as many)
	if len(history) == 0 {
		return t
	}
	// Find the first sample after viewTick, so equal ticks keep the most recent pose.
	lo, hi := 0, len(history)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if float64(history[mid].tick) <= viewTick {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	before := &history[max(0, lo-1)]
	var after *historyEntry
	if lo > 0 && lo < len(history) {
		after = &history[lo]
	}
	var feet Vec
	var height, eye, yaw float64
	var turn [4]float64
	var hits []Volume
	if after == nil {
		feet, height, eye, yaw, turn, hits = before.feet, before.height, before.eye, before.yaw, before.turn, before.volumes
	} else {
		share := (viewTick - float64(before.tick)) / float64(after.tick-before.tick)
		for i := range feet {
			feet[i] = before.feet[i] + (after.feet[i]-before.feet[i])*share
		}
		turnBy := math.Remainder(after.yaw-before.yaw, 2*math.Pi) // the short way round
		yaw = before.yaw + turnBy*share
		turn = blendTurn(before.turn, after.turn, share)
		if share < 0.5 {
			height, eye, hits = before.height, before.eye, before.volumes
		} else {
			height, eye, hits = after.height, after.eye, after.volumes
		}
	}
	t = shiftedHull(t, feet, yaw, turn)
	t.Feet, t.Height, t.Eye, t.Yaw, t.Turn, t.Volumes = feet, height, eye, yaw, turn, hits
	return t
}

// heldSeen is a made entity an Attach holds at its holder's bone as the viewer's client meets it: its present place and turn carried
// by its holder's move and turn since viewTick, the holder rewound as any body is (seenBy). Its own kept places are not used. CODE: a
// cast's candidate callback rewinds each entity it meets before the narrow test; puts an
// attached entity's root parent (scene +0x288, when that parent has none) in its place, and poses that parent from its
// component 28's ring at the context's time. INFERRED: the child follows
// the parent's rewound transform with its present local one (the scene hierarchy's update is not read), so the holder's aim pitch is
// not rewound, and a barrier raised again stands raised on its holder at once. The holder is rewound with its own rewind floor
// (holderTarget), the entity's own floor raised viewTick already (seenBy). Only for a holder with kept places (a body): one with
// none (a payload, a map object) leaves the entity to its own kept places (seenBy's seenAt), as before.
func (c *Combat) heldSeen(viewer Combatant, t Target, viewTick float64) Target {
	h := c.history[t.Holder]
	now := h[len(h)-1]
	holder := c.holderTarget(t.Holder)
	holder.Feet, holder.Yaw = now.feet, now.yaw
	then := c.seenBy(viewer, holder, viewTick)
	turn := math.Remainder(then.Yaw-now.yaw, 2*math.Pi)
	s, co := math.Sin(turn), math.Cos(turn)
	off := vec.Sub(t.Feet, now.feet)
	feet := Vec{then.Feet[0] + off[0]*co + off[2]*s, then.Feet[1] + off[1], then.Feet[2] - off[0]*s + off[2]*co}
	q := t.Turn
	if q != ([4]float64{}) { // about +Y by turn, then the entity's own rotation
		y, w := math.Sin(turn/2), math.Cos(turn/2)
		q = [4]float64{w*q[0] + y*q[2], w*q[1] + y*q[3], w*q[2] - y*q[0], w*q[3] - y*q[1]}
	}
	shown := shiftedHull(t, feet, t.Yaw+turn, q)
	shown.Feet, shown.Yaw, shown.Turn = feet, t.Yaw+turn, q
	return shown
}

// holderTarget is the body an Attach holds a made entity on, as much of a target as its rewind floor needs (targetComponent): a
// player's own body or the pet a player drives; the entity alone for any other. SeenShift and BodyAt take a target by its number with it.
func (c *Combat) holderTarget(holder uint32) Target {
	if c.cfg.Arena == nil {
		return Target{Entity: holder}
	}
	for _, p := range c.cfg.Arena.Combatants() {
		if p.Body() == holder {
			return Target{Entity: holder, Player: p}
		}
		if d, ok := p.(Driver); ok {
			if drive, driving := d.Driving(); driving && drive.Entity == holder {
				script := drive.Script
				return Target{Entity: holder, Player: p, Pet: true, PetScript: func() *driver.BodyScript { return script }}
			}
		}
	}
	return Target{Entity: holder}
}

// HeldSeen is a made entity an Attach holds (t.Holder) as the viewer's client meets it at viewTick, on its rewound holder (seenBy,
// heldSeen): for the casts the match runs as a player's client saw them (match's seenMade). False when its holder has no kept places.
func (c *Combat) HeldSeen(viewer Combatant, t Target, viewTick float64) (Target, bool) {
	if t.Holder == 0 || len(c.history[t.Holder]) == 0 {
		return t, false
	}
	return c.seenBy(viewer, t, viewTick), true
}

// blendTurn is the rotation share of the way from a to b, the short way round, as the client's two records blend. One of them unset: the
// other.
func blendTurn(a, b [4]float64, share float64) [4]float64 {
	switch {
	case a == [4]float64{}:
		return b
	case b == [4]float64{}:
		return a
	}
	if a[0]*b[0]+a[1]*b[1]+a[2]*b[2]+a[3]*b[3] < 0 {
		b = [4]float64{-b[0], -b[1], -b[2], -b[3]}
	}
	var q [4]float64
	size := 0.0
	for i := range q {
		q[i] = a[i] + (b[i]-a[i])*share
		size += q[i] * q[i]
	}
	if size < tinyFloat {
		return a
	}
	size = math.Sqrt(size)
	for i := range q {
		q[i] /= size
	}
	return q
}

// shiftedHull is a made entity's target as it stood at feet, turned by yaw and turn: its Hull tests the shapes where they stand now, so the
// ray goes through the entity's move and turn since, and meets them as it would have met them there.
func shiftedHull(t Target, feet Vec, yaw float64, turn [4]float64) Target {
	if (feet == t.Feet && yaw == t.Yaw && turn == t.Turn) || (t.Hull == nil && t.HullGrown == nil) {
		return t // a body has no hull to shift: the frames the closures keep are not made for it
	}
	then := Target{Feet: feet, Yaw: yaw, Turn: turn}
	now := t
	if hull := t.Hull; hull != nil {
		t.Hull = func(origin, direction Vec, reach float64) (float64, bool) {
			return hull(now.toWorld(then.toBody(origin)), now.toWorldDirection(then.toBodyDirection(direction)), reach)
		}
	}
	if grown := t.HullGrown; grown != nil {
		t.HullGrown = func(origin, direction Vec, reach, grow float64) (float64, bool) {
			return grown(now.toWorld(then.toBody(origin)), now.toWorldDirection(then.toBodyDirection(direction)), reach, grow)
		}
	}
	return t
}

// EyeOf is the combatant's current eye position, the fallback origin of a shot that has no click-time pose.
func (c *Combat) EyeOf(p Combatant) Vec {
	feet, height := c.eyeAbove(p)
	return Vec{feet[0], feet[1] + height, feet[2]}
}

// eyeAbove is the feet of the body the player's controls act on and the height of its eyes over them: its mover's eye height, spring and
// offset included, as the client's aim record has it. A combatant with no mover of its own has
// the body's eye heights.
func (c *Combat) eyeAbove(p Combatant) (Vec, float64) {
	feet, body, crouched := p.Feet(), p.BodyGUID(), p.Crouched()
	var mv *mover.Mover
	if b, ok := p.(Bodied); ok {
		mv = b.BodyMover()
	}
	if d, ok := p.(Driver); ok {
		if drive, driving := d.Driving(); driving {
			feet, body, crouched, mv = drive.Feet, drive.Body, drive.Crouched, drive.Mover
		}
	}
	if mv != nil {
		return feet, mv.EyeHeight()
	}
	data, _ := c.cfg.Movers.Find(body, c.cfg.Log) // no mover: no eye height, and the shot starts at the feet
	height := data.Eye
	if crouched {
		height = data.EyeCrouched
	}
	return feet, height
}
