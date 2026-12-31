// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// Catches: a mission unit whose move desire names path goals and no point standing still: a rejecting envelope refuses a point
// outside it, and the feather type the data names says where in it a point is worth most (0xD8F's Mid, 0xD8D's Min).
func TestAPathEnvelopeRejectsAndPrefers(t *testing.T) {
	t.Parallel()
	envelope := func(kind int) []placedEnvelope {
		return []placedEnvelope{{PathEnvelope: driver.PathEnvelope{Min: 5, Max: 15, MinPref: 0, MaxPref: 10, Reject: true, Feather: true, FeatherKind: kind}}}
	}
	if _, ok := envelopeScore([3]float64{3}, envelope(nodes.FeatherMin)); ok {
		t.Error("a point inside the envelope's minimum was allowed")
	}
	if _, ok := envelopeScore([3]float64{20}, envelope(nodes.FeatherMin)); ok {
		t.Error("a point beyond the envelope's maximum was allowed")
	}
	for _, c := range []struct{ kind, at, want int }{
		{nodes.FeatherMin, 5, 10}, {nodes.FeatherMin, 15, 0}, {nodes.FeatherMax, 5, 0}, {nodes.FeatherMax, 15, 10},
		{nodes.FeatherMid, 10, 10}, {nodes.FeatherMid, 15, 0}, {nodes.FeatherNone, 15, 10},
	} {
		if got, _ := envelopeScore([3]float64{float64(c.at)}, envelope(c.kind)); got != float64(c.want) {
			t.Errorf("feather %d at %d m scores %v, want %d", c.kind, c.at, got, c.want)
		}
	}
}

// Catches: a unit sent 5 m off itself (0xD8F n3) refusing every held destination as it comes within 5 m of it:
// m_skipForDestinationValidation envelopes pick a destination and do not invalidate one.
func TestASkipValidationEnvelopeDoesNotInvalidateAGoal(t *testing.T) {
	t.Parallel()
	envelopes := []placedEnvelope{{PathEnvelope: driver.PathEnvelope{Min: 5, Max: 15, Reject: true, SkipValid: true}}}
	if !goalStillValid([3]float64{1}, envelopes) {
		t.Error("an envelope marked to skip validation invalidated the goal")
	}
	envelopes[0].SkipValid = false
	if goalStillValid([3]float64{1}, envelopes) {
		t.Error("a rejecting envelope kept a goal inside its minimum")
	}
}

// Catches: a walking unit turning round at every update for another place: StateAIMoveDesire solves again every m_secondsPerUpdate,
// and with m_updateDestValid clear only once its destination has stopped being valid.
func TestAPawnKeepsAValidGoalUnlessItsDesireRefreshes(t *testing.T) {
	t.Parallel()
	yes := func([3]float64) bool { return true }
	no := func([3]float64) bool { return false }
	move := [3]int{1, 2, 3}
	held := &madeGoal{tick: 100, move: move, ok: true}
	in := driver.AIIntent{MoveKey: move, GoalSeconds: 2}
	if goalDue(held, in, 110, no) {
		t.Error("solved again before its update")
	}
	late := 100 + int(math.Ceil(3/world.TickSeconds))
	if goalDue(held, in, late, yes) {
		t.Error("left a valid goal with m_updateDestValid clear")
	}
	if goalDue(held, in, late, no) {
		t.Error("checked a goal's validity with m_updateDestValid clear")
	}
	in.GoalRefresh = true
	if goalDue(held, in, late, yes) {
		t.Error("m_updateDestValid left a goal that is still valid: the unit turns at every update")
	}
	if !goalDue(held, in, late, no) {
		t.Error("m_updateDestValid kept a goal that stopped being valid")
	}
	in.MoveKey = [3]int{9}
	if !goalDue(held, in, 101, yes) {
		t.Error("a new move desire kept the old goal")
	}
}

