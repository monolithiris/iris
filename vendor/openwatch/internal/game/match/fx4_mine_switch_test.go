// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

// p110_fx4 (user G2 "Junkrat mine indicator"): Junkrat's 096A n10 (state 5) is on while his Concussion Mine stands: #2281 &&
// STUConfigVarGetEntityExists(mine) && STUConfigVarGetEntityCombinedHealth(mine) && STUConfigVarGetProjectileOwner(mine) == owner(), and its true side holds the detonator (anims n21
// and n25, stack n24, switch n31). A polled switch whose natives are not trusted is kept from the client (sendsState), so after
// its one send at the begin it went off in his view while the server held it on. The three natives are answered by the client
// from the asked entity alone (runtime.heldNatives), and the mine is an entity his client holds (driver.BodyWorld.OwnerHolds).
// Catches: an entity-reading native about an entity the owner's client holds counting as untrusted.
func TestJunkratsMineSwitchStaysOnInHisViewWhileTheMineStands(t *testing.T) {
	t.Parallel()
	s, _ := deployRun(t, "Junkrat", btnShift, false, false, 0.5)
	p := s.order[0]
	drive := ackedDrive(s, p)
	on, sent, frames := 0, 0, 0
	for i := 0; i < 90; i++ {
		drive(0.016, nil)
		inst := -1
		for _, in := range p.Script().Comp.Instances() {
			if in.Graph.Index == 0x096A {
				inst = in.ID
				if st := in.State(5); st != nil && st.Active {
					on++
				}
			}
		}
		if inst < 0 {
			continue
		}
		frames++
		if info, ok := p.Script().Snapshot().States.Get(driver.StateKey{inst, 5}); ok && info.Active {
			sent++
		}
	}
	t.Logf("096A n10 on in %d of %d frames on the server, in the owner's view %d", on, frames, sent)
	if on == 0 {
		t.Fatal("the mine switch never came on on the server: the mine was not thrown")
	}
	if sent != on {
		t.Errorf("the mine switch is on in %d server frames but in the owner's view in %d", on, sent)
	}
}
