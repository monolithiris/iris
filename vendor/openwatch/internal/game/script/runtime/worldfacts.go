// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// Some interfaces of package expr (EntityFramer, FrameClock, NoticeAudience, OwnedCounter, ValueRecords) ask for facts
// of the match or of the game's data. A world gives the ones it has through the optional interfaces below, so that a
// world that knows nothing of the fact leaves the class to Native, as before.

var (
	_ expr.ValueRecords    = (*InstanceContext)(nil)
	_ expr.OwnedCounter    = (*InstanceContext)(nil)
	_ expr.NoticeAudience  = (*InstanceContext)(nil)
	_ expr.FrameClock      = (*InstanceContext)(nil)
	_ expr.HeroRoster      = (*InstanceContext)(nil)
	_ expr.EntityFramer    = (*InstanceContext)(nil)
	_ expr.ButtonTextures  = (*InstanceContext)(nil)
	_ expr.StarScoreTables = (*InstanceContext)(nil)
	_ expr.AIMissions      = (*InstanceContext)(nil)
)

// EntityFramer is a world that knows where its entities stand and how they are turned (expr.Frame).
type EntityFramer interface {
	EntityFrame(entity uint32) (expr.Frame, bool)
}

// EntityFrame implements expr.EntityFramer through the world; a world that is none does not know.
func (c *InstanceContext) EntityFrame(entity uint32) (expr.Frame, bool) {
	c.unrecorded()
	if w, ok := c.inst.Comp.World.(EntityFramer); ok {
		return w.EntityFrame(entity)
	}
	return expr.Frame{}, false
}

// OwnedCounter is a world that knows how many entities of a definition a controller's player has made and are still there.
type OwnedCounter interface {
	OwnedCount(controller uint32, definition uint64) (int, bool)
}

// ValueTotal implements expr.ValueRecords: the total of the value record the config var names, from the graph data, a hero stat
// at the bot's difficulty for an entity a bot plays (graph.Store.GameValue).
func (c *InstanceContext) ValueTotal(cfg any) (float64, bool) {
	c.unrecorded()
	store := c.inst.Comp.Graphs()
	if store == nil {
		return 0, false
	}
	difficulty, bot := c.botDifficulty(data.Obj(cfg)["m_entity"], store)
	return store.GameValue(cfg, bot, difficulty)
}

// botDifficulty is and the difficulty reads, as the world answers them: the entity m_entity names, or its pet
// master (STUConfigVarGetPetMaster), resolved to its controller, must be an AI's
// (STUConfigVarIsEntityAIBot, component 92) that plays a hero (STUConfigVarGetEntityHero, component 75) whose m_isPlaytestReady is
// set, and the world must name the difficulty (STUConfigVarGetDifficulty); bot false otherwise.
func (c *InstanceContext) botDifficulty(field any, store *graph.Store) (uint64, bool) {
	entity := expr.ToEntity(expr.Evaluate(field, c))
	if !expr.ValidEntity(entity) {
		return 0, false
	}
	if master, known := c.Fact(expr.PetOwnerClass, entity, expr.Config{"$": expr.PetOwnerClass}); known {
		if id := expr.ToEntity(master); expr.ValidEntity(id) {
			entity = id
		}
	}
	if controller, known := c.ControllerOf(entity); known {
		if id := expr.ToEntity(controller); expr.ValidEntity(id) {
			entity = id
		}
	}
	if isBot, known := c.Fact(stuname.STUConfigVarIsEntityAIBot, entity, expr.Config{"$": stuname.STUConfigVarIsEntityAIBot}); !known || !expr.Truthy(isBot) {
		return 0, false
	}
	hero, known := c.Fact(heroClass, entity, expr.Config{"$": heroClass, "m_entity": expr.Entity{ID: entity}})
	if asset, isAsset := hero.(expr.Asset); !known || !isAsset || !store.HeroPlaytestReady(asset.GUID) {
		return 0, false
	}
	difficulty, known := c.Fact(stuname.STUConfigVarGetDifficulty, 0, expr.Config{"$": stuname.STUConfigVarGetDifficulty})
	asset, isAsset := difficulty.(expr.Asset)
	if !known || !isAsset {
		return 0, false
	}
	return asset.GUID, true
}

// heroClass is STUConfigVarGetEntityHero {m_entity}: the hero of an entity's component 75.
const heroClass = "STUConfigVarGetEntityHero"

// StackPriority implements expr.StackPriorities: the level and flag of a stack priority record of the graph data.
func (c *InstanceContext) StackPriority(guid uint64) (expr.Priority, bool) {
	store := c.inst.Comp.Graphs()
	if store == nil {
		return expr.Priority{}, false
	}
	record, ok := store.Record(guid)
	if !ok {
		return expr.Priority{}, false
	}
	p, ok := record.Priority()
	return expr.Priority{Level: p.Level, Above: p.Above()}, ok
}

// EnumerationFirstOption implements expr.EnumerationOptions: the first option of an enumeration record of the graph data.
func (c *InstanceContext) EnumerationFirstOption(enum uint64) (uint64, bool) {
	c.unrecorded()
	store := c.inst.Comp.Graphs()
	if store == nil {
		return 0, false
	}
	record, ok := store.Record(enum)
	if !ok {
		return 0, false
	}
	return record.FirstOption()
}

