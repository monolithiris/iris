// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

func TestPracticeGuideClientMessageReachesThePlayerOnce(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	p := a.joinWithSpec(gamehost.PlayerSpec{Account: 1, Name: "A", Untrained: true})
	view := viewOf(t, a, p)
	a.spawn(p)
	a.run(10)

	guide := a.m.modePlay.mode.Comp.Running(announcerGraph)
	if guide == nil {
		t.Fatal("the range did not start its guide")
	}
	node := guide.Graph.RemoteNode(3) // authored 0x05B1 client-global game message
	if node == nil {
		t.Fatal("missing the guide's client-global message")
	}
	count := func() int { return len(view.Ran(GameModeEntity, guide.Graph.Index, node.Pos)) }
	before := count()
	stream := p.modeRemote.stream
	full := stream.Last()
	if full == 0 || stream.Base() != nil {
		t.Fatal("expected the compatibility full frame to be awaiting acknowledgement")
	}
	if !guide.RunNode(node, nil) {
		t.Fatal("the guide did not run its client-global message")
	}
	a.step()
	if got := count() - before; got != 0 || stream.Last() != full {
		t.Fatal("the guide was sent before the client acknowledged the owner frame")
	}
	stream.Arrived(full)

	// Drop the first action chunk from the recipient model and leave it unacknowledged on the server.
	pull := view.Pull
	view.Pull = func() []clientview.Sent {
		updates := pull()
		for i, sent := range updates {
			if sent.Update.Entity == GameModeEntity && sent.Update.ChunkLast == full+1 {
				return append(updates[:i], updates[i+1:]...)
			}
		}
		return updates
	}
	a.run(0.25)
	if stream.Last() <= full+1 {
		t.Fatal("there was no later chunk to cover the missing action chunk")
	}
	if got := count() - before; got != 1 {
		t.Errorf("the client ran %d copies of the guide's 0x05B1 message, want 1", got)
	}
	stream.Arrived(stream.Last())
	if id := view.Instance(GameModeEntity, guide.Graph.Index); id != guide.ID {
		t.Errorf("client got guide instance %d, want the graph's instance %d", id, guide.ID)
	}
	record := view.Entity(GameModeEntity).Body.Records[guide.ID]
	if record.Parent == nil || *record.Parent != [2]int{1, 14} {
		t.Error("guide instance is missing its authored parent state on 13C0")
	}
	if target := guide.Comp.EntityVar(3179, false); target == nil || target.Value() == nil ||
		!expr.Same(view.Var(GameModeEntity, 0, 3179), target.Value()) {
		t.Error("the guide's synced player target did not reach the client")
	}
	if !view.State(GameModeEntity, 0x13C0, 6) || !view.State(GameModeEntity, 0x13C0, 21) ||
		view.Instance(GameModeEntity, 0xCB6) == 0 {
		t.Error("the guide frame lost the Range's scoreboard or elimination UI")
	}
}
