// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"slices"

	"openwatch/internal/game/script/data"
)

// EntitySchemaOf is the shared STUStatescriptSchema of a placed component:
// definition defaults first, then the map's values. These initialize entity
// variables, not the separate instance schema of each graph.
func (s *Store) EntitySchemaOf(p Placed) data.List {
	definition, _ := s.Definition(p.Definition)
	component := definition.ComponentFields["STUStatescriptComponent"]
	defaults := data.Lst(data.Obj(component["m_initialGlobalValues"])["m_entries"])
	return append(slices.Clone(defaults), p.EntitySchema...)
}
