// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"testing"

	"openwatch/internal/accounts"
)

// The Tutorial offer's interface state (20812, index 0, which the prompt graph 0C73 shows its Tutorial prompt for while 0)
// follows the profile's tutorial flags, whatever the client saved: 0 while neither is set (a client that saved 1 is offered
// again), 1 once offered or done (a fresh client that saved nothing is not); the other states go as saved.
func TestTheTutorialOfferStateFollowsTheProfilesTutorialFlags(t *testing.T) {
	t.Parallel()
	offerState := func(p *accounts.Profile) (state int, others map[int]int) {
		others = map[int]int{}
		found := false
		for _, e := range (&PlayerMessages{}).UXStates(p)["+0x78"].([]any) {
			m := e.(Message)
			if m["+0x4"] == TutorialUXState {
				state, found = m["+0x0"].(int), true
			} else {
				others[m["+0x4"].(int)] = m["+0x0"].(int)
			}
		}
		if !found {
			t.Fatalf("20812 of %+v has no Tutorial offer state", p.UXStates)
		}
		return state, others
	}
	for _, c := range []struct {
		saved         map[string]int
		offered, done bool
		want          int
	}{
		{map[string]int{"0": 1, "4": 1}, false, false, 0}, // a client that said No Thanks before the profile knew of it
		{map[string]int{"3": 2}, false, false, 0},
		{map[string]int{"3": 2}, true, false, 1}, // offered (No Thanks, or the Tutorial started)
		{map[string]int{"3": 2}, true, true, 1},  // done
		{nil, false, true, 1},
	} {
		got, others := offerState(&accounts.Profile{UXStates: c.saved, TutorialOffered: c.offered, TutorialDone: c.done})
		if got != c.want {
			t.Errorf("saved %v, offered %v, done %v: offer state %d, want %d", c.saved, c.offered, c.done, got, c.want)
		}
		for k, v := range c.saved {
			if k != "0" && others[int(k[0]-'0')] != v {
				t.Errorf("saved %v: state %s became %d", c.saved, k, others[int(k[0]-'0')])
			}
		}
	}
}
