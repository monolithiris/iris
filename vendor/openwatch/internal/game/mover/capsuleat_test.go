// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/roles"
)

// Catches: another body's capsule shifted in float32 from the server's place to where the stepping client poses it (the 1/256 m
// sample). The client builds the proxy at the posed feet, so the segment must be the one a body standing
// there has, bit for bit; the shift rounds twice and lands a float step off (the old obstaclesFor did that).
func TestACapsulePosedElsewhereIsTheOneBuiltThere(t *testing.T) {
	t.Parallel()
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	shiftDiffers := 0
	for i := 0; i < 64; i++ {
		server := [3]float64{55.9697265625 + float64(i)*0.0137, 7.3330078125 + float64(i)*0.0071, -12.6669921875 - float64(i)*0.0093}
		posed := [3]float64{}
		for k, x := range server {
			posed[k] = float64(int64(x*256+0.5+1e6)-1e6) / 256 // the 1/256 grid
		}
		m := ms.New(server, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
		there := ms.New(posed, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
		got, want := m.CapsuleAt(posed), there.Capsule()
		if got != want {
			t.Fatalf("feet %v: posed capsule %+v, the one built there %+v", posed, got, want)
		}
		old := m.Capsule()
		d := contacts.V3{float32(posed[0] - server[0]), float32(posed[1] - server[1]), float32(posed[2] - server[2])}
		if (contacts.V3{old.A[0] + d[0], old.A[1] + d[1], old.A[2] + d[2]}) != want.A || (contacts.V3{old.B[0] + d[0], old.B[1] + d[1], old.B[2] + d[2]}) != want.B {
			shiftDiffers++
		}
	}
	t.Logf("%d of 64 shifted capsules were off the built one", shiftDiffers)
}
