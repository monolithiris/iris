// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"testing"

	"openwatch/internal/game/props"
	"openwatch/internal/game/stu/schema"
)

// A damage zone that leaves its health or level out holds the zone class's initializers, 100 and 0, where the health was a
// hand 25.
func TestAZoneLeavingItsFieldsOutHoldsTheSchemasInitializers(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := NewMapper(reg).zoneDefaults(), (props.Zone{Health: 100, Level: 0}); got != want {
		t.Fatalf("the zone defaults are %+v, want %+v", got, want)
	}
}
