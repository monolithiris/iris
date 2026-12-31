// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

func TestSettingIsOnDiskBeforeNextLobbyRequest(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	player := f.login("Alpha")
	const id = 0xE065EF
	player.Send(jamgroups.SocialOut, 22204, jamcodec.Message{"+0x78": []any{
		jamcodec.Message{"+0x0": 2, "+0x8": id},
	}})
	settled(player)
	saved, err := accounts.LoadOrCreate(player.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if value, ok := content.SavedValue(saved, id); !ok || value != 2 {
		t.Fatalf("saved value = %d, present %t", value, ok)
	}
}
