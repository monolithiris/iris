// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

func TestAHitscanNoticeCarriesTheVictimLocalContactPoint(t *testing.T) {
	t.Parallel()
	a, shooter, victim := soldierFacing(t, [3]float64{0, 0, 10}, nil)
	victim.mover.Yaw = 16384
	a.play(shooter, 0, 0.2)
	y := a.m.combat.EyeOf(shooter)[1] - victim.Feet()[1]
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	box := a.boxes[victim]
	box.sent = nil
	a.aimed(shooter, btnPrimary, 0, 1)
	a.play(shooter, 0, 0.2)
	for _, m := range box.sent {
		if m.id != combat.TakenNotice {
			continue
		}
		wire, err := codec.Encode(m.id, m.value)
		if err != nil {
			t.Fatal(err)
		}
		id, decoded, err := codec.ReadMessage(wire)
		if err != nil || id != combat.TakenNotice {
			t.Fatalf("cannot read 25000: id %d, %v", id, err)
		}
		point, ok := decoded["+0x90"].(jamcodec.Message)
		if !ok {
			t.Fatalf("25000 has no contact point: %v", decoded)
		}
		x, gotY, z := point["+0x0"].(float64), point["+0x4"].(float64), point["+0x8"].(float64)
		if math.Abs(gotY-y) > 0.04 || x < 0.08 || x > 0.5 || math.Abs(z) > 0.04 {
			t.Fatalf("25000 contact %v, want the head surface on the victim's local +x at height %.3f", point, y)
		}
		return
	}
	t.Fatal("the victim received no 25000 notice")
}
