// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package clientcomp maps STU entity definition component classes to wire component indices and their
// transitive component dependencies (tables_gen.go).
package clientcomp

import "slices"

// Movement is the movement state component index (28), required whenever a create record carries a movement block
// (otherwise error 0x40135).
const Movement = 28

// CharacterMover is the character mover component index (31, STUCharacterMoverComponent).
const CharacterMover = 31

// Health is the health component index (51, STUHealthComponent).
const Health = 51

// FilterGate is the filter-gate component index (97) required on candidates tested by masked filters (unless kinds
// match all 0x3FFFFFFF). It is implied as a dependency of components 22, 25, 26, 29, 44, 50, 51, 57, 67, 70, 72,
// 74, 92, and 98.
const FilterGate = 97

// CreateAdds is the base component index (22) implicitly added to every server-created entity alongside its
// definition components. Its dependency set brings components 25, 26 (filter word), and 97 (filter gate), so
// every created entity carries the filter word even if its definition alone (e.g. STUPetComponent) omits it.
const CreateAdds = 22

// Created reports whether a server-created entity of a definition with these component classes has the given
// component index, either directly via Has or implicitly via CreateAdds and its dependencies.
func Created(classes []string, index uint8) bool {
	return Has(classes, index) || CreateAdds == index || slices.Contains(ComponentDeps[CreateAdds], index)
}

// Builds reports whether the client gives an entity with a component of class the component index want: the class's own
// index (ClassComponent) or one its dependency mask adds (ComponentDeps). Component 28 so comes with STUMovementStateComponent (index 28
// itself) and the indices whose mask carries bit 28: 31 (STUCharacterMoverComponent), 32 (STUSimpleMovementComponent), 33
// (STURigidBodyMoverComponent), 34 (STUParametricMovementComponent), 39 (STUMirroredAnimComponent), 53, 86 (STUAIMovementComponent), 121 (STUScriptAnimatedMoverComponent). It agrees with what the
// client had: 0x1C on the doors (39), the physics prop 0x036C (33) and Junkrat's mine 0x00AE (32); none on the Tutorial's
// weapon-step target 0x1330 (model 4, statescript 47) or Moira's Fade voice pet 0x1ED3 (1, 47, 72, 78).
func Builds(class string, want uint8) bool {
	built, ok := classBuilds[class]
	return ok && built[want/64]&(1<<(want%64)) != 0
}

// classBuilds is, by class, the component indices Builds answers true for: the class's own and its mask's, as bits. One lookup
// in place of two and a walk of the mask's list: a made entity's components are asked at every update.
var classBuilds = func() map[string][4]uint64 {
	out := make(map[string][4]uint64, len(ClassComponent))
	for class, index := range ClassComponent {
		var bits [4]uint64
		bits[index/64] |= 1 << (index % 64)
		for _, dep := range ComponentDeps[index] {
			bits[dep/64] |= 1 << (dep % 64)
		}
		out[class] = bits
	}
	return out
}()

// HasMovement reports whether the client builds an entity of a definition with these component classes with component 28.
// A definition without a component list (a body's: heroes, the player, mode entities) has it.
func HasMovement(classes []string) bool { return Has(classes, Movement) }

// Has reports whether the client builds an entity of a definition with these component classes with the component index
// (Builds of any class). A definition without a component list (a body's: heroes, the player, mode entities) has every one.
func Has(classes []string, index uint8) bool {
	if len(classes) == 0 {
		return true
	}
	for _, class := range classes {
		if Builds(class, index) {
			return true
		}
	}
	return false
}
