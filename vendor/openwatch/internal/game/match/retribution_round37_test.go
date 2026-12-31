// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
)

// Round 37 (docs/RETRIBUTION.md).

// Catches (item 7, live round 36: "the continue markers ... sometimes dont get activated even though we passed it and we have
// to go back"): the rendezvous ended by a server reach round its marker (2 m, or 10 m once the phase's directors had begun)
// instead of its graph: 0x14DA counts the living players in the area of the entity tagged 0x55D (n0 -> n6 against #10088),
// the map's box of placeable 1406 from x 163.6 east (the mode's STUConfigVarIsPointInArea), and completes with every one of
// them in it. A lone player at x 160 does not end the phase; 7 m west of the marker, in the area, he does.
func TestARetributionRendezvousZoneEndsThePhase(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.live(2, p)
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	phase := func() int { return a.m.objectivePhase(a.m.waves) }
	p.mover.Position = [3]float64{-91, 3.15, -100.5}
	a.live(1, p)
	for i := 0; i < 3; i++ {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
	a.live(2, p) // round 39: each completed part holds 0.5 s (nodes.completionHold), the breach's two nest
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0)
	a.live(3, p)
	if phase() != archives.PhaseRendezvous {
		t.Fatalf("phase %d, not the rendezvous", phase())
	}
	outside := [3]float64{160, archives.Rendezvous[1], archives.Rendezvous[2]}
	p.mover.Position = outside
	a.live(2, p)
	if phase() != archives.PhaseRendezvous {
		t.Fatalf("at x 160, outside the zone's area, the phase ended (%d)", phase())
	}
	p.mover.Position = [3]float64{archives.Rendezvous[0] - 7, archives.Rendezvous[1], archives.Rendezvous[2]}
	a.live(2, p) // the part and its step each hold 0.5 s (nodes.completionHold)
	if phase() == archives.PhaseRendezvous {
		t.Fatal("7 m from the rendezvous marker, in the zone's area: the phase did not end")
	}
}

// Catches (item 2, live round 36: "I still get no objective bonuses and stars dont fill up as I play"): when the play began the
// match sent each client a full frame of the mode's UI graph alone (0xF4A) for the game mode entity, whose statescript the mode
// graph's own stream (modeBody) was sending: the client's copy was reset to that one instance and every chunk after it named
// instances it no longer had (the bench's decode: 63 of 1,020 chunks unreadable, the copy holding 0xF4A alone), so the score
// and star graph 0x1462 and its bonus banners never ran there. The client's copy reads every chunk and holds 0x1462.
func TestARetributionClientKeepsTheModeEntitysScoreGraph(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	copyOf := dec.NewClientBody(nil)
	read, bad := 0, 0
	a.onTick = func() {
		box := a.boxes[p]
		for ; read < len(box.entities); read++ {
			u := box.entities[read]
			if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
				s.Arrived(u.ChunkLast)
			}
			if u.Entity != GameModeEntity || u.Chunk == nil {
				continue
			}
			raw, _ := u.Chunk.Bytes()
			if _, err := copyOf.Apply(raw, u.Chunk.Len()); err != nil {
				bad++
			}
		}
	}
	a.runToPlay()
	a.live(4, p)
	score := false
	for _, g := range copyOf.Instances {
		score = score || g == 0x1462
	}
	if bad > 0 || !score {
		t.Fatalf("the client's copy of the mode entity: %d chunks unreadable, instances %v (the score graph 0x1462 %v)", bad,
			copyOf.Instances, score)
	}
}
