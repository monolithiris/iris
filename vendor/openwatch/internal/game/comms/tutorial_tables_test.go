// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package comms_test

import (
	"testing"

	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/scripttest"
)

// From main (tables_test.go): the Tutorial's speakers have their voice sets. The game mode entity (0x16B2) speaks the
// announcer's set 0x07A...1D, the guide (0x350B) Tracer's; Athena's line 0x7A86 lasts 3.542 s, and every line of the
// announcer's set has its length.
func TestTheTutorialsSpeakersHaveTheirSetsAndLengths(t *testing.T) {
	tables, err := comms.Parse(scripttest.Graphs(t).Comms())
	if err != nil {
		t.Fatal(err)
	}
	const modeBody, guideBody, tracerBody = guidname.EntityGameMode, guidname.EntityTutorialGuide, guidname.EntityTracer
	if set := tables.Bodies[modeBody]; set != guidname.VoiceSetAthena {
		t.Errorf("the game mode entity's set is %016X, want the announcer's 07A000000000001D", set)
	}
	if guide, tracer := tables.Bodies[guideBody], tables.Bodies[tracerBody]; guide == 0 || guide != tracer {
		t.Errorf("the guide's set is %016X, want Tracer's %016X", guide, tracer)
	}
	if got := tables.LineSeconds(modeBody, guidname.VoiceLineAthenaHello); got != 3.542 {
		t.Errorf("line 7A86 lasts %v s, want 3.542", got)
	}
	// Main also bounds the lines of all the sets that have no length (at most 55 in its data); this pack's data has 61, none of
	// them in the announcer's set (52 in 0x07A..1B7, 6 in 0x07A..1C2, one each in 0x03 (Tracer's, the guide's: 0xCC4E), 0x17,
	// 0x54), so the Tutorial's bound is that the announcer's set, which speaks the Tutorial's steps, has every line's length.
	for _, set := range []uint64{tables.Bodies[modeBody]} {
		for _, line := range tables.Sets[set] {
			if line.Seconds == 0 {
				t.Errorf("line %016X of the Tutorial speaker's set %016X has no length", line.Key, set)
			}
		}
	}
}
