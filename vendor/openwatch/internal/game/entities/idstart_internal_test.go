// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// The first made id is First plus the start, taken inside the first half of the span, and the ids follow in order; a zero start
// is the range as it always began.
// Catches: a live match's made entities all taking the same ids, and a start that makes the ids wrap.
func TestTheMadeIdsStartWhereTheConfigSays(t *testing.T) {
	if id := New(Config{}, 0).nextID(); id != First {
		t.Fatalf("no start: %#x, want %#x", id, First)
	}
	for _, start := range []uint32{1, 1000, Span/2 - 1, Span / 2, 0xFFFFFFFF} {
		s := New(Config{IDStart: start}, 0)
		first, second := s.nextID(), s.nextID()
		want := First + start%(Span/2)
		if first != want || second != want+1 {
			t.Errorf("start %#x: ids %#x, %#x, want %#x then the next", start, first, second, want)
		}
		if first < First || first >= First+Span/2 {
			t.Errorf("start %#x: %#x is outside the first half of the span", start, first)
		}
	}
}

func TestAnAssignedEntityIDCannotReplaceALivingOrLeavingEntity(t *testing.T) {
	const definition, lease = 0x0400000000002533, 0xA0100010
	store, err := graph.Parse([]byte(`{"graphs":[],"entities":{"0x0400000000002533":{"graphs":[],"components":[]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	s := New(Config{Graphs: store, Names: scripttest.Names(), Registry: nodes.New()}, 0)
	makeShot := nodes.Making{Definition: definition, AssignedID: lease, Unshown: true}
	if id, ok := s.MakeEntity(makeShot); !ok || id != lease {
		t.Fatalf("made ID %08X, success %v, want %08X", id, ok, lease)
	}
	first := s.Get(lease)
	if _, ok := s.MakeEntity(makeShot); ok || s.Get(lease) != first || s.Len() != 1 {
		t.Fatal("reusing a living entity's assigned ID replaced it or made a duplicate")
	}
	s.remove(first, "test")
	if _, ok := s.MakeEntity(makeShot); ok || s.held(lease) != first || s.Len() != 0 {
		t.Fatal("reusing a leaving entity's assigned ID replaced it or made a duplicate")
	}
	makeShot.AssignedID++
	if id, ok := s.MakeEntity(makeShot); !ok || id != lease+1 {
		t.Fatalf("the next lease produced ID %08X, success %v, want %08X", id, ok, lease+1)
	}
}
