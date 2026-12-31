// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// cleanGetawayDowns is 0x100B's #11634, its count of the players' downs.
const cleanGetawayDowns = 11634

// Clean Getaway (0x382A) is the mission mode's own count of downs: 0x100B n92 takes 0x6C7 from a downed player's body and n243 adds
// one to its #11634, and an Expert win meets the criterion only while #11634 <= 0 (n253 -> n254). The mission's team 0 body script
// 0xF45 sends 0x6C7 on the down (n30); the server runs 0xF45 on every mission body as the mode's body graph (bodyscript.go Extra,
// modeBodyGraph), so the down reaches the mode from the body itself. Without it every Expert win would meet Clean Getaway.
// Catches: a mission player's down not reaching the mode as 0x6C7 (0xF45 dropped from the body, or its message lost).
func TestARetributionDownIsCountedByTheModeForCleanGetaway(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryExpert)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.m.waves.directors = []*directorGraph{}
	a.runToPlay()
	a.live(4, p, q)
	mode := a.m.mode.Comp.Running(0x100B)
	if mode == nil {
		t.Fatal("0x100B does not run")
	}
	downs := func() float64 {
		if v := mode.FindVar(expr.InstanceScope, cleanGetawayDowns, false); v != nil {
			return toF(v)
		}
		return 0
	}
	if got := downs(); got != 0 {
		t.Fatalf("#11634 is %v before any down", got)
	}
	f := p.feet()
	q.mover.Position = [3]float64{f[0] + 20, f[1], f[2]}
	a.live(1, p, q)
	a.m.combat.Kill(p, nil)
	a.live(1, p, q)
	if !a.m.combat.IsDead(p) || a.m.over() {
		t.Fatalf("dead %v, over %v after the down", a.m.combat.IsDead(p), a.m.over())
	}
	if got := downs(); got != 1 {
		t.Fatalf("#11634 is %v after one down, want 1", got)
	}
}
