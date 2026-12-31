// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"openwatch/internal/game/eventlog"
	"slices"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// ArmourBlock is the damage armour stops per hit (unverified: OW1's rule; the client has no damage code).
const ArmourBlock = 5.0

// kinds are the pool kinds in the order the shields, armour and health are numbered and hit.
var kinds = [...]int{world.ShieldsPool, world.ArmourPool, world.HealthPool}

// Vitals are a body's pools as component 51 has them: health, armour, shields (world.Health's ids and fields).
type Vitals struct {
	Entity uint32
	Most   [3]float64 // by pool kind: world.HealthPool, ArmourPool, ShieldsPool
	Now    [3]float64
	ids    [3]int
	hasID  [3]bool
	// parts are the pools an ability gave beside the three base ones, the oldest first; plain are the added ones that went into
	// the base (AddPlain).
	parts []Part
	plain []plainPool
	// partSlots is how many parts of each kind the last update carried: a part that ended since is written as none.
	partSlots [3]int
	// nextWire is the wire number of the next part. The base pools have 1 to 3, and a living part keeps its number.
	nextWire int
	// changed are the pools that changed since the last update went out.
	changed [3]bool
	// DiedAt is when the body died; HasDied is false while it lives.
	DiedAt  float64
	HasDied bool
	// Killer is the killer's body entity, 0 for none.
	Killer uint32
	// KilledBy is component 51 field 50 (HealthState +0x440, teEntityID CC6E9AB5, the component's +0x4A0): the player entity
	// credited with the death (the killer's own for a death by another, the victim's for its own), 0 while the body lives;
	// killedBySent says it went out.
	KilledBy     uint32
	killedBySent bool
	// killedByCleared says a revive (Revive) took KilledBy back to 0 and the next update has to write field 50 as 0.
	killedByCleared bool
	// Slain is set when a lethal package (Package.Lethal, m_evenIfInvincible) took the last health: a StateUnkillable does not hold
	// the entity then (the match lets a made entity die, stepMade).
	Slain bool
	// ByOther says the death has a killer who is not the victim, by the credit died was given: a kill volume's death and a Kill
	// with no killer are the victim's own.
	ByOther bool
	// Replay is the id of the kill cam replay sent for this death (killCam); 0 for none.
	Replay int32
	// camKiller and camVictim are the death whose kill cam the death script has yet to make (KillCamReplay); nil for none.
	camKiller, camVictim Combatant
	// blowTags and blowCritical are the tags and the critical of the hit that made Killer a pet's killer (petHurt), which a
	// made unit's elimination (unitEliminated) and a pet's (PetEliminated) carry; eliminated says a unit's elimination was told.
	// With blowLoadout and blowDamage, its weapon and what it took, they are the pet's death message too (PetDied).
	blowTags     []uint64
	blowCritical bool
	blowLoadout  uint64
	blowDamage   float64
	eliminated   bool
	// heldShown says a hold that counts the body as dead keeps it at no health (heldAtZero): component 51 then carries
	// heldHealth for its health, so the client does not count it dead before the hold lets go.
	heldShown bool
	// heldTold is heldShown as the body's script was last told it (Tell).
	heldTold bool
	// attacks are the damage players did to the body in the last AssistWindow seconds (see assists.go).
	attacks []Attack
	// heals are the healing players gave the body in the last CreditWindow seconds, for the defensive assists (assists.go).
	heals []Attack
}

// Part is a pool an ability gave, for as long as its state is on. Most and Now of its kind count it in, and the base is what they
// hold beyond the parts; on component 51 it is a part of its own in the kind's list, behind the base.
type Part struct {
	key  any
	kind int
	// id is the identifier of the state's m_healthPoolFamily, 0 for none: a ModifyHealth that names it hurts this part alone.
	id   uint64
	wire int
	now  float64
	// temporary parts are spent before the base, the newest first (HYPOTHESIS, see Damage), and hold their maximum at all times:
	// what an ability gives on top cannot be refilled.
	temporary bool
	// flags are the part's four flag bytes on the wire, from its state's fields (nodes.Pool).
	flags world.PoolFlags
	// cap is the most a part that is not temporary can hold.
	cap float64
}

