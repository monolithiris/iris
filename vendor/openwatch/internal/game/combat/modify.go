// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"openwatch/internal/game/stats"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// healingKind is the m_behavior of a ModifyHealth package that heals. Every other value, and none, is damage (the data's and
// Gamayun's reading).
const healingKind = 0

// PushPackage gives an entity the push of a package the world gives (nodes.PackagePusher: a server-only state of the game mode
// entity), evaluated with the statescript that runs it (knockOf): no player is its dealer, so nobody is credited with it or with
// a fall after it (phasedFrom spares a phased body only another body's package). Retribution's breach blast 0x105C n189 (push 20, floor 6, one ring of 20 m
// round the point tagged 0x560) throws back the players its cone 0x105C n191 holds. Its health change is not given here.
func (c *Combat) PushPackage(s *runtime.State, modify data.Object, entity uint32) {
	push, pushes := knockOf(s, modify)
	if !pushes {
		return
	}
	for t := range c.eachTarget() {
		if t.Entity == entity {
			push.by = knockBy(nil, fmt.Sprintf("graph %X n%d", s.Inst.Graph.Index, s.Node.Pos))
			c.knock(t, push)
			return
		}
	}
}

// A Blaster is a combatant whose body was told to blow up: its graphs kill it first and then hurt those around it (the Zomnic's
// 0xC89 n46 and n52, the Detonator's 0xDA4 n43 and the volley n41 of the same frame), so that blast is dealt although it is dead.
type Blaster interface{ Blasts() bool }

func blasts(p Combatant) bool {
	b, ok := p.(Blaster)
	return ok && b.Blasts()
}

