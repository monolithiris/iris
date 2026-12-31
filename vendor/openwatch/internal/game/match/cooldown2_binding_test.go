// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// Brigitte's graph 0xEE3 holds a second cooldown, #13062 "Cooldown2" (0x3306): its Ability n170 (entered by n169, no subgraph,
// start button 20) names it as m_out_CooldownVar, and the script restarts it by n14 (SetVar #13062 = #13063 "CooldownMax2",
// after n22 logical button 20 under the barrier, the Wait n21 when !#13062, n98, and !#232, n61): the Shield Bash cooldown. So it is an Ability's cooldown variable like #61 and goes the same
// way: while it runs, with n170 as its writer (output slot 0) and its stored value, constant from frame to frame (driver
// capture.go cooling; event 4 restart). Live w131 2026-10-30 17:02-17:05:
// k2 i4 v0x3306 ss_rollback rows in a Baptiste/Brigitte window, before the cooling rule (ds5, cc9e3c6a).
func TestBrigittesCooldown2GoesWithItsAbilityAsWriter(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var hero uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Brigitte" {
			hero = h.GUID
		}
	}
	if hero == 0 {
		t.Skip("no Brigitte in the data")
	}
	const graph, cooldown2 = 0xEE3, 13062
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Brigitte", hero, 0})
	p := s.order[0]
	s.drive(0.5, actor{p, steady(input{})})
	s.drive(0.32, actor{p, steady(input{buttons: btnSecondary})})              // Barrier Shield up
	s.drive(0.04, actor{p, steady(input{buttons: btnSecondary | btnPrimary})}) // Shield Bash: n22 logical button 20 down
	running, last := 0, -1.0
	for step := 0; step < 120; step++ {
		s.drive(0.1, actor{p, steady(input{})})
		snap := p.bodyScript.Snapshot()
		for id, info := range snap.Instances {
			if info.Graph != graph {
				continue
			}
			v, ok := snap.Vars.Get(driver.VarKey{id, cooldown2})
			if !ok || expr.Float(v.Value) <= 0 {
				last = -1
				continue
			}
			running++
			if len(v.Bindings) != 1 {
				t.Fatalf("step %d: Cooldown2 %+v carries %d bindings: want its Ability as the one writer", step, v, len(v.Bindings))
			}
			b := v.Bindings[0]
			st, ok := snap.States.Get(driver.StateKey{id, b.State})
			if !ok || !st.Active || st.Class != "STUStatescriptStateAbility" || b.Slot != 0 {
				t.Fatalf("step %d: the writer %+v is %+v (%v): want the active Ability, output slot 0", step, b, st, ok)
			}
			f := expr.Float(v.Value)
			if last >= 0 && f != last {
				t.Fatalf("step %d: Cooldown2 went from %v to %v while bound: want the stored value (the client counts down)", step, last, f)
			}
			last = f
		}
	}
	if running == 0 {
		t.Fatalf("Cooldown2 never ran in 12 s of graph %#x", graph)
	}
	t.Logf("Cooldown2 ran in %d of 120 samples", running)
}
