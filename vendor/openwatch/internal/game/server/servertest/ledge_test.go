// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"reflect"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// Catches: a ledge block whose reader or writer leaves the client's bit order, which would misread the rest of the record too.
// Oracle: the block written; its numbers lie on the 1/256 grid or are float32.
func TestALedgeBlockIsReadAsItWasWritten(t *testing.T) {
	for _, ledge := range []world.LedgeBlock{
		{},
		{Status: 2, Edge: [3]float64{0, 3.5, 0}},
		{Status: 1, Edge: [3]float64{-300.25, 0, 12}, Yaw: -1.5, Path: [][3]float64{{1, 2, 3}, {0, -4.5, 0}}, Duration: 0.5, Elapsed: 0.25, Speed: 100},
	} {
		tick := uint32(100)
		record, err := world.MovementRecord(&world.Movement{Ledge: &ledge, Position: [3]float64{1, 2, 3}, Fall: 2}, &tick)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := record.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		got, err := readMovementRecord(bits.NewReader(raw))
		if err != nil {
			t.Fatalf("%+v: %v", ledge, err)
		}
		if got.Ledge == nil || !reflect.DeepEqual(*got.Ledge, ledge) || got.Flags&world.LedgeFlag == 0 || got.Fall != 2 {
			t.Errorf("read %+v (flags %#x, fall %v), want %+v", got.Ledge, got.Flags, got.Fall, ledge)
		}
	}
}
