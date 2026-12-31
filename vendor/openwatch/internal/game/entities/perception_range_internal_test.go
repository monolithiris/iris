// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// rangeHost places the entities where the test puts them and lists foes 9 and 10 of every pawn.
type rangeHost struct {
	Host
	places map[uint32]expr.Vec3
}

func (h *rangeHost) Place(entity uint32) (expr.Vec3, float64, bool) {
	at, ok := h.places[entity]
	return at, 0, ok
}

func (h *rangeHost) Foes(uint32) []uint32 { return []uint32{9, 10} }

// rangeStage is a made controller 7 playing pawn 3 at the origin, with a component of its own (an empty graph), foe 9 at 15 m
// and foe 10 at 30 m.
func rangeStage(t *testing.T) (*Set, *Entity, expr.AINames) {
	t.Helper()
	names := scripttest.Names()
	ai := names.AI()
	c := &Entity{ID: 7, Pawn: 3, ai: driver.NewAIEngine(ai)}
	pawn := &Entity{ID: 3}
	host := &rangeHost{places: map[uint32]expr.Vec3{3: {}, 9: {Z: 15}, 10: {Z: 30}}}
	s := &Set{cfg: Config{Names: names, Host: host}, list: []*Entity{c, pawn}, byID: map[uint32]*Entity{3: pawn, 7: c}}
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 3203, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c.comp = runtime.NewComponent(runtime.Config{Names: names, Entity: 7, World: &entityWorld{set: s, entity: c}, Registry: nodes.New(), Graphs: store})
	return s, c, ai
}

// seenRecords are the controller's records by entity: whether each is seen.
func seenRecords(c *Entity) map[uint32]bool {
	records, _ := c.ai.Records()
	out := map[uint32]bool{}
	for _, r := range records {
		out[r.Entity] = r.Visible
	}
	return out
}

// Catches: a made controller perceiving at any range while an OverridePerceptionRange state is on (no host of a made unit
// applied it; the 's pass writes no record of a candidate its range test finds too far, the
// range being the newest such state's m_perceptionRange, 10000 with none, and erases a record the pass did not write).
func TestAMadeControllerPerceivesWithinItsOverriddenRange(t *testing.T) {
	t.Parallel()
	s, c, _ := rangeStage(t)
	s.perceive(c)
	if got := seenRecords(c); !got[9] || !got[10] {
		t.Fatalf("with no range state: records %v, want both foes seen (range 10000)", got)
	}
	_, c2, _ := rangeStage(t)
	c2.ai.Request(nodes.AIState{Class: "STUStatescriptStateOverridePerceptionRange", Entity: 7, Key: [3]int{1, 1, 1},
		Fields: map[string]expr.Value{"perceptionRange": 20.0}}, true)
	s2 := c2.comp.World.(*entityWorld).set
	s2.perceive(c2)
	if got := seenRecords(c2); len(got) != 1 || !got[9] {
		t.Fatalf("range 20: records %v, want foe 9 (15 m) alone, seen", got)
	}
	// a newer range state wins (the list's last entry), and a record beyond the range goes
	c2.ai.Request(nodes.AIState{Class: "STUStatescriptStateOverridePerceptionRange", Entity: 7, Key: [3]int{1, 2, 1},
		Fields: map[string]expr.Value{"perceptionRange": 10.0}}, true)
	s2.perceive(c2)
	if got := seenRecords(c2); len(got) != 0 {
		t.Fatalf("range 10 after 20: records %v, want none", got)
	}
}

// Catches: a suspended controller taking a new record (the guard of perceive: while a SuspendAIPerception is on it keeps the
// records it holds, seeing none of them, and takes none of a candidate it had no record of).
func TestASuspendedControllerTakesNoNewRecord(t *testing.T) {
	t.Parallel()
	pass := perceptionPass{radius: defaultPerceptionRange, suspended: true, held: map[uint32]bool{9: true}}
	if listed, see := pass.takes(9, expr.Vec3{Z: 15}); !listed || see {
		t.Errorf("a held record while suspended: listed %v, may see %v; want kept, unseen", listed, see)
	}
	if listed, _ := pass.takes(10, expr.Vec3{Z: 30}); listed {
		t.Error("a candidate with no record was listed while suspended")
	}
	pass.suspended = false
	if listed, see := pass.takes(10, expr.Vec3{Z: 30}); !listed || !see {
		t.Errorf("not suspended: listed %v, may see %v; want a new record it may see", listed, see)
	}
	s, c, _ := rangeStage(t)
	s.perceive(c)
	c.ai.Request(nodes.AIState{Class: "STUStatescriptStateSuspendAIPerception", Entity: 7, Key: [3]int{1, 1, 1},
		Fields: map[string]expr.Value{"onEntity": expr.Entity{ID: 7}}}, true)
	s.perceive(c)
	if got := seenRecords(c); len(got) != 2 || got[9] || got[10] {
		t.Fatalf("suspended after seeing both foes: records %v, want both kept, unseen", got)
	}
	_, fresh, _ := rangeStage(t)
	fresh.ai.Request(nodes.AIState{Class: "STUStatescriptStateSuspendAIPerception", Entity: 7, Key: [3]int{1, 1, 1},
		Fields: map[string]expr.Value{"onEntity": expr.Entity{ID: 7}}}, true)
	fresh.comp.World.(*entityWorld).set.perceive(fresh)
	if got := seenRecords(fresh); len(got) != 0 {
		t.Fatalf("a suspended controller with no records took %v", got)
	}
}
