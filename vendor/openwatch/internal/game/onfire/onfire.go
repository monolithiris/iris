// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package onfire builds what the client reads from component 64 (MECGMPStats) of a player's entity for On Fire.
//
// The player card's fire meter reads the local player's component 64:
// 100 * min(score, 1.28 * threshold) / (1.28 * threshold), score = field 19 and threshold = field 20, both
// owner-only fields. With no threshold the client divides 0 by 0. The portrait burns (OnFire,
// 01CF st17's effects) while field 36 is set, read through a body's possessor, on any client.
//
// The bar shows while FireBarVisible (01CF st37's binding 0x622B) holds: neither of two tests of the local player
// (STUConfigVarGetEntityIsOmniscientSpectator, STUConfigVarGetEntityIsSpectator, which also empty the meter) and #227F, ShowFireBar. It shows in the Practice Range.
//
// What fills the score is server code the client does not have. The data has what each stat event earns (the table,
// 003F.054, with the heroes' own weights) and the graphs' scored events (STUStatescriptActionGainedScore); not the threshold, the decay, or
// when a player catches fire (Config).
package onfire

import (
	"math"

	"openwatch/internal/game/world"
)

// Component and field numbers.
const (
	GMPStats  = 64
	Score     = 19
	Threshold = 20
	OnFire    = 36
	// Full: the bar is full at 1.28 times the threshold.
	Full float32 = 1.28
)

// Fields is the number of fields of component 64.
func Fields() int { return world.FieldCount(GMPStats) }

// Meter is what the client's meter shows, 0 to 100 (NaN with no threshold, as on the client).
func Meter(score, threshold float32) float32 {
	top := threshold * Full
	if top == 0 {
		return float32(math.NaN())
	}
	return min(score, top) / top * 100
}

// Stats is component 64 with the given fields set (nil: not set): score and threshold for the player's own
// client only, the on-fire flag for every client that has the player's entity.
func Stats(score, threshold *float32, onFire *bool) world.Component {
	values := make([]any, Fields())
	if score != nil {
		values[Score] = *score
	}
	if threshold != nil {
		values[Threshold] = *threshold
	}
	if onFire != nil {
		flag := 0
		if *onFire {
			flag = 1
		}
		values[OnFire] = flag
	}
	return world.Component{Index: GMPStats, Values: values}
}

// Own puts a player's fire on the component 64 values of their own client: the meter's score and threshold and the flag.
// The threshold is always sent, so the meter is never NaN.
func Own(values []any, t *Tracker) []any {
	if t == nil {
		return values
	}
	values[Score] = t.Score()
	values[Threshold] = t.Threshold()
	flag := 0
	if t.OnFire() {
		flag = 1
	}
	values[OnFire] = flag
	return values
}
