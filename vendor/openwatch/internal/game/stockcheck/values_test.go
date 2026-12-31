// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

// The value rules refuse what the stock readers of components 64 and 75 misread and take the values a match sends.
func TestComponentValuesRefuseWhatTheStockReadersMisread(t *testing.T) {
	t.Parallel()
	stat := uint64(guidname.StatAssists)
	good := map[int]map[int]any{
		64: {5: stat, 11: uint64(0), 19: float32(0), 20: float32(225), 24: float32(27.85), 40: uint64(1)},
		75: {0: uint64(0x02E0000000000162), 3: uint64(0)},
	}
	r := NewRefs(nil)
	r.Components("good", good)
	if len(r.Violations) != 0 || r.Checked["value"] != 8 {
		t.Fatalf("a match's values: %v, checked %d", r.Violations, r.Checked["value"])
	}
	for name, c := range map[string]map[int]map[int]any{
		"threshold 0":     {64: {20: float32(0)}},
		"NaN score":       {64: {19: float32(math.NaN())}},
		"inf value":       {64: {30: float32(math.Inf(1))}},
		"stat not a GUID": {64: {13: uint64(7)}},
		"medal 4":         {64: {38: uint64(4)}},
		"hero not a GUID": {75: {0: uint64(0x10)}},
	} {
		r := NewRefs(nil)
		r.Components(name, c)
		if len(r.Violations) != 1 || r.Violations[0].Type != "value" {
			t.Errorf("%s: %v", name, r.Violations)
		}
	}
}

// The cf2 rules: the filter word (26), the pools (51) and the lobby player id (29) as their stock readers take them.
func TestFilterPoolAndPlayerValuesRefuseWhatTheStockReadersMisread(t *testing.T) {
	t.Parallel()
	nan := world.Pool(1, world.HealthPool, 200, float32(math.NaN()))
	uncounted := append([]byte(nil), nan...)
	uncounted[17] = 0
	good := map[int]map[int]any{
		26: {0: uint64(0x10814041)},
		51: {0: world.Pool(1, world.ShieldsPool, 50, 50), 32: world.Pool(2, world.HealthPool, 200, 120), 33: uncounted},
		29: {0: world.DBID{2, 0x0100000000000000}, 1: "A"},
	}
	r := NewRefs(nil)
	r.Components("good", good)
	if len(r.Violations) != 0 || r.Checked["value"] != 5 {
		t.Fatalf("a match's values: %v, checked %d", r.Violations, r.Checked["value"])
	}
	for name, c := range map[string]map[int]map[int]any{
		"two team bits":  {26: {0: uint64(0x1800000)}},
		"bit 48":         {26: {0: uint64(1<<48 | 0x800000)}},
		"dead bit":       {26: {0: uint64(0x800010)}},
		"NaN pool":       {51: {32: nan}},
		"null player id": {29: {0: world.DBID{0, 0x0100000000000000}}},
	} {
		r := NewRefs(nil)
		r.Components(name, c)
		if len(r.Violations) != 1 || r.Violations[0].Type != "value" {
			t.Errorf("%s: %v", name, r.Violations)
		}
	}
}
