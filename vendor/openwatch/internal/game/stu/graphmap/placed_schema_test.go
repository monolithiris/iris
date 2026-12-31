// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"testing"

	"openwatch/internal/game/stu/stuname"
)

func TestPlacedComponentSchemaKeepsMissionResourceAndEntityReference(t *testing.T) {
	// Synthetic in-place STU layout: component -> shared schema -> two entries.
	raw := make([]byte, 600)
	u32 := func(at int, value uint32) { binary.LittleEndian.PutUint32(raw[at:], value) }
	u64 := func(at int, value uint64) { binary.LittleEndian.PutUint64(raw[at:], value) }
	u32(instanceCount, 1)
	u32(instanceEntries+4, 16)
	blob := instanceEntries + 16
	copy(raw[blob:], "DUTS")
	u32(blob+8, 16)
	u32(blob+16, statescriptInstance)
	u64(blob+16+40, 80)
	u32(blob+80, stuname.STUStatescriptSchemaHash)
	u64(blob+88, 112)
	u64(blob+112, 2)
	u64(blob+120, 128)
	u64(blob+128, 144)
	u64(blob+136, 176)
	for _, at := range []int{144, 176} {
		u32(blob+at, schemaEntry)
	}
	u64(blob+144+16, 0x0D8000000000464B)
	u64(blob+144+24, 208)
	u32(blob+208, stuname.STUConfigVarAIMissionHash)
	u64(blob+208+40, 0x0308000000000001)
	u64(blob+176+16, 0x0D800000000032F6)
	u64(blob+176+24, 256)
	u32(blob+256, varEntity)
	copy(raw[blob+256+16:], []byte{1, 2, 3})
	entries, problem := componentSchemaOf(raw, 0)
	if problem != "" || len(entries) != 2 {
		t.Fatalf("component schema: %v, %s", entries, problem)
	}
	if value := entries[0]["m_value"].(Object); value["m_mission"] != "0x0308000000000001" {
		t.Fatalf("mission resource lost: %v", value)
	}
	if value := entries[1]["m_value"].(Object); value["m_entityRef"] != "01020300000000000000000000000000" {
		t.Fatalf("entity reference lost: %v", value)
	}
}
