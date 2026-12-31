// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/rayfilter"
)

// The match's casts (the searches' sight rays, a blast's line of sight) meet the map in their filter asset's folded
// m_category, and in the shots' category for an asset that leaves it out, one the table does
// not hold and a match with no table.
func TestTheMatchsCastsMeetTheMapInTheirFiltersCategory(t *testing.T) {
	t.Parallel()
	filters, err := rayfilter.Parse([]byte(`{
		"0x069000000000002C": {"entities": 1, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": [1,1,1,1,1,0,1,1,1,1,1,1,1]},
		"0x0690000000000019": {"entities": 1, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": null}}`))
	if err != nil {
		t.Fatal(err)
	}
	d := &Deps{RayFilters: filters}
	for _, c := range []struct {
		filter uint64
		want   int
	}{{guidname.FilterTrackingSight, 0x1FDF}, {guidname.FilterDefaultBlast, collision.Shots}, {0x0690000000000FFF, collision.Shots}} {
		if got := d.castCategory(c.filter); got != c.want {
			t.Errorf("filter %#x casts in %#x, want %#x", c.filter, got, c.want)
		}
	}
	if got := (&Deps{}).castCategory(guidname.FilterTrackingSight); got != collision.Shots {
		t.Errorf("a match with no table casts in %#x, want the shots' %#x", got, collision.Shots)
	}
}