func (p *Part) most() float64 {
	if p.temporary {
		return p.now
	}
	return p.cap
}

// sent are the parts' maxima and amounts as component 51 carries them, by part. A temporary part goes out in whole points,
// both the same: sent with fractions, its decay (The Best Defense, 0DDD n3, 3 a second) dropped the HUD's health and its
// maximum a moment apart (the user, 2026-11-10 on main, 2026-10-12 on glorp-doom, whose rule this is; that the HUD
// rounds the two apart is inferred). The slack is above float32's error near 150 (150.000005 would show 151).
// The round-up is of each kind's running sum, in the order HurtParts spends the parts (the latest first), so the parts add
// up to their total rounded up once: glorp-doom kept one temporary pool, main a part per HealthPool state, and rounded one
// by one the Best Defense parts at the graph's cap of 150 showed up to a point more each.
func (v *Vitals) sent() (most, now []float32) {
	most, now = make([]float32, len(v.parts)), make([]float32, len(v.parts))
	var sum [3]float64
	for i := len(v.parts) - 1; i >= 0; i-- {
		p := &v.parts[i]
		if !p.temporary {
			most[i], now[i] = float32(p.cap), float32(p.now)
			continue
		}
		before := math.Ceil(sum[p.kind] - 1e-3)
		sum[p.kind] += p.now
		shown := float32(math.Ceil(sum[p.kind]-1e-3) - before)
		most[i], now[i] = shown, shown
	}
	return most, now
}

// NewVitals are the pools of a body at full: the ids follow the order world.Health numbers them in.
func NewVitals(entity uint32, health, armour, shields float64) *Vitals {
	v := &Vitals{Entity: entity}
	v.Most[world.HealthPool], v.Most[world.ArmourPool], v.Most[world.ShieldsPool] = health, armour, shields
	v.Now = v.Most
	v.nextWire = 4
	v.number()
	return v
}

// number numbers the pools as world.Health does: the shields, then the armour, each when it has a maximum, then the
// health, which always has an id.
func (v *Vitals) number() {
	v.ids, v.hasID = [3]int{}, [3]bool{}
	id := 1
	for _, kind := range [...]int{world.ShieldsPool, world.ArmourPool} {
		if v.baseMost(kind) > 0 {
			v.ids[kind], v.hasID[kind] = id, true
			id++
		}
	}
	v.ids[world.HealthPool], v.hasID[world.HealthPool] = id, true
}

// SetMost gives the pools new maxima: each kind's amount gains what is given, held within its maximum, and the pools are
// numbered again. The kinds whose numbers or id changed go with the next update.
func (v *Vitals) SetMost(most, gained [3]float64) {
	ids, had := v.ids, v.hasID
	for kind := range v.Most {
		now := min(max(0, v.Now[kind]+gained[kind]), most[kind])
		if most[kind] != v.Most[kind] || now != v.Now[kind] {
			v.changed[kind] = true
		}
		v.Most[kind], v.Now[kind] = most[kind], now
	}
	v.number()
	for kind := range v.ids {
		if v.ids[kind] != ids[kind] || v.hasID[kind] != had[kind] {
			v.changed[kind] = true
		}
	}
}

// Dead reports whether the body died.
func (v *Vitals) Dead() bool { return v.HasDied }

// Total is the pools added up.
func (v *Vitals) Total() float64 { return v.Now[0] + v.Now[1] + v.Now[2] }

// MostTotal is the maxima added up.
func (v *Vitals) MostTotal() float64 { return v.Most[0] + v.Most[1] + v.Most[2] }

