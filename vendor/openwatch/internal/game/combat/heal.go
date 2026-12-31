// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// Pet is a made entity that acts for a player with a script of its own (a mech, a turret). It is one of Arena.Ghosts(), told from
// the others by having health. Combat keeps its Vitals with those of the bodies,
// and the pet is reached through Resolve like any other entity.
type Pet interface {
	observers.Body
	// PetPools are its health, armour and shields; false when it has none and so is no pet.
	PetPools() ([3]float64, bool)
}

// BodyPet is a pet made from a body definition, which can be shot as a body. With nobody driving it, it is a target of its own
// that its master's team and credit go with; while the master drives it, it is the master's target (Driver).
type BodyPet interface {
	Pet
	Maker
	// PetBody is where it stands, its definition and whether it is crouched; not ok when it stands nowhere (no mover, gone, dead).
	PetBody() (feet Vec, definition uint64, crouched, ok bool)
	// PetDriven reports whether its master's controls drive it.
	PetDriven() bool
}

// Subject is an entity's pools and the script to notify when they change.
type Subject struct {
	Entity uint32
	Vitals *Vitals
	// Tell tells the entity's own statescript the health after it changed (nil: it has none).
	Tell func()
	// Pet reports that the entity's pools are managed independently of a player's body or bot.
	Pet bool
	// Script is the entity's own statescript (nil: it has none).
	Script func() *driver.BodyScript
	// Component is the statescript of a directly hosted health pool.
	Component *runtime.Component
}

func (s Subject) component() *runtime.Component {
	if s.Component != nil {
		return s.Component
	}
	if s.Script != nil {
		return scriptComponent(s.Script())
	}
	return nil
}

// Resolve finds who an entity is, for what has to act on one of a player's bodies without knowing which: a player's body,
// a bot, a pet, and a player's own entity, which stands for the body their controls drive now: the pet while they drive one (a
// partner's script asks for its owner). False for an entity that is none of these or has no body in the world.
func (c *Combat) Resolve(entity uint32) (Subject, bool) {
	for t := range c.eachTarget() {
		if t.Entity == entity {
			return c.subjectOf(t), true
		}
	}
	for _, p := range c.cfg.Arena.Combatants() {
		if p.PlayerEntity() == entity && p.HasBody() && p.Spawned() && p.Connected() {
			body := p.Body()
			if d, ok := p.(Driver); ok {
				if drive, driving := d.Driving(); driving {
					body = drive.Entity
				}
			}
			return c.Resolve(body)
		}
	}
	for _, pet := range c.pets() {
		if pet.Entity() == entity {
			pools, _ := pet.PetPools()
			return Subject{Entity: entity, Vitals: c.vitalsFor(entity, pools), Tell: c.tellPet(pet.Script, entity), Pet: true,
				Script: pet.Script}, true
		}
	}
	return Subject{}, false
}

// subjectOf is a target as a subject.
func (c *Combat) subjectOf(t Target) Subject {
	v := c.vitalsOf(t)
	s := Subject{Entity: t.Entity, Vitals: v}
	if t.Pet { // its health and its messages are its own, not its master's
		s.Pet = true
		s.Tell = c.tellPet(t.PetScript, t.Entity)
		s.Script = t.PetScript
		return s
	}
	if t.Player != nil {
		s.Tell = c.tellScript(t.Player.Script, t.Entity)
		s.Script = t.Player.Script
	}
	if b := t.Bot; b != nil {
		s.Tell = func() { c.botHealth(b, v) }
		s.Script = func() *driver.BodyScript { return c.cfg.Arena.BotScript(b, false) }
	}
	return s
}

// tellScript is the call that gives an entity's script its health (nothing when the script is gone).
func (c *Combat) tellScript(script func() *driver.BodyScript, entity uint32) func() {
	return func() {
		v := c.vitals[entity]
		if s := script(); s != nil && v != nil {
			c.holdShown(entity, v)
			v.Tell(s)
		}
	}
}

// pets are the visible made entities that have health of their own.
func (c *Combat) pets() []Pet {
	if arena, ok := c.cfg.Arena.(interface{ PetBodies() []Pet }); ok {
		return arena.PetBodies()
	}
	var out []Pet
	for _, g := range c.cfg.Arena.Ghosts() {
		if pet, ok := g.(Pet); ok {
			if _, has := pet.PetPools(); has {
				out = append(out, pet)
			}
		}
	}
	return out
}

