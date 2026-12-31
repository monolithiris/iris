// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

// Catches: the Practice Range computer's press undone on the client (live s177 2026-11-09, ss_rollback k2 v6370: client
// 0.FF00000000b1, server 1.100000000). The button child (0x265F section 12 on the body) holds #25456 with its Stack n155,
// and the client's own copy of that child (the body's session carries it) binds the variable to the entry; the server sent
// the plain value, no binding, as for an instance no client had (capture.putVar skipped every section's states), so the
// client dropped its binding at each frame. The entity variable goes with the stack entry's binding, as a whole graph's does.
func TestTheComputersPressGoesWithItsStackBinding(t *testing.T) {
	t.Parallel()
	s, p, _, _, _, _ := atTheComputer(t)
	s.drive(0.1, actor{p, steady(input{action: 42})})
	s.drive(0.3, actor{p, steady(input{})})
	snap := p.bodyScript.Snapshot()
	v, ok := snap.Vars.Get(driver.VarKey{0, 0x6370})
	if !ok || len(v.Bindings) == 0 {
		t.Fatalf("the body's #25456 after H at the computer: %+v (found %v), want the Stack's binding", v, ok)
	}
	inst := p.bodyScript.Comp.Instance(v.Bindings[0].Instance)
	if inst == nil || inst.Graph.Index != 0x265F || inst.Section != 12 {
		t.Fatalf("the binding names instance %d (%+v), want the computer's section-12 child on the body", v.Bindings[0].Instance, inst)
	}
}
