// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"testing"

	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/graph"
)

func TestTheVoiceOracleUsesOnlyAnActiveClientOverride(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[{"index":10,"states":[0],"nodes":[
		{"pos":0,"class":"STUStatescriptStateOverrideVoiceDef","state":0,"fields":{"m_target":{"$":"STUConfigVarGetOwner"},
		"m_override":{"$":"STUConfigVoiceDefinition","m_voiceDef":"0x07A000000000019F"}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	body := &decode.ClientBody{Instances: map[int]int{1: 10}, States: map[[2]int]bool{{1, 0}: true}}
	if got := voiceOverride(store, body); got != 0x07A000000000019F {
		t.Fatalf("active client override = %X", got)
	}
	body.States[[2]int{1, 0}] = false
	if got := voiceOverride(store, body); got != 0 {
		t.Fatalf("inactive client override = %X", got)
	}
}
