// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package eventlog

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a pet create (the Biotic Field) going out without its team word or master and nothing in the matrix log saying
// so: the line names both, and "none" for a missing one.
func TestPetCreateLogsTheTeamAndMasterOrNone(t *testing.T) {
	var lines []string
	SetSink(func(l string) { lines = append(lines, l) })
	defer SetSink(nil)
	was := On
	On = true
	defer func() { On = was }()
	PetCreate(guidname.EntityField, nil)
	PetCreate(guidname.EntityField, []PetComponent{{26, uint64(0x1000000)}, {72, uint32(0x41)}})
	want := []string{
		"matrix: pet create definition=04000000000003DC team=none master=none",
		"matrix: pet create definition=04000000000003DC team=0x1000000 master=00000041",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("lines %q, want %q", lines, want)
	}
}

// Catches: a made entity's place line losing the lag (server place vs the client's last record) or the master distance.
func TestMadePlaceLogsLagAndHeld(t *testing.T) {
	var lines []string
	SetSink(func(l string) { lines = append(lines, l) })
	defer SetSink(nil)
	was := On
	On = true
	defer func() { On = was }()
	MadePlace(Place{Entity: 9, Definition: 0x11A, Viewer: 1, At: [3]float64{3, 0, 4}, Drawn: [3]float64{0, 0, 0}, Sent: true,
		Master: 7, MasterAt: [3]float64{3, 0, 5}})
	MadePlace(Place{Entity: 9, Definition: 0x11A})
	MadePlace(Place{Entity: 9, Definition: 0x11A, Viewer: 1, Sent: true, HeldBy: 42})
	want := []string{
		"matrix: made place entity=9 def=11A viewer=1 at=3.00,0.00,4.00 lag=5.00 held_by=0 master=7 held=1.00",
		"matrix: made place entity=9 def=11A viewer=0 at=0.00,0.00,0.00 lag=-1.00 held_by=0 master=0 held=-1.00",
		"matrix: made place entity=9 def=11A viewer=1 at=0.00,0.00,0.00 lag=-1.00 held_by=42 master=0 held=-1.00",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("lines %q, want %q", lines, want)
	}
}
