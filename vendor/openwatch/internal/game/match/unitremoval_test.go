// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
)

// unitBodyGraph is the unit body's graph whose death branch takes the dead unit away (0x0E62 n9 -> n8 -> n7 or n88 -> n89 ->
// n6 -> n92).
const unitBodyGraph = 0xE62

// uprisingMadeBench is Uprising on the earlier restoration (Match.earlier), whose units are made bodies on their own AI
// controllers, with no map collision.
func uprisingMadeBench(t *testing.T) (*bench, *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRowArchives, guidname.ModeUprising, "Uprising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Uprising")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	a.m = New(&deps, game, guidname.CardUprisingStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	if !a.m.earlier() {
		t.Fatal("the bench does not run the earlier restoration")
	}
	return a, p
}

// Catches: a dead made unit body taken away at its health component's m_deathCleanupTime (7.5 s, the made set's dead time,
// INFERRED from a field the client has no reader of) before its own graph's destroy: 0x0E62 destroys the Nulltrooper's body
// (n6) and its controller (n92) 8 s after the death (n7).
func TestADeadMadeUnitIsTakenAwayByItsBodyGraphAfterEightSeconds(t *testing.T) {
	a, _ := uprisingMadeBench(t)
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x040000000000184A, Maker: GameModeEntity, HasTeam: true, Team: 1})
	if !ok {
		t.Fatal("no Nulltrooper")
	}
	var controller uint32
	for _, e := range a.m.made.Entities() {
		if e.Pawn == id {
			controller = e.ID
		}
	}
	if controller == 0 {
		t.Fatal("the Nulltrooper has no controller")
	}
	a.run(1)
	body := a.m.made.Get(id)
	if body == nil || body.Script() == nil || body.Script().Comp.Running(unitBodyGraph) == nil {
		t.Fatal("the Nulltrooper does not run 0x0E62")
	}
	a.m.combat.ScriptHealth(id, -10000)
	a.run(0.016)
	if !body.Died() {
		t.Fatal("the Nulltrooper did not die")
	}
	died := a.m.now
	for a.m.now < died+7.9 {
		a.run(0.016)
		if body.Gone() {
			t.Fatalf("the Nulltrooper went %.3f s after its death, before its graph's 8 s", a.m.now-died)
		}
	}
	for !body.Gone() && a.m.now < died+12 {
		a.run(0.016)
	}
	if !body.Gone() {
		t.Fatal("12 s after its death the Nulltrooper is still there")
	}
	if gone := a.m.now - died; gone > 8.1 {
		t.Errorf("the Nulltrooper went %.3f s after its death, want 8 s (0x0E62 n7)", gone)
	}
	if a.m.made.Get(controller) != nil {
		t.Error("the controller stayed after its body went (0x0E62 n92)")
	}
}
