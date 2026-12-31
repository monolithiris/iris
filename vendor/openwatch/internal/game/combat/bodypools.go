// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"slices"
	"strings"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// The pools a body has beside its three base ones. The hero's body graph names the base health, armour and shields (package
// pools); any other graph of the body can add to them with a HealthPool state, which counts from BeginPool to EndPool. The
// client keeps up to sixteen parts a kind and sums them (health-pools.md section 1 of the retired
// C++ server), so an added pool is one more part there. An added pool that lasts and has no name is taken as more of the base
// instead, as the C++ server took the pools that count: the kind's maximum grows by the pool and its amount by the start. A
// temporary or a named one is a Part.

// plainPool is an added pool that went into its kind's base.
type plainPool struct {
	key  any
	kind int
	most float64
}

// baseMost is the maximum of a kind's base pool: the kind's total without its parts.
func (v *Vitals) baseMost(kind int) float64 {
	most := v.Most[kind]
	for i := range v.parts {
		if v.parts[i].kind == kind {
			most -= v.parts[i].most()
		}
	}
	return max(0, most)
}

// baseNow is what a kind's base pool holds: the kind's total without its parts.
func (v *Vitals) baseNow(kind int) float64 {
	now := v.Now[kind]
	for i := range v.parts {
		if v.parts[i].kind == kind {
			now -= v.parts[i].now
		}
	}
	return max(0, now)
}

// room is how much a heal can put into a kind: a temporary part takes none.
func (v *Vitals) room(kind int) float64 {
	free := v.baseMost(kind) - v.baseNow(kind)
	for i := range v.parts {
		if p := &v.parts[i]; p.kind == kind && !p.temporary {
			free += p.cap - p.now
		}
	}
	return max(0, free)
}

// fill puts a heal the kind has room for into it: the base pool first, then the parts that are not temporary, oldest first.
func (v *Vitals) fill(kind int, give float64) {
	base := min(give, v.baseMost(kind)-v.baseNow(kind)) // read before the total moves, which it is worked out from
	v.Now[kind] += give
	v.changed[kind] = true
	give -= base
	for i := range v.parts {
		if !(give > 0) {
			break
		}
		p := &v.parts[i]
		if p.kind != kind || p.temporary {
			continue
		}
		more := min(give, p.cap-p.now)
		p.now += more
		give -= more
	}
}

// spend takes an amount, at most what the kind holds, out of it: the parts lose it first, the newest before the older ones, and
// the base loses what they could not cover. HYPOTHESIS: the C++ server went the other way (the base, then the parts in the order
// they came). A recording settles it: a hit on a body with an ability's pool that lowers the base of the same kind and leaves the
// part whole refutes this order, the opposite refutes the other.
func (v *Vitals) spend(kind int, amount float64) {
	v.Now[kind] -= amount
	v.changed[kind] = true
	for i := len(v.parts) - 1; i >= 0 && amount > 0; i-- {
		p := &v.parts[i]
		if p.kind != kind {
			continue
		}
		lost := min(amount, p.now)
		p.now -= lost
		if p.temporary {
			v.Most[kind] -= lost
		}
		amount -= lost
	}
}

// AddPart gives the body a part that holds amount, which is a temporary part's maximum too. It is found again by its key, or by
// the id a ModifyHealth aims at. False, with nothing added, when the kind has no free slot beside its base and its parts.
func (v *Vitals) AddPart(key any, kind int, id uint64, amount float64, temporary bool) bool {
	used := 1
	for i := range v.parts {
		if v.parts[i].kind == kind {
			used++
		}
	}
	if used >= world.PoolsPerKind {
		return false
	}
	// a temporary part is unrecoverable, as every temporary HealthPool state of the data names it (m_recoverable false in
	// all six); Hold sets the flags its state names
	flags := world.PoolFlags{Transient: temporary, Recoverable: !temporary, Intrinsic: true}
	v.parts = append(v.parts, Part{key: key, kind: kind, id: id, wire: v.nextWire, now: amount, temporary: temporary, cap: amount, flags: flags})
	v.nextWire++
	v.Most[kind] += amount
	v.Now[kind] += amount
	v.changed[kind] = true
	v.number()
	return true
}

// AddPlain enlarges a kind's base pool until Remove takes the key: its maximum by most, its amount by start (from 0 to most).
func (v *Vitals) AddPlain(key any, kind int, most, start float64) {
	v.plain = append(v.plain, plainPool{key: key, kind: kind, most: most})
	maxima := v.Most
	maxima[kind] += most
	var gained [3]float64
	gained[kind] = min(max(start, 0), most)
	v.SetMost(maxima, gained)
}

