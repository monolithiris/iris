// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/runtime"
)

// p110_fx2 (live 1103, Boi; autotest runs 20261103-141923/-143749/-145000): Reinhardt's HUD showed 0/1600 shield health. His
// barrier graph 0x0095 (instance 4) waits 2 s after its begin (n19 -> n18 !#38 -> n17 Wait) and then begins the regeneration
// chase n16 on #586 (start #586, destination #587 * STUConfigVarGetRulesetHealthScalar()): at 1600 already, the server's chase arrives in the frame it
// began. The client predicts the same frame and records its write of #586; the record writer takes the
// old value from the instance's shadow table (+0x388), not from the variable, and that table is empty until a predicted write
// fills it. The confirmation's undo therefore
// left #586 with no value, and the confirmation (which carried only the Wait's end) never gave it again: desync rows
// k2i4s10v024A0004 predicted FF, then the re-run chase from 0. A confirmation must carry every variable the frames it confirms
// wrote, changed or not (runtime.WriteLog). Played as live: Soldier: 76 spawns, Reinhardt is picked on the same body.
func TestAConfirmationCarriesTheVariablesItsFramesWrote(t *testing.T) {
	t.Parallel()
	sc := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Soldier", guidname.HeroSoldier76, 0})
	sc.acked = map[*Player]int{}
	p := sc.order[0]
	sc.drive(1, actor{p, steady(input{})})
	sc.a.pick(p, chargeHero)
	seen := map[int]bool{}
	waitEnded, carried := false, false
	for i := 0; i < 62*4 && !waitEnded; i++ {
		sc.drive(0.016, actor{p, steady(input{})})
		bs := p.Script()
		if bs == nil {
			continue
		}
		inst := 0
		for id, info := range bs.Snapshot().Instances {
			if info.Graph == 0x95 {
				inst = id
			}
		}
		for _, r := range bs.Reports() {
			if seen[r.Number] || inst == 0 {
				continue
			}
			seen[r.Number] = true
			// the first owner frame carries the Wait's begin; the next frame to carry it carries its end, where n16 began
			if r.Number > 1 && r.Keys[driver.Key{Kind: driver.KindState, A: inst, B: 5}] {
				waitEnded = true
				carried = r.Keys[driver.Key{Kind: driver.KindVar, A: inst, B: 586}]
				t.Logf("frame %d (cmfd %d): the Wait's end; #586 carried %v", r.Last, r.CMFD, carried)
			}
		}
	}
	if !waitEnded {
		t.Fatal("Reinhardt's 0x0095 n17 Wait never ended in 4 s after the pick")
	}
	if !carried {
		t.Fatal("the confirmation of the frame whose chase n16 began and arrived does not carry #586: the client's undo leaves it with no value")
	}
	v, _ := p.Script().Snapshot().Vars.Get(driver.VarKey{4, 586})
	if v.Value == nil {
		t.Fatal("the server's #586 has no value")
	}
}

// Live 2026-11-07 (autotest 150 ms): Genji's first shot after a spawn. The client's prediction of the press was undone by a C = 1
// of an earlier frame; his clip #53 had never been changed by a packet, so its shadow table had no value for it and the re-run
// volley began with an empty clip, and started a reload. The values must reach the client as changes in the first owner frame
// (driver.TreeFrame), not in the full frame.
func TestTheFirstOwnerFrameGivesTheValues(t *testing.T) {
	t.Parallel()
	var genji uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Genji" {
			genji = h.GUID
		}
	}
	sc := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Alpha", genji, 0})
	sc.acked = map[*Player]int{}
	p := sc.order[0]
	sc.drive(0.5, actor{p, steady(input{})})
	bs := p.Script()
	inst := 0
	for id, info := range bs.Snapshot().Instances {
		if info.Graph == 0x304 {
			inst = id
		}
	}
	reports := bs.Reports()
	if inst == 0 || len(reports) == 0 {
		t.Fatalf("no Genji weapon graph (instance %d) or no owner frame (%d reports)", inst, len(reports))
	}
	if !reports[0].Keys[driver.Key{Kind: driver.KindVar, A: inst, B: 53}] {
		t.Fatal("the first owner frame does not carry the clip #53: the client's undo of its first shot leaves it with no value")
	}
}

