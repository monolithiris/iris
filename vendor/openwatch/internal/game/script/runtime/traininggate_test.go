// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// The training gate STUConfigVarAccountCompletedHeroSwitchTraining (0x13C0 n22, 0x13C1 n80) answers the world's Trained: the accounts' own Tutorial flag, and
// done for a world that knows no account. Catches: the gate answered true for every account (catalog.TutorialDone, "OpenWatch
// hosts no Tutorial"), so a fresh account never got the guided Range.
func TestTheTrainingGateAnswersTheAccountsTutorialFlag(t *testing.T) {
	t.Parallel()
	gate := expr.Config{"$": TrainingGate}
	for _, c := range []struct {
		trained func() bool
		want    bool
	}{{nil, true}, {func() bool { return true }, true}, {func() bool { return false }, false}} {
		if got := (&BaseWorld{Trained: c.trained}).Native(gate, nil); got != c.want {
			t.Errorf("trained %v: the gate answers %v, want %v", c.trained != nil, got, c.want)
		}
	}
}