// Catches: goal points sampled by a pattern of ours where the data names one: STURadialSamplerParameters (0xD8D n13: 2 rings to 4 m, a
// sample every 3 m, no centre) gives 2 rings of 4 and 8 samples.
func TestGoalCandidatesFollowTheEnvelopesSampling(t *testing.T) {
	t.Parallel()
	at := [3]float64{1, 2, 3}
	radial := driver.PathEnvelope{Max: 3, Radial: &driver.RadialSampling{MaxRadius: 4, ArcLength: 3, Rings: 2}}
	if got := collectGoalCandidates(at, []placedEnvelope{{PathEnvelope: radial}}, openBox); got[0] != at || len(got) != 1+4+8 {
		t.Errorf("%d radial candidates, want 13", len(got))
	}
	lattice := driver.PathEnvelope{Max: 8, Frequency: 4}
	got := collectGoalCandidates(at, []placedEnvelope{{PathEnvelope: lattice}}, openBox)
	if len(got) != 1+5*5 {
		t.Errorf("%d lattice candidates at 4 m over 16 m, want 26", len(got))
	}
	near := placedEnvelope{PathEnvelope: driver.PathEnvelope{Max: 8, Reject: true}}
	far := placedEnvelope{PathEnvelope: driver.PathEnvelope{Max: 1000, Frequency: 4, Reject: true}}
	clipped := collectGoalCandidates(at, []placedEnvelope{far}, samplingBox([]placedEnvelope{near, far}, nil))
	if len(clipped) != 1+5*5 {
		t.Errorf("%d candidates of a 1000 m envelope inside an 8 m one, want 26", len(clipped))
	}
}

func collectGoalCandidates(at [3]float64, envelopes []placedEnvelope, box sampleBox) [][3]float64 {
	var points [][3]float64
	goalCandidates(at, envelopes, box, func(point [3]float64) {
		points = append(points, point)
	})
	return points
}

var openBox = sampleBox{math.Inf(-1), math.Inf(1), math.Inf(-1), math.Inf(1)}

// Catches (Storm Rising's distillery, the owner's second card): the roof squad's walk to a drop point skipped. Its controller
// script 0x19BD centres its envelope (n8) on the point 0xC69 hands in (#13669, a map point tagged 0x701); the made host places
// no map point, so the centre was not resolved and the envelope was left out of the solve.
func TestAMadeEnvelopeCentredOnAMapPointIsPlaced(t *testing.T) {
	t.Parallel()
	m := &Match{}
	m.modePlay.points = map[uint32]modescript.Point{0x400017: {Entity: 0x400017, Position: expr.Vec3{X: 52.5, Y: 6, Z: -95}}}
	at, entity, ok := m.resolveCenter(expr.Entity{ID: 0x400017})
	if !ok || entity != 0x400017 || at != [3]float64{52.5, 6, -95} {
		t.Fatalf("the centre on a map point: %v %X %v, want (52.5 6 -95) of 400017", at, entity, ok)
	}
}

func TestAnAuthoredEnvelopeCanSendThePawnAwayFromItself(t *testing.T) {
	s, _, bot := aiTestBot(t)
	m, brain := s.a.m, bot.bot.brain
	wander := m.deps.Graphs.Graph(0xBA7)
	inst := brain.script.Comp.Launch(runtime.Launch{Graph: wander, Policy: runtime.LaunchAnother})
	state := inst.NodeState(wander.Node(9))
	state.Begin(0)
	envelopes, _ := brain.engine.PathGoals()
	if len(envelopes) != 1 || expr.ToEntity(envelopes[0].Center) != bot.body {
		t.Fatalf("the authored envelope was not centred on the pawn: %+v", envelopes)
	}

	at := bot.mover.Position
	goal := m.solveActorGoal(bot.body, at, driver.AIIntent{}, actorGoals{envelopes: envelopes}, nil)
	if distance := flat(at, goal.point); !goal.ok || distance < 3 || distance > 100 {
		t.Fatalf("the pawn failed to choose a destination in its authored envelope: goal %v, valid %v, distance %.2f", goal.point, goal.ok, distance)
	}
}

// Catches (Storm Rising's street, the owner's second card): a Trooper of 0x193E standing 2 to 2.6 m short of the point its encounter
// gave it, its move on for 40 s and no way asked. Its move desire n3 names PathGoal_AtTarget n4 (m_targetLoc #1629, the point)
// with the envelope n20 under it (3 to 999 m round its target, rejecting, preference 0.1 everywhere): the point was one more
// sample, and the pawn's own place, which scores the same and is nearer, won. The path goal's place is the destination, kept only
// where the envelopes allow it.
func TestAPathGoalAtTargetIsTheMovesDestination(t *testing.T) {
	t.Parallel()
	foe := placedEnvelope{center: [3]float64{30, 0, 0}, PathEnvelope: driver.PathEnvelope{Min: 3, Max: 999, MinPref: 0.1, MaxPref: 0.1, Reject: true}}
	box := sampleBox{-10, 40, -10, 10}
	point := [3]float64{2, 0, 0.6}
	in := driver.AIIntent{Move: true, Target: expr.Vec3{X: point[0], Y: point[1], Z: point[2]}, HasTarget: true, TargetEnds: true}
	got := goalSamples([3]float64{}, in, []placedEnvelope{foe}, box)
	if len(got) != 1 || got[0].point != point {
		t.Fatalf("the move's samples %v, want its path goal's place %v alone", got, point)
	}
	in.Target = expr.Vec3{X: 28}
	if got := goalSamples([3]float64{}, in, []placedEnvelope{foe}, box); len(got) != 0 {
		t.Errorf("a path goal's place 2 m from the target, inside the envelope's 3 m: samples %v, want none", got)
	}
}

