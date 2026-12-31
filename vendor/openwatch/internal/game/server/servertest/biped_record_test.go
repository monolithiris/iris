// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// A walking body's biped block reads back from a whole record and from each record against an earlier one, its phase as the client
// decodes the byte (world.StridePhase); a record against the last costs a few bytes more than one without the block.
func TestABipedBlockReadsBackThroughRecordsAgainstEarlierOnes(t *testing.T) {
	const entity = 0x200
	rings := moveRings{}
	tick := uint32(3000)
	read := func(w *bits.Writer) Moved {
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
	state := &world.Movement{Position: [3]float64{10, 0, 5}, Velocity: [3]float64{5.5, 0, 0}, Throttles: [2]int{127, 0}, InputThrottles: [2]int{127, 0},
		Spring: [2]int{1000, 1000}, Biped: world.BipedPose{Present: true, Phase: 0.1, Category: 0x15, Input: true, Ground: true, Ticks: [2]uint32{2990, 2000}}}
	w, err := world.MovementRecord(state, &tick)
	if err != nil {
		t.Fatal(err)
	}
	got := read(w)
	if want := world.StridePhase(0.1); got.Biped.Phase != want || got.Biped.Category != 0x15 || !got.Biped.Input || !got.Biped.Ground ||
		got.Biped.Ticks != state.Biped.Ticks {
		t.Fatalf("the whole record reads %+v", got.Biped)
	}
	base, baseFrame := state, tick
	for i := range 12 {
		tick++
		next := *base
		next.Position[0] += 5.5 * world.TickSeconds * float64(i+1)
		next.Biped.Phase = float32(0.1 + 0.025*float64(i+1))
		w, err := world.MovementRecordAgainst(&next, base, baseFrame, tick)
		if err != nil {
			t.Fatal(err)
		}
		got := read(w)
		if want := world.StridePhase(float64(next.Biped.Phase)); got.Biped.Phase != want || got.Biped.Ticks != next.Biped.Ticks {
			t.Fatalf("record %d reads %+v, want phase %v", i, got.Biped, want)
		}
		plain, plainBase := next, *base
		plain.Biped, plainBase.Biped = world.BipedPose{}, world.BipedPose{}
		without, err := world.MovementRecordAgainst(&plain, &plainBase, baseFrame, tick)
		if err != nil {
			t.Fatal(err)
		}
		if extra := w.Len() - without.Len(); extra > 48 {
			t.Errorf("record %d: the block costs %d bits against its last", i, extra)
		} else if i == 0 {
			t.Logf("against its last: %d bits, %d without the block", w.Len(), without.Len())
		}
		if i%3 == 2 {
			base, baseFrame = &next, tick
		}
	}
}
