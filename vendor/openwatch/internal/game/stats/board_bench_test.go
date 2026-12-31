// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stats

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

func BenchmarkBoardComponent(b *testing.B) {
	d, err := Load(testutil.DataDir(b))
	if err != nil {
		b.Fatal(err)
	}
	values := func(uint64) float64 { return 7 }
	b.ReportAllocs()
	for b.Loop() {
		d.Component(guidname.ModeEscort, guidname.HeroAna, nil, values, values)
	}
}
