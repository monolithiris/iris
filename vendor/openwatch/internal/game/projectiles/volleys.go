// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"slices"
	"sort"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// names are the volley's field names and the projectiles' numbers, from the tables the state's component was given
// (expr.Names.Volley).
func names(state *runtime.State) expr.VolleyNames { return state.Inst.Comp.Names().Volley() }

// number evaluates a volley field as a number, def when it has none.
func number(state *runtime.State, name string, def float64) float64 {
	cfg := state.Node.Field(name)
	if cfg == nil {
		return def
	}
	switch v := state.Evaluate(cfg, false).(type) {
	case bool:
		if v {
			return 1
		}
		return 0
	case int:
		return float64(v)
	case float64:
		return v
	}
	return def
}

// Sync is a volley's resolved sync: LET_GAME_DECIDE (0) is NONE (3) for a volley of 2
// or more shots at 5.5 a second or more, SHOTS_ONLY (2) without a lifetime or with more than 7 projectiles a shot,
// else SHOTS_AND_PROJECTILES (1).
func Sync(state *runtime.State) int {
	n := names(state)
	if sync := int(number(state, n.Sync, 0)); sync != 0 {
		return sync
	}
	if number(state, n.Burst, 1) >= 2 && number(state, n.Rate, 0) >= 5.5 {
		return 3
	}
	if number(state, n.Lifetime, 0) < 1.19e-5 || number(state, n.PerShot, 1) > maxPerShot {
		return 2
	}
	return 1
}

// defs are every definition GUID a projectile entity field names (both sides of a condition). The JSON keys of a node are an
// unordered map here, so the sides of a condition are visited in key order, not in the file's.
func defs(n expr.VolleyNames, cfg any) []uint64 {
	var out []uint64
	switch x := cfg.(type) {
	case data.Object:
		if x["$"] == n.LiteralClass {
			if guid := data.GUID(x[n.LiteralGUID]); guid != 0 {
				out = append(out, guid)
			}
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, defs(n, x[k])...)
		}
	case data.List:
		for _, v := range x {
			out = append(out, defs(n, v)...)
		}
	}
	return out
}

// definitions are the projectile definitions a volley's projectile entity names: the class default for a literal that stores
// none (named false: the data holds no GUID and the client constructor's value stands, expr.VolleyNames.DefaultDefinition),
// else every one defs finds.
func definitions(n expr.VolleyNames, entity any) (found []uint64, named bool) {
	obj, ok := entity.(data.Object)
	if !ok {
		return nil, false
	}
	if obj["$"] == n.EntityClass {
		if lit, ok := obj[n.Definition].(data.Object); ok && lit["$"] == n.LiteralClass && data.GUID(lit[n.LiteralGUID]) == 0 {
			return []uint64{n.DefaultDefinition}, false
		}
	}
	found = defs(n, obj)
	return found, len(found) > 0
}

// NamelessDefinition is the class default a volley's projectile entity stands for when its literal stores no GUID, 0 when the
// entity names one (or is not a literal).
func NamelessDefinition(state *runtime.State) uint64 {
	if found, named := definitions(names(state), state.Node.Field(names(state).Projectile)); !named && len(found) == 1 {
		return found[0]
	}
	return 0
}

// Grant is one leased definition of a body: the projectiles a shot of it makes at most (the ids the client's allocator hands
// out for one frame, a power of two) and so the frames one window of ids covers.
type Grant struct {
	Definition uint64
	PerFrame   int
}

// FrameSpan is the frames one window of the grant covers: LeaseSpan ids, PerFrame of them for each frame.
func (g Grant) FrameSpan() int { return LeaseSpan / g.PerFrame }

// maxPerShot is the most projectiles one shot of a sync 1 volley makes: a volley of more is sync SHOTS_ONLY.
const maxPerShot = 7

// perShotCeiling is the most projectiles a shot of the volley makes: its constant, or the most there can be for a count a
// variable decides.
func perShotCeiling(state *runtime.State) int {
	cfg := state.Node.Field(names(state).PerShot)
	if cfg == nil {
		return 1
	}
	if v, ok := expr.Constant(cfg); ok {
		return min(max(1, expr.Int(v)), maxPerShot)
	}
	return maxPerShot
}

// Grants are the definitions the body's client predicts under a lease, in graph order, each with the projectiles a frame's
// shot makes at most: every definition a leased volley (Classify) of the body's graphs names. A volley that makes several
// projectiles a shot needs that many ids in a frame: the lease block's per-frame count (component 90's u8) gives each
// projectile of a frame one id of the block.
func Grants(script *driver.BodyScript) []Grant {
	var found []Grant
	for _, inst := range script.Comp.Instances() {
		inst.MakeStates()
		for index, node := range inst.Graph.States {
			if node == nil {
				continue
			}
			state := inst.State(index)
			if state == nil || node.Class != names(state).Class {
				continue
			}
			v := Classify(state)
			if v.Form != FormLeased {
				continue
			}
			per := perShotCeiling(state)
			for _, guid := range v.Definitions {
				at := slices.IndexFunc(found, func(g Grant) bool { return g.Definition == guid })
				if at < 0 {
					found = append(found, Grant{Definition: guid, PerFrame: 1})
					at = len(found) - 1
				}
				for found[at].PerFrame < per {
					found[at].PerFrame *= 2
				}
			}
		}
	}
	return found
}

