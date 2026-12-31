// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// pathScorers are the destination goals a move desire has beyond its envelopes and its line of sight (driver.AIEngine.PathScorers).
type pathScorers struct {
	random   []driver.RandomGoal
	traveled []driver.TraveledGoal
	zones    []driver.ZoneGoal
	volumes  []driver.VolumeGoal
	// volumeOf is a destination's tactical volume on the map (driver.Volumes.TacticalVolumeID); nil: the map has none, and a volume
	// goal refuses or scores every destination as outside.
	volumeOf func(point [3]float64) (int, bool)
}

// most is the most the goals can add to a destination, for a solve that tries the best point first.
func (s pathScorers) most() float64 {
	total := 0.0
	for _, goal := range s.random {
		total += max(goal.Min, goal.Max)
	}
	for _, goal := range s.traveled {
		total += max(goal.MinPreference, goal.MaxPreference)
	}
	for _, goal := range s.zones {
		total += goal.Preference
	}
	for _, goal := range s.volumes {
		total += max(goal.MinPreference, goal.MaxPreference)
	}
	return total
}

// score is what the goals give a destination seen from where the pawn stands; false when one refuses it. Distance traveled is the
// straight distance: the walk is not searched for each candidate, and the solve already ranks a point the floor reaches in a line
// first (goalRank).
func (s pathScorers) score(random expr.Rand, at, point [3]float64) (float64, bool) {
	total := 0.0
	for _, goal := range s.random {
		total += random.FloatRange(goal.Min, goal.Max)
	}
	travel := flat(at, point)
	for _, goal := range s.traveled {
		if travel >= goal.Beyond {
			if goal.Reject {
				return 0, false
			}
			total += goal.MinPreference
			continue
		}
		t := 1.0
		if goal.Beyond > goal.Within {
			t = max(0, min(1, (goal.Beyond-travel)/(goal.Beyond-goal.Within)))
		}
		total += goal.MinPreference + t*(goal.MaxPreference-goal.MinPreference)
	}
	for _, zone := range s.zones {
		switch {
		case zone.Holds(point):
			total += zone.Preference
		case zone.Reject:
			return 0, false
		}
	}
	if len(s.volumes) > 0 {
		volume, in := -1, false
		if s.volumeOf != nil {
			volume, in = s.volumeOf(point)
		}
		for _, goal := range s.volumes {
			switch {
			case in && slices.Contains(goal.Volumes, volume):
				total += goal.MaxPreference
			case goal.Reject:
				return 0, false
			default:
				total += goal.MinPreference
			}
		}
	}
	return total, true
}