// LoadoutTexture implements expr.LoadoutTextures: the texture of a loadout record (09E) of the graph data.
func (c *InstanceContext) LoadoutTexture(loadout uint64) (uint64, bool) {
	c.unrecorded()
	store := c.inst.Comp.Graphs()
	if store == nil {
		return 0, false
	}
	record, ok := store.Record(loadout)
	if !ok {
		return 0, false
	}
	return record.LoadoutTexture()
}

// LoadoutFacts implements expr.Loadouts: the category, name and target tags of a loadout record (09E) of the graph data.
func (c *InstanceContext) LoadoutFacts(loadout uint64) (expr.LoadoutFacts, bool) {
	c.unrecorded()
	store := c.inst.Comp.Graphs()
	if store == nil {
		return expr.LoadoutFacts{}, false
	}
	record, ok := store.Record(loadout)
	if !ok {
		return expr.LoadoutFacts{}, false
	}
	category, name, tags, ok := record.Loadout()
	return expr.LoadoutFacts{Category: category, Name: name, Tags: tags}, ok
}

// AIMission implements expr.AIMissions: the fields of an AI mission record (STUAIMission, 10D) of the graph data.
func (c *InstanceContext) AIMission(mission uint64) (data.Object, bool) {
	c.unrecorded()
	store := c.inst.Comp.Graphs()
	if store == nil {
		return nil, false
	}
	record, ok := store.Record(mission)
	if !ok || record.Class != expr.AIMissionClass {
		return nil, false
	}
	return record.Fields, true
}

// MapHeaderMusic implements expr.MapMusics: the m_musicTease of a map header of the graph data.
func (c *InstanceContext) MapHeaderMusic(header uint64) (uint64, bool) {
	c.unrecorded()
	store := c.inst.Comp.Graphs()
	if store == nil {
		return 0, false
	}
	return store.MapHeaderMusic(header)
}

// OwnedCount implements expr.OwnedCounter.
func (c *InstanceContext) OwnedCount(controller uint32, definition uint64) (int, bool) {
	c.unrecorded()
	if w, ok := c.inst.Comp.World.(OwnedCounter); ok {
		c.poll(c.Names().OwnedCount())
		return w.OwnedCount(controller, definition)
	}
	return 0, false
}

// Audience implements expr.NoticeAudience: what the world answers for its "everyone" class with its default bytes
// (expr.Everyone: every listener of the match, the asking entity's own among them).
func (c *InstanceContext) Audience() (expr.Array, bool) {
	c.unrecorded()
	everyone := c.Names().Everyone()
	c.poll(everyone)
	v := c.inst.Comp.World.Native(expr.Config{"$": everyone}, c.inst)
	list, ok := v.(expr.Array)
	return list, ok
}

// HeroRoster is a world that knows the hero roster (expr.HeroRoster).
type HeroRoster interface {
	HeroBody(hero uint64) (uint64, bool)
	RosterHeroes() (expr.Array, bool)
}

// HeroImages is a world that knows the hero records' image tables (expr.HeroImages).
type HeroImages interface {
	HeroImage(hero, key uint64) (uint64, bool)
}

// HeroImage implements expr.HeroImages through the world; a world that is none does not know.
func (c *InstanceContext) HeroImage(hero, key uint64) (uint64, bool) {
	c.unrecorded()
	if w, ok := c.inst.Comp.World.(HeroImages); ok {
		return w.HeroImage(hero, key)
	}
	return 0, false
}

// HeroBody implements expr.HeroRoster through the world; a world that is none does not know.
func (c *InstanceContext) HeroBody(hero uint64) (uint64, bool) {
	var body uint64
	var known bool
	if w, ok := c.inst.Comp.World.(HeroRoster); ok {
		body, known = w.HeroBody(hero)
	}
	c.recordMore(recheckRead{kind: readHeroBody, known: known}, recheckMore{key: hero, n: body})
	return body, known
}

// RosterHeroes implements expr.HeroRoster through the world.
func (c *InstanceContext) RosterHeroes() (expr.Array, bool) {
	c.unrecorded()
	if w, ok := c.inst.Comp.World.(HeroRoster); ok {
		return w.RosterHeroes()
	}
	return nil, false
}

// FrameMS implements expr.FrameClock: the length of an update in milliseconds.
func (c *InstanceContext) FrameMS() int {
	return c.inst.Comp.FrameMS
}

// StarScores implements expr.StarScoreTables: the graph data's star score table (guidname.DataPVEScoring) for the match's mode
// (GameMode, the GameSetup's mode the stock reads at +0xb0) at a difficulty; false without the table.
func (c *InstanceContext) StarScores(difficulty uint64) ([]float64, bool) {
	c.unrecorded()
	store := c.inst.Comp.Graphs()
	if store == nil {
		return nil, false
	}
	record, ok := store.Record(guidname.DataPVEScoring)
	if !ok {
		return nil, false
	}
	return record.StarScores(c.GameMode(), difficulty)
}

// ButtonTexture implements expr.ButtonTextures: the texture the graph data's button texture table (guidname.DataCommWheel)
// gives a logical button; false without the table.
func (c *InstanceContext) ButtonTexture(button uint64) (uint64, bool) {
	c.unrecorded()
	store := c.inst.Comp.Graphs()
	if store == nil {
		return 0, false
	}
	record, ok := store.Record(guidname.DataCommWheel)
	if !ok {
		return 0, false
	}
	return record.ButtonTexture(button)
}
