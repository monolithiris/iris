// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamcodec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func TestBoolArrayBombsFailWithErrDecode(t *testing.T) {
	schemas, err := Load([]byte(`{
		"00000001": {
			"1": [
				{"type": 0, "off": 0, "size": 1, "count": -1, "array": true}
			]
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Declared count exceeds remaining bits (count=100, 1 byte remaining -> max 8 bits).
	body := binary.LittleEndian.AppendUint32(nil, 100)
	body = append(body, 0xFF)
	if _, err := schemas.Decode(1, 1, body, true); !errors.Is(err, ErrDecode) {
		t.Fatalf("short bool array returned %v, want ErrDecode", err)
	}

	// 2. Declared count exceeds maxArrayCount even when enough bytes exist.
	hugeCount := uint32(maxArrayCount + 1)
	hugeBody := binary.LittleEndian.AppendUint32(nil, hugeCount)
	hugeBody = append(hugeBody, make([]byte, (hugeCount+7)/8)...)
	if _, err := schemas.Decode(1, 1, hugeBody, true); !errors.Is(err, ErrDecode) {
		t.Fatalf("oversized bool array returned %v, want ErrDecode", err)
	}

	// 3. Valid small bool array still decodes cleanly.
	valid := binary.LittleEndian.AppendUint32(nil, 9)
	valid = append(valid, 0x55, 0x01)
	msg, err := schemas.Decode(1, 1, valid, true)
	if err != nil {
		t.Fatalf("valid bool array failed: %v", err)
	}
	arr, ok := msg["+0x0"].([]any)
	if !ok || len(arr) != 9 || arr[0] != true || arr[1] != false || arr[8] != true {
		t.Fatalf("unexpected decoded bool array: %#v", msg["+0x0"])
	}
}

func TestNestedArrayOOMBombFailsWithErrDecode(t *testing.T) {
	// Nested schema: array of structs, each containing a counted array of bools.
	schemas, err := Load([]byte(`{
		"00000002": {
			"1": [
				{
					"type": 14, "off": 0, "size": 1, "count": -1, "array": true,
					"fields": [
						{"type": 0, "off": 0, "size": 1, "count": -1, "array": true}
					]
				}
			]
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}

	// Build a ~1 MiB nested-array bomb: 120 outer structs, each holding 64,000 bools (8,000 bytes each = ~960 KiB).
	// Without a per-message decode budget this would allocate >7.6 million boxed nodes (~250+ MiB).
	const outerCount = 120
	const innerBools = 64_000
	var buf bytes.Buffer
	buf.Write(binary.LittleEndian.AppendUint32(nil, outerCount))
	innerPayload := make([]byte, innerBools/8)
	for range outerCount {
		buf.Write(binary.LittleEndian.AppendUint32(nil, innerBools))
		buf.Write(innerPayload)
	}
	if _, err := schemas.Decode(2, 1, buf.Bytes(), true); !errors.Is(err, ErrDecode) {
		t.Fatalf("nested-array bomb returned %v, want ErrDecode", err)
	}

	// Empty-struct amplification bomb: 200,000 structs with zero wire bytes per element.
	emptyStructSchema, err := Load([]byte(`{
		"00000003": {
			"1": [
				{"type": 14, "off": 0, "size": 0, "count": -1, "array": true, "fields": []}
			]
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	bomb := binary.LittleEndian.AppendUint32(nil, maxArrayCount)
	if _, err := emptyStructSchema.Decode(3, 1, bomb, true); !errors.Is(err, ErrDecode) {
		t.Fatalf("empty-struct bomb returned %v, want ErrDecode", err)
	}
}
