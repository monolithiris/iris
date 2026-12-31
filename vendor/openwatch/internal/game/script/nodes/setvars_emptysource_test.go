// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: "Set values" (STUStatescriptActionSetVars) writing Int 0 when its m_value is a variable never set. reads the
// value by reference with the running state: the lookup makes the variable, empty (tag 0xFF), and
// the temporary copies that empty value. Hanzo's 01B/B9 n153 and n156 copy Ability2Active (entity 0x28E9) into
// UseVolleyArrow 0x4A00, AimProgress 0x2A5 into ShotAimProgress 0x4A0A and AddedDamageTag 0x36E9 into 0x4A0B; the live
// client had 0x4A00 and 0x4A0B empty where the server wrote Int 0 (20261108-live_7cc6ed57 frame 86039 "!v4A00000B=
// 0.FF00000000/0.200000000", 19 rows, 0x4A0B 7). A source that is set is still copied.
func TestS130SetValuesCopiesAnUnsetSourceEmpty(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	g := store.Graph(0xB9)
	if g == nil {
		t.Fatal("graph 01B/B9 missing")
	}
	useVolley := expr.VarRef{Scope: expr.InstanceScope, ID: 0x4A00}
	addedTag := expr.VarRef{Scope: expr.InstanceScope, ID: 0x4A0B}
	shotAim := expr.VarRef{Scope: expr.InstanceScope, ID: 0x4A0A}
	for _, pos := range []int{153, 156} {
		node := g.Node(pos)
		if node == nil || node.Class != "STUStatescriptActionSetVars" {
			t.Fatalf("n%d is not STUStatescriptActionSetVars", pos)
		}
		for _, ability2 := range []bool{false, true} {
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 0x2A5}, true, 0.75)
			if ability2 {
				inst.Write(expr.VarRef{Scope: expr.EntityScope, ID: 0x28E9}, true, true)
			}
			inst.RunNode(node, nil)
			for _, target := range []expr.VarRef{useVolley, addedTag} {
				v := inst.FindVar(target.Scope, target.ID, false)
				if v == nil {
					t.Fatalf("n%d: v%X not made", pos, target.ID)
				}
				want := expr.Value(nil)
				if ability2 && target == useVolley {
					want = true
				}
				if v.Value() != want {
					t.Fatalf("n%d ability2=%v: v%X = %#v, want %#v", pos, ability2, target.ID, v.Value(), want)
				}
			}
			if inst.FindVar(expr.EntityScope, 0x28E9, false) == nil || inst.FindVar(expr.InstanceScope, 0x36E9, false) == nil {
				t.Fatalf("n%d: the sources read were not made", pos)
			}
			if got := inst.FindVar(shotAim.Scope, shotAim.ID, false); got == nil || got.Value() != 0.75 {
				t.Fatalf("n%d: v4A0A = %v, want 0.75", pos, got)
			}
		}
	}
}
