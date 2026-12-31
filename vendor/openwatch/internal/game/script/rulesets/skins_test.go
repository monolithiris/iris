// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rulesets

import "testing"

func TestPremadeRulesRejectMalformedSkinBindings(t *testing.T) {
	for _, skins := range []string{`{"bad":"0x0A50000000000001"}`, `{"0x02E0000000000003":"bad"}`, `{"0x0":"0x1"}`, `{"0x1":"0x0"}`} {
		raw := []byte(`{"rulesets":{"0x1":{"mode":"0x2","teamRules":{"0":{"skins":` + skins + `}}}}}`)
		if _, err := ParsePremade(raw); err == nil {
			t.Errorf("accepted malformed skin binding %s", skins)
		}
	}
}

func TestPremadeRulesKeepUnorderedHeroSkinBindings(t *testing.T) {
	set, err := ParsePremade([]byte(`{"rulesets":{"0x1":{"mode":"0x2","teamRules":{"0":{"heroes":{"class":"STUGameModeAvailableHeroesSpecific","list":["0x7","0x3"]},"skins":{"0x3":"0x10","0x7":"0x11"}}}}},"cards":{"0x4":["0x1"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := set.Of(4, 2)
	if !ok || p.TeamRules[0].Skins[3] != 0x10 || p.TeamRules[0].Skins[7] != 0x11 {
		t.Fatalf("skin bindings %+v", p.TeamRules)
	}
}