// vitalsFor is the health record of an entity combat has no target for, made at full the first time it is asked for.
func (c *Combat) vitalsFor(entity uint32, pools [3]float64) *Vitals {
	if v := c.vitals[entity]; v != nil {
		return v
	}
	v := NewVitals(entity, pools[0], pools[1], pools[2])
	c.vitals[entity] = v
	c.vitalOrder = append(c.vitalOrder, entity)
	return v
}

// HealEntity gives an entity health with no healer to credit (a health pack's): its health first, then its armour and
// shields, under the entity's healing taken modifiers. The entity is resolved (Resolve), so the heal reaches the right one
// of a player's bodies. It returns what the entity took; a dead one, or an entity that is none, takes none.
func (c *Combat) HealEntity(entity uint32, amount float64) float64 {
	subject, ok := c.Resolve(entity)
	if !ok || subject.Vitals.Dead() {
		return 0
	}
	var mods Mods
	if !c.cfg.NoMods && subject.Script != nil {
		var scale float64
		scale, mods = modScaleBy(nil, scriptComponent(subject.Script()), true, nil, 0, entity)
		amount *= scale
	}
	given := subject.Vitals.Heal(amount)
	if given > 0 {
		c.tellHealAmplified(mods, given, amount, entity)
		if subject.Tell != nil {
			subject.Tell()
		}
	}
	return given
}

// tellHealed is the engine's "healing given" to the healer's body script with what a heal gave and its tags: 0x0B8B
// charges the ultimate with it (n31) unless the heal's tags or the healed leave it out; and its "healed" (message.healed,
// 0043.025, through expr.Names.Healed) to the statescript of the one healed with the same parameters and the healer, which no
// graph sends (after commit c6a7e5c6, combat/events.go healEvents; MEASURED in the identifier
// table's evidence: the healer 003E, the healed 003F, the amount 0040, the tags 0041).
func (c *Combat) tellHealed(healer Combatant, target Target, given float64, tags []uint64) {
	if c.cfg.Healed != nil {
		c.cfg.Healed(healer, target, given)
	}
	c.tellTargetHealed(healer.Body(), target, given, tags)
	if script := steeredScript(healer); script != nil {
		script.Comp.SendMessage(guidname.MessageHealingGiven, &runtime.Params{ByID: healParams(given, tags, target)}, healer.Body())
	}
}

// tellTargetHealed is "healed" (expr.Names.Healed) to the statescript of the one healed, with the amount, the tags, the one
// healed and by as the healer: a player's body, or for a heal no player is credited with the package's source (a health
// pack). Survival Expert (0xBA4 n0 -> n4 -> n3) sums the amount of every heal whose tags hold the pack's 0x4AB. The amount
// goes as healedAmount too, which the body graph 0x1C7 reads for a heal tagged 0x4921 (Baptiste's grenade): without it his
// confirmation sound (18EB n12) never played.
func (c *Combat) tellTargetHealed(by uint32, target Target, given float64, tags []uint64) {
	if c.cfg.Names == nil {
		return
	}
	comp := c.targetComponent(target)
	if comp == nil {
		return
	}
	healed, healerParam := c.cfg.Names.Healed()
	params := healParams(given, tags, target)
	params[healerParam] = expr.Entity{ID: by}
	params[healedAmount] = expr.F32(given)
	comp.SendMessage(healed, &runtime.Params{ByID: params}, by)
}

// healParams are a heal's parameters as "healing given" and "healed" carry them: the amount, the tags and the one healed.
func healParams(given float64, tags []uint64, target Target) map[int]expr.Value {
	return map[int]expr.Value{healAmount: expr.F32(given), healTags: tagList(tags), healTarget: expr.Entity{ID: target.Entity}}
}

// tellSourceHealed posts "healing given" (guidname.MessageHealingGiven, tellHealed's parameters) to the statescript of a made entity that is a
// heal's source, besides its healer's body: Moira's orb counts what its aura gave (10FF n15 EntryGameMessage 0044 param 0040
// -> #10378, n3 #10379 += #10378, n5 #10379 >= #10380 = 300 * ruleset #12618, n6 destroys it), a count the healer's body
// cannot hold. INFERRED from the graph (the orb's graph listens for the message, so it is posted to the source entity); that
// the healer's body is told as well is 0x0B8B n31's ultimate charge. A source that is the healer's body, no made entity or
// one without a statescript is told nothing more.
func (c *Combat) tellSourceHealed(healer Combatant, source uint32, target Target, given float64, tags []uint64) {
	if source == 0 || (healer != nil && source == healer.Body()) {
		return
	}
	comp := c.sourceComponent(source)
	if comp == nil || (healer != nil && scriptComponent(steeredScript(healer)) == comp) {
		return
	}
	comp.SendMessage(guidname.MessageHealingGiven, &runtime.Params{ByID: healParams(given, tags, target)}, source)
}

