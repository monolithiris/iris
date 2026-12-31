// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/runtime"
)

// A round's reset takes the pawn and opens the hero select again, and a pick then makes a new body: the mode's 0x669 to a
// controller (0xC90 n27 -> n72) clears its hero (v940 = 0) and aborts n95, the SuppressBody switch over StateHero n0, so the
// StateHero ends and the engine takes the pawn away (nodes.PawnDropper, Match.dropPawn); the graph then finds no valid pawn
// (n66) and opens its screen (heroselect.open, v2438), and the next pick goes through the no-pawn branch (n259 -> n257 -> n262
// -> n256's 0x685) to a StateHero that makes a body again. MEASURED in vm's session 2026-10-16 18:16:44 (Temple of Anubis,
// round 2) that with the pawn kept the screen never opened. After commit 53c435bd
// (progression_test.go TestTheSecondAssaultRoundOpensTheHeroSelectAndTakesThePick), on Ilios in Control with the reset sent
// to the controller as the mode sends it.
func TestARoundResetTakesThePawnAndAPickMakesANewOne(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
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
	for i := 0; i < 60*62 && (!p.hasBody || p.hero.GUID != chargeHero); i++ {
		a.step()
	}
	if !p.hasBody || p.controller == nil {
		t.Fatalf("no body from the controller's graph after a minute (body %v, controller %v)", p.hasBody, p.controller != nil)
	}
	old := p.body
	table := ids.Default()
	open := table.Var("heroselect.open")
	p.controller.Comp.SendMessage(table.Message("message.round_reset"), &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
	for i := 0; i < 62 && p.hasBody; i++ {
		a.step()
	}
	if p.hasBody || p.bodyScript != nil {
		t.Fatalf("the round's reset left the pawn %08X (body %v, script %v)", old, p.hasBody, p.bodyScript != nil)
	}
	opened := func() bool {
		v := p.controller.Comp.EntityVar(open, false)
		return v != nil && expr.Truthy(v.Value())
	}
	for i := 0; i < 5*62 && !opened(); i++ {
		a.step()
	}
	if !opened() {
		t.Fatalf("the controller's hero select did not open after the reset")
	}
	a.pick(p, strikeHero)
	for i := 0; i < 60*62 && !p.hasBody; i++ {
		a.step()
	}
	if !p.hasBody || p.hero.GUID != strikeHero || p.body == old {
		t.Fatalf("the pick after the reset: body %v %08X (round 1's %08X), hero %X; want a new body of the pick", p.hasBody, p.body, old, p.hero.GUID)
	}
}
