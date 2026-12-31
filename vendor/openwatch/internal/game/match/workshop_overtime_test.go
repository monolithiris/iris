// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: the Workshop's Start Damage Over Time (graph 0x1D46) and Start Heal Over Time (0x1D49) doing nothing (issue #689): the
// mode entity's world gave the whole change at once, to the player's entity instead of the body, and the action ended in its first
// tick. Both must give their part a second for their duration, and then end (0x1D46 n15 starts none when 64 are on).
func TestAWorkshopsDamageAndHealingOverTime(t *testing.T) {
	t.Parallel()
	const damage, healing = 0x1D46, 0x1D49
	a, bot := dummyAction(t, "Start Damage Over Time(Global.Bot, Null, 2, 30); Wait(2.500, Ignore Condition); Start Heal Over Time(Global.Bot, Null, 1, 20);", 1)
	running := func() (n int) {
		for _, inst := range a.m.modePlay.mode.Comp.Instances() {
			if inst.Graph.Index == damage || inst.Graph.Index == healing {
				n++
			}
		}
		return n
	}
	v := a.m.combat.Vitals(bot.body)
	lost := func() float64 { return v.MostTotal() - v.Total() }
	half, on := lost(), running()
	a.run(1.4)
	whole, after := lost(), running()
	a.run(2.6)
	healed, last := whole-lost(), running()
	t.Logf("lost %.1f after 1 s, %.1f after its 2 s, then healed %.1f; actions on %d, %d, %d", half, whole, healed, on, after, last)
	if half < 20 || half > 40 {
		t.Errorf("30 damage a second took %.1f in the first second", half)
	}
	if whole < 59.5 || whole > 60.5 {
		t.Errorf("30 damage a second for 2 s took %.1f, want 60", whole)
	}
	if healed < 19.5 || healed > 20.5 {
		t.Errorf("20 healing a second for 1 s gave %.1f, want 20", healed)
	}
	if on == 0 || after != 0 || last != 0 {
		t.Errorf("%d, %d and %d instances of the actions run during the damage, after it and after the healing, want some, 0 and 0", on, after, last)
	}
}
