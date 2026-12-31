// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/stats"
	"slices"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
	"openwatch/internal/vec"
)

// Explode is ExplodeTagged with a hit that carries no tags.
func (c *Combat) Explode(owner Combatant, centre Vec, damageAt func(distance float64) float64, outer float64) int {
	return c.ExplodeTagged(owner, centre, damageAt, outer, nil)
}

// ExplodeTagged damages enemies in sight of a blast and made entities that stop it. It returns the number of hits.
// Outer is the blast's reach. DamageAt gives zero beyond it.
func (c *Combat) ExplodeTagged(owner Combatant, centre Vec, damageAt func(distance float64) float64, outer float64, tags []uint64) int {
	hit := 0
	if b := c.breaker(); b != nil {
		b.BreakAround(centre, outer, damageAt)
	}
	blockers := c.blastBlockers(owner)
	var blocked blastBlocks
	pkg := Package{Tags: tags}
	for _, target := range c.enemies(owner) {
		if target.Player != nil && target.Player.Slot() == owner.Slot() {
			continue
		}
		amount := damageAt(target.Gap(centre))
		if amount <= 0 {
			continue
		}
		if stop, hit := c.blastObstruction(centre, target, blockers); hit {
			blocked.add(stop)
			continue
		}
		blocked.noteHolder(c, owner, pkg, target)
		c.damage(owner, target, amount, false, pkg, c.tick, false)
		hit++
	}
	return hit + blocked.damage(c, owner, pkg, damageAt)
}

type blastBlock struct {
	target   Target
	distance float64
}

type blastBlocks struct {
	hits    []blastBlock
	holders []uint32
}

// add keeps the nearest contact when one blast meets a barrier on several lines of sight.
func (blocks *blastBlocks) add(b blastBlock) {
	if b.target.Entity == 0 {
		return // map geometry has no damage receiver
	}
	for i, known := range blocks.hits {
		if known.target.Entity == b.target.Entity {
			if b.distance < known.distance {
				blocks.hits[i] = b
			}
			return
		}
	}
	blocks.hits = append(blocks.hits, b)
}

// noteHolder records a body that can forward Struck to its attached barrier.
func (blocks *blastBlocks) noteHolder(c *Combat, shooter Combatant, pkg Package, target Target) {
	if c.refuses(pkg, target.Entity) && !c.phasedFrom(shooter, target) && !c.sheltered(shooter, target) {
		blocks.holders = append(blocks.holders, target.Entity)
	}
}

func (blocks *blastBlocks) damage(c *Combat, shooter Combatant, pkg Package, damageAt func(float64) float64) int {
	hit := 0
	for _, stop := range blocks.hits {
		if c.allied(shooter, stop.target) {
			continue
		}
		if slices.Contains(blocks.holders, stop.target.Holder) && c.invincibleUnder(stop.target.Holder, stop.target.Keeper) {
			continue // the holder's graph forwards the same blast
		}
		if amount := damageAt(stop.distance); amount > 0 {
			c.damage(shooter, stop.target, amount, false, pkg, c.tick, false)
			hit++
		}
	}
	return hit
}

// madeSplash adds to the blast's blocks every made entity with health that is no barrier and does not stop the blast's sight
// (blastBlockers; Baptiste's Immortality Field, a turret), alive, an enemy of the shooter and not phased, that the projectile's own cast filter meets (what its direct
// hit could strike) and whose shapes are within the blast's reach of the point with nothing between: it takes the splash at
// that distance, once, as a barrier the blast meets does (blastBlocks.damage). A barrier keeps its own rule: it is hurt only
// where it stops the blast's sight to a body or a made entity (blastObstruction, madeSight). The sight test takes the made entity and the
// blockers as view gives them (rocketSight: the shooter's view, as for a body); how far it is stays its present gap. HYPOTHESIS (the
// server decides a blast's damage; no client code reads it): the projectile's filter picks the made entities, as it does for its direct hit.
func (c *Combat) madeSplash(blocks *blastBlocks, shooter Combatant, filter uint64, point Vec, reaches func(float64) bool,
	blockers []Target, view func(Target) Target) {
	made, ok := c.cfg.Arena.(MadeTargeter)
	if !ok || shooter == nil {
		return
	}
	for _, t := range made.MadeTargets(filter, shooter.Body()) {
		if t.Hull == nil || c.vitalsOf(t).Dead() || c.isMadeBarrier(t.Entity) || c.allied(shooter, t) || c.phased(t) ||
			slices.ContainsFunc(blockers, func(b Target) bool { return b.Entity == t.Entity }) {
			continue
		}
		if !reaches(madeGap(t, point)) {
			continue
		}
		if stop, hit := c.madeSight(point, view(t), blockers); hit {
			blocks.add(stop) // a barrier in the way takes the splash where it stops the sight, as for a body behind it
			continue
		}
		blocks.add(blastBlock{target: t, distance: madeGap(t, point)})
	}
}

// madeGap is how far a made entity's shapes are from point along the line to its feet (its feet when the line meets none).
func madeGap(t Target, point Vec) float64 {
	offset := vec.Sub(t.Feet, point)
	length := vec.Length(offset)
	if length <= 1e-6 {
		return length
	}
	if d, ok := t.Hull(point, Vec{offset[0] / length, offset[1] / length, offset[2] / length}, length); ok {
		return d
	}
	return length
}

// madeSight is blastObstruction for a made entity: the first wall or blocker on the line from the blast to its shapes.
func (c *Combat) madeSight(point Vec, t Target, blockers []Target) (blastBlock, bool) {
	offset := vec.Sub(t.Feet, point)
	length := vec.Length(offset)
	if length <= 1e-6 {
		return blastBlock{}, false
	}
	dir := Vec{offset[0] / length, offset[1] / length, offset[2] / length}
	reach := length
	if d, ok := t.Hull(point, dir, length); ok {
		reach = d
	}
	stop := blastBlock{distance: reach}
	if collision := c.cfg.Arena.Collision(); collision != nil {
		if wall, ok := RayWorldIn(collision, point, dir, reach, c.blastSight()); ok && wall < reach {
			stop.distance = wall
		}
	}
	for _, m := range blockers {
		if m.Entity == t.Entity || m.Hull == nil {
			continue
		}
		if d, ok := m.Hull(point, dir, stop.distance); ok && d < stop.distance {
			stop = blastBlock{target: m, distance: d}
		}
	}
	return stop, stop.distance < reach
}

// invincibleUnder reports whether the state that keeps a pet also holds its target invincible.
func (c *Combat) invincibleUnder(entity uint32, keeper *runtime.State) bool {
	if keeper == nil {
		return false
	}
	return slices.ContainsFunc(c.invincible[entity], func(hold *runtime.State) bool {
		return hold != nil && hold.Inst == keeper.Inst && keeper.Inst.Within(keeper.Node, hold)
	})
}

// blastObstruction finds the first wall or made receiver between a blast and a body's capsule.
func (c *Combat) blastObstruction(centre Vec, t Target, blockers []Target) (blastBlock, bool) {
	a, b := t.Segment()
	middle := Vec{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2}
	offset := vec.Sub(middle, centre)
	length := vec.Length(offset)
	if length <= 1e-6 {
		return blastBlock{}, false
	}
	dir := Vec{offset[0] / length, offset[1] / length, offset[2] / length}
	short := length - t.Radius
	stop := blastBlock{distance: short}
	if collision := c.cfg.Arena.Collision(); collision != nil {
		if wall, ok := RayWorldIn(collision, centre, dir, length, c.blastSight()); ok && wall < short {
			stop.distance = wall
		}
	}
	for _, m := range blockers {
		if m.Entity == t.Entity {
			continue
		}
		if d, ok := m.Hull(centre, dir, stop.distance); ok && d < stop.distance {
			stop = blastBlock{target: m, distance: d}
		}
	}
	return stop, stop.distance < short
}

