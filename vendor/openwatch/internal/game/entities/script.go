// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"fmt"

	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/pools"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// start makes the entity's statescript: its definition's initial graphs 1..N in definition order with their schema
// overrides, then its weapon manager and weapons, all run from their Entries in the frame it is made in. A definition with
// a statescript component and no graph the data has gets an empty one; one with neither, none.
func (e *Entity) start() error {
	if e.Body {
		return e.startBody()
	}
	s := e.set
	w := &entityWorld{BaseWorld: runtime.BaseWorld{Hero: e.Hero, Mode: s.cfg.Mode, Rules: s.cfg.rules(), Warn: s.warn, NoAsked: s.cfg.NoAsked}, set: s, entity: e}
	var world runtime.World = w
	if s.cfg.Broadcast != nil {
		world = broadcastingWorld{w}
	}
	comp := runtime.NewComponent(runtime.Config{
		Entity: e.ID, FrameMS: s.cfg.FrameMS, World: world, Registry: s.cfg.Registry, Graphs: s.cfg.Graphs, Rand: s.cfg.Rand,
		Names: s.cfg.Names, Log: s.cfg.Log, Warn: s.warn,
	})
	comp.PublicDefaults = e.Pawn != 0 // an AI controller's graphs lean on their schema's values: 0xD9F #8396, 0xDEE #4074
	comp.Frame, comp.Now = s.frame, s.frame*s.cfg.FrameMS
	var created []*runtime.Instance
	add := func(index, id int, values []runtime.VarValue) error {
		if s.cfg.Swaps != nil && index != graph.NoGraph {
			index = s.cfg.Swaps.Replacement(index)
		}
		if index == graph.NoGraph {
			return nil
		}
		g := s.cfg.Graphs.Graph(index)
		if g == nil {
			runtime.CensusLackedGraph("made", index)
			return nil
		}
		inst, err := comp.Create(g, id, nil, -1, values, false)
		if err == nil {
			created = append(created, inst)
		}
		return err
	}
	for number, item := range e.Record.Graphs {
		if err := add(item.Graph, number+1, Overrides(item, s.warn, s.cfg.Names)); err != nil { // the ids start at 1
			return err
		}
	}
	if s.cfg.Swaps != nil {
		for k, index := range s.cfg.Swaps.Added(e.Record.GUID) {
			if err := add(index, len(e.Record.Graphs)+k+1, nil); err != nil {
				return err
			}
		}
	}
	for _, index := range append([]int{e.Record.Manager}, e.Record.Weapons...) {
		if err := add(index, runtime.NoID, nil); err != nil {
			return err
		}
	}
	for _, item := range e.added { // HYPOTHESIS: after its own, as a body's added graphs (driver.Config.Added)
		if err := add(item.Graph, runtime.NoID, Overrides(item, s.warn, s.cfg.Names)); err != nil {
			return err
		}
	}
	if len(created) == 0 && !e.Record.Has(statescriptClass) {
		return nil
	}
	e.comp = comp
	e.script = driver.Wrap(e.ID, comp, s.cfg.Graphs, s.cfg.Encoder)
	// the definition's schema (m_initialGlobalValues): the client's component start writes it with once it made the graphs
	comp.SeedEntityVars(runtime.SchemaValues(e.Record.Schema, s.warn, s.cfg.Names, nil))
	if clientcomp.Has(e.Record.Components, clientcomp.Health) {
		driver.SeedHealthFactors(comp) // the client's first component update
	}
	for _, inst := range created {
		inst.Init()
	}
	comp.RunFrame(s.frame, nil)
	e.script.Frame = s.frame
	return nil
}

