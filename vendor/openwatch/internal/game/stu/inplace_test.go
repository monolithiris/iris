// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stu_test

import (
	"encoding/binary"
	"strings"
	"testing"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/schema"
)

// inPlaceBlob is a "DUTS" blob of size bytes whose root instance, of the class hash, is at 16.
func inPlaceBlob(hash uint32, size int) []byte {
	b := make([]byte, size)
	copy(b, stu.InPlaceMagic)
	binary.LittleEndian.PutUint32(b[8:], 16)
	binary.LittleEndian.PutUint32(b[16:], hash)
	return b
}

// Catches: a string of a map placeable's instance data left unread (and filled with its default by the reader of the data), as
// STUAutomationWaypointInstanceData.m_label was: a string is the u64 offset of its info {i32 size, u32 checksum, i64 offset of the
// bytes}, the info a standalone asset's strings have. DATA: Retribution's waypoint labels ("Talon PvE End 02") read this way.
func TestAnInPlaceStringIsRead(t *testing.T) {
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	c, ok := reg.ByName("STUAutomationWaypointInstanceData")
	if !ok {
		t.Fatal("no STUAutomationWaypointInstanceData")
	}
	label, _ := reg.Field(c, labelHash(t, reg, c))
	b := inPlaceBlob(c.Hash, 96)
	binary.LittleEndian.PutUint64(b[16+label.Offset:], 48)
	binary.LittleEndian.PutUint32(b[48:], 5)
	binary.LittleEndian.PutUint64(b[56:], 64)
	copy(b[64:], "hello")
	inst, diags, err := stu.ReadInPlace(b, reg)
	if err != nil || len(diags) != 0 {
		t.Fatalf("err %v, left out %v", err, diags)
	}
	if got := inst.Fields[label.Hash]; got != "hello" {
		t.Errorf("m_label reads %v, want hello", got)
	}
}

func labelHash(t *testing.T, reg *schema.Registry, c *schema.Class) uint32 {
	t.Helper()
	for _, f := range reg.Fields(c) {
		if f.Name == "m_label" {
			return f.Hash
		}
	}
	t.Fatal("no m_label")
	return 0
}

// Catches: what the in-place reader cannot read dropped without a trace: a class the registry does not know and a hash map
// field are each reported (ReadInPlace's diagnostics), and the hash map is absent from the instance's fields.
func TestWhatAnInPlaceReadLeavesOutIsReported(t *testing.T) {
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	if _, diags, err := stu.ReadInPlace(inPlaceBlob(0x01234567, 64), reg); err != nil || len(diags) != 1 ||
		!strings.Contains(diags[0].Message, "does not know") {
		t.Errorf("an unknown class: err %v, diagnostics %v", err, diags)
	}
	var withMap *schema.Class
	var mapField schema.Field
	for _, c := range reg.Classes {
		for _, f := range reg.Fields(c) {
			if strings.HasPrefix(f.Type, "teStructuredDataHashMap") && withMap == nil {
				withMap, mapField = c, f
			}
		}
	}
	if withMap == nil {
		t.Fatal("no class with a hash map")
	}
	inst, diags, err := stu.ReadInPlace(inPlaceBlob(withMap.Hash, 16+int(withMap.Size)+64), reg)
	if err != nil {
		t.Fatal(err)
	}
	if _, read := inst.Fields[mapField.Hash]; read {
		t.Errorf("%s.%s read", withMap.Name, mapField.Name)
	}
	found := false
	for _, d := range diags {
		if d.Field == mapField.Hash && strings.Contains(d.Message, "hash map") {
			found = true
		}
	}
	if !found {
		t.Errorf("%s.%s left out with no diagnostic: %v", withMap.Name, mapField.Name, diags)
	}
}