// blastBlockers are the made entities with model shapes that a cast with the blast's filter asset (Config.BlastFilter), cast
// by the shooter's body, counts (MadeTargeter, match castCountsMade: the receiver's answer, 7 for an enemy's barrier 0x...2A
// and 0 for a friend's): the blast's line of sight to a body stops at them as a shot's ray does. HYPOTHESIS (hk11), the same
// asset as blastSight: the client's spawn-record builder evaluates the explosion's filter m_lineOfSightRayCastType (STUStatescriptWeaponProjectileExplosion)
// into the record's +0x50, default 0x.19, and a cast with an asset goes through the client's entity stage
// as every other cast does; no reader of +0x50 is in the client (the server decides a blast's
// damage). Refuted by a retail rocket on an enemy barrier whose splash hurts the body behind it.
func (c *Combat) blastBlockers(shooter Combatant) []Target {
	made, ok := c.cfg.Arena.(MadeTargeter)
	if !ok || shooter == nil || c.cfg.BlastFilter == 0 {
		return nil
	}
	var found []Target
	for _, t := range made.MadeTargets(c.cfg.BlastFilter, shooter.Body()) {
		if t.Hull != nil && !c.vitalsOf(t).Dead() {
			found = append(found, t)
		}
	}
	return found
}

// blastSight is the category a blast's line of sight meets the map in (Config.BlastSight). HYPOTHESIS (gap-probe-filter), after
// commit c6a7e5c6 (combat/sight.go): an explosion's filter asset (STUStatescriptWeaponProjectileExplosion m_lineOfSightRayCastType, which the client's
// spawn-record builder evaluates into the record's +0x50 with the default 0x.19) is its line of sight to
// a body; no reader of the record's +0x50 is found in the client's projectile code (the server decides what a blast does to a
// body). Refuted by a retail blast that hurts a body behind a wall. 0x...19 leaves m_category out, so the blast casts in the
// shots' category (gap-probe-filter).
func (c *Combat) blastSight() int {
	if c.cfg.BlastSight != 0 {
		return c.cfg.BlastSight
	}
	return collision.Shots
}

// Kill is a hit that kills outright (a kill floor, falling out of the map): every pool goes at once and the player dies
// with no eject, a second form or not. A nil killer leaves nobody else to blame. It reaches every body the player has
// in the world: a player who drives has two, the pet and the body left behind. The list is made before the first strike. The pet
// is in it; a pet nobody drives is not one of them (B.O.B. stays) (HYPOTHESIS R of possession.md 5.2: it takes both at once; refuted by a retail driven machine in a kill volume
// that releases the pilot first). Each body takes it as its own holds say: one a StateInvincible holds refuses a killer's
// kill, and their own death only when the holder sets m_immuneToKillVolumes (refuses); one a StateUnkillable holds stays
// at zero. False for a player who is dead already or has no body, or when every body refused.
func (c *Combat) Kill(victim, killer Combatant) bool {
	return c.killOutright(victim, killer, Package{})
}

// KillByCommand is a test command's Kill: as Kill, and the test switch Spared (OW174_GOD_MODE) does not keep the pools whole,
// so the command ends the life the normal death way (died, the respawn) on a server that spares every strike and the world's kill.
func (c *Combat) KillByCommand(victim, killer Combatant) bool {
	return c.killOutright(victim, killer, Package{Commanded: true})
}

// KillByWorld is the world's own kill (a kill volume, an out-of-world solid, falling out of the map): as Kill, and a StateUnkillable does
// not hold the body at zero, from main (combat.Kill: its floor never stops an outright kill). Held, the body would stay alive at zero
// where it fell, for good: the Tutorial's player graph holds its player so for all of the Tutorial (0xB40 n56), and it is his death that
// starts the Tutorial again (the new body's 0xB40 n1 sends 0x1DC, 0xB41 n2 to n11 puts step 1 back).
func (c *Combat) KillByWorld(victim Combatant) bool {
	return c.killOutright(victim, nil, Package{Lethal: true})
}

// KillBotByWorld kills a training bot outright for the world (a kill volume, a fall under the barred height): the kill of the
// enemy whose push it was given last within the push window (pushCredit), with that push's ability, else the bot's own
// (BotDealer: no player is credited). It returns the pusher, nil for none, and whether the bot died. After glorp-doom's
// Match.botFallKill and Combat.KillBot.
func (c *Combat) KillBotByWorld(b *bots.Bot) (Combatant, bool) {
	if b == nil || b.Dead {
		return nil, false
	}
	for t := range c.eachTarget() {
		if t.Bot != b || t.Pet || c.vitalsOf(t).Dead() {
			continue
		}
		pusher, blow := c.pushCredit(t)
		by := pusher
		if by == nil {
			if d, ok := c.cfg.Arena.(BotDealer); ok {
				by, _ = d.BotCombatant(b)
			}
		}
		if by == nil {
			return nil, false
		}
		c.worldDamage(by, t, Package{Lethal: true, World: true, Loadout: blow.Loadout, Tags: blow.Tags}, true)
		return pusher, true
	}
	return nil, false
}

// killOutright is Kill with the package's Lethal and Commanded given.
func (c *Combat) killOutright(victim, killer Combatant, given Package) bool {
	if victim.Gone() || !victim.HasBody() || c.IsDead(victim) {
		return false
	}
	// The bodies are the player's own and the pet the player drives now; a pet nobody drives (B.O.B.) stays.
	driven := uint32(0)
	if d, ok := victim.(Driver); ok {
		if drive, driving := d.Driving(); driving {
			driven = drive.Entity
		}
	}
	var bodies []Target
	for t := range c.eachTarget() {
		if t.Player != nil && t.Player.Slot() == victim.Slot() && (!t.Pet || t.Entity == driven) {
			bodies = append(bodies, t)
		}
	}
	killed := false
	for _, target := range bodies {
		by, pkg := killer, Package{Lethal: given.Lethal, Commanded: given.Commanded}
		if by == nil { // their own death is the world's kill, which an invincible body takes unless its holder is immune (refuses)
			by, pkg.World = victim, true
			if pusher, blow := c.pushCredit(target); pusher != nil { // a death after an enemy's push is the pusher's (credits.go)
				by, pkg.Loadout, pkg.Tags = pusher, blow.Loadout, blow.Tags
			}
		}
		if c.refuses(pkg, target.Entity) {
			continue
		}
		c.worldDamage(by, target, pkg, killer == nil)
		killed = true
	}
	return killed
}

// spared reports whether a target is a body of a player the test switch Spared keeps whole (a pet is not).
func (c *Combat) spared(target Target) bool {
	return c.cfg.Spared != nil && !target.Pet && target.Player != nil && c.cfg.Spared(target.Player)
}

