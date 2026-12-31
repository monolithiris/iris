// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// healedAmountVar is the entity variable #20466 the body graph 0x1C7 sets from the "healed" message (0x43, n146) when the heal's
// tags hold 0x4921 (n148) and clears 0.35 s later (n143 -> n142); 18EB, which Baptiste's grenade (1C26 n7) plays on each one it
// heals, plays his confirmation 0x2A0D on him (n12) when it is above 0 at the end of its own 0.35 s (n0 -> n5).
const healedAmountVar = 20466

// Catches (user 2026-12-07: "Bap healing nade still has no audio notifying me that my teammate is being healed"): the "healed"
// message carried its amount only as parameter 0x40, which most graphs read, while 0x1C7 n146 (and 0xBA8 n35, 0x1537 n211) read
// it from 0x32C, so #20466 stayed unset and 18EB never played the confirmation.
func TestBaptistesGrenadeTellsTheHealedBodyItsAmountForHisConfirmation(t *testing.T) {
	t.Parallel()
	x := s73New(t, "Baptiste", false)
	x.a.m.combat.VitalsOf(x.ally).Damage(200)
	at := x.ally.mover.Position
	yaw, pitch := aimFromEye(x.me, at)
	ran, most := false, 0.0
	for i := 0; i < 125; i++ { // 2 s
		in := input{yaw: yaw, pitch: pitch}
		if i < 3 {
			in.buttons = btnSecondary
		}
		x.play(0.016, in)
		ran = ran || runsGraph(x.ally, 0x18EB)
		if v := x.ally.bodyScript.Comp.EntityVar(healedAmountVar, false); v != nil {
			most = max(most, expr.ToFloat(v.Value(), 0))
		}
	}
	if !ran {
		t.Fatal("the grenade never played 18EB on the hurt teammate (no heal)")
	}
	if most <= 0 {
		t.Errorf("the healed teammate's #%d never rose above 0: 0x1C7 n146 got no amount (parameter 0x32C)", healedAmountVar)
	}
	played := false
	for _, v := range x.views {
		played = played || len(v.Ran(x.ally.body, 0x18EB, 12)) > 0
	}
	if !played {
		t.Errorf("no client ran 18EB n12, Baptiste's confirmation 0x2A0D")
	}
}
