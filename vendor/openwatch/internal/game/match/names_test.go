// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// Catches: a made unit's AI controller (the earlier path's units) created with no component at all, so the client's
// STUAIBot (92, built from the definition) held hero 0 at +0xD8 and its naming service wrote no name: the plate's
// name GetEntityName(DB742151(body)) (0x0D24 #17476) and the kill feed's victim name were empty. The controller must carry
// its pawn's hero in 75 and 92, as an AI player's controller does (aiControllerCreate).
func TestAMadeUnitsControllerCarriesItsBodysHero(t *testing.T) {
	a, p := earlierUprisingBench(t)
	viewOf(t, a, p)
	a.ackDelay(p, pingTrip, nil) // the 44 waits for the client to have the body's first statescript frame
	at := p.feet()
	const nulltrooper = 0x040000000000184A
	hero := a.m.deps.Graphs.Bodies()[nulltrooper].Hero
	if hero == 0 {
		t.Fatal("the Nulltrooper's body names no hero")
	}
	body, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: nulltrooper, Maker: GameModeEntity, HasTeam: true, Team: 1,
		Position: expr.Vec3{X: at[0] + 20, Y: at[1], Z: at[2]}})
	if !ok {
		t.Fatal("no Nulltrooper")
	}
	var controller uint32
	for _, e := range a.m.made.Entities() {
		if e.Pawn == body {
			controller = e.ID
		}
	}
	if controller == 0 {
		t.Fatal("the Nulltrooper has no controller")
	}
	a.run(1)
	checkUnitShown(t, a, a.boxes[p], "Nulltrooper", body, controller, nulltrooper, hero)
	if c := creates(t, a.boxes[p])[controller]; c.create != nil {
		if _, ok := c.create.Components[75]; !ok {
			t.Errorf("the controller's create carries no component 75")
		}
		if _, ok := c.create.Components[92]; !ok {
			t.Errorf("the controller's create carries no component 92")
		}
	}
}

// plateRead checks, for one unit, that everything the client's plate path reads to name and bar the unit is in what the viewer's
// client was sent, read with the tree's readers of the wire: the body's create with its health (51, the bar's UXHealth data,
// 0x0D24 state 51); the body's entry in the client's possessor table (the plate's name binding 0x1D0 = #17476 =
// GetEntityName(DB742151(body)), 0x0D24 Stack_48/Stack_34); that controller's create with 92 holding a hero whose record has
// a name text, the name the data gives the body; the plate graph 0x0D24 running on the
// body; and no name of the server's own in 0x0D24's #8812, which would come before the controller's.
func plateRead(t *testing.T, a *bench, box *testBox, what string, body, bodyDefinition uint64, bodyID uint32) {
	t.Helper()
	sent := creates(t, box)
	b := sent[bodyID]
	if b.create == nil || b.create.Definition != bodyDefinition {
		t.Fatalf("%s: the client has no create of the body %08X", what, bodyID)
	}
	if b.create.Flags&world.PlayerPath != 0 {
		t.Errorf("%s: create flags %02X give the body its own controller", what, b.create.Flags)
	}
	if b.create.Movement == nil {
		t.Errorf("%s: the body's create carries no movement state", what)
	}
	if _, ok := b.create.Components[51]; !ok {
		t.Errorf("%s: the body's create carries no health (51)", what)
	}
	link, ok := clientPossessors(t, box)[bodyID]
	if !ok {
		t.Fatalf("%s: the client's possessor table holds nothing for the body %08X", what, bodyID)
	}
	c := sent[link.controller]
	if c.create == nil {
		t.Fatalf("%s: the client has no create of the controller %08X", what, link.controller)
	}
	hero, _ := c.create.Components[92][0].(uint64)
	name, known := a.m.heroName(hero)
	if want := a.m.deps.Graphs.Bodies()[body].Name; !known || name == "" || name != want {
		t.Errorf("%s: the controller's 92 hero %X names %q (known %t), want the body's name %q", what, hero, name, known, want)
	}
	script := a.m.scriptOf(bodyID)
	if script == nil || script.Comp.Running(0xD24) == nil {
		t.Fatalf("%s: the body runs no plate graph 0x0D24", what)
	}
	if v := script.Comp.Running(0xD24).FindVar(expr.InstanceScope, 0x226C, false); v != nil && v.Value() != nil {
		t.Errorf("%s: 0x0D24's #8812 holds %v, a name the server wrote", what, v.Value())
	}
}

// Catches: a unit named on its plate by a hand copy of names (archives.nameTexts written into 0x0D24 #8812 for Retribution's
// units) and not at all on the earlier path (its controller's 92 held no hero). Now the client names every unit from what it is
// sent: its body's controller through the possessor table and that controller's 92 hero, for a made body (Uprising's
// Nulltrooper; Storm Rising's units, which its spawn service makes by the one maker: a garage unit of 0x1B31's first request).
func TestEveryUnitsPlateNameIsInWhatItsClientIsSent(t *testing.T) {
	t.Run("made body", func(t *testing.T) {
		a, p := earlierUprisingBench(t)
		viewOf(t, a, p)
		a.ackDelay(p, pingTrip, nil) // the 44 waits for the client to have the body's first statescript frame
		at := p.feet()
		const nulltrooper = 0x040000000000184A
		body, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: nulltrooper, Maker: GameModeEntity, HasTeam: true, Team: 1,
			Position: expr.Vec3{X: at[0] + 20, Y: at[1], Z: at[2]}})
		if !ok {
			t.Fatal("no Nulltrooper")
		}
		a.run(2)
		plateRead(t, a, a.boxes[p], "Nulltrooper", nulltrooper, nulltrooper, body)
	})
	t.Run("storm rising's made unit", func(t *testing.T) {
		a, players := stormBench(t, stormStoryNormal, 1, false)
		p := players[0]
		viewOf(t, a, p)
		a.onTick = func() { a.keepAlive(players) }
		a.ackDelay(p, pingTrip, nil) // the 44 waits for the client to have the body's first statescript frame
		a.stormToPlay(players)
		a.run(2)
		units := a.stormUnits()
		if len(units) == 0 {
			t.Fatal("the spawn service made no unit")
		}
		u := units[0]
		a.live(0.5, p)
		plateRead(t, a, a.boxes[p], u.Name(), u.Definition, u.Definition, u.ID)
	})
}
