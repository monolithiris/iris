// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

// resolveFriendly is the world's answer to STUStatescriptStateDisableFriendlyCollisionResolution (nodes.FriendlyResolver): the
// body's character mover flag +0x14DF, which the state writes 0 at its begin and 1 at its end (no count: the last write
// stands).
func (m *Match) resolveFriendly(body uint32, on bool) {
	if on {
		delete(m.friendlyOff, body)
		return
	}
	if m.friendlyOff == nil {
		m.friendlyOff = map[uint32]bool{}
	}
	m.friendlyOff[body] = true
}

// unresolved reports whether two bodies of one team do not collide: the client's collision filter takes a body's own
// team out of its include while its +0x14DF is 0, and the pair filter wants each side's category in the other's include, so
// the pair fails when either side has it off (the client's team modes 0 and 1, the two teams of a match; free-for-all bodies
// are no soft group here).
func (m *Match) unresolved(a, b uint32) bool { return m.friendlyOff[a] || m.friendlyOff[b] }
