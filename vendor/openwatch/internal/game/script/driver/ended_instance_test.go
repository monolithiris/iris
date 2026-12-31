// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
)

// Catches: a controller's script that began and ended within a round trip, all its states off again by itself, sent as gone before a
// C = 1 told its end: no acknowledged chunk holds it, but the client may, with records an undo uses it for (rollback.holds). And the
// note of its end kept for the rest of the match.
func TestAnEndedScriptNoChunkWasAcknowledgedOfWaitsToo(t *testing.T) {
	t.Parallel()
	const id, script = 7, 0x293E
	with := &Snapshot{Instances: map[int]InstanceInfo{id: {Graph: script}}}
	s := &Stream{base: &Snapshot{}}
	s.pending.put(1, pendingChunk{snapshot: with})
	r := &rollback{seen: &Snapshot{}, sentHeld: with, ended: map[int]int{}}
	b := &BodyScript{Comp: &runtime.Component{}, Stream: s, rollback: r, graphs: scripttest.Graphs(t), Frame: 100}
	r.noteEnded(b)
	gone := func() bool {
		d := &deltaBuild{b: b, snap: &Snapshot{}, base: s.base, wires: map[int]*statescript.InstanceWire{}, keys: KeySet{}}
		d.instanceChanges(Carried{Key{Kind: KindInstance, A: id}: 1})
		return d.wires[id].Gone
	}
	if gone() {
		t.Error("the script goes before a C = 1 told its end")
	}
	r.ended[id] = 0 // settle: that C = 1 was acknowledged
	r.sentHeld = &Snapshot{}
	if r.noteEnded(b); !gone() || len(r.ended) != 1 {
		t.Errorf("after the C = 1: gone %v, %d notes, want it to go and its note kept while the client may hold it", gone(), len(r.ended))
	}
	s.pending.reset()
	if r.noteEnded(b); len(r.ended) != 0 {
		t.Error("its note stays after the client has it no more")
	}
}
