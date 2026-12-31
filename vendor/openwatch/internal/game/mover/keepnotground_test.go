// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/roles"
)

// KeepNotGround holds the flag notGroundUnder for the graphs (GraphFlags) while the body is in the air with nothing under it, and
// lets it go once the body stands on ground or a thrust moves it; the flags the record sends never hold it. Catches: the hold lost
// in the air, kept on the ground, or kept under a thrust (Pharah hovering out of a stall hop would then never refuel in the air),
// and a held flag in the record, which the client's own step clears (a desync on every frame of the hop).
func TestKeepNotGroundLastsTheAirOnly(t *testing.T) {
	t.Parallel()
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	fall := ms.New([3]float64{0, 3, 0}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
	high := ms.New([3]float64{0, 40, 0}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
	step := func(m *Mover, frame int) {
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
	}
	fall.Velocity = [3]float64{0, 4, 0}
	step(fall, 1)
	fall.KeepNotGround()
	for frame := 2; frame < 200 && fall.Airborne(); frame++ {
		if step(fall, frame); fall.Airborne() && fall.GraphFlags()&notGroundUnder == 0 {
			t.Fatalf("frame %d, in the air at %.2f m: the flag is off", frame, fall.Position[1])
		}
		if fall.flags&notGroundUnder != 0 {
			t.Fatalf("frame %d, in the air at %.2f m: the record's flags %#x hold 0x80000", frame, fall.Position[1], fall.flags)
		}
	}
	step(fall, 200)
	if fall.Airborne() || fall.GraphFlags()&notGroundUnder != 0 {
		t.Fatalf("on the ground (in the air %v): flags %#x, want no 0x80000", fall.Airborne(), fall.GraphFlags())
	}
	step(high, 1)
	high.KeepNotGround()
	high.TrackThrusts([]Thrust{{Vector: [3]float64{0, 30, 0}, Speed: DefaultThrustSpeed, Key: [3]int{1, 1, 1}}}, 1)
	for frame := 2; frame <= 4; frame++ {
		step(high, frame)
	}
	if !high.Airborne() || high.GraphFlags()&notGroundUnder != 0 {
		t.Fatalf("under a thrust (in the air %v): flags %#x, want no 0x80000", high.Airborne(), high.GraphFlags())
	}
}
