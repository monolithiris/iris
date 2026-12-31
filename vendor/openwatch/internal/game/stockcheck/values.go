// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"encoding/binary"
	"fmt"
	"math"

	"openwatch/internal/game/world"
)

// Value validates component field values against expected wire invariants:
// - component 64 (MECGMPStats): finite fire score/threshold (threshold > 0), valid stat GUIDs (fields 5-18),
// finite stat values (21-34), medal rank in 0..3 (37-44);
// - component 75 (MECCharacterController): valid hero/skin GUIDs or 0 (fields 0-5);
// - component 26 (filter bits): at most one team bit (23-27), no bits above 47, bit 4 (dead bit) clear;
// - component 51 (health pools): finite current value on counted pools (fields 0-47);
// - component 29 (player component): non-zero lobby player id (field 0).
func (r *Refs) Value(where string, index, number int, v any) {
	f, isFloat := asFloat(v)
	n, isUint := v.(uint64)
	field := fmt.Sprintf("component %d field %d", index, number)
	switch index {
	case 64:
		switch {
		case number >= 19 && number <= 34 && isFloat:
			r.Checked["value"]++
			if math.IsNaN(f) || math.IsInf(f, 0) {
				r.fail("value", field, "%s: %v is not finite: fire meter and scoreboard display require finite floats", where, f)
			} else if number == 20 && f <= 0 {
				r.fail("value", field, "%s: fire threshold %v must be positive (meter divides by 1.28 * threshold)", where, f)
			}
		case number >= 5 && number <= 18 && isUint:
			r.Checked["value"]++
			if n != 0 && !IsGUID(n) {
				r.fail("value", field, "%s: %#x is neither 0 (no entry) nor a stat GUID", where, n)
			}
		case number >= 37 && number <= 44 && isUint:
			r.Checked["value"]++
			if n > 3 {
				r.fail("value", field, "%s: medal %d: stat rank must be 0 none, 1 gold, 2 silver, or 3 bronze", where, n)
			}
		}
	case 26:
		if number == 0 && isUint {
			r.Checked["value"]++
			if team := n >> 23 & 0x1F; team&(team-1) != 0 {
				r.fail("value", field, "%s: filter %#x has more than one team bit (23-27)", where, n)
			} else if n>>48 != 0 {
				r.fail("value", field, "%s: filter %#x has bits above 47: only the low 48 bits fit in the class word", where, n)
			} else if n&0x10 != 0 {
				r.fail("value", field, "%s: filter %#x sets bit 4: reserved for client-derived dead state", where, n)
			}
		}
	case 51:
		if b, ok := v.([]byte); ok && number < 48 && len(b) == 20 {
			r.Checked["value"]++
			now := float64(math.Float32frombits(binary.LittleEndian.Uint32(b[8:])))
			counted := binary.LittleEndian.Uint32(b) != 0 && b[17] != 0 && b[18] == 0
			if counted && (math.IsNaN(now) || math.IsInf(now, 0)) {
				r.fail("value", field, "%s: counted pool's value %v is not finite", where, now)
			}
		}
	case 29:
		if id, ok := v.(world.DBID); ok && number == 0 {
			r.Checked["value"]++
			if id[0] == 0 {
				r.fail("value", field, "%s: lobby player id 0: null account id is skipped by player cards", where)
			}
		}
	case 75:
		if number <= 5 && isUint {
			r.Checked["value"]++
			if n != 0 && !IsGUID(n) {
				r.fail("value", field, "%s: %#x is neither 0 nor a hero/skin GUID", where, n)
			}
		}
	}
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float32:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}
