// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a Retribution story hero speaking with his skin's voice set. The mission's bodies run no team body script here, so no
// override state names the story's set: it is the mission's own table (archives.Mission.VoiceSet), as main has it. Read from
// the body's states alone, as the earlier restoration reads it for the missions it plays, the set was none.
func TestARetributionStoryHeroSpeaksWithTheMissionsVoiceSet(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	if !p.hasBody {
		t.Fatal("the player has no body in the play stage")
	}
	want, ok := a.m.waves.mission.VoiceSet(a.m.deps.Comms.Tags[p.bodyGUID()])
	if !ok || want == 0 {
		t.Skipf("the mission names no voice set for body %X", p.bodyGUID())
	}
	if got := a.m.graphVoice(p); got != want {
		t.Fatalf("the story hero's voice set is %X, want the mission's %X", got, want)
	}
}