// damage is a strike on a target: its amount under the dealer's and the target's combat modifiers (ModScale), the aura its
// package carries put on the target, then the hit.
func (c *Combat) damage(shooter Combatant, target Target, amount float64, critical bool, pkg Package, frame int, instakill bool) {
	v := c.vitalsOf(target)
	if v.Dead() {
		return
	}
	if !instakill {
		if c.phasedFrom(shooter, target) {
			c.noteRefused(shooter, target, amount, refusedPhased)
			return
		}
		if c.sheltered(shooter, target) {
			c.noteRefused(shooter, target, amount, refusedRoom)
			return
		}
	}
	refused := c.refuses(pkg, target.Entity)
	var by Mods
	unmodified := amount
	scale := 1.0
	if !instakill && !c.cfg.NoMods {
		scale, by = c.modScaleThrough(scriptComponent(shooter.Script()), c.targetComponent(target), false, pkg.Tags, shooter.Body(), target.Entity, pkg.Through)
		amount *= scale
	}
	defer c.scaleHits(scale)()
	if !instakill && amount > 0 {
		c.tellStruck(shooter, target, amount, pkg.Tags)
	}
	if refused {
		if amount > 0 {
			c.tellHitInvincible(shooter, target.Entity, critical, pkg.Tags)
			c.noteRefused(shooter, target, amount, "it is invincible")
		}
		return
	}
	if !instakill && c.cfg.Scale != nil {
		amount = c.cfg.Scale(shooter, target, amount, critical)
	}
	if amount <= 0 {
		c.noteRefused(shooter, target, unmodified, "the damage modifiers took all of it")
		return
	}
	if lowest, floor, kept := c.unkillableFloor(target.Entity, v.MostTotal()); kept && !instakill && !c.lethal(pkg, target.Entity) { // from main (lowestHealth)
		kept := min(amount, v.Total()-lowest)
		c.tellFloored(floor, shooter, target.Entity, amount-max(kept, 0), max(kept, 0), unmodified)
		if kept <= 0 {
			c.noteRefused(shooter, target, amount, "it is kept alive at its lowest health")
			return // the floor keeps the whole hit off the entity: the same refusal as an invincible one's
		}
		amount = kept
	}
	if pkg.Aura != 0 && !c.cfg.NoAuras {
		if c.strikeAura(shooter, target, pkg.Aura) && !instakill && c.auraChanges(pkg.Aura) {
			return // the aura's own ModifyHealth makes the change
		}
	}
	if c.spared(target) && !pkg.Commanded || !instakill && c.cfg.NoDamage != nil && c.cfg.NoDamage() { // a test: the hit counts, the health stays
		c.countedHit(shooter, target, amount, critical, frame, pkg.Tags)
		if eventlog.On { // the matrix line too, so a hit table (tools/hitagree.py) counts the hits of a long test
			eventlog.Damaged(amount, sideOf(shooter), shooter.Body(), targetSide(target), target.Entity)
		}
		return
	}
	levels := v.partLevels()
	var dealt float64
	switch {
	case instakill: // every pool, whatever armour would have blocked
		dealt = v.Total()
		v.ZeroAll()
	default: // the pools the package names (Package.Pools: the pulse's branch for the heroes, 0x0B32 uid 150, its shields alone)
		dealt = v.damageIn(amount, pkg.Pools)
	}
	if dealt <= 0 {
		if v.Total() > 0 { // else a hit before this one took the last of it
			c.noteRefused(shooter, target, amount, "its health pools took none of it")
		}
		return
	}
	if eventlog.On {
		eventlog.Damaged(dealt, sideOf(shooter), shooter.Body(), targetSide(target), target.Entity)
	}
	c.tellAmplified(by, unmodified, dealt, target.Entity)
	parts := c.poolParts(v, levels)
	if taken := tempPoolsTaken(v, levels); taken != "" && target.Player != nil && c.cfg.Log != nil && c.cfg.Arena != nil {
		// a tuning aid for Adaptation (pool 0x3EBB) and Armor Up! (0x42C6): what each temporary pool took, which their graphs sum
		c.cfg.Log.Infof("[game] %s: %s's temporary pools took %s of a %.1f hit from %s", c.cfg.Arena.Label(), target.Player.Name(), taken, dealt, shooter.Name())
	}
	if target.Pet {
		c.petShot(shooter, target, v, dealt, critical, frame, pkg, parts, c.lethal(pkg, target.Entity))
		return
	}
	if target.Player == nil || target.Player.Slot() != shooter.Slot() {
		v.recordAttack(shooter, c.now, dealt, pkg.Tags)
	}
	killed := v.Now[0] <= epsilon
	// Whatever struck it, a kill outright too, an entity a StateUnkillable holds lives on
	// at zero health.
	held := killed && c.Unkillable(target.Entity) && !c.lethal(pkg, target.Entity)
	if killed && !held {
		v.Now[0] = 0
		v.DiedAt, v.HasDied = c.now, true
		v.Killer = shooter.Body()
	}
	flags := 0
	if critical {
		flags |= Critical
	}
	if killed && !held {
		flags |= Killing
	}
	c.tellHit(shooter, target, dealt, flags, frame, pkg.Tags, parts)
	dealtStats(shooter, target, dealt)
	if critical {
		shooter.Stats().Event(stats.EventCriticalHit, 1)
	}
	if c.cfg.Damaged != nil {
		c.cfg.Damaged(shooter, target, dealt, pkg.Loadout)
	}
	if target.Bot != nil {
		c.botHurt(shooter, target, v, dealt, pkg.Tags, parts)
		if killed && !held {
			c.botDied(shooter, target, v, dealt, pkg, critical)
		}
		return
	}
	victim := target.Player
	if script := victim.Script(); script != nil {
		c.tellVitals(target.Entity, v, script)
		// its own hits too: the shield's regeneration wait (0x0033 n4 -> n9 -> n66) restarts on every "damaged" its n9 admits,
		// and a self hit left out let Zarya's shields come back under her own grenades (live 2026-11-20)
		c.tellHurt(script, shooter, target, dealt, pkg.Tags, parts)
		from := shooter.Feet() // a unit's body a player or a bot has reacts as a made one does (petHurt)
		c.reactToHit(script.Comp, target.Entity, shooter.Body(), awayFrom(from, target.Feet), distanceBetween(from, target.Feet), dealt, killed && !held, critical, pkg.Tags, pkg.Struck)
	}
	c.tellTaken(shooter, target, dealt, pkg.ContactSet, pkg.contactPoint)
	victim.Stats().Event(stats.EventDamageTaken, dealt)
	if killed && !held {
		c.died(shooter, victim, critical, pkg.Loadout, dealt, v, pkg.Tags)
	}
}

// petShot is a strike that took dealt from a pet's body. The shooter gets the hit marker and the damage in their numbers; the
// health, the script and the death are the pet's (petHurt), which dies from its pools as after a graph's package, or stays at
// zero while a StateUnkillable holds it. The player the target names is not hurt, depleted or killed: one who drives it is told
// of the hit, no more.
func (c *Combat) petShot(shooter Combatant, target Target, v *Vitals, dealt float64, critical bool, frame int, pkg Package, parts expr.Array, lethal bool) {
	tags := pkg.Tags
	flags := 0
	if critical {
		flags |= Critical
	}
	enemy := target.Player == nil || target.Player.Slot() != shooter.Slot()
	// the attack is recorded once, by petHurt, which every hit on a pet goes through (a graph's package too)
	if v.NoHealthLeft() && (lethal || !c.Unkillable(target.Entity)) && !c.isMadeBarrier(target.Entity) {
		flags |= Killing
		if enemy && !c.isUnit(target.Entity) { // a unit's death earns an elimination instead (unitEliminated's killNotice)
			c.awardPetKill(shooter, target.Entity, v)
		}
	}
	c.tellHit(shooter, target, dealt, flags, frame, tags, parts)
	dealtStats(shooter, target, dealt)
	c.petHurt(shooter, c.subjectOf(target), dealt, pkg, critical, lethal)
	if c.cfg.Damaged != nil && c.isUnit(target.Entity) {
		c.cfg.Damaged(shooter, target, dealt, pkg.Loadout)
	}
	if c.driving(target.Player) {
		c.tellTaken(shooter, target, dealt, pkg.ContactSet, pkg.contactPoint)
	}
}

// driving reports whether the player drives a pet now.
func (c *Combat) driving(p Combatant) bool {
	d, ok := p.(Driver)
	if !ok {
		return false
	}
	_, driving := d.Driving()
	return driving
}

// tellTarget gives the target's health to the statescript it belongs to: the pet's, the player's or the bot's.
func (c *Combat) tellTarget(t Target, v *Vitals) {
	switch {
	case t.Pet:
		if tell := c.subjectOf(t).Tell; tell != nil {
			tell()
		}
	case t.Player != nil:
		if script := t.Player.Script(); script != nil {
			c.tellVitals(t.Entity, v, script)
		}
	case t.Bot != nil: // a heal or a pool gain reaches a training bot's script too (its health, the Friendly Bot's wounded flag)
		c.botHealth(t.Bot, v)
	}
}

// scriptComponent is a script's statescript component, nil for none.
func scriptComponent(script *driver.BodyScript) *runtime.Component {
	if script == nil {
		return nil
	}
	return script.Comp
}

