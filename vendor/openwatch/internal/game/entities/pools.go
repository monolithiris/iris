// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"fmt"
	"slices"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Entity variables of a made entity's statescript that the server writes and no graph does.
const (
	// deadVar (0x1DE) is the entity is dead: a barrier's graph (0x0096 st0) breaks the barrier on it.
	deadVar = 478
)

// heldPool is a pool one of the entity's HealthPool states holds while it is on.
type heldPool struct {
	state *runtime.State
	kind  int
	most  float64
}

// takesPools reports whether the entity may have pools: its definition has a health component, or names none (the
// client takes no component 51 for an entity without one).
func (e *Entity) takesPools() bool { return e.Record.Has(healthClass) || len(e.Record.Components) == 0 }

// PoolsNow are its pools now (health, armour, shields): the host's record of them, else its own.
func (e *Entity) PoolsNow() [3]float64 {
	if s := e.set; s != nil && s.cfg.Host != nil {
		if p, ok := s.cfg.Host.Health(e.ID); ok {
			return p
		}
	}
	return e.now
}

// beginPool gives the entity a HealthPool state's pool: its kind's maximum grows by the pool's and its amount by the
// pool's start, which is at most its maximum.
func (e *Entity) beginPool(s *runtime.State, p nodes.Pool) {
	set := e.set
	switch {
	case set.cfg.SchemaPools:
		return
	case !e.takesPools():
		set.warn.Once(fmt.Sprintf("poolless%X", e.Definition), "[entities] entity %016X has no health component: graph %04X's HealthPool gives it none",
			e.Definition, s.Inst.Graph.Index)
		return
	case p.Kind < 0 || p.Kind >= len(e.Pools):
		set.warn.Once(fmt.Sprintf("poolkind%d", p.Kind), "[entities] a HealthPool of graph %04X has the pool kind %d: none given",
			s.Inst.Graph.Index, p.Kind)
		return
	}
	most := p.Most
	if !(most > 0) {
		most = 0
	}
	start := min(p.Start, most)
	if !(start > 0) {
		start = 0
	}
	e.held = append(e.held, heldPool{s, p.Kind, most})
	var gained [3]float64
	gained[p.Kind] = start
	e.poolsChanged(gained)
	eventlog.MadePool(e.ID, e.Definition, e.Pools[0]+e.Pools[1]+e.Pools[2])
	set.logf("[entities] %s holds a pool of kind %d from graph %04X: %.0f of %.0f", e.Name(), p.Kind, s.Inst.Graph.Index, start, most)
}

// endPool takes away the pool a HealthPool state held: its kind's maximum falls by it and its amount stays within that.
func (e *Entity) endPool(s *runtime.State) {
	i := slices.IndexFunc(e.held, func(h heldPool) bool { return h.state == s })
	if i < 0 {
		return
	}
	e.held = slices.Delete(e.held, i, i+1)
	e.poolsChanged([3]float64{})
}

// poolsChanged is the entity's pools after a pool began or ended: their maxima are the held pools' added up by kind, the
// host keeps what is left of them, and the entity's statescript is told its health.
func (e *Entity) poolsChanged(gained [3]float64) {
	e.Pools = [3]float64{}
	for _, h := range e.held {
		e.Pools[h.kind] += h.most
	}
	e.HasPools = len(e.held) > 0
	for kind := range e.now {
		e.now[kind] = min(max(0, e.now[kind]+gained[kind]), e.Pools[kind])
	}
	if host := e.set.cfg.Host; host != nil {
		if now, kept := host.SetPools(e.ID, e.Pools, gained); kept {
			e.now = now
		}
	}
	e.tellHealth()
}

// tellHealth gives the entity's statescript its pools now and their maximum.
func (e *Entity) tellHealth() {
	if e.script == nil {
		return
	}
	now := e.PoolsNow()
	most := e.Pools[0] + e.Pools[1] + e.Pools[2]
	shown := now[0] + now[1] + now[2]
	health := shown
	if host, ok := e.set.cfg.Host.(HeldHealthHost); ok {
		if held, ok := host.HeldHealth(e.ID); ok {
			health = max(shown, held)
		}
	}
	e.script.SetHeldHealth(health, shown, most)
}

// HeldHealthHost is a Host that keeps an entity with no health alive (D.Va's broken mech): the health its graphs read then in
// place of the 0 they take for dead; false for an entity that is not held.
type HeldHealthHost interface {
	HeldHealth(entity uint32) (float64, bool)
}

// Pools implements driver.MadePools: a made entity's pools now and their maxima; false for one that is none or has
// none, and for every one while the pools are the schema's (SchemaPools: the graphs read none, as before).
func (s *Set) Pools(entity uint32) (now, most [3]float64, ok bool) {
	e := s.byID[entity]
	if e == nil || !e.HasPools || s.cfg.SchemaPools {
		return now, most, false
	}
	return e.PoolsNow(), e.Pools, true
}

// HasNoPools implements driver.MadeWithoutPools: whether an entity is one of the set's and has no pool, its health component being
// without parts or not there at all. It is false for every entity under SchemaPools, whose pools no graph reads.
func (s *Set) HasNoPools(entity uint32) bool {
	e := s.byID[entity]
	return e != nil && !e.HasPools && !s.cfg.SchemaPools
}

// BeginPool implements nodes.PoolWorld.
func (w *entityWorld) BeginPool(s *runtime.State, p nodes.Pool) { w.entity.beginPool(s, p) }

// EndPool implements nodes.PoolWorld.
func (w *entityWorld) EndPool(s *runtime.State) { w.entity.endPool(s) }
