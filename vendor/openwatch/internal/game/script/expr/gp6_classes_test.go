// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"encoding/json"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// loadoutCtx is a context that knows one loadout's texture.
type loadoutCtx struct {
	*classCtx
	textures map[uint64]uint64
	asked    []uint64
}

func (c *loadoutCtx) LoadoutTexture(loadout uint64) (uint64, bool) {
	c.asked = append(c.asked, loadout)
	t, ok := c.textures[loadout]
	return t, ok
}

// Catches: STUConfigVarGetLoadoutIcon answering null or Native, skipping the host's loadout records,
// or answering a texture for a loadout the host does not know (stock: Asset(0)).
func TestClassACD57DB1IsTheLoadoutsTextureOrAssetZero(t *testing.T) {
	t.Parallel()
	cfgs := instancesOf(t, expr.LoadoutTextureClass)
	if len(cfgs) == 0 {
		t.Skip("no " + stuname.STUConfigVarGetLoadoutIcon + " instance")
	}
	seen := 0
	for _, cfg := range cfgs {
		if got := expr.Evaluate(cfg, newClassCtx()); got != (expr.Asset{}) {
			t.Fatalf("without loadout records: %#v, want Asset(0)", got)
		}
		probe := &loadoutCtx{classCtx: newClassCtx()}
		expr.Evaluate(cfg, probe)
		if len(probe.asked) == 0 {
			continue // m_loadout gives no asset here: Asset(0) already checked
		}
		seen++
		loadout := probe.asked[0]
		host := &loadoutCtx{classCtx: newClassCtx(), textures: map[uint64]uint64{loadout: 0x0C3000000000ABCD}}
		if got := expr.Evaluate(cfg, host); got != (expr.Asset{GUID: 0x0C3000000000ABCD}) {
			t.Fatalf("loadout %#x: %#v, want its texture", loadout, got)
		}
	}
	if seen == 0 {
		t.Fatalf("no instance's m_loadout gave an asset (%d instances; first %v)", len(cfgs), cfgs[0])
	}
}

// Catches: STUConfigVarIsScopeLiveGame answering null or false on the server, whose one world is
// the main world.
func TestClass7FC33EF6IsTrueInTheServersWorld(t *testing.T) {
	t.Parallel()
	cfgs := instancesOf(t, stuname.STUConfigVarIsScopeLiveGame)
	if len(cfgs) == 0 {
		t.Skip("no " + stuname.STUConfigVarIsScopeLiveGame + " instance")
	}
	for _, cfg := range cfgs {
		if got := expr.Evaluate(cfg, newClassCtx()); got != true {
			t.Fatalf("%v: %#v, want true", cfg, got)
		}
	}
}

// Catches: STUConfigVarCGLogicValueInput0 dropping out of the shared evaluator (a list's first element, nothing for an empty list).
func TestClass710FE2E1TakesTheSharedEvaluator(t *testing.T) {
	t.Parallel()
	if got := expr.Scalar(stuname.STUConfigVarCGLogicValueInput0, expr.Array{int64(3), int64(4)}); got != int64(3) {
		t.Fatalf("list: %#v, want its first element", got)
	}
	if got := expr.Scalar(stuname.STUConfigVarCGLogicValueInput0, expr.Array{}); got != nil {
		t.Fatalf("empty list: %#v, want nothing", got)
	}
}

// factsCtx is a context that knows one loadout's facts.
type factsCtx struct {
	*classCtx
	facts map[uint64]expr.LoadoutFacts
	asked []uint64
}

func (c *factsCtx) LoadoutFacts(loadout uint64) (expr.LoadoutFacts, bool) {
	c.asked = append(c.asked, loadout)
	f, ok := c.facts[loadout]
	return f, ok
}

// Catches: STUConfigVarGetLoadoutInfo answering anything but m_type's fact of the loadout: 0 m_category == 3 (a bool), 1
// m_name (an asset), 2 the target tag 0D6:9CB among m_tagFilters (a bool); or a value for a loadout the host does not know or
// an unknown type (stock: no value).
func TestClass500B6CEFIsALoadoutsFactByType(t *testing.T) {
	t.Parallel()
	const loadout, name = guidname.LoadoutCallMech, guidname.TextPulsePistols
	cfg := func(typ string) expr.Config {
		return expr.Config{"$": expr.LoadoutFactClass, "m_type": json.Number(typ),
			"m_loadout": map[string]any{"$": "STUConfigVarLoadout", "m_loadout": "0x0B900000000000DF"}}
	}
	ult := &factsCtx{classCtx: newClassCtx(), facts: map[uint64]expr.LoadoutFacts{
		loadout: {Category: 3, Name: name, Tags: []uint64{0x0D60000000000001, guidname.TagLoadoutTarget}}}}
	plain := &factsCtx{classCtx: newClassCtx(), facts: map[uint64]expr.LoadoutFacts{
		loadout: {Category: 1, Name: name, Tags: []uint64{0x0D60000000000001}}}}
	for _, c := range []struct {
		typ  string
		ctx  expr.Context
		want expr.Value
	}{
		{"0", ult, true}, {"0", plain, false},
		{"1", ult, expr.Asset{GUID: name}},
		{"2", ult, true}, {"2", plain, false},
		{"3", ult, nil},
		{"0", newClassCtx(), nil},
		{"1", &factsCtx{classCtx: newClassCtx()}, nil},
	} {
		if got := expr.Evaluate(cfg(c.typ), c.ctx); got != c.want {
			t.Errorf("type %s (%T): %#v, want %#v", c.typ, c.ctx, got, c.want)
		}
	}
	if len(ult.asked) == 0 || ult.asked[0] != loadout {
		t.Errorf("asked %#x, want the loadout %#x", ult.asked, uint64(loadout))
	}
	// Every instance of the install asks the host about the loadout its m_loadout gives, or answers no value without one.
	for _, c := range instancesOf(t, expr.LoadoutFactClass) {
		if got := expr.Evaluate(c, newClassCtx()); got != nil {
			t.Fatalf("%v without loadout records: %#v, want no value", c, got)
		}
	}
}
