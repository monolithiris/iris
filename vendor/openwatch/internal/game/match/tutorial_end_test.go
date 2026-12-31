// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"io"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/logx"
)

// From main (modeend_test.go): the lobby records the tutorial as done for a player who leaves a tutorial match its mode graph
// has ended, and only then.
func TestOnlyATutorialItsModeGraphEndedIsADoneTutorial(t *testing.T) {
	t.Parallel()
	const assault uint64 = guidname.ModeAssault
	for _, c := range []struct {
		mode       uint64
		over, want bool
	}{{guidname.ModeTutorial, false, false}, {guidname.ModeTutorial, true, true}, {assault, true, false}} {
		m := &Match{maps: catalogMap{ModeGUID: c.mode}}
		if c.over {
			m.overAt.Set(1)
		}
		if got := m.TutorialDone(); got != c.want {
			t.Errorf("mode %X, over %v: done %v, want %v", c.mode&0xFFFF, c.over, got, c.want)
		}
	}
}

// From main (modeend_test.go): the tutorial ends as retail's does. Its last node (0xB59 n1, STUStatescriptActionEndMatch) comes after its own
// "COMPLETE!" screen and fade, and its player goes straight back to the menu with no result time. Here STUStatescriptActionEndMatch is the
// end sequence's last node (nodes.MatchEnder.SequenceOver), which ends the match and finishes it in the same call, so the
// tutorial is finished and done the tick of that node. Another mode's match that is over stays up until its own end sequence
// reaches that node.
func TestTheTutorialsEndSendsItsPlayerHomeAtOnce(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 1)
	if a.m.Finished() || a.m.TutorialDone() {
		t.Fatal("the tutorial is finished before its end")
	}
	modeEnder{a.m}.SequenceOver() // what the last node, STUStatescriptActionEndMatch, does
	a.run(0.02)
	if !a.m.Finished() || !a.m.TutorialDone() {
		t.Fatalf("finished %v, done %v the tick after the tutorial's end: its player waits for nothing", a.m.Finished(), a.m.TutorialDone())
	}
	other := &Match{maps: catalogMap{ModeGUID: guidname.ModeAssault}}
	other.overAt.Set(0) // its graph's game over, as GameOver notes it
	if other.Finished() || other.TutorialDone() {
		t.Fatalf("another mode's match is finished %v, done %v at its game over, before its end sequence", other.Finished(), other.TutorialDone())
	}
}

// User decision 2026-11-03: finishing the Tutorial marks it done and gives nothing else. Its graph ends it at 0xB59 n0
// (STUStatescriptActionEndMatch) with no game over and no match record (endByRules): its player gets no post-game cards (25800), no summary
// (25801/25802), and the lobby gets one result for him that says the Tutorial is done, with no outcome for experience
// (gamehost.Result.Tutorial). Catches: the end as a draw, +1680 experience, a recorded match and the cards (live 2026-11-03).
func TestTheTutorialsEndGivesItsPlayerTheTutorialDoneAndNoMatchResult(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 1)
	modeEnder{a.m}.SequenceOver() // the last node, 0xB59 n0
	a.run(0.02)
	for _, m := range a.boxes[p].sent {
		switch m.id {
		case messages.PostGameCardsID, messages.MatchSummaryID, messages.HeroSummaryID:
			t.Errorf("the Tutorial's player was sent %d at its end", m.id)
		}
	}
	results := a.m.Results()
	if len(results) != 1 || !results[0].Tutorial || results[0].Account != p.account {
		t.Fatalf("the results at the Tutorial's end: %+v, want one Tutorial result for account %d", results, p.account)
	}
}

// A mode graph that ends its match with no winner and no record has no result; one that gave its record before its end (the
// free-for-all graph 0xF73 pos 68, with no game over) has one, as a game over with a winner has.
func TestAMatchWithoutAWinnerOrARecordHasNoResult(t *testing.T) {
	t.Parallel()
	const deathmatch uint64 = guidname.ModeLucioball
	for _, c := range []struct {
		recorded, gameOver bool
		want               int
	}{{false, false, 0}, {true, false, 1}, {false, true, 1}} {
		m := &Match{maps: catalogMap{ModeGUID: deathmatch}, deps: &Deps{Log: logx.New(io.Discard)}}
		m.players = []*Player{{identity: identity{account: 7, name: "A"}}}
		if c.recorded {
			modeEnder{m}.MatchRecord(nil)
		}
		if c.gameOver {
			m.winner.Set(1)
		}
		m.endByRules(10)
		if got := m.Results(); len(got) != c.want || len(got) == 1 && got[0].Tutorial {
			t.Errorf("recorded %v, game over %v: results %+v, want %d match result", c.recorded, c.gameOver, got, c.want)
		}
	}
}

// The test command mode-var jumps the Tutorial to a step (gamehost.ModeVar; autotest tutorialstep): its step variable 0x1721
// (TutorialCurrentPhase), which each step graph's root switch reads (0xB55 n0 ... 0xB59 n1), written as a SetVar writes it, puts
// the last step's states up at the next tick, so a test run reaches the end without playing steps 1-4.
func TestTheModeVarCommandJumpsTheTutorialToItsLastStep(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 2)
	if a.phase() != 1 {
		t.Fatalf("the tutorial is at step %d, want 1", a.phase())
	}
	got, err := a.m.SetModeVar(p, tutorialPhaseVar, 5)
	if err != nil || got.Now != 5 {
		t.Fatalf("mode-var: %+v, %v", got, err)
	}
	a.play(p, 0, 1)
	if a.phase() != 5 || len(a.stepStates(0x0B59)) < 2 {
		t.Fatalf("after the jump: step %d, 0xB59 %v", a.phase(), a.stepStates(0x0B59))
	}
}
