// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stats"
)

// SetPools gives a pet whose graphs' HealthPool states make its pools (a made entity) new maxima, by kind: each kind's
// amount gains what is given, held within its maximum, and what changed goes to the clients with the next health
// update. Its record is made, empty, the first time. It returns the pools now.
func (c *Combat) SetPools(entity uint32, most, gained [3]float64) [3]float64 {
	v := c.vitals[entity]
	if v == nil {
		v = NewVitals(entity, 0, 0, 0)
		c.vitals[entity] = v
		c.vitalOrder = append(c.vitalOrder, entity)
	}
	v.SetMost(most, gained)
	return v.Now
}

// UnitControllers is an arena whose made bodies can be units: a body a made controller plays, the AI player the unit is.
type UnitControllers interface {
	// UnitController is the made controller that plays the body; false for a body no made controller plays.
	UnitController(body uint32) (controller uint32, ok bool)
}

// PetDied tells the statescript of master's pet it died, as a player's is told (diedParams): with the killer combat knows, the
// killing blow and who assisted, which D.Va's mech (0x276 n116) shows in the kill feed. For a made unit a player killed, it tells
// the killer the elimination (unitEliminated).
func (c *Combat) PetDied(entity, master uint32, script *driver.BodyScript) {
	v := c.vitals[entity]
	if v == nil || v.Killer == 0 {
		TellDied(script, entity, 0)
		return
	}
	if script != nil {
		script.Comp.SendMessage(guidname.MessageDied,
			diedParams(v.Killer, v.blowCritical, v.blowLoadout, v.blowDamage, v.blowTags, c.petAssisters(v, master)), v.Killer)
	}
	c.unitEliminated(entity, v)
}

// petAssisters are the players who assisted the death of master's pet; nobody assists its own side's (Self-Destruct).
func (c *Combat) petAssisters(v *Vitals, master uint32) []Combatant {
	killer, ok := c.combatantOf(v.Killer)
	if !ok {
		return nil
	}
	owner, ok := c.combatantOf(master)
	if ok && owner.Team() == killer.Team() {
		return nil
	}
	assisters, _ := c.assistKinds(v, killer, owner, c.credited(v, killer, owner))
	return assisters
}

// unitEliminated is a made unit's death by a player, told as a training bot's is (botDied): the kill counted, the ELIMINATED
// notice naming the unit's controller (the entity the HUD names a unit by, as a bot's NoticeEntity), the credit of the others
// who hurt it, and the engine's elimination message (0x93) to the killer with the killing blow's tags and critical. Its 143
// listeners act on it (Swift Strike's reset 0x01DB n9 -> n34, whose filter m_acceptBitmask 1 the unit's body word passes with
// the body kind; the kill sound 0x01C7 n130; the weapons' TrackStat). A body no made controller plays (a hero's pet), a
// death with no killer (the engine's destroy) and a killer no player stands behind are not eliminations here. INFERRED
// (the engine's own: no graph sends 0x93, which 143 entries take): a unit is the engine's AI player, so its death is told
// as the other AI player's, the training bot's, with the credit flag.
func (c *Combat) unitEliminated(entity uint32, v *Vitals) {
	units, ok := c.cfg.Arena.(UnitControllers)
	if !ok || v.Killer == 0 || v.eliminated {
		return
	}
	controller, ok := units.UnitController(entity)
	if !ok {
		return
	}
	killer, ok := c.combatantOf(v.Killer)
	if !ok {
		return
	}
	v.eliminated = true
	c.countKill(killer, v.blowCritical)
	c.objectiveKill(killer, nil)
	c.killNotice(killer, controller, v)
	_, solo := c.creditOthers(v, killer, nil, controller, entity)
	if solo {
		killer.Stats().Event(stats.EventSoloKill, 1)
	}
	c.tellEliminated(killer, entity, true, true, v.blowCritical, solo, c.byWorld, v.blowTags)
}

// isUnit reports whether the entity is a made unit's body (UnitControllers).
func (c *Combat) isUnit(entity uint32) bool {
	units, ok := c.cfg.Arena.(UnitControllers)
	if !ok {
		return false
	}
	_, ok = units.UnitController(entity)
	return ok
}

// isMadeBarrier reports whether a made target's authored tags identify it as a barrier. Its break keeps the ordinary hit
// and its graph's death feedback. The 25001 Killing bit increments LocalPlayerKillCount, which draws the crosshair skull
func (c *Combat) isMadeBarrier(entity uint32) bool {
	arena, ok := c.cfg.Arena.(interface{ IsMadeBarrier(uint32) bool })
	return ok && arena.IsMadeBarrier(entity)
}

// PetEliminated tells the player who killed a pet (Vitals.Killer, a player's body) guidname.MessageEliminated about it, as
// for a training bot's death: the pet as the victim, the killing blow's tags (Vitals.blowTags), no credit flag. The match calls it
// for the death of a made entity of the kind and tags its listeners ask for (match.eliminatedMade). DATA: Winston's Mine Sweeper
// (0x00FE n146) counts at its Eliminated entry the victims that pass the kind 0x8000 (n151) and carry tag 0x41 or 0x2CC
// (n150) killed by the Tesla Cannon (0x3BF in the blow's tags, n149), so the engine tells a kill of such an entity; before,
// a pet's death went to its own script only and the count never moved. HYPOTHESIS: retail tells it with the
// final-blow flag and no solo or critical, as here.
func (c *Combat) PetEliminated(entity uint32) {
	v := c.vitals[entity]
	if v == nil || v.Killer == 0 {
		return
	}
	if killer, ok := c.combatantOf(v.Killer); ok {
		c.tellEliminated(killer, entity, true, false, false, false, false, v.blowTags)
	}
}

