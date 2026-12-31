// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/stu/stuname"
)

// The Tutorial's opening chain of the game mode entity's lines (live w131 2026-10-30 16:52: 7A86, 7F66, 7F69 said 0.5 s
// apart, each cutting the previous) waits for each line: a VoiceLine state lasts its line's length (the install's, the voice
// set's m_audioLocalizationRuntime.m_localeDurations m_duration ms) plus its wait (nodes.voiceLine, from main's speakFor), so the step graph's next
// line comes no earlier than the previous line's length after it.
// Catches: a VoiceLine ending at its delay + wait alone (0.5 s), so a step that waits on a line ends before the line is over.
func TestTheTutorialsLinesWaitForThePreviousLinesLength(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	box := a.boxes[p]
	type said struct {
		at  float64
		key uint64
	}
	var lines []said
	seen, acked := 0, 0
	a.onTick = func() {
		// the client acknowledges what it was sent, as the live transport does: the mode entity's lines go only to a client
		// whose create of the entity arrived (modeSpeak, modeRemote.arrived)
		for ; acked < len(box.entities); acked++ {
			if u := box.entities[acked]; u.Stream != nil {
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(u.ChunkLast)
				}
			}
		}
		for ; seen < len(box.sent); seen++ {
			m := box.sent[seen]
			if m.id != messages.VoiceLineID {
				continue
			}
			key, _ := m.value["+0x90"].(uint64)
			lines = append(lines, said{a.now, key})
		}
	}
	a.m.MapLoaded(p, a.now)
	a.run(40)
	if len(lines) < 3 {
		t.Fatalf("%d lines said in 40 s, want the opening chain of 3 or more", len(lines))
	}
	for i := 1; i < 3; i++ {
		length := a.m.deps.Comms.LineSeconds(a.m.modeVoiceBody(), lines[i-1].key)
		gap := lines[i].at - lines[i-1].at
		t.Logf("line %016X at %.3f s (%.3f s long), next %016X after %.3f s", lines[i-1].key, lines[i-1].at, length, lines[i].key, gap)
		if length <= 0 {
			t.Fatalf("line %016X has no length in the comms table (the install's "+stuname.M_duration_2B98273A+")", lines[i-1].key)
		}
		if gap < length-0.02 {
			t.Fatalf("line %016X came %.3f s after %016X, which lasts %.3f s", lines[i].key, gap, lines[i-1].key, length)
		}
	}
}
