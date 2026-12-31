// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
)

// TestActionGraphsClientPresentation lists, per Workshop action, its graph's client-only nodes (the presentation the client
// runs itself: HUD, effects, sounds, UI). Set OW_WS_PRESENT=<file> to write the table; docs/WORKSHOP.md s3f.
func TestActionGraphsClientPresentation(t *testing.T) {
	t.Parallel()
	out := os.Getenv("OW_WS_PRESENT")
	if out == "" {
		t.Skip("set OW_WS_PRESENT to write the table")
	}
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	byIndex := map[int]string{}
	for n, i := range names.Actions {
		byIndex[i] = n
	}
	var b strings.Builder
	for _, a := range cat.Actions {
		g := store.Graph(a.Graph)
		if g == nil {
			fmt.Fprintf(&b, "%d\t%s\t%#x\tno graph\n", a.Index, byIndex[a.Index], a.Graph)
			continue
		}
		classes := map[string]int{}
		client, server := 0, 0
		for _, n := range g.Nodes {
			if n.ClientOnly {
				client++
				classes[n.Class]++
			}
			if n.ServerOnly {
				server++
			}
		}
		var cs []string
		for c, k := range classes {
			cs = append(cs, fmt.Sprintf("%s*%d", c, k))
		}
		sort.Strings(cs)
		fmt.Fprintf(&b, "%d\t%s\t%#x\tnodes %d client %d server %d\t%s\n", a.Index, byIndex[a.Index], a.Graph, len(g.Nodes), client, server, strings.Join(cs, " "))
	}
	// Who else names the message actions' game messages (Small Message 0xF70, Big Message 0xFCE): their takers.
	for i := 1; i < 0x10000; i++ {
		g := store.Graph(i)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if id := n.MessageID() & 0xFFFFFFFFFFFF; id == 0xF70 || id == 0xFCE {
				fmt.Fprintf(&b, "message %#x graph %#x n%d %s client %v server %v\n", id, i, n.Pos, n.Class, n.ClientOnly, n.ServerOnly)
			}
		}
	}
	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