// targetComponent is the statescript component the server runs for a target's body, a training bot's own; nil for none.
func (c *Combat) targetComponent(t Target) *runtime.Component {
	if t.Bot != nil {
		return scriptComponent(c.cfg.Arena.BotScript(t.Bot, false))
	}
	if t.Pet {
		if t.PetScript == nil {
			return nil
		}
		return scriptComponent(t.PetScript())
	}
	if t.Player == nil {
		return nil
	}
	return scriptComponent(t.Player.Script())
}

// auraChanges reports whether a package's aura changes health by itself (nodes.AuraChangesHealth): such a package hands
// its change to the aura, which the strike puts, and deals none of its own amount. HYPOTHESIS (the server's rule; no client
// code deals damage), from the data: the Biotic Grenade's explosion names 50 and its aura's enemy script 0C72 deals 60,
// and the Biotic Rifle's impact 70 comes with aura graph 0B95's 70 while a dart in the game takes 70 and not 140. Refuted by a
// retail dart that takes 140 (gap-ana-dart in docs/KNOWN-GAPS.md). The Sleep Dart's aura is a status with no ModifyHealth, so the
// dart deals its own 5 as any package does.
func (c *Combat) auraChanges(record uint64) bool {
	return nodes.AuraChangesHealth(c.cfg.Graphs, record)
}

// strikeAura puts the aura a strike's package carries on its target, the striker its sender and instigator, with no
// parameters and nothing to hold
// it on: it ends when its graph stops itself. A training bot runs it too, unless statuses are off for bots. It reports whether
// the aura was put; on a target with no statescript there is nothing to hand the change to.
func (c *Combat) strikeAura(shooter Combatant, target Target, record uint64) bool {
	comp := c.targetComponent(target)
	if target.Bot != nil {
		comp = scriptComponent(c.cfg.Arena.BotScript(target.Bot, true))
	}
	if comp != nil {
		comp.ApplyAura(runtime.Aura{Record: record, Sender: shooter.Body(), Instigator: shooter.Body()})
	}
	return comp != nil
}

// worldDamage strikes the target with the package of a kill outright; byWorld marks a death no attacker dealt (an
// Environmental Death, and the Environmental Kill of a pusher credited with it), and is cleared again however the strike ends.
func (c *Combat) worldDamage(by Combatant, target Target, pkg Package, byWorld bool) {
	c.byWorld = byWorld
	defer func() { c.byWorld = false }()
	c.damage(by, target, 1, false, pkg, 0, true)
}

// countedHit is a hit that does no damage (a test): the marker and the shooter's damage count, the health stays.
func (c *Combat) countedHit(shooter Combatant, target Target, amount float64, critical bool, frame int, tags []uint64) {
	flags := 0
	if critical {
		flags |= Critical
	}
	c.tellHit(shooter, target, amount, flags, frame, tags, nil)
	dealtStats(shooter, target, amount)
	if critical {
		shooter.Stats().Event(stats.EventCriticalHit, 1) // as damage counts one (the hit takes no health here)
	}
}

// dealtStats raises the damage a strike dealt on the shooter's record: All Damage Done and Hero Damage Done (events 5 and 62).
// Hero damage counts what the board's Hero Damage Done (0x...4B8, the total over 0x...4B7) counted before: the damage to a
// player, a training bot and a pet (a barrier, a turret). HYPOTHESIS (the stat's name): retail's hero damage leaves the
// barriers out; refuted or confirmed by a retail board after a shield was shot. The shooter's damage to itself or its own pet
// (Junkrat's mine, Pharah's rocket at her feet) is done to no one: it counts in neither, as OW1's career and board count only
// damage dealt to others (INFERRED from the stats' names, no retail record read; refuted by a retail board whose damage done
// moves after a hero hurt only itself); the health it takes is still Damage Taken.
func dealtStats(shooter Combatant, target Target, dealt float64) {
	if ownTarget(shooter, target) {
		return
	}
	r := shooter.Stats()
	r.Event(stats.EventDamage, dealt)
	r.Event(stats.EventHeroDamage, dealt)
}

// ownTarget reports whether a strike's target is the shooter itself or one of its own pets (the target's player is the
// shooter's slot).
func ownTarget(shooter Combatant, target Target) bool {
	return target.Player != nil && target.Player.Slot() == shooter.Slot()
}

// botHurt tells a training bot's statescript of a hit: its health, and the body's "damaged" with the amount, the attacker,
// the hit's tags and the line from the attacker, which the bot's graphs' hit reactions and their voice lines take.
func (c *Combat) botHurt(shooter Combatant, target Target, v *Vitals, dealt float64, tags []uint64, parts expr.Array) {
	script := c.cfg.Arena.BotScript(target.Bot, false)
	if script == nil {
		return
	}
	c.botHealth(target.Bot, v)
	target.Bot.HurtBy = shooter.Body()
	if _, bot := shooter.(BotShooter); !bot {
		target.Bot.PlayerHitAt = c.now
	}
	c.tellHurt(script, shooter, target, dealt, tags, parts)
}

// tellHurt is the body's "damaged" (message.damage_taken, 0011.025) to the statescript of the body hit: the amount, the attacker,
// the hit's tags, the line from the attacker and the parts its temporary pools took (0x624, as in "damage dealt"). No graph
// sends it and the graphs that hear it (a training bot's hit reactions, a hero's own: the healing passive's wait, the reactions
// to a hit) take it from the engine; after commit c6a7e5c6 (combat/events.go damageEvents), a
// player's body is told too, as a training bot's was. Overload's armour (0x1721 n49, pool 0x42C6) and the adaptive shield
// (0x1566 n55, pool 0x3EBB) sum from the parts what their own pool took.
func (c *Combat) tellHurt(script *driver.BodyScript, shooter Combatant, target Target, dealt float64, tags []uint64, parts expr.Array) {
	from := shooter.Feet()
	line := Vec{target.Feet[0] - from[0], target.Feet[1] - from[1], target.Feet[2] - from[2]}
	if n := vec.Length(line); n > 1e-9 {
		line = Vec{line[0] / n, line[1] / n, line[2] / n}
	}
	script.Comp.Set(hurtEntityVar, expr.F32(dealt))
	script.Comp.SendMessage(guidname.MessageDamaged, hurtParams(dealt, shooter, line, tags, parts), shooter.Body())
}

// hurtEntityVar is the entity variable #1764 the shield's regeneration wait reads when "damaged" comes: 0x0033 n9 (and 0x0E62
// n50) restart the wait (n66) only when it is above 0 and the hit has no tag 0x191F. No graph writes it and the client never
// names it (no 0x6E4 in the dump), so it is the server's; left unset, no hit ever restarted the wait and shields came back 3 s
// after the first hit under any fire (live 2026-11-20, Zarya). HYPOTHESIS: it is the hit's amount, written before the message;
// any value above 0 reads the same in both readers, which are its only ones.
const hurtEntityVar = 0x6E4

// hurtParams are a hit's parameters as the body's graphs read them from "damaged" and "struck": the amount, the attacker,
// the hit's tags, its line from the shooter and the parts its temporary pools took (nil: none).
func hurtParams(amount float64, shooter Combatant, line Vec, tags []uint64, parts expr.Array) *runtime.Params {
	if parts == nil {
		parts = expr.Array{}
	}
	return &runtime.Params{ByID: map[int]expr.Value{
		hurtAmount: expr.F32(amount), hurtBy: expr.Entity{ID: shooter.Body()}, hurtTags: tagList(tags),
		hurtLine: expr.Vec3{X: expr.F32(line[0]), Y: expr.F32(line[1]), Z: expr.F32(line[2])}, paramPools: parts,
	}}
}

