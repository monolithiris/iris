// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

func TestAISinePhaseUsesTheNativeDegreeConversion(t *testing.T) {
	engine := driver.NewAIEngine(scripttest.Names().AI())
	engine.Request(nodes.AIState{
		Class: "STUStatescriptStateMoveMutatorSineWave", Key: [3]int{1},
		Read: func(field string, _ int, _ expr.Value) expr.Value {
			return map[string]float64{"m_amplitude": 0.5, "m_frequency": 0.25, "m_phaseDegrees": -90}[field]
		},
	}, true)
	got := engine.MoveMutators()
	if got.SineAmplitude != 0.5 || got.SineFrequency != 0.25 || math.Abs(got.SinePhase+math.Pi/2) > 1e-6 {
		t.Fatalf("unexpected authored sine parameters %+v", got)
	}
}

// Catches: an Eradicator a .bot plays that never fires: 0xD9F n29 writes no maxRange, read as 0 m (engageReach: no limit).
func TestAnEngagementWithNoRangeFiresAtAnyDistance(t *testing.T) {
	names := scripttest.Names().AI()
	engine := driver.NewAIEngine(names)
	engine.Request(nodes.AIState{Kind: names.Engage, Key: [3]int{1},
		Fields: map[string]expr.Value{names.EngageInput: expr.Asset{GUID: 0x0D8000000000023A}}}, true)
	if _, fire := engine.EngageFire(10); !fire {
		t.Fatal("an engage state with no maxRange never presses its input")
	}
}

func TestAIEngagementChecksRangeConditionAndFireSuspension(t *testing.T) {
	names := scripttest.Names().AI()
	engine := driver.NewAIEngine(names)
	const weapon = 0x0D8000000000023A
	condition := false
	engine.Request(nodes.AIState{
		Kind: names.Engage, Key: [3]int{1},
		Fields: map[string]expr.Value{names.EngageInput: expr.Asset{GUID: weapon}, names.EngageRange: 12.0},
		Read: func(field string, _ int, _ expr.Value) expr.Value {
			switch field {
			case "m_minRange":
				return 1.0
			case "m_extraFireCondition":
				return condition
			}
			return nil
		},
	}, true)
	if _, fire := engine.EngageFire(10); fire {
		t.Fatal("pressed the fire input while its condition was false")
	}
	condition = true
	for _, d := range []float64{0.5, 13} {
		if _, fire := engine.EngageFire(d); fire {
			t.Fatalf("pressed the fire input at %.1f m outside its envelope", d)
		}
	}
	if input, fire := engine.EngageFire(10); !fire || input != weapon {
		t.Fatalf("allowed engagement used input %016X, pressing %v", input, fire)
	}
	engine.Request(nodes.AIState{
		Kind: names.Hint, Key: [3]int{2}, Fields: map[string]expr.Value{names.HintAllow: true},
	}, true)
	if _, fire := engine.EngageFire(10); fire {
		t.Fatal("pressed the fire input during a suspend-all state")
	}
}

func TestAIBehaviourCanBeSelectedAgainAfterDeselect(t *testing.T) {
	names := scripttest.Names().AI()
	engine := driver.NewAIEngine(names)
	var events []int
	behaviour := func(id int, utility float64) nodes.AIState {
		return nodes.AIState{
			Kind: names.Behaviour, Key: [3]int{id},
			Fields: map[string]expr.Value{"utility": utility, "holds": true},
			Event:  func(event int) { events = append(events, id*10+event) },
		}
	}
	reveal := behaviour(1, 0.1)
	combat := behaviour(2, 1)
	engine.Request(reveal, true)
	engine.Choose()
	engine.Request(combat, true)
	engine.Choose()
	engine.Choose()
	engine.Request(combat, false)
	engine.Choose()
	if want := []int{12, 11, 22, 12}; !slices.Equal(events, want) {
		t.Fatalf("behaviour events %v, want %v", events, want)
	}
}

