// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/driver"
)

// tagDirectory holds the tags the graphs gave entities.
type tagDirectory map[uint32]map[uint64]bool

func (d tagDirectory) Tagged(tag uint64) []uint32 { return nil }

func (d tagDirectory) TagsOf(entity uint32) (map[uint64]bool, bool) {
	tags, ok := d[entity]
	return tags, ok
}

// Catches: a filter's tag lists (STUConfigVarFilter m_requireTargetTags) testing an entity by its own tags alone: Uprising's final yard 0xE05
// n7 counts the OR14s by the tag 0x373 their wave gives them (0xD1C n56, AddTargetTags), found none and never ended.
func TestAFiltersTagsAreTheEntitysOwnAndTheGivenOnes(t *testing.T) {
	const body, given, own = 7, 0x0D60000000000373, 0x0D60000000000100
	facts := func(entity uint32) (driver.EntityFacts, bool) {
		return driver.EntityFacts{Tags: []uint64{own}}, entity == body
	}
	tags, known := filterTags(tagDirectory{body: {given: true}}, facts, body)
	if !known || !slices.Contains(tags, given) || !slices.Contains(tags, own) {
		t.Fatalf("tags %X, known %v: want both the given and the own tag", tags, known)
	}
	if tags, known := filterTags(tagDirectory{}, facts, body); !known || len(tags) != 1 {
		t.Errorf("no given tag: %X %v", tags, known)
	}
	if _, known := filterTags(tagDirectory{}, facts, 8); known {
		t.Error("an entity nobody knows is known")
	}
}