// Definitions are the projectile definitions the body's client predicts under a lease, in graph order.
func Definitions(script *driver.BodyScript) []uint64 {
	var found []uint64
	for _, g := range Grants(script) {
		found = append(found, g.Definition)
	}
	return found
}

// leased are the first DefinitionsPerBody grants of the body; the answer is kept per script, which never gains a volley after
// it spawned.
func (p *Projectiles) leased(script *driver.BodyScript) []Grant {
	found, ok := p.defsCache[script]
	if !ok {
		found = Grants(script)
		if len(found) > DefinitionsPerBody {
			found = found[:DefinitionsPerBody]
		}
		p.defsCache[script] = found
	}
	return found
}

// grantOf is the body's grant of definition and the first id of its window.
func (p *Projectiles) grantOf(player Player, definition uint64) (Grant, int, bool) {
	script := player.Script()
	if script == nil || player.Slot() >= MaxSlots {
		return Grant{}, 0, false
	}
	grants := p.leased(script)
	index := slices.IndexFunc(grants, func(g Grant) bool { return g.Definition == definition })
	if index < 0 {
		return Grant{}, 0, false
	}
	// the first four definitions of every slot come first, the rest after them: a body of four or fewer is as it was
	window := player.Slot()*WindowsFirst + index
	if index >= WindowsFirst {
		window = MaxSlots*WindowsFirst + player.Slot()*(DefinitionsPerBody-WindowsFirst) + index - WindowsFirst
	}
	return grants[index], LeaseFirst + window*LeaseSpan, true
}

// Lease is the body's lease blocks (component 90): two windows from the current frame for each predicted definition, with
// the slot's own ids. nil when there are none.
func (p *Projectiles) Lease(player Player) []world.LeaseBlock {
	script := player.Script()
	if script == nil {
		return nil
	}
	frame := player.NewestFrame()
	if frame == 0 {
		frame = p.cfg.Arena.Tick()
	}
	var blocks []world.LeaseBlock
	for _, grant := range p.leased(script) {
		g, base, ok := p.grantOf(player, grant.Definition)
		if !ok {
			continue
		}
		span := g.FrameSpan()
		start := frame - frame%span
		for _, window := range [2]int{start, start + span} {
			blocks = append(blocks, world.LeaseBlock{
				Definition: g.Definition, Start: uint32(window), Stop: uint32(window + span), FirstID: uint32(base), PerFrame: uint8(g.PerFrame),
			})
		}
	}
	return blocks
}

// LeaseID is the id the client's allocator gives the first projectile of definition in frame.
func (p *Projectiles) LeaseID(player Player, definition uint64, frame int) (uint32, bool) {
	ids := p.LeaseIDs(player, definition, frame, 1)
	if len(ids) == 0 {
		return 0, false
	}
	return ids[0], true
}

// LeaseIDs are the ids the client's allocator gives the first count projectiles of definition in frame: the window's first id
// for the frame, one more for each further projectile (none past the grant's PerFrame).
func (p *Projectiles) LeaseIDs(player Player, definition uint64, frame, count int) []uint32 {
	g, base, ok := p.grantOf(player, definition)
	if !ok {
		return nil
	}
	count = min(max(count, 1), g.PerFrame)
	ids := make([]uint32, count)
	for k := range ids {
		ids[k] = 0xA0000000 | uint32(base+(frame%g.FrameSpan())*g.PerFrame+k)
	}
	return ids
}

// Landing is what a volley leaves where its projectile ends (its landing spec, role landing_spec): the entity's definition and
// the graph the spec names for it, graph.NoGraph for none. After commit c6a7e5c6
// (projectiles/census.go LandingOf).
type Landing struct {
	Definition uint64
	Script     int
	// NoClobber is the spec's m_clobberOldestPet (STUStatescriptWeaponProjectileSpawn +0x50, registration
	//) naming false (nodes.Making.NoClobber). DATA: set, and true, on all 11 specs that name it.
	NoClobber bool
}

// LandingSpec is the volley's landing spec block (STUStatescriptWeaponProjectileSpawn, m_projectileSpawn); nil for none or a
// spec that is only the definition.
func LandingSpec(state *runtime.State) data.Object {
	obj, _ := state.Node.Field(names(state).Landing).(data.Object)
	return obj
}

// LandingOf is the volley's landing; false for a volley that leaves nothing.
func LandingOf(state *runtime.State) (Landing, bool) {
	n := names(state)
	spec := state.Node.Field(n.Landing)
	obj, _ := spec.(data.Object)
	spawned := defs(n, obj[n.LandingDefinition])
	if len(spawned) == 0 {
		spawned = defs(n, spec)
	}
	if len(spawned) == 0 {
		return Landing{}, false
	}
	l := Landing{Definition: spawned[0], Script: graph.NoGraph}
	if cfg := obj["m_clobberOldestPet"]; cfg != nil {
		l.NoClobber = !expr.Truthy(state.Evaluate(cfg, false))
	}
	if guid := data.GUID(data.Obj(obj[n.LandingScript])["m_graph"]); guid>>48 == graph.GraphType {
		l.Script = int(guid & 0xFFFF)
	}
	return l, true
}
