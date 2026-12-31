// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"slices"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// The AI controllers of the units as a client is sent them, on both unit paths (an AI player of a unit hero: Retribution, Storm
// Rising's spawn jobs; a made body on its controller: the earlier restoration). The client names and portrays a dead
// unit in the kill feed through its body's controller: 0x0C18 (every unit body) sends 0x765 at the body's death when #10155 is
// false, the mode's 0x0DEA n4 takes it and looks the victim up as #11866 = DB742151(body), the possessor table, then
// GetEntityName and
// GetHeroIcon(GetEntityHero). The client files that table only from component 44's
// "after a field" listener (which compares the new primary slot with the held one and sets the
// body's possessor 43), run by the update walker and never by a create.

// sentCreate is an entity's create as the client read it, with the place in the outbox it went at; nil when none went.
type sentCreate struct {
	at     int
	create *servertest.Create
}

// creates are the creates the viewer's client was sent, by entity: the last one of each.
func creates(t *testing.T, box *testBox) map[uint32]sentCreate {
	t.Helper()
	out := map[uint32]sentCreate{}
	for i, u := range box.entities {
		raw := box.records[u]
		if u.Op != world.OpCreate || raw == nil {
			continue
		}
		c, err := servertest.ReadCreate(raw)
		if err != nil {
			t.Fatalf("the create of %08X does not read: %v", u.Entity, err)
		}
		out[u.Entity] = sentCreate{i, c}
	}
	return out
}

// possessorLink is an entry the client's possessor table got: the controller and the place in the outbox of the update that
// filed it.
type possessorLink struct {
	controller uint32
	at         int
}

// clientPossessors is the viewer's client's possessor table (body -> controller), as the client builds it from what it was sent
// (possessorModel). The box must keep its records (viewOf).
func clientPossessors(t testing.TB, box *testBox) map[uint32]possessorLink {
	t.Helper()
	return (&possessorModel{}).take(t, box)
}

// possessorModel builds a client's possessor table from what it was sent, update by update: a create sets an entity's 44 slots
// and files nothing; an update of 44 whose primary slot (field 2) differs from the slot the entity held files table[primary] =
// the entity.
type possessorModel struct {
	slots map[uint32]uint32
	table map[uint32]possessorLink
	read  int // the box's updates taken
}

// take applies the box's updates sent since the last call and returns the table.
func (pm *possessorModel) take(t testing.TB, box *testBox) map[uint32]possessorLink {
	t.Helper()
	if pm.slots == nil {
		pm.slots, pm.table = map[uint32]uint32{}, map[uint32]possessorLink{}
	}
	for ; pm.read < len(box.entities); pm.read++ {
		u := box.entities[pm.read]
		raw := box.records[u]
		switch {
		case u.Op == world.OpDestroy:
			delete(pm.slots, u.Entity)
		case u.Op == world.OpCreate && raw != nil:
			c, err := servertest.ReadCreate(raw)
			if err != nil {
				t.Fatalf("the create of %08X does not read: %v", u.Entity, err)
			}
			pm.slots[u.Entity] = possessorSlot(c.Components)
		case u.Op == world.OpUpdate && raw != nil:
			comps, err := servertest.ReadUpdate(raw)
			if err != nil {
				t.Fatalf("an update of %08X does not read: %v", u.Entity, err)
			}
			if _, ok := comps[44][2]; !ok {
				continue
			}
			if primary := possessorSlot(comps); primary != pm.slots[u.Entity] {
				pm.slots[u.Entity] = primary
				if primary != 0 {
					pm.table[primary] = possessorLink{u.Entity, pm.read}
				}
			}
		}
	}
	return pm.table
}

// possessorSlot is the primary slot (field 2) of the components' 44; 0 when they hold none.
func possessorSlot(c servertest.Components) uint32 {
	if v, ok := c[44][2]; ok {
		if n, ok := v.(uint64); ok {
			return uint32(n)
		}
	}
	return 0
}

// checkUnitShown checks what the viewer's client was sent of a unit: its body's create as a unit's body is made (the body
// definition, components 26 and 51 only: what draws it), its AI controller's create (the controller definition the body names,
// no 29, no 44; for an AI player of a hero, 75 and 92 = the hero; hero 0 checks neither), then the controller's 44 naming the body by an update after both creates, which files
// the client's possessor table; and no statescript of the controller, whose graphs (0x0D80 n20, 0x142A n20, 0x0E5C n9: the hide
// flag #10147 the body's 0x0E5E mirrors) run on the server only.
func checkUnitShown(t *testing.T, a *bench, box *testBox, name string, body, controller uint32, bodyDefinition, hero uint64) {
	t.Helper()
	want := a.m.deps.Graphs.Bodies()[bodyDefinition].Controller
	if want == 0 {
		t.Fatalf("%s: the body definition %X names no controller", name, bodyDefinition)
	}
	sent := creates(t, box)
	b, c := sent[body], sent[controller]
	if b.create == nil || b.create.Definition != bodyDefinition {
		t.Fatalf("%s: body %08X create %+v, want definition %X", name, body, b.create, bodyDefinition)
	}
	if got := slices.Sorted(maps.Keys(b.create.Components)); !slices.Equal(got, []int{26, 51}) {
		t.Errorf("%s: the body's create carries components %v, want 26 and 51 as before", name, got)
	}
	if c.create == nil || c.create.Definition != want {
		t.Fatalf("%s: controller %08X create %+v, want definition %X", name, controller, c.create, want)
	}
	for index, field := range map[int]int{75: 0, 92: 0} {
		if v, ok := c.create.Components[index][field]; hero != 0 && (!ok || v != hero) {
			t.Errorf("%s: the controller's component %d field %d is %v, want the hero %X", name, index, field, v, hero)
		}
	}
	for _, index := range []int{29, 44} {
		if _, ok := c.create.Components[index]; ok {
			t.Errorf("%s: the controller's create carries component %d", name, index)
		}
	}
	link, ok := clientPossessors(t, box)[body]
	if !ok || link.controller != controller {
		t.Fatalf("%s: the client's possessor table holds %+v for the body %08X (filed %v), want its controller %08X", name, link,
			body, ok, controller)
	}
	if link.at < b.at || link.at < c.at {
		t.Errorf("%s: the 44 update at %d, the body's create at %d, the controller's at %d: want the update after both", name,
			link.at, b.at, c.at)
	}
	for _, u := range box.entities {
		if u.Entity == controller && u.Chunk != nil {
			t.Fatalf("%s: the client was sent a statescript chunk of the controller %08X", name, controller)
		}
	}
}

