// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

// Three evaluators that ask the world only what every world can say of an entity: whether it holds it (EntityValid), where
// it places it (Position), the definition it was made from (DefinitionAsker) and the hero roster (HeroRoster). They answer
// the same whichever world asks, the mode's, a map object's, a made entity's or a body's.

// EntityScaleClass is STUConfigVarGetEntityScale {m_entity (+0x10)}. needs the world (ctx vt+0x30; none: no value),
// evaluates m_entity to an id and asks, which looks the id up (vt+0x168)
// and fails for one it does not find or one without component 1 (no value); a held entity answers the float +0x1C of its
// character mover's state when it has a mover, else the scale of its scene
// component. The server's movers stand at scale 1 (driver.EntityFacts.Radius, HYPOTHESIS as
// mover/cast.go) and it scales no entity's scene, so a held entity's answer is 1 unless its world keeps another (Fact).
const EntityScaleClass = "STUConfigVarGetEntityScale"

// GameplayTypeClass is STUConfigVarIsMatchingAIGameplayType {m_bodyEntity (+0x10), m_heroType (+0x18)}. (console twin
// , pair exact by the): m_bodyEntity evaluated to an id and looked
// up in the world (ctx vt+0x60 -> vt+0x168); not held: no value. A held entity's definition id (entity +0x30 through
// the resource id GetEntityDefinition reads too) is compared with the reference at
// +0x28 of the asset m_heroType names, which must be a hero record (STUHero type check,
// vt+0x10): true when they are the same; an asset that is no hero record gives no value. +0x28 is the hero's
// m_gameplayEntity (HeroRoster.HeroBody). Uprising's wave maker 0x0D1C n44 filters the living units by it.
const GameplayTypeClass = "STUConfigVarIsMatchingAIGameplayType"

// OutlierClass is STUConfigVarFindOutlierEntity {m_entities (+0x10), m_threshold (+0x18)}. (console twin,
// pair exact by the): with the world (ctx vt+0x30; none: no value) it walks the entities m_entities holds (the container
// iterator, every item of a list, read by reference) and takes the position of each the world places (vt+0xF0; one it does not
// is left out), summing them lane by lane in float32. No entity placed: no value. Else the centroid is the sum times
// 1 / count (float32), m_threshold is evaluated as a float, and the answer is the
// farthest from the centroid of those at least m_threshold from it and more than 0, the first of them on a tie (the distance
// is the length of the difference: (x*x + y*y) + z*z,.17549435e-36); none: no value.
// Retribution's objective graph 0x105C n153 asks it of the players' bodies with 50.
const OutlierClass = "STUConfigVarFindOutlierEntity"

// heldEntity is the entity the config var's field names and whether the world holds it: false for the null id and for an
// id the world does not hold, which the three evaluators answer with no value.
func heldEntity(field any, ctx Context) (uint32, bool) {
	entity := ToEntity(Evaluate(field, ctx))
	return entity, !NoEntity(entity) && ctx.EntityValid(entity)
}

// entityScale is EntityScaleClass's value: no value for an entity the world does not hold, the world's scale where it keeps
// one (Fact), else 1.
func entityScale(o Config, ctx Context) (Value, bool) {
	entity, held := heldEntity(o["m_entity"], ctx)
	if !held {
		return nil, true
	}
	if a, ok := ctx.(Asker); ok && a.Asks() {
		if v, known := a.Fact(EntityScaleClass, entity, o); known {
			return v, true
		}
	}
	return 1.0, true
}

// matchingGameplayType is GameplayTypeClass's value; ok is false where the world knows no definitions or no hero roster,
// which leaves the class to Native.
func matchingGameplayType(o Config, ctx Context) (Value, bool) {
	definitions, knowsDefinitions := ctx.(DefinitionAsker)
	roster, knowsRoster := ctx.(HeroRoster)
	if !knowsDefinitions || !knowsRoster {
		return nil, false
	}
	entity, held := heldEntity(o["m_bodyEntity"], ctx)
	if !held {
		return nil, true
	}
	definition, known := definitions.DefinitionOf(entity)
	if !known {
		return nil, false
	}
	hero, isAsset := Evaluate(o["m_heroType"], ctx).(Asset)
	if !isAsset {
		return nil, true
	}
	body, isHero := roster.HeroBody(hero.GUID)
	if !isHero {
		return nil, true
	}
	return definition == body, true
}

// outlierEntity is OutlierClass's value.
func outlierEntity(o Config, ctx Context) (Value, bool) {
	var placed []uint32
	var at []Vec3
	var sum Vec3
	for _, entity := range Entities(EvaluateRef(o["m_entities"], ctx)) { // the container iterator: every item
		if NoEntity(entity) || !ctx.EntityValid(entity) {
			continue
		}
		p := ctx.Position(entity)
		placed, at = append(placed, entity), append(at, p)
		sum = Vec3{X: F32(sum.X + p.X), Y: F32(sum.Y + p.Y), Z: F32(sum.Z + p.Z)}
	}
	if len(placed) == 0 {
		return nil, true
	}
	threshold := F32(Float(Evaluate(o["m_threshold"], ctx)))
	scale := F32(1 / F32(float64(len(placed))))
	centre := Vec3{X: F32(sum.X * scale), Y: F32(sum.Y * scale), Z: F32(sum.Z * scale)}
	found, farthest := -1, 0.0
	for i, p := range at {
		d := root(squares(F32(p.X-centre.X), F32(p.Y-centre.Y), F32(p.Z-centre.Z)))
		if d > farthest && d >= threshold {
			found, farthest = i, d
		}
	}
	if found < 0 {
		return nil, true
	}
	return Entity{ID: placed[found]}, true
}

// DefinitionOf implements DefinitionAsker through the context underneath: a filter's condition asks the definition of its
// candidate (GameplayTypeClass in 0x0D1C n44's filter).
func (c overlayContext) DefinitionOf(entity uint32) (uint64, bool) {
	if d, ok := c.Context.(DefinitionAsker); ok {
		return d.DefinitionOf(entity)
	}
	return 0, false
}

// HeroBody implements HeroRoster through the context underneath.
func (c overlayContext) HeroBody(hero uint64) (uint64, bool) {
	if r, ok := c.Context.(HeroRoster); ok {
		return r.HeroBody(hero)
	}
	return 0, false
}

// RosterHeroes implements HeroRoster through the context underneath.
func (c overlayContext) RosterHeroes() (Array, bool) {
	if r, ok := c.Context.(HeroRoster); ok {
		return r.RosterHeroes()
	}
	return nil, false
}
