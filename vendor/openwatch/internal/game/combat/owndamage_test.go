// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a projectile whose entity deals its damage from its own graph (a ModifyHealth state on a graph of its definition,
// or of a definition it may predict) taking its impact's amount from an enemy on contact as well. The rule that kept that off
// (damagesByItself: no explosion and an entity with its own ModifyHealth) is folded into the damage-team flags (Unchanged): over
// every projectile volley of the install the volleys whose entity deals its own damage are these ten, and the one whose impact
// would strike an enemy with an amount and has no explosion, Ashe's Dynamite 0x14FD n18 (75), leaves enemies unchanged
// (m_doNotApplyHealthValueChangeToEnemies). The amounts are evaluated on the volley's graph with its defaults; the thrown turret
// 0x157E n30, which reaches enemies, has no ModifyHealth on its impact at all.
func TestAProjectileThatDealsItsOwnDamageLeavesEnemiesUnchangedOnContact(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	dealsOwn := func(definition uint64) bool {
		d, ok := store.Definition(definition)
		if !ok {
			return false
		}
		for _, entry := range d.Graphs {
			if g := store.Graph(entry.Graph); g != nil && slices.ContainsFunc(g.Nodes, func(n *graph.Node) bool { return n != nil && n.Class == "STUStatescriptStateModifyHealth" }) {
				return true
			}
		}
		return false
	}
	var own []string
	for i := range 0x4000 {
		g := store.Graph(i)
		if g == nil {
			continue
		}
		var inst *runtime.Instance
		for _, node := range g.Nodes {
			if node == nil || node.Field("m_projectileEntity") == nil {
				continue
			}
			if inst == nil {
				var err error
				if inst, err = c.Create(g, runtime.NoID, nil, -1, nil, false); err != nil {
					t.Fatal(err)
				}
			}
			state := inst.NodeState(node)
			entity := data.Obj(node.Field("m_projectileEntity"))
			var definitions []uint64
			if a, ok := state.Evaluate(entity["m_entityDef"], false).(expr.Asset); ok {
				definitions = append(definitions, a.GUID)
			}
			for _, other := range data.Lst(entity["m_otherPredictableEntityDefs"]) {
				definitions = append(definitions, data.GUID(other))
			}
			if !slices.ContainsFunc(definitions, dealsOwn) {
				continue
			}
			own = append(own, fmt.Sprintf("%04X n%d", i, node.Pos))
			d := NewHitDef(state, node.Field(stuname.M_projectileImpact))
			if node.Field(stuname.M_projectileExplosion) == nil && d != nil && d.Reach.Enemies && d.Amount > 0 && !d.Unchanged.Enemies {
				t.Errorf("%04X n%d: its entity deals its own damage, and its impact takes %v from an enemy on contact", i, node.Pos, d.Amount)
			}
		}
	}
	want := []string{"064A n9", "096A n13", "0C19 n7", "14FD n18", "1517 n8", "1517 n20", "1517 n33", "157E n30", "1932 n58", "1BBB n9"}
	if !slices.Equal(own, want) {
		t.Errorf("volleys whose entity deals its own damage: %v, want %v", own, want)
	}
}
