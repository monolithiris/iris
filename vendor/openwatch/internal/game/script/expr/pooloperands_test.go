// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// poolCtx is an asking world whose entity 77 (the owner) has the pools (100 health, 50 armour, 25 shields): its Fact reads the pool kind
// from the config's m_healthType literal, as the worlds' pool answer (driver.PoolAnswer) does. Variable 199 holds 1.
type poolCtx struct{ *classCtx }

func (poolCtx) Owner() expr.Value        { return expr.Entity{ID: 77} }
func (poolCtx) Asks() bool               { return true }
func (poolCtx) Setting(int) expr.Value   { return nil }
func (poolCtx) GameMode() uint64         { return 0 }
func (poolCtx) Var(_, id int) expr.Value { return map[int]expr.Value{199: 1}[id] }
func (poolCtx) Fact(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	kind := data.Int(data.Obj(cfg["m_healthType"])["m_healthType"])
	return []float64{100, 50, 25}[kind], entity == 77
}

// A one-list pool getter evaluates m_healthType and hands the int to the
// pool read: a variable naming armour reads armour. The Trooper's 0x102F n27 reads var[199] there.
func TestAPoolGetterEvaluatesItsHealthType(t *testing.T) {
	owner := expr.Config{"$": "STUConfigVarGetOwner"}
	for _, tc := range []struct {
		name string
		kind any
		want float64
	}{
		{"a literal armour", expr.Config{"$": "STUConfigVarHealthType", "m_healthType": 1}, 50},
		{"a variable holding 1", expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 199, "m_global": 0}, 50},
		{"a variable unset", expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 7, "m_global": 0}, 100},
	} {
		cfg := expr.Config{"$": "STUConfigVarGetEntityHealth", "m_entity": owner, "m_healthType": tc.kind}
		if got := expr.Evaluate(cfg, poolCtx{newClassCtx()}); !expr.Same(got, tc.want) {
			t.Errorf("%s: %#v, want %v", tc.name, got, tc.want)
		}
	}
}

// possessCtx answers the owner's controlled body 0x40 and its primary body 0x30.
type possessCtx struct{ poolCtx }

func (possessCtx) Fact(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	switch class {
	case expr.CurrentPossessableClass:
		return expr.Entity{ID: 0x40}, entity == 77
	case expr.PawnClass:
		return expr.Entity{ID: 0x30}, entity == 77
	}
	return nil, false
}

// GetEntityCurrentPossessable asks the world for the controlled body, not the pawn (+0xD8).
func TestTheCurrentPossessableAsksForTheControlledBody(t *testing.T) {
	cfg := expr.Config{"$": expr.CurrentPossessableClass, "m_controllerEntity": expr.Config{"$": "STUConfigVarGetOwner"}}
	if got := expr.Evaluate(cfg, possessCtx{poolCtx{newClassCtx()}}); got != (expr.Entity{ID: 0x40}) {
		t.Errorf("current possessable: %#v, want the controlled body 0x40", got)
	}
}

// enumCtx knows the enumeration 0x0C8800000000001B, whose first option is the identifier 0x01C000000000630F.
type enumCtx struct{ *classCtx }

func (enumCtx) EnumerationFirstOption(enum uint64) (uint64, bool) {
	return 0x01C000000000630F, enum == 0x0C8800000000001B
}

// An Enumeration with a type and no id is the type's first option: calls, which answers
// (type & 0xFFFF) << 16 | the first option's id word, 0 for a type the data does not hold (graph 0xB7C n108 names 0x1B).
func TestAnEnumerationWithoutAnIdIsItsTypesFirstOption(t *testing.T) {
	cfg := expr.Config{"$": "STUConfigVarEnumeration", "m_type": "0x0C8800000000001B"}
	if got := expr.Evaluate(cfg, enumCtx{newClassCtx()}); got != (expr.Asset{GUID: 0x1B630F}) {
		t.Errorf("type 0x1B: %#v, want the id 0x1B630F", got)
	}
	if got := expr.Evaluate(cfg, newClassCtx()); got != (expr.Asset{}) {
		t.Errorf("type 0x1B in a world without the record: %#v, want the id 0", got)
	}
}
