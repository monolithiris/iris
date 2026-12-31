// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
)

// Catches: an order's message parameters (STUParamOut {m_def, m_value}, TransferReplayReel's m_params in the death script 0x1CB n3)
// evaluated whole as config vars: each read null with a "not computed on the server" warning at every death (921 a night,
// 2026-11-28). They are skipped; nothing is evaluated for them (a nil instance would panic).
func TestAnOrderSkipsItsMessageParameters(t *testing.T) {
	node := &graph.Node{Class: "STUStatescriptActionTransferReplayReel", Fields: data.Object{
		"m_params": data.List{data.Object{"$": "STUParamOut", "m_def": "0x0A40000000000045", "m_value": data.Object{"$": "STUConfigVarGetOwner"}}},
	}}
	if got, ok := fieldValues(nil, node)["m_params"]; ok {
		t.Errorf("the order carries m_params %v, want none", got)
	}
}
