// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: these questions of an AI controller's graphs going unanswered. No value passes their graphs' tests (0x0D43 n2: volume >= 0,
// 0x0778 n1: seconds <= 4), which held Sombra on a behaviour with no place to go, and every filler at its spawn.
func TestAControllersWorldAnswersWhatTheClientHasNoRecordFor(t *testing.T) {
	t.Parallel()
	w := &BodyWorld{}
	w.AI.Engine = NewAIEngine(expr.AINames{})
	w.AI.Difficulty = 0x0D8000000000195F
	for class, want := range map[string]expr.Value{
		influenceVolumeClass: -1, nextSpawnClass: 9999.0, expr.ResourceEntityClass: expr.Asset{GUID: 0x0D8000000000195F},
	} {
		if got := w.Native(expr.Config{"$": class}, nil); got != want {
			t.Errorf("%s = %#v, want %#v", class, got, want)
		}
	}
}
