// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

const (
	ctfSuddenDeathVar = 7899 // mode graph 0xCE8: set by n199 when a timed-out round is tied (n184), read by n149/n192/n231/n246
	ctfTargetVar      = 8524 // the score a team must reach to win the round: tied score + 1 in sudden death (n207)
	stageMatchOver    = 5
)

// Capture the Flag's sudden death has no clock end: when a round's time is out with the scores tied (0xCE8 n184), the graph sets
// #7899 and starts another round whose 30 s timer (n149: #7899 ? 30 : #9265) is only the flags' sudden-death countdown (flag
// graph 0xCDE s171 runs while #7899 && timer > 0). n192 skips the timer-zero end (s68, #1303 == 0 -> n203) when #7899 is set and
// sets the target to the tied score + 1 (n207) instead, so the round, and the match (n184 false -> n185 stage 5), ends only on a
// capture (n4/n5: a team's score >= #8524). A match-to-end run must carry a flag: shortening the timer never ends it.
func TestCaptureTheFlagSuddenDeathEndsOnlyOnACapture(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapLijiangGarden, guidname.ModeCaptureTheFlag, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Capture the Flag data")
	}
	a := newBenchWith(t, game, nil)
	var ps []*Player
	for i := 0; i < 2; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i%2)
		a.spawn(p)
		a.pick(p, strikeHero)
		ps = append(ps, p)
	}
	mode := a.m.modePlay.mode
	if mode == nil || a.m.objects == nil {
		t.Fatal("no mode script or objects")
	}
	entity := func(id int) int {
		if v := mode.Comp.EntityVar(id, false); v != nil && v.Value() != nil {
			return expr.Int(v.Value())
		}
		return 0
	}
	// the clock is shortened (as the test command does) until the tied round times out into sudden death
	for sec := 0; sec < 120 && !(entity(ctfSuddenDeathVar) != 0 && modeStage(a) == stageRound); sec++ {
		if _, ok := mode.Seconds(); ok && sec%2 == 0 {
			mode.SetSeconds(1)
		}
		a.run(1)
	}
	if entity(ctfSuddenDeathVar) == 0 || modeStage(a) != stageRound {
		t.Fatalf("no sudden-death round after 120 s of shortened phases (stage %d, #7899 %d)", modeStage(a), entity(ctfSuddenDeathVar))
	}
	if v := mode.Inst.FindVar(expr.InstanceScope, ctfTargetVar, false); v == nil || v.Value() == nil || expr.Int(v.Value()) != entity(teamScoreVars)+1 {
		got := -1
		if v != nil && v.Value() != nil {
			got = expr.Int(v.Value())
		}
		t.Errorf("the sudden-death target is %d, want the tied score + 1 (%d)", got, entity(teamScoreVars)+1)
	}
	for sec := 0; sec < 45; sec++ {
		a.run(1)
	}
	if s, _ := mode.Seconds(); s != 0 || modeStage(a) != stageRound {
		t.Fatalf("15 s after the sudden-death timer: timer %.1f, stage %d; want 0 and still the round (%d)", s, modeStage(a), stageRound)
	}
	own, enemy := flagOf(a, 0), flagOf(a, 1)
	if own == nil || enemy == nil {
		t.Fatalf("flags of the two teams: %v %v", own != nil, enemy != nil)
	}
	ownAt, _, _ := own.Pose()
	enemyAt, _, _ := enemy.Pose()
	carrier := firstAlive(a, ps, 0)
	if carrier == nil {
		// the round's reset 0x669 clears the controller's hero and ends its StateHero (0xC90 n27 -> n72), and the graph opens the
		// hero select again for a pick (n66 -> n65, 0x738; nodes/spawn.go heroState): the player picks again, as the stock client does
		t.Logf("no living hero in sudden death: picking again (bodies %v %v)", ps[0].hasBody, ps[1].hasBody)
		for _, p := range ps {
			a.pick(p, strikeHero)
		}
		a.run(3)
		carrier = firstAlive(a, ps, 0)
		t.Logf("after the pick: bodies %v %v", ps[0].hasBody, ps[1].hasBody)
	}
	if carrier == nil {
		t.Fatal("team 0 has no living hero")
	}
	stand := enemyAt
	a.onTick = func() { carrier.mover.Relocate(stand) }
	for sec := 0; sec < 5 && flagState(enemy) != guidname.IdentifierFlagCarried; sec++ {
		a.run(1)
	}
	if got := flagState(enemy); got != guidname.IdentifierFlagCarried {
		t.Fatalf("the enemy flag is in state %X after the hero stood at it in sudden death, want carried", got)
	}
	stand = ownAt
	for sec := 0; sec < 10 && modeStage(a) != stageMatchOver; sec++ {
		a.run(1)
	}
	if got := modeStage(a); got != stageMatchOver {
		// the flag's carried state scores at its capture zone (0xCDE n22: dist(owner, #8583) < 2.5 -> n24), which the flag moved to
		// the sudden-death base (#8549) by TeleportTo on that map entity (n287/n359): a zone left at its first base never scored
		t.Fatalf("stage %d after the sudden-death capture (score %d:%d), want the match over (%d)", got, entity(teamScoreVars), entity(teamScoreVars+1), stageMatchOver)
	}
}
