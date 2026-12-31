// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"math/rand"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// resolved is a state as a whole record and a record against another say it: its own frame goes as no input frame.
func resolved(m world.Movement, frame uint32) world.Movement {
	if m.InputFrame != nil && uint32(*m.InputFrame) == frame {
		m.InputFrame = nil
	}
	if m.InputFrame != nil {
		m.InputFrame = world.FramePtr(int(uint32(*m.InputFrame)))
	} else {
		m.InputThrottles = m.Throttles
	}
	return m
}

func sameState(t *testing.T, got, want world.Movement) {
	t.Helper()
	gotInput, wantInput := -1, -1
	if got.InputFrame != nil {
		gotInput = *got.InputFrame
	}
	if want.InputFrame != nil {
		wantInput = *want.InputFrame
	}
	if gotInput != wantInput {
		t.Fatalf("input frame %d, want %d", gotInput, wantInput)
	}
	got.InputFrame, want.InputFrame = nil, nil
	if got != want {
		t.Fatalf("read\n%+v\nwant\n%+v", got, want)
	}
}

// grid is a value on the 1/1024 grid, as the client holds a position.
func grid(k int) float64 { return float64(k) / world.PositionUnits }

func randomState(rng *rand.Rand, frame uint32) *world.Movement {
	s := &world.Movement{
		Position: [3]float64{grid(rng.Intn(1 << 18)), grid(rng.Intn(1 << 16)), grid(-rng.Intn(1 << 18))},
		Yaw:      rng.Intn(1 << 16), Pitch: rng.Intn(1<<14) - 1<<13,
		Velocity:  [3]float64{grid(rng.Intn(1<<14) - 1<<13), 0, grid(rng.Intn(16))},
		Flags:     uint32(rng.Intn(4)) << (8 * rng.Intn(4)),
		Throttles: [2]int{rng.Intn(3)*127 - 127, rng.Intn(3)*127 - 127},
		AirTicks:  rng.Intn(2000), Gravity: grid(rng.Intn(2048)), Spring: [2]int{rng.Intn(1 << 15), rng.Intn(1 << 15)},
		SpringSpeed: grid(rng.Intn(256)),
	}
	switch rng.Intn(3) {
	case 0:
		s.InputFrame = world.FramePtr(world.NoInput)
		s.InputThrottles = [2]int{rng.Intn(3) - 1, rng.Intn(3) - 1}
	case 1:
		s.InputFrame = world.FramePtr(int(frame) - rng.Intn(40))
		s.InputThrottles = [2]int{rng.Intn(3) - 1, rng.Intn(3) - 1}
	}
	return s
}

// A record against an earlier state reads back as the state itself, through every way a field can stay or change.
func TestARecordAgainstAStateReadsBackAsTheState(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	const entity = 0x100
	rings := moveRings{}
	tick := uint32(1000)
	readBack := func(w *bits.Writer) Moved {
		t.Helper()
		data, err := w.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		got, err := rings.read(bits.NewReader(data), entity, tick)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	base := randomState(rng, tick)
	w, err := world.MovementRecord(base, &tick)
	if err != nil {
		t.Fatal(err)
	}
	readBack(w)
	baseFrame := tick
	for range 2000 {
		tick += 1 + uint32(rng.Intn(3))
		state := randomState(rng, tick)
		if rng.Intn(2) == 0 { // near the reference, as a body in the next ticks
			near := *base
			near.Position[0] += grid(rng.Intn(1024) - 512)
			near.Yaw += rng.Intn(64) - 32
			near.Velocity = base.Velocity
			if rng.Intn(4) == 0 {
				near.Throttles[0] = 0
			}
			state = &near
		}
		w, err := world.MovementRecordAgainst(state, base, baseFrame, tick)
		if err != nil {
			t.Fatal(err)
		}
		got := readBack(w)
		want := resolved(*state, tick)
		want.Yaw = int(uint16(want.Yaw))
		want.Pitch = int(int16(want.Pitch))
		sameState(t, resolved(got.Movement, tick), want)
		if rng.Intn(2) == 0 && tick-baseFrame < 40 {
			continue
		}
		base, baseFrame = state, tick
	}
}

// A body running steadily goes in under half of what a whole record of it takes.
func TestARecordAgainstAStateIsSmall(t *testing.T) {
	tick := uint32(5000)
	base := &world.Movement{Position: [3]float64{100, 5, -40}, Yaw: 1000, Pitch: 200, Velocity: [3]float64{5, 0, 3}, Throttles: [2]int{0, 127}, InputThrottles: [2]int{0, 127}, Spring: [2]int{1000, 1000}}
	state := *base
	for i := range state.Position {
		state.Position[i] += base.Velocity[i] * 4 * world.TickSeconds
	}
	state.Yaw += 40
	state.Pitch -= 10
	whole, err := world.MovementRecord(&state, &tick)
	if err != nil {
		t.Fatal(err)
	}
	against, err := world.MovementRecordAgainst(&state, base, tick-4, tick)
	if err != nil {
		t.Fatal(err)
	}
	if against.Len()*2 > whole.Len() {
		t.Errorf("%d bits against %d whole", against.Len(), whole.Len())
	}
	t.Logf("%d bits against %d whole", against.Len(), whole.Len())
}

// A reference the ring does not have is an error: the client would drop the record without a word.
func TestARecordAgainstAFrameTheRingHasNotFails(t *testing.T) {
	state := &world.Movement{Position: [3]float64{1, 2, 3}}
	w, err := world.MovementRecordAgainst(state, state, 90, 100)
	if err != nil {
		t.Fatal(err)
	}
	data, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (moveRings{}).read(bits.NewReader(data), 1, 100); err == nil {
		t.Error("read it")
	}
}
