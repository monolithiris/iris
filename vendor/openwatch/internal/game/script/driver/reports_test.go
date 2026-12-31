// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "testing"

// The reports are the last MaxReports frames in order, wherever their list stands in its room.
func TestReportsKeepTheLastFrames(t *testing.T) {
	b := &BodyScript{}
	for n := 1; n <= 5*MaxReports; n++ {
		b.addReport(Report{Number: n, Keys: KeySet{{Kind: KindVar, A: n}: true}})
		got := b.Reports()
		if len(got) != min(n, MaxReports) {
			t.Fatalf("after %d frames: %d reports", n, len(got))
		}
		for i, r := range got {
			want := n - len(got) + 1 + i
			if r.Number != want || !r.Keys[Key{Kind: KindVar, A: want}] {
				t.Fatalf("after %d frames: report %d is %d with keys %v, want %d", n, i, r.Number, r.Keys, want)
			}
		}
	}
	if cap(b.reportRoom) != 2*MaxReports {
		t.Fatalf("the room grew to %d", cap(b.reportRoom))
	}
}
