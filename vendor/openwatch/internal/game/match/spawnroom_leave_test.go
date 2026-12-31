// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// outOfTheRoom is a Temple of Anubis Assault bench of two players on the charge hero with the first one's living body moved 25 m
// out of its team's room, and the place in the room it stood on.
func outOfTheRoom(t *testing.T) (a *bench, p, q *Player, home [3]float64) {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Temple of Anubis in the map table")
	}
	a = newBenchWith(t, game, nil)
	p, q = a.join(1, "blue", 0), a.join(2, "red", 1)
	a.spawn(p)
	a.spawn(q)
	a.pick(p, chargeHero)
	a.pick(q, chargeHero)
	for i := 0; i < 60*62 && !(p.hasBody && q.hasBody); i++ {
		a.step()
	}
	if !p.hasBody || !a.m.inServedRoom(p.team, p.mover.Position) {
		t.Skip("the first body is not in its team's room")
	}
	a.run(1)
	home = p.mover.Position
	if err := a.m.Teleport(p, [3]float64{home[0], home[1], home[2] + 25}); err != nil {
		t.Fatal(err)
	}
	a.run(0.5)
	if a.m.inServedRoom(p.team, p.mover.Position) {
		t.Skip("25 m ahead is still in the room")
	}
	return a, p, q, home
}

// killAndRespawn kills p (by q) and runs until its next living body, which must come at the end of the mode's respawn wait
// (TestTheRespawnWaitIsTheModeGraphs).
func killAndRespawn(t *testing.T, a *bench, p, q *Player) {
	t.Helper()
	wait := (arena{a.m}).RespawnSeconds()
	if wait < 1 {
		t.Fatalf("the mode's respawn wait is %.2f s: an instant respawn would pass", wait)
	}
	if !a.m.combat.Kill(p, q) {
		t.Fatal("the kill did not kill")
	}
	died := a.now
	for i := 0; i < 30*62 && !(p.hasBody && !a.m.combat.IsDead(p)); i++ {
		a.step()
	}
	if !p.hasBody || a.m.combat.IsDead(p) {
		t.Fatal("no body 30 s after a death outside the room")
	}
	waited := a.now - died
	if waited < wait-0.1 || waited > wait+1 {
		t.Fatalf("respawn %.2f s after the death, want the respawn wait %.2f s", waited, wait)
	}
	t.Logf("respawn %.2f s after the death (the wait %.2f s)", waited, wait)
}

// The controller's in-spawn-room answer is component 74 field 6, the byte
// the player's own client gets: a living body that left its team's room is in none, so 0x288B refuses a hero picked there
// (n214, n31 -> n41) and the body keeps its hero. Its death outside brings the next body through the mode's respawn, after the
// wait (0xC90 pos 259 asks only with no living pawn). Catches: the constant "in a room" answer for a living body of a team with
// a room, which took a pick anywhere on the map, and a respawn at once after a death outside (the known failure of answering
// the real byte while the pawn is dead).
func TestALivingBodyOutsideItsSpawnRoomCannotChangeHero(t *testing.T) {
	t.Parallel()
	a, p, q, _ := outOfTheRoom(t)
	facts := controllerFacts{m: a.m}
	if facts.InSpawnRoom(p.entity) {
		t.Fatal("a living body out of its room: the controller's answer says in a room")
	}
	a.pick(p, guidname.HeroReaper)
	a.run(3)
	if p.hero.GUID != chargeHero {
		t.Fatalf("a pick outside the room changed the hero to %X", p.hero.GUID)
	}
	killAndRespawn(t, a, p, q)
}

// An admin or lobby pick (SwitchHero) outside the room switches the body itself, and the hero stays: back in the room and through
// a death the controller's graph does not put the old hero back. 0xC90 n255 compares the stored pick (288B #2114/#13161) with
// the hero played (#940) and on a difference (n261) brings the stored one, so the direct switch writes the stored pick as the
// screen's pick would. Catches: a direct switch that left the stored pick the old hero.
func TestAnAdminPickOutsideTheRoomStaysThroughTheRoomAndADeath(t *testing.T) {
	t.Parallel()
	a, p, q, home := outOfTheRoom(t)
	a.m.SwitchHero(p, guidname.HeroReaper)
	a.run(3)
	if p.hero.GUID != guidname.HeroReaper {
		t.Fatalf("the admin pick outside the room: plays %X, want Reaper", p.hero.GUID)
	}
	if err := a.m.Teleport(p, home); err != nil {
		t.Fatal(err)
	}
	a.run(3)
	if p.hero.GUID != guidname.HeroReaper {
		t.Fatalf("back in the room: plays %X, want Reaper", p.hero.GUID)
	}
	if err := a.m.Teleport(p, [3]float64{home[0], home[1], home[2] + 25}); err != nil {
		t.Fatal(err)
	}
	a.run(0.5)
	killAndRespawn(t, a, p, q)
	a.run(3)
	if p.hero.GUID != guidname.HeroReaper {
		t.Fatalf("after a death outside the room: plays %X, want Reaper", p.hero.GUID)
	}
}
