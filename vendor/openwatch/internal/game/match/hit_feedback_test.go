// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

func TestBioticRifleImpactEffectsReachTheirViewers(t *testing.T) {
	t.Parallel()
	const impact = 0xB95
	for _, shot := range []struct {
		name                string
		scope, team         int
		shooter, target     int
		world, shooterSound int
	}{
		{name: "unscoped damage", team: 1, shooter: 30, target: 13, world: 7, shooterSound: 120},
		{name: "scoped damage", scope: btnSecondary, team: 1, shooter: 30, target: 13, world: 7, shooterSound: 120},
		{name: "unscoped heal", shooter: 24, target: 12, world: 11},
		{name: "scoped heal", scope: btnSecondary, shooter: 24, target: 12, world: 11},
	} {
		t.Run(shot.name, func(t *testing.T) {
			sizes := [2]int{2, 2}
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = stageLibrary(t, practice(sizes)) },
				sceneHero{"Ana", guidname.HeroAna, 0}, sceneHero{"Target", guidname.HeroZarya, shot.team},
				sceneHero{"Observer", guidname.HeroSoldier76, 1})
			ana, target, observer := s.order[0], s.order[1], s.order[2]
			outOfSpawnRoom(ana)
			here := ana.mover.Position
			target.mover.Relocate([3]float64{here[0], here[1], here[2] + 3})
			observer.mover.Relocate([3]float64{here[0] + 4, here[1], here[2] + 3})
			shooterView := newRemoteView(t, s.a, ana, target.Body(), guidname.HeroZarya)
			shooterOwn := newRemoteView(t, s.a, ana, ana.Body(), guidname.HeroAna)
			targetOwn := newRemoteView(t, s.a, target, target.Body(), guidname.HeroZarya)
			observerView := newRemoteView(t, s.a, observer, target.Body(), guidname.HeroZarya)
			g := s.a.m.deps.Graphs.Graph(impact)
			shooterView.frame = func(_ int, f *decode.Frame) {
				for _, run := range f.Runs {
					if shooterView.client.Instances[run.Instance] == impact && run.Node == g.Node(shot.shooter).RID {
						if got := shooterView.client.Vars[[2]int{run.Instance, 40}]; got != (expr.Entity{ID: ana.Body()}) {
							t.Errorf("shooter impact n%d has attachment #40 = %v, want Ana %08X", shot.shooter, got, ana.Body())
						}
					}
				}
			}
			worldSeen := [3]bool{}
			worldViews := []*remoteView{shooterView, targetOwn, observerView}
			worldState := g.Node(shot.world).State
			s.a.onTick = func() {
				shooterOwn.take(s.a.tick)
				for i, view := range worldViews {
					view.take(s.a.tick)
					for id, index := range view.client.Instances {
						if index == impact && view.client.States[[2]int{id, worldState}] {
							worldSeen[i] = true
						}
					}
				}
			}
			served := map[int]int{}
			next := target.bodyScript.Comp.Ran
			target.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
				if next != nil {
					next(inst, node)
				}
				if inst.Graph.Index != impact || node.Class != "STUStatescriptActionEffect" {
					return
				}
				served[node.Pos]++
				if node.Pos == shot.shooter {
					if v := inst.Evaluate(node.Field("m_parentEntity"), nil); v != (expr.Entity{ID: ana.Body()}) {
						t.Errorf("impact source n%d attaches to %v, want Ana %08X", node.Pos, v, ana.Body())
					}
				}
			}
			s.drive(0.5, actor{ana, steady(input{buttons: shot.scope, held: true})})
			if !s.a.m.combat.Observers().Has(ana, target.Body()) ||
				!s.a.m.combat.Observers().Has(observer, target.Body()) {
				t.Fatal("the shooter and observer need the target's body")
			}
			if shot.team == 0 {
				s.a.m.combat.LowerTo(target.Body(), 0.4)
			}
			healthBefore := healthOf(s, target)
			noticeStart := len(s.a.boxes[ana].reliable)
			for range 2 {
				s.drive(0.02, actor{ana, steady(input{buttons: shot.scope | btnPrimary, held: true})})
				s.drive(0.88, actor{ana, steady(input{buttons: shot.scope, held: true})})
			}
			delta := healthOf(s, target) - healthBefore
			wantDelta := 140.0
			if shot.team == 1 {
				wantDelta = -wantDelta
			}
			if math.Abs(delta-wantDelta) > 1e-4 {
				t.Errorf("target health changed by %v, want %v", delta, wantDelta)
			}
			if hit := slices.Contains(s.a.boxes[ana].reliable[noticeStart:], uint32(combat.HitMessage)); hit != (shot.team == 1) {
				t.Errorf("shooter damage notice present = %t", hit)
			}
			for _, pos := range []int{shot.shooter, shot.target} {
				if n := served[pos]; n != 2 {
					t.Errorf("server ran impact n%d %d times, want once per shot", pos, n)
				}
			}
			if got := shooterView.ran[[2]int{impact, shot.shooter}]; len(got) != 2 {
				t.Errorf("shooter received impact n%d at %v, want it once per shot", shot.shooter, got)
			}
			if got := targetOwn.ran[[2]int{impact, shot.target}]; len(got) != 2 {
				t.Errorf("target received impact n%d at %v, want it once per shot", shot.target, got)
			}
			if got := shooterView.ran[[2]int{impact, shot.target}]; len(got) != 0 {
				t.Errorf("shooter received the target's private impact at %v", got)
			}
			if got := targetOwn.ran[[2]int{impact, shot.shooter}]; len(got) != 0 {
				t.Errorf("target received the shooter's private impact at %v", got)
			}
			for i, name := range []string{"shooter", "target", "observer"} {
				if !worldSeen[i] {
					t.Errorf("%s received no world effect state from n%d", name, shot.world)
				}
			}
			for _, pos := range []int{shot.shooter, shot.target} {
				if got := observerView.ran[[2]int{impact, pos}]; len(got) != 0 {
					t.Errorf("observer received first-person impact n%d at %v", pos, got)
				}
			}
			if got := shooterOwn.ran[[2]int{0x1C7, shot.shooterSound}]; (len(got) > 0) != (shot.shooterSound != 0) {
				t.Errorf("shooter received damage sound at %v", got)
			}
		})
	}
}

