// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// Catches the end-to-end check's voice_line reading only a body's definition set: the client's voice component resolves the
// definition's m_voiceDefinition through the entity's GUID remap, so
// Blackwatch Genji (theme 0x1B7D) speaks from 0x160 in place of Genji's 0x54, and Retribution's 0x44F line 0x9348 is only there.
func TestABlackwatchThemeSpeaksFromItsReplacementSet(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	src := gamedatatest.Source(t)
	m := graphmap.NewMapper(reg)
	base, err := m.SpeakerSet(src, 0x0400000000000225) // Genji's body
	if err != nil || base != 0x07A0000000000054 {
		t.Fatalf("Genji's set %X, %v", base, err)
	}
	if got := m.ThemeSet(src, 0x0A50000000001B7D, base); got != 0x07A0000000000160 {
		t.Fatalf("Blackwatch Genji speaks from %X, want 0x160", got)
	}
	if got := m.ThemeSet(src, 0, base); got != base {
		t.Fatalf("no theme: %X", got)
	}
	lines, err := m.SetLines(src, 0x07A0000000000160)
	if err != nil || !slices.Contains(lines[0x0EE000000000044F], 0x0760000000009348) {
		t.Fatalf("0x160 has not line 0x9348 for stimulus 0x44F (%v)", err)
	}
}
