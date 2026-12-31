// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

const deathGraph, deathReelID = 0x1CB, 0x55E

// DeathReelInFlight reports whether the owner's death reel may still be playing.
func (b *BodyScript) DeathReelInFlight() bool {
	if b == nil || b.Stream == nil {
		return false
	}
	for _, state := range b.Comp.StatesOf(stuname.STUStatescriptStateSpoolReel) {
		inst := state.Inst
		if inst.Graph.Index != deathGraph {
			continue
		}
		if state.Active {
			id := inst.FindVar(expr.InstanceScope, deathReelID, false)
			if id != nil && expr.Int(id.Value()) > 0 {
				return true
			}
		} else if _, on := b.Stream.MayHaveOn(StateKey{inst.ID, state.Index}); on {
			return true
		}
	}
	return false
}

// EndDeathReel sends the last state change for an old body on its owner stream.
func (b *BodyScript) EndDeathReel(cmfd int) (*world.EntityUpdate, int, error) {
	if b == nil || b.Stream == nil || b.Stream.Base() == nil {
		return nil, 0, nil
	}
	for _, state := range b.Comp.StatesOf(stuname.STUStatescriptStateSpoolReel) {
		inst := state.Inst
		if !state.Active || inst.Graph.Index != deathGraph {
			continue
		}
		id := inst.FindVar(expr.InstanceScope, deathReelID, false)
		if id == nil || expr.Int(id.Value()) <= 0 {
			continue
		}
		stream := b.Stream
		if _, on := stream.MayHaveOn(StateKey{inst.ID, state.Index}); !on {
			continue
		}
		cmfd = max(cmfd, stream.CMFD()+1, stream.plainSent+1)
		wire := statescript.NewInstanceWire(inst.ID, inst.Graph, nil)
		wire.States[state.Index] = statescript.StateWire{Class: state.Node.Class}
		graphs := statescript.Graphs{inst.ID: inst.Graph}
		payload, err := b.encoder.OwnerDelta(cmfd, false, []*statescript.InstanceWire{wire}, nil, graphs, b.FrameMS, nil)
		if err != nil {
			return nil, 0, err
		}

		// Cover pending chunks so a lost earlier delta cannot block the stop.
		first, last := stream.BaseLast()+1, stream.Last()+1
		update := world.NewEntityUpdate(stream.Entity)
		update.ChunkFirst, update.ChunkLast = first, last
		update.Chunk = statescript.Chunk(payload, first, last-first)
		return update, cmfd, nil
	}
	return nil, 0, nil
}
