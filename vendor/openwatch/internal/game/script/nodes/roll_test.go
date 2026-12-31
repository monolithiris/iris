// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/roles"
)

// The roll's state class is the role table's modifier.reel (the client's mover modifier class 15) and the registry models it.
func TestTheRollStateIsTheReelRoleAndModelled(t *testing.T) {
	t.Parallel()
	if class := roles.Default().Class("modifier.reel"); class != mover.RollStateClass {
		t.Fatalf("the role modifier.reel is %s, the mover's roll state %s", class, mover.RollStateClass)
	}
	if !nodes.New().Models(mover.RollStateClass) {
		t.Fatalf("%s has no model", mover.RollStateClass)
	}
}
