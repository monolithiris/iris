// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import "openwatch/internal/game/script/runtime"

// Destroy takes an object of the set away on another entity's order, as the object's own graph does when it destroys itself: the
// object is not run, asked or told of again, it offers no pickup, and the host takes it from the clients (Host.RemoveObject). The
// mode graphs of Team Deathmatch and Deathmatch order it for every object tagged 0x442 (0xF60 pos 113, 0xF73 pos 84). False when
// the entity is no object of the set, or is gone already.
func (s *Set) Destroy(entity uint32) bool {
	r := s.byEntity[entity]
	if r == nil || r.Gone {
		return false
	}
	r.Gone = true
	r.volumes, r.order = map[*runtime.State]volume{}, nil
	if r.host != nil {
		r.host.RemoveObject(r)
	}
	return true
}
