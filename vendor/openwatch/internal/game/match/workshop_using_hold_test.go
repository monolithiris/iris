// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/workshop"
)

// usingAbilityScript is U-0162's rule (a player who deals damage while Is Using Ability 2 stuns the victim) with counters:
// Hits counts Doomfist's hits, SlamHits the ones the rule's condition let through.
const usingAbilityScript = `variables
{
	global:
		0: Hits
		1: SlamHits
}

rule("hits")
{
	event
	{
		Player Dealt Damage;
		All;
		All;
	}

	conditions
	{
		Hero Of(Event Player) == Hero(Doomfist);
	}

	actions
	{
		Global.Hits += 1;
	}
}

rule("slam stuns")
{
	event
	{
		Player Dealt Damage;
		All;
		All;
	}

	conditions
	{
		Hero Of(Event Player) == Hero(Doomfist);
		Is Using Ability 2(Event Player) == True;
	}

	actions
	{
		Set Status(Victim, Null, Stunned, 3);
		Global.SlamHits += 1;
	}
}`

// usingAbilityExecutor compiles usingAbilityScript for one scene (an Executor keeps its match's state, so none is shared).
func usingAbilityExecutor(t *testing.T, deps *Deps) (*workshop.Executor, *workshop.Names) {
	t.Helper()
	s, err := workshop.ParseText(usingAbilityScript)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil || len(cov.NotBound) != 0 {
		t.Fatalf("compile: %v %v", err, cov.NotBound)
	}
	return x, names
}

const (
	noOther = iota
	allyOther
	enemyOther
)

// holdKeyedScene is a practice scene (one floor) with usingAbilityScript running and player A (team 0) as hero; other adds a
// Soldier: 76 of A's team (allyOther) or of the other team (enemyOther), placed by the test.
func holdKeyedScene(t *testing.T, hero uint64, other int) (*scene, *Player, *Player) {
	t.Helper()
	deps := testDeps(t)
	x, names := usingAbilityExecutor(t, deps)
	sizes := [2]int{1, 0}
	switch other {
	case allyOther:
		sizes[0] = 2
	case enemyOther:
		sizes[1] = 1
	}
	game := practice(sizes)
	library := floorLibrary(t, game)
	sc := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	sc.a.m.RunWorkshop(x, names)
	p := sc.a.join(1, "A", 0)
	sc.order = append(sc.order, p)
	sc.a.spawn(p)
	var q *Player
	if other != noOther {
		q = sc.a.join(2, "Other", other-1)
		sc.order = append(sc.order, q)
		sc.a.spawn(q)
		sc.a.pick(q, heroGUID(t, deps, "Soldier: 76"))
	}
	sc.a.pick(p, hero)
	return sc, p, q
}

// Catches: Is Using Ability 2 never true for Doomfist's Seismic Slam (U-0162). Its Ability 0x0B27 n0 has the hold button 36
// (Ability 2) and no start button, and the match matched the start button only. The Workshop's ability-for-a-button rule
// takes the hold button too: while the slam runs, Is Using Ability 2 must read true, and false again once it has
// landed (a value true at all times would pass a count alone).
func TestWorkshopIsUsingAbility2WhileDoomfistsSeismicSlamRuns(t *testing.T) {
	t.Parallel()
	s, p, _ := holdKeyedScene(t, guidname.HeroDoomfist, noOther)
	drive := ackedDrive(s, p)
	drive(1, nil)
	st := workshopState{s.a.m}
	if st.UsingAbility(p.entity, 2) {
		t.Fatal("Doomfist uses Ability 2 before pressing it")
	}
	using, first, last := 0, -1, -1
	const ticks = 180 // ~3 s, Ability 2 (bit 0x10 -> logical 36) held the first 20 ticks
	for i := range ticks {
		in := input{}
		if i < 20 {
			in.buttons = 0x10
		}
		drive(0.016, &in)
		if st.UsingAbility(p.entity, 2) {
			using++
			if first < 0 {
				first = i
			}
			last = i
		}
		if st.UsingAbility(p.entity, 1) || st.UsingAbility(p.entity, 3) {
			t.Fatalf("tick %d: Is Using Ability 1/3 read true during Seismic Slam", i)
		}
	}
	t.Logf("using ability 2 for %d of %d ticks (ticks %d..%d)", using, ticks, first, last)
	if using < 5 {
		t.Errorf("Is Using Ability 2 read true for %d of %d ticks of Seismic Slam, want it while the slam runs", using, ticks)
	}
	if last >= ticks-30 || last-first+1 != using {
		t.Errorf("Is Using Ability 2 true on ticks %d..%d (%d of them) of %d: want one run that ends after the slam lands", first, last, using, ticks)
	}
}