// Live 2026-11-07 (autotest 150 ms): Reaper's Death Blossom puts a physics explosion at his feet plus random(-5, 5) every 12
// frames (0x44 n85/n86 -> #8/#10). The client predicts those writes with its own random draw, which no draw of the server's
// agrees with. 2c2ada41a left them out, but the client's confirmation undoes a predicted write to its shadow table's value (no
// value for a first write) and keeps no draw of its own (s108, TestADrawnVariableARunningStateReadsGoesWithTheServersDraw):
// the owner frames give the server's draw.
func TestADrawnVariableGoesWithTheServersDraw(t *testing.T) {
	t.Parallel()
	var reaper uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Reaper" {
			reaper = h.GUID
		}
	}
	sc := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Alpha", reaper, 0})
	p := sc.order[0]
	sc.drive(0.3, actor{p, steady(input{})})
	p.bodyScript.SetUltCharge(p.bodyScript.UltCost())
	sc.drive(0.1, actor{p, steady(input{buttons: btnUltimate})})
	sc.drive(1, actor{p, steady(input{})})
	bs := p.Script()
	for _, inst := range bs.Comp.Instances() {
		if inst.Graph == nil || inst.Graph.Index != 0x44 {
			continue
		}
		v := inst.FindVar(0, 8, false)
		if v == nil || v.Value() == nil {
			t.Fatal("Death Blossom never set #8: the test does not reach the explosion")
		}
		for _, id := range []int{8, 10} {
			if got, ok := bs.Snapshot().Vars.Get(driver.VarKey{inst.ID, id}); !ok || got.Value == nil {
				t.Fatalf("the owner frames leave #%d out: the client's undo leaves it with no value", id)
			}
		}
		return
	}
	t.Fatal("no Death Blossom graph 0x44")
}

// Live 2026-11-08 (play6, 97 rows): Ashe's reload 0x14FC n168 sets #8743 = floor(random(0, 3)), which the reload animation
// n136 (state 77) reads for its category while it runs. The client's confirmation undoes its predicted write to the shadow
// table's value, no value for
// the first write since the table was emptied, and only a packet value replaces it. Left out, #8743 was undone to no value at
// every reload (k2 i9 s39 v22270009 = x/FF) and the client's animation took another category than the server's. A drawn
// variable goes with the server's draw.
func TestADrawnVariableARunningStateReadsGoesWithTheServersDraw(t *testing.T) {
	t.Parallel()
	var ashe uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Ashe" {
			ashe = h.GUID
		}
	}
	sc := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Alpha", ashe, 0})
	p := sc.order[0]
	sc.drive(1, actor{p, steady(input{})})
	bs := p.Script()
	for i := 0; i < 40; i++ { // the clip's 12 shots: the reload begins at the empty clip
		sc.drive(0.05, actor{p, steady(input{buttons: btnPrimary})})
		sc.drive(0.25, actor{p, steady(input{})})
		for _, inst := range bs.Comp.Instances() {
			if inst.Graph == nil || inst.Graph.Index != 0x14FC {
				continue
			}
			v := inst.FindVar(0, 8743, false)
			if v == nil || v.Value() == nil || !v.Drawn {
				continue
			}
			got, ok := bs.Snapshot().Vars.Get(driver.VarKey{inst.ID, 8743})
			if !ok || got.Value == nil {
				t.Fatalf("the owner frames leave #8743 out (server %v): the client's undo leaves it with no value", v.Value())
			}
			return
		}
	}
	t.Fatal("Ashe's reload never drew #8743: the test does not reach n168")
}

