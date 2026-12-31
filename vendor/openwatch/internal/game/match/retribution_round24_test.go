// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Round 24 (docs/RETRIBUTION.md): the arrival clips, the props', the wave calls and the specials' own cut-scenes.

// Catches: the encounter data losing the blend sets' arrival selectors (round 24, DATA): a dropship's trooper ropes down with
// 0x54C, the dropship prop plays 0x4F1 for that group, a boat prop 0x55B for its group, and the specials' groups give the
// Sniper's 0x552 and the Heavy Assault's booster drop 0x586.
func TestRetributionsArrivalClipsAreTheBlendSetsSelectors(t *testing.T) {
	e := testDeps(t).Encounter
	for _, c := range []struct {
		owner uint64
		group string
		want  uint64
	}{
		{guidname.HeroTrooper, "0x0D80000000003721", guidname.AnimArrivalDrop},
		{guidname.EntityCeilingRig, "0x0D80000000003721", guidname.AnimTrooperDoorArrival},
		{guidname.EntityBoatArrival, "0x0D800000000033EE", guidname.AnimBoatArrival},
		{guidname.HeroSniper, "0x0D80000000002E85", guidname.AnimSniperArrival},
		{guidname.HeroHeavyAssault, "0x0D80000000002EC8", guidname.AnimHeavyAssaultArrival},
	} {
		if got := e.Clip(c.owner, c.group, 0); got != c.want {
			t.Errorf("%X with %s: clip %X, want %X", c.owner, c.group, got, c.want)
		}
	}
}
