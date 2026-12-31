// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// s151b (live 7cc6ed57, match 86D2): 0x1763 on Bastion restarted (inst 39 stopped, 43 started in one datagram, 0.4 s before the
// field died). 1762 n13 TrackTargets (#375, radius #1165, line of sight required, members tested again every frame, no linger)
// drops a target the frame it fails and takes it back the next, so a target out of reach or sight for one frame gets its play
// destroyed and a new one (1762 n14 refresh). Catches: the play made again after such a restart outliving the field shot down.
func TestS151bFieldPlayRestartedThenShotDownEnds(t *testing.T) {
	t.Parallel()
	x := s73New(t, "Baptiste", false)
	x.play(0.05, input{buttons: btnAbility2, pitch: 4000})
	x.idle(1.2)
	count := func() int {
		n := 0
		for _, inst := range x.ally.bodyScript.Comp.Instances() {
			if !inst.Stopped && inst.Graph != nil && inst.Graph.Index == 0x1763 {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatalf("the field plays 0x1763 x%d on the teammate", count())
	}
	at := x.ally.mover.Position
	x.placeFrom(x.ally, x.me, [3]float64{0, 0, 40})
	x.idle(0.016)
	if count() != 0 {
		t.Fatalf("a frame out of reach: 0x1763 x%d, want 0", count())
	}
	x.ally.mover.Relocate(at)
	x.idle(0.05)
	if count() != 1 {
		t.Fatalf("back in reach: 0x1763 x%d, want 1 (the restart)", count())
	}
	died := false
	for _, e := range x.madeAll() {
		if e.Definition&0xFFFF != 0x29A9 || e.Gone() {
			continue
		}
		yaw, pitch := aimFromEye(x.foe, [3]float64{e.Position.X, e.Position.Y + 0.3, e.Position.Z})
		for i := 0; i < 250 && !e.Died() && !e.Gone(); i++ {
			x.drive(0.016, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})},
				actor{x.foe, steady(input{buttons: btnPrimary, held: true, yaw: yaw, pitch: pitch})})
			x.s73Ack()
		}
		died = e.Died()
	}
	if !died {
		t.Fatal("the field was not shot down")
	}
	x.idle(1.5)
	if count() != 0 {
		t.Errorf("the restarted play 0x1763 x%d outlived the shot-down field (server)", count())
	}
	for vi, v := range x.views {
		if v.Instance(x.ally.body, 0x1763) != 0 {
			t.Errorf("client %d still has the restarted 0x1763", vi)
		}
	}
}