// TellDied gives an entity's statescript (nil: it has none) game message 003E.025, as a body's death sends it: with the
// killer, when there is one, as the killer (0012) and the attacker (00BD), sent by the killer, else by the entity. It
// returns how many nodes got it.
func TellDied(script *driver.BodyScript, entity, killer uint32) int {
	if script == nil {
		return 0
	}
	return TellComponentDied(script.Comp, entity, killer)
}

// TellComponentDied is the same death notification for an entity whose graph
// component is hosted directly, such as a map-authored mission objective.
func TellComponentDied(component *runtime.Component, entity, killer uint32) int {
	if component == nil {
		return 0
	}
	params := &runtime.Params{ByID: map[int]expr.Value{}}
	sender := entity
	if killer != 0 {
		params.ByID[paramKiller] = expr.Entity{ID: killer}
		params.ByID[paramAttacker] = expr.Entity{ID: killer}
		sender = killer
	}
	return component.SendMessage(guidname.MessageDied, params, sender)
}

// tellVitals updates heldShown before publishing an entity's pools to its statescript.
func (c *Combat) tellVitals(entity uint32, v *Vitals, script *driver.BodyScript) {
	if script == nil || v == nil {
		return
	}
	c.holdShown(entity, v)
	v.Tell(script)
}

// tellPet is tellScript for a pet, whose script gets DepletedFlag after the health.
func (c *Combat) tellPet(script func() *driver.BodyScript, entity uint32) func() {
	tell := c.tellScript(script, entity)
	return func() {
		tell()
		c.PetDepleted(entity, script())
	}
}

// PetDepleted keeps a pet's DepletedFlag: true while a StateUnkillable holds it with no health left. It is written when it changes
// alone, so a pet nothing ever holds has no such variable. The match calls it every tick too, as a hold can begin or end when the
// health is at zero already.
func (c *Combat) PetDepleted(entity uint32, script *driver.BodyScript) {
	v := c.vitals[entity]
	if script == nil || v == nil {
		return
	}
	if c.holdShown(entity, v); v.heldShown != v.heldTold {
		v.Tell(script)
	}
	noHealth := v.NoHealthLeft()
	depleted := noHealth && c.Unkillable(entity)
	was := false
	if flag := script.Comp.EntityVar(DepletedFlag, false); flag != nil {
		was = expr.Truthy(flag.Value())
	}
	if depleted || was {
		// Match component 51's liveness so 0x276 n47 can take the mech's ult press.
		script.Comp.OwnerDead = noHealth && !v.heldShown
	}
	if depleted != was {
		script.Comp.Set(DepletedFlag, depleted)
	}
}

// setBlow notes the hit that kills a pet and its dealer.
func (v *Vitals) setBlow(by Combatant, pkg Package, critical bool, dealt float64) {
	v.Killer = by.Body()
	v.blowTags, v.blowCritical, v.blowLoadout, v.blowDamage = slices.Clone(pkg.Tags), critical, pkg.Loadout, dealt
}

// petHurt is what follows any damage to a pet: dealt is the health it lost, which counts for the assists, and its killer is set
// when the health is gone and no hold keeps it from dying. Its script is told the health (with
// DepletedFlag, first) and then the hit (game message Damaged, as a training bot's is), and its hit reaction with the part
// labels the hit struck (reactToHit). The pet dies from its pools: the match sees them empty (stepMade).
//
// The hit carries the attacker, the critical and the weapon too, which D.Va's mech (0x276 n4) keeps from the hit that breaks it
// for the package that ends it (n7) and for the kill feed (n115).
func (c *Combat) petHurt(shooter Combatant, subject Subject, dealt float64, pkg Package, critical, lethal bool) {
	v, tags := subject.Vitals, pkg.Tags
	v.recordAttack(shooter, c.now, dealt, tags)
	c.addTeamPain(shooter.Body(), dealt)
	if v.NoHealthLeft() && (lethal || !c.Unkillable(subject.Entity)) {
		if v.Killer == 0 {
			c.addTeamKill(shooter.Body())
		}
		v.setBlow(shooter, pkg, critical, dealt)
		v.Slain = v.Slain || lethal
	}
	if subject.Tell != nil {
		subject.Tell()
	}
	if comp := subject.component(); comp != nil {
		comp.SendMessage(guidname.MessageDamaged, &runtime.Params{ByID: map[int]expr.Value{
			hurtAmount: expr.F32(dealt), hurtBy: expr.Entity{ID: shooter.Body()}, hurtTags: tagList(tags),
			paramAttacker: expr.Entity{ID: shooter.Body()}, paramCrit: critical, paramLoadout: loadoutAsset(pkg.Loadout),
		}}, shooter.Body())
		at := comp.World.Position(subject.Entity)
		killed := v.NoHealthLeft() && (lethal || !c.Unkillable(subject.Entity))
		from, to := shooter.Feet(), Vec{at.X, at.Y, at.Z}
		c.reactToHit(comp, subject.Entity, shooter.Body(), awayFrom(from, to), distanceBetween(from, to), dealt, killed, critical, tags, pkg.Struck)
	}
}
