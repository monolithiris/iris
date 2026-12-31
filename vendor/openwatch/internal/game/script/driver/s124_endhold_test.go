// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/runtime"
)

// TestS124EndInFlightHoldsOnlyTheEndsMods: while an unpredicted end is in flight the mover kept every mod of the body as it
// was (s114: Brigitte's bash n20 kept 5 frames past the client's end), though the client runs the body's other MovementMods
// itself. The hold keeps only what the end's frame
// changed: A (taken off by the end) stays and C (put on by the end) waits, while B and D, which the client's own states take
// off and put on during the flight, follow the script; once the chunk is applied the script's set goes as it is.
func TestS124EndInFlightHoldsOnlyTheEndsMods(t *testing.T) {
	t.Parallel()
	b := &BodyScript{World: &BodyWorld{}, Comp: &runtime.Component{}, Stream: &Stream{base: &Snapshot{}}}
	A, B, C, D := mover.ModKey{1, 1, 0}, mover.ModKey{1, 2, 0}, mover.ModKey{1, 3, 0}, mover.ModKey{1, 4, 0}
	spec := func(v float64) mover.ModSpec { return mover.ModSpec{Index: 1, Value: v} }
	push := func(state int) mover.StatePush {
		return mover.StatePush{Entry: mover.VelocityEntry{ID: [4]int{1, state, 0, 0}}}
	}
	set := func(keys ...mover.ModKey) map[mover.ModKey]mover.ModSpec {
		m := map[mover.ModKey]mover.ModSpec{}
		for _, k := range keys {
			m[k] = spec(float64(k[1]))
		}
		return m
	}
	check := func(frame int, mods map[mover.ModKey]mover.ModSpec, pushes []mover.StatePush, want []mover.ModKey, wantPushes []int) {
		t.Helper()
		if len(mods) != len(want) {
			t.Fatalf("frame %d: mods %v, want %v", frame, mods, want)
		}
		for _, k := range want {
			if _, ok := mods[k]; !ok {
				t.Fatalf("frame %d: mods %v lack %v", frame, mods, k)
			}
		}
		got := map[int]bool{}
		for _, p := range pushes {
			got[p.Entry.ID[1]] = true
		}
		if len(got) != len(wantPushes) || len(pushes) != len(wantPushes) {
			t.Fatalf("frame %d: pushes %v, want states %v", frame, got, wantPushes)
		}
		for _, s := range wantPushes {
			if !got[s] {
				t.Fatalf("frame %d: pushes %v lack state %d", frame, got, s)
			}
		}
	}
	mods, pushes := b.HoldEndMods(set(A, B), []mover.StatePush{push(1), push(2)})
	check(1, mods, pushes, []mover.ModKey{A, B}, []int{1, 2})
	// frame 2: the stopwatch ends on the server (BodyScript.run): A and push 1 off, C and push 3 on
	b.endFrame, b.endFrom, b.hasEnd, b.endBegun = 2, 2, true, true
	mods, pushes = b.HoldEndMods(set(B, C), []mover.StatePush{push(2), push(3)})
	check(2, mods, pushes, []mover.ModKey{A, B}, []int{1, 2})
	// frame 3: still in flight; the client's own states take B and push 2 off and put D and push 4 on
	mods, pushes = b.HoldEndMods(set(C, D), []mover.StatePush{push(3), push(4)})
	check(3, mods, pushes, []mover.ModKey{A, D}, []int{1, 4})
	// the datagram of frame 4 acknowledges a chunk built at 2: the end is applied
	b.World.noteApplied(2, 4)
	mods, pushes = b.HoldEndMods(set(C, D), []mover.StatePush{push(3), push(4)})
	check(4, mods, pushes, []mover.ModKey{C, D}, []int{3, 4})
	if b.hasEnd {
		t.Fatal("the end is still in flight after its chunk was applied")
	}
}

// TestEndInFlightNoneOnceTheQueuedFinishWasApplied: the chunks carry a stopwatch's finish queued from its begin on (s178), so
// a chunk from the begin's frame applied by the end's frame gives the client the end at its due time: the mover holds nothing.
// LIVE 2026-11-14 (Reaper 0x20 n2, Zenyatta 0x17B n26): the server held the mods to the end chunk's apply, the client did not.
func TestEndInFlightNoneOnceTheQueuedFinishWasApplied(t *testing.T) {
	t.Parallel()
	b := &BodyScript{World: &BodyWorld{}, Comp: &runtime.Component{}, Stream: &Stream{base: &Snapshot{}}}
	A, C := mover.ModKey{1, 1, 0}, mover.ModKey{1, 3, 0}
	b.HoldEndMods(map[mover.ModKey]mover.ModSpec{A: {Index: 1}}, nil)
	b.World.noteApplied(1, 2) // the begin's chunk (frame 1), applied by the datagram of frame 2
	b.endFrame, b.endFrom, b.hasEnd, b.endBegun = 3, 1, true, true
	mods, _ := b.HoldEndMods(map[mover.ModKey]mover.ModSpec{C: {Index: 1}}, nil)
	if _, on := mods[C]; !on || len(mods) != 1 {
		t.Fatalf("mods %v at the end's frame, want the end's own (C)", mods)
	}
	if _, undecided := b.TakeEndUndecided(); undecided {
		t.Fatal("an apply before the end's frame is no undecided end")
	}
}

// TestEndInFlightHoldsTheViewLockTheEndBegan: a view lock (or turn state) that an unpredicted end begins acts on the owner's
// client only from the frame after it applied the end's chunk, as the end's mods do. LIVE 2026-11-15 (run
// 20261115-093037-Reinhardt_ability1): 0x7D n89's end (server 2520, applied 2521) begins n158 -> n87 -> n97, a lock of pitch
// 0..0; the server's pitch was 0 from 2521, the client's 937 at 2521 (move_mismatch +0x42) and 0 from 2522.
func TestEndInFlightHoldsTheViewLockTheEndBegan(t *testing.T) {
	t.Parallel()
	b := &BodyScript{World: &BodyWorld{}, Comp: &runtime.Component{}, Stream: &Stream{base: &Snapshot{}}}
	lock := &mover.ViewLock{}
	b.HoldEndMods(nil, nil)
	if _, l := b.HoldEndView(nil, nil); l != nil {
		t.Fatalf("frame 1: lock %v, want none", l)
	}
	// frame 2: the stopwatch ends on the server and its end begins the lock
	b.endFrame, b.endFrom, b.hasEnd, b.endBegun = 2, 2, true, true
	b.HoldEndMods(nil, nil)
	if _, l := b.HoldEndView(nil, lock); l != nil {
		t.Fatalf("frame 2: lock %v while the end that begins it is in flight, want none", l)
	}
	b.HoldEndMods(nil, nil)
	if _, l := b.HoldEndView(nil, lock); l != nil {
		t.Fatalf("frame 3: lock %v while the end that begins it is in flight, want none", l)
	}
	b.World.noteApplied(2, 4)
	b.HoldEndMods(nil, nil)
	if _, l := b.HoldEndView(nil, lock); l != lock {
		t.Fatalf("frame 4: lock %v once the end's chunk was applied, want the script's", l)
	}
}
