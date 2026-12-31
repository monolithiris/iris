// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// behaviourClass is the controller behaviour (STUStatescriptStateAIBehavior).
const behaviourClass = "STUStatescriptStateAIBehavior"

// behaviourOf is the behaviour request on in an engine whose cap and utility are the given ones; it fails the test when there
// is none.
func behaviourOf(t *testing.T, engine *driver.AIEngine, utility, limit float64) nodes.AIState {
	t.Helper()
	for _, s := range engine.StatesOf(map[string]bool{behaviourClass: true}) {
		if float32(expr.Float(s.Fields[nodes.BehaviourUtility])) == float32(utility) && float32(expr.Float(s.Fields[nodes.BehaviourCap])) == float32(limit) {
			return s
		}
	}
	t.Fatalf("no behaviour of utility %v and cap %v is on", utility, limit)
	return nodes.AIState{}
}

// Catches: the Trooper's behaviours chosen by their bare utility, the running one given nothing for running (its controller
// 0x1D41's STUAIBehaviorComponent.m_currentScoreInertiaBonus 0.1 read by nothing). On its controller graphs of the data
// (0x142A, 0x11E3, 0x0E5C, 0x0C83, 0x102F) 0x102F n1 (0.7), n50 (0.8) and n240 (0.95) are on after a second, each of cap 1.
// With their conditions taken as held: n50 running keeps on against a challenger of 0.85 (0.9 against 0.85; bare, it lost),
// n1 running ties n50 at 0.8 in float32 and keeps on, and n240 takes over from n50 (0.95 against 0.9).
func TestTheTroopersRunningBehaviourKeepsOnByItsControllersInertiaBonus(t *testing.T) {
	def, ok := gamedatatest.Graphs(t).Definition(0x0400000000001D41)
	if !ok {
		t.Fatal("the Trooper's controller 0x1D41 is not in the data")
	}
	bonus := entities.InertiaBonus(def)
	if float32(bonus) != 0.1 {
		t.Fatalf("the controller's inertia bonus is %v, want the data's 0.1", bonus)
	}
	engine, _ := stagedUnit(t, nil, 0x142A, 0x11E3, 0x0E5C, 0x0C83, 0x102F)
	hold := func(s nodes.AIState, selected bool) nodes.AIState {
		fields := map[string]expr.Value{}
		for k, v := range s.Fields {
			fields[k] = v
		}
		fields[nodes.BehaviourHolds], fields[nodes.BehaviourSelected] = true, selected
		s.Fields = fields
		return s
	}
	n1, n50, n240 := behaviourOf(t, engine, 0.7, 1), behaviourOf(t, engine, 0.8, 1), behaviourOf(t, engine, 0.95, 1)
	challenger := hold(n1, false)
	challenger.Key[1], challenger.Fields[nodes.BehaviourUtility] = -1, float64(float32(0.85)) // n109's 0.85, which needs a heard foe
	for _, tc := range []struct {
		name     string
		requests []nodes.AIState
		want     [3]int
	}{
		{"n50 running against 0.85", []nodes.AIState{hold(n50, true), challenger}, n50.Key},
		{"n1 running against n50", []nodes.AIState{hold(n50, false), hold(n1, true)}, n1.Key},
		{"n50 running against n240", []nodes.AIState{hold(n50, true), hold(n240, false)}, n240.Key},
	} {
		if got, _ := nodes.PickBehaviour(tc.requests, n1.Kind, bonus); got.Key != tc.want {
			t.Errorf("%s: picked %v, want %v", tc.name, got.Key, tc.want)
		}
	}
}

// Catches: a utility factor counted while its m_factorPrecondition fails, and the behaviour's m_globalUtilityCap not applied.
// The hero-bodied units' combat behaviour 0x06FE n45 (the OR14 on 0x0D80, 0x0DEE, 0x06FE, 0x0C83; cap 0.98) has four
// factors: its pawn's health over its most times #6893 (or #6741 when #6893 is 0), #6741 - #7084 while #7084 > 0,
// 1 - #7281 while #7281 > 0, (#7554 - #7553) / #7554 while #7552. At full health with #6741 1 and the rest 0 only the first
// counts: utility 1, capped to 0.98 (counted bare, the last factor's 0 / 0 made it 0); with #7084 0.25 the second counts too:
// 0.75.
func TestTheOR14sCombatBehaviourCountsAFactorOnlyWhileItsPreconditionHolds(t *testing.T) {
	engine, _ := stagedUnit(t, map[int]expr.Value{6741: 1.0}, 0x0D80, 0x0DEE, 0x06FE, 0x0C83)
	if got := behaviourOf(t, engine, 0.98, 0.98); expr.Truthy(got.Fields[nodes.BehaviourSelected]) && !expr.Truthy(got.Fields[nodes.BehaviourHolds]) {
		t.Errorf("selected while its conditions fail: %v", got.Fields)
	}
	engine, _ = stagedUnit(t, map[int]expr.Value{6741: 1.0, 7084: 0.25}, 0x0D80, 0x0DEE, 0x06FE, 0x0C83)
	behaviourOf(t, engine, 0.75, 0.98)
}

