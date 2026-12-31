// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"bytes"
	"math/rand"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/graph"
)

// writeInstanceVars' slot list writes what the map form writes, whatever the entries: padding, entity scope, an index two entries
// share, a variable two entries name.
func TestSlotListWritesAsTheMap(t *testing.T) {
	random := rand.New(rand.NewSource(5))
	for round := range 3000 {
		g := &graph.Graph{}
		n := random.Intn(40)
		for i := range n {
			entry := graph.SyncVar{Index: i, Var: 1 + random.Intn(30), Scope: 0}
			switch random.Intn(10) {
			case 0:
				entry.Var = graph.NoVar
			case 1:
				entry.Scope = 1
			case 2:
				entry.Index = random.Intn(n) // shared
			}
			g.SyncVars = append(g.SyncVars, entry)
		}
		item := &InstanceWire{ID: 3, Graph: g, Vars: map[int]VarWire{}}
		for range random.Intn(12) {
			item.Vars[1+random.Intn(40)] = VarWire{Value: random.Intn(5)}
		}
		var room [128]int
		slots, count, ok := slotsOf(item, room[:])
		if !ok {
			t.Fatalf("round %d: an index in range was refused", round)
		}
		want, got := &bits.Writer{}, &bits.Writer{}
		errWant := writeInstanceVarsMap(want, item, nil, false)
		errGot := writeInstanceVarsBy(got, item, nil, false, slots, count)
		wb, _ := want.Bytes()
		gb, _ := got.Bytes()
		if (errWant == nil) != (errGot == nil) || !bytes.Equal(wb, gb) || want.Len() != got.Len() {
			t.Fatalf("round %d: the list wrote %v (%v), the map %v (%v)", round, gb, errGot, wb, errWant)
		}
	}
}
