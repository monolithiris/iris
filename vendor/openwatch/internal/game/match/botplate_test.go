// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: an enemy bot's plate held by numbers of the server's own (10 m and 5 s) where the data has the nameplates' settings:
// the generic setting 054:004 (STUGenericSettings_Nameplates) gives the range 15 m and the health bar's timeout 5 s.
func TestABotsPlateIsHeldByTheNameplatesSettings(t *testing.T) {
	m := &Match{deps: testDeps(t)}
	if reach, hold := m.plateSettings(); reach != 15 || hold != 5 {
		t.Errorf("the plate's range %v and hold %v, want the data's 15 m and 5 s", reach, hold)
	}
}

func TestLinkedTrainingBotUsesTheClientsNameplateVisibility(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	if len(a.m.bots) == 0 {
		t.Fatal("no training bots in the authored Practice Range")
	}
	bot := a.m.bots[0]
	a.join(1, "Teammate", bot.Team)
	if a.m.plated(bot, false) {
		t.Error("the server forced a shared nameplate on a linked training bot")
	}
	unlinked := *bot
	unlinked.NoticeEntity = 0
	if !a.m.plated(&unlinked, false) {
		t.Error("a bot without a controller lost the teammate fallback")
	}
}
