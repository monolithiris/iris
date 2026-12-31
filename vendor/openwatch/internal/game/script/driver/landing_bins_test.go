// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "testing"

// fallBins splits the fall's landings as window answers them: every landing at sure or sooner gives one answer, every later one to
// within another, and every one after within (to lead + 1) the answer of none.
func TestFallBinsAreTheLandingsWindowAnswersAlike(t *testing.T) {
	for lead := 2; lead <= 19; lead++ {
		for since := 0; since <= 45; since++ {
			d := &deltaBuild{b: &BodyScript{Stream: &Stream{dataCMFD: 1000}}}
			cmfd := 1000 + since
			within, sure := d.fallBins(cmfd, lead)
			if sure < 0 || sure > within || within > lead+1 {
				t.Fatalf("lead %d since %d: within %d sure %d", lead, since, within, sure)
			}
			type answer struct{ in, refresh bool }
			at := func(left int) answer {
				if left == 0 {
					return answer{} // no landing
				}
				in, refresh := d.window(cmfd, left, lead)
				return answer{in, refresh}
			}
			for left := 1; left <= lead+1; left++ {
				var same int // a landing whose answer this one's must be
				switch {
				case left <= sure:
					same = 1
				case left <= within:
					same = within
				default:
					same = 0
				}
				if at(left) != at(same) {
					t.Fatalf("lead %d since %d (within %d, sure %d): a landing at %d answers %v, at %d %v", lead, since, within, sure,
						left, at(left), same, at(same))
				}
			}
		}
	}
}

// landingsAgree says windowAck acks and holds alike for every landing of the bins and for none exactly when it does: worked out
// landing by landing through window, with every plain rule, holds and begin window.
func TestLandingsAgreeIsWindowAckAlikeForEveryLanding(t *testing.T) {
	agreed := [2]int{}
	for lead := 2; lead <= 19; lead++ {
		for since := 0; since <= 45; since++ {
			d := &deltaBuild{b: &BodyScript{Stream: &Stream{dataCMFD: 1000}}}
			cmfd := 1000 + since
			within, sure := d.fallBins(cmfd, lead)
			for bits := 0; bits < 16; bits++ {
				plain, held, beginIn, beginRefresh := bits&1 != 0, bits&2 != 0, bits&4 != 0, bits&8 != 0
				answer := func(left int) [2]bool { // windowAck's ack and hold for a fall landing left frames on (0: none)
					in, refresh := false, false
					if left > 0 {
						in, refresh = d.window(cmfd, left, lead)
					}
					if !in && !refresh {
						in, refresh = beginIn, beginRefresh
					}
					hold := in && held
					ack := !refresh && (hold || plain)
					return [2]bool{ack, ack && hold && !plain}
				}
				alike := true
				for left := 1; left <= lead+1; left++ {
					alike = alike && answer(left) == answer(0)
				}
				got := landingsAgree(within, sure, plain, beginIn, beginRefresh, func() bool { return held })
				if got != alike {
					t.Fatalf("lead %d since %d plain %v holds %v begin %v %v: landingsAgree %v, landing by landing %v", lead, since,
						plain, held, beginIn, beginRefresh, got, alike)
				}
				agreed[btoi(alike)]++
			}
		}
	}
	if agreed[0] == 0 || agreed[1] == 0 {
		t.Fatalf("every case agreed alike: %v", agreed)
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
