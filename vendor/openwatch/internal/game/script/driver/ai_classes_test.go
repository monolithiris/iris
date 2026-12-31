// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/nodes"
)

// Catches: a made body with no AI engine, given a request only for its default facing record, taking every AI state of
// its own graphs: each such state then evaluated its whole config for a request no one read (the structs of a hit
// reactions state's lists, asked as config vars, 1.2 million times in an Uprising run).
func TestABodyWorldTakesOnlyTheAIClassesItsMatchNames(t *testing.T) {
	const hitReactions = "STUStatescriptStateAIHitReactions"
	w := &BodyWorld{}
	w.AI.Request = func(nodes.AIState, bool) {}
	if !w.TakesAIClass(hitReactions) || !w.TakesAIClass(defaultFacingClass) {
		t.Fatal("a world with a request and no class list takes every class")
	}
	w.AI.Classes = IsFacingClass
	if !w.TakesAIClass(defaultFacingClass) {
		t.Fatal("the default facing class is not taken")
	}
	if w.TakesAIClass(hitReactions) {
		t.Fatal("a class the match did not name is taken")
	}
}
