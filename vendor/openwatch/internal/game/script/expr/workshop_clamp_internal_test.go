// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"reflect"
	"testing"
)

// Catches: a list parameter of STUConfigVarGetCGLogicValue clamped when both bounds are 0, or left unclamped otherwise (client:
// tag 0xc with min == max == 0 passes; else clamps item by item).
func TestWorkshopListParameterClampsItemByItem(t *testing.T) {
	if got, want := clampParameter(Array{5000, true}, 0, 0, true), (Array{5000, true}); !reflect.DeepEqual(got, want) {
		t.Errorf("no range: got %#v, want %#v", got, want)
	}
	if got, want := clampParameter(Array{5000, -1, 3.5}, 0, 10, true), (Array{10, 0, 3.5}); !reflect.DeepEqual(got, want) {
		t.Errorf("range: got %#v, want %#v", got, want)
	}
}
