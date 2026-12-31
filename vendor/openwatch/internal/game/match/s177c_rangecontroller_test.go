// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

func TestThePracticeComputerKeepsItsMarkerOnTheConsole(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	player := a.join(1, "Player", 0)
	view := viewOf(t, a, player)
	a.ackDelay(player, 2, nil)

	const gallery = 0x265F
	var computer uint32
	var display int
	var position [3]float64
	for _, entity := range a.m.objects.All() {
		r := a.m.objects.Runner(entity)
		if inst := r.Comp.Running(gallery); inst != nil {
			computer, display, position = entity, inst.ID, r.Position
			break
		}
	}
	if computer == 0 {
		t.Fatal("the Practice Range computer has no gallery graph")
	}

	a.spawn(player)
	a.run(0.5)
	partner := newPartner(a.m)
	if partner == nil || !partner.hasBody {
		t.Fatal("the console did not spawn its initial training partner")
	}
	// Exercise the authored arrival effect on the partner even if it has
	// already finished when the player enters the Range.
	root := a.m.objects.Runner(computer).Comp.Instance(display)
	root.NodeState(root.Graph.Node(58)).Begin(0)
	a.pick(player, guidname.HeroSoldier76)
	a.run(0.5)
	if !player.hasBody {
		t.Fatal("the player did not spawn")
	}
	player.mover.Relocate([3]float64{position[0] + 0.5, position[1], position[2]})
	a.run(0.5)

	// The client-only marker entry n32 is in section 0. Only the computer
	// owns section 0, even while Tracer's arrival effect is running.
	for _, want := range []struct {
		entity  uint32
		section int
		state   int
	}{{computer, 0, 0}, {player.entity, 126, 6}, {player.body, 12, 1}, {partner.body, 197, 20}} {
		e := view.Entity(want.entity)
		if e == nil {
			t.Errorf("client has no entity %08X for gallery section %d", want.entity, want.section)
			continue
		}
		found := false
		for _, applied := range e.Applied {
			for _, inst := range applied.Frame.Instances {
				if !inst.Descriptor || inst.Graph != gallery {
					continue
				}
				found = true
				proxy := inst.IndexProxy
				if want.section == 0 {
					if proxy != nil {
						t.Errorf("the computer's gallery unexpectedly names a proxy: %+v", proxy)
					}
				} else if proxy == nil || proxy.Section != want.section || proxy.Entity != computer ||
					proxy.Instance != display || proxy.State != want.state {
					t.Errorf("gallery on %08X has proxy %+v, want section %d from computer %08X:%d state %d",
						want.entity, proxy, want.section, computer, display, want.state)
				}
			}
		}
		if !found {
			t.Errorf("client received no gallery descriptor on %08X for section %d", want.entity, want.section)
		}
	}

	if !a.m.combat.Kill(partner, player) {
		t.Fatal("the training partner survived the hit")
	}
	a.run(0.2)
	if !view.Exists(computer) || view.Instance(computer, gallery) != display {
		t.Fatal("the client lost the computer's display when the partner died")
	}
}

func TestThePracticeComputerDoesNotSendItsGalleryToTheTrainingPartner(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	p := a.join(1, "Player", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, 2, nil)
	a.spawn(p)
	a.run(3)
	partner := newPartner(a.m)
	if partner == nil || !view.Exists(partner.body) || !view.Exists(partner.entity) {
		t.Fatal("the viewer did not receive the training partner and its body")
	}

	const gallery = 0x265F
	if view.Instance(p.entity, gallery) == 0 {
		t.Error("the actual player did not receive the gallery")
	}
	foundConsole := false
	for _, entity := range a.m.objects.All() {
		r := a.m.objects.Runner(entity)
		if r.Comp != nil && r.Comp.Running(gallery) != nil && view.Instance(entity, gallery) != 0 {
			foundConsole = true
		}
	}
	if !foundConsole {
		t.Error("the client did not receive the console's original graph")
	}
	for _, entity := range []uint32{partner.entity, partner.body} {
		if id := view.Instance(entity, gallery); id != 0 {
			t.Errorf("the training partner's entity %08X received gallery instance %d", entity, id)
		}
	}
	for _, inst := range partner.bodyScript.Comp.Instances() {
		if inst.Graph != nil && inst.Graph.Index == gallery {
			t.Errorf("the training partner's body hosts gallery section %d", inst.Section)
		}
	}
}

// Catches: the Practice Range computer's gallery (0x265F section 126, n352) never showing after H. Its per-target child targets
// the game's participants (STUConfigVarGameParticipantsList: the controllers), and its client-only n345 shows the gallery only where
// GetOwner==GetLocalPlayer, GetOwner being the host entity of the instance's component. The client hosts
// the child where the server's frames put it; with the Range's hand-written controller frame the server made it on the body, so
// the client's GetOwner was the body and n345 stayed false. With the controller run from 0x13C1 the child is made on the player's
// controller (A0000100) and goes in its frames.
func TestTheComputersGalleryChildIsOnThePlayersController(t *testing.T) {
	t.Parallel()
	s, p, _, _, _, _ := atTheComputer(t)
	if p.controller == nil || !s.a.m.controllerFromGraph() {
		t.Fatal("the Range's controller does not run from its graph 0x13C1")
	}
	found := false
	for _, inst := range p.controller.Comp.Instances() {
		if inst.Graph == nil || inst.Graph.Index != 0x265F || inst.Section != 126 {
			continue
		}
		found = true
		if v := inst.Context(nil).Owner(); v != (expr.Entity{ID: p.entity}) {
			t.Errorf("the gallery child's GetOwner is %v, want the player's controller %08X (GetLocalPlayer)", v, p.entity)
		}
	}
	if !found {
		t.Fatalf("no 0x265F section-126 instance on the player's controller %08X", p.entity)
	}
	if p.bodyScript != nil {
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph != nil && inst.Graph.Index == 0x265F && inst.Section == 126 {
				t.Errorf("the gallery child is also on the body (inst %d), whose GetOwner is not the local player", inst.ID)
			}
		}
	}
}
