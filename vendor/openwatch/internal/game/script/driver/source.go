// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// Source is what the frames for everyone but the owner are made from: a component, the command frame its state is of, and
// which entity variables are kept from the clients (NotSent; nil: none). A body is one (BodyScript.Source) and the mode
// entity (package modescript).
type Source struct {
	Comp    *runtime.Component
	Frame   int
	NotSent func(id int) bool
}

// Graphs is every instance's graph by the instance's id.
func (s Source) Graphs() statescript.Graphs {
	instances := s.Comp.Instances()
	out := make(statescript.Graphs, len(instances))
	for _, inst := range instances {
		out[inst.ID] = inst.Graph
	}
	return out
}
