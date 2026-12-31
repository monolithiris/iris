// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/graph"
)

// Catches (p110_word3): the server took a made entity whose definition brings no component 97 (a model and a statescript) for
// one the client builds without it, so every filter with a mask but any kind refused it; the client's create reader (
// ) adds component 22, and so 25, 26 and 97, to every entity the server creates (clientcomp.Created).
func TestAServerMadeEntityHasTheFilterGate(t *testing.T) {
	t.Parallel()
	for _, classes := range [][]string{
		{"STUModelComponent", "STUStatescriptComponent"},
		{"STUModelComponent", "STUHealthComponent"},
		{"STUPetComponent"},
		nil,
	} {
		e := &Entity{Record: graph.Entity{Components: classes}}
		if e.Ungated() {
			t.Errorf("%v: ungated, want component 97 from the create reader", classes)
		}
	}
}
