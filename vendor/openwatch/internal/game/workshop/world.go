// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Globals is the Workshop's global variable store as the action graphs reach it: "Set Global Variable" (0x1367) writes
// variable 0x4933[0] of the settings entity STUConfigVarGetMasterEntity (nodes.EntityVarWriter), so the global variables are that entity's
// variables. It wraps the world the players' components run in.
type Globals struct {
	runtime.World
	Entity uint32             // the settings (mode) entity
	Vars   map[int]expr.Value // variable id -> value
	// Players holds the player variables (Set Player Variable writes entity variable 0xFF7F + i of a player entity).
	Players map[uint32]map[int]expr.Value
	live    map[uint32]*runtime.Component // the players of the current tick and their components (SetPlayers)
	// settings is the settings entity's component when the action graphs run on it (SetPlayers): its variables are the globals.
	settings *runtime.Component
}

// workshopVarBase is Workshop variable 0's entity variable key (0xFF7F + i, opcode 72).
const workshopVarBase = 0xFF7F

// NewGlobals is a store over world for the settings entity.
func NewGlobals(world runtime.World, entity uint32) *Globals {
	return &Globals{World: world, Entity: entity, Vars: map[int]expr.Value{}, Players: map[uint32]map[int]expr.Value{}}
}

// Native answers the settings entity (STUConfigVarGetMasterEntity) and leaves the rest to the wrapped world.
func (g *Globals) Native(cfg expr.Config, instance *runtime.Instance) expr.Value {
	if cfg["$"] == stuname.STUConfigVarGetMasterEntity {
		return expr.Entity{ID: g.Entity}
	}
	return g.World.Native(cfg, instance)
}

// EntityVar reads a global variable of the settings entity.
func (g *Globals) EntityVar(entity uint32, id int) expr.Value {
	if entity == g.Entity {
		if g.settings != nil { // the action graphs run there: Set Global Variable writes its own entity's variables
			if v := g.settings.EntityVar(id, false); v != nil {
				return v.Value()
			}
			return nil
		}
		return g.Vars[id]
	}
	if v, ok := g.PlayerVar(entity, id); ok {
		return v
	}
	return g.World.EntityVar(entity, id)
}

// PlayerVar is a player's variable: the variable of the component the player's action graphs run on (a graph writing its own
// player's variable keeps it there, nodes.writeEntityVar), else Players (no component this tick).
func (g *Globals) PlayerVar(entity uint32, id int) (expr.Value, bool) {
	if c := g.live[entity]; c != nil {
		if v := c.EntityVar(id, false); v != nil {
			return v.Value(), true
		}
		return nil, false
	}
	v, ok := g.Players[entity][id]
	return v, ok
}

// EntityValid knows the settings entity and the players the rules run for (Set/Modify Player Variable check the player
// before they write: without this their writes went nowhere).
func (g *Globals) EntityValid(entity uint32) bool {
	_, player := g.live[entity]
	return entity == g.Entity || player || g.World.EntityValid(entity)
}

// SetPlayers is the players the rules run for this tick and their components (Executor.Tick).
func (g *Globals) SetPlayers(players []Player) {
	if g.live == nil {
		g.live = make(map[uint32]*runtime.Component, len(players))
	}
	clear(g.live)
	g.settings = nil
	for _, p := range players {
		c := p.actions() // the player's variables are the variables of the component its action graphs write
		if c.Entity != p.Entity {
			if c.Entity == g.Entity {
				g.settings = c // the action graphs run on the settings entity: the globals are its variables
			}
			c = p.Comp // the player's own Workshop component keeps its variables
		}
		g.live[p.Entity] = c
	}
}

// SetSettings makes c, a component of the settings entity (the one Ongoing - Global's actions run on), the store of the
// global variables for this tick.
func (g *Globals) SetSettings(c *runtime.Component) {
	if c != nil && c.Entity == g.Entity {
		g.settings = c
	}
}

// WriteEntityVar writes a global variable (nodes.EntityVarWriter).
func (g *Globals) WriteEntityVar(entity uint32, id int, value expr.Value) bool {
	if entity == g.Entity {
		if g.settings != nil {
			g.settings.Set(id, value)
			return true
		}
		g.Vars[id] = value
		return true
	}
	if id >= workshopVarBase {
		if c := g.live[entity]; c != nil { // another player's graph writes this player's variable: into its component, the one store
			c.Set(id, value)
			return true
		}
		if g.Players[entity] == nil {
			g.Players[entity] = map[int]expr.Value{}
		}
		g.Players[entity][id] = value
		return true
	}
	return false
}

// HeroBody implements runtime.HeroRoster through the wrapped world; a world that does not
// hold the roster does not know.
func (g *Globals) HeroBody(hero uint64) (uint64, bool) {
	if r, ok := g.World.(runtime.HeroRoster); ok {
		return r.HeroBody(hero)
	}
	return 0, false
}

// RosterHeroes implements runtime.HeroRoster through the wrapped world (STUConfigVarGetAllPlaytestReadyHeroes).
func (g *Globals) RosterHeroes() (expr.Array, bool) {
	if r, ok := g.World.(runtime.HeroRoster); ok {
		return r.RosterHeroes()
	}
	return nil, false
}
