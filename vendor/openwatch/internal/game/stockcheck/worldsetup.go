// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"fmt"

	"openwatch/internal/jamcodec"
)

// CheckWorldSetup validates a 20300 world-setup message:
// - +0x4B4 content key must be 32 zero bytes (unknown keys prevent world construction).
// - game struct (+0x80) index list at +0x48 must contain at most 32 entries.
func CheckWorldSetup(m jamcodec.Message) error {
	if key, ok := m["+0x4B4"]; ok {
		list, ok := key.([]any)
		if !ok || len(list) != 32 {
			return fmt.Errorf("20300 +0x4B4: content key is not 32 bytes (%T)", key)
		}
		for i, b := range list {
			if !isZero(b) {
				return fmt.Errorf("20300 +0x4B4[%d] = %v: non-zero world content key, unknown keys prevent world creation", i, b)
			}
		}
	}
	if gs, ok := m["+0x80"].(jamcodec.Message); ok {
		if l, ok := gs["+0x48"].([]any); ok && len(l) > 32 {
			return fmt.Errorf("20300 game struct +0x48: %d indexes exceeds maximum of 32", len(l))
		}
	}
	return nil
}

func isZero(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case int:
		return x == 0
	case int64:
		return x == 0
	case uint64:
		return x == 0
	case uint32:
		return x == 0
	case uint8:
		return x == 0
	case float64:
		return x == 0
	}
	return false
}
