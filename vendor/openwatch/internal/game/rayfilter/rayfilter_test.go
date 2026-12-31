// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rayfilter

import (
	"sync"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
)

// The install's tables, read once from the graph data (skipped without it).
var (
	installOnce      sync.Once
	installFilters   *Table
	installReceivers *Receivers
	installErr       error
)

func install(t *testing.T) (*Table, *Receivers) {
	t.Helper()
	store := gamedatatest.Graphs(t)
	installOnce.Do(func() {
		if installFilters, installErr = Parse(store.RayFilters()); installErr == nil {
			installReceivers, installErr = ParseReceivers(store.RayReceivers())
		}
	})
	if installErr != nil {
		t.Fatal(installErr)
	}
	return installFilters, installReceivers
}

// all is a flag struct of thirteen set bytes but the sixth, the schema's defaults, which the client's fold makes 0x1FDF.
const all = `[1,1,1,1,1,0,1,1,1,1,1,1,1]`

// A filter's entity rule is the client's: the entity word decides who is a candidate, then the first entry that decides; an
// asset the table does not hold counts every entity.
func TestAFilterCountsAnEntityByItsEntries(t *testing.T) {
	t.Parallel()
	table, err := Parse([]byte(`{
		"0x0690000000000001": {"layers": 20, "entities": 256, "include": ` + all + `, "category": null, "entries": []},
		"0x0690000000000002": {"layers": 20, "entities": 256, "include": ` + all + `, "category": ` + all + `, "entries": [
			{"a": 18446744073709551615, "b": 0, "m10": 16, "m18": 0, "held": 1, "else": 2},
			{"a": 128, "b": 0, "m10": 1, "m18": 0, "held": 0, "else": 1}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	const flags = 256
	for _, c := range []struct {
		asset, flags, word uint64
		want               bool
	}{
		{guidname.FilterHitscan, flags, 0, true},            // no entry: the receiver keeps it
		{guidname.FilterHitscan, 512, 0, false},             // its scene flags are not the ones the cast includes
		{guidname.FilterDefaultShot, flags, 0x10, false},    // the first entry ignores a word with bit 16
		{guidname.FilterDefaultShot, flags, 0x08, true},     // nothing decides
		{guidname.FilterDefaultShot, flags | 128, 0, false}, // the second entry: test A holds, test B not, its other result ignores it
		{guidname.FilterDefaultShot, flags | 128, 1, true},  // the second entry counts it
		{0x0690000000000099, 0, 0, true},                    // an asset the table does not hold
	} {
		if got := table.Meets(c.asset, c.flags, c.word); got != c.want {
			t.Errorf("asset %#x, flags %#x, word %#x: meets %v, want %v", c.asset, c.flags, c.word, got, c.want)
		}
	}
	if c, ok := table.Category(guidname.FilterDefaultShot); !ok || c != 0x1FDF {
		t.Errorf("the folded category %#x %v, want 0x1FDF", c, ok)
	}
	if _, ok := table.Category(guidname.FilterHitscan); ok {
		t.Error("an asset that leaves m_category out has a category")
	}
}

// The install's filters, read from the graph data: the line-of-sight filter 0x2B leaves m_category out and ignores a body by
// its first entry; 0x2C, the tracking ray's, casts in 0x1FDF and the wall probes' 0x107 in 0x1F9F; the grapples' 0x18 and
// 0x12E leave the category out, and the code's own defaults (the blast's 0x19, the placement's 0xC9) are there though no
// graph's cast names the second.
func TestTheInstallsFiltersAreReadFromTheGraphData(t *testing.T) {
	t.Parallel()
	table, _ := install(t)
	for _, c := range []struct {
		asset    uint64
		category uint16
		has      bool
	}{
		{guidname.FilterLineOfSight, 0, false}, {guidname.FilterTrackingSight, 0x1FDF, true}, {guidname.FilterWallProbe, 0x1F9F, true},
		{guidname.FilterGrapple, 0, false}, {guidname.FilterGrapplingClaw, 0, false},
	} {
		if _, ok := table.Filter(c.asset); !ok {
			t.Fatalf("no filter %#x in the graph data", c.asset)
		}
		if got, ok := table.Category(c.asset); ok != c.has || got != c.category {
			t.Errorf("filter %#x: category %#x %v, want %#x %v", c.asset, got, ok, c.category, c.has)
		}
	}
	for _, asset := range []uint64{guidname.FilterDefaultBlast, guidname.FilterStrictSight} {
		if _, ok := table.Filter(asset); !ok {
			t.Errorf("no code default %#x in the graph data", asset)
		}
	}
	const lineOfSight, flags = guidname.FilterLineOfSight, 1 << 48
	if got := table.Decide(lineOfSight, flags, 0x18); got != Ignores {
		t.Errorf("a body: %d, want ignored", got)
	}
	if got := table.Decide(lineOfSight, flags, 0); got != Next {
		t.Errorf("an entity without a word: %d, want undecided", got)
	}
}