// tellStruck gives the graphs of a target a hit that reached it as Struck, with the amount it takes or, kept off it, would have
// taken: a barrier's status takes the hit up and hands it to the barrier (status 0x025D), which takes it into its pools.
func (c *Combat) tellStruck(shooter Combatant, target Target, amount float64, tags []uint64) {
	comp := c.targetComponent(target)
	if comp == nil {
		return
	}
	from := shooter.Feet()
	line := Vec{target.Feet[0] - from[0], target.Feet[1] - from[1], target.Feet[2] - from[2]}
	if n := vec.Length(line); n > 1e-9 {
		line = Vec{line[0] / n, line[1] / n, line[2] / n}
	}
	comp.SendMessage(guidname.MessageStruck, hurtParams(amount, shooter, line, tags, nil), shooter.Body())
}

// botHealth gives a training bot's statescript its health, and a Friendly Bot's its wounded flag.
func (c *Combat) botHealth(b *bots.Bot, v *Vitals) {
	script := c.cfg.Arena.BotScript(b, false)
	if script == nil {
		return
	}
	c.tellVitals(b.Entity, v, script)
	if b.Team == 0 {
		script.Comp.Set(WoundedFlag, v.Total() < v.MostTotal())
	}
}

// tagList is a hit's tags as a graph reads them.
func tagList(tags []uint64) expr.Array {
	out := expr.Array{}
	for _, t := range tags {
		out = append(out, expr.Asset{GUID: t})
	}
	return out
}

// tellTaken is 25000 to a player another's hit hurt: the client draws the hit's direction, the centre's marker toward the
// source's place (+0x84) and one of the screen's eight edges toward the point at +0x9C, also the source's place: the edge
// arm takes +0x9C less the camera's place into the camera's frame, flat, and picks the edge by its angle (a
// direction there drew the edge toward the map's origin). A training bot's shot comes from its guns, a player's from the
// player's eyes. Each names the contact set of its shot's projectile (+0xCA: contact, Package.ContactSet; a training bot's
// its gun's), by which the victim's client plays the impact on the material it struck, its armour, shields or the hero's
// own, with the set's sounds. LIVE 2026-11-29 (hitfx probe, a Soldier bot's rifle on the player, 9 hits): with 0 the victim's
// client made no impact, the per-hit 0xA1 alone (no sound); with the rifle's 0x30D one contact effect 0x0920000000001219 (three
// sound keys) and 0x25, 0x1902 a hit, as the shooter's own client makes on a body it hits. HYPOTHESIS, not yet verified in client runs:
// a kind-1 25000 with the attacker and its place and an amount above 0 draws the marker; a live two-player run where the
// victim sees no direction marker refutes it. A player's own hurt of itself (a kill volume) tells nothing.
func (c *Combat) tellTaken(shooter Combatant, target Target, dealt float64, contactSet uint16, contactPoint *Vec) {
	victim := target.Player
	if victim == nil || !victim.Connected() || victim.Slot() == shooter.Slot() {
		return
	}
	from := c.EyeOf(shooter)
	if shot, ok := shooter.(BotShooter); ok {
		from, contactSet = shot.Muzzle(), shot.ContactSet()
	}
	takenNotice(target, shooter.Body(), from, dealt, contactSet, contactPoint)
}

// takenNotice is 25000 to a player's client for damage its body took from the source at the place from (from main).
func takenNotice(target Target, source uint32, from Vec, dealt float64, contact uint16, contactPoint *Vec) {
	victim := target.Player
	if victim == nil || !victim.Connected() {
		return
	}
	place := jamcodec.Message{"+0x0": from[0], "+0x4": from[1], "+0x8": from[2]}
	point := Vec{0, target.Height / 2, 0} // C20550 transforms the contact from the victim's frame.
	if contactPoint != nil {
		point = *contactPoint
	}
	victim.QueueReliable(TakenNotice, jamcodec.Message{
		"+0x78": uint64(1),
		"+0x7C": jamcodec.Message{"+0x0": uint64(source)},
		"+0x80": jamcodec.Message{"+0x0": uint64(target.Entity)},
		"+0x84": place,
		"+0x90": jamcodec.Message{"+0x0": point[0], "+0x4": point[1], "+0x8": point[2]},
		"+0x9C": place,
		"+0xA8": []any{uint64(0), uint64(0), uint64(0)},
		"+0xC0": dealt,
		"+0xCA": uint64(contact),
		"+0xD8": []any{1.0, 1.0},
	})
}

// botDied counts and reports a training bot's death, then gives its killfeed graph the blow and the assists.
func (c *Combat) botDied(shooter Combatant, target Target, v *Vitals, dealt float64, pkg Package, critical bool) {
	script := c.cfg.Arena.BotScript(target.Bot, false)
	if script != nil {
		script.Comp.Set(DeadFlag, true)
	}
	target.Bot.Died(c.tick)
	// The Practice Range's body kit queues its own respawn (0xBA8 n18).
	if !target.Bot.Summoned() && (script == nil || script.World.Respawn == nil) {
		c.respawns = append(c.respawns, respawn{when: c.now + c.cfg.Arena.RespawnSeconds(), bot: target.Bot})
	}
	c.countKill(shooter, critical)
	c.objectiveKill(shooter, nil)
	// The bot's body is unnamed to the HUD. Give 25005 the named
	// controller instead; the body stays the target for hits and health.
	victim := target.Bot.NoticeEntity
	if victim == 0 {
		victim = target.Entity
	}
	c.killNotice(shooter, victim, v)
	assisters, solo := c.creditOthers(v, shooter, nil, victim, target.Entity)
	if solo {
		shooter.Stats().Event(stats.EventSoloKill, 1)
	}
	if script != nil {
		killer := shooter.Body()
		script.Comp.SendMessage(guidname.MessageDied, diedParams(killer, critical, pkg.Loadout, dealt, pkg.Tags, assisters), killer)
	}
	c.tellEliminated(shooter, target.Entity, true, true, critical, solo, c.byWorld, pkg.Tags)
	c.cfg.Log.Infof("[game] %s: %s killed %s", c.cfg.Arena.Label(), shooter.Name(), target.Bot.Name)
}

// tellEliminated is the engine's "Eliminated" (0093.025) to the script of a player credited with a death: graph 0x1C7's entry
// n130 plays the kill sound, which the owner's frames carry (OwnerMessages), and the graphs that act on an elimination (an
// ability's refund) take the victim, the attacker, the blow's tags, the credit, the final blow and the critical (the six with
// which the kill sound was heard in a play-test). final is the final blow's player; every other player the death credits
// (creditOthers) is sent it with the killing blow false, no critical, and the tags of its own last hit (eliminatedParams). After
// commit c6a7e5c6 (combat/events.go eliminatedEvent): CODE that the engine sends it for an elimination without
// the final blow, as the listeners branch on the flag's false side (0x1C7 n131 -> n150, the Team Deathmatch controllers
// 0x0EEA and 0x0EF0 n16 -> n20); HYPOTHESIS (gap-graph-damage) that a player's kill of a player is told as a training bot's is, and that the
// credit flag is a training bot's alone (bot).
//
// A pet's elimination (Torbjorn's turret, any made entity that shoots: match's madeGun) is told to its player master, whose
// kill it is as its credit, stats and card are (Mastered): his 0x1D8 n0 scores it for the Play of the Game and his highlights
// (n28..n48 on GetOwner, the receiver), 0x1C7 n130 plays his kill sound and his mode controller counts it. Before, the pet has
// no client, so nobody was told and the turret's kill scored for nobody (U-0042). HYPOTHESIS: the killer parameter (0x12) is
// the master's body, as for his own kill; a run of the stock server would show whether it names the pet.
func (c *Combat) tellEliminated(to Combatant, victim uint32, final, bot, critical, solo, environmental bool, tags []uint64) {
	c.sendHeldDealt(victim)
	to = toldFor(to)
	if !to.Connected() {
		return
	}
	if script := steeredScript(to); script != nil {
		script.Comp.SendMessage(guidname.MessageEliminated, &runtime.Params{ByID: eliminatedParams(to.Body(), victim, final, bot, critical, solo, environmental, tags)}, to.Body())
	}
}

// Mastered is a Combatant that fights for a master (a made entity's gun): what it eliminates is told to the master.
type Mastered interface {
	MasterCombatant() (Combatant, bool)
}

