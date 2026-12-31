// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
)

// Catches: "Show a text" (STUStatescriptActionBroadcastChat: the comm wheel's "Hello!", "%1$s wants to attack the objective!") running as a no-op, so
// no RM item goes and no other client shows the line. The client's RM reader runs a small item's node through
// , the node's Execute; the node's type
// has the action type as its parent, so the reader's isA test passes. A big item would call slot 7, which for this class
// is the empty stub, so a small item is the one the client acts on. The node with a remote index is kept for the others
// and goes as a small item: instance, then its m_remoteSyncNodes place.
func TestShowATextWithARemoteIndexGoesToTheOtherClientsAsASmallRMItem(t *testing.T) {
	t.Parallel()
	record := `{"index": 1, "fields": {}, "header": {"m_remoteSyncNodesBitCount": 1}, "states": [], "entries": [0], "remote": [1],
		"nodes": [` + node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+outPlugTo(1)) + `,
		{"pos": 1, "class": "STUStatescriptActionBroadcastChat", "uid": 1, "rid": 1, "remote": 0, "state": null, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 0, "m_sender": ` + dynamicVar(40) + `}}]}`
	store := storeOf(t, record)
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &orderWorld{}, Registry: nodes.New(), Graphs: store})
	c.RecordPlays = true
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	c.RunFrame(1, nil)
	plays := c.TakePlays()
	if len(plays) != 1 || plays[0].Node.Class != stuname.STUStatescriptActionBroadcastChat || plays[0].Instance != inst.ID {
		t.Fatalf("kept %+v, want the Show a text of instance %d", plays, inst.ID)
	}
	// the remote record of the frame: no instances or variables, then the RM block
	graphs := statescript.Graphs{inst.ID: store.Graph(1)}
	enc := &statescript.Encoder{}
	empty, err := enc.RemoteDeltaRM(nil, nil, graphs, nil)
	if err != nil {
		t.Fatal(err)
	}
	rm := []statescript.RM{{Instance: plays[0].Instance, Node: plays[0].Node}}
	out, err := enc.RemoteDeltaRM(nil, nil, graphs, rm)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := out.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(raw)
	r.Seek(empty.Len() - 2) // the record up to its RM block, whose two bits say nothing runs
	if r.Bit() {
		t.Fatal("a frame group")
	}
	if !r.Bit() {
		t.Fatal("no item")
	}
	if r.Bit() {
		t.Fatal("a big item: the client calls the node's empty slot 7 for it")
	}
	r.Bits(8)
	if !r.Bit() || int(r.WU16()) != inst.ID || r.Bits(1) != 0 {
		t.Error("the item does not name the instance and the node's remote place 0")
	}
	if r.Bit() {
		t.Error("more than one item")
	}

	client := `{"index": 1, "fields": {}, "states": [], "entries": [0], "nodes": [` +
		node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+outPlugTo(1)) + `,` + actionNode(1, stuname.STUStatescriptActionBroadcastChat, "") + `]}`
	cstore := storeOf(t, client)
	cc := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &orderWorld{}, Registry: nodes.New(), Graphs: cstore})
	cc.RecordPlays = true
	if _, err := cc.Create(cstore.Graph(1), runtime.NoID, nil, -1, nil, true); err != nil {
		t.Fatal(err)
	}
	cc.RunFrame(0, nil)
	cc.RunFrame(1, nil)
	if got := cc.TakePlays(); len(got) != 0 {
		t.Errorf("a Show a text with no remote index was kept: %+v", got)
	}
}