// Catches: a unit with no reveal asked for selecting 0xE5C at utility 0 because nothing else held, replaying its spawn mid-fight.
func TestABehaviourWorthNothingIsNeverSelected(t *testing.T) {
	t.Parallel()
	names := scripttest.Names().AI()
	engine := driver.NewAIEngine(names)
	selected := false
	engine.Request(nodes.AIState{
		Kind: names.Behaviour, Key: [3]int{1},
		Fields: map[string]expr.Value{"utility": 0.0, "holds": true},
		Event:  func(int) { selected = true },
	}, true)
	engine.Choose()
	if selected {
		t.Fatal("a behaviour of utility 0 was selected")
	}
}

// Catches: an ambush that gunfire never ends (0xEB6 n20 -> n2 waits for #10385 > 0): a listener takes a shot within its weapon
// radius and no other.
func TestASoundListenerHearsAShotWithinItsWeaponRadius(t *testing.T) {
	t.Parallel()
	engine := driver.NewAIEngine(scripttest.Names().AI())
	heard := map[string]expr.Value{}
	engine.Request(nodes.AIState{
		Class: "STUStatescriptStateAISoundListener", Key: [3]int{1},
		Fields: map[string]expr.Value{"location": expr.Vec3{}, "radiusWeaponFire": 12.0},
		Out:    func(field string, value expr.Value) bool { heard[field] = value; return true },
	}, true)
	if !engine.Listens() {
		t.Fatal("no listener on")
	}
	engine.Hear(5, 9, expr.Vec3{X: 13})
	if len(heard) != 0 {
		t.Fatalf("a shot out of range was heard: %v", heard)
	}
	engine.Hear(6, 9, expr.Vec3{X: 11})
	if heard["outLastHeardSoundTime"] != 6.0 || heard["outLastHeardEntity"] != (expr.Entity{ID: 9}) {
		t.Fatalf("heard %v", heard)
	}
}

func TestAISoundListenerUsesProjectileImpactAndFlightRadii(t *testing.T) {
	e := driver.NewAIEngine(scripttest.Names().AI())
	heard := map[string]expr.Value{}
	e.Request(nodes.AIState{
		Class: "STUStatescriptStateAISoundListener", Key: [3]int{1},
		Fields: map[string]expr.Value{"location": expr.Vec3{}},
		Read: func(field string, _ int, _ expr.Value) expr.Value {
			switch field {
			case "m_radiusProjectileImpact":
				return 1.0
			case "m_radiusProjectileWhizzBy":
				return 5.0
			}
			return nil
		},
		Out: func(field string, value expr.Value) bool { heard[field] = value; return true },
	}, true)
	e.HearProjectile(1, 9, expr.Vec3{X: 20, Z: 3}, expr.Vec3{X: 10, Z: 3}, false)
	if len(heard) != 0 {
		t.Fatal("heard the extrapolated line beyond the actual flight")
	}
	e.HearProjectile(2, 9, expr.Vec3{X: 20, Z: 3}, expr.Vec3{X: -10, Z: 3}, false)
	if heard["outLastHeardSoundTime"] != 2.0 {
		t.Fatal("did not hear a close fly-by")
	}
	clear(heard)
	e.HearProjectile(3, 9, expr.Vec3{X: 0.5}, expr.Vec3{X: 0.5}, false)
	if len(heard) != 0 {
		t.Fatal("stationary projectile produced a fly-by")
	}
	e.HearProjectile(4, 9, expr.Vec3{X: 0.5}, expr.Vec3{X: 0.5}, true)
	if heard["outLastHeardEntity"] != (expr.Entity{ID: 9}) {
		t.Fatal("did not hear a close impact")
	}
}

