// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/roles"
)

// ledgePad is a carrying top (entity 77) at y = top from x = edge on, above a floor at y = 0.
type ledgePad struct{ edge, top float64 }

func (p ledgePad) Ray(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	if direction != [3]float64{0, -1, 0} || origin[0] < p.edge || origin[1] < p.top || origin[1]-p.top > length {
		return 0, collision.TriInfo{}, false
	}
	a, b, c := [3]float64{origin[0] - 1, p.top, origin[2] - 1}, [3]float64{origin[0] + 1, p.top, origin[2] - 1}, [3]float64{origin[0], p.top, origin[2] + 1}
	return origin[1] - p.top, collision.TriInfo{A: a, B: b, C: c, Owner: 77, Part: 0}, true
}

// A change of parent leaves the spring alone: the client's change of parent (with, the link setter and
// ) writes the link, the frame flag +0x14D7 and the velocity and nothing of the spring (+0x2C, +0x30, +0x3C); the spring's
// writers are its step and the stance changes and the modifiers' ground phases (
// ), none of them counting ticks since a link change. The server cleared the spring three ticks after every change
// (mover.parent.spring_zero_after, MEASURED on lifts and cars): on Lijiang's spawn door leaf 800008DD:137 (stock replay s35, frame 4389)
// the client still had offset -0.0136 and speed 0.573 where the server sent 0 and 0, and the client re-simulated. A body that steps
// up onto a still carrier springs as it does onto the same step that carries nothing.
func TestTheSpringRunsOnThroughAChangeOfParent(t *testing.T) {
	t.Parallel()
	const s, edge, top = 40.0, 2.0, 0.05
	run := func(carries bool) (springs [][2]int, speeds []float64, boarded int) {
		world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "pad", nil).WithOverlay(ledgePad{edge: edge, top: top})
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		m := ms.New([3]float64{0, 0.5, 0}, 16384, world, DefaultData(), collision.Mover) // facing +x
		m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
			return [3]float64{}, props.Quat{0, 0, 0, 1}, carries && entity == 77
		})
		for frame := 1; frame <= 140; frame++ {
			forward := 0
			if frame > 40 {
				forward = 127
			}
			m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Forward: forward, Yaw: 16384, Subframe: commands.NoSubframe}, 0.016, frame)
			if m.Parent() != 0 && boarded == 0 {
				boarded = frame
			}
			springs = append(springs, m.Spring())
			speeds = append(speeds, m.SpringSpeed())
		}
		return springs, speeds, boarded
	}
	springs, speeds, boarded := run(true)
	plainSprings, plainSpeeds, _ := run(false)
	if boarded == 0 {
		t.Fatalf("the body never took the pad (77) as its parent")
	}
	sprung := false
	for i := boarded - 1; i < len(springs); i++ {
		if speeds[i] != 0 {
			sprung = true
		}
		if springs[i] != plainSprings[i] || math.Abs(speeds[i]-plainSpeeds[i]) > 1e-9 {
			t.Fatalf("frame %d (boarded at %d): spring %v speed %.5f on the carrier, %v %.5f on the same step that carries nothing", i+1, boarded, springs[i], speeds[i], plainSprings[i], plainSpeeds[i])
		}
	}
	if !sprung {
		t.Fatalf("the step up of %.2f m onto the pad did not move the spring after boarding (frame %d): the test sees nothing", top, boarded)
	}
}
