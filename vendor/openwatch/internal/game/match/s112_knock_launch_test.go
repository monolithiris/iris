// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// coachKnockRun is Ashe firing Coach Gun (0x1513: SetVar n20 #681 = 18 x a clamped direction, the movement action n21 an add of
// kind 2, at least that speed, flat and vertical apart) at tick 0 when fire is set, while an enemy Lúcio 2 m behind her, facing
// her, presses Soundwave at tick lag (lag < 0: never); it answers Ashe's velocity after each tick.
func coachKnockRun(t *testing.T, fire bool, lag int, ticks int) [][3]float64 {
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Ashe", heroNamed(t, "Ashe"), 0}, sceneHero{"Lucio", heroNamed(t, "Lúcio"), 1})
	a, l := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(l, a, [3]float64{0, 0, -2})
	s.drive(0.3, actor{a, steady(input{})}, actor{l, steady(input{})})
	var out [][3]float64
	for i := 0; i < ticks; i++ {
		ai, li := input{}, input{}
		if fire && i == 0 {
			ai.buttons = btnShift
		}
		if i == lag {
			li.buttons = btnSecondary
		}
		s.drive(0.016, actor{a, steady(ai)}, actor{l, steady(li)})
		out = append(out, a.mover.Velocity)
	}
	return out
}

// firstMoving is the first tick whose velocity is not zero, -1 for none.
func firstMoving(v [][3]float64) int {
	for i, x := range v {
		if x != ([3]float64{}) {
			return i
		}
	}
	return -1
}

// Catches (s112, playtest 6 Ashe frame 51559): an enemy push that replaces or clamps the body's own launch instead of adding to it.
// The client's receiver of a push hangs it as a velocity entry of kind 0 and op add for the one tick
// it lands on, and the velocity phase runs the kind-0 entries before the at-least kinds (pushes.go): a push on the
// launch's own tick is added first and the launch then raises the velocity to at least its speeds (neither is lost), and a push
// on the tick after adds to the launched velocity.
func TestS112EnemyPushAddsToTheCoachGunLaunch(t *testing.T) {
	t.Parallel()
	const ticks = 24
	coach := coachKnockRun(t, true, -1, ticks)
	knockOnly := coachKnockRun(t, false, 0, ticks)
	launch, delay := firstMoving(coach), firstMoving(knockOnly)
	if launch < 0 || delay < 0 || launch+1 >= ticks || launch-delay < 0 {
		t.Fatalf("launch at tick %d, Soundwave lands %d ticks after its press: the scene does not run", launch, delay)
	}
	push := knockOnly[delay] // from rest: the push itself
	if push[1] <= 0 || push[2] <= 0 {
		t.Fatalf("Soundwave from behind gave %.3f, want a push up and along +z", push)
	}
	const eps = 1e-3

	same := coachKnockRun(t, true, launch-delay, ticks)[launch]
	flat := math.Hypot(coach[launch][0], coach[launch][2])
	along := (same[0]*coach[launch][0] + same[2]*coach[launch][2]) / flat
	if same[1] < coach[launch][1]-eps || same[1] < push[1]-eps || along < flat-eps {
		t.Errorf("push on the launch's tick: %.3f, the launch alone %.3f, the push alone %.3f: want the vertical at least both "+
			"and the flat speed along the launch at least its %.3f", same, coach[launch], push, flat)
	}

	next := coachKnockRun(t, true, launch+1-delay, ticks)[launch+1]
	for k := range next {
		if want := coach[launch+1][k] + push[k]; math.Abs(next[k]-want) > eps {
			t.Errorf("push on the tick after the launch: %.3f, want the launched %.3f plus the push %.3f", next, coach[launch+1], push)
			break
		}
	}
}
