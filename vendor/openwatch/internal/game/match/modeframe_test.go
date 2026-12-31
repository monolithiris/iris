// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a mode whose graph tree does not reach the client. The client's mode UI (Small Message 0x024:F70, Big Message FCE, the
// kill feed) lives in 1FC0/2056, which CB6 launches from its ClientOnly entries; CB6 is the PlayScript of the mode graph's state
// 21; D0B n8 and D76 launch it from server-run nodes, while F4A and EC2 launch it client-only (EC2 n458 CO PlayScript of 1FEE,
// whose n18 entry SubScripts CB6). So on every mode the mode entity runs and sends (Sent) the mode graph, CB6 where a server
// node launches it, and never 1FC0/2056 itself (ClientOnly launch). gm2: 1FC0's item durations 22738..22741 are its
// own public schema (4, 0.5, 3, 0.2), applied by the client at create, not values the server writes or syncs.
func TestEveryModeSendsItsModeGraphAndCB6(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		mapGUID, mode uint64
		serverCB6     bool // the mode graph launches CB6 from a node the server runs (D0B n8, D76); F4A/EC2 do it client-only
	}{
		{"Elimination (Ecopoint)", guidname.MapEcopointAntarctica, guidname.ModeElimination, true},
		{"Skirmish (King's Row)", guidname.MapKingsRow, guidname.ModeSkirmish, true},
		{"Hybrid (King's Row)", guidname.MapKingsRow, guidname.ModeEscort, false},
		{"Hybrid (Numbani, +0xF0)", guidname.MapNumbani, guidname.ModeEscort, false},
		{"Control (Lijiang Tower)", guidname.MapLijiangTower, guidname.ModeControl, false},
	}
	for _, c := range cases {
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = c.mapGUID, c.mode
		game.Placeables = enteredOf(t, c.mapGUID, c.mode) // the map's own entry, not the range's 0x88... (refused: 0x4012D)
		a := newBenchWith(t, game, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		// the client acknowledges every update of the mode entity (its create first: no frame goes before it)
		seen := 0
		for i := 0; i < 180; i++ {
			a.step()
			box := a.boxes[p]
			for ; seen < len(box.entities); seen++ {
				u := box.entities[seen]
				if ack, ok := u.Stream.(interface{ Arrived(int) }); ok && u.Entity == GameModeEntity {
					ack.Arrived(u.ChunkLast)
				}
			}
		}
		if !a.m.modeFromGraph() {
			t.Errorf("%s: the mode's graph does not run", c.name)
			continue
		}
		r := a.m.modePlay.mode
		sent := map[int]int{}
		for _, inst := range r.Comp.Instances() {
			if inst.Graph != nil && inst.Sent {
				sent[inst.Graph.Index]++
			}
		}
		counts := graphCounts(r.Comp)
		want := []int{r.Graph}
		if c.serverCB6 {
			want = append(want, 0xCB6)
		}
		for _, g := range want {
			if counts[g] != 1 || sent[g] != 1 {
				t.Errorf("%s: graph %X runs %d times, %d sent, want 1/1", c.name, g, counts[g], sent[g])
			}
		}
		for _, g := range []int{0x1FC0, 0x2056} {
			if counts[g] != 0 {
				t.Errorf("%s: the server runs the ClientOnly-launched %X (%d)", c.name, g, counts[g])
			}
		}
		t.Logf("%s: mode graph %X; sent %X", c.name, r.Graph, sent)
	}
}
