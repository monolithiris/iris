// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/ids"
)

// The in-spawn-room answer follows the body: a living body in a room
// of its team is in one, the same body moved out of every room is not (its own client's byte and the controller's answer),
// and once the mode's game over has taken the pawn (Temple of Anubis Assault, every countdown cut to a second) the player is in no room for its client and for its controller, so 288B n183 (!STUConfigVarGetHeroSelectCanSelectHero &&
// !0x842) stacks the hero select's open flag 0x986 (v2438, synced to the client) at 0 and the roster closes over the Play of the
// Game. Catches: the constant "in a spawn room" answer that kept v2438 at 1 after the end's pawn drop (MEASURED before the fix:
// v2438 1, v2114 0 at the drop), and a pawnless answer that leaked into play before the game over.
func TestThePawnlessPlayerIsInNoSpawnRoomAfterTheGameOver(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Temple of Anubis in the map table")
	}
	a := newBenchWith(t, game, nil)
	players := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range players {
		a.spawn(p)
	}
	for _, p := range players {
		a.pick(p, chargeHero)
	}
	p := players[0]
	facts := controllerFacts{m: a.m}
	open := ids.Default().Var("heroselect.open")
	flag := func() bool {
		if p.controller == nil {
			return false
		}
		v := p.controller.Comp.EntityVar(open, false)
		return v != nil && expr.Truthy(v.Value())
	}
	cut := func() {
		if left, ok := a.m.modePlay.mode.Seconds(); ok && left > 1 {
			if _, err := a.m.SetRemainingTime(p, 1); err != nil {
				t.Fatalf("cut the countdown: %v", err)
			}
		}
	}
	for i := 0; i < 60*62 && !p.hasBody; i++ {
		cut()
		a.step()
	}
	if !p.hasBody {
		t.Fatalf("no body after a minute")
	}
	if !a.m.inServedRoom(p.team, p.mover.Position) {
		t.Skip("the first body is not in its team's room")
	}
	if !a.m.inSpawnRoom(p) || !facts.InSpawnRoom(p.entity) {
		t.Errorf("a body in its room: client byte %v, controller %v; want both in a room", a.m.inSpawnRoom(p), facts.InSpawnRoom(p.entity))
	}
	home := p.mover.Position
	p.mover.Position = [3]float64{home[0] + 500, home[1], home[2] + 500}
	if a.m.inSpawnRoom(p) {
		t.Errorf("a body 500 m from its room: the client byte says in a room")
	}
	if facts.InSpawnRoom(p.entity) {
		t.Errorf("a living body 500 m from its room: the controller's answer says in a room")
	}
	p.mover.Position = home
	for i := 0; i < 400*62 && !(a.m.over() && !p.hasBody); i++ {
		if !p.hasBody && !a.m.over() && (!a.m.inSpawnRoom(p) || !facts.InSpawnRoom(p.entity)) {
			t.Fatalf("a pawnless player before the game over is out of every room (the next body is requested through it)")
		}
		cut()
		a.step()
	}
	if !a.m.over() || p.hasBody {
		t.Fatalf("no pawn drop after the game over (over %v, body %v)", a.m.over(), p.hasBody)
	}
	if a.m.inSpawnRoom(p) || facts.InSpawnRoom(p.entity) {
		t.Errorf("pawnless after the game over: client byte %v, controller %v; want no room", a.m.inSpawnRoom(p), facts.InSpawnRoom(p.entity))
	}
	for i := 0; i < 62 && flag(); i++ {
		a.step()
	}
	if flag() {
		t.Errorf("the hero select's open flag v2438 is still set a second after the end's pawn drop")
	}
	if p.roomSent {
		t.Errorf("the player's client was not sent the in-spawn-room byte 0 (component 74)")
	}
}
