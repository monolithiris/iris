// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Round 28 (docs/RETRIBUTION.md): the arrival clips' root motion, the arrivals' hard ends, the stuck watch and the snipers'
// perches.

// Catches (P5, live round 27: "since bots get stuck the game can't progress, no ships spawn in"): the whole mission on the bench,
// a player going from each director's start to the next with every unit killed as it comes: the breach is placed and survived,
// every director of the route starts and ends in order, the gunships and boats bring their units, the rendezvous and the hold
// are done and the mission is won at the extraction dropship.
func TestARetributionsWholeRouteReachesTheExtraction(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	wholeRoute(t, a, p)
}

// wholeRoute plays the mission's route on the bench (TestARetributionsWholeRouteReachesTheExtraction).
func wholeRoute(t *testing.T, a *bench, p *Player) {
	lines := &linesLog{}
	a.m.deps.Log = lines
	a.runToPlay()
	sends := map[uint64]bool{} // round 29 (item 7): the dropship's fly-in 0xA1A, which 0x105C n77 sends as its phase begins (n116)
	a.m.mode.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if inst.Graph.Index == archives.ObjectiveGraph {
			sends[node.MessageID()] = true
		}
	}
	a.live(2, p)
	p.mover.Position = [3]float64{-91, 3.15, -100.5} // the breach's prompt
	a.live(2, p)
	for i := 0; i < 3; i++ {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
	seen := map[string]bool{}
	vehicles := map[uint64]map[uint32]bool{guidname.EntityGunship: {}, guidname.EntityBoat: {}} // the vehicles their graphs brought
	var order []string
	note := func(s string) {
		if !seen[s] {
			seen[s] = true
			order = append(order, s)
		}
	}
	fight := func(seconds float64, until func() bool) {
		for end := a.now + seconds; a.now < end && !until(); {
			a.combatHeal(p)
			a.live(0.25, p)
			for _, u := range madeFoes(a, p.team) {
				a.m.scriptHealth(u.ID, -1e6)
			}
			for e := range a.m.made.Each() {
				if made := vehicles[e.Definition]; made != nil {
					made[e.ID] = true
				}
			}
			a.stormKillUnits() // the made ones: the directors on their own graphs and the old-form spawn requests
			for _, d := range a.m.waves.directors {
				if len(d.hit) > 0 || d.done {
					note(fmt.Sprintf("%d starts", d.index))
				}
				if d.done {
					note(fmt.Sprintf("%d done", d.index))
				}
			}
			if ph := a.m.objectivePhase(a.m.waves); ph >= 0 {
				note(fmt.Sprintf("phase %d", ph))
			}
		}
	}
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	fight(30, func() bool { return a.m.objectivePhase(a.m.waves) == archives.PhaseArming })
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0)
	_, breachDone := routeStop(t, a.m, 618)
	fight(240, func() bool { return breachDone() && a.m.objectivePhase(a.m.waves) >= archives.PhaseRendezvous })
	for _, index := range []int{1422, 1105, 472, 1668, 1606, 461, 834} {
		start, done := routeStop(t, a.m, index)
		p.mover.Position = start.Centre
		fight(180, done)
		if !done() {
			t.Errorf("director %d did not end", index)
		}
	}
	p.mover.Position = archives.Rendezvous
	fight(30, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseHold })
	hold, _ := routeStop(t, a.m, 2195)
	p.mover.Position = hold.Centre
	fight(600, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseDropship })
	p.mover.Position = aboard
	fight(60, func() bool { return a.m.over() })
	a.live(3, p)
	t.Logf("route: %v", order)
	for _, l := range lines.lines {
		if strings.Contains(l, "director ") || strings.Contains(l, "comes at") || strings.Contains(l, "phase") ||
			strings.Contains(l, "stuck") || strings.Contains(l, "over") {
			t.Log(l)
		}
	}
	if gunships, boats := len(vehicles[guidname.EntityGunship]), len(vehicles[guidname.EntityBoat]); gunships == 0 || boats == 0 {
		t.Errorf("gunships %d, boats %d came", gunships, boats)
	}
	if !a.m.over() {
		t.Fatalf("the mission did not end at the extraction (phase %d)", a.m.objectivePhase(a.m.waves))
	}
	if team, named := a.m.wonBy(); !named || team != 0 {
		t.Fatal("the players did not win")
	}
	if !sends[guidname.MessageDropshipFlyIn] {
		t.Error("the dropship's fly-in 0xA1A was not sent")
	}
	if !sends[guidname.MessageDropshipLiftOff] {
		t.Error("the dropship's lift-off 0xA18 was not sent")
	}
	// the commander's line on 1105's end: its fight "Outro - All" broadcasts its #13783 override 0xA1D as its AIFight ends
	// (0x128A n0 -> n40), and 0x105C's entry n81 takes it into its voice n80 (0xA06)
	if lines.count("stimulus EE0000000000A06") == 0 {
		t.Error("0x105C's line 0xA06 on 1105's fight-end message 0xA1D was not said")
	}
}

// linesLog keeps the match's log lines.
type linesLog struct{ lines []string }

func (l *linesLog) Infof(format string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}
func (l *linesLog) Warnf(format string, args ...any) {
	l.lines = append(l.lines, "WARN "+fmt.Sprintf(format, args...))
}

func (l *linesLog) count(s string) int {
	n := 0
	for _, x := range l.lines {
		if strings.Contains(x, s) {
			n++
		}
	}
	return n
}
