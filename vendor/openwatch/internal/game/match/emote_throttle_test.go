// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// An emote holds the body still while its keys are held: 0x23A n111 multiplies the throttle intents 17/18/19 by var 2101
// (Scale), never written before its animation has played, and a config var with no value is 0 (operandValue), so the
// shaped throttles the state keeps (+0x20/+0x21) are 0 and the keys-held bit stays clear, so W does not end the emote; it
// ends when its animation has played (Tracer's, at 1.8 s here, with or without keys).
//
// Catches: the server walking a player on through an emote the client holds still (playtest 20261107-1032 Lijiang:
// 354 move_mismatch rows on +0x20/+0x24, client throttles 0 against the server's 127).
// Oracle: the playtest's client prediction (throttles 0 for a 9 s emote with W/A/S/D held); ToFloat.
func TestAnEmoteHoldsTheThrottlesAtZeroWithKeysHeld(t *testing.T) {
	t.Parallel()
	s := wheelScene(t)
	alpha := s.order[0]
	alpha.cosmetics = map[uint64]gamehost.Cosmetics{guidname.HeroTracer: {Emotes: []uint64{tracerEmote}}}
	s.a.m.WheelChoice(alpha, jamcodec.Message{"+0x78": optionEmote, "+0x80": false, "+0x84": jamcodec.Message{"+0x0": uint32(0)}})
	for i := 0; i < 20; i++ {
		var actors []actor
		for _, q := range s.order {
			in := input{}
			if q == alpha && i >= 5 {
				in.forward = 127
			}
			actors = append(actors, actor{q, steady(in)})
		}
		s.drive(0.1, actors...)
		if instanceOf(alpha, 0x23A) == nil {
			if i < 12 {
				t.Fatalf("at %.1f s (W held from 0.5 s) the emote 0x23A ended: W must not end it while its throttles are 0", float64(i+1)*0.1)
			}
			return // its animation played out (Tracer's, 1.8 s)
		}
		if got := alpha.mover.Throttles(); got != [2]int{} {
			t.Fatalf("at %.1f s in the emote the state's throttles are %v, want 0 0 (n111 x Scale, unset = 0)", float64(i+1)*0.1, got)
		}
	}
}