// Catches: a solve that samples an envelope at the pawn's height finding no floor round a centre on another level (Storm Rising's
// roof squad, 0x19BD n8: drop points 4 m below the roof); the samples lie at the centre's height.
func TestAnEnvelopesSamplesLieAtItsCentresHeight(t *testing.T) {
	t.Parallel()
	at := [3]float64{0, 10, 0}
	radial := placedEnvelope{center: [3]float64{12, 6, 0}, PathEnvelope: driver.PathEnvelope{Max: 10, Radial: &driver.RadialSampling{MaxRadius: 4, ArcLength: 3, Rings: 1, Centre: true}}}
	lattice := placedEnvelope{center: [3]float64{-12, 12.1, 0}, PathEnvelope: driver.PathEnvelope{Max: 8, Frequency: 4}}
	for _, p := range collectGoalCandidates(at, []placedEnvelope{radial, lattice}, openBox)[1:] {
		if want := map[bool]float64{true: 6, false: 12.1}[p[0] > 0]; p[1] != want {
			t.Fatalf("a sample at %v, want it at its envelope's centre height %v", p, want)
		}
	}
}

func TestGoalSamplesOrderByScoreDistanceAndInput(t *testing.T) {
	t.Parallel()
	from := [3]float64{}
	envelope := placedEnvelope{
		center:       [3]float64{3, 0, 0},
		PathEnvelope: driver.PathEnvelope{Max: 3, MaxPref: 1, Feather: true, FeatherKind: nodes.FeatherMin},
	}
	capture := capturePointGoal{area: []graph.Box{
		{Centre: [3]float64{math.Copysign(0, -1), 1 + zoneHeight, 0}},
		{Centre: [3]float64{5, 2 + zoneHeight, 0}},
		{Centre: [3]float64{1, 3 + zoneHeight, 0}},
		{Centre: [3]float64{3, 4 + zoneHeight, 0}},
		{Centre: [3]float64{math.Inf(1), 5 + zoneHeight, 0}},
		{Centre: [3]float64{math.NaN(), 6 + zoneHeight, 0}},
	}}
	box := sampleBox{minX: 1, maxX: 0}
	got := goalSamples(from, driver.AIIntent{}, []placedEnvelope{envelope}, box, capture)
	want := []float64{4, 3, 2, 0, 1, 5, 6}
	if len(got) != len(want) {
		t.Fatalf("got %d samples, want %d", len(got), len(want))
	}
	for i, y := range want {
		if got[i].point[1] != y {
			t.Fatalf("sample %d has Y %v, want %v", i, got[i].point[1], y)
		}
	}
}

func TestAnExactPathGoalDoesNotAllocateEnvelopeSamples(t *testing.T) {
	want := [3]float64{2, 0, .6}
	in := driver.AIIntent{HasTarget: true, TargetEnds: true, Target: expr.Vec3{X: want[0], Z: want[2]}}
	envelopes := []placedEnvelope{{PathEnvelope: driver.PathEnvelope{Max: 45, Frequency: 6}}}
	box := sampleBox{-45, 45, -45, 45}
	allocs := testing.AllocsPerRun(20, func() {
		got := goalSamples([3]float64{}, in, envelopes, box)
		if len(got) != 1 || got[0].point != want {
			t.Fatalf("exact goal samples %v, want %v", got, want)
		}
	})
	if allocs > 2 {
		t.Errorf("exact goal allocated %.0f times, want at most 2", allocs)
	}
}

func BenchmarkGoalSamples(b *testing.B) {
	for _, feather := range []bool{false, true} {
		name := "flat"
		if feather {
			name = "feathered"
		}
		b.Run(name, func(b *testing.B) {
			at := [3]float64{1.2, 0, 2.4}
			box := sampleBox{-45, 45, -45, 45}
			envelopes := []placedEnvelope{{PathEnvelope: driver.PathEnvelope{
				Max: 45, MaxPref: .8, Feather: feather, FeatherKind: nodes.FeatherMin, Frequency: 6,
			}}}
			b.ReportAllocs()
			for b.Loop() {
				goalSamples(at, driver.AIIntent{}, envelopes, box)
			}
		})
	}
}
