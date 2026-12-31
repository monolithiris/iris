// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel_test

import (
	"os"
	"slices"
	"testing"

	"openwatch/internal/game/reel"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// A reel carries the breakable field: the first frame has every byte broken before it, later frames the bytes broken on
// their tick (#247).
func TestAReelCarriesTheBreakableField(t *testing.T) {
	t.Parallel()
	v := reel.NewViews(100)
	const viewer = 1
	for tick := 1; tick <= 30; tick++ {
		u := world.NewEntityUpdate(0xA0000100)
		u.Movement = &world.Movement{Position: [3]float64{float64(tick), 0, 0}}
		v.Add(viewer, tick, u)
	}
	v.Break(3, 4, 0xFE) // before the window
	v.Break(5, 9, 0x7F) // before the window, then again in it
	v.Break(6, 2, 0xF0) // before the window, then whole again (a new round's props)
	v.Break(7, 2, 0xFF)
	v.Break(14, 9, 0x3F) // in the window
	v.Break(14, 1, 0xBF)
	v.Break(40, 5, 0x00) // after it
	frames := v.Cut(viewer, 10, 20, nil)
	data, err := reel.Write(reel.World{Map: 1, Mode: 2, Quanta: 16}, frames)
	if err != nil {
		t.Fatal(err)
	}
	r, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint32][]world.BreakByte{
		10: {{Index: 4, Value: 0xFE}, {Index: 9, Value: 0x7F}},
		14: {{Index: 9, Value: 0x3F}, {Index: 1, Value: 0xBF}},
	}
	seen := map[uint32]bool{}
	for i, f := range r.Frames {
		w, ok := want[f.Tick]
		if !ok || seen[f.Tick] {
			if len(f.Breaks) > 0 {
				t.Errorf("frame %d (tick %d) breaks %v, want nothing", i+1, f.Tick, f.Breaks)
			}
			continue
		}
		seen[f.Tick] = true
		if !slices.Equal(f.Breaks, w) {
			t.Errorf("frame %d (tick %d) breaks %v, want %v", i+1, f.Tick, f.Breaks, w)
		}
	}
	if len(seen) != len(want) {
		t.Errorf("ticks with breaks %v, want %v", seen, want)
	}
	if !r.Frames[0].Snapshot || r.Frames[0].Tick != 10 {
		t.Errorf("first frame tick %d snapshot %v, want the snapshot at 10", r.Frames[0].Tick, r.Frames[0].Snapshot)
	}
}

// A reel where nothing broke carries an empty queue 5 (one 0 bit).
func TestAReelWithNothingBrokenCarriesNoField(t *testing.T) {
	t.Parallel()
	v := reel.NewViews(100)
	u := world.NewEntityUpdate(0xA0000100)
	u.Movement = &world.Movement{}
	v.Add(1, 5, u)
	data, err := reel.Write(reel.World{Map: 1, Mode: 2, Quanta: 16}, v.Cut(1, 1, 10, nil))
	if err != nil {
		t.Fatal(err)
	}
	r, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Frames {
		if len(f.Breaks) > 0 {
			t.Errorf("tick %d breaks %v", f.Tick, f.Breaks)
		}
	}
}

// The whole-match recording carries the field too: a break on a tick with no other change gets a frame, and every snapshot
// frame has the whole field.
func TestTheWholeMatchRecordingBreaksThePropsAndEverySnapshotHoldsThem(t *testing.T) {
	t.Parallel()
	v := reel.NewViews(13 * 1000 / 16)
	rec := reel.Record(v, reel.World{Map: 0x0800000000000001, Mode: 0x0230000000000002}, reel.RecordOptions{Dir: t.TempDir(), Name: "breaks",
		Owner: func(e uint32) (uint32, bool) { return 1, e&^0xFF == body1&^0xFF }})
	const viewer = 1
	for tick := 1; tick <= 200; tick++ {
		rec.Flush()
		if tick == 30 {
			rec.Begin()
		}
		if tick == 1 {
			v.Add(viewer, tick, placeable(objectA), placeable(body1))
		}
		switch tick {
		case 10:
			v.Break(tick, 3, 0xFE) // before the recording began
		case 50:
			v.Break(tick, 7, 0x7F) // while it runs
		}
		if tick < 120 || tick > 125 { // ticks 120..125 bring no entity change, so the break of 122 is the frame's only news
			v.Add(viewer, tick, moved(objectA, viewer, tick), moved(body1, viewer, tick))
		}
		if tick == 122 {
			v.Break(tick, 3, 0xFC)
		}
	}
	saved := finished(t, rec)
	if saved.Broken != "" {
		t.Fatalf("broken: %s", saved.Broken)
	}
	data, err := os.ReadFile(saved.File)
	if err != nil {
		t.Fatal(err)
	}
	got, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	field := map[uint8]uint8{} // the field as the client holds it after each frame
	at := map[uint32][]world.BreakByte{}
	for _, f := range got.Frames {
		if f.Snapshot {
			for i, val := range field {
				if !slices.Contains(f.Breaks, world.BreakByte{Index: i, Value: val}) {
					t.Errorf("snapshot of tick %d misses byte %d = %#x (has %v)", f.Tick, i, val, f.Breaks)
				}
			}
			if len(f.Breaks) != len(field) && uint64(f.Tick) != uint64(got.FirstTick) {
				t.Errorf("snapshot of tick %d breaks %v, field %v", f.Tick, f.Breaks, field)
			}
		} else if len(f.Breaks) > 0 {
			at[f.Tick] = append(at[f.Tick], f.Breaks...)
		}
		for _, b := range f.Breaks {
			field[b.Index] = b.Value
		}
	}
	if first := got.Frames[0]; !slices.Equal(first.Breaks, []world.BreakByte{{Index: 3, Value: 0xFE}}) {
		t.Errorf("first frame (tick %d) breaks %v, want byte 3 = 0xfe", first.Tick, first.Breaks)
	}
	if !slices.Equal(at[50], []world.BreakByte{{Index: 7, Value: 0x7F}}) || !slices.Equal(at[122], []world.BreakByte{{Index: 3, Value: 0xFC}}) {
		t.Errorf("breaks by tick %v, want byte 7 at 50 and byte 3 = 0xfc at 122", at)
	}
	if field[3] != 0xFC || field[7] != 0x7F || len(field) != 2 {
		t.Errorf("the field at the end %v", field)
	}
}
