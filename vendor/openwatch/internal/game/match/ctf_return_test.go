// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/world"
)

const (
	flagDropped   = 0x0D8000000000218E // the flag graph 0xCDE's state dropped (n17)
	flagReturning = 0x0D8000000000218F // returning (n41): an own-team touch of a dropped flag (n52 0x6CB -> n51 -> n53)
	flagCaptured  = 0x0D80000000002190 // captured (n42): its entry pays Captured 481E (n106 -> n345 -> n346)
)

// Capture the Flag, Cleanup Duty (24AC): a hero who touches his own team's dropped flag returns it. 0xCDE's dropped state (n17)
// tracks the flag team's heroes (n18, m_requiresRelativeBitmask 1) for the return aura 0x27F, whose 0xD02 sends 0x6CB (n52 ->
// n51 team == flag team -> n53 returning, n220 criterion 24AC); the tracker of every state (n12 -> n6, m_requiresRelativeBitmask
// 2) takes the other team's for the pickup aura 0x27D, whose 0xCF2 sends 0x6C3 (n49 -> n50 team != flag team -> n4 carried).
// Live 2026-11-21 17:34:16 the own-team touch fired Captured 481E instead: the flag went carried by its own team's hero and,
// beside its base, captured. Catches: an own-team touch of the dropped flag read as a pickup.
func TestTouchingYourOwnDroppedFlagReturnsIt(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapLijiangGarden, guidname.ModeCaptureTheFlag, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Capture the Flag data")
	}
	a := newBenchWith(t, game, nil)
	if a.m.modePlay.mode == nil || a.m.objects == nil {
		t.Fatal("no mode script or objects")
	}
	var ps []*Player
	var observer *clientview.Client
	for i := 0; i < 4; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i%2)
		if i == 0 {
			observer = viewOf(t, a, p)
		}
		a.spawn(p)
		a.pick(p, strikeHero)
		ps = append(ps, p)
	}
	for sec := 0; sec < 120 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	if got := modeStage(a); got != stageRound {
		t.Fatalf("stage %d after 120 s, want the match (%d)", got, stageRound)
	}
	a.run(2)
	own := flagOf(a, 0)
	if own == nil {
		t.Fatal("no team 0 flag")
	}
	ownAt, _, _ := own.Pose()
	// an enemy takes team 0's flag and dies 6 m from its base
	thief, keeper := firstAlive(a, ps, 1), firstAlive(a, ps, 0)
	if thief == nil || keeper == nil {
		t.Fatal("a team has no living hero")
	}
	away := [3]float64{ownAt[0] + 30, ownAt[1], ownAt[2]}
	thiefAt, keeperAt := ownAt, away
	a.onTick = func() {
		thief.mover.Relocate(thiefAt)
		keeper.mover.Relocate(keeperAt)
		for _, update := range a.m.RemoteMovements(ps[0]) {
			if update.Entity == own.Entity() {
				a.boxes[ps[0]].QueueEntities([]*world.EntityUpdate{update})
			}
		}
	}
	for sec := 0; sec < 5 && flagState(own) != guidname.IdentifierFlagCarried; sec++ {
		a.run(1)
	}
	if got := flagState(own); got != guidname.IdentifierFlagCarried {
		t.Fatalf("team 0's flag is in state %X after the enemy stood at it, want carried", got)
	}
	thiefAt = [3]float64{ownAt[0] + 6, ownAt[1], ownAt[2]}
	a.run(1)
	a.m.combat.Kill(thief, keeper)
	for sec := 0; sec < 3 && flagState(own) != flagDropped; sec++ {
		a.run(1)
	}
	if got := flagState(own); got != flagDropped {
		t.Fatalf("team 0's flag is in state %X after its carrier died, want dropped", got)
	}
	thiefAt = [3]float64{ownAt[0] + 60, ownAt[1], ownAt[2]} // the dead enemy is out of the way
	dropAt, _, _ := own.Pose()
	a.run(1)
	checkFlagPosition(t, observer, own, dropAt)
	keeperAt = dropAt
	var seen []uint64
	for range 5 * 60 {
		a.run(1.0 / 60)
		if s := flagState(own); len(seen) == 0 || seen[len(seen)-1] != s {
			seen = append(seen, s)
		}
	}
	for _, s := range seen {
		if s == guidname.IdentifierFlagCarried || s == flagCaptured {
			t.Fatalf("team 0's hero on his dropped flag took it (states %X), want it returned", seen)
		}
	}
	returned := false
	for _, s := range seen {
		returned = returned || s == flagReturning
	}
	if !returned {
		t.Errorf("team 0's hero on his dropped flag did not return it (states %X)", seen)
	}
	for sec := 0; sec < 10 && flagState(own) != flagAtBase; sec++ {
		a.run(1)
	}
	if got := flagState(own); got != flagAtBase {
		t.Fatalf("flag stayed in state %X, want back at base", got)
	}
	a.run(1)
	checkFlagPosition(t, observer, own, ownAt)
}

func checkFlagPosition(t *testing.T, view *clientview.Client, flag *mapobjs.Runner, want [3]float64) {
	t.Helper()
	entity := view.Entity(flag.Entity())
	if entity == nil || entity.Movement == nil {
		t.Fatalf("client received no flag movement")
	}
	for axis, got := range entity.Position {
		if math.Abs(got-want[axis]) > 0.05 {
			t.Fatalf("client flag position %v, want %v", entity.Position, want)
		}
	}
}