// Remove takes back the pool a key added, a part or a piece of the base, with what it still holds. False when the key has none.
func (v *Vitals) Remove(key any) bool {
	if i := slices.IndexFunc(v.parts, func(p Part) bool { return p.key == key }); i >= 0 {
		gone := v.parts[i]
		v.parts = slices.Delete(v.parts, i, i+1)
		now, most := &v.Now[gone.kind], &v.Most[gone.kind]
		*now, *most = max(0, *now-gone.now), max(0, *most-gone.most())
		v.changed[gone.kind] = true
		v.number()
		return true
	}
	if i := slices.IndexFunc(v.plain, func(p plainPool) bool { return p.key == key }); i >= 0 {
		p := v.plain[i]
		v.plain = slices.Delete(v.plain, i, i+1)
		maxima := v.Most
		maxima[p.kind] = max(0, maxima[p.kind]-p.most)
		v.SetMost(maxima, [3]float64{}) // no gain: it only holds the amount within the smaller maximum
		return true
	}
	return false
}

// HurtParts takes an amount from the parts of one identifier alone, the newest first, and returns what they lost. What they
// cannot cover is lost: the other pools stay whole.
func (v *Vitals) HurtParts(id uint64, amount float64) float64 {
	taken := 0.0
	for i := len(v.parts) - 1; i >= 0 && taken < amount; i-- {
		p := &v.parts[i]
		if p.id != id {
			continue
		}
		take := min(amount-taken, p.now)
		if take <= 0 {
			continue
		}
		p.now -= take
		v.Now[p.kind] -= take
		if p.temporary {
			v.Most[p.kind] -= take
		}
		v.changed[p.kind] = true
		taken += take
	}
	return taken
}

// BeginPool gives a body the pool of a HealthPool state that began (the body worlds' PoolBegin), and key, the state, names it to
// EndPool. The hero's own pools do not come here: the caller leaves out the body graph's states, which the player's Pools() has
// read already.
func (c *Combat) BeginPool(entity uint32, key any, pool nodes.Pool) {
	var v *Vitals
	var tell func()
	if owner, ok := c.bodyOf(entity); ok {
		v = c.vitalsFor(entity, owner.Pools())
		tell = func() { c.tellPools(owner, v) }
	} else if b, ok := c.botOf(entity); ok {
		// a training bot's body runs its graphs' HealthPool states as a hero's does (Sound Barrier's shields, Rally's armour
		// reach the range's bots by the same aura); its base pools are its health alone
		v = c.vitalsOf(Target{Entity: entity, Bot: b})
		tell = func() { c.botHealth(b, v) }
	} else {
		return
	}
	if v.Dead() {
		return
	}
	switch v.Hold(key, pool) {
	case Full:
		c.cfg.Log.Warnf("[combat] the body %08X holds the sixteen parts of pool kind %d already: a state's pool is not given", entity, pool.Kind)
		return
	case Refused:
		return
	}
	tell()
}

// botOf is the training bot whose body the entity is.
func (c *Combat) botOf(entity uint32) (*bots.Bot, bool) {
	for _, b := range c.cfg.Arena.Bots() {
		if b.Entity == entity {
			return b, true
		}
	}
	return nil, false
}

// Held is what became of a pool given to Hold.
type Held int

const (
	// Given: the body has the pool.
	Given Held = iota
	// Refused: it is no pool (a kind there is not, or no maximum) and nothing was added.
	Refused
	// Full: all sixteen parts of the kind are taken and nothing was added.
	Full
)

// Hold gives the body the pool of a HealthPool state while the state is on; Remove with the same key ends it.
func (v *Vitals) Hold(key any, pool nodes.Pool) Held {
	if pool.Kind < world.HealthPool || pool.Kind > world.ShieldsPool || !(pool.Most > 0) { // so written, a NaN is refused
		return Refused
	}
	start := min(max(pool.Start, 0), pool.Most)
	flags := pool.Flags()
	if flags != world.OwnPool || pool.ID != 0 || pool.Handled {
		// A temporary pool holds what its state starts it with and has no capacity to refill. A pool whose flags are not
		// the base pool's is a part of its own, which carries them.
		if !v.AddPart(key, pool.Kind, pool.ID, start, pool.Temporary) {
			return Full
		}
		last := &v.parts[len(v.parts)-1]
		last.flags = flags
		if pool.ID == 0 {
			last.id = uint64(last.wire) // nothing names it: its handle is the number the body gave it
		}
		return Given
	}
	v.AddPlain(key, pool.Kind, pool.Most, start)
	return Given
}

// EndPool takes back what BeginPool gave under the key. A body made afresh since (a respawn) no longer has it, and nothing
// happens.
func (c *Combat) EndPool(entity uint32, key any) {
	v := c.vitals[entity]
	if v == nil || !v.Remove(key) {
		return
	}
	if owner, ok := c.bodyOf(entity); ok {
		c.tellPools(owner, v)
	} else if b, ok := c.botOf(entity); ok {
		c.botHealth(b, v)
	}
}

// bodyOf is the player whose own body the entity is.
func (c *Combat) bodyOf(entity uint32) (Combatant, bool) {
	for _, p := range c.cfg.Arena.Combatants() {
		if p.HasBody() && p.Body() == entity {
			return p, true
		}
	}
	return nil, false
}

