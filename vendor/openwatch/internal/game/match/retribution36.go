// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/archives"
	"openwatch/internal/game/stu/stuname"
)

// seatOf is where the n-th rider of a spawn flight rides it, in the vehicle's frame (x left, y up, z ahead, metres): its model's
// hard point (archives.Seats).
func seatOf(v *vehicle, n int) [3]float64 { return archives.Seats[v.body][n%4] }

// vehiclePathNode is the class of the vehicles' path state (0x11E0 n15, 0x1547 n42, 0x13A8's mover; retribution35.go), and
// pathArrived its plug that its way in's end follows: 0x11E0's m_onFinishedApproach leads to n7, #13043e = 0x32F7, the identifier
// n5 and n16 take as "at the stop".
const (
	vehiclePathNode = stuname.STUStatescriptStateDropshipMover
	pathArrived     = stuname.M_onFinishedApproach
)

// vehicleArrived follows the arrival plug of every path state on in a spawn flight's graphs, which the server moves itself
// (spawn_flight.go).
func (m *Match) vehicleArrived(v *vehicle) {
	e := m.madeSet().Get(v.entity)
	if e == nil || e.Component() == nil {
		return
	}
	for _, in := range e.Component().Instances() {
		for _, st := range in.States() {
			if st.Active && st.Node.Class == vehiclePathNode {
				in.Follow(st.Node, pathArrived, st)
			}
		}
	}
}
