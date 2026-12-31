// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// Replica builds the plain H = 0 frames of an entity's statescript for a client that does not own it, from a driver.Source: what the client
// should have (Snapshot), all of it (FullFrame), and what differs from
// what the client acknowledged (DeltaSnap), over a driver.Stream. It holds no state of any entity, only sizes and answers to reuse: the observers use it for the
// bodies, and the mode entity's runner for its component (internal/game/modescript).
type Replica struct {
	graphs  *graph.Store
	encoder *statescript.Encoder
	shared  map[*driver.Snapshot]*snapShared // while Observers.Update runs
	// helper: one of Observers.flush's, on another thread: its shares are its own (helperShares, merged after), and the kept map is the
	// Observers' (flush makes every entry it needs first, so no helper writes the map)
	helper       bool
	helperShares map[*driver.Snapshot]*snapShared
	// the last answer of sharedOf: a viewer's frame asks for the same snapshot several times. Dropped with shared (setShared), so a
	// later snapshot at a reused address never finds it.
	lastSnap   *driver.Snapshot
	lastShared *snapShared
	kept       map[uint32]*serverOnlyKept // by entity
	// Activity's room
	activityOn, activityStec []driver.StateKey
	activityIDs              []int
	activityText             []byte
	underRoom                []runtime.Link                                  // toldValue's
	chasing                  bool                                            // the last Snapshot's: an untold chase is on (remoteStates)
	varRoom                  driver.Table[driver.VarKey, driver.SnapVar]     // for Snapshot's SortRuns
	stateRoom                driver.Table[driver.StateKey, driver.StateInfo] // for Snapshot's SortRuns
	wirePool                 statescript.WirePool                            // the wires of the frame being made
	wireMap                  map[int]*statescript.InstanceWire
	lastKeys                 driver.KeySet   // the last frame's keys, whose count sizes the next's
	keyRooms                 []driver.KeySet // empty key sets past frames held (keepKeys)
	diffRooms                []*snapDiff     // the diffs of past snapshots, for diffOf to write anew
	entityMap                map[int]statescript.VarWire
	touchedRoom              []driver.Key // the keys of a tick's sharedFrames
	frame                    deltaFrame   // the delta being made: nothing keeps it past DeltaSnap
	noDiff                   snapDiff     // a snapshot against itself; never written
	// reuse lets a snapshot be the entity's last one or share its tables (settle): for the Observers, whose snapshots nothing writes. The
	// mode entity's are adjusted once made (match.modeAdjust).
	reuse bool
}

// snapShared is what all the viewers of a tick's snapshot of a body would each work out the same: twelve players are 132 viewer-body
// pairs per tick.
type snapShared struct {
	activity    string
	hasActivity bool
	ofLast      bool // activity is the last kept snapshot's, not of a draft since with other states (settle)
	graphs      statescript.Graphs
	diffs       map[*driver.Snapshot]*snapDiff // by the acknowledged snapshot
	frames      []sharedFrame
	sames       []sameAnswer // sameValuesOf's, by the snapshot last sent
}

type sameAnswer struct {
	sent *driver.Snapshot
	same bool
}

// NewReplica is a Replica over the graphs and the encoder of the frames.
func NewReplica(graphs *graph.Store, encoder *statescript.Encoder) *Replica {
	return &Replica{graphs: graphs, encoder: encoder}
}
