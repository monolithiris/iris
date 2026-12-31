// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
)

// The Practice Range's spawn room serves team 0 once the mode graph holds its message 0x724 up (0x13C0 n14 sends it with no team:
// the room's placed team), not before, after commit 74d7d568 (roomflag_test.go
// TestThePracticeRangeKnowsItsSpawnRoom).
func TestThePracticeRangeRoomServesTeamZero(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	if len(a.m.rooms) != 1 {
		t.Fatalf("the Practice Range has %d spawn rooms, want 1", len(a.m.rooms))
	}
	room := a.m.rooms[0]
	if room.team() != -1 {
		t.Errorf("the room serves team %d before the mode graph ran, want none", room.team())
	}
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.run(1)
	if room.team() != 0 {
		t.Errorf("the room serves team %d, want 0", room.team())
	}
}

// Every body runs its team's body script (0xC8E), the Practice Range's too, whose controller is the hand one: in the spawn room it
// takes the room's 0x723 (n30) and holds 0x68A on the controller (n42, state 20), whose n149 (state 64) runs the client-only n145
// that holds 0x725 and shows the hero-swap prompt. Gated on a controller run from its graph, the Range's bodies had no prompt.
// After commit e1d46d4a.
func TestThePracticeRangeBodyRunsTheSwapPrompt(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"A", guidname.HeroTracer, 0})
	p := s.order[0]
	s.drive(1, actor{p, steady(input{})})
	if !p.hasBody || p.bodyScript == nil {
		t.Fatal("no hero")
	}
	if !p.modeBody || !p.RespawnFromGraph() { // s177c: the Range's controller runs from its graph 0x13C1, the respawn its own
		t.Errorf("modeBody %v, RespawnFromGraph %v: want the team body script on, the respawn the controller graph's", p.modeBody, p.RespawnFromGraph())
	}
	if !s.a.m.inServedRoom(p.team, p.mover.Position) {
		t.Fatalf("the body at %v is not in its team's room", p.mover.Position)
	}
	inst := instanceOf(p, 0xC8E)
	if inst == nil {
		t.Fatal("the body runs no 0xC8E")
	}
	for _, state := range []int{20, 64} {
		if s := inst.State(state); s == nil || !s.Active {
			t.Errorf("0xC8E state %d is not on in the spawn room", state)
		}
	}
	if st, ok := p.bodyScript.Snapshot().States.Get(driver.StateKey{inst.ID, 64}); !ok || !st.Active {
		t.Errorf("the frame does not carry 0xC8E state 64 on (%+v, %v): the client cannot run n145", st, ok)
	}
}
