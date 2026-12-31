// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "openwatch/internal/game/clientcomp"

// heroName is a hero record's m_externalName text, as the data's bodies hold it (graph.Body.Name of a body whose record is the
// hero): what the client's name builder gives an AI's controller and an entity named by its 75 hero
// (driver.EntityName). False for a hero no body names.
func (m *Match) heroName(hero uint64) (string, bool) {
	if hero == 0 {
		return "", false
	}
	if m.heroNames == nil {
		m.heroNames = map[uint64]string{}
		for _, body := range m.deps.Graphs.Bodies() {
			if body.Hero != 0 && body.Name != "" {
				m.heroNames[body.Hero] = body.Name
			}
		}
	}
	name, ok := m.heroNames[hero]
	return name, ok
}

// possessable reports whether the client builds an entity of the definition with component 43 (STUPossessableComponent in the
// definition: every playable hero's body, the bodies of Bastion and Orisa, the pets a controller plays; no unit or training
// bot body): the name builder reaches an entity's controller only through it (driver.EntityFacts.Possessable). A hero's body
// definition is not among the made entities' but the bodies' (graph.Body.ComponentFields lists its components).
func (m *Match) possessable(definition uint64) bool {
	if def, ok := m.deps.Graphs.EntityDef(definition); ok {
		return clientcomp.Has(def.Components, possessableIndex)
	}
	_, ok := m.deps.Graphs.Bodies()[definition].ComponentFields["STUPossessableComponent"]
	return ok
}

// possessableIndex is the client's component 43 (STUPossessableComponent).
const possessableIndex = 43
