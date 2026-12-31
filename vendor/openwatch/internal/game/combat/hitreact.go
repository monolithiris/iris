// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// hitReactionsClass is STUStatescriptStateAIHitReactions: a mission body's list of reactions to a hit (0xE54 n31, 0xE75, 0x1231),
// the engine's to fire. No graph sends the message it answers with (0x77A, heard by 0xE20, 0xE54, 0xE75), and its requiresDeath
// reactions are what plays such a body's death.
const (
	hitReactionsClass = "STUStatescriptStateAIHitReactions"
	hitReactionsList  = "m_hitReactions"
	// HitReactMessage is 077A.025: its parameters are 0x12 the attacker, 0x403 m_reactID, 0x95 the damage, 0x41C the hit's way, 0x407
	// whether it killed, 0x404 the part labels struck.
	HitReactMessage    uint64 = 0x024000000000077A
	reactIdentifier    uint64 = 0x0D80000000000000
	paramReactID              = 0x403
	paramReactAmount          = 0x95
	paramReactVector          = 0x41C
	paramReactDied            = 0x407 // 0xE20 n19: true takes the death branch that finds the clip
	paramReactAttacker        = 0x12
	// paramReactParts is 0x404, the hit's part labels: 0xE20 n4 binds it to #9571, which its FindAnimation searches n34, n35, n41
	// and n52 read as m_hitPartLabels (nodes.BotAnim: each label's category weighs the clip's hit category; none, the side the
	// hit came from). Sent only when the struck parts are known (Package.Struck).
	paramReactParts = 0x404
)

// hitReaction is one STUAIHitReaction.
type hitReaction struct {
	id                   uint64
	death, crit, always  bool
	last                 bool
	min, max, hold, rank float64
	near, far            float64 // m_distance: the attacker's distance the reaction asks for (0 and +Inf: any)
	tags                 []uint64
}

func reactField(o data.Object, names ...string) any {
	for _, n := range names {
		if v, ok := o[n]; ok {
			return v
		}
	}
	return nil
}

// constant is the value a constant config var holds, 0 for anything else.
func constant(v any) float64 {
	if o := data.Obj(v); o != nil {
		return data.Float(o["m_value"])
	}
	return 0
}

func parseReactions(list any) []hitReaction {
	var out []hitReaction
	for _, item := range data.Lst(list) {
		o := data.Obj(item)
		r := hitReaction{
			id:    data.GUID(reactField(o, "m_reactTypeID", "m_reactTypeID")),
			death: constant(reactField(o, "m_requiresDeath", "m_requiresDeath")) != 0,
			crit:  constant(reactField(o, "m_requiresCrit", "m_requiresCrit")) != 0,
			hold:  constant(reactField(o, "m_damageTrackHoldTime", "m_damageTrackHoldTime")),
			far:   math.Inf(1),
		}
		// m_distance (AIHitReactionDistance {m_minRange, m_maxRange}, either null for no bound) is read as the attacker's
		// distance from the body. INFERRED from the field names: the class has no client code (no PC, no console
		// runtime record). DATA: two windows, both of 0x35B3 (the Trooper's 0x1231 n6 and the Sniper's 0x14D1 n10 death by the
		// tag 0x35B2) with m_maxRange 6.5 and no m_minRange.
		if d := data.Obj(reactField(o, "m_distance")); d != nil {
			if near := data.Obj(d["m_minRange"]); near != nil {
				r.near = constant(near)
			}
			if far := data.Obj(d["m_maxRange"]); far != nil {
				r.far = constant(far)
			}
		}
		for _, tag := range data.Lst(reactField(o, "m_associatedDmgTags", "m_associatedDmgTags")) {
			r.tags = append(r.tags, data.GUID(tag))
		}
		trigger := data.Obj(reactField(o, "m_triggerType", "m_triggerType"))
		switch data.Str(trigger["$"]) {
		case "STUAIHitReactionTriggerType_Always":
			r.always = true
		case "STUAIHitReactionTriggerType_AlwaysLast":
			r.last = true
		case "STUAIHitReactionTriggerType_Range":
			r.min, r.max = constant(reactField(trigger, "m_min")), constant(reactField(trigger, "m_max"))
		}
		if p := data.Obj(reactField(trigger, "m_triggerPriority", "m_triggerPriority")); p != nil {
			// The rank is the low 16 bits of the STUStatescriptStackPriority record m_triggerPriority names, where the record's
			// own level is the
			// rule. DATA: the install's 13 trigger priorities name two records, 0x0C40000000000003 (level 10, 8 uses) and
			// 0x0C40000000000002 (level -10, 5 uses), so the two orders are the same over the data; a record whose level
			// does not follow its id would part them.
			r.rank = float64(data.GUID(reactField(p, "m_priority")) & 0xFFFF)
		}
		out = append(out, r)
	}
	return out
}

