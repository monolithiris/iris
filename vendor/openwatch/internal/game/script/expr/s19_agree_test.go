// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// redirectCtx is a class context whose world answers asked facts per entity.
type redirectCtx struct {
	*classCtx
	facts map[uint32]expr.Value
}

func (c redirectCtx) Asks() bool             { return true }
func (c redirectCtx) Setting(int) expr.Value { return nil }
func (c redirectCtx) GameMode() uint64       { return 0 }
func (c redirectCtx) Fact(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	v, ok := c.facts[entity]
	return v, ok && class == expr.EntityRedirectClass
}

// Catches: STUConfigVarGetCGLogicNonPlayerEntity answering the context's own entity for an id the world lacks or
// for an unset m_entity, or not taking the body a player entity's component 44 names. Stock: the null id stays the null id,
// a held entity with component 44 gives 's body, and any other id (held without the component, or not held) is
// itself.
func TestTheWorkshopEntityRedirectIsThePlayersBodyElseTheIdItself(t *testing.T) {
	t.Parallel()
	facts := map[uint32]expr.Value{5: expr.Entity{ID: 9}}
	redirect := expr.Config{"$": expr.EntityRedirectClass, "m_entity": expr.Config{"$": "STUConfigVarGetOwner"}}
	for _, k := range []struct {
		name  string
		owner uint32
		cfg   expr.Config
		want  expr.Value
	}{
		{"a player entity: its body", 5, redirect, expr.Entity{ID: 9}},
		{"an id the world lacks: itself", 6, redirect, expr.Entity{ID: 6}},
		{"an invalid id: itself", 0x1FFFFFFF, redirect, expr.Entity{ID: 0x1FFFFFFF}},
		{"no entity: the null id, not the owner", 77, expr.Config{"$": expr.EntityRedirectClass}, expr.Entity{}},
	} {
		c := redirectCtx{classCtx: newClassCtx(), facts: facts}
		c.owner = expr.Entity{ID: k.owner}
		if got := expr.Evaluate(k.cfg, c); got != k.want {
			t.Errorf("%s: got %#v, want %#v", k.name, got, k.want)
		}
	}
}

// Catches: STUConfigVarGetCGLogicStringFromValue left unanswered, or a value printed in another form than
// 's: "%d" for ints and for floats within 1.1920929e-5 of their rounding, "%.2f" otherwise, "(%.2f, %.2f, %.2f)" for
// vectors, a string as it is, a list by its first item, the empty string with no m_value.
func TestAValueAsTextIsPrintedByItsType(t *testing.T) {
	t.Parallel()
	c := newClassCtx()
	text := func(v expr.Config) expr.Config { return expr.Config{"$": expr.ValueTextClass, "m_value": v} }
	for _, k := range []struct {
		name string
		cfg  expr.Config
		want string
	}{
		{"int", text(expr.Config{"$": "STUConfigVarInt", "m_value": -7}), "-7"},
		{"whole float", text(expr.Config{"$": "STUConfigVarFloat", "m_value": 3.0}), "3"},
		{"float", text(expr.Config{"$": "STUConfigVarFloat", "m_value": 2.5}), "2.50"},
		{"near-whole float", text(expr.Config{"$": "STUConfigVarFloat", "m_value": 4.000001}), "4"},
		{"vector", text(vecCfg(1, -2.5, 0.125)), "(1.00, -2.50, 0.12)"},
		{"string", text(expr.Config{"$": "STUConfigVarString", "m_value": "B"}), "B"},
		{"no value", expr.Config{"$": expr.ValueTextClass}, ""},
	} {
		if got := expr.Evaluate(k.cfg, c); got != k.want {
			t.Errorf("%s: got %#v, want %q", k.name, got, k.want)
		}
	}
}

// Catches: STUConfigVarCGLogicClamp passing its value
// through unbounded: a float outside +-1e8 is clamped to it, a vector with a lane outside has every lane clamped.
func TestAModifiedWorkshopValueIsKeptInTheWorkshopBounds(t *testing.T) {
	t.Parallel()
	c := newClassCtx()
	mod := func(v expr.Config) expr.Config { return expr.Config{"$": "STUConfigVarCGLogicClamp", "m_value": v} }
	if got := expr.Evaluate(mod(expr.Config{"$": "STUConfigVarFloat", "m_value": 3e8}), c); got != 1e8 {
		t.Errorf("float: got %#v, want 1e8", got)
	}
	if got, want := expr.Evaluate(mod(vecCfg(1, -2e9, 3)), c), (expr.Vec3{X: 1, Y: -1e8, Z: 3}); got != want {
		t.Errorf("vector: got %#v, want %#v", got, want)
	}
	if got := expr.Evaluate(mod(expr.Config{"$": "STUConfigVarInt", "m_value": 12}), c); got != 12 {
		t.Errorf("int: got %#v, want 12", got)
	}
}
