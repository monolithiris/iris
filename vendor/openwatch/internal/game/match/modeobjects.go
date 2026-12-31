// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/guidname"
)

// destroyModeEntity removes a Lúcioball or a map object that the mode graph targets (the deathmatch modes take the spawn rooms'
// doors, walls and fields out of their maps so). The object is gone for the server and for every client that had it
// (mapobjs.Set.Destroy, objectHost.RemoveObject), and with it what the match itself does for it: a room heals nobody any more,
// and a door's shot word is not sent to clients that have no such entity. Its solid stands no longer, since a runner that is gone
// is switched off.
func (m *Match) destroyModeEntity(entity uint32) {
	if m.maps.ModeGUID == guidname.ModeLucioball && m.made != nil {
		if e := m.made.Get(entity); e != nil && isLucioball(e.Definition) {
			m.made.DestroyEntity(GameModeEntity, entity)
			return
		}
	}
	if m.objects == nil || !m.objects.Destroy(entity) {
		return
	}
	m.rooms = slices.DeleteFunc(m.rooms, func(room spawnRoom) bool { return room.area.Entity() == entity })
	if i, isDoor := m.doorSolids[entity]; isDoor {
		delete(m.doorSolids, entity)
		m.doors = slices.DeleteFunc(m.doors, func(j int) bool { return j == i })
	}
}
