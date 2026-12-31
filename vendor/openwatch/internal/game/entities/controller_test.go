// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a made entity's world answering no controller at all (ControllerOf always false), so its graphs' controller
// class (STUConfigVarGetEntityController) read a possessed-away body as its own controller while the bodies' graphs read the null entity.
func TestAMadeEntitysControllerIsTheHosts(t *testing.T) {
	t.Parallel()
	const body, pilot, mech = 0xA0000010, 0xA0000001, 0xA0000020
	set := &Set{cfg: Config{Controllers: func(entity uint32) (uint32, bool) {
		switch entity {
		case body:
			return 0, true
		case mech:
			return pilot, true
		}
		return 0, false
	}}}
	var w runtime.World = &entityWorld{set: set}
	ctl, ok := w.(runtime.Controlled)
	if !ok {
		t.Fatal("a made entity's world is no runtime.Controlled")
	}
	if _, isComp := w.(nodes.ComponentWorld); !isComp {
		t.Fatal("a made entity's world is no nodes.ComponentWorld")
	}
	for _, c := range []struct {
		entity, want uint32
		known        bool
	}{{body, 0, true}, {mech, pilot, true}, {0xA0000030, 0, false}} {
		if got, known := ctl.ControllerOf(c.entity); got != c.want || known != c.known {
			t.Errorf("ControllerOf(%#x) = %#x, %v; want %#x, %v", c.entity, got, known, c.want, c.known)
		}
	}
	// with no host answer the class keeps its reading of the entity itself
	if _, known := (&entityWorld{set: &Set{}}).ControllerOf(body); known {
		t.Error("a set with no Controllers said it knew a controller")
	}
}

func TestMadeHeroRunsItsConfiguredController(t *testing.T) {
	const pawnDef, controllerDef = uint64(0x0400000000000ABC), uint64(0x0400000000000ABD)
	store, err := graph.Parse([]byte(`{"graphs":[],"entities":{"0x0400000000000ABC":{"graphs":[],"components":[]},"0x0400000000000ABD":{"graphs":[],"components":["STUAIBehaviorComponent"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	set := New(Config{Graphs: store, Names: scripttest.Names(), Registry: nodes.New()}, 0)
	id, ok := set.MakeEntity(nodes.Making{Definition: pawnDef, Controller: controllerDef})
	if !ok {
		t.Fatal("the configured pawn was not made")
	}
	controller := set.controllerOf(id)
	if controller == nil || controller.Definition != controllerDef || controller.Pawn != id {
		t.Fatalf("configured AI controller %+v for pawn %X", controller, id)
	}
	set.cfg.Life, set.frame = 1, 2
	if why, ended := set.over(controller); ended {
		t.Fatalf("live pawn lost its controller to a default lifetime: %s", why)
	}
	set.Clear()
	if len(set.Entities()) != 0 {
		t.Fatal("clearing the match retained its AI controller")
	}
}

// A list Entities gave stays as it was while the entities of it are made and go, and the next one has the change.
func TestAGivenListOfEntitiesStays(t *testing.T) {
	const definition = uint64(0x0400000000000ABC)
	store, err := graph.Parse([]byte(`{"graphs":[],"entities":{"0x0400000000000ABC":{"graphs":[],"components":[]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	set := New(Config{Graphs: store, Names: scripttest.Names(), Registry: nodes.New()}, 0)
	for range 3 {
		if _, ok := set.MakeEntity(nodes.Making{Definition: definition}); !ok {
			t.Fatal("the entity was not made")
		}
	}
	given := set.Entities()
	want := slices.Clone(given)
	for i, e := range given {
		set.remove(e, "test")
		if got := len(set.Entities()); got != len(want)-1-i {
			t.Errorf("%d entities after %d went", got, i+1)
		}
	}
	if !slices.Equal(given, want) {
		t.Error("the given list changed while its entities went")
	}
}
