// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// AuraWorld is a world that puts auras on entities: the statescript component it runs for an entity (the asking
// entity's own among them), nil for none. In a world that is no
// AuraWorld an ApplyAura state is the plain state it was.
type AuraWorld interface {
	AuraOn(entity uint32) *runtime.Component
}

func registerAuras(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &applyAura{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateApplyAura)
}

// held is an entity an ApplyAura state put its aura on, and the component that runs it there (nil: none ran it); for a
// hosted application (m_overrideApplicationEntity) the component is the host's and entity the subject.
type held struct {
	entity uint32
	comp   *runtime.Component
	hosted bool
}

// applyAura is ApplyAura (STUStatescriptStateApplyAura), which the client runs as the base state class: its meaning is the server's.
// While it is on, the aura m_aura names is on every entity m_targets names: each entity that joins the list gets
// it (m_params evaluated here, this entity the sender, the instigator instigatorOf's), each that leaves is let go of,
// and all are at the end, or when its component runs no more (Release). A
// variable the list reads changing reads it again.
//
// m_overrideApplicationEntity, when it names an entity, is the HOST: every application goes to that entity's component instead, one
// instance per target (runtime.Aura.Subject), its m_params evaluated with the target as parameter 0x5C (EntityParam).
// Data: Deadeye 022F n11 ApplyAura aura 0x56 (graph 01EE) with m_overrideApplicationEntity = GetOwner and params[0] {0x5C: param(0x5C)};
// 01EE reads 0x9F7/0x16F2/0x9C8/0x8D0/0x386E/0x386F as OWNER variables that only 022F (Cassidy) writes, and its n28
// `!hidden(#536, self)` asks about the target #536. Run on the target, #536 was never
// bound (0x5C unbound in Cassidy's instance) and the mark never charged.
const auraHostField = stuname.M_overrideApplicationEntity

type applyAura struct {
	runtime.Base
	on       []held
	released bool
}

var _ runtime.Releaser = (*applyAura)(nil)

// AuraRecord is the 053 record a node's STUConfigVarAura names (an ApplyAura's m_aura, a package's m_applyAura),
// 0 for none.
func AuraRecord(cfg any) uint64 { return data.GUID(data.Obj(cfg)[stuname.M_aura]) }

// auraChanges caches AuraChangesHealth by store and record.
var auraChanges sync.Map // auraKey -> bool

type auraKey struct {
	store  *graph.Store
	record uint64
}

// AuraChangesHealth reports whether the aura record's graph, or a graph it plays by a literal (a PlayScript's m_script
// STUConfigVarStatescriptGraph m_graph or m_graphWithOverridesHandle's m_graphWithOverrides m_graph, followed on), holds a ModifyHealth state: an aura that deals
// damage or heals by itself. Of the 17 packages of the install that carry an aura only three kinds do (counted): the Biotic Rifle's
// (aura 0x266 from 0B94 n7 and 0x27B from n78, both playing 0B95), the Biotic Grenade's explosion (0B97 n1, aura 0x267, playing
// 0B99 or 0C72) and the Biotic Orb's heal (0F76 n18, aura 0x2C8, playing 10B3). The others are effects and statuses, as Sleep
// Dart's 0x26F and the slow 0x01.
func AuraChangesHealth(store *graph.Store, record uint64) bool {
	if store == nil || record == 0 {
		return false
	}
	key := auraKey{store, record}
	if known, ok := auraChanges.Load(key); ok {
		return known.(bool)
	}
	changes := false
	if a, ok := store.Aura(record); ok {
		seen := map[int]bool{}
		var reach func(index int)
		reach = func(index int) {
			g := store.Graph(index)
			if changes || seen[index] || g == nil {
				return
			}
			seen[index] = true
			for _, n := range g.Nodes {
				switch n.Class {
				case "STUStatescriptStateModifyHealth":
					changes = true
					return
				case "STUStatescriptActionPlayScript":
					if guid := data.GUID(data.Obj(data.Obj(n.Fields[stuname.M_graphWithOverridesHandle])[stuname.M_graphWithOverrides])["m_graph"]); guid != 0 {
						reach(int(guid & 0xFFFF))
					}
					if guid := data.GUID(data.Obj(n.Fields["m_script"])["m_graph"]); guid != 0 {
						reach(int(guid & 0xFFFF))
					}
				}
			}
		}
		reach(a.Graph)
	}
	auraChanges.Store(key, changes)
	return changes
}

func (a *applyAura) OnEnter() {
	a.on, a.released = nil, false
	a.refresh()
}

func (a *applyAura) DependencyChanged() { a.refresh() }

func (a *applyAura) OnEnd(finished bool) { a.letGo() }

// Release implements runtime.Releaser: every aura the state put is let go of, and it puts none until it begins again.
func (a *applyAura) Release() {
	a.letGo()
	a.released = true
}

func (a *applyAura) letGo() {
	record := AuraRecord(a.Field(stuname.M_aura))
	for _, h := range a.on {
		if h.comp != nil {
			h.comp.ReleaseAura(record, a.State)
		}
	}
	a.on = nil
}

func (a *applyAura) refresh() {
	world, ok := a.Inst.Comp.World.(AuraWorld)
	if !ok || a.released {
		return
	}
	record := AuraRecord(a.Field(stuname.M_aura))
	wanted := entitiesOf(a.EvalFieldRef("m_targets", true))
	kept := a.on[:0:0]
	for _, h := range a.on {
		if slices.Contains(wanted, h.entity) {
			kept = append(kept, h)
		} else if h.comp != nil && h.hosted {
			h.comp.ReleaseAuraOf(record, a.State, h.entity)
		} else if h.comp != nil {
			h.comp.ReleaseAura(record, a.State)
		}
	}
	a.on = kept
	if record == 0 {
		return
	}
	host := uint32(0)
	if cfg := a.Field(auraHostField); cfg != nil {
		if e := expr.ToEntity(a.Inst.Evaluate(cfg, nil)); expr.ValidEntity(e) {
			host = e
		}
	}
	var params *runtime.Params
	instigator := uint32(0)
	for _, id := range wanted {
		if slices.ContainsFunc(a.on, func(h held) bool { return h.entity == id }) {
			continue
		}
		if instigator == 0 {
			if instigator = instigatorOf(a.Inst, a.Node); instigator == 0 {
				instigator = a.Inst.Comp.Entity
			}
		}
		on, subject := id, uint32(0)
		if host != 0 {
			on, subject = host, id
			end := a.Inst.WithParam(runtime.EntityParam, expr.Entity{ID: id})
			params = messageParams(a.Inst, a.Node)
			end()
		} else if params == nil {
			params = messageParams(a.Inst, a.Node)
		}
		comp := world.AuraOn(on)
		if comp != nil {
			comp.ApplyAura(runtime.Aura{
				Record: record, Params: params, Sender: a.Inst.Comp.Entity, Instigator: instigator, Holder: a.State,
				Subject: subject,
			})
		}
		a.on = append(a.on, held{entity: id, comp: comp, hosted: host != 0})
	}
}
