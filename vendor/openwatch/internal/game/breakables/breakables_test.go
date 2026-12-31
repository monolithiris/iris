// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package breakables

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
)

// A zone of damage level 2 is left whole by a hit of level 1 and broken by one of level 2, as the client's breakable forms
// compare the zone's level with the hit's.
func TestAZoneTakesOnlyAHitThatReachesItsLevel(t *testing.T) {
	t.Parallel()
	m := &Map{NBits: 8, Zones: map[uint64][]int{7: {10}}, Levels: map[uint64][]int{7: {2}},
		Slots: []Slot{{Placeable: 3, Bit: 3, Bits: 1, Definition: 7, Client: true}}}
	s := NewState(m)
	if s.Damage(3, 50, 1) || !s.Field.Intact(3) {
		t.Fatal("a hit of level 1 broke a zone of level 2")
	}
	if !s.Damage(3, 50, 2) || s.Field.Intact(3) {
		t.Fatal("a hit of level 2 left a zone of level 2 whole")
	}
}

// The install's breakable zones carry their damage levels beside their health, and no zone that leaves its health out holds
// the hand 25 the reader gave it: MEASURED, 31 zones of the install's 280 breakable models store a level (2, 3, 10 or 11) and
// none stores a health of 100, the zone class's initializer.
// From main: a zone breaks when its health is gone; a prop the client makes clears its bit, an indestructible or unknown one never
// breaks, and a server-made prop breaks alone, leaving the bit it shares with the client's own prop (the tutorial's blocks).
func TestAZoneBreaksWhenItsHealthIsGoneAndItsBitClears(t *testing.T) {
	t.Parallel()
	m := &Map{NBits: 10, Zones: map[uint64][]int{1: {25}}, Slots: []Slot{{Placeable: 3, Bit: 3, Bits: 1, Definition: 1, Client: true},
		{Placeable: 4, Bit: 4, Bits: 1, Definition: 1, Indestructible: true, Client: true}, {Placeable: 5, Bit: 5, Bits: 1, Definition: 2, Client: true},
		{Placeable: 6, Bit: 0, Bits: 1, Definition: 1}, {Placeable: 7, Bit: 0, Bits: 1, Definition: 1}}}
	s := NewState(m)
	if len(s.Zones) != 3 {
		t.Fatalf("%d zones, want the three that can break", len(s.Zones))
	}
	if s.Damage(3, 10, AnyLevel) || !s.Field.Intact(3) {
		t.Fatal("it broke at 10 of 25")
	}
	if !s.Damage(3, 20, AnyLevel) || s.Field.Intact(3) || !s.Broken(3) {
		t.Fatal("it did not break at 30 of 25")
	}
	if s.Damage(3, 5, AnyLevel) {
		t.Error("a broken zone broke again")
	}
	if s.Damage(4, 100, AnyLevel) || !s.Field.Intact(4) || s.Damage(9, 100, AnyLevel) {
		t.Error("an indestructible or unknown zone broke")
	}
	if !s.Damage(6, 30, AnyLevel) || s.Broken(7) || !s.Field.Intact(0) {
		t.Error("a server-made prop did not break alone, or cleared its shared bit")
	}
	if got := s.Field.Bytes(); len(got) != 2 || got[0] != 0xF7 || got[1] != 0xFF {
		t.Errorf("field %x, want f7ff", got)
	}
}

func TestTheInstallsZonesCarryTheirLevels(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	levelled, hundred := 0, 0
	for _, d := range store.ModelDefinitions() {
		m, _ := store.ModelOf(d)
		if len(m.ZoneLevels) != len(m.Zones) {
			t.Fatalf("definition %016X has %d zones and %d levels", d, len(m.Zones), len(m.ZoneLevels))
		}
		for i := range m.Zones {
			if m.ZoneLevels[i] > 0 {
				levelled++
			}
			if m.Zones[i] == 100 {
				hundred++
			}
		}
	}
	if levelled == 0 || hundred == 0 {
		t.Fatalf("%d zones with a level and %d of health 100, want some of each", levelled, hundred)
	}
}
