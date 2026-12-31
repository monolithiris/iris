// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/nodes"
)

// Catches: two paths for one thing in the spawn room. An enemy's strike on a body that runs the mode's body script is kept
// off it by the room's own PhaseOut (0xC8E n30 on 0x723 -> n40 while #9014 -> n33, m_type ENEMY) and by nothing else: on
// the frame the body steps back into its room, before the room's message has begun that PhaseOut, an enemy's blast takes
// its amount; once the PhaseOut is on, the same blast takes none. Assisted: the player is moved.
func TestTheRoomsPhaseOutAloneKeepsAnEnemysBlastOffABodyThatRunsIt(t *testing.T) {
	t.Parallel()
	s, p := botScene(t, chargeHero)
	enemy := spawnBotOf(t, s, p, tankHero)
	if !p.modeBody {
		t.Fatal("the player's body does not run the mode's body script")
	}
	blast := func() float64 {
		before := healthOf(s, p)
		at := p.mover.Position
		if hit := s.a.m.combat.Explode(enemy, [3]float64{at[0], at[1] + 1, at[2]}, func(float64) float64 { return 50 }, 3); hit == 0 {
			t.Fatalf("the blast reached nobody at %v", at)
		}
		return before - healthOf(s, p)
	}
	phased := func() bool { on, _ := nodes.PhasedOut(p.bodyScript.Comp, s.a.m.deps.Names); return on }
	room := p.mover.Position
	outOfSpawnRoom(p)
	for waited := 0.0; waited < 1 && phased(); waited += 0.016 {
		s.a.run(0.016)
	}
	if phased() {
		t.Fatal("the room's PhaseOut is still on 1 s after the player left the room")
	}
	s.a.m.combat.HealEntity(p.body, 1000)
	p.mover.Relocate(room)
	if !s.a.m.inServedRoom(p.team, p.mover.Position) {
		t.Fatalf("the player is not back in its room at %v", p.mover.Position)
	}
	if lost := blast(); lost <= 0 {
		t.Fatalf("back in its room before the PhaseOut began, the player lost %v to an enemy's blast, want some", lost)
	}
	for waited := 0.0; waited < 1 && !phased(); waited += 0.016 {
		s.a.run(0.016)
	}
	if !phased() {
		t.Fatal("the room's PhaseOut did not begin within 1 s of the player's return")
	}
	if lost := blast(); lost != 0 {
		t.Fatalf("in its room under the PhaseOut, the player lost %v to an enemy's blast, want 0", lost)
	}
}
