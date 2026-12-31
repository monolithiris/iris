// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// damageSource is the damage source state (STUStatescriptStateCombatModCache; the client's class is the shared stub, so it is the server's), after
// commit 02f3128c (nodes/source.go). ModifyHealth names a variable in m_modCacheHandle (the data: #18779 in
// every graph that has the state); the state with the same variable in m_out_modCacheHandle is on while the damage is credited to the
// source m_source describes. The source is one of a family of records (STUStatescriptCombatModCacheSource): STUStatescriptCombatModCacheSourceProjectile {m_projectileID: entity},
// STUStatescriptCombatModCacheSourceEntity {m_sourceEntity}, STUStatescriptCombatModCacheSourceAura {m_applicationID, m_applicationKey} and STUStatescriptCombatModCacheSourceHandle {m_modCacheHandle: a variable that holds one};
// none (the state with no m_source) names no one.
//
// The variable is not written: a graph never reads it back (MEASURED there: it is only named by ModifyHealth's m_modCacheHandle and
// this state), and writing it moved the entities' owner frames away from the recordings. What the state gives the credit is
// DamageSourceFor, which the combat asks when a ModifyHealth package is given.
type damageSource struct{ runtime.Base }

// entity is the entity the state's source names now.
func (d *damageSource) entity() (uint32, bool) {
	record := data.Obj(d.Field("m_source"))
	if record == nil {
		return 0, false
	}
	for _, wanted := range sourceFields {
		if cfg, ok := record[wanted]; ok && cfg != nil {
			if e := expr.ToEntity(d.Evaluate(cfg, false)); expr.ValidEntity(e) {
				return e, true
			}
		}
	}
	return 0, false
}

// sourceFields are the fields of the source records that hold the entity the damage is credited to, in order.
var sourceFields = []string{stuname.M_projectileID, stuname.M_sourceEntity, stuname.M_applicationID, stuname.M_modCacheHandle}

// DamageSourceFor is the entity the damage source state on ModifyHealth state s credits, when one is on for the variable s
// names in m_modCacheHandle and its source names an entity; false when none does.
func DamageSourceFor(s *runtime.State) (uint32, bool) {
	want, ok := expr.Lvalue(s.Field(stuname.M_modCacheHandle))
	if !ok {
		return 0, false
	}
	for _, state := range s.Inst.States() {
		source, isSource := stateOf[*damageSource](state)
		if !isSource || !state.Active {
			continue
		}
		if have, named := expr.Lvalue(state.Field(stuname.M_out_modCacheHandle)); named && have == want {
			return source.entity()
		}
	}
	return 0, false
}

func registerSource(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &damageSource{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateCombatModCache)
}