// toldFor is who is told what p eliminates: its master for a pet with one (Mastered), else p.
func toldFor(p Combatant) Combatant {
	if pet, ok := p.(Mastered); ok {
		if master, ok := pet.MasterCombatant(); ok {
			return master
		}
	}
	return p
}

// eliminatedParams are guidname.MessageEliminated's parameters (tellEliminated), tags being the tags of the receiver's own hit:
// the killing blow's for the final blow, the credited player's last hit's for a credit (Vitals.creditTags). 0x3D carries them
// in both cases and 0x355 only for the final blow: 0x0043 n5 (uid 116) copies 0x3D into #510 and 0x355 into #7287, and the
// melee tag 0x302 on the first counts melee eliminations, on the second melee final blows (DATA). Doomfist's kill lines copy
// 0x355 at their entry the same way (0D06 n172 params[4] 0x355 -> #7287; 0C51 the same) and begin only when #7287 holds the
// punch's or the meteor's tag (0D06 n105 contains 0x2C26, a tag of 0D07's ModifyHealth; 0C51 n147 0x2AC4, 0C51 n7's), so
// without it 0D06 n110 and 0C51 n142 never begin. A credit carries no critical. solo is 0x356 (paramSolo), true only on the
// final blow of a kill nobody else had credit or an assist for (creditOthers' solo). environmental is 0x142
// (paramEnvironmental), true only on the final blow of the world's kill (byWorld).
func eliminatedParams(killer, victim uint32, final, bot, critical, solo, environmental bool, tags []uint64) map[int]expr.Value {
	blow := tags
	if !final {
		critical, solo, environmental, blow = false, false, false, nil
	}
	params := map[int]expr.Value{
		paramVictim: expr.Entity{ID: victim}, paramKiller: expr.Entity{ID: killer}, paramTags: tagList(tags),
		paramBlowTags: tagList(blow), paramKillingBlow: final, paramCrit: critical, paramSolo: solo, paramEnvironmental: environmental,
	}
	if bot {
		params[paramCredit] = true
	}
	return params
}

// steeredScript is the script of the body a player's controls act on: their own, or the body pet's while they drive one (a hero in
// a mech, whose #342e the client shows). What the player does is credited there: the ultimate's charge, the hit sounds, what an
// elimination gives back.
func steeredScript(c Combatant) *driver.BodyScript {
	if s, ok := c.(interface {
		Steered() (*mover.Mover, *driver.BodyScript)
	}); ok {
		if _, script := s.Steered(); script != nil {
			return script
		}
	}
	return c.Script()
}

// pelletShot is one shot of a volley that fired several projectiles (Rocket.pellets). It is not zero-size: pointers to two
// distinct zero-size values may compare equal.
type pelletShot struct{ _ byte }

// tellHitInvincible is guidname.MessageHitInvincible to the shooter's body script: a damaging hit met a target an invincible
// state holds (refuses). Graph 0x1C7 plays its no-damage hit sound for it (n155 -> n157 -> n156) when the target's global
// #28981 is set, which a training bot's and BD8's StateStacks under their StateInvincible set (DD0 n34, 2535 n45, BD8 n46): a
// hero held invincible (Cryo-Freeze, Wraith Form) sets none, so its hits stay silent. HYPOTHESIS (gap-hit-scale): the engine
// sends it for each such hit; nothing in the client sends or names it.
func (c *Combat) tellHitInvincible(shooter Combatant, victim uint32, critical bool, tags []uint64) {
	if !shooter.Connected() {
		return
	}
	if script := steeredScript(shooter); script != nil {
		script.Comp.SendMessage(guidname.MessageHitInvincible, &runtime.Params{ByID: map[int]expr.Value{
			paramVictim: expr.Entity{ID: victim}, paramTags: tagList(tags), paramCrit: critical,
		}}, shooter.Body())
	}
}

// scaleHits sets the modifier scale of the hit being dealt (Combat.hitScale) and gives what puts the outer one back.
func (c *Combat) scaleHits(scale float64) (restore func()) {
	outer := c.hitScale
	c.hitScale = scale
	return func() { c.hitScale = outer }
}

// heldDealt is the "damage dealt" a shot's direct hits and blasts on one victim told, summed, since its first hit (tick); tags
// are the hits' tags, each once.
type heldDealt struct {
	shot     *pelletShot
	shooter  Combatant
	victim   uint32
	dealt    float64
	critical bool
	tags     []uint64
	parts    expr.Array
	tick     int
	scale    float64
}

// pelletTicks is how long a pellet shot's sum waits for the pellets still flying after its first hit (sendHeldDealt): 6 ticks,
// 0.1 s. shortcut: a pick, not read from the client; the Scrap Gun's pellets of one shot reached a body 8 m off over 2 ticks.
// Upgrade from a retail recording of a shotgun's hit sounds.
const pelletTicks = 6

// tellDealt is the engine's "damage dealt" to the script of the body the dealer drives (steeredScript), with the victim,
// the amount, the hit's tags and the parts its temporary pools took (poolParts; nil: none). The direct hits and blasts of one
// shot's projectiles (c.dealing, rocketDamage) on one victim are told once, summed, with the tags of all (sendHeldDealt), as a
// hitscan shot's pellets are dealt once per target (strike): told once a hit, graph 0x1C7 played one hit sound a hit, up to 11
// at once for a Hand Cannon shot (bench 2026-11-22: 55 for 5 shots, Reaper's hitscan shotgun 5) and two in one tick for a
// Hypersphere (direct 25, implosion 30). The union keeps Sigma's stats (187F n20: +1 to 0x6C5 for tag 0x6FF, the direct hit's
// alone; n41: the amount to 0x6C4 for 0x5916, on both). HYPOTHESIS (gap-pellet-dealt): the stock server's engine tells one a
// shot; refuted by a retail recording with a hit sound a hit (187F's direct-hit tag is a hint against it).
func (c *Combat) tellDealt(shooter Combatant, victim uint32, dealt float64, critical bool, tags []uint64, parts expr.Array) {
	if parts == nil {
		parts = expr.Array{}
	}
	scale := c.hitScale
	if scale == 0 {
		scale = 1 // told outside a damage pass
	}
	if c.dealing != nil {
		for i := range c.heldDealt {
			if h := &c.heldDealt[i]; h.shot == c.dealing && h.shooter == shooter && h.victim == victim {
				h.dealt, h.critical, h.parts, h.scale = h.dealt+dealt, h.critical || critical, append(h.parts, parts...), max(h.scale, scale)
				for _, tag := range tags {
					if !slices.Contains(h.tags, tag) {
						h.tags = append(h.tags, tag)
					}
				}
				return
			}
		}
		c.heldDealt = append(c.heldDealt, heldDealt{c.dealing, shooter, victim, dealt, critical, slices.Clone(tags), slices.Clone(parts), c.tick, scale})
		return
	}
	c.sendDealt(shooter, victim, dealt, critical, tags, parts, scale)
}

// sendHeldDealt tells the "damage dealt" the shots held (tellDealt), in the order their first hits came: a sum once no
// projectile of its shot flies, or pelletTicks after its first hit; with a victim (not 0), that victim's sums now, before its
// "Eliminated" (tellEliminated).
func (c *Combat) sendHeldDealt(victim uint32) {
	if len(c.heldDealt) == 0 {
		return
	}
	held := c.heldDealt
	c.heldDealt = nil
	for _, h := range held {
		flying := slices.ContainsFunc(c.rockets, func(r *Rocket) bool { return r.pellets == h.shot })
		if h.victim != victim && flying && c.tick-h.tick < pelletTicks {
			c.heldDealt = append(c.heldDealt, h)
			continue
		}
		c.sendDealt(h.shooter, h.victim, h.dealt, h.critical, h.tags, h.parts, h.scale)
	}
}