// chooseReaction picks a hit's reaction: of those it qualifies for, the one of the highest m_triggerPriority, the first of equals;
// an AlwaysLast one only when none other does. HYPOTHESIS: no client code picks them, so this order is read from the data's shape.
// The distance is the attacker's from the body.
func chooseReaction(reactions []hitReaction, killed, critical bool, dealt, distance float64, tags []uint64) (hitReaction, bool) {
	var best, last *hitReaction
	for i := range reactions {
		r := &reactions[i]
		if r.death != killed || (r.crit && !critical) || distance < r.near || distance > r.far {
			continue
		}
		if len(r.tags) > 0 && !slices.ContainsFunc(r.tags, func(t uint64) bool { return slices.Contains(tags, t) }) {
			continue
		}
		switch {
		case r.last:
			if last == nil {
				last = r
			}
			continue
		case !r.always && (dealt < r.min || dealt > r.max):
			continue
		}
		if best == nil || r.rank > best.rank {
			best = r
		}
	}
	if best == nil {
		best = last
	}
	if best == nil {
		return hitReaction{}, false
	}
	return *best, true
}

// ignoredFor reports whether a state's m_globalDoNotReactToDamageTags (STUDoNotReactDamageTag {m_doNotReactTag, m_alsoIgnoreDeathReacts})
// keep a hit with the tags from reacting: one of its tags is listed, and the hit did not kill or the entry ignores death
// reactions too. INFERRED from the field names: the state class has no client code,
// so no client picks or filters reactions. DATA: 0x1231 n6, 0x14D1 n10 and 0xE54 n32 list the tag 0x7E3 (on the projectiles of
// 0xBB and 0x1689), each with m_alsoIgnoreDeathReacts true: the asset leaves the flag's m_value out and the tag class's default
// function writes 1 for it, as the graph cache holds (the second decode of the data zero-fills it).
func ignoredFor(list any, killed bool, tags []uint64) bool {
	for _, item := range data.Lst(list) {
		o := data.Obj(item)
		tag := data.GUID(data.Obj(o["m_doNotReactTag"])["m_identifier"])
		if tag != 0 && slices.Contains(tags, tag) && (!killed || constant(o["m_alsoIgnoreDeathReacts"]) != 0) {
			return true
		}
	}
	return false
}

