// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"
)

// s98 (playtest 6, Brigitte 0x1248 v305D/v0028 rows): her Repair Pack's 0x0EE1 on the teammate holds 0x8AA up on her (n47
// STUStatescriptStateSendGameMessage) with #11904 HealthPercentage = the teammate's health / max health, a Stack the state holds while the heal runs;
// her 0x1248's GameMessageEntry n1337 binds it to #12381 TargetHealthPercentage (and the sender to #40). The client gives a held
// source its new parameters every frame, so its #12381 rose with the heal (0.52 1.0) while the
// server's held the value of the first frame: the match's holder (BodyWorld.Hold) had no refresh. Now it has (Refresher).
func TestS98RepairPackTargetHealthFollowsTheHealOnBrigitte(t *testing.T) {
	t.Parallel()
	x := s81New(t, "Reinhardt", "Soldier: 76")
	x.placeFrom(x.ally, x.me, [3]float64{0, 0, 6})
	x.idle(0.5)
	for _, p := range x.order {
		if f := uint32(x.a.tick); x.frames[p] < f {
			x.frames[p] = f
		}
	}
	hurtBody(x.a, x.ally, 300)
	seen := map[string]bool{}
	var order []string
	for i := 0; i < 200; i++ {
		yaw, pitch := x.aim(x.ally)
		in := input{yaw: yaw, pitch: pitch}
		if i == 20 {
			in.buttons = btnAbility2
		}
		x.drive(0.016, actor{x.me, steady(in)}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{})})
		x.s73Ack()
		if v := moiraVar(x.me, 0x1248, 12381); v != nil {
			s := fmt.Sprint(v)
			if !seen[s] {
				seen[s] = true
				order = append(order, s)
			}
		}
	}
	t.Logf("S98 #12381 on Brigitte's 0x1248: %v", order)
	if !runsGraph(x.ally, 0xEE1) && len(order) == 0 {
		t.Fatal("no 0x0EE1 on the teammate and no #12381 on Brigitte")
	}
	if len(order) < 4 {
		t.Fatalf("Brigitte's #12381 took %d values while the teammate healed, want it to follow his health: %v", len(order), order)
	}
}
