// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
)

// Catches: a reel's key frame of a snapshot that still lists an instance the body no longer has (a retired one stays in the
// snapshot its chunk leaves the client with, deltaFrame.left, and the source has lost it) panicked on its missing graph while a
// Play of the Game was cut, which ended that game's frame of the tick. The snapshot names the graph, so it goes as it is.
func TestAKeyFrameOfAnInstanceTheBodyLostGoesFromTheSnapshotsGraph(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	table, err := codecs.Load(scripttest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	replica := NewReplica(store, &statescript.Encoder{Codecs: table})
	indexes := store.Indexes()
	index := slices.Min(indexes)
	snap := &driver.Snapshot{
		Instances: map[int]driver.InstanceInfo{4: {Graph: index}},
		Events:    map[int][]statescript.EventWire{},
	}
	frame, err := replica.fullFrame(statescript.Graphs{}, snap, 0)
	if err != nil || frame == nil || frame.Len() == 0 {
		t.Fatalf("frame %v, error %v", frame, err)
	}
	// A graph no store has is an error of this frame, not a panic of the tick.
	snap.Instances[4] = driver.InstanceInfo{Graph: slices.Max(indexes) + 1}
	if _, err := replica.fullFrame(statescript.Graphs{}, snap, 0); err == nil {
		t.Fatal("an instance of an unknown graph made a frame")
	}
}