func (c *Combat) sendDealt(shooter Combatant, victim uint32, dealt float64, critical bool, tags []uint64, parts expr.Array, scale float64) {
	if script := steeredScript(shooter); script != nil {
		script.Comp.SendMessage(guidname.MessageDamageDealt, &runtime.Params{ByID: map[int]expr.Value{
			paramAmount: expr.F32(dealt), paramVictim: expr.Entity{ID: victim}, paramTags: tagList(tags),
			paramPools: parts, paramCrit: critical, paramHitScale: expr.F32(scale),
		}}, shooter.Body())
	}
}

// tellHit is 25001 to the shooter: the hit marker and the target's health bar (frame: the shot's); and the engine's
// "damage dealt" to the shooter's body script with what the pools lost and the hit's tags, whose graph 0x1C7 plays the
// hit sounds and 0x0B8B charges the ultimate; a made entity's script hears it too (0x1688 n46 sends it on as its owner's
// charge). "Eliminated" (0x93, the kill sound) goes with the death, a training bot's
// or a player's (tellEliminated), not with the hit.
func (c *Combat) tellHit(shooter Combatant, target Target, dealt float64, flags int, frame int, tags []uint64, parts expr.Array) {
	c.tellDealt(shooter, target.Entity, dealt, flags&Critical != 0, tags, parts)
	if !shooter.Connected() || ownHit(shooter, target) {
		return
	}
	shooter.QueueReliable(HitMessage, jamcodec.Message{
		"+0x78": jamcodec.Message{
			"+0x0": jamcodec.Message{"+0x0": uint64(target.Entity)}, "+0x4": uint64(max(1, int(math.RoundToEven(dealt)))),
			"+0x8": uint64(flags),
		},
		"+0x84": uint64(uint32(frame)),
	})
}

// ownHit reports a hit whose target is a body of the shooter's own: the body they act through, or a body of theirs the server
// has already replaced (a hit landing just after a pick or a respawn, on the body that is gone from their client). The stock
// client's 25001 handler files no hit whose target is the entity
// its controlled body is, so
// a hit of one's own body is never a hit made; a replaced body is one the client no longer holds. A body pet (D.Va's mech)
// is not the player's own body here: its hits stay.
func ownHit(shooter Combatant, target Target) bool {
	if target.Entity == shooter.Body() {
		return true
	}
	return !target.Pet && target.Bot == nil && target.Player != nil && target.Player.Slot() == shooter.Slot()
}

// Named is a Combatant the HUD names by another entity than its body: a mission unit, whose body alone is shown, by its
// name-only player entity. Without it 25005 read a bare "ELIMINATED" for the unit (live).
type Named interface{ NoticeEntity() (uint32, bool) }

// noticeOf is the entity the notices name the player by: its body, or a Named's notice entity.
func noticeOf(p Combatant) uint32 {
	if n, ok := p.(Named); ok {
		if e, ok := n.NoticeEntity(); ok {
			return e
		}
	}
	return p.Body()
}

// killNotice is 25005 to the killer: "ELIMINATED: <name>" (1126.07C; +0x89 assist shows ASSIST, 01F0.07C, +0x88 a score shown
// when above 0). Its handler reads only +0x84, +0x88 and +0x89. The message ends in a bool, so it is 137
// bits on the wire (see messages.Codec.TailBits).
func (c *Combat) killNotice(killer Combatant, victim uint32, v *Vitals) {
	c.notice(killer, victim, false, c.Award(killer, onfire.Earned{Event: onfire.Elimination, Amount: 1},
		onfire.Earned{Event: onfire.KillShare, Amount: v.share(killer)}))
}

// assistNotice is the ASSIST notice with the fire the assist earned: 5 and the share of the victim's damage the player it
// helped dealt (the killer's: a reading), as the table weighs them.
func (c *Combat) assistNotice(assister, killer Combatant, v *Vitals, victim uint32) {
	c.notice(assister, victim, true, c.Award(assister, onfire.Earned{Event: onfire.OffensiveAssist, Amount: 1},
		onfire.Earned{Event: onfire.Assist, Amount: v.share(killer)}))
}

func (c *Combat) notice(to Combatant, victim uint32, assist bool, fire int) {
	if !to.Connected() {
		return
	}
	to.QueueReliable(KillNotice, jamcodec.Message{
		"+0x78": uint64(0),
		"+0x80": jamcodec.Message{"+0x0": uint64(to.Body())},
		"+0x84": jamcodec.Message{"+0x0": uint64(victim)},
		"+0x88": uint64(min(max(fire, 0), 255)),
		"+0x89": assist,
	})
}

// creditOthers gives everyone but the killer who has credit for the death of the victim (nil: a bot, with its entity for the
// notice and its body) what they earned: an elimination, the guidname.MessageEliminated without the final blow (tellEliminated) and the
// ELIMINATED notice for the players whose damage counts, the ASSIST notice for the assisters (with their Assists, event 30, and
// an Offensive or Defensive Assist, 47 or 48, by its kind: assistKinds; INFERRED from the counters' names, an assist is the
// ASSIST notice). It returns the assisters, for
// the death message, and solo: nobody but the killer had credit or an assist (the killer's Solo Kills, event 2). An assister has no elimination and is not told one, after commit c6a7e5c6
// (combat/damage.go creditOthers), where the assisters were told it and the credited players were not.
func (c *Combat) creditOthers(v *Vitals, killer, victim Combatant, entity, body uint32) (assisters []Combatant, solo bool) {
	credited := c.credited(v, killer, victim)
	// one Eliminated a receiver for the death: a master whose pets (or who and whose pet) hurt the victim is told once, by the
	// final blow when he or a pet of his dealt it, as the listeners count each (0x1C7 n131 -> n150, 0x0EEA/0x0EF0 n16 -> n20)
	told := map[int]bool{toldFor(killer).Slot(): true}
	for _, p := range credited {
		p.Stats().Eliminate()
		c.objectiveKill(p, victim)
		if to := toldFor(p); !told[to.Slot()] {
			told[to.Slot()] = true
			c.tellEliminated(p, body, false, victim == nil, false, false, false, v.creditTags(p))
		}
		c.killNotice(p, entity, v)
	}
	assisters, kinds := c.assistKinds(v, killer, victim, credited)
	for i, p := range assisters {
		c.assistNotice(p, killer, v, entity)
		p.Stats().Event(stats.EventAssist, 1)
		if kinds[i] == defensiveAssist {
			p.Stats().Event(stats.EventDefensiveAssist, 1)
		} else {
			p.Stats().Event(stats.EventOffensiveAssist, 1)
		}
	}
	return assisters, len(credited) == 0 && len(assisters) == 0
}

// countKill counts a kill on the killer's board: an elimination, a final blow and the killstreak, and a critical hit's kill
// (Critical Hit Kills, event 21). An ability's own count of it (a weapon's final blows) is its graph's TrackStat, run on the
// guidname.MessageEliminated the killer's script is told (tellEliminated).
func (c *Combat) countKill(killer Combatant, critical bool) {
	killer.Stats().Kill()
	if critical {
		killer.Stats().Event(stats.EventCriticalHitKill, 1)
	}
}

// objectiveKill counts an elimination credit of the player as an Objective Kill (event 46) when the player or the victim (a
// player's body; nil for a bot) was on an objective at this tick (stats.Record.OnObjective).
func (c *Combat) objectiveKill(p, victim Combatant) {
	if p.Stats().OnObjective(c.tick) || (victim != nil && victim.Stats().OnObjective(c.tick)) {
		p.Stats().Event(stats.EventObjectiveKill, 1)
	}
}

// SkipsKillCam answers STUConfigVarSkipKillCamForPlayer, which the death script asks (0x1CB n64): whether the body is dead and
// nobody else killed it (a fall, a kill volume). It goes by the credit died was given (Vitals.ByOther: any new
// rule that names a killer for such a death makes it a kill by another). For a body with no death on record it is false, what the client's own getter answers.
func (c *Combat) SkipsKillCam(entity uint32) bool {
	v := c.vitals[entity]
	if v == nil || !v.HasDied {
		return false
	}
	return !v.ByOther
}

