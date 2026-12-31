// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package clientcomp

import (
	"slices"
	"testing"
)

// Catches: Builds answers from its table of bits what the class's index and its mask's list answer, for every class and index.
func TestBuildsIsTheClassAndItsMask(t *testing.T) {
	t.Parallel()
	for class, index := range ClassComponent {
		for want := range 256 {
			w := uint8(want)
			if got, real := Builds(class, w), index == w || slices.Contains(ComponentDeps[index], w); got != real {
				t.Fatalf("Builds(%s, %d) = %t, its index and mask give %t", class, w, got, real)
			}
		}
	}
	if Builds("STUNoSuchComponent", Movement) {
		t.Fatal("a class the client does not know builds a component")
	}
}

// Catches: a pet's definition (STUPetComponent: 25, 72, 96, 97) brings no component 26 on its own, yet a created pet
// carries 26 because every entity creation implicitly adds component 22 (bringing 22, 25, 26, and 97).
func TestAServerCreateHasTheFilterWord(t *testing.T) {
	t.Parallel()
	pet := []string{"STUPetComponent"}
	if Has(pet, 26) {
		t.Fatalf("the pet definition alone brings 26: the case is gone")
	}
	for _, index := range []uint8{22, 25, 26, FilterGate} {
		if !Created(pet, index) {
			t.Errorf("a created pet lacks component %d", index)
		}
	}
	if Created(pet, Movement) {
		t.Errorf("a created pet has component %d, which neither its definition nor the create reader's 22 brings", Movement)
	}
}
