// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Maker is a pet with a master: the player's entity, or the made entity that made this one.
type Maker interface {
	MasterEntity() uint32
}

// AuthoredShooter supplies a body created by a graph that can deal its own
// packages when it has no player to credit.
type AuthoredShooter interface {
	AuthoredShooter(entity uint32) (Combatant, bool)
}

// HostedHealth supplies the live pool of a map object to a script package.
type HostedHealth interface {
	HostedHealth(entity uint32) (Subject, bool)
}

// creditOf follows the source's chain of makers to the player behind the package.
// An authored NPC with no player master deals its own package.
func (c *Combat) creditOf(source uint32) (Combatant, bool) {
	var authored Combatant
	shooters, _ := c.cfg.Arena.(AuthoredShooter)
	for range 8 { // far more than any chain of makers: a loop in the masters must end
		if p, ok := c.combatantOf(source); ok {
			return p, true
		}
		if authored == nil && shooters != nil {
			if body, ok := shooters.AuthoredShooter(source); ok {
				authored = body
			}
		}
		var master uint32
		// every made entity, not only those with pools of their own: Molten Core's pool 2903 (no pools) puts aura 04A:030C
		// whose graph 16DE hurts with m_instigator #27, the aura's owner = its sender, the pool; walked through the pets
		// alone, the pool had no master, the damage no credit, and it was dropped (live 2026-11-03: no damage over time)
		for _, g := range c.cfg.Arena.Ghosts() {
			if m, ok := g.(Maker); ok && g.Entity() == source {
				master = m.MasterEntity()
				break
			}
		}
		if master == 0 || master == source {
			break
		}
		source = master
	}
	return authored, authored != nil
}

// modifyMade gives a graph's package to the independent pools of a made entity or hosted object.
// Damage goes through the modifiers, the dealer's script's and then the entity's, and takes the shields, the armour and last the
// health, and is credited to the dealer. The attack counts for the assists, the killer is set when the health
// is gone and nothing holds the entity from dying, the entity's
// statescript is told its health and the hit (petHurt), and the dealer is told the hit (tellHit: 25001 to his client and the
// damage dealt to his statescript, as a training bot's hit by the same package is told through damage). A package that names
// a pool (m_healthPoolFamily) hurts the parts of that identifier alone. Damage to a unit counts as hero damage, as for a
// shot (petShot). A healing fills the entity's pools under the modifiers and credits nothing. It reports whether the entity
// is one with pools.
//
// The 25001 is what shows a unit's health bar to its dealer. The plate graph 0x0D24 shows the bar (n44 -> n78, #17549) when
// any of seven terms holds, one being n45's STUConfigVarEntityDamagedRecentlyByLocalPlayer of the body (#8154, within 5 s);
// that evaluator answers the flag the health component (51) sets each frame for every entity of the local player's
// component 59 ring whose frame is within 5 s; the ring is filled only by the 25001 combat hit handler (case 0x61A9),
// with the message's target (+0x78) and frame (+0x84). The evaluator's
// reading; the PC offsets and the dispatch case are confirmed on the PC build.
func (c *Combat) modifyMade(shooter Combatant, s *runtime.State, modify data.Object, entity uint32, amount float64, pkg Package) bool {
	subject, ok := c.Resolve(entity)
	if !ok {
		if hosted, canHost := c.cfg.Arena.(HostedHealth); canHost {
			subject, ok = hosted.HostedHealth(entity)
		}
	}
	if !ok || !subject.Pet {
		return false
	}
	v := subject.Vitals
	if v.Dead() {
		return true
	}
	on := subject.component()
	if behavior, named := modify[stuname.M_behavior]; named && behavior != nil && data.Int(behavior) == healingKind {
		if poolOf(s) != 0 {
			return true // a heal aimed at a pool is not run (hurtPool)
		}
		if !c.cfg.NoMods {
			amount *= ModScale(scriptComponent(shooter.Script()), on, true, nil, shooter.Body(), entity)
		}
		if v.healIn(amount, pkg.Pools) > 0 && subject.Tell != nil {
			subject.Tell()
		}
		return true
	}
	if amount > 0 && v.NoHealthLeft() && v.Killer == 0 && !c.Unkillable(entity) {
		// The hold that kept it at no health is over and it dies this tick: its graph's own last package only names who broke it and
		// with what (D.Va's mech 0x276 n7). Refused as any other, as n20 still holds the mech invincible, it left the death with no
		// killer. INFERRED from n7, which the data gives the breaking hit's dealer and weapon.
		v.setBlow(shooter, pkg, false, amount)
		return true
	}
	if c.refuses(pkg, entity) {
		if amount > 0 {
			c.tellHitInvincible(shooter, entity, false, pkg.Tags)
		}
		return true
	}
	var by Mods
	unmodified := amount
	scale := 1.0
	if !c.cfg.NoMods {
		// The other party the modifiers' filters test is the package's own source (m_customHitReactSourcePos) where it names one, else the
		// credited body. HYPOTHESIS from data (ModifyHealth is server-only, no client reader): Ice Wall piece 0x636 ends itself
		// with n2 Wait(#215 = 0x622's #567, 5 s) -> n3 ModifyHealth 999999 sourced from itself, while its n12 damage taken
		// factor 0 holds for sources friendly to Mei other than the piece; tested as Mei (the credit) the wall never ended.
		party := shooter.Body()
		if expr.ValidEntity(pkg.Source) {
			party = pkg.Source
		}
		scale, by = modScaleBy(scriptComponent(shooter.Script()), on, false, pkg.Tags, party, entity)
		amount *= scale
	}
	defer c.scaleHits(scale)()
	if amount <= 0 {
		return true
	}
	if lowest, floor, kept := c.unkillableFloor(entity, v.MostTotal()); kept && !c.lethal(pkg, entity) { // as a strike's (damage): a held entity keeps its floor
		kept := min(amount, v.Total()-lowest)
		c.tellFloored(floor, shooter, entity, amount-max(kept, 0), max(kept, 0), unmodified)
		if amount = kept; amount <= 0 {
			return true
		}
	}
	if pool := poolOf(s); pool != 0 {
		if v.HurtParts(pool, amount) > 0 && subject.Tell != nil {
			subject.Tell()
		}
		return true
	}
	levels := v.partLevels()
	dealt := v.damageIn(amount, pkg.Pools)
	if dealt <= 0 {
		return true
	}
	if eventlog.On {
		eventlog.Damaged(dealt, sideOf(shooter), shooter.Body(), "object", entity)
	}
	c.tellAmplified(by, unmodified, dealt, entity)
	lethal := c.lethal(pkg, entity)
	barrierBroke := v.NoHealthLeft() && c.isMadeBarrier(entity)
	c.petHurt(shooter, subject, dealt, pkg, false, lethal)
	flags := 0
	if v.NoHealthLeft() && (lethal || !c.Unkillable(entity)) && !barrierBroke {
		flags |= Killing
	}
	c.tellHit(shooter, Target{Entity: entity, Pet: true}, dealt, flags, c.stateFrame(s), pkg.Tags, c.poolParts(v, levels))
	if c.isUnit(entity) {
		shooter.Stats().Add(guidname.StatHeroDamage, dealt)
		if c.cfg.Damaged != nil {
			c.cfg.Damaged(shooter, Target{Entity: entity, Pet: true}, dealt, pkg.Loadout)
		}
	}
	return true
}