// reactToHit fires the hit reaction of a body whose hit reactions state is on. A reaction short of a death waits out its
// m_damageTrackHoldTime, so that a stream of bullets is not a stream of flinches. The way is the unit vector from the attacker
// to the body, the distance between them, struck the part labels the hit struck (none: not sent).
func (c *Combat) reactToHit(comp *runtime.Component, entity, attacker uint32, way Vec, distance, dealt float64, killed, critical bool, tags, struck []uint64) {
	if comp == nil {
		return
	}
	for _, state := range comp.StatesOf(hitReactionsClass) {
		if !state.Active {
			continue
		}
		if ignoredFor(state.Node.Fields["m_globalDoNotReactToDamageTags"], killed, tags) {
			return
		}
		r, ok := chooseReaction(parseReactions(state.Node.Fields[hitReactionsList]), killed, critical, dealt, distance, tags)
		if !ok || (!killed && c.now < c.reactedUntil[entity]) {
			return
		}
		if c.reactedUntil == nil {
			c.reactedUntil = map[uint32]float64{}
		}
		c.reactedUntil[entity] = c.now + r.hold
		params := map[int]expr.Value{
			paramReactAttacker: expr.Entity{ID: attacker},
			paramReactID:       expr.Asset{GUID: reactIdentifier | (r.id & 0xFFFFFFFF)},
			paramReactAmount:   dealt,
			paramReactVector:   expr.Vec3{X: way[0], Y: way[1], Z: way[2]},
			paramReactDied:     killed,
		}
		if len(struck) > 0 {
			params[paramReactParts] = tagList(struck)
		}
		comp.SendMessage(HitReactMessage, &runtime.Params{ByID: params}, attacker)
		return
	}
}

const (
	// partDamageMessage is 0788.025, which 0xE54 and 0xE75 hear to add a hit on one part of the body up (0xE75 n29 -> n25: #9809, #9810,
	// #9812 by the part label 0x20, 0x21, 0x22, against #9813) and show that part broken (n26..n28, the data flows 0x61E, 0x61F, 0x621).
	// No graph sends it: the engine does, as it does 0x77A. Its parameters are the amount, the damage tags and the part label.
	partDamageMessage = 0x0240000000000788
	paramPartAmount   = 0x13
	paramPartTags     = 0x3D
	paramPartLabel    = 0x40A
	// regionSlack is how far past the first hit a ray still looks for the volume it struck (the shot's own trace found it).
	regionSlack = 1e-3

	fieldPartGroups    = "m_bodyPartDamageGroups"
	fieldGroupHealth   = "m_groupHealth"             // m_groupHealth
	fieldGroupLabels   = "m_partLabels"              // m_partLabels
	fieldGroupScalars  = "m_damageTagScalars"        // m_damageTagScalars
	fieldGroupAlways   = "m_alwaysReceiveDamageTags" // m_alwaysReceiveDamageTags
	fieldScalarTag     = "m_damageTags"              // m_damageTags
	fieldScalarValue   = "m_damageScalar"            // m_damageScalar
	fieldReactType     = "m_reactTypeID"             // m_reactTypeID
	fieldPartLabel     = "m_partLabel"               // m_partLabel
	fieldConfigVarList = "m_configVars"
	fieldIdentifier    = "m_identifier"
)

// partGroup is one STUAIBodyPartDamageGroup of a body's hit reactions: damage to its parts (or with an m_alwaysReceiveDamageTags tag,
// wherever it lands) wears m_groupHealth down, each tag of m_damageTagScalars multiplying it, and the group's m_reactTypeID reaction
// fires when it is gone (0xE75: 0x26C8, the unit's broken part). The arithmetic is read from the field names: no client code runs it.
type partGroup struct {
	health  float64
	react   uint64
	labels  []uint64
	always  []uint64
	scalars map[uint64]float64
}

func configGUIDs(v any, fields ...string) []uint64 {
	var out []uint64
	for _, item := range data.Lst(data.Obj(v)[fieldConfigVarList]) {
		if g := data.GUID(reactField(data.Obj(item), fields...)); g != 0 {
			out = append(out, g)
		}
	}
	return out
}

func parsePartGroups(list any) []partGroup {
	var out []partGroup
	for _, item := range data.Lst(list) {
		o := data.Obj(item)
		g := partGroup{health: constant(reactField(o, fieldGroupHealth, "m_groupHealth")), react: data.GUID(reactField(o, fieldReactType, "m_reactTypeID")), scalars: map[uint64]float64{},
			labels: configGUIDs(reactField(o, fieldGroupLabels, "m_partLabels"), fieldPartLabel, "m_partLabel"), always: configGUIDs(reactField(o, fieldGroupAlways, "m_alwaysReceiveDamageTags"), fieldIdentifier)}
		for _, s := range data.Lst(reactField(o, fieldGroupScalars, "m_damageTagScalars")) {
			scalar := data.Obj(s)
			if tag := data.GUID(data.Obj(reactField(scalar, fieldScalarTag, "m_damageTags"))[fieldIdentifier]); tag != 0 {
				g.scalars[tag] = constant(reactField(scalar, fieldScalarValue, "m_damageScalar"))
			}
		}
		out = append(out, g)
	}
	return out
}

