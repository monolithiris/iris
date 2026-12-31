// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Catches: a made entity's TrackStat doing nothing (its world kept no stats): the barriers' graphs' stats for the player that
// played them and for the attacker go to the host's stats.
func TestAMadeEntitysTrackStatReachesTheHostsStats(t *testing.T) {
	t.Parallel()
	var got []uint32
	set := &Set{cfg: Config{Stat: func(entity uint32, stat uint64, amount float64, secondary bool) bool {
		got = append(got, entity)
		return true
	}}}
	var w runtime.World = &entityWorld{set: set}
	tracker, ok := w.(nodes.StatTracker)
	if !ok || !tracker.TrackStat(0xA0000100, 7, 1) || len(got) != 1 || got[0] != 0xA0000100 {
		t.Errorf("a made entity's TrackStat did not reach the host's stats (tracker %v, got %v)", ok, got)
	}
}