// startBody makes a body pet's statescript, a player body's (driver.New) but for its owner: Partner is the master's entity, the
// messages for it go by tellMaster, and GetOwner is the pet itself. The graphs first run in the set's next step (Defer): the
// graph that makes the pet is in the middle of its master's frame and has still to reach its possession states, and the pet's graphs
// read their controller. The pet's HealthPool states make its pools (beginPool, endPool); until they do, the script is told the
// pools of its definition as its health, or a graph that reads it at the start would find it dead.
func (e *Entity) startBody() error {
	s := e.set
	health := 0.0
	if p, has := pools.Of(s.cfg.Graphs, e.Record.Graphs); has {
		health = p.Health + p.Armour + p.Shields
	}
	host, _ := s.cfg.Host.(BodyHost)
	_, err := driver.New(driver.Config{
		Hero: e.Hero, Entity: e.ID, StartFrame: s.frame, Quanta: s.cfg.FrameMS * 1000, Mode: s.cfg.Mode, Health: health,
		Body: e.Definition, Partner: e.Master, HasPartner: e.Master != 0, Defer: true, NoAsked: s.cfg.NoAsked, Graphs: s.cfg.Graphs, Rules: s.cfg.Rules, Swaps: s.cfg.Swaps,
		RayFilters: s.cfg.RayFilters, Added: e.added,
		Names: s.cfg.Names, Registry: s.cfg.Registry, Rand: s.cfg.Rand, Encoder: s.cfg.Encoder, Log: s.cfg.Log,
		Wire: func(b *driver.BodyScript) {
			b.World.Made = s
			if host != nil {
				host.WireBody(e, b)
			}
			b.World.AIValues = e.aiValues
			b.World.Concealed = nil // its states hide the pet, whose word the set sends, not the master (driver.BodyWorld.Conceal)
			e.script, e.comp = b, b.Comp
			graphs, definition := s.cfg.Graphs, e.Definition
			b.Comp.Aliases = func(id uint64) uint64 { // what a hit reaction's STUStatescriptActionFindAnimation finds (animset.Set.Selectors)
				if set := graphs.BlendSet(graphs.ModelBlendSet(definition)); set != nil {
					return set.Selectors[uint32(id)]
				}
				return 0
			}
			b.World.PoolBegin, b.World.PoolEnd = e.beginPool, e.endPool
			// a DefaultAIFacing state of the body's own graphs writes the body's component 86 (driver/ai_facing.go); the body
			// runs no AI engine, so its other AI states ask for nothing, as before
			b.World.AI.Request = e.facing.File
			b.World.AI.Classes = driver.IsFacingClass
		},
	})
	if err != nil {
		e.script, e.comp = nil, nil
		return err
	}
	if host != nil {
		host.BodyStarted(e)
	}
	return nil
}

// Overrides are the values an initial graph's variables start with, as its entry in a definition lists them; a map's entry for a
// placeable has the same form. Where a variable is listed twice the later entry holds.
func Overrides(item graph.BodyGraph, warn *expr.Warner, names *expr.Names) []runtime.VarValue {
	return runtime.GraphOverrides(item.Overrides, warn, names, nil)
}

// runScript runs the graph its maker had it play (a landing spec's) as a launch on the entity: its sender is the maker, which
// the instance holds in its source variable as every launched or applied instance of the client does (HYPOTHESIS, gap-projectile-confirmation, for a
// landing, as for an aura: the client's landing code is not read). An entity with no statescript runs none. After
// commit c6a7e5c6 (entities/script.go runScript).
func (e *Entity) runScript(m nodes.Making) {
	if e.comp == nil {
		e.set.warn.Once(fmt.Sprintf("noscript%X", e.Definition), "[entities] entity %016X runs no statescript: the graph %04X its maker named is not run",
			e.Definition, m.Script.Index)
		return
	}
	e.comp.Launch(runtime.Launch{
		Graph: m.Script, Policy: runtime.LaunchAnother, Sender: m.Maker, Instigator: m.Maker,
		Schema: []runtime.VarValue{{Scope: expr.InstanceScope, ID: runtime.OwnerVar, Value: expr.Entity{ID: m.Maker}}},
	})
	e.comp.RunFrame(e.set.frame, nil)
}