// wear is how much of a hit counts against the group: 0 when it misses its parts and carries none of its always tags.
func (g partGroup) wear(region uint64, amount float64, tags []uint64) float64 {
	if !slices.Contains(g.labels, region) && !slices.ContainsFunc(tags, func(t uint64) bool { return slices.Contains(g.always, t) }) {
		return 0
	}
	for _, tag := range tags {
		if scalar, ok := g.scalars[tag]; ok {
			amount *= scalar
		}
	}
	return amount
}

// partHurt tells a made body, or a unit's body a player has, which part a hit landed on and wears down its part damage groups.
func (c *Combat) partHurt(shooter Combatant, target Target, region uint64, amount float64, tags []uint64) {
	comp := c.targetComponent(target)
	if comp == nil || region == 0 || !target.Pet && len(comp.StatesOf(hitReactionsClass)) == 0 {
		return
	}
	comp.SendMessage(partDamageMessage, &runtime.Params{ByID: map[int]expr.Value{
		paramPartAmount: expr.F32(amount), paramPartTags: tagList(tags), paramPartLabel: expr.Asset{GUID: region},
	}}, shooter.Body())
	for _, state := range comp.StatesOf(hitReactionsClass) {
		if !state.Active {
			continue
		}
		for i, g := range parsePartGroups(state.Node.Fields[fieldPartGroups]) {
			key := partGroupKey{target.Entity, state.Node.Pos, i}
			if c.partsBroken[key] {
				continue
			}
			worn := g.wear(region, amount, tags)
			if worn <= 0 {
				continue
			}
			if c.partsWorn == nil {
				c.partsWorn, c.partsBroken = map[partGroupKey]float64{}, map[partGroupKey]bool{}
			}
			c.partsWorn[key] += worn
			if c.partsWorn[key] >= g.health {
				c.partsBroken[key] = true
				comp.SendMessage(HitReactMessage, &runtime.Params{ByID: map[int]expr.Value{
					paramReactAttacker: expr.Entity{ID: shooter.Body()},
					paramReactID:       expr.Asset{GUID: reactIdentifier | (g.react & 0xFFFFFFFF)},
					paramReactAmount:   amount,
					paramReactDied:     false,
				}}, shooter.Body())
			}
		}
	}
}

// DamageFrom is what a foe's body did to an entity in the last CreditWindow seconds.
func (c *Combat) DamageFrom(entity, foe uint32) float64 {
	v := c.vitals[entity]
	return v.DamageFrom(foe, c.now)
}

// DamageFrom reports recent damage by the named body, including for vitals
// owned by a hosted map object.
func (v *Vitals) DamageFrom(foe uint32, now float64) float64 {
	if v == nil {
		return 0
	}
	total := 0.0
	for _, a := range v.attacks {
		if now-a.At <= CreditWindow && a.By.Body() == foe {
			total += a.Amount
		}
	}
	return total
}

// partGroupKey names one part group of one body.
type partGroupKey struct {
	entity uint32
	node   int
	group  int
}

// distanceBetween is how far one point is from another.
func distanceBetween(from, to Vec) float64 {
	d := Vec{to[0] - from[0], to[1] - from[1], to[2] - from[2]}
	return math.Sqrt(dot(d, d))
}

// awayFrom is the unit way from a point to another, the zero vector for one place.
func awayFrom(from, to Vec) Vec {
	d := Vec{to[0] - from[0], to[1] - from[1], to[2] - from[2]}
	n := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	if n == 0 {
		return Vec{}
	}
	return Vec{d[0] / n, d[1] / n, d[2] / n}
}