// Pools are the pools as the evaluators of the body's graphs ask for them: the sums of all the parts, and those of the flagged,
// which are all but the parts the client's flagged sums leave out (world.PoolFlags.Counted).
func (v *Vitals) Pools() driver.Pools {
	p := driver.Pools{Now: v.Now, Most: v.Most, FlaggedNow: v.Now, FlaggedMost: v.Most}
	for i := range v.parts {
		part := &v.parts[i]
		if !part.flags.Counted() {
			p.FlaggedNow[part.kind] -= part.now
			p.FlaggedMost[part.kind] -= part.most()
		}
		if part.id != 0 {
			p.Named = append(p.Named, driver.NamedPart{ID: part.id, Kind: part.kind, Now: part.now, Most: part.most(), Temporary: part.temporary})
		}
	}
	return p
}

// Tell gives a statescript the body's health: the totals (#253 and the HUD's numbers) and the pools its evaluators answer with.
//
// A body held at no health (heldShown) reads the health its clients are sent (heldHealth), as the graphs take 0 for dead: the HUD
// graph 0x1CF n24 (#253 <= 0) put its entry on #33 over the one with which the broken mech (0x276 n11) stops, and D.Va drove on.
func (v *Vitals) Tell(script *driver.BodyScript) {
	now, most := v.shownTotals()
	health := now
	if v.heldShown {
		health = max(now, float64(heldHealth))
	}
	v.heldTold = v.heldShown
	script.SetHeldHealth(health, now, most)
	script.SetPools(v.Pools())
}

// shownTotals are Total and MostTotal with each part as component 51 carries it (Part.sent): the HUD's number and maximum
// (#1732e, #1737e) then fall with the bar, a whole point at a time, while a temporary part decays.
func (v *Vitals) shownTotals() (now, most float64) {
	now, most = v.Total(), v.MostTotal()
	sentMost, sentNow := v.sent()
	for i := range v.parts {
		p := &v.parts[i]
		if !p.temporary {
			continue
		}
		now += float64(sentNow[i]) - p.now
		most += float64(sentMost[i]) - p.most()
	}
	return now, most
}

// NoHealthLeft reports whether the client counts the pools as dead: the health has a maximum and nothing of it is left
// (within float32's epsilon). Armour and shields count for nothing in it.
func (v *Vitals) NoHealthLeft() bool {
	return v.Most[world.HealthPool] != 0 && math.Abs(v.Now[world.HealthPool]) <= 0x1p-23
}

// Damage takes a hit from shields, then armour, then health (unverified, as OW1 did: what reaches armour while it has
// some is ArmourBlock less, at most halved). It returns what the pools lost. The developers' patch notes of January and
// February 2019 state another order: the unrecoverable pools (shields, armour, health) before the recoverable ones. Not
// confirmed in this build: its data and client name no order (no registered field or enum for one; the pool flags
// m_recoverable and m_actAsUnrecoverable, world.PoolFlags, are the axis the notes turn on, and only the six temporary
// HealthPool states and 0x11FC n4 are unrecoverable), the client spends no pool (the server decides), and whether the
// build is from before or after that patch is not established. So the order stays; KNOWN-GAPS, the damage order.
func (v *Vitals) Damage(amount float64) float64 { return v.damageIn(amount, nil) }

// damageIn is Damage that reaches only the pools named (Package.Pools; nil: every pool): a pool left out is passed over, and
// what armour would have stopped is stopped only where armour is hit. A hit that reaches only the shields takes what they
// hold, and the rest of it is lost.
func (v *Vitals) damageIn(amount float64, pools *[3]bool) float64 {
	left := max(0, amount)
	taken := 0.0
	for _, kind := range kinds {
		if left <= 0 {
			break
		}
		if pools != nil && !pools[kind] {
			continue
		}
		if kind == world.ArmourPool && v.Now[kind] > 0 {
			left = math.Max(left-ArmourBlock, left/2)
		}
		if take := math.Min(left, v.Now[kind]); take > 0 {
			v.spend(kind, take)
			left -= take
			taken += take
		}
	}
	return taken
}

// Heal fills the health, then the armour, then the shields (unverified order) and returns what they took. A temporary part takes
// nothing: a heal does not bring back what an ability gave on top (HYPOTHESIS; refuted by a recording of a hit and a heal in which
// such a pool comes back).
func (v *Vitals) Heal(amount float64) float64 { return v.healIn(amount, nil) }

