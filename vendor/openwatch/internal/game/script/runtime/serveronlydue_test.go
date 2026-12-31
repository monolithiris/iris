// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// tickLog is a state that notes the times it ticked at.
type tickLog struct {
	Base
	at *[]int
}

func (t tickLog) Tick() { *t.at = append(*t.at, t.Inst.Comp.Now) }

// The client never queues a server-only node's event, so an update the server makes at a time only such events are due at
// is one the client never makes: there
// only the server-only states tick; the others tick at the frame's next update. A component no client predicts ticks all.
func TestAnUpdateOfOnlyServerOnlyEventsTicksOnlyServerOnlyStates(t *testing.T) {
	t.Parallel()
	run := func(predicted bool, clientEvent bool) (client, server []int) {
		c := NewComponent(Config{Names: &expr.Names{}})
		c.FrameMS = 16
		c.Predicted = predicted
		i := &Instance{Comp: c, ID: 1, Initialized: true}
		c.instances.set(i.ID, i)
		serverNode, clientNode := &graph.Node{ServerOnly: true}, &graph.Node{}
		for _, s := range []struct {
			node *graph.Node
			at   *[]int
		}{{clientNode, &client}, {serverNode, &server}} {
			st := &State{Inst: i, Node: s.node, Active: true}
			st.H = tickLog{Base{st}, s.at}
			i.addTicking(st)
		}
		c.Now = 10 * 16
		i.Post(&Event{Time: 10*16 + 5, Kind: -1, Node: serverNode}) // a server-only message, mid-frame
		if clientEvent {
			i.Post(&Event{Time: 10*16 + 5, Kind: -1, Node: clientNode})
		}
		c.RunFrame(10, nil)
		return client, server
	}
	client, server := run(true, false)
	if len(server) != 2 || server[0] != 165 || server[1] != 175 {
		t.Fatalf("the server-only state ticked at %v, want [165 175]", server)
	}
	if len(client) != 1 || client[0] != 175 {
		t.Fatalf("the predicted state ticked at %v, want only at the frame's end [175]", client)
	}
	if client, _ := run(true, true); len(client) != 2 {
		t.Fatalf("with a client event due too the predicted state ticked at %v, want both updates", client)
	}
	if client, _ := run(false, false); len(client) != 2 {
		t.Fatalf("a component no client predicts ticked at %v, want both updates", client)
	}
}
