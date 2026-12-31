// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// tf2: the statement the full match run covered through the viewer frames before tf1 silenced them (coverage compare, tip before
// tf1 against after): an effect action naming viewer lists is kept for every client, whatever its effect shows.
func TestAnEffectWithViewerListsIsKeptForOtherClients(t *testing.T) {
	var o Observers
	for _, field := range []string{stuname.M_force1PViewedTargets, stuname.M_forceLocalViewedTargets} {
		if !o.OthersSee(&graph.Node{Fields: data.Object{field: []any{1}}}) {
			t.Errorf("an action with %s is not shown to the other clients", field)
		}
	}
	if !o.OthersSee(nil) || !o.OthersSee(&graph.Node{Fields: data.Object{}}) {
		t.Errorf("a missing node or one with no constant effect is not kept")
	}
}
