// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/graph"
)

// Catches: an observer's frame sending the server's result of a body's mirror of its controller's variable: 0xE5E n9's #10147 is
// the client's to evaluate. Only a value read through the controller evaluator is the client's; a constant is not.
func TestOnlyAValueReadThroughTheControllerIsTheClients(t *testing.T) {
	for _, c := range []struct {
		value string
		want  bool
	}{
		{`{"$": "STUConfigVarExpressionTyped", "m_configVars": [{"$": "STUConfigVarGetEntityController"}]}`, true},
		{`{"$": "STUConfigVarExpressionTyped", "m_configVars": [{"$": "STUConfigVarGetOwner"}]}`, false},
		{`{"$": "STUConfigVarBool", "m_value": 1}`, false},
	} {
		store, err := graph.Parse([]byte(fmt.Sprintf(`{"graphs":[{"index":1,"remote":[0],"nodes":[
			{"pos":0,"remote":-1,"fields":{"m_value":%[1]s}},
			{"pos":1,"remote":0,"fields":{"m_value":%[1]s}}
		]}]}`, c.value)))
		if err != nil {
			t.Fatal(err)
		}
		g := store.Graph(1)
		if n := g.Node(0); !n.RemoteListed || n.MirrorsController != c.want {
			t.Errorf("listed node with %s: mirrors = %v, want %v", c.value, n.MirrorsController, c.want)
		}
		if n := g.Node(1); n.RemoteListed || n.MirrorsController {
			t.Errorf("unlisted node with %s marked remote or mirroring", c.value)
		}
	}
}
