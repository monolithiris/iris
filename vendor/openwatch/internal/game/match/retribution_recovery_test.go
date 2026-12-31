// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/guidname"
	"os"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
)

// Player report (build unknown, before this work): a death-plane casualty was
// revived on the plane and immediately died again. Exercise the original safe
// ground sampler, unsafe-down teleport and ordinary teammate revive together.
func TestRetributionDeathPlaneRecoveryAndReviveUseOriginalSafeGround(t *testing.T) {
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME for original death-plane recovery")
	}
	t.Setenv("OW_CLIENT_EXE", game)
	a, p := collisionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	drive := func(seconds float64) {
		for end := a.now + seconds; a.now < end; {
			for _, player := range []*Player{p, q} {
				player.TakeCommands([]commands.Command{{Frame: commandsOf(player) + 1, Subframe: commands.NoSubframe}})
			}
			a.run(0.016)
		}
	}
	drive(5)
	saved := p.bodyScript.Comp.EntityVar(10384, false)
	if saved == nil {
		t.Fatal("the original incapacitation graph sampled no safe ground")
	}
	ground, ok := saved.Value().(expr.Vec3)
	if !ok || !a.m.safeGround([3]float64{ground.X, ground.Y, ground.Z}) {
		t.Fatalf("the original last-safe position is invalid: %v", saved.Value())
	}
	unsafe := [3]float64{-30, -4.1, -46}
	if !a.m.lethalAt(unsafe) {
		t.Fatal("the fixture point is not inside an original Rialto death volume")
	}
	q.mover.Relocate([3]float64{ground.X + 15, ground.Y, ground.Z})
	p.mover.Relocate(unsafe) // reproduce a fall into the actual authored volume
	drive(2)
	if !a.m.combat.IsDead(p) {
		t.Fatal("the authored death plane did not incapacitate the player")
	}
	if !a.m.safeGround(p.feet()) {
		t.Fatalf("the original recovery left the downed body on unsafe ground: %v; saved %v", p.feet(), ground)
	}
	q.mover.Relocate([3]float64{p.feet()[0] + 1.5, p.feet()[1], p.feet()[2]})
	old := p.body
	for end := a.now + 20; a.now < end && p.body == old; {
		drive(0.016)
	}
	if p.body == old || a.m.combat.IsDead(p) || !a.m.safeGround(p.feet()) {
		t.Fatalf("the recovered casualty was not safely revived: body %X, dead %v, feet %v", p.body, a.m.combat.IsDead(p), p.feet())
	}
	drive(5)
	if a.m.combat.IsDead(p) || a.m.over() {
		t.Fatal("the recovered player entered a death/revive loop")
	}
}
