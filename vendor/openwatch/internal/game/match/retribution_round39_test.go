// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
)

// modeCopy is the game mode entity's statescript as the player's client decodes it from the frames it is sent.
func modeCopy(t *testing.T, a *bench, p *Player) *decode.ClientBody {
	t.Helper()
	dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	copyOf := dec.NewClientBody(nil)
	read := 0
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
				t.Fatalf("the mode entity's frame does not decode: %v", err)
			}
		}
	}
	return copyOf
}

// Round 39 (live: "the star bar never fills"). 0x1462 n71 sets #8650e, the star thresholds; the client's own n45 lights a
// star when its chased score (#8651) reaches #8650[#39]. The mode entity's frames left every list out, so the client had no
// thresholds and lit nothing.
func TestARetributionStarThresholdsReachTheClient(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	copyOf := modeCopy(t, a, p)
	a.runToPlay()
	a.live(4, p)
	server, _ := a.m.modeVar(8650).(expr.Array)
	if len(server) == 0 {
		t.Fatalf("the server holds no thresholds: %v", a.m.modeVar(8650))
	}
	client, _ := copyOf.Vars[[2]int{0, 8650}].(expr.Array)
	if !expr.Same(server, client) {
		t.Fatalf("the client's #8650e is %v, the server's %v", copyOf.Vars[[2]int{0, 8650}], server)
	}
	for _, id := range []int{2499, 6751} {
		if copyOf.Vars[[2]int{0, id}] == nil {
			t.Errorf("the client has no #%de (the server's %v)", id, a.m.modeVar(id))
		}
	}
}

// clientInstanceOf is the client copy's instance of the graph, 0 for none.
func clientInstanceOf(copyOf *decode.ClientBody, graphIndex int) int {
	for id, g := range copyOf.Instances {
		if g == graphIndex {
			return id
		}
	}
	return 0
}

// Round 39 (the retail video, 04:27: the green "OBJECTIVE COMPLETE" banner as the breach opens; never in ours). 0x1428 n8 sets
// #6723 as the part completes, and the client's own n12 shows the banner (n20: 0xFCE with 0x7F7A) on a frame that has the
// instance with #6723 set. The part's graph was destroyed in that same tick, so the client never had #6723.
func TestARetributionObjectiveCompleteReachesTheClient(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	copyOf := modeCopy(t, a, p)
	a.runToPlay()
	a.live(2, p)
	a.jumpToPhase(archives.PhaseArming)
	a.live(1, p)
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, archives.ChargeFull)
	seen := false
	for end := a.now + 6; a.now < end && !seen; {
		a.live(0.05, p)
		if id := clientInstanceOf(copyOf, 0x1428); id != 0 {
			seen = expr.Truthy(copyOf.Vars[[2]int{id, 6723}])
		}
	}
	if !seen {
		t.Fatalf("the client never had 0x1428's #6723 set (phase now %d)", a.m.objectivePhase(a.m.waves))
	}
}

// Round 39 (the retail video, 11:16: "DROPSHIP INCOMING" before "GET IN THE DROPSHIP"; ours showed the second at once). The
// client's 0x1458 n19 shows "DROPSHIP INCOMING" while #13939e is the graph 0x1467, else "GET IN THE DROPSHIP"; no graph
// writes it. The objective part now writes its graph there: 0x1467 while its timer runs, then 0x1457.
func TestARetributionDropshipIncomingShowsFirst(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	copyOf := modeCopy(t, a, p)
	a.runToPlay()
	a.live(2, p)
	a.jumpToPhase(archives.PhaseDropship)
	part := func() int {
		v, _ := copyOf.Vars[[2]int{0, 13939}].(expr.Asset)
		return int(v.GUID & 0xFFFF)
	}
	a.live(2, p)
	if got := part(); got != 0x1467 {
		t.Fatalf("2 s into the phase the client's #13939e names %04X, want the incoming timer 1467", got)
	}
	for end := a.now + 30; a.now < end && part() != 0x1457; {
		a.live(0.5, p)
	}
	if got := part(); got != 0x1457 {
		t.Fatalf("after the timer the client's #13939e names %04X, want the boarding 1457", got)
	}
}
