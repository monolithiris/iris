// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/combat"
)

// The Tutorial has no "assemble your team": its mode graph 0x13A3 holds the playing message 0x694 in its root state (n0,
// STUStatescriptStateSendGameMessage) from its first frame, so the match plays from its first player's entry (live 2026-10-30 14:50: the server ran
// "assemble your team, 30 s" -> "heroes assembled" over the guide's first lines).
// Catches: the server's own assemble countdown started in a mode whose graph is already playing.
func TestTheTutorialPlaysFromItsStartWithoutAnAssembleCountdown(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.m.MapLoaded(p, a.now)
	a.run(3)
	if !p.spawned {
		t.Fatal("the player did not spawn")
	}
	if !a.m.modePlaysFromStart() {
		t.Fatal("the tutorial's mode graph does not hold the playing message 0x694 at the first spawn")
	}
	if a.m.assembling() || a.m.WaitingForPlayers() || a.m.phase != combat.PhasePlaying {
		t.Fatalf("assembling %v waiting %v phase %v, want playing from the start", a.m.assembling(), a.m.WaitingForPlayers(), a.m.phase)
	}
}
