// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package roles_test

import (
	"testing"

	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/stu/schema"
)

// This test fails in two cases. The schema has lost a class or a field that a role names: the server then stops evaluating that
// class (a movement modifier, a world fact), though the graphs still use it. Or the class or field is there with another
// structure: the VM then reads a field of a different class under that role.
// Every role of the shipped table holds by structure against the shipped schema. This is the test a new game version
// breaks first: it names each entry that no longer matches (the class gone, its parent, size, own fields or a field's name
// or type changed), and ` roles` lists the same with the classes that have the structure the entry describes.
func TestEveryRoleOfTheTableHoldsAgainstTheShippedSchema(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range roles.Default().Verify(reg, nil) {
		if f.Level == roles.Broken {
			t.Errorf("role %s (%s): %s", f.Role, f.Class, f.Message)
		}
	}
}