// Guards Is Using Ability 1 for Mercy's Guardian Angel, the other hold-keyed slot ability of the census (Ability 0x006E n41: hold
// button 35, no start button; 0x2EF8 n55 is the same in Mercy's other flight graph). The graph's start-keyed Ability n46 (start
// button 35) runs beside it, so the value read true before the hold button counted too (this test passes without the hold
// match; it guards that the match does not lose it). Mercy presses Shift aimed at an ally 10 m ahead and flies to him; the value
// is false before the press, true while she flies and false again after the flight.
func TestWorkshopIsUsingAbility1WhileMercysGuardianAngelFlies(t *testing.T) {
	t.Parallel()
	s, p, q := holdKeyedScene(t, guidname.HeroMercy, allyOther)
	drive := ackedDrive(s, p)
	drive(1, nil)
	mv := p.mover
	q.mover.Relocate([3]float64{mv.Position[0], mv.Position[1], mv.Position[2] + 10})
	drive(0.1, nil)
	st := workshopState{s.a.m}
	if st.UsingAbility(p.entity, 1) {
		t.Fatal("Mercy uses Ability 1 before pressing it")
	}
	start := mv.Position
	using, first, last := 0, -1, -1
	const ticks = 180
	for i := range ticks {
		in := input{}
		if i < 2 {
			in.buttons = 0x08 // Ability 1 (Shift)
		}
		drive(0.016, &in)
		if st.UsingAbility(p.entity, 1) {
			using++
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	moved := math.Abs(mv.Position[2] - start[2])
	t.Logf("using ability 1 for %d of %d ticks (ticks %d..%d), flew %.2f m", using, ticks, first, last, moved)
	if moved < 3 {
		t.Fatalf("Mercy flew %.2f m: Guardian Angel did not run, so the test proves nothing", moved)
	}
	if using < 5 {
		t.Errorf("Is Using Ability 1 read true for %d of %d ticks of Guardian Angel, want it while she flies", using, ticks)
	}
	if last >= ticks-30 || last-first+1 != using {
		t.Errorf("Is Using Ability 1 true on ticks %d..%d (%d of them) of %d: want one run that ends after the flight", first, last, using, ticks)
	}
}

// Catches: U-0162's rule path untested (the value was read directly). A hit of Doomfist's Seismic Slam on an enemy player 10 m
// ahead passes the rule's condition Is Using Ability 2(Event Player) (SlamHits counts it); a Hand Cannon hit afterwards does not.
func TestWorkshopSlamStunRuleFiresOnSeismicSlamHitsOnly(t *testing.T) {
	t.Parallel()
	s, p, q := holdKeyedScene(t, guidname.HeroDoomfist, enemyOther)
	drive := ackedDrive(s, p)
	drive(1, nil)
	mv := p.mover
	q.mover.Relocate([3]float64{mv.Position[0] + 10, mv.Position[1], mv.Position[2]})
	yaw := wayYaw(1, 0)
	drive(0.3, &input{yaw: yaw})
	g := s.a.m.WorkshopGlobals()
	get := func(i int) float64 { return expr.Float(g.EntityVar(g.Entity, int(expr.EntityVarKey(i)))) }
	for i := range 120 { // the slam (Ability 2, bit 0x10) pressed ticks 1..3, as slamOnce does
		in := &input{yaw: yaw}
		if i >= 1 && i < 4 {
			in.buttons = 0x10
		}
		drive(0.016, in)
	}
	hits, slam := get(0), get(1)
	t.Logf("after the slam: hits %v, slam hits %v", hits, slam)
	if hits == 0 {
		t.Fatal("Seismic Slam hit nothing: the test proves nothing")
	}
	if slam == 0 {
		t.Errorf("Seismic Slam hit %v times and the rule's Is Using Ability 2 passed none of them", hits)
	}
	// the Hand Cannon (Primary Fire, bit 0x1) at the enemy 6 m ahead of where Doomfist landed, once the stun has passed
	q.mover.Relocate([3]float64{mv.Position[0] + 6, mv.Position[1], mv.Position[2]})
	drive(4, &input{yaw: yaw})
	for range 30 {
		drive(0.016, &input{yaw: yaw, buttons: 0x01})
	}
	drive(0.5, &input{yaw: yaw})
	hits2, slam2 := get(0), get(1)
	t.Logf("after the cannon: hits %v, slam hits %v", hits2, slam2)
	if hits2 == hits {
		t.Fatal("the Hand Cannon hit nothing: the negative half proves nothing")
	}
	if slam2 != slam {
		t.Errorf("Hand Cannon hits counted as slam hits (%v -> %v)", slam, slam2)
	}
}

// Catches: Ability Cooldown(Event Player, Button(Ability 2)) answering 0 for Doomfist after his Seismic Slam. Set Ability
// Cooldown finds the Ability by (hold or start button), so the value must read the same Ability: the slam's own
// cooldown, running after the slam.
func TestWorkshopAbilityCooldownReadsDoomfistsSeismicSlam(t *testing.T) {
	t.Parallel()
	s, p, _ := holdKeyedScene(t, guidname.HeroDoomfist, noOther)
	drive := ackedDrive(s, p)
	drive(1, nil)
	var member uint64
	for id, logical := range s.a.m.workshop.buttons {
		if logical == 36 {
			member = id
		}
	}
	if member == 0 {
		t.Fatal("no Button member maps to logical button 36 (Ability 2)")
	}
	st := workshopState{s.a.m}
	for i := range 90 { // Ability 2 held the first 20 ticks, then the slam lands
		in := input{}
		if i < 20 {
			in.buttons = 0x10
		}
		drive(0.016, &in)
	}
	cd := st.AbilityCooldown(p.entity, member)
	t.Logf("Ability Cooldown(Ability 2) %.2f s after the slam", cd)
	if cd <= 0 {
		t.Errorf("Ability Cooldown(Ability 2) = %v after Seismic Slam, want the slam's cooldown running", cd)
	}
}

// Census of the reach (every hero): an idle hero reads Is Using Ability 1, 2 and Ultimate false, and Ability Cooldown(slot)
// reads the Ability Set Ability Cooldown writes (the first active Ability whose hold or start button is the slot's button,
// ). It logs every hero whose answer moved from the start-button-only rule, with the Abilities that moved it.
func TestWorkshopUsingAbilityCensusEveryIdleHero(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	heroes := deps.Heroes.All()
	if len(heroes) < 20 {
		t.Fatalf("%d heroes in the data, want the whole roster", len(heroes))
	}
	for _, h := range heroes {
		t.Run(strings.ReplaceAll(h.Name, " ", "_"), func(t *testing.T) {
			t.Parallel()
			s, p, _ := holdKeyedScene(t, h.GUID, noOther)
			drive := ackedDrive(s, p)
			drive(2, nil)
			if !p.hasBody || p.bodyScript == nil {
				t.Fatalf("%s has no body after 2 s", h.Name)
			}
			st := workshopState{s.a.m}
			member := map[int]uint64{}
			for id, logical := range s.a.m.workshop.buttons {
				member[logical] = id
			}
			for slot := 1; slot <= 3; slot++ {
				want := s.a.m.workshop.slots[slot]
				if st.UsingAbility(p.entity, slot) {
					t.Errorf("%s idle reads Is Using Ability slot %d true", h.Name, slot)
				}
				var oldCD, newCD *nodes.Ability
				var holdOnly []string
				for _, inst := range p.bodyScript.Comp.Instances() {
					for _, sx := range inst.States() {
						a, ok := sx.H.(*nodes.Ability)
						if !ok || !sx.Active {
							continue
						}
						if oldCD == nil && a.StartButton() == want {
							oldCD = a
						}
						if newCD == nil && a.OnButton(want) {
							newCD = a
						}
						if a.OnButton(want) && a.StartButton() != want {
							holdOnly = append(holdOnly, fmt.Sprintf("%#x n%d running=%v", inst.Graph.Index, sx.Node.Pos, a.Flags&nodes.AbilityRunning != 0))
						}
					}
				}
				if len(holdOnly) > 0 || oldCD != newCD {
					t.Logf("%s slot %d (button %d): hold-keyed actives %v; cooldown Ability moved %v", h.Name, slot, want, holdOnly, oldCD != newCD)
				}
				if id := member[want]; id != 0 {
					// the expected Ability from the data alone, not through OnButton: the first active Ability whose
					// m_holdButton (a constant in every graph, TestWorkshopHoldKeyedSlotAbilitiesInTheData) or start button
					// is the slot's button. Its cooldown variable is written first (2 s plus the slot, so each slot's
					// value is its own), so an Ability Cooldown that reads another Ability reads another value.
					var byData *nodes.Ability
					var byDataVar expr.VarRef
					var byDataInst *runtime.Instance
					for _, inst := range p.bodyScript.Comp.Instances() {
						for _, sx := range inst.States() {
							a, ok := sx.H.(*nodes.Ability)
							if !ok || !sx.Active || byData != nil {
								continue
							}
							hold := 0
							if v, ok := expr.Constant(sx.Node.Fields["m_holdButton"]); ok {
								hold = expr.Int(v)
							}
							if hold == want || a.StartButton() == want {
								byData, byDataInst = a, inst
								byDataVar, _ = expr.Lvalue(sx.Field("m_out_CooldownVar"))
							}
						}
					}
					if (byData == nil) != (newCD == nil) {
						t.Errorf("%s slot %d: the data's Ability %v, cooldown lookup's %v", h.Name, slot, byData != nil, newCD != nil)
					}
					exp := 0.0
					if byData != nil && byDataVar.ID != 0 {
						byDataInst.WriteQueued(byDataVar, true, expr.F32(float64(2+slot)))
						drive(0.016, nil)
						if exp = byData.CooldownLeft(); exp <= 0 {
							t.Errorf("%s slot %d: the data's Ability has no cooldown after its variable was set to %d s", h.Name, slot, 2+slot)
						}
					}
					if got := st.AbilityCooldown(p.entity, id); got != exp {
						t.Errorf("%s slot %d: Ability Cooldown %v, want %v (the Ability the lookup finds)", h.Name, slot, got, exp)
					}
				}
			}
		})
	}
}

// Census of the reach in the data: every Ability (STUStatescriptStateAbility) of every graph whose hold button is a Workshop
// slot's button (35, 36, 37) and whose start button is not. These are the Abilities the hold match adds to Is Using Ability and
// Ability Cooldown (with the start button alone they never matched); a new one in the data fails here so that its hero gets a
// look. Buttons that are not constants are listed in the log, not matched.
func TestWorkshopHoldKeyedSlotAbilitiesInTheData(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	want := map[string]bool{"0xb27 n0 hold 36": true, "0x6e n41 hold 35": true, "0x2ef8 n55 hold 35": true}
	got := map[string]bool{}
	abilities, dynamic := 0, 0
	for _, index := range deps.Graphs.Indexes() {
		g := deps.Graphs.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != "STUStatescriptStateAbility" {
				continue
			}
			abilities++
			button := func(field string) (int, bool) {
				cfg := n.Fields[field]
				if cfg == nil {
					return 0, true
				}
				v, ok := expr.Constant(cfg)
				if !ok {
					return 0, false
				}
				return expr.Int(v), true
			}
			hold, okHold := button("m_holdButton")
			start, okStart := button("m_startButton")
			if !okHold || !okStart {
				dynamic++
				t.Logf("%#x n%d: a button not constant (hold %v, start %v)", index, n.Pos, okHold, okStart)
				continue
			}
			if hold >= 35 && hold <= 37 && start != hold {
				got[fmt.Sprintf("%#x n%d hold %d", index, n.Pos, hold)] = true
			}
		}
	}
	t.Logf("%d Abilities, %d with a button not constant; hold-keyed on a slot button: %v", abilities, dynamic, got)
	if abilities < 100 {
		t.Fatalf("%d Abilities in the data: the census read nothing", abilities)
	}
	for k := range got {
		if !want[k] {
			t.Errorf("hold-keyed slot Ability %s is not in the census: check its hero's Is Using Ability / Ability Cooldown", k)
		}
	}
	for k := range want {
		if !got[k] {
			t.Errorf("census Ability %s not found in the data", k)
		}
	}
}

// Outside Doomfist and Mercy: Soldier: 76's Sprint (0x255 n4) keys button 35 through an expression on global #7644: in one
// branch as its start button, in the other as its hold button (the census' one Ability whose hold button is not a constant;
// the four others' start button is, TestWorkshopDynamicStartButtonsResolveToTheirSlot). On this server it keys 35 as its
// start button (the log's count), so this guards the start match; the hold match is Doomfist's and Mercy's tests'.
// Running forward with Shift held, Is Using Ability 1 reads true, and false once he stops. Is Using Ability 2 and Ultimate
// stay false.
func TestWorkshopIsUsingAbility1WhileSoldierSprints(t *testing.T) {
	t.Parallel()
	s, p, _ := holdKeyedScene(t, guidname.HeroSoldier76, noOther)
	drive := ackedDrive(s, p)
	drive(1, nil)
	st := workshopState{s.a.m}
	if st.UsingAbility(p.entity, 1) {
		t.Fatal("Soldier: 76 uses Ability 1 before sprinting")
	}
	using, byStart := 0, 0
	for range 60 {
		drive(0.016, &input{buttons: 0x08, forward: 127})
		if st.UsingAbility(p.entity, 1) {
			using++
			for _, inst := range p.bodyScript.Comp.Instances() {
				for _, sx := range inst.States() {
					if a, ok := sx.H.(*nodes.Ability); ok && sx.Active && inst.Graph.Index == 0x255 && sx.Node.Pos == 4 && a.StartButton() == 35 {
						byStart++
					}
				}
			}
		}
		if st.UsingAbility(p.entity, 2) || st.UsingAbility(p.entity, 3) {
			t.Fatal("Is Using Ability 2/Ultimate read true during Sprint")
		}
	}
	t.Logf("sprinting: Is Using Ability 1 on %d of 60 ticks, %d of them by Sprint's start button", using, byStart)
	if using < 30 {
		t.Errorf("Is Using Ability 1 true on %d of 60 sprinting ticks, want it while he sprints", using)
	}
	drive(1, nil)
	if st.UsingAbility(p.entity, 1) {
		t.Error("Is Using Ability 1 still true 1 s after Soldier: 76 stopped sprinting")
	}
}

// The four Abilities whose button the census could not read as a constant besides Sprint (0xc1 n12 Hanzo's Sonic Arrow, 0xca
// n56 Mercy's Resurrect, 0x146a n3 Hanzo's Storm Arrows, 0x2ecf n48 Mercy's PvE Resurrect) key no hold button: their start button is "Using Game Pad ? A : B" (STUConfigVarGetUsingGamePad,
// false on the server: the PC layout). Resolved on the hero that runs each, the start button is a slot button (0xc1: 35, the
// others: 36) and no other slot button matches, so the hold match changes neither Is Using Ability nor Ability Cooldown for
// them: they matched by their start button before and do now. An idle hero reads Is Using Ability false on that slot.
func TestWorkshopDynamicStartButtonsResolveToTheirSlot(t *testing.T) {
	t.Parallel()
	gamedatatest.Game(t) // the heroes' scenes need the install: without one every roster run skips and nothing is evaluated
	deps := testDeps(t)
	want := map[[2]int]int{{0xc1, 12}: 35, {0xca, 56}: 36, {0x146a, 3}: 36, {0x2ecf, 48}: 36}
	var mu sync.Mutex
	found := map[[2]int][]string{}
	static := map[[2]int]int{} // each start button evaluated in a running hero's context (a graph no Skirmish hero runs)
	t.Run("roster", func(t *testing.T) {
		for _, h := range deps.Heroes.All() {
			t.Run(strings.ReplaceAll(h.Name, " ", "_"), func(t *testing.T) {
				t.Parallel()
				s, p, _ := holdKeyedScene(t, h.GUID, noOther)
				ackedDrive(s, p)(2, nil)
				if !p.hasBody || p.bodyScript == nil {
					t.Fatalf("%s has no body after 2 s", h.Name)
				}
				st := workshopState{s.a.m}
				if insts := p.bodyScript.Comp.Instances(); len(insts) > 0 {
					for key := range want {
						cfg := deps.Graphs.Graph(key[0]).Node(key[1]).Field("m_startButton")
						v := expr.Int(expr.Evaluate(cfg, insts[0].Context(nil)))
						mu.Lock()
						static[key] = v
						mu.Unlock()
					}
				}
				for _, inst := range p.bodyScript.Comp.Instances() {
					for _, sx := range inst.States() {
						key := [2]int{int(inst.Graph.Index), sx.Node.Pos}
						start, listed := want[key]
						a, ok := sx.H.(*nodes.Ability)
						if !listed || !ok {
							continue
						}
						mu.Lock()
						found[key] = append(found[key], h.Name)
						mu.Unlock()
						if got := a.StartButton(); got != start {
							t.Errorf("%s %#x n%d: start button %d, want %d", h.Name, key[0], key[1], got, start)
						}
						for b := 35; b <= 37; b++ {
							if a.OnButton(b) != (b == start) {
								t.Errorf("%s %#x n%d: on button %d %v, want %v", h.Name, key[0], key[1], b, a.OnButton(b), b == start)
							}
						}
						if slot := start - 34; st.UsingAbility(p.entity, slot) {
							t.Errorf("%s idle reads Is Using Ability %d true", h.Name, slot)
						}
					}
				}
			})
		}
	})
	t.Logf("heroes running each: %v; evaluated: %v", found, static)
	for key, start := range want {
		if static[key] != start {
			t.Errorf("%#x n%d evaluates to start button %d, want %d", key[0], key[1], static[key], start)
		}
	}
	for _, key := range [][2]int{{0xc1, 12}, {0xca, 56}, {0x146a, 3}} { // 0x2ecf is Mercy's PvE Resurrect: no Skirmish hero runs it
		if len(found[key]) == 0 {
			t.Errorf("no hero runs %#x n%d", key[0], key[1])
		}
	}
}
