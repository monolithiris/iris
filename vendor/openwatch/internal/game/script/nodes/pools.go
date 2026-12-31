// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// PoolWorld is a world whose entity has the health pools its HealthPool states give it while they are on (a made
// entity, package entities; a hero's body, package combat, for the states of graphs other than the body graph, whose pools are the
// hero's own, package pools). In a world that is none the state is a plain one.
type PoolWorld interface {
	BeginPool(s *runtime.State, p Pool)
	EndPool(s *runtime.State)
}

// Pool is a HealthPool state's pool: its kind (m_healthType: 0 health, 1 armour, 2 shields), its maximum (m_amount) and
// what it holds when it begins (m_initialAmount; the maximum when the state has none, or names 0 or less, as pool
// book reads it). The body graph 0033 shows the meanings: it sets its start variable 1932 to the health #199 when 1932
// is 0, then begins the health pool with m_amount #7786 (also #199) and m_initialAmount #1932.
type Pool struct {
	Kind        int
	Most, Start float64
	// Temporary (m_transient): an ability's pool on top of the entity's own, spent before them and gone with the state.
	Temporary bool
	// ID (m_healthPoolFamily, an asset of type 0D8) lets a ModifyHealth aim at this pool alone; 0: none. Of the 57 pool states
	// outside the body graph 5 name one, all temporary; a sixth temporary pool names none.
	ID uint64
	// Handled: m_out_HealthPoolHandle names a variable, so a ModifyHealth can aim at the pool even without an ID.
	Handled bool
	// The state's other three flags, each the client's pool byte of the same name (world.PoolFlags: m_recoverable +0x11,
	// m_actAsUnrecoverable +0x12, m_isIntrinsic the part's m_intrinsic +0x13), held as what departs from an entity's own
	// pool: Unrecoverable is m_recoverable naming false, ActAsUnrecoverable m_actAsUnrecoverable naming true, NotIntrinsic
	// m_isIntrinsic naming false. A field the state does not set leaves the own pool's flag (DATA: m_recoverable is set
	// in all 63 HealthPool states, false in the 6 temporary ones and in 0x11FC n4, a variable in 0x2A2F n17, n19 and n26
	// (whose m_transient is its negation); m_actAsUnrecoverable in none;
	// m_isIntrinsic true in 15, false in 2, 0x12F n187 and 0xD2F n1). The state has no client class, so that the engine
	// copies each field to the byte of its name is INFERRED from the names.
	Unrecoverable, ActAsUnrecoverable, NotIntrinsic bool
}

// Flags are the pool's four flag bytes as the client's pool carries them.
func (p Pool) Flags() world.PoolFlags {
	return world.PoolFlags{Transient: p.Temporary, Recoverable: !p.Unrecoverable, ActAsUnrecoverable: p.ActAsUnrecoverable,
		Intrinsic: !p.NotIntrinsic}
}

// PoolReader is a world that tells what a state's pool holds, which the state writes to m_out_curPoolHealth at every update, and
// the handle it writes to m_out_HealthPoolHandle at its begin.
type PoolReader interface {
	// PoolNow is what the pool holds now and its handle (the ID the state named, else a number of the world's own); ok is false
	// when the state has no pool.
	PoolNow(s *runtime.State) (now float64, handle uint64, ok bool)
}

func registerPools(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &healthPool{Base: runtime.Base{State: s}} }, "STUStatescriptStateHealthPool")
}

// healthPool is STUStatescriptStateHealthPool: its pool, its fields read when it begins, is the entity's from its begin
// to its end.
type healthPool struct {
	runtime.Base
	named     uint64 // the ID the state gives its pool (m_healthPoolFamily); 0: none
	temporary bool   // the pool is an ability's own (m_transient), on top of the entity's
}

