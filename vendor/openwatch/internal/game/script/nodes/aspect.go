// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The movement aspects with a height: STUStatescriptStateMovementAspect_JumpDown and STUStatescriptStateMovementAspect_JumpUp, children of
// STUStatescriptStateMovementAspect with one own field, m_maxJumpHeight (+0xE8 on both: DATA, the class layouts). Neither has client code
// : what reads them is the
// server's way search, and the reading is INFERRED from the names: while one is on, the entity whose graph holds it drops (JumpDown) or
// jumps up (JumpUp) at most that many metres on its way. Values in the data: JumpDown 10 (the Trooper 0x11E3 n31, the Heavy Assault 0x1251
// n33, the Enforcer 0x13E9 n32), 30 or 1 (the Sniper 0x1138 n30, n33, by n32's switch), 99 (the Assassin 0x1172 n23, the hero bodies' 0x08B6
// n20), 3 (every Uprising unit's body, 0x0D1D n110); JumpUp 1 (0x1138 n31, 0x1251 n34) and 5 (0x1172 n24). They sit in controller graphs
// (the Talon units) and in body graphs (Uprising's), so an aspect is told to the world of the entity that holds it, not filed as a request
// with a controller's AI: an AspectWorld keeps them, and the walk of the pawn reads its own and its controller's.
const (
	JumpDownClass = "STUStatescriptStateMovementAspect_JumpDown"
	JumpUpClass   = "STUStatescriptStateMovementAspect_JumpUp"
)

// MovementAspect is a movement aspect that is on: its class, the state that holds it (instance, state, activation counter, as an AIState's
// key) and its m_maxJumpHeight in metres.
type MovementAspect struct {
	Class  string
	Key    [3]int
	Height float64
}

// AspectWorld is a world told of the movement aspects its entity's graphs hold: on true when one comes on or its height changes, false when
// it ends.
type AspectWorld interface {
	MovementAspect(a MovementAspect, on bool)
}

func registerAspects(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &movementAspect{Base: runtime.Base{State: s}} }, JumpDownClass, JumpUpClass)
}

// movementAspect is a movement aspect's state: its height told to its world while it is on.
type movementAspect struct {
	runtime.Base
	told bool
	last MovementAspect
}

func (m *movementAspect) world() (AspectWorld, bool) {
	w, ok := m.Inst.Comp.World.(AspectWorld)
	return w, ok
}

func (m *movementAspect) now() MovementAspect {
	return MovementAspect{Class: m.Node.Class, Key: [3]int{m.Inst.ID, m.Index, m.Counter}, Height: expr.Float(m.EvalField("m_maxJumpHeight", true))}
}

func (m *movementAspect) OnEnter() {
	w, ok := m.world()
	if !ok {
		return
	}
	m.last, m.told = m.now(), true
	w.MovementAspect(m.last, true)
}

func (m *movementAspect) DependencyChanged() {
	w, ok := m.world()
	if !ok || !m.told {
		return
	}
	if now := m.now(); now != m.last {
		m.last = now
		w.MovementAspect(now, true)
	}
}

func (m *movementAspect) OnEnd(bool) {
	w, ok := m.world()
	if !ok || !m.told {
		return
	}
	m.told = false
	w.MovementAspect(m.last, false)
}
