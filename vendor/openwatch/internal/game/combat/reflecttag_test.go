// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// turner is a deflector that turns projectiles back.
type turner struct{ *told }

func (p turner) Feet() Vec               { return Vec{} }
func (p turner) BodyGUID() uint64        { return 0 }
func (p turner) Crouched() bool          { return false }
func (p turner) Team() int               { return 1 }
func (p turner) BodyMover() *mover.Mover { return &mover.Mover{} }

// A projectile a deflection turns back carries the deflected tag 0x19C4 in its direct and its blast hit, once however often it
// is turned, and the volley's shared definition keeps its own tags. Their Own Worst Enemy (0x3A3 n112) tests the kill's tags
// for it. Catches: a reflected projectile that keeps only its old tags (n112 never passes).
func TestAReflectedProjectileCarriesTheDeflectedTag(t *testing.T) {
	t.Parallel()
	shared := &HitDef{Amount: 120, Package: Package{Tags: []uint64{0x0D8000000000002A}}}
	r := &Rocket{Speed: 10, Direct: shared, Blast: shared}
	c := &Combat{}
	by := turner{newTold(1, 0x202)}
	r.brushed = &brush{name: "passed before the turn"}
	c.reflect(r, by, Vec{0, 0, 1})
	if r.brushed != nil {
		t.Error("turned, the projectile still holds whom the old shooter's flight passed: his near miss is logged as the deflector's")
	}
	c.reflect(r, by, Vec{0, 0, -1})
	for _, h := range []*HitDef{r.Direct, r.Blast} {
		if n := slices.Index(h.Tags, guidname.IdentifierDeflectedTag); n < 0 || slices.Contains(h.Tags[n+1:], guidname.IdentifierDeflectedTag) {
			t.Errorf("turned twice, the hit's tags are %#x: want the deflected tag once", h.Tags)
		}
	}
	if slices.Contains(shared.Tags, guidname.IdentifierDeflectedTag) {
		t.Errorf("the volley's definition took the tag: %#x", shared.Tags)
	}

	store := scripttest.Graphs(t)
	g := store.Graph(0x3A3)
	if g == nil || g.Node(112) == nil {
		t.Fatal("no graph 03A3 n112")
	}
	for _, tc := range []struct {
		name string
		tags []uint64
		want bool
	}{{"a turned projectile's kill", r.Direct.Tags, true}, {"the same projectile not turned", shared.Tags, false}} {
		comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x202, World: &runtime.BaseWorld{},
			Registry: nodes.New(), Graphs: store})
		inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		p := eliminatedParams(0x202, 0x101, true, false, false, false, false, tc.tags)
		if comp.SendMessage(guidname.MessageEliminated, &runtime.Params{ByID: p}, 0x202) == 0 {
			t.Fatal("03A3 takes no Eliminated")
		}
		comp.RunFrame(1, nil)
		if got := expr.Truthy(inst.Evaluate(g.Node(112).Field("m_condition"), nil)); got != tc.want {
			t.Errorf("%s: 03A3 n112 = %v, want %v", tc.name, got, tc.want)
		}
	}
}
