// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

// p110_meiskin: Blizzard's 0x64A n19 (state 10) is a BooleanSwitch on STUConfigVarDoesUnlockHaveTag, "the emote in slot 0 of the player's
// component 65 carries the target tag 0x0D6..348" (STUConfigVarGetEquippedUnlock m_unlockType 2 reads component 65 +0xF8[slot], client
// ; tests the unlock's m_targetTags at +0x98). Withheld as an untrusted native (sendsState),
// the client's own begin of it at the throw frame was undone at every owner frame. The server answers it from the same
// component the client reads, so the switch is sent while it is on.
// Catches: a polled switch on the equipped-unlock tag query kept from the owner's client.
func TestMeisBlizzardSkinSwitchIsSentWhileItIsOn(t *testing.T) {
	t.Parallel()
	s, _ := deployRun(t, "Mei", btnUltimate, true, true, 2)
	p := s.order[0]
	drive := ackedDrive(s, p)
	on, sent := 0, 0
	for i := 0; i < 60; i++ {
		drive(0.016, nil)
		for _, in := range p.Script().Comp.Instances() {
			if in.Graph.Index != 0x064A {
				continue
			}
			if st := in.State(10); st != nil && st.Active {
				on++
				if info, ok := p.Script().Snapshot().States.Get(driver.StateKey{in.ID, 10}); ok && info.Active {
					sent++
				}
			}
		}
	}
	t.Logf("064A state 10 on in %d server frames, in the owner's view %d", on, sent)
	if on == 0 {
		t.Fatal("Blizzard's switch n19 never came on on the server: the storm was not thrown")
	}
	if sent != on {
		t.Errorf("Blizzard's switch n19 is on in %d server frames but in the owner's view in %d", on, sent)
	}
}