// The engine reads the states that are on as the pawn's intent: the move's arrival distance, its target's place, and the fire
// request's input only while a trigger is on; its choice selects the behaviour of the higher utility and deselects the other.
func TestTheAIEngineReadsTheStatesThatAreOnAsThePawnsIntent(t *testing.T) {
	t.Parallel()
	names := scripttest.Names().AI()
	e := driver.NewAIEngine(names)
	state := func(key int, kind string, fields map[string]expr.Value) nodes.AIState {
		return nodes.AIState{Kind: kind, Key: [3]int{key}, Fields: fields}
	}
	e.Request(state(1, names.Move, map[string]expr.Value{names.Arrive: 0.5}), true)
	e.Request(state(2, names.Target, map[string]expr.Value{names.TargetPlace: expr.Vec3{X: 3, Z: 4}}), true)
	e.Request(state(3, names.Fire, map[string]expr.Value{names.FireField: expr.Asset{GUID: 7}}), true)
	in := e.Intent()
	if !in.Move || !in.HasArrive || in.Arrive != 0.5 || !in.HasTarget || in.Target != (expr.Vec3{X: 3, Z: 4}) || in.Fire {
		t.Fatalf("intent %+v", in)
	}
	e.Request(state(4, names.Trigger, nil), true)
	if in := e.Intent(); !in.Fire || in.Input != 7 {
		t.Errorf("with a trigger on: %+v", in)
	}
	e.Request(state(1, names.Move, nil), false)
	if in := e.Intent(); in.Move || in.HasTarget {
		t.Errorf("with the move off: %+v", in)
	}

	var events []int
	behaviour := func(key int, utility float64, selected bool) nodes.AIState {
		s := state(key, names.Behaviour, map[string]expr.Value{"utility": utility, "holds": true, "selected": selected})
		s.Event = func(code int) { events = append(events, key*10+code) }
		return s
	}
	e.Request(behaviour(5, 1, true), true)
	e.Request(behaviour(6, 2, false), true)
	e.Choose()
	if len(events) != 2 || events[0] != 5*10+nodes.BehaviourDeselect || events[1] != 6*10+nodes.BehaviourSelect {
		t.Errorf("the choice raised %v", events)
	}
}

// An order on top of the pawn's command slot holds it: a trigger and a fire request of a lower priority press nothing while
// the order is on, and fire again when it goes off; a fire request above the order still fires.
func TestAnOrderAboveTheFireRequestHoldsThePawn(t *testing.T) {
	t.Parallel()
	names := scripttest.Names().AI()
	e := driver.NewAIEngine(names)
	state := func(key int, kind string, fields map[string]expr.Value) nodes.AIState {
		return nodes.AIState{Kind: kind, Key: [3]int{key}, Fields: fields}
	}
	fire := func(key int, level float64) nodes.AIState {
		return state(key, names.Fire, map[string]expr.Value{names.FireField: expr.Asset{GUID: 7}, names.Priority: expr.Priority{Level: level}})
	}
	e.Request(state(1, names.Trigger, nil), true)
	e.Request(fire(2, 3), true)
	order := state(3, names.Order, map[string]expr.Value{names.Priority: expr.Priority{Level: 247}})
	e.Request(order, true)
	if in := e.Intent(); in.Fire || !in.Held {
		t.Fatalf("with the order above the fire: %+v", in)
	}
	e.Request(order, false)
	if in := e.Intent(); !in.Fire || in.Held {
		t.Fatalf("with the order off: %+v", in)
	}
	e.Request(state(4, names.Order, map[string]expr.Value{names.Priority: expr.Priority{Level: 2}}), true)
	if in := e.Intent(); !in.Fire || in.Held {
		t.Errorf("with the order below the fire: %+v", in)
	}
}

// Catches: a move desire's periods and arrival read raw: the client's request setup takes m_secondsPerUpdate 1 s when
// unset and never under 0.2 s (the Assassin's 0x1158 n2 authors 0, which read as "never solve again"), m_secondsPerRepathOnFailure 1 s
// when unset and never under 0.5 s (0x0B36 n28 authors 0.05), and an arrival radius of 0.5 m when m_overrideArrivalRadius is unset.
func TestAMoveDesiresRequestTakesTheClientsDefaultsAndFloors(t *testing.T) {
	t.Parallel()
	names := scripttest.Names().AI()
	for _, c := range []struct {
		fields                map[string]expr.Value
		update, retry, arrive float64
	}{
		{map[string]expr.Value{"secondsPerUpdate": 0.0, "secondsPerRepathOnFailure": 0.05}, 0.2, 0.5, 0.5},
		{map[string]expr.Value{}, 1, 1, 0.5},
		{map[string]expr.Value{"secondsPerUpdate": 2.0, "secondsPerRepathOnFailure": 3, names.Arrive: 0.2}, 2, 3, 0.2},
	} {
		e := driver.NewAIEngine(names)
		e.Request(nodes.AIState{Kind: names.Move, Key: [3]int{1}, Fields: c.fields}, true)
		in := e.Intent()
		if in.GoalSeconds != c.update || in.GoalRetrySeconds != c.retry || math.Abs(in.Arrive-c.arrive) > 1e-6 {
			t.Errorf("fields %v: update %v, retry %v, arrive %v; want %v, %v, %v", c.fields, in.GoalSeconds, in.GoalRetrySeconds, in.Arrive, c.update, c.retry, c.arrive)
		}
	}
}

