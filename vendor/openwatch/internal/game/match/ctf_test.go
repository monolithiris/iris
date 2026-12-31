// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

const (
	flagGraph     = 0xCDE                         // the graph the flags run
	flagTeamVar   = 0x6F1                         // the team a flag belongs to
	flagStateVar  = 59                            // the flag's state: its identifier names it
	flagAtBase    = guidname.IdentifierFlagAtBase // the state names of the flag graph's states
	teamScoreVars = 4912                          // the mode's score variable of team 0; team 1's follows
)

// flagOf is the flag runner of a team.
func flagOf(a *bench, team int) *mapobjs.Runner {
	for _, r := range a.m.objects.Runners {
		in := r.Instance(flagGraph)
		if in == nil {
			continue
		}
		if v := in.FindVar(expr.InstanceScope, flagTeamVar, false); v != nil && v.Value() != nil && expr.Int(v.Value()) == team {
			return r
		}
	}
	return nil
}

// flagState is the identifier of the state a flag's graph is in.
func flagState(r *mapobjs.Runner) uint64 {
	for _, in := range r.Comp.Instances() {
		if v := in.FindVar(expr.InstanceScope, flagStateVar, false); v != nil {
			if id, ok := v.Value().(expr.Asset); ok {
				return id.GUID
			}
		}
	}
	return 0
}

// Capture the Flag: each flag stands at its own base (its graph teleports it to the place it read as its own), an enemy hero who
// touches it picks it up through the pickup aura the graph's tracker applies and the flag follows its carrier, and the carrier
// who brings it to the base of its own team's flag scores a point for the team and the flag returns to its base. After
// commit ecebf592 (ctf_test.go TestACapturedFlagScoresForTheCarriersTeam).
func TestACapturedFlagScoresForTheCarriersTeam(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapLijiangGarden, guidname.ModeCaptureTheFlag, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Capture the Flag data")
	}
	a := newBenchWith(t, game, serverOnly(nil)) // reads the flags and the score, not the frames
	if a.m.modePlay.mode == nil || a.m.objects == nil {
		t.Fatal("no mode script or objects")
	}
	var ps []*Player
	for i := 0; i < 4; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i%2)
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
	own, enemy := flagOf(a, 0), flagOf(a, 1)
	if own == nil || enemy == nil {
		t.Fatalf("flags of the two teams: %v %v", own != nil, enemy != nil)
	}
	ownAt, _, _ := own.Pose()
	enemyAt, _, _ := enemy.Pose()
	if ownAt == [3]float64{} || enemyAt == [3]float64{} {
		t.Fatalf("a flag stands at the origin: %v %v (it was teleported to a base it had not read)", ownAt, enemyAt)
	}
	if got := flagState(enemy); got != flagAtBase {
		t.Fatalf("the enemy flag is in state %X, want at its base", got)
	}
	carrier := firstAlive(a, ps, 0)
	if carrier == nil {
		t.Fatal("team 0 has no living hero")
	}
	// the carrier is held where the test wants it: the bench's client commands would take it back to its spawn
	stand := enemyAt
	a.onTick = func() { carrier.mover.Relocate(stand) }
	for sec := 0; sec < 5 && flagState(enemy) != guidname.IdentifierFlagCarried; sec++ {
		a.run(1)
	}
	if got := flagState(enemy); got != guidname.IdentifierFlagCarried {
		t.Fatalf("the enemy flag is in state %X after the hero stood at it, want carried", got)
	}
	stand = [3]float64{enemyAt[0] + 20, enemyAt[1], enemyAt[2]}
	a.run(1)
	if at, _, _ := enemy.Pose(); at == enemyAt {
		t.Errorf("the carried flag stayed at its base %v while its carrier stood at %v", at, stand)
	}
	score := func() int {
		if v := a.m.modePlay.mode.Comp.EntityVar(teamScoreVars, false); v != nil {
			return expr.Int(v.Value())
		}
		return 0
	}
	before := score()
	stand = ownAt
	for sec := 0; sec < 6 && flagState(enemy) == guidname.IdentifierFlagCarried; sec++ {
		a.run(1)
	}
	if got := score(); got != before+1 {
		t.Errorf("team 0's score %d -> %d after the carrier brought the flag home, want one more", before, got)
	}
	// the captured flag stays away for the graph's time (#384), then stands at its base again
	for sec := 0; sec < 20 && flagState(enemy) != flagAtBase; sec++ {
		a.run(1)
	}
	if got := flagState(enemy); got != flagAtBase {
		t.Errorf("the captured flag is in state %X, want back at its base", got)
	}
	if at, _, _ := enemy.Pose(); at != enemyAt {
		t.Errorf("the captured flag is at %v, want its base %v", at, enemyAt)
	}
}
