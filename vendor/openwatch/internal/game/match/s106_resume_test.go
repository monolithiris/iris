// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/tasks"
)

// s106States are the states that are on in the component, as graph/node (instance ids aside: a remade component numbers its
// children afresh), sorted.
func s106States(c *runtime.Component) []string {
	var out []string
	for _, inst := range c.Instances() {
		for _, st := range inst.States() {
			if st.Active && inst.Graph != nil {
				out = append(out, fmt.Sprintf("%04X/n%d", inst.Graph.Index, st.Node.Pos))
			}
		}
	}
	slices.Sort(out)
	return out
}

// s106Remake fails the player's controller past the contained panics and remakes it at once (restartController), and checks
// the remade one is in the old one's states.
func s106Remake(t *testing.T, a *bench, p *Player, when string) {
	t.Helper()
	old := p.controller
	before := s106States(old.Comp)
	p.controllerFaults = nil
	for range controllerContained + 1 {
		a.m.controllerFailed(p, &tasks.Panic{Value: "s106 test: " + when, Stack: "test"})
	}
	a.m.restartController(p)
	if p.controller == nil || p.controller == old {
		t.Fatalf("%s: the controller was not made again", when)
	}
	after := s106States(p.controller.Comp)
	if !slices.Equal(before, after) {
		var lost, extra []string
		for _, s := range before {
			if !slices.Contains(after, s) {
				lost = append(lost, s)
			}
		}
		for _, s := range after {
			if !slices.Contains(before, s) {
				extra = append(extra, s)
			}
		}
		t.Errorf("%s: the remade controller has %d states on, the old one %d; lost %v, new %v", when, len(after), len(before), lost, extra)
	}
	if p.controller.NumberAfter < old.Stream.Last() {
		t.Errorf("%s: the new controller's frames come after %d, want past the old one's %d", when, p.controller.NumberAfter, old.Stream.Last())
	}
}

// s106Pick picks the hero on the player's hero select and waits for its body.
func s106Pick(t *testing.T, a *bench, p *Player, hero uint64, when string) {
	t.Helper()
	a.m.SwitchHero(p, hero)
	for i := 0; i < 60*62 && (!p.hasBody || p.hero.GUID != hero); i++ {
		a.step()
	}
	if !p.hasBody || p.hero.GUID != hero {
		t.Fatalf("%s: the pick after the remake: body %v hero %X, want %X", when, p.hasBody, p.hero.GUID, hero)
	}
}

// s106Match plays a two-player match whose blue player's controller is remade from its graph twice, during the hero select
// (before his first pick) and in the round: each time the remade controller resumes the old one's states (runtime.Component.Resume),
// a pick after it makes the body, the round's clock goes on, and the match plays to its end. push, when set, runs each tick of
// the round to have the objective taken.
func s106Match(t *testing.T, mapGUID, modeGUID uint64, kind string, push func(a *bench, p *Player)) {
	deps := testDeps(t)
	game, ok := deps.Maps.Find(mapGUID, modeGUID, kind, false, []int{1, 1})
	if !ok {
		t.Skipf("no %s map %X in the map list", kind, mapGUID)
	}
	a := newBenchWith(t, game, serverOnly(nil))
	p, q := a.join(1, "blue", 0), a.join(2, "red", 1)
	a.spawn(q)
	a.pick(q, chargeHero)
	a.spawn(p)
	for i := 0; i < 10*62 && p.controller == nil; i++ {
		a.step()
	}
	if p.controller == nil {
		t.Fatal("the player's controller did not run from its graph")
	}
	a.run(1)
	s106Remake(t, a, p, "hero select")
	s106Pick(t, a, p, chargeHero, "hero select")

	for i := 0; i < 300*62 && modeStage(a) != stageRound; i++ {
		a.skipIdle(p, 1, stageSetup)
		a.step()
	}
	if modeStage(a) != stageRound {
		t.Fatalf("no round: stage %d", modeStage(a))
	}
	a.run(2)
	s106Remake(t, a, p, "round")
	s106Pick(t, a, p, strikeHero, "round")
	if r := a.m.modePlay.mode; r != nil {
		if left, ok := r.Seconds(); ok {
			a.run(2)
			if now, _ := r.Seconds(); modeStage(a) == stageRound && now >= left {
				t.Errorf("the round's clock stands at %.1f s after the remake (was %.1f s)", now, left)
			}
		}
	}
	for i := 0; i < 900*62 && !a.m.over(); i++ {
		a.skipIdle(p, 1, stageSetup, stageBetween, stageRound)
		if push != nil && modeStage(a) == stageRound {
			push(a, p)
		}
		a.step()
	}
	if !a.m.over() {
		t.Fatalf("the match did not end after the remakes: stage %d", modeStage(a))
	}
}

func TestS106ARemadeControllerResumesItsStatesInControl(t *testing.T) {
	t.Parallel()
	s106Match(t, guidname.MapIlios, guidname.ModeControl, "Control", func(a *bench, p *Player) {
		stand := activePoint(a)
		if stand == nil || !p.hasBody {
			return
		}
		at, _, _ := stand.Pose()
		p.mover.Relocate(at)
		if modeNum(a, controlOwner) == 0 && modeNum(a, controlMeter0) < 99 {
			a.m.modePlay.mode.Comp.Set(controlMeter0, float64(99))
		}
	})
}

func TestS106ARemadeControllerResumesItsStatesInEscort(t *testing.T) {
	t.Parallel()
	s106Match(t, guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", nil)
}
