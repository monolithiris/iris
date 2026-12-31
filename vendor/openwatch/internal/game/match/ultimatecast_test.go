// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
)

// Catches (the owner's run): a stall in a mission that no line ties to the ultimate cast just before it. Casting it (the charge
// #342 leaving the full cost, as the ultimate's graph spends it) writes one line with the caster, his hero and the living
// enemies the ultimate meets.
func TestAnUltimateCastIsLoggedWithTheLivingEnemies(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.pick(p, guidname.HeroCassidy)
	a.runToPlay()
	f := p.feet()
	for i := range 3 {
		if _, err := a.m.SpawnBot(p, guidname.HeroSoldier76, gamehost.BotOptions{Passive: true, Place: &gamehost.BotPlace{At: &[3]float64{f[0] + 6, f[1], f[2] + float64(i)}}}); err != nil {
			t.Fatal(err)
		}
	}
	lines := &linesLog{}
	a.m.deps.Log = lines
	a.live(1, p)
	if _, err := a.m.FillUltimate(p, 1); err != nil {
		t.Fatal(err)
	}
	a.live(0.1, p)
	p.bodyScript.Comp.Set(342, 0.0) // the ultimate's graph spends the charge (0x22F for Deadeye)
	a.live(0.1, p)
	want := "casts the ultimate (Cassidy): 3 living enemies"
	if lines.count(want) != 1 {
		var got []string
		for _, l := range lines.lines {
			if strings.Contains(l, "ultimate") {
				got = append(got, l)
			}
		}
		t.Fatalf("lines with %q: %d; the ultimate's lines %q", want, lines.count(want), got)
	}
}

// 13C0 n3 broadcasts 0x694. Body graph 1C7 n75 holds the ultimate gate while that source is active.
func TestPracticeRangeUltimateGateFollowsTheModeSource(t *testing.T) {
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) { d.Bots = &bots.Table{} })
	a.run(0.1)
	r := a.m.modePlay.mode
	if r == nil || r.Graph != 0x13C0 || !r.Raised(guidname.MessagePlaying) {
		t.Fatal("the Practice Range mode did not raise its playing signal")
	}
	state := r.Inst.State(3)
	if state == nil || !state.Active || state.Node.Pos != 3 {
		t.Fatal("13C0 state 3 is not sending the playing signal")
	}
	modeSource := runtime.SourceOf(state)

	spawn := func(id uint64, name string, team int) *Player {
		t.Helper()
		p := a.join(id, name, team)
		a.spawn(p)
		a.pick(p, guidname.HeroSoldier76)
		a.run(0.4)
		if p.bodyScript == nil || !p.handWrittenMode() || a.m.modeFromGraph() {
			t.Fatalf("%s needs a body and the hand-written Practice Range mode frame", name)
		}
		return p
	}
	checkSources := func(p *Player, want ...runtime.SourceKey) {
		t.Helper()
		comp := p.bodyScript.Comp
		listener := comp.Running(0x1C7)
		if listener == nil {
			t.Fatal("the body lacks the 1C7 mode listener")
		}
		held := comp.HeldFor(listener, listener.Graph.Node(75))
		if len(held) != len(want) {
			t.Errorf("%s holds playing sources %v, want %v", p.name, held, want)
			return
		}
		for i, d := range held {
			if d.From != want[i] {
				t.Errorf("%s playing source %v, want %v", p.name, d.From, want[i])
			}
		}
	}

	first := spawn(1, "first", 0)
	checkSources(first, modeSource)
	state.End(false)
	if r.Raised(guidname.MessagePlaying) {
		t.Fatal("the playing signal stayed up after 13C0 state 3 ended")
	}
	checkSources(first)
	a.run(0.1)
	charge := ultCharge(first.bodyScript)
	a.run(1.2)
	if got := ultCharge(first.bodyScript); got != charge {
		t.Errorf("charge rose from %v to %v while the playing signal was down", charge, got)
	}

	state.Begin(0)
	if !r.Raised(guidname.MessagePlaying) {
		t.Fatal("13C0 state 3 did not raise the playing signal again")
	}
	checkSources(first, modeSource)
	late := spawn(2, "late", 1)
	checkSources(late, modeSource)
	a.run(1.2)
	if got := ultCharge(first.bodyScript); got <= charge {
		t.Errorf("charge stayed at %v after the playing signal came back", got)
	}
	if got := ultCharge(late.bodyScript); got <= 0 {
		t.Errorf("the late body's charge stayed at %v with the playing signal up", got)
	}

	if a.m.inMode("test", func() { panic("test mode graph fault") }) {
		t.Fatal("the mode runner survived a graph fault")
	}
	checkSources(first, runtime.SourceKey{})
	checkSources(late, runtime.SourceKey{})
}
