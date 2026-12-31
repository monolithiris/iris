// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package guidname

import "testing"

func TestLabelNamesTheGUIDsALineHolds(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"Ana's game message 1361 to entity 4 dropped", "Ana's game message 1361 (PickHero) to entity 4 dropped"},
		{"sent game message 240000000001361 (instance 2)", "sent game message 240000000001361 (PickHero) (instance 2)"},
		{"asked for hero 2E000000000006E, which", "asked for hero 2E000000000006E (Soldier76), which"},
		{"hero 6E", "hero 6E (Soldier76)"},
		{"no record 0CA0000000000154 in the data", "no record 0CA0000000000154 (DataEventsAsset) in the data"},
		{"entity 0x040000000000000E made", "entity 0x040000000000000E (EntityPlayer) made"},
		{"game message 7FFF to 1", "game message 7FFF to 1"},     // not in the table
		{"game message 1361x", "game message 1361x"},             // not a number
		{"node 1361 of graph 0D24", "node 1361 of graph 0D24"},   // a number of no kind
		{"value 0240000000001361FF", "value 0240000000001361FF"}, // more than a GUID
		{"submessage 1361", "submessage 1361"},                   // not the word message
		{"hero 0 and message 0", "hero 0 and message 0"},         // the bases are no asset
		{"two: 02E0000000000003 02E0000000000004", "two: 02E0000000000003 (HeroTracer) 02E0000000000004 (HeroMercy)"},
	} {
		if got := string(Label([]byte(c.line))); got != c.want {
			t.Errorf("Label(%q) = %q, want %q", c.line, got, c.want)
		}
	}
}

// Not parallel: the graphs' names are the package's.
func TestLabelNamesGraphsByTheNamesGivenAndTheTable(t *testing.T) {
	defer SetGraphNamer(nil)
	names := map[int]string{0xD24: "Doomfist: Seismic Slam"}
	SetGraphNamer(func(i int) (string, bool) { n, ok := names[i]; return n, ok })
	for _, c := range []struct{ line, want string }{
		{"stops graph 0D24 state 3", "stops graph 0D24 (Doomfist: Seismic Slam) state 3"},
		{"graph 0580000000000D24: bad", "graph 0580000000000D24 (Doomfist: Seismic Slam): bad"},
		{"graph 0B92 n4", "graph 0B92 (Shooter) n4"}, // the table's
		{"graph 0D25 n4", "graph 0D25 n4"},
	} {
		if got := string(Label([]byte(c.line))); got != c.want {
			t.Errorf("Label(%q) = %q, want %q", c.line, got, c.want)
		}
	}
}