// KillCamReplay answers the death script's make replay (STUStatescriptActionGenerateReplayReel, 0x1CB n2, nodes.ReplayWorld) for a body: it makes and sends
// the kill cam of the body's death now, seconds long (the node's m_desiredReelLength, #0x989 = min(10.5, 0.7 R)), and answers its replay
// id; false when none was sent, so 0x55E keeps its -1. Made here and not at the death: n1 waits min(2.5, delay - 0.5) first, so
// the reel runs that long past the kill and holds what follows it (the ELIMINATED notice, the kill's sounds, the fall).
func (c *Combat) KillCamReplay(entity uint32, seconds float64) (int32, bool) {
	v := c.vitals[entity]
	if v == nil || !v.HasDied || !v.ByOther {
		return 0, false
	}
	if killer, victim := v.camKiller, v.camVictim; killer != nil && victim.Connected() {
		v.camKiller, v.camVictim = nil, nil
		v.Replay = c.killCam(killer, victim, seconds)
	}
	if v.Replay <= 0 {
		return 0, false
	}
	return v.Replay, true
}

// deadVar is the entity variable the engine sets at zero health: the death script 0x1CB and the respawn script 0xC8E (on the mode
// entity) read it (death-and-respawn.md section 2 of the C++ server's documents).
const deadVar = 0x1DE

// respawnFromGraph reports whether the graphs respawn this player, and combat's timer does not.
func respawnFromGraph(c Combatant) bool {
	g, ok := c.(interface{ RespawnFromGraph() bool })
	return ok && g.RespawnFromGraph()
}

// killCam sends the victim's connection a kill cam (reel.SendKillCam: 25010 kind 1, the pieces, 25011 naming the killer's
// player entity and name). The player entity, not the body: the replay player replaces the viewpoint by 's answer, a
// component field of the named entity (the possession its 44 sets), and a player entity there makes the replay follow the
// body that player possesses in the reel; a hero
// body there left the camera on no body (live hl5). when the match makes reels (Config.KillCamReel), seconds long. It
// returns the replay id sent (KillCamReplay), 0 for none.
func (c *Combat) killCam(killer, victim Combatant, seconds float64) int32 {
	to, ok := victim.(reel.Sender)
	if c.cfg.KillCamReel == nil || !ok {
		return 0
	}
	r, id := c.cfg.KillCamReel(killer, victim, seconds)
	if len(r) == 0 {
		return 0
	}
	if _, err := reel.SendKillCam(to, &c.reelIDs, id, reel.Viewpoint{Killer: killer.PlayerEntity(), Name: killer.Name()}, r); err != nil {
		c.cfg.Log.Warnf("[combat] no kill cam for %s: %v", victim.Name(), err)
		return 0
	}
	c.cfg.Log.Infof("[combat] kill cam %d to %s: %d bytes, seen from %s", id, victim.Name(), len(r), killer.Name())
	return id
}

// died: a player died: the notices, their body script's "died" (the kill feed line), and the respawn.
func (c *Combat) died(killer, victim Combatant, critical bool, loadout uint64, damage float64, v *Vitals, tags []uint64) {
	defer c.EndPush(victim.Body()) // the death took the push's credit (pushCredit, before the damage): the next life starts with none
	label := c.cfg.Arena.Label()
	c.cfg.Log.Infof("[game] %s: %s killed %s", label, killer.Name(), victim.Name())
	victim.Stats().Died()
	if f := victim.Fire(); f != nil {
		f.Reset()
	}
	self := killer.Slot() == victim.Slot()
	v.ByOther = !self // before the died message below: the death script asks SkipsKillCam on it
	// component 51 field 50, the player entity credited with the death, goes out with the health that ran out: the respawn graph
	// 0xC8E n115 asks it (STUConfigVarGetKiller) against the body's own controller (STUConfigVarGetPrimaryPossessorEntity) under Respawn As Random Hero (0x228F)
	v.KilledBy, v.killedBySent = killer.PlayerEntity(), false
	v.changed[world.HealthPool] = true
	v.Replay = 0
	v.camKiller, v.camVictim = nil, nil
	var assisters []Combatant
	if !self {
		c.countKill(killer, critical)
		c.objectiveKill(killer, victim)
		c.killNotice(killer, noticeOf(victim), v)
		var solo bool
		assisters, solo = c.creditOthers(v, killer, victim, noticeOf(victim), victim.Body())
		if solo {
			killer.Stats().Event(stats.EventSoloKill, 1)
		}
		c.tellEliminated(killer, victim.Body(), true, false, critical, solo, c.byWorld, tags)
	}
	if c.byWorld { // the world's kill (killOutright): an Environmental Death, and an Environmental Kill of the pusher credited
		victim.Stats().Event(stats.EventEnvironmentalDeath, 1)
		if !self {
			killer.Stats().Event(stats.EventEnvironmentalKill, 1)
		}
	}
	if victim.Connected() {
		how := uint64(0)
		if !self {
			how = KilledBy
		}
		victim.QueueReliable(DeathNotice, jamcodec.Message{
			"+0x78": how, "+0x7C": jamcodec.Message{"+0x0": uint64(killer.Body())},
		})
		if !self {
			v.camKiller, v.camVictim = killer, victim // the death script makes it (KillCamReplay)
		}
	}
	if script := victim.Script(); script != nil {
		// the engine's own write at health 0 on every entity that dies (entity.dead), before the 0x3E, whoever asks for the respawn:
		// the death graph 0x1CB (n6), 0x1C7 and the mode's respawn script start on it. A respawn makes a new body, so the flag goes
		// with the old one.
		script.Comp.Set(deadVar, true)
		body := killer.Body()
		script.Comp.SendMessage(guidname.MessageDied, diedParams(body, critical, loadout, damage, tags, assisters), body)
	}
	if w, ok := c.cfg.Arena.(DeathTeller); ok {
		w.Died(killer, victim)
	}
	if respawnFromGraph(victim) {
		return // the controller's graph asks for it itself after the mode's wait (match, spawnflow.go)
	}
	c.respawns = append(c.respawns, respawn{when: c.now + c.cfg.Arena.RespawnSeconds(), player: victim})
	if w, ok := c.cfg.Arena.(DeathWatcher); ok {
		w.PlayerDied(killer, victim)
	}
}

// diedParams is the death payload read by 01CF n5 and 0C18 n8.
func diedParams(killer uint32, critical bool, loadout uint64, damage float64, tags []uint64, assisters []Combatant) *runtime.Params {
	return &runtime.Params{ByID: map[int]expr.Value{
		paramKiller: expr.Entity{ID: killer}, paramCrit: critical, paramLoadout: loadoutAsset(loadout), paramAssists: assistEntities(assisters),
		paramAttacker: expr.Entity{ID: killer}, paramDamage: expr.F32(damage), hurtTags: tagList(tags),
		paramFlag: false, paramAssistsMore: expr.Array{},
	}}
}

// loadoutAsset is a weapon or ability as a message carries it, nil for none.
func loadoutAsset(loadout uint64) expr.Value {
	if loadout == 0 {
		return nil
	}
	return expr.Asset{GUID: loadout}
}

// sideOf is the dealer of a hit as the matrix log names it (eventlog.Damaged): "client" for a player whose game client is
// connected, "bot" for anything else that shoots (a hero bot, a training bot's gun, a made entity's gun).
func sideOf(c Combatant) string {
	if h, ok := c.(interface{ HasClient() bool }); ok && h.HasClient() {
		return "client"
	}
	return "bot"
}

// targetSide is the taker of a hit as the matrix log names it: "pet" for a body pet, "bot" for a training bot or a hero bot,
// "client" for a player with a game client.
func targetSide(t Target) string {
	switch {
	case t.Pet:
		return "pet"
	case t.Bot != nil || t.Player == nil:
		return "bot"
	}
	return sideOf(t.Player)
}

// ReelIDs are the match's replay transfer ids (reel.IDs), shared by the kill cams and the Play of the Game so that no connection
// is handed one id twice.
func (c *Combat) ReelIDs() *reel.IDs { return &c.reelIDs }