// Catches: a turret firing in flight or while it unfolds. The data holds the rule: the turret controller 0x0070 begins n12
// (STUStatescriptStateSuspendAIFiring, m_forWeapon 0x23A, m_suspendAll 0) from its entry, and only n35 ends it once deployed;
// while it is on the engine presses nothing of 0x23A (n4's AimRotate input) and the engage list leaves it out.
func TestATurretHoldsItsFireWhileItsSuspendAIFiringIsOn(t *testing.T) {
	engine, _ := stagedUnit(t, nil, 0x0070)
	if len(engine.StatesOf(map[string]bool{"STUStatescriptStateSuspendAIFiring": true})) == 0 {
		t.Fatal("0x0070 n12 is not on after a second")
	}
	if !engine.Blocked(0x0D8000000000023A) {
		t.Error("the fire input 0x23A is not held while n12 is on")
	}
	for _, g := range engine.Engages() {
		if g.Input == 0x0D8000000000023A {
			t.Errorf("the engage list presses 0x23A while n12 holds it: %+v", g)
		}
	}
}

// The OR14's wait between its move attempts is the data's: 0x06FE n51 (under BooleanSwitch n42) sets #955 to tuning 0x1A86 +
// rand x max(0x1A87 - 0x1A86, 0) and Wait n4 waits it out; its controller 0x196C's Normal profile (0x0B5...44 over its parents)
// holds 0x1A86 0.1 and 0x1A87 1.5, which a made controller's world answers from its profile (Entity.aiValues).
func TestTheOR14sWaitBetweenAttemptsIsItsProfilesTuning(t *testing.T) {
	values, err := gamedatatest.Graphs(t).AIDifficultyProfile(0x040000000000196C, 0x0D8000000000195E)
	if err != nil {
		t.Fatal(err)
	}
	if lo, hi := values[0x0D80000000001A86], values[0x0D80000000001A87]; float32(lo) != 0.1 || float32(hi) != 1.5 {
		t.Errorf("the OR14's Normal profile: 0x1A86 %v and 0x1A87 %v, want 0.1 and 1.5", lo, hi)
	}
}

// Catches: the Sniper held to a perch by a hand rule (the match's Perched) when her own graph moves her. On her controller
// graphs of the data (0x142A, 0x1127, 0x1138, 0x1488, 0x10F6; the spawn reveal 0x0E5C left out, which holds until the arrival
// tells it 0x78B) with a foe 50 m off held in her slot 0, 0x1127 n1 (0.7) is selected and its move desire is on, whose goals are
// a distance envelope 0 to 30 m round her target (rejecting outside) and a line of sight to it (preference 15): the engine
// walks her by them, as any unit.
func TestTheSnipersGraphMovesHerWithin30MetresOfHerTargetAndIntoItsSight(t *testing.T) {
	names := scripttest.Names().AI()
	engine := driver.NewAIEngine(names)
	hooks := driver.AIHooks{Request: engine.Request, Engine: engine, Controller: stageController,
		Pools: func(entity uint32) (driver.Pools, bool) {
			return driver.WholePools([3]float64{200}, [3]float64{200}), entity == stagePawn || entity == farFoe
		},
		FireTarget: func(entity uint32, _ int) (uint32, bool) { return farFoe, entity == stageController },
		Place: func(entity uint32) (expr.Vec3, bool) {
			switch entity {
			case stagePawn:
				return expr.Vec3{}, true
			case farFoe:
				return expr.Vec3{Z: 50}, true
			}
			return expr.Vec3{}, false
		},
	}
	script, err := driver.New(driver.Config{
		Entity: stageController, Quanta: world.TickMicroseconds, Initial: []int{0x142A, 0x1127, 0x1138, 0x1488, 0x10F6},
		Graphs: gamedatatest.Graphs(t), Names: scripttest.Names(), NoOwner: true, CatchUp: driver.ServerCatchUp,
		Wire: func(s *driver.BodyScript) {
			s.World.AI = hooks
			s.World.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
				if entity == stageController {
					return driver.EntityFacts{Player: true, Pawn: stagePawn, Controlled: stagePawn, Controller: stageController, Bot: true}, true
				}
				return driver.EntityFacts{}, false
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for frame := 1; float64(frame)*world.TickSeconds <= 5; frame++ {
		script.Run(driver.Command{Frame: frame})
		engine.Perceive(float64(frame)*world.TickSeconds, expr.Vec3{}, []driver.Perceived{{Entity: farFoe, Position: expr.Vec3{Z: 50}, Visible: true}})
		engine.Choose()
	}
	in := engine.Intent()
	envelopes, los := engine.PathGoals()
	t.Logf("move %v, envelopes %+v, line of sight %v", in.Move, envelopes, los)
	if !in.Move {
		t.Fatal("no move desire is on: her graph does not walk her")
	}
	reaches := false
	for _, e := range envelopes {
		reaches = reaches || e.Max == 30
	}
	if !reaches || los <= 0 {
		t.Errorf("her move's goals: envelopes %+v and a line of sight %v, want one out to 30 m and a line of sight", envelopes, los)
	}
}
