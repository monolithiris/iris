// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// Echo's Duplicate (graph 0x19EB, the Ability n2 on logical button 37) begins with two TrackTargets states, n27 and n217, whose
// filter takes the kind 0x40000 (m_acceptBitmask), a cone of 10 degrees about the aim, 40 m and a clear line, ranked by the angle: the
// enemy hero in the crosshair. The transition n28 takes the list (variable 375, Targets) and sends the ability to its effect when it
// holds an entity, to the failure (n30 effect, n31 criteria) when it does not.
//
// The kind 0x40000 is the kind of a body a player controls (match.PlayerKind, gap-sv4): the bodies of the match carry it, so the search
// finds the enemy hero in the crosshair and the ultimate starts. Before gap-sv4 the bodies held BodyKind alone and no body passed the
// filter.

type duplicateRun struct {
	started  bool     // the charge was spent
	targeted bool     // the targets variable held an entity at some tick
	left     []string // states on at the end that were not on before
}

// duplicateScene is Echo with a full charge and an enemy hero 10 m ahead (in the cone, on the ground, in the open): the ultimate is
// pressed (unless control), 35 s go by.
func duplicateScene(t *testing.T, press bool) duplicateRun {
	t.Helper()
	deps := testDeps(t)
	var echo uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Echo" {
			echo = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", echo, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
	base := activeStates(a)
	_, sc := a.steered()
	before := ultCharge(sc)
	var run duplicateRun
	for i := 0; i < 2187; i++ {
		in := input{}
		if i == 0 && press {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
		for _, inst := range a.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0x19EB {
				continue
			}
			if v := inst.FindVar(0, 375, false); v != nil && v.Value() != nil && fmt.Sprint(v.Value()) != "[]" {
				run.targeted = true
			}
		}
	}
	_, sc = a.steered()
	run.started = ultCharge(sc) < before
	for k := range activeStates(a) {
		if !base[k] && !valueWriter(k) {
			run.left = append(run.left, k)
		}
	}
	sort.Strings(run.left)
	return run
}

// Catches: Echo's Duplicate that never starts for want of a target (a body without the kind of the filters) and, once it has one, an
// ultimate that stays on. The ultimate takes the enemy in the crosshair, spends the charge and, 35 s later, leaves only what a control
// run of the same body that pressed nothing has, apart from the idle fidget and the charge graph that starts its gain again
// (ultimateStays).
func TestEchoDuplicateStartsWithAnEnemyHeroInTheCrosshairAndEnds(t *testing.T) {
	t.Parallel()
	control := duplicateScene(t, false)
	run := duplicateScene(t, true)
	if !run.started {
		t.Fatalf("the duplicate did not start with an enemy hero 10 m ahead in the crosshair (targeted %v)", run.targeted)
	}
	for _, k := range run.left {
		if slices.Contains(control.left, k) {
			continue
		}
		stay := false
		for _, s := range ultimateStays {
			stay = stay || strings.HasPrefix(k, s.prefix)
		}
		// a pulser of the client's own (ClientOnlyPulser, nodes/presentation.go), begun here by the end of the ability's effect
		if !stay && !strings.Contains(k, ":"+strings.TrimPrefix(stuname.STUStatescriptStateClientOnlyPulser, "STUStatescript")) {
			t.Errorf("35 s after the duplicate this is still on and was not in the control run: %s", k)
		}
	}
}

// Catches: Echo's old body drawn on every client while she plays the copy. Duplicate's control state 0x19EB n3 (m_disableClientFacingUpdate set)
// hands the controls to the copy while the Set Invisible n11 is on over her body, held 0.5 m under the copy (n6); the graph has
// no concealing state, so bit 9 of the body's word (match/conceal.go) is the control state's (nodes.possessHides). While the
// copy is driven the body is hidden from the enemy and from her own client; once the duplicate is over it is not.
func TestEchoDuplicateHidesHerOwnBodyWhileSheDrivesTheCopy(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var echo uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Echo" {
			echo = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", echo, 0}, sceneHero{"Bravo", tankHero, 1})
	s.acked = map[*Player]int{}
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
	if s.a.m.hiddenBody(a, e.entity) {
		t.Fatal("Echo's body is hidden before the duplicate")
	}
	box := s.a.boxes[a]
	sentBefore := len(box.entities)
	drove, hiddenWhileDriving := false, true
	for i := 0; i < 1300; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
		if a.driven() != nil && !drove {
			told := false // Echo's own client is sent her body's word (component 26) once it changes
			for _, u := range box.entities[sentBefore:] {
				if u.Entity != a.body || u.Op != world.OpUpdate || u.Build == nil {
					continue
				}
				if r, err := u.Build(0); err == nil && slices.Contains(r.Declared, 26) {
					told = true
				}
			}
			if !told {
				t.Error("Echo drives the copy and her own client was sent no update of her body: bit 9 never reaches it")
			}
		}
		if a.driven() != nil {
			drove = true
			if a.concealBits()&concealAllBit == 0 || !s.a.m.hiddenBody(a, e.entity) || !s.a.m.hiddenBody(a, a.entity) {
				hiddenWhileDriving = false
			}
		}
	}
	switch {
	case !drove:
		t.Fatal("Echo never drove the copy")
	case !hiddenWhileDriving:
		t.Error("while Echo drove the copy her own body was not hidden from every viewer (bit 9 and her Set Invisible n11)")
	case a.driven() != nil:
		t.Fatal("still driving the copy 20 s later")
	case a.concealBits() != 0 || s.a.m.hiddenBody(a, e.entity):
		t.Errorf("after the duplicate Echo's body is still hidden (bits %#x)", a.concealBits())
	}
}
