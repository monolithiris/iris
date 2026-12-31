// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// The match's indexes as the worlds of the bodies and the made entities reach them (nt_sweep's census: the classes that ask them
// have no world test in the client, INFERRED: and not read).

// Tagged, TagsOf, WithFlags and FlagsOf implement runtime.Directory and runtime.FlagDirectory for a made entity's world.
func (h madeHost) Tagged(tag uint64) []uint32 { return objectHost(h).Tagged(tag) }
func (h madeHost) TagsOf(entity uint32) (map[uint64]bool, bool) {
	return objectHost(h).TagsOf(entity)
}
func (h madeHost) WithFlags(mask uint32) []uint32 { return h.m.withFlags(mask) }
func (h madeHost) FlagsOf(entity uint32) uint32   { return h.m.flagsOf(entity) }

// EntityFacts implements driver.PossessionFacts for a made entity's world and a map object's: what the match knows of an
// entity (filterFacts), which answers STUConfigVarGetPrimaryAndCurrentPossessedEntities there.
func (h madeHost) EntityFacts(entity uint32) (driver.EntityFacts, bool) {
	return h.m.filterFacts(nil, entity)
}
func (h objectHost) EntityFacts(entity uint32) (driver.EntityFacts, bool) {
	return h.m.filterFacts(nil, entity)
}

// AddTags and RemoveTags implement runtime.Tagger for a made entity's world, as tagRouter does for a body's.
func (h madeHost) AddTags(entity uint32, tags []uint64)    { tagRouter(h).AddTags(entity, tags) }
func (h madeHost) RemoveTags(entity uint32, tags []uint64) { tagRouter(h).RemoveTags(entity, tags) }

// ListEntities implements nodes.EntityLister for a made entity's world.
func (h madeHost) ListEntities(inst *runtime.Instance, tags nodes.TagFilter, hasTags bool, filter data.Object) ([]uint32, bool) {
	return h.m.listEntities(inst, tags, hasTags, filter), true
}

// SpeakFor says a line a made entity's graph asks.
func (h madeHost) SpeakFor(s nodes.Speech) (float64, bool) { return h.m.speakFor(s) }

// ListEntities implements nodes.EntityLister for a body's world (driver.BodyWorld.TagIndex).
func (h objectHost) ListEntities(inst *runtime.Instance, tags nodes.TagFilter, hasTags bool, filter data.Object) ([]uint32, bool) {
	return h.m.listEntities(inst, tags, hasTags, filter), true
}

// ListControlled implements driver.ControlLister for a made entity's world and a body's: the entity steps' walk (listControlled).
func (h madeHost) ListControlled(inst *runtime.Instance, filter data.Object) ([]driver.Controlled, bool) {
	return h.m.listControlled(inst, filter), true
}

// ListControlled implements driver.ControlLister for a body's world (driver.BodyWorld.TagIndex).
func (h objectHost) ListControlled(inst *runtime.Instance, filter data.Object) ([]driver.Controlled, bool) {
	return h.m.listControlled(inst, filter), true
}

// listControlled is the entity steps' walk for a graph that is not the mode's: the same walk as the mode's (ListControlledIn).
func (m *Match) listControlled(inst *runtime.Instance, filter data.Object) []driver.Controlled {
	return modescript.ListControlledIn(m.searchableEntities, func(entity uint32) (driver.EntityFacts, bool) { return m.filterFacts(nil, entity) },
		inst, filter)
}

// listEntities is the one-shot entity search for a graph that is not the mode's: the same search as the mode's (ListEntities).
func (m *Match) listEntities(inst *runtime.Instance, tags nodes.TagFilter, hasTags bool, filter data.Object) []uint32 {
	return modescript.ListEntities(objectHost{m}, m.searchableEntities, func(entity uint32) (driver.EntityFacts, bool) { return m.filterFacts(nil, entity) },
		inst, tags, hasTags, filter)
}
