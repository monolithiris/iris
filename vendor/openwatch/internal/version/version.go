// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package version holds the build's identity, stamped in at build time.
package version

import (
	"strconv"
	"strings"
)

// Commit is the source commit the program was built from. tools/build.py sets it; a plain go build leaves it.
var Commit = "unstamped"

// Release is the version of the release the program is of (v1.0.0), stamped in for a release build; empty for any other.
var Release string

// Full is the release, when there is one, and the commit.
func Full() string {
	if Release == "" {
		return Commit
	}
	return Release + " " + Commit
}

// Parse parses a strict vMAJOR.MINOR.PATCH release version. Pre-releases and unstamped strings return ok=false.
func Parse(raw string) (v [3]int, ok bool) {
	if !strings.HasPrefix(raw, "v") {
		return v, false
	}
	parts := strings.Split(strings.TrimPrefix(raw, "v"), ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || strconv.Itoa(n) != p {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// Compare compares two strict vMAJOR.MINOR.PATCH release versions, returning -1, 0, or 1 when both are valid.
func Compare(a, b string) (int, bool) {
	va, okA := Parse(a)
	vb, okB := Parse(b)
	if !okA || !okB {
		return 0, false
	}
	for i := range va {
		if va[i] < vb[i] {
			return -1, true
		}
		if va[i] > vb[i] {
			return 1, true
		}
	}
	return 0, true
}
