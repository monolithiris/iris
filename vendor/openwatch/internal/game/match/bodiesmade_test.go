// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "openwatch/internal/game/entities"

// bodiesMade are the made entities the bodies' graphs made (and what those made), in the order they were made. The map's
// objects make theirs too: on the Practice Range the health packs' graph 0x0046 makes a model at n40, a networked CreateEntity
// (neither client- nor server-only) of 0x040000000000005F or 0x0400000000000060, whose definitions carry a
// STUStatescriptComponent, so the match makes them as made entities (objectHost.MakeObjectEntity) before any hero acts. A test
// of a hero's made entities wants the heroes' alone.
func bodiesMade(m *Match) []*entities.Entity {
	if m.made == nil {
		return nil
	}
	ofObject := map[uint32]bool{}
	var out []*entities.Entity
	for e := range m.made.Each() { // in the order made: a maker comes before what it makes
		if _, object := m.byID[e.Maker]; object || ofObject[e.Maker] {
			ofObject[e.ID] = true
			continue
		}
		out = append(out, e)
	}
	return out
}