// tellSourceDealt posts "damage dealt" to the statescript of a made entity that is a damage's source, besides its dealer's body, as
// tellSourceHealed does for a heal. DATA: Moira's damage orb counts it: 0x1100 n15 EntryGameMessage 0012 param 0x13 -> #336, n3 #11807 += #336,
// n4 #11807 >= #11806 = 200 * ruleset #12619, n5 destroys it; its aura 0x1101 n14 names the orb the damage's source (STUStatescriptStateCombatModCache from #40).
// Untold, the orb was never spent. INFERRED, as for the heal: the graph listens, so the source is told.
func (c *Combat) tellSourceDealt(dealer Combatant, source uint32, target Target, dealt float64, tags []uint64) {
	if dealt <= 0 || source == 0 || (dealer != nil && source == dealer.Body()) {
		return
	}
	comp := c.sourceComponent(source)
	if comp == nil || (dealer != nil && scriptComponent(steeredScript(dealer)) == comp) {
		return
	}
	comp.SendMessage(guidname.MessageDamageDealt, &runtime.Params{ByID: map[int]expr.Value{
		paramAmount: expr.F32(dealt), paramVictim: expr.Entity{ID: target.Entity}, paramTags: tagList(tags), paramPools: expr.Array{}, paramHitScale: expr.F32(1),
	}}, source)
}

// sourceComponent is the statescript component of a made entity that is a package's source: a ghost's (a pet, a turret) or
// a projectile entity's (ProjectileComponents); nil for none.
func (c *Combat) sourceComponent(source uint32) *runtime.Component {
	for _, g := range c.cfg.Arena.Ghosts() {
		if g.Entity() == source {
			return scriptComponent(g.Script())
		}
	}
	if p, ok := c.cfg.Projectile.(ProjectileComponents); ok {
		return p.ComponentOf(source)
	}
	return nil
}

// RestorePools raises an entity's pools to a rewind's (nodes.HealthKeeper): each kind to the value, at most its maximum, never
// lower than it is (HYPOTHESIS, gap-rewind-health: a rewind gives back, it takes nothing), with no healer to credit and no
// healing-taken modifier (it is no heal: the rewind's graph counts it as its own stat, 0x1A n49). The entity is resolved as
// HealEntity resolves it. It returns what the entity took; a dead one takes none. After commit
// fcd879dc.
func (c *Combat) RestorePools(entity uint32, to [3]float64) float64 {
	subject, ok := c.Resolve(entity)
	if !ok || subject.Vitals.Dead() {
		return 0
	}
	given := subject.Vitals.RaiseTo(to)
	if given > 0 && subject.Tell != nil {
		subject.Tell()
	}
	return given
}

// LowerTo takes an entity's pools down to share of their maximum total, as a hit takes them (Vitals.Damage: shields, then
// armour, then health; the armour block applies), with no attacker to credit and no damage modifier: the test command that
// hurts a bot before a heal is measured (match HurtBots). The entity is resolved as HealEntity resolves it and its own
// statescript is told; a dead one, or one already at or below the share, takes nothing. It returns what the pools lost.
func (c *Combat) LowerTo(entity uint32, share float64) float64 {
	subject, ok := c.Resolve(entity)
	if !ok || subject.Vitals.Dead() {
		return 0
	}
	v := subject.Vitals
	taken := 0.0
	for range 4 { // the armour block can leave the first pass short of the share
		over := v.Total() - max(0, share)*v.MostTotal()
		if over <= 1e-6 {
			break
		}
		taken += v.Damage(over)
	}
	if taken > 0 && subject.Tell != nil {
		subject.Tell()
	}
	return taken
}

// LowerPoolsTo takes each pool kind of an entity down to a value (never up, never below nothing; the health kept at 1 at
// least, so that it is no kill), with no attacker and no armour block: a body made again for a server fault (match
// restartBodyScript) takes back the pools the failed one had. Its own statescript is told. It returns what the pools lost.
func (c *Combat) LowerPoolsTo(entity uint32, to [3]float64) float64 {
	subject, ok := c.Resolve(entity)
	if !ok || subject.Vitals.Dead() {
		return 0
	}
	v := subject.Vitals
	to[world.HealthPool] = max(to[world.HealthPool], 1)
	taken := 0.0
	for kind := range v.Now {
		if over := v.Now[kind] - max(0, to[kind]); over > 1e-6 {
			v.spend(kind, over)
			taken += over
		}
	}
	if taken > 0 && subject.Tell != nil {
		subject.Tell()
	}
	return taken
}
