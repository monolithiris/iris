// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package version

import "testing"

func TestParseAndCompare(t *testing.T) {
	for _, valid := range []struct {
		raw  string
		want [3]int
	}{
		{"v0.0.1", [3]int{0, 0, 1}},
		{"v1.0.0", [3]int{1, 0, 0}},
		{"v1.12.34", [3]int{1, 12, 34}},
	} {
		got, ok := Parse(valid.raw)
		if !ok || got != valid.want {
			t.Fatalf("Parse(%q) = (%v, %v), want (%v, true)", valid.raw, got, ok, valid.want)
		}
	}
	for _, bad := range []string{"", "1.0.0", "v1.0", "v01.0.0", "v1.0.0-rc1", "v1.-1.0", "unstamped"} {
		if _, ok := Parse(bad); ok {
			t.Fatalf("Parse(%q) succeeded, want false", bad)
		}
	}
	for _, tc := range []struct {
		a, b string
		want int
		ok   bool
	}{
		{"v1.0.0", "v1.0.0", 0, true},
		{"v1.0.0", "v1.0.1", -1, true},
		{"v1.2.0", "v1.1.9", 1, true},
		{"v2.0.0", "v1.9.9", 1, true},
		{"v1.0.0", "unstamped", 0, false},
	} {
		got, ok := Compare(tc.a, tc.b)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("Compare(%q, %q) = (%d, %v), want (%d, %v)", tc.a, tc.b, got, ok, tc.want, tc.ok)
		}
	}
}
