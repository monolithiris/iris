// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The PvE spawning system's states (Storm Rising's mission scripts 0x1954, 0x1B31, 0x1B54, 0x1B61, 0x1D17 and 0x194D hold them):
// - STUStatescriptStateAISetActiveEcology {m_ecology: an STUAIEcology, 0D6}: while it is on, the ecology is the one spawn requests take their
// units from (0x194D n11: 0x0AB0000000000008);
// - STUStatescriptStateAIDeclareSpawnFamily {m_familyID, m_familyMaxAliveCost, m_out_aliveMembers}: a family of units and the most cost of it alive;
// - STUStatescriptStateRegisterSpawnRequest {m_spawnFamilyID, m_spawnRequest (STUSpawnRequest: its slices pick the units from the ecology's makeups and say where they
// come), m_lifetime, its cooldowns, m_spawnedEntities, m_spawnedEntitiesCost, m_onBudgetFilled, ...}: while it is on, the system spawns for it.
//
// The client builds none of them (no for STUStatescriptStateRegisterSpawnRequest, STUStatescriptStateAIDeclareSpawnFamily; the ecology's state is the
// base state, roles table) and none of the records they name (STUAIEcology, STUSpawnMakeup, STUAIHeroBundle): the spawning was the server's own code.
// The node's part is to tell the world while the state is on; what the world does with it is the server's (match/pvespawn.go).
const (
	SetActiveEcologyClass     = "STUStatescriptStateAISetActiveEcology"
	DeclareSpawnFamilyClass   = "STUStatescriptStateAIDeclareSpawnFamily"
	RegisterSpawnRequestClass = "STUStatescriptStateRegisterSpawnRequest"
)

// PvESpawnWorld is a world that runs the PvE spawning system: it is told when one of its states begins (on) and ends.
type PvESpawnWorld interface {
	PvESpawnState(s *runtime.State, on bool)
}

// pveSpawnState is one of the system's states: on while it is on, as the world is told.
type pveSpawnState struct{ runtime.Base }

func (p *pveSpawnState) OnBegin() { p.tell(true) }

func (p *pveSpawnState) OnEnd(bool) { p.tell(false) }

func (p *pveSpawnState) tell(on bool) {
	if w, ok := p.Inst.Comp.World.(PvESpawnWorld); ok {
		w.PvESpawnState(p.State, on)
	}
}

// WriteSpawnOutput writes a spawn state's output variable when its value changed; nothing for a state that names none.
func WriteSpawnOutput(s *runtime.State, field string, value expr.Value) {
	if out, ok := expr.Lvalue(s.Field(field)); ok {
		if v := s.Inst.FindVar(out.Scope, out.ID, false); v == nil || !expr.Equal(v.Value(), value) {
			s.Inst.Write(out, true, value)
		}
	}
}

func registerPvESpawn(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &pveSpawnState{Base: runtime.Base{State: s}} },
		SetActiveEcologyClass, DeclareSpawnFamilyClass, RegisterSpawnRequestClass)
}
