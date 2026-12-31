// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stats

// DerivedSource reads the operands of a derived stat.
type DerivedSource interface {
	Derivation(stat uint64) (op int, of, with uint64, ok bool)
}

// ResolveValue reads a recorded or derived stat.
func ResolveValue(source DerivedSource, lookup func(uint64) (float64, bool), stat uint64) (float64, bool) {
	return resolveValue(source, lookup, stat, 0)
}

func resolveValue(source DerivedSource, lookup func(uint64) (float64, bool), stat uint64, depth int) (float64, bool) {
	if value, ok := lookup(stat); ok {
		return value, true
	}
	if source == nil || depth > 6 {
		return 0, false
	}
	op, of, with, derived := source.Derivation(stat)
	if !derived {
		return 0, false
	}
	x, okX := resolveValue(source, lookup, of, depth+1)
	if op == 0 {
		return x, okX
	}
	y, okY := resolveValue(source, lookup, with, depth+1)
	if !okX && !okY {
		return 0, false
	}
	switch op {
	case 1:
		if y == 0 {
			return 0, false
		}
		return x / y, true
	case 2:
		return x - y, true
	case 3:
		return x + y, true
	}
	return 0, false
}
