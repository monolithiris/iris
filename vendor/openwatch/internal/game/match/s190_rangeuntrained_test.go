// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/gamehost"
)

// The training gate keeps the normal hero select for a player who finished the guide.
func TestTheRangeOpensHeroSelectForATrainedPlayer(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	p := a.add(gamehost.PlayerSpec{Account: 1, Name: "A", Hero: heroGUID(t, a.m.deps, "Tracer")})
	box := &testBox{clock: &a.tick, stock: stockChecker(a.t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: a.t}
	p.Attach(box)
	a.boxes[p] = box
	a.spawn(p)
	a.run(5)
	if p.controller == nil || !a.m.controllerFromGraph() {
		t.Fatal("the Range's controller does not run from its graph 0x13C1")
	}
	if p.hasBody {
		t.Fatalf("the trained player has a body (%s) before any pick", p.hero.Name)
	}
	open := ids.Default().Var("heroselect.open")
	if v := p.controller.Comp.EntityVar(open, false); v == nil || !expr.Truthy(v.Value()) || p.controller.NotSent(open) {
		t.Errorf("the hero select's open flag v%d is not on and sent at the Range's join", open)
	}
	want := heroGUID(t, a.m.deps, "Reinhardt")
	a.pick(p, want)
	for i := 0; i < 10*62 && !p.hasBody; i++ {
		a.step()
	}
	if !p.hasBody || p.hero.GUID != want {
		t.Fatalf("after the pick: body %v hero %X, want %X", p.hasBody, p.hero.GUID, want)
	}
}

func TestTheRangeStartsTheGuideForAnUntrainedSoloPlayer(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil))
	p := a.joinWithSpec(gamehost.PlayerSpec{Account: 1, Name: "A", Untrained: true, Hero: heroGUID(t, a.m.deps, "Tracer")})
	a.spawn(p)
	a.run(10)
	if soldier := heroGUID(t, a.m.deps, "Soldier: 76"); !p.hasBody || p.hero.GUID != soldier {
		t.Fatalf("guided startup spawned %X (body %t), want %X", p.hero.GUID, p.hasBody, soldier)
	}
	if mode := a.m.modePlay.mode; mode == nil || mode.Comp.Running(announcerGraph) == nil {
		t.Fatal("the Range did not start its guide")
	}
	if sub := p.controller.Comp.Running(0x292E); sub == nil {
		t.Fatal("the controller did not start the guide's hero select messages")
	}
}

func TestTheRangeGuideOpensItsDoorsAfterHeroSelect(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil))
	p := a.joinWithSpec(gamehost.PlayerSpec{Account: 1, Name: "A", Untrained: true})
	a.spawn(p)
	a.run(20)
	sub := p.controller.Comp.Running(0x292E)
	if sub == nil {
		t.Fatal("no hero select training instance")
	}
	// Open hero select, hover another hero, open and close its details, then pick it.
	a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessageOpenOrClose, openBag(true), screenInstance(p)), a.now)
	a.run(1)
	want := heroGUID(t, a.m.deps, "Reinhardt")
	a.m.GameMessage(p, gameMessageTo(p.entity, 0x0240000000001370, heroselect.PickBag(want), sub.ID), a.now)
	a.run(1)
	for _, details := range []byte{1, 0} {
		bag := append([]byte{0, 0, 0, 0, 1, 3, 0x39, 0x03, 1, details}, make([]byte, 8)...)
		a.m.GameMessage(p, gameMessageTo(p.entity, 0x0240000000001373, bag, sub.ID), a.now)
		a.run(1)
	}
	a.pick(p, want)
	a.run(15)
	if p.refused.total != 0 {
		t.Errorf("the controller refused %d training messages", p.refused.total)
	}
	if !a.m.modePlay.mode.Raised(0x0240000000000702) {
		t.Fatalf("the guide left the doors shut. Guide: %v. Mode: %v", a.stepStates(announcerGraph), a.stepStates(0x13C0))
	}
	if p.untrained || !p.hasBody || p.hero.GUID != want {
		t.Fatalf("after the guide: untrained %t, body %t, hero %X, want %X", p.untrained, p.hasBody, p.hero.GUID, want)
	}
	reports := a.m.TakeProgress()
	if len(reports) != 1 || reports[0].Account != p.account || reports[0].Match != a.m.id || !reports[0].HeroSwitchTrainingDone {
		t.Fatalf("the guide reported %+v, want one completion for the player", reports)
	}
	a.run(2)
	if again := a.m.TakeProgress(); len(again) != 0 {
		t.Fatalf("the guide reported completion again: %+v", again)
	}
}