// tellPools tells a player's statescript the health it has now and at most.
func (c *Combat) tellPools(p Combatant, v *Vitals) {
	if script := p.Script(); script != nil {
		c.tellVitals(p.Body(), v, script)
	}
}

// poolOf is the pool a ModifyHealth state aims at, 0 for none: the family it names, else its handle. A HealthPool state that
// names no identifier puts out the handle (m_out_HealthPoolHandle), which is empty until its pool exists and then holds a GUID or
// the part's wire number.
func poolOf(s *runtime.State) uint64 {
	if cfg := s.Field(stuname.M_healthPoolFamily); cfg != nil {
		if family, ok := s.Evaluate(cfg, false).(expr.Asset); ok {
			return family.GUID
		}
	}
	cfg := s.Field(stuname.M_healthPoolHandle)
	if cfg == nil {
		return 0
	}
	switch handle := s.Evaluate(cfg, false).(type) {
	case nil:
		return 0
	case expr.Asset:
		return handle.GUID
	default:
		return uint64(max(0, expr.Float(handle)))
	}
}

// PoolLeft is what the pool of a HealthPool state has left, and the handle a ModifyHealth reaches it by; false when the body has
// no such pool.
func (c *Combat) PoolLeft(entity uint32, key any, kind int) (float64, uint64, bool) {
	v := c.vitals[entity]
	if v == nil {
		return 0, 0, false
	}
	return v.PoolLeft(key, kind)
}

// PoolLeft reads an authored pool's remainder and handle, for both combatants
// and hosted map objects that use the shared pool accounting.
func (v *Vitals) PoolLeft(key any, kind int) (float64, uint64, bool) {
	for i := range v.parts {
		if p := &v.parts[i]; p.key == key {
			return p.now, p.id, true
		}
	}
	if kind < world.HealthPool || kind > world.ShieldsPool {
		return 0, 0, false
	}
	return v.baseNow(kind), 0, true // the hero's own pools and the plain ones are in the base
}

// hurtPool is a package aimed at a pool: it takes from the target's parts of that identifier and from nothing else, so that the
// decay of an ability's shield spares the other pools, and it gives no hit marker, no credit and no death. HYPOTHESIS: retail does
// the same; refuted by a recorded decay that goes on into another pool. A heal aimed at a pool is not run: no ModifyHealth of the
// install is one.
func (c *Combat) hurtPool(t Target, id uint64, amount float64) {
	if t.Player == nil && t.Bot == nil {
		return
	}
	if v := c.vitalsOf(t); v.HurtParts(id, amount) > 0 {
		if t.Bot != nil {
			c.botHealth(t.Bot, v)
			return
		}
		c.tellPools(t.Player, v)
	}
}

// tempPoolsTaken is what each temporary part took of a hit, as "45.0 of pool 0D80000000003EBB" joined by commas (before is
// partLevels before the hit); "" when none took any. The parts without an identifier are in it too (pool 0), unlike poolParts, as
// it is for the log alone.
func tempPoolsTaken(v *Vitals, before []float64) string {
	var out []string
	for i := range v.parts {
		p := &v.parts[i]
		if i >= len(before) || !p.temporary {
			continue
		}
		if taken := before[i] - p.now; taken > 0 {
			out = append(out, fmt.Sprintf("%.1f of pool %016X", taken, p.id))
		}
	}
	return strings.Join(out, ", ")
}

// partLevels is what each part of the vitals holds now, in their order: taken before a hit for poolParts.
func (v *Vitals) partLevels() []float64 {
	if len(v.parts) == 0 {
		return nil
	}
	out := make([]float64, len(v.parts))
	for i := range v.parts {
		out[i] = v.parts[i].now
	}
	return out
}

// poolParts is a hit's param.pools: one entry {pools.part_pool: the pool's identifier, pools.part_amount: what it took} for
// each temporary part with an identifier that the hit took from (before is partLevels before the hit), after
// commit 51bdcac3 (combat/bodypools.go). The ultimate's charge graph 0x0B8B (n83, n84) takes away from the
// damage dealt what the parts of pool 0x3EBB took (an adaptive shield, 0x1566 n12), and nothing for any other pool: 0x249D's
// shields (0x0DF3 n0) charge in full. HYPOTHESIS (gap-ultimate-charge): the parts that are not temporary and the ones without
// an identifier are left out (no graph tests them; the engine that fills the parameter is server-only); refuted by a graph
// that folds param.pools for a pool of the body graph 0x0033.
func (c *Combat) poolParts(v *Vitals, before []float64) expr.Array {
	out := expr.Array{}
	if c.cfg.Names == nil {
		return out
	}
	pool, amount := c.cfg.Names.PoolPart()
	for i := range v.parts {
		p := &v.parts[i]
		if i >= len(before) || !p.temporary || p.id == 0 {
			continue
		}
		if taken := before[i] - p.now; taken > 0 {
			out = append(out, expr.Map{Items: []expr.MapItem{
				{Key: pool, Value: expr.Asset{GUID: p.id}},
				{Key: amount, Value: expr.F32(taken)},
			}})
		}
	}
	return out
}
