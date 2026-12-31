// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// Overload's armour (0x1721 n49, pool 0x42C6) and the adaptive shield (0x1566 n55, pool 0x3EBB) sum, at the body's
// "damaged", what their own pool took from the parts in 0x624, as "damage dealt" carries them. So "damaged" carries the
// parts too. Catches: 0x624 left out of "damaged" (both sums stay 0, and Armor Up! and Adaptation never come).
func TestDamagedCarriesWhatTheTemporaryPoolsTook(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	c := &Combat{cfg: Config{Names: scripttest.Names()}}
	for _, tc := range []struct {
		graph, node int
		pool        uint64
		kind        int
	}{{0x1721, 49, 0x0D800000000042C6, world.ArmourPool}, {0x1566, 55, 0x0D80000000003EBB, world.ShieldsPool}} {
		g := store.Graph(tc.graph)
		if g == nil || g.Node(tc.node) == nil {
			t.Fatalf("no graph %04X n%d", tc.graph, tc.node)
		}
		v := NewVitals(0x101, 200, 0, 0)
		v.AddPart("state", tc.kind, tc.pool, 100, true)
		levels := v.partLevels()
		v.Damage(150)
		parts := c.poolParts(v, levels)
		comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x101, World: &runtime.BaseWorld{},
			Registry: nodes.New(), Graphs: store})
		inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		if comp.SendMessage(guidname.MessageDamaged, hurtParams(150, newTold(1, 0x202), Vec{}, nil, parts), 0x202) == 0 {
			t.Fatalf("%04X takes no Damaged", tc.graph)
		}
		comp.RunFrame(1, nil)
		got := expr.Float(inst.Evaluate(g.Node(tc.node).Field("m_value"), nil))
		taken := 100 - v.parts[0].now
		if taken <= 0 || got != taken {
			t.Errorf("%04X n%d: %v from the parts, want what pool %#x took (%v)", tc.graph, tc.node, got, tc.pool, taken)
		}
	}
}
