// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// roomWorld knows one body (entity 7, its feet at Feet) and gives every entity the unit box at (10, 0, 0) as its volume.
type roomWorld struct{ Feet [3]float64 }

func (w roomWorld) Facts(entity uint32) (Facts, bool) {
	return Facts{Entity: entity, Position: w.Feet}, entity == 7
}
func (roomWorld) OwnerEntity(entity uint32) uint32 { return entity }
func (roomWorld) FreeForAll() bool                 { return false }
func (roomWorld) Candidates() []Facts              { return nil }
func (roomWorld) Clear(SightRay) bool              { return true }
func (roomWorld) Volume(uint32) []graph.Box {
	return []graph.Box{{Rotation: [4]float64{0, 0, 0, 1}, Centre: [3]float64{10, 0, 0}, Half: [3]float64{1, 1, 1}}}
}

// valueAsker answers each config var by its "$" name from a table.
type valueAsker map[string]expr.Value

func (a valueAsker) value(cfg any) expr.Value {
	if c, ok := cfg.(expr.Config); ok {
		return a[c["$"].(string)]
	}
	return nil
}
func (valueAsker) Entity() uint32                                   { return 7 }
func (a valueAsker) Evaluate(cfg any) expr.Value                    { return a.value(cfg) }
func (a valueAsker) EvaluateRef(cfg any) expr.Value                 { return a.value(cfg) }
func (a valueAsker) EvaluateFor(cfg any, _ uint32) expr.Value       { return a.value(cfg) }
func (a valueAsker) EvaluateForTarget(cfg any, _ uint32) expr.Value { return a.value(cfg) }

// Catches: STUConfigVarIsPointInArea of a search world read its position only as a vector, so an entity there (Mercy's 0xCA n660 passes her
// own) was the origin. The client's takes an entity as its position, an array's first vector, else zero.
func TestASearchWorldsInsideTakesAnEntityAsItsPosition(t *testing.T) {
	t.Parallel()
	cfg := expr.Config{"$": insideClass, "m_point": expr.Config{"$": "at"}, "m_entity": expr.Config{"$": "list"}}
	ask := func(feet [3]float64, at expr.Value) expr.Value {
		v, _ := Native(roomWorld{Feet: feet}, cfg, valueAsker{"at": at, "list": expr.Array{expr.Entity{ID: 0x80000010}}})
		return v
	}
	for _, c := range []struct {
		name string
		feet [3]float64
		at   expr.Value
		want bool
	}{
		{"the body in the room", [3]float64{10.5, 0, 0}, expr.Entity{ID: 7}, true},
		{"the body outside", [3]float64{3, 0, 0}, expr.Entity{ID: 7}, false},
		{"an entity the world does not know: the origin", [3]float64{10, 0, 0}, expr.Entity{ID: 8}, false},
		{"a vector", [3]float64{}, expr.Vec3{X: 9.5}, true},
		{"an array's first vector", [3]float64{}, expr.Array{expr.Vec3{X: 9.5}, expr.Vec3{}}, true},
		{"an array's entity is no vector", [3]float64{10, 0, 0}, expr.Array{expr.Entity{ID: 7}}, false},
	} {
		if got := ask(c.feet, c.at); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
