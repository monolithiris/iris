// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript_test

import (
	"testing"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
)

func encoder(t *testing.T) *statescript.Encoder {
	t.Helper()
	table, err := codecs.Load(scripttest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	return &statescript.Encoder{Codecs: table}
}

// --- every writer reads back by the client's table ---