// s108 (play6 14FC n163/n166, 61 rows): Ashe's one-shot volley (state 7) ends at its begin ms, as the client's does (arm
// : the finish timer param 2 at the start + shotTime(0); timer slot vt+0x90: param 2 runs the update
// and finishes at once, op 1, delay 0), and the chase n19 its end re-begins reaches #1769 = 0.5 500 ms
// later, so the switch n164 turns n163 and n166 on 31 frames after the shot. The client's later +32 is its catch-up after a
// chunk: the undo sets the clock back and the next command frame's update steps every window from there (
// stops at each window end), recording what begins in the re-run windows under the live command frame.
func TestAshesOneShotVolleyTurnsTheChaseSwitchOn31FramesLater(t *testing.T) {
	t.Parallel()
	var ashe uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Ashe" {
			ashe = h.GUID
		}
	}
	sc := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Alpha", ashe, 0})
	p := sc.order[0]
	sc.drive(1, actor{p, steady(input{})})
	bs := p.Script()
	var inst *runtime.Instance
	for _, in := range bs.Comp.Instances() {
		if in.Graph != nil && in.Graph.Index == 0x14FC {
			inst = in
		}
	}
	if inst == nil {
		t.Fatal("no Ashe weapon graph 0x14FC")
	}
	volley, chaseOn := inst.Graph.Node(15), inst.Graph.Node(163)
	shots := 0
	for i := 0; i < 3; i++ {
		sc.drive(0.05, actor{p, steady(input{buttons: btnPrimary})})
		shot := -1
		for k := 0; k < 80; k++ {
			if s := inst.MadeState(volley.State); shot < 0 && s != nil && s.Active {
				shot = s.Start / bs.Comp.FrameMS
			}
			if s := inst.MadeState(chaseOn.State); shot >= 0 && s != nil && s.Active && s.Start/bs.Comp.FrameMS > shot {
				if got := s.Start/bs.Comp.FrameMS - shot; got != 31 {
					t.Fatalf("shot %d: n163 on %d frames after the shot, want 31", i, got)
				}
				shots++
				break
			}
			sc.drive(0.016, actor{p, steady(input{})})
		}
		sc.drive(0.4, actor{p, steady(input{})})
	}
	if shots == 0 {
		t.Fatal("no shot turned n163 on")
	}
}

// Live 2026-11-18 (DVa_boost_matrix_underfire, 2 of 4 runs): D.Va's Defense Matrix ended for one frame on her client. The mech's
// values reached her client in plain frames before the hand-over; its turn-local makes each instance's shadow table new and
// empty, so its first predicted write of the charge #87 (0x2CC n104's begin at K) was undone to no value by the
// correction of K-1, which carried no #87, and the re-run chased from 0. Every correction after the hand-over carries the
// instance variables until a write of the server's gives them; once given, an unchanged one goes no more.
func TestTheCorrectionsAfterAHandOverCarryTheInstanceValues(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Alpha", dva, 0})
	s.acked = map[*Player]int{}
	a := s.order[0]
	for i := 0; i < 30 && a.driven() == nil; i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	if a.driven() == nil {
		t.Fatal("the controls never reached the mech")
	}
	bs := a.driven().script
	inst := 0
	for id, info := range bs.Snapshot().Instances {
		if info.Graph == 0x2CC {
			inst = id
		}
	}
	if inst == 0 {
		t.Fatal("no Defense Matrix graph 0x2CC on the mech")
	}
	charge := driver.Key{Kind: driver.KindVar, A: inst, B: 87}
	carries := func(hold input, seconds float64) (corrections, carried int) {
		seen := map[int]bool{}
		for _, r := range bs.Reports() {
			seen[r.Number] = true
		}
		s.drive(seconds, actor{a, steady(hold)})
		for _, r := range bs.Reports() {
			if !seen[r.Number] && len(r.Keys) > 0 {
				corrections++
				if r.Keys[charge] {
					carried++
				}
			}
		}
		return corrections, carried
	}
	s.drive(1, actor{a, steady(input{held: true})})
	// the Boosters make corrections (their own variables change) while the charge stays at 100
	if n, c := carries(input{held: true, buttons: btnShift}, 0.3); n == 0 || c != n {
		t.Fatalf("%d of %d corrections after the hand-over carry the unchanged charge #87: want every one", c, n)
	}
	carries(input{held: true, buttons: 0x02}, 0.1) // the matrix begins: the server's chase writes #87
	if n, c := carries(input{held: true, buttons: 0x02}, 0.3); n == 0 || c != 0 {
		t.Fatalf("%d of %d corrections carry the charge #87 after the server's write gave it: want none", c, n)
	}
}
