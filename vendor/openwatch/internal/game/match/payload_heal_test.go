// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// The cart heals the attackers by it (graph 0x1225 n12, STUStatescriptStateModifyHealth on #6815 ++ #16227: m_amount 10 every
// m_overTimeSeconds 1 s, the lasting flag m_loopModification set). A map object's world gave a ModifyHealth state's amount once at its begin
// (the health pack's path), so the cart healed nobody; it now gives the package over time through the combat, as a hero body's
// world does (mapobjs.PackageHost).
func TestTheCartHealsItsAttackersTenASecond(t *testing.T) {
	t.Parallel()
	a, cart, stand := kingsRowAfterThePoint(t)
	var hurt *Player
	for _, p := range a.m.players {
		if p.hasBody && p.team == 1 {
			hurt = p
			break
		}
	}
	v := a.m.combat.VitalsOf(hurt)
	v.Damage(100)
	before := v.Total()
	for i := 0; i < 62*5; i++ {
		pos, _, _ := cart.Pose()
		stand(pos, 3)
		a.step()
	}
	healed := v.Total() - before
	t.Logf("5 s by the cart: %.1f -> %.1f (+%.1f)", before, v.Total(), healed)
	if healed < 40 || healed > 60 {
		t.Errorf("the cart healed its attacker %.1f in 5 s, want about 50 (10 a second)", healed)
	}
}