func (h *healthPool) OnEnter() {
	world, ok := h.Inst.Comp.World.(PoolWorld)
	if !ok {
		return
	}
	p := Pool{Kind: data.Int(h.Field(stuname.M_healthType)), Most: expr.Float(h.EvalField("m_amount", false))}
	p.Start = p.Most
	if cfg := h.Field(stuname.M_initialAmount); cfg != nil {
		if start := expr.Float(h.Evaluate(cfg, false)); start > 0 {
			p.Start = start
		}
	}
	if cfg := h.Field(stuname.M_transient); cfg != nil {
		p.Temporary = expr.Truthy(h.Evaluate(cfg, false))
	}
	if cfg := h.Field("m_recoverable"); cfg != nil {
		p.Unrecoverable = !expr.Truthy(h.Evaluate(cfg, false))
	}
	if cfg := h.Field("m_actAsUnrecoverable"); cfg != nil {
		p.ActAsUnrecoverable = expr.Truthy(h.Evaluate(cfg, false))
	}
	if cfg := h.Field(stuname.M_isIntrinsic); cfg != nil {
		p.NotIntrinsic = !expr.Truthy(h.Evaluate(cfg, false))
	}
	if cfg := h.Field(stuname.M_healthPoolFamily); cfg != nil {
		if id, ok := h.Evaluate(cfg, false).(expr.Asset); ok {
			p.ID = id.GUID
		}
	}
	// The engine gives every pool times the health scale of its entity's rules (0x254B; a pet's: its master's), whatever m_scalar names. DATA:
	// the graphs that mean a fixed or a kept amount divide by it (0x0096 n3's start, 0x2A2F n17 with a scalar of 1, 0x0DF3 n5) and measure
	// what is left against the amount times it (0x0096 n13, 0x073B n13).
	scale := expr.Float(h.Evaluate(expr.Config{"$": stuname.STUConfigVarGetRulesetHealthScalar}, false))
	p.Most, p.Start = p.Most*scale, p.Start*scale
	h.named = p.ID
	h.temporary = p.Temporary
	_, p.Handled = expr.Lvalue(h.Field(stuname.M_out_HealthPoolHandle))
	world.BeginPool(h.State, p)
	h.Ticks()
	h.handOut()
	h.publish()
}

// handOut writes the pool's handle, which a ModifyHealth takes in its m_healthPoolHandle.
func (h *healthPool) handOut() {
	reader, reads := h.Inst.Comp.World.(PoolReader)
	target, named := expr.Lvalue(h.Field(stuname.M_out_HealthPoolHandle))
	if !reads || !named {
		return
	}
	_, handle, held := reader.PoolNow(h.State)
	if !held {
		return
	}
	var value expr.Value = float64(handle)
	if h.named != 0 {
		value = expr.Asset{GUID: h.named}
	}
	h.Inst.Write(target, true, value)
}

// publish writes what the pool holds when that changed; a barrier's graph, for one, stops its aura once nothing is left.
func (h *healthPool) publish() {
	reader, reads := h.Inst.Comp.World.(PoolReader)
	target, named := expr.Lvalue(h.Field(stuname.M_out_curPoolHealth))
	if !reads || !named {
		return
	}
	now, _, held := reader.PoolNow(h.State)
	if !held {
		return
	}
	// a variable that holds nothing yet is written too, also with 0
	if v := h.Inst.FindVar(target.Scope, target.ID, true).Value(); v != nil && expr.Float(v) == now {
		return
	}
	h.Inst.Write(target, true, now)
}

func (h *healthPool) Tick() {
	h.publish()
	h.endsSpent()
}

// endsSpent finishes the state of a temporary pool once the pool is spent. Read from the graphs, not from the client (the
// state has no client class): Doomfist's shield 0x0DF3 (decayed by 0x0DDD n3 every second), Sigma's Kinetic Grasp shield
// 0x1D03 (whose glow effect n7 hangs under the state) and Brigitte's Rally armour 0x12C1 (glow effects n7, n8 under it, in a
// 30 s Wait) have nothing else that ends their HealthPool state, so without this the empty part stayed on the body for ever
// (sixteen of them fill a kind's list) and the glow with it. HYPOTHESIS: the stock state ends with its spent pool.
func (h *healthPool) endsSpent() {
	if !h.temporary {
		return
	}
	reader, ok := h.Inst.Comp.World.(PoolReader)
	if !ok {
		return
	}
	if now, _, held := reader.PoolNow(h.State); held && now <= 0 {
		h.RequestFinish(0)
	}
}

func (h *healthPool) OnEnd(finished bool) {
	if world, ok := h.Inst.Comp.World.(PoolWorld); ok {
		world.EndPool(h.State)
	}
}
