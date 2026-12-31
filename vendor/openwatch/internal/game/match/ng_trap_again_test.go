// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

func nzTrapsUp(a *bench) []uint32 {
	var up []uint32
	for _, e := range a.m.made.Entities() {
		if e.Definition&0xFFFF == 0x103A && !e.Gone() && !e.Died() { // a dead trap stays its DeadTime (m_deathCleanupTime)
			up = append(up, e.ID)
		}
	}
	return up
}

// Pins what 0x09BA's re-press does. DATA: the Ability n3 (m_onAbilityStart) runs n27 DestroyEntity(#5875) -> n33 #5875 = 0, and the volley n7 writes m_out_ProjectileID, the entity of
// its projectile: m_projectileEntity 0x11A9, the flight, and not its m_entityDefinition 0x103A the trap, made where it lands. So the destroy names the flight (a throw
// still in the air), and the earlier trap goes by the pet limit of its definition. Asserts both.
func TestAnotherSteelTrapTakesTheFirstAway(t *testing.T) {
	t.Parallel()
	a, p, _, _, press := nzTrapScene(t, 12)
	press(100, nil)
	first := nzTrapsUp(a)
	if len(first) != 1 {
		t.Fatalf("after the first throw: traps %X, want one", first)
	}
	v := instanceOf(p, 0x9BA)
	if v == nil {
		t.Fatal("no 0x9BA on the body")
	}
	named := func() uint32 {
		if got := v.FindVar(0, 5875, false); got != nil {
			return expr.ToEntity(got.Value())
		}
		return 0
	}
	t.Logf("first trap %X, #5875 = %X", first, named())
	if named() == first[0] || named() == 0 {
		t.Errorf("#5875 names %X, the trap is %X: want the flight", named(), first[0])
	}
	press(800, nil) // the first press finds the ability cooling; its cooldown is #472 = 10 s
	if up := nzTrapsUp(a); len(up) != 1 || up[0] != first[0] {
		t.Fatalf("after the wait: traps %X, want the first %X", up, first)
	}
	press(100, nil)
	t.Logf("#5875 = %X", named())
	second := nzTrapsUp(a)
	t.Logf("after the second throw: traps %X", second)
	if len(second) != 1 || second[0] == first[0] {
		t.Errorf("after the second throw: traps %X (first %X), want the one new", second, first)
	}
}
