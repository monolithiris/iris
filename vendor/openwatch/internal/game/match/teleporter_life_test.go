// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Ported from main's TestHerTeleporterGoesAfterItsDuration (#80): the pads stand a few seconds after she places them and
// are gone well after the teleporter's duration.
func TestHerTeleporterGoesAfterItsDuration(t *testing.T) {
	t.Parallel()
	t.Skip("DROPPED (user 2026-11-01): main's 10 s pad life is not the 1.74 rule; patch 2019-08-13 'Teleporter: Now lasts an infinite duration until destroyed', unchanged up to 2022-09-06; graph 0x1571 n76 reads ruleset #15701, which no 1.74 schema holds")
	s, _, entrance, exit := teleporterScene(t, nil, 0, 0, 3)
	if entrance == nil || exit == nil {
		t.Fatalf("pads after 3 s: entrance %v exit %v", entrance != nil, exit != nil)
	}
	s.drive(20, actor{s.order[0], steady(input{})})
	for _, e := range s.madeAll() {
		if d := e.Definition & 0xFFFF; d == 0x26F2 || d == 0x272D {
			t.Fatalf("pad %04X %08X still stands 23 s after it was placed", d, e.ID)
		}
	}
}
