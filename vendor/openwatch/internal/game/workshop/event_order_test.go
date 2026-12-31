// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"slices"
	"testing"
)

func TestWorkshopDispatchKeepsRuleOrderAcrossEventKinds(t *testing.T) {
	const died = 8
	var fired []string
	x := &Executor{
		EventNames: map[string]int{"Player Died": died},
		Rules: []Rule{
			{Event: EventOngoingEachPlayer},
			{Event: died},
			{Event: EventOngoingGlobal},
			{Event: died, Disabled: true},
			{Event: EventOngoingEachPlayer},
			{Event: died},
		},
		active:  map[threadKey]bool{},
		threads: map[threadKey]*thread{},
		Logf: func(format string, args ...any) {
			if format == "workshop: rule %d %q fires for %08X" {
				fired = append(fired, fmt.Sprintf("%d:%d", args[0], args[2]))
			}
		},
	}
	x.Trigger("Player Died", Event{Player: 2})
	x.Tick(1, []Player{{Entity: 1}, {Entity: 2}})
	want := []string{"0:1", "0:2", "2:0", "4:1", "4:2", "1:2", "5:2"}
	if !slices.Equal(fired, want) {
		t.Fatalf("fired %v, want %v", fired, want)
	}
}