// healIn is Heal into the pools named alone (Package.Pools; nil: every pool).
func (v *Vitals) healIn(amount float64, pools *[3]bool) float64 {
	left := max(0, amount)
	for _, kind := range [...]int{world.HealthPool, world.ArmourPool, world.ShieldsPool} {
		if pools != nil && !pools[kind] {
			continue
		}
		if give := math.Min(left, v.room(kind)); give > 0 {
			v.fill(kind, give)
			left -= give
		}
	}
	eventlog.Healed(max(0, amount) - left)
	return max(0, amount) - left
}

// RaiseTo raises each pool kind to a value, at most its maximum and never lower than it is, as a heal fills it (the base pool,
// then the parts that are not temporary), and returns what it gave.
func (v *Vitals) RaiseTo(to [3]float64) float64 {
	given := 0.0
	for kind := range v.Now {
		if give := min(math.Min(to[kind], v.Most[kind])-v.Now[kind], v.room(kind)); give > 0 {
			v.fill(kind, give)
			given += give
		}
	}
	return given
}

// ZeroAll takes every pool to nothing at once (a kill that no armour would have blocked).
func (v *Vitals) ZeroAll() {
	for kind := range v.Now {
		if v.Now[kind] > 0 {
			v.spend(kind, v.Now[kind])
		}
	}
}

// Changed lists the pool kinds that changed since the last update went out, in ascending order.
func (v *Vitals) Changed() []int {
	var out []int
	for kind, c := range v.changed {
		if c {
			out = append(out, kind)
		}
	}
	return out
}

// ClearChanged forgets what changed.
func (v *Vitals) ClearChanged() { v.changed = [3]bool{} }

// Whole is component 51 with the current pools and killer for a viewer that just got the body.
func (v *Vitals) Whole() world.Component {
	snapshot := *v
	snapshot.killedBySent = false
	return snapshot.Component([]int{world.HealthPool, world.ArmourPool, world.ShieldsPool})
}

// Component is component 51 with these pools' fields set (the others are left as they are); a kind that changed and has
// nothing left has the id 0 (unverified; a pet whose HealthPool state is over). A kind's slot 0 is its base, those from 1 on are
// its parts; the slots of parts that ended get the id 0 too.
func (v *Vitals) Component(pools []int) world.Component {
	values := make([]any, 3*world.PoolsPerKind)
	sentMost, sentNow := v.sent()
	for _, kind := range slices.Clone(pools) {
		switch {
		case v.hasID[kind]:
			now := float32(v.baseNow(kind))
			if kind == world.HealthPool && v.heldShown {
				now = max(now, heldHealth)
			}
			values[kind*world.PoolsPerKind] = world.Pool(v.ids[kind], kind, float32(v.baseMost(kind)), now)
		case v.changed[kind]:
			values[kind*world.PoolsPerKind] = world.Pool(0, kind, 0, 0)
		}
		slot := 0
		for i := range v.parts {
			p := &v.parts[i]
			if p.kind != kind || slot+1 >= world.PoolsPerKind {
				continue
			}
			slot++
			values[kind*world.PoolsPerKind+slot] = world.PartPool(p.wire, kind, sentMost[i], sentNow[i], p.flags)
		}
		for gone := slot + 1; gone <= v.partSlots[kind] && gone < world.PoolsPerKind; gone++ {
			values[kind*world.PoolsPerKind+gone] = world.Pool(0, kind, 0, 0)
		}
		v.partSlots[kind] = slot
	}
	if v.KilledBy != 0 && !v.killedBySent {
		values = append(values, nil, nil, v.KilledBy) // field 50 (fields 48 and 49 are left as they are)
		v.killedBySent = true
	} else if v.killedByCleared {
		values = append(values, nil, nil, uint32(0))
	}
	v.killedByCleared = false
	return world.Component{Index: 51, Values: values}
}
