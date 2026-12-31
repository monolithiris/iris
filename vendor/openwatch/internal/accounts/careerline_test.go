// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"encoding/json"
	"math"
	"testing"
)

// A career line takes only finite values above 0: an infinite one (a broken rate, a division by a zero time) would make
// the whole profile unwritable, since json.Marshal refuses it. Catches: +Inf taken by Add, Max or Min.
func TestACareerLineTakesNoInfiniteValue(t *testing.T) {
	t.Parallel()
	const stat = 0x0860000000000021
	l := CareerLine{}
	l.Add(stat, 5)
	l.Add(stat, math.Inf(1))
	l.Max(0x0860000000000022, math.Inf(1))
	l.Min(0x0860000000000023, math.Inf(1))
	if len(l) != 1 || l[guidText(stat)] != 5 {
		t.Fatalf("line %v, want only the 5 added", l)
	}
	if _, err := json.Marshal(l); err != nil {
		t.Fatalf("the line no longer saves: %v", err)
	}
}