// Modify gives a graph's ModifyHealth package to an entity, scaled: the state's own, evaluated with the statescript that
// runs it. The state's TrackTargets chose the targets. PhaseOut and the spawn room can still keep a strike off them.
// The credit is the package's instigator, else the instigator of
// the aura the state is in, else the entity whose statescript runs it. Player masters receive credit for their entities,
// and an authored body can deal its own package (creditOf). An uncredited heal still heals a body and counts for nobody.
// Made entities and hosted objects with pools take packages through modifyMade. The aura the package carries is put with it (strikeAura), and the knockback it names
// (knock.go) is given to a target with a mover, by a package that gives nothing else too. The body worlds' Modify comes
// here.
func (c *Combat) Modify(s *runtime.State, modify data.Object, entity uint32, scale float64) {
	if modify == nil || scale <= 0 {
		return
	}
	amount, pkg := packageOf(s, modify)
	pkg.Pools = statePools(s)
	pkg.ContactSet = uint16(nodes.ContactSetOn(s, entity))
	amount *= scale
	push, pushes := knockOf(s, modify)
	pushes = pushes && scale >= 1 // the whole package pushes once, as it puts its aura once: a part of a period does not
	if amount <= 0 && pkg.Aura == 0 && !pushes {
		return
	}
	source := s.Inst.Comp.Entity
	if v := expr.ToEntity(s.Evaluate(modify["m_instigator"], false)); expr.ValidEntity(v) {
		source = v
	} else if v, ok := nodes.DamageSourceFor(s); ok && v != s.Inst.Comp.Entity {
		// a damage source state that names another entity (STUStatescriptStateCombatModCache), after commit 02f3128c
		source = v
	} else if s.Inst.Instigator != 0 {
		source = s.Inst.Instigator
	}
	// The entity a heal is told to as its source (tellSourceHealed) is the damage source state's when one is on, even where
	// m_instigator names the credit: the orb's aura 1102 heals with n0 m_instigator STUConfigVarGetProjectileOwner{#40} (Moira, the credit) and
	// n17 STUStatescriptStateCombatModCache on #18779 with source STUStatescriptCombatModCacheSourceProjectile{m_projectileID: #40}, #40 being n1's m_out_Sender = the sender of 0x0F,
	// the orb, whose 10FF n15 counts 0044.
	told := source
	if v, ok := nodes.DamageSourceFor(s); ok {
		told = v
	}
	// A projectile's made entity heals and hurts past what the shot that made it flew through (keepMadeThrough): Baptiste's
	// grenade 0x1C26 n5 through his Amplification Matrix.
	pkg.Through = c.throughOf(s.Inst.Comp.Entity, told)
	shooter, credited := c.creditOf(source)
	if credited && !pkg.Healing && s.Inst.Comp.Entity == shooter.Body() && c.IsDead(shooter) && !blasts(shooter) {
		// Once the dealer is dead his own body's graphs deal nothing; a graph on another entity still deals his (Rocket Punch's
		// wall impact, 0D07 n17, runs on the body it hit), as a projectile in flight does. glorp-doom's Combat.Strike;
		// INFERRED: no capture of the impact after the puncher's death.
		return
	}
	var target *Target
	for t := range c.eachTarget() {
		if t.Entity == entity {
			t := t
			target = &t
			break
		}
	}
	if !credited && target != nil && target.Bot != nil && source == entity {
		// a training bot's own graph on itself (from main, BotModifyHealth): the Tutorial's bots take 500 on the step graphs'
		// 0x574 (0x0B4E n12, 0x0A5B), which ends them; the damage is the bot's own, its own combatant deals it
		if d, ok := c.cfg.Arena.(BotDealer); ok && amount > 0 {
			if self, ok := d.BotCombatant(target.Bot); ok {
				if v, kind := modify[stuname.M_behavior]; !(kind && v != nil && data.Int(v) == healingKind) && poolOf(s) == 0 {
					c.damage(self, *target, amount, false, Package{}, 0, false)
					return
				}
			}
		}
	}
	if !credited {
		// No player is behind the package, as in a spawn room, whose instigator is the room. A heal is given all the same: the
		// credit is for the numbers and the ultimate alone, and here nobody gets any. HYPOTHESIS: retail counts a room's heal for
		// nobody; refuted by a recorded match that adds it to a player's total. Damage nobody deals, a pool's change,
		// an aura or a push stays as it was: nothing is done. A Pet body (D.Va's mech) takes the heal the same way (#242).
		if target != nil && pushes {
			// A push nobody deals still moves its target, credited to nobody (PushPackage): a map object's blast, Storm
			// Rising's truck at the win (0x1A52 n101: push 20, floor 15, one ring of 15 m round the point tagged 0x3AC,
			// everyone but the truck, n99).
			push.by = knockBy(nil, fmt.Sprintf("graph %X n%d", s.Inst.Graph.Index, s.Node.Pos))
			c.knock(*target, push)
		}
		if v, kind := modify[stuname.M_behavior]; kind && v != nil && data.Int(v) == healingKind && amount > 0 && target != nil &&
			poolOf(s) == 0 {
			c.healFrom(nil, *target, amount, pkg, told)
		}
		return
	}
	if target != nil && pushes && !c.phasedFrom(shooter, *target) { // a phased body refuses another's package, its push too (phasedFrom)
		push.by, push.pusher = knockBy(shooter, fmt.Sprintf("graph %X n%d", s.Inst.Graph.Index, s.Node.Pos)), shooter
		c.knock(*target, push)
		c.tellKnocked(shooter, *target)
		// The knock is its dealer's push, with the package's ability as the kill feed's icon of a fall after it; a knock the
		// target's knockback scale cancels credits nothing, as 0D07 gates
		// its own credit (n50) on the scale. INFERRED (glorp-doom's Match.knockback, not game-checked): the retail server
		// credits any damage package's knock; the slam's 0B27 and Meteor Strike's 0C51 hold no credit node of their own, and
		// the wiki's Environmental kill page (2018-12) lists both.
		if shooter != nil && c.knockScale(*target) > 0 {
			c.RecordPush(nodes.PushRecord{Victim: entity, Instigator: shooter.Body(), Loadout: pkg.Loadout, Source: s.Inst.Comp.Entity, Tags: pkg.Tags})
		}
	}
	if amount <= 0 && pkg.Aura == 0 {
		return // it was a push and no more
	}
	pool := poolOf(s)
	if target != nil && !pkg.Healing {
		if pool == 0 && c.sheltered(shooter, *target) {
			c.noteRefused(shooter, *target, amount, refusedRoom)
			return
		}
		if c.phasedFrom(shooter, *target) {
			// Sound Barrier's decay runs on the recipient (0x73B n4 reads the handle from n5)
			// and explicitly clears m_canceledByPhasedOut. INFERRED from that package: a local
			// pool can still decay under PhaseOut when its package clears the field.
			cancel := modify["m_canceledByPhasedOut"]
			if pool == 0 || s.Inst.Comp.Entity != entity || cancel == nil || expr.Truthy(s.Evaluate(cancel, false)) {
				c.noteRefused(shooter, *target, amount, refusedPhased)
				return
			}
		}
	}
	// A pet's pools are its own: modifyMade. A heal of a pet that stands as a body (D.Va's mech, Echo's Duplicate copy,
	// B.O.B.) is a body's heal below, credited and told to the healer as "healing given": 0x0B8B n31 charges the healer's
	// ultimate with it and leaves out by the healed only an entity whose #17625 is set (n85; B.O.B.'s 0x1537 n145 sets it),
	// so a heal of the mech charges as one of a hero's body does. modifyMade healed the pet and told nobody.
	if target == nil || target.Pet && !pkg.Healing {
		c.modifyMade(shooter, s, modify, entity, amount, pkg)
		return
	}
	// The aura a package carries is put once on a target with the whole package: a part of a period (scale under 1)
	// puts none again, and a package that is the aura alone (no amount) puts it and deals nothing.
	if scale < 1 {
		pkg.Aura = 0
	}
	if amount <= 0 {
		if pkg.Aura != 0 && !c.cfg.NoAuras {
			c.strikeAura(shooter, *target, pkg.Aura)
		}
		return
	}
	if pool != 0 {
		if pkg.Aura != 0 && !c.cfg.NoAuras {
			c.strikeAura(shooter, *target, pkg.Aura)
		}
		if v, kind := modify[stuname.M_behavior]; !(kind && v != nil && data.Int(v) == healingKind) {
			c.hurtPool(*target, pool, amount)
		}
		return
	}
	if v, kind := modify[stuname.M_behavior]; kind && v != nil && data.Int(v) == healingKind {
		if pkg.Aura != 0 && !c.cfg.NoAuras && c.strikeAura(shooter, *target, pkg.Aura) && c.auraChanges(pkg.Aura) {
			return // the aura heals by itself (auraChanges)
		}
		c.healThrough(shooter, *target, amount, pkg.Tags, told, pkg.Through, pkg.Pools)
		return
	}
	before := c.vitalsOf(*target).Total()
	c.damage(shooter, *target, amount, false, pkg, c.stateFrame(s), false)
	c.tellSourceDealt(shooter, told, *target, before-c.vitalsOf(*target).Total(), pkg.Tags)
}

