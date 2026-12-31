// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
)

// placedCtx is a world that holds some entities, places them, knows their definitions and the hero roster.
type placedCtx struct {
	*classCtx
	at          map[uint32]expr.Vec3
	definitions map[uint32]uint64
	bodies      map[uint64]uint64 // hero record -> its m_gameplayEntity
}

func (c placedCtx) EntityValid(entity uint32) bool { _, ok := c.at[entity]; return ok }
func (c placedCtx) Position(entity uint32) expr.Vec3 {
	return c.at[entity]
}
func (c placedCtx) DefinitionOf(entity uint32) (uint64, bool) {
	d, ok := c.definitions[entity]
	return d, ok
}
func (c placedCtx) HeroBody(hero uint64) (uint64, bool) {
	b, ok := c.bodies[hero]
	return b, ok
}
func (c placedCtx) RosterHeroes() (expr.Array, bool) { return nil, false }

// Catches: STUConfigVarGetEntityScale answered 1 (the table's default) for an entity the world does not hold, or left to Native (the census's
// "unanswered") for one it holds.: no value for an id the world does not find, else the held
// entity's scale, which the server keeps at 1.
func TestTheEntityScaleIsOneForAHeldEntityAndNoneElse(t *testing.T) {
	t.Parallel()
	ctx := placedCtx{classCtx: newClassCtx(), at: map[uint32]expr.Vec3{0x20: {}}}
	if got := expr.Evaluate(expr.Config{"$": expr.EntityScaleClass}, ctx); got != nil {
		t.Errorf("scale of an unset entity: %v, want no value", got)
	}
	ctx.owner = expr.Entity{ID: 0x20}
	if got := expr.Evaluate(expr.Config{"$": expr.EntityScaleClass, "m_entity": expr.Config{"$": "STUConfigVarGetOwner"}}, ctx); got != 1.0 {
		t.Errorf("scale of a held entity: %v, want 1", got)
	}
	ctx.owner = expr.Entity{ID: 0x30}
	if got := expr.Evaluate(expr.Config{"$": expr.EntityScaleClass, "m_entity": expr.Config{"$": "STUConfigVarGetOwner"}}, ctx); got != nil {
		t.Errorf("scale of an entity the world does not hold: %v, want no value", got)
	}
}

// Catches: STUConfigVarIsMatchingAIGameplayType left to Native (null in the mode world, 0x0D1C n44: Uprising's wave maker filtered no unit) or
// compared with anything but the hero record's m_gameplayEntity.: a held entity's definition (+0x30) against
// the hero's +0x28; not held, or an asset that is no hero record: no value.
func TestTheGameplayTypeIsTheHerosGameplayEntity(t *testing.T) {
	t.Parallel()
	const unit, other, stranger = 0x40, 0x41, 0x42
	const hero, body, otherBody, notHero = 0x0750000000000101, 0x0030000000000184A, 0x0030000000001775, 0x0750000000000999
	ctx := placedCtx{classCtx: newClassCtx(), at: map[uint32]expr.Vec3{unit: {}, other: {}},
		definitions: map[uint32]uint64{unit: body, other: otherBody}, bodies: map[uint64]uint64{hero: body}}
	ask := func(entity uint32, heroType uint64) expr.Value {
		ctx.owner = expr.Entity{ID: entity}
		return expr.Evaluate(expr.Config{"$": expr.GameplayTypeClass, "m_bodyEntity": expr.Config{"$": "STUConfigVarGetOwner"},
			"m_heroType": expr.Config{"$": "STUConfigVarIdentifier", "m_identifier": fmt.Sprintf("0x%016X", heroType)}}, ctx)
	}
	for _, c := range []struct {
		name     string
		entity   uint32
		heroType uint64
		want     expr.Value
	}{
		{"the hero's own body", unit, hero, true},
		{"another unit", other, hero, false},
		{"an entity not held", stranger, hero, nil},
		{"no hero record", unit, notHero, nil},
	} {
		if got := ask(c.entity, c.heroType); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Catches: STUConfigVarFindOutlierEntity left to Native (null in the mode world, Retribution's 0x105C n153) or picking unlike: the
// entities the world places, their centroid in float32, the farthest from it at least m_threshold away; none: no value.
func TestTheOutlierIsTheFarthestFromTheCentroidPastTheThreshold(t *testing.T) {
	t.Parallel()
	const a, b, c, d, gone = 0x51, 0x52, 0x53, 0x54, 0x55
	ctx := placedCtx{classCtx: newClassCtx(), at: map[uint32]expr.Vec3{a: {X: 0}, b: {X: 2}, c: {X: 4}, d: {X: 90}}}
	list := func(ids ...uint32) expr.Array {
		out := expr.Array{}
		for _, id := range ids {
			out = append(out, expr.Entity{ID: id})
		}
		return out
	}
	ask := func(entities expr.Array, threshold float64) expr.Value {
		ctx.owner = entities
		return expr.Evaluate(expr.Config{"$": expr.OutlierClass, "m_entities": expr.Config{"$": "STUConfigVarGetOwner"},
			"m_threshold": expr.Config{"$": "STUConfigVarFloat", "m_value": threshold}}, ctx)
	}
	// centroid of 0, 2, 4, 90 (and the one not placed left out) is 24: d is 66 away
	if got := ask(list(a, b, gone, c, d), 50); got != (expr.Entity{ID: d}) {
		t.Errorf("outlier past 50: %v, want entity %X", got, d)
	}
	if got := ask(list(a, b, c, d), 70); got != nil {
		t.Errorf("outlier past 70: %v, want no value", got)
	}
	// centroid 2: a and c are both 2 away, the first wins
	if got := ask(list(a, b, c), 0); got != (expr.Entity{ID: a}) {
		t.Errorf("outlier of a tie: %v, want entity %X", got, a)
	}
	if got := ask(list(gone), 0); got != nil {
		t.Errorf("outlier of no placed entity: %v, want no value", got)
	}
}