// Catches: StatePathGoal_PreferZone's m_forcePlaneNormalToXZ, m_extraOutsideConeAngleDegrees and m_rejectOutside, and StatePathGoal_LOS's
// m_lineOfSightPoint, m_eyeOffset, m_maxDistance and m_rejectFailure not read off the states that are on (0x0D8F n43,
// 0x06FE n22): the zone's normal is laid flat and normalized, its cone and rejection kept; the sight goal keeps its point, eye,
// distance and that it refuses, and one with m_requiresLOS alone refuses nothing (0x0DFB n14); a tactical volume goal its list.
func TestTheEnginesZoneAndSightGoalsKeepTheirFields(t *testing.T) {
	t.Parallel()
	e := driver.NewAIEngine(scripttest.Names().AI())
	read := func(fields map[string]expr.Value) func(string, int, expr.Value) expr.Value {
		return func(field string, _ int, _ expr.Value) expr.Value { return fields[field] }
	}
	e.Request(nodes.AIState{Class: "STUStatescriptStatePathGoal_PreferZone", Key: [3]int{1}, Fields: map[string]expr.Value{}, Read: read(map[string]expr.Value{
		"m_preference": 10, "m_pointOnPlane": expr.Vec3{}, "m_planeNormal": expr.Vec3{X: 3, Y: 5, Z: 4}, "m_forcePlaneNormalToXZ": true,
		"m_extraOutsideConeAngleDegrees": 110, "m_rejectOutside": true})}, true)
	e.Request(nodes.AIState{Class: "STUStatescriptStatePathGoal_LOS", Key: [3]int{2}, Fields: map[string]expr.Value{}, Read: read(map[string]expr.Value{
		"m_lineOfSightPoint": expr.Vec3{X: 7}, "m_eyeOffset": expr.Vec3{Y: 1.5}, "m_maxDistance": 50.0, "m_rejectFailure": true})}, true)
	e.Request(nodes.AIState{Class: "STUStatescriptStatePathGoal_LOS", Key: [3]int{4}, Fields: map[string]expr.Value{}, Read: read(map[string]expr.Value{
		"m_lineOfSightPoint": expr.Vec3{X: 9}, "m_requiresLOS": true, "m_rejectFailure": false})}, true)
	e.Request(nodes.AIState{Class: "STUStatescriptStatePathGoal_TacticalVolume", Key: [3]int{3}, Fields: map[string]expr.Value{}, Read: read(map[string]expr.Value{
		"m_volumeList": expr.Array{3, 4}, "m_maxPreference": 1, "m_rejectUnpreferred": true})}, true)
	if goals := e.VolumeGoals(); len(goals) != 1 || len(goals[0].Volumes) != 2 || goals[0].Volumes[1] != 4 || goals[0].MaxPreference != 1 || !goals[0].Reject {
		t.Errorf("volume goals %+v, want volumes 3 and 4, preference 1, rejecting (0x0D8F n92)", goals)
	}
	_, _, zones := e.PathScorers()
	if len(zones) != 1 || zones[0].Normal != (expr.Vec3{X: 0.6, Z: 0.8}) || zones[0].ExtraCone != 110 || !zones[0].Reject {
		t.Errorf("zones %+v, want the normal (0.6, 0, 0.8), cone 110, rejecting", zones)
	}
	sights := e.SightGoals()
	if len(sights) != 2 || sights[0].Point != (expr.Vec3{X: 7}) || sights[0].Eye == nil || *sights[0].Eye != (expr.Vec3{Y: 1.5}) ||
		sights[0].MaxDistance != 50 || !sights[0].Reject || sights[1].Reject {
		t.Errorf("sight goals %+v", sights)
	}
}
