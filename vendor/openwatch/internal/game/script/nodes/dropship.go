// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// dropshipMoverClass is the vehicles' path state (the gunship's 0x11E0 n15, the boat's 0x1547 n42 and 0x13A8's mover). Its client
// class is a plain state (only default lifecycle and IsA checks are
// its own; specs research B4), so the client computes no motion: the server moves the vehicle (match, the vehicle mover). Two
// inputs start its ways, m_startApproach (STUStatescriptInputPlugApproach) and m_startRetreat (STUStatescriptInputPlugRetreat):
// 0x11E0's n17 pulses the first as the vehicle's #13043 turns 0x32F5, n18 the second at 0x32F8. The state counts the pulses for
// the world and takes each link as the plain state does (a begin while on).
const (
	dropshipMoverClass = stuname.STUStatescriptStateDropshipMover
	startApproachPlug  = "m_startApproach"
	startRetreatPlug   = "m_startRetreat"
)

func registerDropshipMover(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &dropshipMover{Base: runtime.Base{State: s}} }, dropshipMoverClass)
}

// dropshipMover counts the pulses into its two inputs since its last begin from off.
type dropshipMover struct {
	runtime.Base
	approach, retreat int
}

func (d *dropshipMover) OnEnter() { d.approach, d.retreat = 0, 0 }

// PlugEnter counts a pulse into m_startApproach or m_startRetreat; every link is then the plain state's.
func (d *dropshipMover) PlugEnter(inputPath string) bool {
	switch inputPath {
	case startApproachPlug:
		d.approach++
	case startRetreatPlug:
		d.retreat++
	}
	return d.Base.PlugEnter(inputPath)
}

// DropshipPulses are how many times a DropshipMover state was pulsed into m_startApproach and m_startRetreat since it last began
// from off; false for a state of another class.
func DropshipPulses(s *runtime.State) (approach, retreat int, ok bool) {
	d, ok := s.H.(*dropshipMover)
	if !ok {
		return 0, 0, false
	}
	return d.approach, d.retreat, true
}
