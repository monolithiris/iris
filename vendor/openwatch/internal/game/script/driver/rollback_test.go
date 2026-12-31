// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"slices"
	"testing"
)

func TestHeldChangesKeepStateKeysInOrderAcrossInsertionsAndRemovals(t *testing.T) {
	before := newSnapshot(1)
	now := newSnapshot(2)
	base := StateInfo{Class: "state", Active: true}
	withPayload := func(value any) StateInfo {
		return StateInfo{Class: "state", Active: true, Payload: []PayloadItem{{Name: "value", Value: value}}}
	}
	before.Instances[1] = InstanceInfo{Graph: 4}
	now.Instances[1] = InstanceInfo{Graph: 5}
	before.Vars.Put(VarKey{0, 3}, SnapVar{Value: true})
	now.Vars.Put(VarKey{0, 3}, SnapVar{Value: false})
	before.States.Put(StateKey{1, 0}, withPayload(1))
	now.States.Put(StateKey{1, 0}, withPayload(true))
	before.States.Put(StateKey{1, 1}, withPayload(2))
	now.States.Put(StateKey{1, 1}, withPayload(3))
	before.States.Put(StateKey{1, 3}, base)
	now.States.Put(StateKey{1, 2}, base)
	before.States.Put(StateKey{2, 4}, base)
	now.States.Put(StateKey{2, 4}, base)
	now.States.Put(StateKey{3, 0}, base)

	want := []Key{
		{Kind: KindInstance, A: 1},
		{Kind: KindVar, B: 3},
		{Kind: KindState, A: 1, B: 1},
		{Kind: KindState, A: 1, B: 2},
		{Kind: KindState, A: 1, B: 3},
		{Kind: KindState, A: 3},
	}
	if got := appendHeldChanges(nil, before, now); !slices.Equal(got, want) {
		t.Errorf("held changes = %v, want %v", got, want)
	}
	if got := appendHeldChanges(nil, now, before); !slices.Equal(got, want) {
		t.Errorf("held changes in reverse = %v, want %v", got, want)
	}
}

func TestHeldChangesKeepPrefixAndUseItsBuffer(t *testing.T) {
	now := newSnapshot(1)
	now.Instances[4] = InstanceInfo{Graph: 7}
	now.Instances[2] = InstanceInfo{Graph: 3}
	now.Vars.Put(VarKey{0, 3}, SnapVar{Value: true})
	now.States.Put(StateKey{2, 0}, StateInfo{Class: "state", Active: true})
	buf := make([]Key, 1, 5)
	buf[0] = Key{Kind: KindRM}
	want := []Key{
		{Kind: KindRM},
		{Kind: KindInstance, A: 2},
		{Kind: KindInstance, A: 4},
		{Kind: KindVar, B: 3},
		{Kind: KindState, A: 2},
	}
	if got := appendHeldChanges(buf, nil, now); !slices.Equal(got, want) || &got[0] != &buf[0] {
		t.Errorf("held changes = %v, want %v in the caller's buffer", got, want)
	}
}

func BenchmarkHeldChanges(b *testing.B) {
	for _, name := range []string{"same keys", "changed payload", "changed key"} {
		b.Run(name, func(b *testing.B) {
			before, now := heldSnapshots(name)
			b.ReportAllocs()
			for b.Loop() {
				appendHeldChanges(nil, before, now)
			}
		})
	}
}

func BenchmarkRollbackNote(b *testing.B) {
	for _, name := range []string{"same keys", "changed payload", "changed key"} {
		b.Run(name, func(b *testing.B) {
			before, now := heldSnapshots(name)
			body := &BodyScript{}
			r := rollback{stepped: map[Key]bool{}}
			b.ReportAllocs()
			for b.Loop() {
				r.seen = before
				r.note(body, now, true)
			}
		})
	}
}

func heldSnapshots(change string) (before, now *Snapshot) {
	before, now = newSnapshot(1), newSnapshot(2)
	for owner := 1; owner <= 8; owner++ {
		before.Instances[owner] = InstanceInfo{Graph: owner}
		now.Instances[owner] = InstanceInfo{Graph: owner}
		for i := 0; i < 16; i++ {
			a := StateInfo{Class: "state", Active: true}
			n := a
			if i%4 == 0 {
				a.Payload = []PayloadItem{{Name: "value", Value: i}}
				n.Payload = []PayloadItem{{Name: "value", Value: i}}
			}
			if change == "changed payload" && owner == 1 && i == 0 {
				n.Payload[0].Value = 1
			}
			before.States.Put(StateKey{owner, i}, a)
			key := StateKey{owner, i}
			if change == "changed key" && owner == 2 && i == 15 {
				key[1]++
			}
			now.States.Put(key, n)
		}
	}
	return before, now
}

// Catches: a change told a second or less after another going again only from its own undo on: the client undoes every record with its
// oldest, so what the second change's frame did was gone until then.
func TestEveryToldChangeGoesAgainFromTheOldestsUndo(t *testing.T) {
	first, second := Key{Kind: KindVar, A: 1, B: 1}, Key{Kind: KindVar, A: 1, B: 2}
	r := &rollback{told: map[Key]toldKey{first: {100, 120}, second: {130, 130}}, again: map[Key]int{}}
	b := &BodyScript{Stream: &Stream{}}
	at := func(frame int) map[Key]int {
		b.Frame, b.Stream.confirmed, r.named = frame, frame-4, frame
		return r.repeats(b)
	}
	if again := at(100 + undoAge - repeatBefore - 1); len(again) != 0 {
		t.Errorf("before the first undo %v go again", again)
	}
	if again := at(100 + undoAge - repeatBefore); len(again) != 2 {
		t.Errorf("at the first undo %v go again, want both changes", again)
	}
	if again := at(130 + undoAge + 4 + repeatAfter); len(again) != 1 {
		t.Errorf("at the end %v go again, want the second change alone", again)
	}
	if again := at(130 + undoAge + 4 + repeatAfter + 1); len(again) != 0 || len(r.told) != 0 {
		t.Errorf("past the last undo %v go again", again)
	}
}
