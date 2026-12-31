// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// A body whose statescript stopped on a failure is made again, the same hero in a new body where it stood, at most three times
// in the guard's window, where the player stayed a pawn with no script; the fourth waits for the back-off (s104: then a fresh
// respawn, TestS104RepeatedPanicsNeverLeaveAScriptlessBody).
func TestAFailedBodyScriptIsRebuiltInANewBody(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Alpha", chargeHero, 0})
	p := s.order[0]
	if p.bodyScript == nil {
		t.Fatal("the player has no body statescript after the pick")
	}
	for i := 0; i < restartsPerWindow+1; i++ {
		body, at := p.body, p.mover.Position
		s.a.m.stopBodyScript(p)
		p.scriptDown = true
		s.a.m.restartBodyScript(p)
		rebuilt := p.bodyScript != nil
		if want := i < restartsPerWindow; rebuilt != want || !want && p.scriptWait == 0 {
			t.Fatalf("failure %d: rebuilt %v, want %v", i+1, rebuilt, want)
		}
		if rebuilt && (p.body == body || p.hero.GUID != chargeHero || p.mover.Position != at) {
			t.Fatalf("failure %d: body %08X (was %08X), hero %X, at %v (was %v)", i+1, p.body, body, p.hero.GUID, p.mover.Position, at)
		}
	}
}