// Catches: the kill feed's victim half blank for a unit the spawn service makes, now a made body on its made controller. Storm
// Rising's Heavy Assault (its special): its body's 0x0C18 state 8 begins on the client at its death, after the client has its
// controller's create with 75 and 92 (the name and the portrait) and the possessor link of 44 by an update, which stays past the
// death's updates. Its Trooper posts no line (#10155 1).
func TestAStormRisingSpecialsDeathFindsItsMadeControllerOnTheClient(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	p := players[0]
	view := viewOf(t, a, p)
	a.onTick = func() { a.keepAlive(players) }
	a.stormToPlay(players)
	at := p.feet()
	special := a.stormMake(guidname.HeroHeavyAssault, [3]float64{at[0] + 20, at[1], at[2]}, at)
	trooper := a.stormMake(guidname.HeroTrooper, [3]float64{at[0] + 20, at[1], at[2] + 3}, at)
	if special == nil || trooper == nil {
		t.Fatal("no Heavy Assault or Trooper")
	}
	liveAcked(a, 1, p)
	for _, c := range []struct {
		u    *entities.Entity
		post bool
	}{{special, true}, {trooper, false}} {
		if got, ok := feedHeld(a, c.u.Definition); !ok || got == c.post {
			t.Fatalf("%s: the data's #10155 on 0x0C18 is %v (set %v), want %v", c.u.Name(), got, ok, !c.post)
		}
	}
	box := a.boxes[p]
	link, ok := clientPossessors(t, box)[special.ID]
	controller := a.unitControl(special)
	if !ok || controller == nil || link.controller != controller.ID {
		t.Fatalf("the client's possessor table holds %+v (filed %v) for the Heavy Assault's body", link, ok)
	}
	c := creates(t, box)[controller.ID]
	if c.create == nil {
		t.Fatal("the client has no create of the Heavy Assault's controller")
	}
	for _, index := range []int{75, 92} {
		if v, ok := c.create.Components[index][0]; !ok || v != uint64(guidname.HeroHeavyAssault) {
			t.Errorf("the controller's component %d field 0 is %v, want the hero %X", index, v, guidname.HeroHeavyAssault)
		}
	}
	died := len(box.entities)
	a.m.scriptHealth(special.ID, -1e6)
	a.m.scriptHealth(trooper.ID, -1e6)
	liveAcked(a, 1, p)
	if edges := view.Edges(trooper.ID, 0x0C18, 8); len(edges) != 0 {
		t.Errorf("the Trooper's 0x0C18 state 8 (the kill feed line) changed on the client: %+v", edges)
	}
	edges := view.Edges(special.ID, 0x0C18, 8)
	if len(edges) == 0 || !edges[0].On {
		t.Fatalf("the Heavy Assault's 0x0C18 state 8 never began on the client: %+v", edges)
	}
	if link := clientPossessors(t, box)[special.ID]; link.at >= died {
		t.Errorf("the Heavy Assault's possessor link went at %d, after the death's updates from %d", link.at, died)
	}
}

// feedHeld is #10155 of a body definition's 0x0C18 (its graph override), which keeps 0x0C18's kill feed line from beginning.
func feedHeld(a *bench, body uint64) (bool, bool) {
	for _, g := range a.m.deps.Graphs.Entities()[body].Graphs {
		if g.Graph != 0x0C18 {
			continue
		}
		for _, v := range entities.Overrides(g, nil, a.m.deps.Names) {
			if v.ID == 10155 {
				return expr.Truthy(v.Value), true
			}
		}
		return false, true // the schema's default
	}
	return false, false
}

// earlierUprisingBench is Uprising as a server runs it (the earlier restoration, Match.earlier) without the map's
// collision, with one player of team 0 who has spawned.
func earlierUprisingBench(t *testing.T) (*bench, *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRowArchives, guidname.ModeUprising, "Uprising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Uprising")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	a.m = New(&deps, game, guidname.CardUprisingStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	if !a.m.earlier() {
		t.Fatal("the bench does not run the earlier restoration")
	}
	p := a.join(1, "A", 0)
	a.spawn(p)
	return a, p
}

// Catches: a made unit's controller naming its body in component 44 inside its create, which files no possessor entry on the
// client (the earlier restoration's units: no body -> controller link, so no kill feed victim and no controller for the
// body's graphs on the client). A Nulltrooper made as 0x0D1C n13 makes it (0x184A on its controller 0x184B) must reach the
// viewer's client as its body (unchanged) and its controller named by 44 by an update.
func TestAMadeUnitsControllerNamesItsBodyByAnUpdate(t *testing.T) {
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
	checkUnitShown(t, a, a.boxes[p], "Nulltrooper", body, controller, nulltrooper, 0)
}
