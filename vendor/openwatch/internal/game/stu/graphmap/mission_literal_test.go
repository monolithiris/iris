// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"testing"

	"openwatch/internal/game/stu/stuname"
)

func TestPlacedMissionDefinitionLiteralIsRetained(t *testing.T) {
	const mission uint64 = 0x0308000000000001
	raw := make([]byte, 48)
	binary.LittleEndian.PutUint32(raw, stuname.STUConfigVarAIMissionHash)
	binary.LittleEndian.PutUint64(raw[40:], mission)
	value, ok := configVar(raw, 0, 0)
	if !ok || value["$"] != "STUConfigVarAIMission" || value["m_mission"] != guidText(mission) {
		t.Fatalf("placed mission reference: %v, %v", value, ok)
	}
}