// stateFrame is the command frame a graph's state ran in: a package's hit is of that frame, as a melee's was.
func (c *Combat) stateFrame(s *runtime.State) int {
	if comp := s.Inst.Comp; comp.FrameMS > 0 {
		return comp.Now / comp.FrameMS
	}
	return c.tick
}

// healFrom is a healing the shooter gives a target: under the combat modifiers its tags meet (a modifier's m_damageTags and
// m_rejectDamageTags lists: the Biotic Grenade's anti-heal 0C72 n17 refuses a heal tagged 0x293E; after
// commit 9a1ffda6, where a heal met the modifiers with no tags), credited to the healer's numbers, and told to the healer's
// graphs (tellHealed) with the package's tags, which charge the ultimate. With no healer (nil: the package's source
// is no player) the target is healed under its own modifiers, nobody is credited, and the one healed is told "healed" with
// the source as its healer (tellTargetHealed). source is the package's source entity (0: the healer's own); a made entity
// that is the source is told its "healing given" too (tellSourceHealed). The heal fills only the pools its package names
// (Package.Pools).
func (c *Combat) healFrom(healer Combatant, target Target, amount float64, pkg Package, source uint32) {
	c.healThrough(healer, target, amount, pkg.Tags, source, nil, pkg.Pools)
}

