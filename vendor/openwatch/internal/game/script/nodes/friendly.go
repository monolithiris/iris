// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import "openwatch/internal/game/script/runtime"

// FriendlyResolver is a world that lets a body's mover stop resolving its collisions with its own team's bodies and resolve them
// again. A world that is no FriendlyResolver keeps them resolved.
type FriendlyResolver interface {
	ResolveFriendly(body uint32, on bool)
}

func registerFriendly(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &noFriendlyResolution{Base: runtime.Base{State: s}} },
		"STUStatescriptStateDisableFriendlyCollisionResolution")
}

// noFriendlyResolution is STUStatescriptStateDisableFriendlyCollisionResolution (the mission units' arrival 0x0F68 n34: its own
// body). CODE: its begin evaluates m_targetBody (+0xE8),
// keeps the id (+0x1C0) and writes 0 to that entity's character mover's +0x14DF (component STUCharacterMoverComponent,
// ); its end writes 1 there again. The one
// reader is the mover's collision filter: with +0x14DF 0 and a team mode of 0 or 1 (+0x14C0) it takes its own
// team's category (8, else 0x10) out of the body's include, so the pair filter passes no body of its team: no collision
// with its allies at all, where they would otherwise push apart as one soft group.
type noFriendlyResolution struct {
	runtime.Base
	body uint32
}

func (s *noFriendlyResolution) OnEnter() {
	s.body = entityField(s.Inst, s.Field("m_targetBody"))
	if w, ok := s.Inst.Comp.World.(FriendlyResolver); ok && s.body != 0 {
		w.ResolveFriendly(s.body, false)
	}
}

func (s *noFriendlyResolution) OnEnd(finished bool) {
	if w, ok := s.Inst.Comp.World.(FriendlyResolver); ok && s.body != 0 {
		w.ResolveFriendly(s.body, true)
	}
}
