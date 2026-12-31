// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rayfilter

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// A cast meets a body through a shape it tests: a filter whose
// m_tankMask has bit 0 tests the body's hit volumes; one without it the body's physics proxies alone, by the pair test
// (the proxy's category against the cast's include, the cast's category against the proxy's mask).
func TestACastMeetsABodyThroughTheShapesItsFilterTests(t *testing.T) {
	t.Parallel()
	table, err := Parse([]byte(`{
		"0x0690000000000001": {"entities": 1, "shapes": 9, "include": ` + all + `, "category": null},
		"0x0690000000000018": {"entities": 1, "shapes": 0, "include": ` + all + `, "category": null},
		"0x069000000000010D": {"entities": 1, "shapes": 0, "include": ` + all + `, "category": ` + all + `}}`))
	if err != nil {
		t.Fatal(err)
	}
	proxies := []Proxy{{Category: 0x2000, Mask: 0x1100}, {Category: 0x18, Mask: 0x1498}}
	for _, c := range []struct {
		asset    uint64
		category uint16
		want     bool
	}{
		{guidname.FilterHitscan, 0x40, true},           // the hit volumes
		{guidname.FilterGrapple, 0x40, false},          // neither proxy's mask holds 0x40
		{guidname.FilterTeleporterSight, 0x1FDF, true}, // the capsule's mask shares bits with 0x1FDF
		{0x0690000000000FFF, 0x40, true},               // an asset the table does not hold
	} {
		if got := table.MeetsShapes(c.asset, c.category, proxies); got != c.want {
			t.Errorf("asset %#x meets a body's shapes %v, want %v", c.asset, got, c.want)
		}
	}
}
