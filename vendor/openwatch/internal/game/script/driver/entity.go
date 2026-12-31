// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// Wrap is the script of an entity that is no hero's body (a map's health pack pad): a component somebody else runs, in the
// form the observers send to the other clients. The wrapper only holds it: the owner runs the component, and sets Frame to
// the frame it ran. The component's Play-effect actions are kept (RecordPlays), as the clients are told to play them.
func Wrap(entity uint32, comp *runtime.Component, graphs *graph.Store, encoder *statescript.Encoder) *BodyScript {
	comp.RecordPlays = true
	b := &BodyScript{
		Entity: entity, FrameMS: comp.FrameMS, Frame: comp.Frame, Stream: NewStream(entity), serverOnly: map[int]bool{},
		graphs: graphs, encoder: encoder, Comp: comp,
	}
	b.World = NewBodyWorld(0, 0, entity, comp.Warn())
	b.World.Rules = graphs.Rulesets()
	return b
}
