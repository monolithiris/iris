// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// Catches (s165, user live 7cc6ed57: "junkrat trap has no place sound"): Junkrat's Steel Trap (volley 0x09BA n50, flight 0x11A9,
// contact set 012:4D9 on its STUProjectileVisualComponent) landing on flat floor, its copy destroyed with a finished state whose
// bytes +2 and +3 were set (projectiles.finish_flags 0x3). FlightState_ReleaseImpacts
// counts a finished state's impact only with both clear, so a copy that the finish reached before its own landing
// played no contact sound. The owner's copy must end within a few ticks of the server's landing with a finish whose two bits are
// clear.
func TestSteelTrapsCopyFinishesWithItsLandingImpact(t *testing.T) {
	t.Parallel()
	a, p, _, _, press := nzTrapScene(t, 20)
	seen, landed, finished := 0, -1, -1
	var copyID uint32
	press(60, func(i int) {
		for _, s := range a.m.combat.Projectiles().Shots() {
			if s.Definition&0xFFFF == 0x11A9 {
				for _, id := range s.SeenIDs {
					if id[0] == uint32(p.slot) { // the owner's copy (s172: Bravo gets one of his own too)
						copyID = id[1]
					}
				}
				for _, id := range s.Created {
					copyID = id
				}
				if s.HasHit && landed < 0 {
					landed = i
				}
			}
		}
		box := a.boxes[p]
		for ; seen < len(box.entities); seen++ {
			u := box.entities[seen]
			if u.Entity != copyID || copyID == 0 || u.Op != world.OpDestroy {
				continue
			}
			if u.Ch2 == nil {
				t.Fatalf("tick %d: the trap's copy %X is destroyed with no finished state: no landing impact", i, u.Entity)
			}
			raw, _ := u.Ch2.Bytes()
			r := bits.NewReader(raw)
			r.Bit() // no events
			if !r.Bit() {
				t.Fatalf("tick %d: the copy's destroy carries no projectile state", i)
			}
			r.VarB()
			r.VarB()
			if !r.Bit() {
				t.Fatalf("tick %d: the copy's state is not finished", i)
			}
			r.Bit() // +260
			if expired, other := r.Bit(), r.Bit(); expired || other {
				t.Errorf("tick %d: the trap's finish has +2 %v +3 %v: finish plays no landing impact (contact set 012:4D9)", i, expired, other)
			}
			finished = i
		}
	})
	if landed < 0 || finished < 0 {
		t.Fatalf("the trap landed at %d, its copy finished at %d (copy %X)", landed, finished, copyID)
	}
	if finished-landed > 6 {
		t.Errorf("the copy finished %d ticks after the landing", finished-landed)
	}
	if nzTrap(a) == 0 {
		t.Errorf("no trap stands after the landing")
	}
}