// healThrough is healFrom of a heal that passed through the entities through on its way (Package.Through), into the pools
// named (nil: every pool).
func (c *Combat) healThrough(healer Combatant, target Target, amount float64, tags []uint64, source uint32, through []uint32, pools *[3]bool) {
	v := c.vitalsOf(target)
	// A PhaseOut of m_type ENEMY_AND_FRIENDLY keeps out an ally's heal (status.go). A heal that no player gives (a health pack's,
	// a spawn room's) is no ally's and lands: Meteor Strike drops its pack block #11252 (0xC51 n134) at the dive's end (n28)
	// while its PhaseOut n161 stays on to the strike's end (n48), and the pack (0x46 n1) tests only #11252, death and anti-heal.
	// INFERRED from that data; refuted by a retail pack that a phased body takes with no heal.
	if v.Dead() || healer != nil && healer.Body() != target.Entity && c.phasedFromAllies(target) {
		return
	}
	var mods Mods
	if !c.cfg.NoMods {
		var by *runtime.Component
		var source uint32
		if healer != nil {
			by, source = scriptComponent(healer.Script()), healer.Body()
		}
		var scale float64
		scale, mods = c.modScaleThrough(by, c.targetComponent(target), true, tags, source, target.Entity, through)
		amount *= scale
	}
	given := v.healIn(amount, pools)
	if given <= 0 {
		return
	}
	c.tellHealAmplified(mods, given, amount, target.Entity)
	if healer != nil {
		healer.Stats().Event(stats.EventHealing, given)
		v.recordHeal(healer, c.now, given)
		c.tellHealed(healer, target, given, tags)
	} else if source != 0 {
		c.tellTargetHealed(source, target, given, tags) // a health pack's heal: the one healed is told, nobody is credited
	}
	if target.Player != nil {
		target.Player.Stats().Event(stats.EventHealed, given)
	}
	c.tellSourceHealed(healer, source, target, given, tags)
	c.tellTarget(target, v)
}

// statePools are the base pools a ModifyHealth state's change reaches: its m_affectsHealth (+0x118), m_affectsArmor (+0x120)
// and m_affectsShields (+0x128), STUStatescriptStateModifyHealth's schema fields. DATA (every ModifyHealth state
// of the install): 204 set all three; 5 the shields alone (0x0B32 uid 150, the pulse's branch for an entity without the
// barrier tag 0x3A; 0x073B; 0x13C3, a unit's graph on 0x1EBD); 4 health and armour; 3 health alone; 3 armour alone; and 2
// (0x0033, 0x0E62) write the shields flag only, with an amount of the owner's shield level. nil when the state writes none
// of the three: every pool. A flag the state leaves out beside one it writes counts as not set, INFERRED from those two
// states' amounts (the shield level) and the client's having no code for the state that would give another default.
func statePools(s *runtime.State) *[3]bool {
	var pools [3]bool
	written := false
	for kind, name := range map[int]string{world.HealthPool: "m_affectsHealth", world.ArmourPool: "m_affectsArmor",
		world.ShieldsPool: "m_affectsShields"} {
		if cfg := s.Field(name); cfg != nil {
			written = true
			pools[kind] = expr.Truthy(s.Evaluate(cfg, false))
		}
	}
	if !written {
		return nil
	}
	return &pools
}

// combatantOf is the player whose body or own entity the entity is.
func (c *Combat) combatantOf(entity uint32) (Combatant, bool) {
	for _, p := range c.cfg.Arena.Combatants() {
		if p.Body() == entity || p.PlayerEntity() == entity {
			return p, true
		}
	}
	return nil, false
}

// BotDealer is an arena that gives a training bot's own combatant, the dealer of what the bot's own graphs do to it.
type BotDealer interface {
	BotCombatant(b *bots.Bot) (Combatant, bool)
}