func TestBioticGraspImpactReachesTheVictim(t *testing.T) {
	t.Parallel()
	const grasp, impact = 0xF76, 152
	s := newSceneTuned(t, [2]int{1, 2}, nil, sceneHero{"Moira", guidname.HeroMoira, 0},
		sceneHero{"Target", tankHero, 1}, sceneHero{"Observer", tankHero, 1})
	moira, victim, observer := s.order[0], s.order[1], s.order[2]
	s.placeFrom(moira, moira, [3]float64{0, 0, 30})
	s.placeFrom(victim, moira, [3]float64{0, 0, 8})
	s.placeFrom(observer, moira, [3]float64{10, 0, 8})
	victimView := newRemoteView(t, s.a, victim, moira.Body(), guidname.HeroMoira)
	observerView := newRemoteView(t, s.a, observer, moira.Body(), guidname.HeroMoira)
	n := s.a.m.deps.Graphs.Graph(grasp).Node(impact)
	victimView.frame = func(_ int, f *decode.Frame) {
		for _, run := range f.Runs {
			if victimView.client.Instances[run.Instance] == grasp && run.Node == n.RID {
				got := expr.ToEntity(victimView.client.Vars[[2]int{run.Instance, 375}])
				if got != victim.Body() {
					t.Errorf("Biotic Grasp impact attachment = %08X, want %08X", got, victim.Body())
				}
			}
		}
	}
	s.a.onTick = func() {
		victimView.take(s.a.tick)
		observerView.take(s.a.tick)
	}
	s.drive(0.4, actor{moira, steady(input{})}, actor{victim, steady(input{})}, actor{observer, steady(input{})})
	before := healthOf(s, victim)
	yaw, pitch, _ := toward(moira, [3]float64{victim.mover.Position[0], victim.mover.Position[1] + 1, victim.mover.Position[2]})
	s.drive(0.5, actor{moira, steady(input{buttons: btnSecondary, held: true, yaw: yaw, pitch: pitch})},
		actor{victim, steady(input{})}, actor{observer, steady(input{})})
	if healthOf(s, victim) >= before {
		t.Fatal("Biotic Grasp did not damage its target")
	}
	if got := victimView.ran[[2]int{grasp, impact}]; len(got) != 1 {
		t.Errorf("victim received Moira's impact at %v, want it once", got)
	}
	if got := observerView.ran[[2]int{grasp, impact}]; len(got) != 0 {
		t.Errorf("observer received Moira's private impact at %v", got)
	}
}
