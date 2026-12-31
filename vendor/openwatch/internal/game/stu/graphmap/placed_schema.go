// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"fmt"

	"openwatch/internal/game/stu/stuname"
)

// componentSchemaOf reads STUStatescriptComponentInstanceData.m_initialGlobalValues,
// shared by all graphs of the placed component. In-place STU offsets are blob
// relative; STUStatescriptSchema.m_entries is a list of schema-entry pointers.
func componentSchemaOf(data []byte, body int) (entries []Object, problem string) {
	defer func() {
		if recover() != nil {
			problem = "its shared statescript schema runs past the chunk"
		}
	}()
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(data[at:]) }
	u64 := func(at int) uint64 { return binary.LittleEndian.Uint64(data[at:]) }
	for k, n := 0, int(u32(body+instanceCount)); k < n; k++ {
		entry := body + instanceEntries + 8*k
		blob := entry + int(u32(entry+4))
		if blob+12 > len(data) || string(data[blob:blob+4]) != "DUTS" {
			continue
		}
		instance := blob + int(u32(blob+8))
		if u32(instance) != statescriptInstance {
			continue
		}
		offset := u64(instance + 40)
		if offset == 0 || offset == noOffset {
			continue
		}
		schema := blob + int(offset)
		if u32(schema) != stuname.STUStatescriptSchemaHash { // STUStatescriptSchema
			problem = fmt.Sprintf("its shared statescript schema is class %08X", u32(schema))
			continue
		}
		pairOffset := u64(schema + 8)
		if pairOffset == 0 || pairOffset == noOffset {
			continue
		}
		pair := blob + int(pairOffset)
		count, first := int(u64(pair)), blob+int(u64(pair+8))
		if count < 0 || count > len(data)/8 {
			problem = "its shared statescript schema has an invalid entry count"
			continue
		}
		for i := 0; i < count; i++ {
			entry := blob + int(u64(first+8*i))
			if u32(entry) != schemaEntry {
				problem = fmt.Sprintf("its shared statescript schema entry is class %08X", u32(entry))
				continue
			}
			valueOffset := u64(entry + 24)
			if valueOffset == 0 || valueOffset == noOffset {
				continue
			}
			value, ok := configVar(data, blob, blob+int(valueOffset))
			if !ok {
				problem = fmt.Sprintf("its shared statescript schema holds config var class %08X", u32(blob+int(valueOffset)))
				continue
			}
			entries = append(entries, Object{"$": "STUStatescriptSchemaEntry", "m_decl": guidText(u64(entry + 16)), "m_value": value})
		}
	}
	return entries, problem
}
