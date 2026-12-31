// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// matrixAbilityRun plays one acceptance-matrix row on the practice floor: the buttons held for hold ticks (forward held
// too when walk), then idle; it returns the ticks the ability ran, whether it ended after it began, and whether its
// cooldown started.
func matrixAbilityRun(t *testing.T, hero string, bitsDown, button, hold int, walk bool) (ran int, ended, cooled bool) {
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	var guid uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == hero {
			guid = h.GUID
		}
	}
	if guid == 0 {
		t.Fatalf("no hero %s", hero)
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(3, nil)
	type track struct {
		ran        int
		was, ended bool
		cooled     bool
		before     int
	}
	seen := map[string]*track{}
	for i := 0; i < 60+hold+420; i++ {
		in := input{pitch: -4000}
		if i >= 60 && i < 60+hold {
			in.buttons = bitsDown
		}
		if walk && i < 60+hold {
			in.forward = 127 // full forward throttle (GetThrottle y = byte/127) from before the press to its end
		}
		drive(0.016, &in)
		for _, inst := range p.bodyScript.Comp.Instances() {
			for _, st := range inst.States() {
				a, ok := st.H.(*nodes.Ability)
				if !ok || a.StartButton() != button {
					continue
				}
				key := fmt.Sprintf("%X n%d", inst.Graph.Index, st.Node.Pos)
				tr := seen[key]
				if tr == nil {
					tr = &track{}
					seen[key] = tr
				}
				now := st.Active && a.Flags&nodes.AbilityRunning != 0
				if now {
					tr.ran++
					if i < 60 {
						tr.before++
					}
				}
				if tr.was && !now {
					tr.ended = true
				}
				tr.was = now
				tr.cooled = tr.cooled || (st.Active && expr.Float(a.Payload()["cur"]) > 0)
			}
		}
	}
	for key, tr := range seen {
		t.Logf("%s button %d: ability %s ran %d ticks (%d before the press), ended %v, cooled %v", hero, button, key, tr.ran, tr.before, tr.ended, tr.cooled)
		ran += tr.ran
		ended = ended || tr.ended
		cooled = cooled || tr.cooled
	}
	return ran, ended, cooled
}

// Catches: an ability whose end the server decides otherwise than the client. The stock Ability ends
// its run only by: its keep check failing (a press of the stop button m_stopButton, letting go of the hold button
// m_holdButton, the continue condition m_continueCondition false, the owner dead, the stack variable's continuing priority m_stackPriorityForContinuing
// lost), its stack entry losing the top (stacked m_stackPriorityToSet), event 3 of its handler (queued at 0 ms
// only by the StopAbility action STUStatescriptActionStopAbility), its stop plug m_stopAbility, or the state ending. The update
// has no timer of its own and the mirror carries only the cooldown (+0x268/+0x26c/+0x260), never the run flags
// (+0x270). So a bare Ability (Tracer 0x24 n90 Blink, Reinhardt 0x95 n136 Barrier Field, Soldier 0x254 n65 Helix: none of
// these) runs on for as long as its state is on, on the client too; Helix's cooldown comes from the graph's write of
// var 61, not from an end. Genji's Swift Strike 0x1DB n3 and Deflect 0x3A3 n3 (stacked on var 33) and Mercy's Guardian
// Angel 0x6E n46 (continue condition: wouldStackToTop) end. Sprint (Soldier 0x255 n4) starts only while RunningForward
// (var 2333 from GetThrottle y > 0.5) holds: standing still it must not begin, walking forward it must.
func TestTheMatrixPilotAbilitiesBeginEndAndCool(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		hero                     string
		bitsDown, button         int
		hold                     int
		walk, wantBegin, wantEnd bool
		wantCool                 bool
	}{
		{"Tracer", 0x08, 35, 6, false, true, false, false},
		{"Reinhardt", 0x02, 29, 120, false, true, false, false},
		{"Soldier: 76", 0x02, 29, 120, false, true, false, true},
		{"Soldier: 76", 0x08, 35, 6, false, false, false, false},
		{"Soldier: 76", 0x08, 35, 6, true, true, true, false},
		{"Genji", 0x08, 35, 6, true, true, true, true},
		{"Genji", 0x10, 36, 6, true, true, true, true},
		{"Mercy", 0x08, 35, 6, true, true, true, false},
	} {
		ran, ended, cooled := matrixAbilityRun(t, c.hero, c.bitsDown, c.button, c.hold, c.walk)
		t.Logf("%s button %d hold %d walk %v: ran %d ticks, ended %v, cooldown %v", c.hero, c.button, c.hold, c.walk, ran, ended, cooled)
		if began := ran > 0; began != c.wantBegin || ended != c.wantEnd || cooled != c.wantCool {
			t.Errorf("%s button %d walk %v: began %v ended %v cooled %v, want %v %v %v", c.hero, c.button, c.walk, began, ended,
				cooled, c.wantBegin, c.wantEnd, c.wantCool)
		}
	}
}
