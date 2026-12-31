// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"slices"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	gameworld "openwatch/internal/game/world"
)

// objectHealth uses the same pool accounting as combatants: pool states own
// their additions, temporary/named pools retain their handles, and ending a
// state removes only its own contribution.
type objectHealth struct {
	vitals *combat.Vitals
	states map[*runtime.State]nodes.Pool
	last   driver.Pools
	dead   bool
}

// PoolsChangedHost publishes component 51 when an authored object's pools
// change. A host without clients can omit it.
type PoolsChangedHost interface{ PoolsChanged(r *Runner) }

var (
	_ nodes.PoolWorld  = (*world)(nil)
	_ nodes.PoolReader = (*world)(nil)
)

func (w *world) BeginPool(state *runtime.State, pool nodes.Pool) {
	r := w.r
	if r.Gone || r.Dead {
		return
	}
	if record, known := r.Comp.Graphs().Definition(r.Definition); known && len(record.Components) > 0 && !record.Has("STUHealthComponent") {
		return
	}
	if _, held := r.health.states[state]; held {
		return
	}
	if r.health.vitals == nil {
		r.health.vitals = combat.NewVitals(r.Entity(), 0, 0, 0)
		r.health.states = map[*runtime.State]nodes.Pool{}
	}
	if r.health.vitals.Hold(state, pool) != combat.Given {
		return
	}
	r.health.states[state] = pool
	r.publishHealth()
}

func (w *world) EndPool(state *runtime.State) {
	r := w.r
	if _, held := r.health.states[state]; !held {
		return
	}
	delete(r.health.states, state)
	r.health.vitals.Remove(state)
	r.publishHealth()
}

func (w *world) PoolNow(state *runtime.State) (float64, uint64, bool) {
	pool, held := w.r.health.states[state]
	if !held || w.r.health.vitals == nil {
		return 0, 0, false
	}
	return w.r.health.vitals.PoolLeft(state, pool.Kind)
}

// Pools are the hosted object's component 51. An existing object whose graphs
// have not begun a pool has empty pools; a gone object is unknown.
func (r *Runner) Pools() (driver.Pools, bool) {
	if r.Gone {
		return driver.Pools{}, false
	}
	if r.health.vitals == nil {
		return driver.Pools{}, true
	}
	return r.health.vitals.Pools(), true
}

// HasHealthPools reports whether authored pool states have initialized this
// object's health component, including an object whose pools were depleted.
func (r *Runner) HasHealthPools() bool { return r.health.vitals != nil }

// CombatSubject gives a script package the same pool the authored states
// manage. Tell publishes the result and delivers the authored death event.
func (r *Runner) CombatSubject() (combat.Subject, bool) {
	if r.Gone || r.health.vitals == nil {
		return combat.Subject{}, false
	}
	return combat.Subject{Entity: r.Entity(), Vitals: r.health.vitals, Tell: r.publishHealth,
		Pet: true, Component: r.Comp}, true
}

// ScriptHealth applies an uncredited graph health change using the shared
// combat pool rules. Healing cannot resurrect a dead object.
func (r *Runner) ScriptHealth(amount float64) bool {
	if r.Gone || r.health.vitals == nil {
		return false
	}
	if r.Dead {
		return true
	}
	if amount >= 0 {
		r.health.vitals.Heal(amount)
	} else {
		r.health.vitals.Damage(-amount)
	}
	r.publishHealth()
	return true
}

func (r *Runner) publishHealth() {
	v := r.health.vitals
	if v == nil {
		return
	}
	if v.NoHealthLeft() {
		v.HasDied, r.Dead = true, true
	}
	pools := v.Pools()
	last := r.health.last
	if r.Dead == r.health.dead && pools.Now == last.Now && pools.Most == last.Most &&
		pools.FlaggedNow == last.FlaggedNow && pools.FlaggedMost == last.FlaggedMost &&
		slices.Equal(pools.Named, last.Named) {
		return
	}
	newDeath := r.Dead && !r.health.dead
	r.health.last, r.health.dead = pools, r.Dead
	r.Comp.Set(253, expr.F32(v.Total()))
	r.Comp.Set(1732, expr.F32(v.Total()))
	r.Comp.Set(1737, expr.F32(v.MostTotal()))
	r.Comp.Set(1762, expr.F32(v.MostTotal()))
	r.Comp.Set(478, r.Dead)
	r.Comp.OwnerDead = r.Dead
	if host, ok := r.host.(PoolsChangedHost); ok {
		host.PoolsChanged(r)
	}
	if newDeath {
		killer := v.Killer
		notify := func() { combat.TellComponentDied(r.Comp, r.Entity(), killer) }
		if !r.started {
			r.told = append(r.told, notify)
		} else {
			r.contained("its death notification", notify)
		}
	}
}

// HealthComponent is a full component-51 snapshot for create/update records;
// absent until a HealthPool state has actually supplied component parts.
func (r *Runner) HealthComponent() (gameworld.Component, bool) {
	if r.Gone || r.health.vitals == nil {
		return gameworld.Component{}, false
	}
	return r.health.vitals.Whole(), true
}

// HealthUpdate also clears ended part slots using the shared vitals encoder.
// The host takes one snapshot for all viewers of this change.
func (r *Runner) HealthUpdate() (gameworld.Component, bool) {
	if r.Gone || r.health.vitals == nil {
		return gameworld.Component{}, false
	}
	component := r.health.vitals.Component([]int{gameworld.HealthPool, gameworld.ArmourPool, gameworld.ShieldsPool})
	r.health.vitals.ClearChanged()
	return component, true
}

func (w *world) healthNative(configuration expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	class, _ := configuration["$"].(string)
	if instance == nil || !driver.IsPoolClass(class) && class != "STUConfigVarGetEntityCombinedMaxHealth" {
		return nil, false
	}
	entity := w.r.Entity()
	if value := configuration["m_entity"]; value != nil {
		entity = expr.ToEntity(instance.Evaluate(value, nil))
	} else if class != "STUConfigVarGetEntityCombinedMaxHealth" {
		return nil, false
	}
	var pools driver.Pools
	known := false
	if !expr.ValidEntity(entity) {
		known = true
	} else if entity == w.r.Entity() {
		pools, known = w.r.Pools()
	} else if host, ok := w.r.host.(PoolsHost); ok {
		pools, known = host.Pools(entity)
	}
	if !known {
		return nil, false
	}
	if class == "STUConfigVarGetEntityCombinedMaxHealth" {
		return expr.F32(pools.Most[0] + pools.Most[1] + pools.Most[2]), true
	}
	return driver.PoolAnswer(class, configuration, pools)
}
