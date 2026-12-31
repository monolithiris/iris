// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a condition answered without the condition graph 0x14A4 that the graph answers otherwise. Every operator runs over
// every pair of the kinds a rule's values take, both through the graph and through graphCompare.
func TestAConditionIsAnsweredAsTheConditionGraphAnswersIt(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	cat, err := LoadCatalogue(store)
	if err != nil {
		t.Fatal(err)
	}
	ops, err := compileOperators(cat, store, scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != len(compareOps) {
		t.Fatalf("%d operators have a symbol, want %d", len(ops), len(compareOps))
	}
	x, err := NewExecutor(cat, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: store, World: &runtime.BaseWorld{}})
	text := &expr.ClientText{Text: "a"}
	values := []expr.Value{
		nil, false, true, 0, 1, -3, 20000000, 0.0, 1.0, -3.0, 0.5, expr.F32(1e-6), expr.F32(1e-4), 2e7, -2e7, math.NaN(), math.Inf(1), math.Inf(-1),
		"", "a", "b", text, &expr.ClientText{},
		expr.Entity{}, expr.Entity{ID: 0x101}, expr.Entity{ID: 0x102}, expr.Asset{}, expr.Asset{GUID: 0x02E0000000000003}, expr.Asset{GUID: 0x02E0000000000004},
		expr.Vec3{}, expr.Vec3{X: 1}, expr.Vec3{X: 1, Y: 1e-6}, expr.Vec3{X: 3e7}, expr.Color(0), expr.Color(5),
		expr.Array{}, expr.Array{1.0}, expr.Array{0.0}, expr.Array{false}, expr.Array{nil}, expr.Array{1.0, 2.0}, expr.Array{3e7},
		expr.Array{expr.Entity{ID: 0x101}}, expr.Array{expr.Entity{ID: 0x101}, expr.Entity{ID: 0x102}}, expr.Array{expr.Array{1.0}},
	}
	for sym, op := range ops {
		for _, a := range values {
			for _, b := range values {
				if got, want := graphCompare(sym, a, b), x.Compare(comp, 0, a, op, b); got != want {
					t.Errorf("%#v %s %#v is %v, the graph answers %v", a, sym, b, got, want)
				}
			}
		}
	}
}
