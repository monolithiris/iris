// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/skill"
)

// A profile with an SR from before hidden ratings is matched at that SR; a kept hidden rating wins over it.
func TestAStoredRatingSeedsTheHiddenRating(t *testing.T) {
	p := &accounts.Profile{Ratings: map[string]int{"tank": 3400}}
	if r := MMR(p, "tank"); r.Mu != 3400 || r.Sigma != skill.From(skill.Rating{Sigma: skill.SettledSigma}).Sigma {
		t.Fatalf("a Master tank with no hidden rating is matched as %+v", r)
	}
	if r := MMR(p, "damage"); r.Mu != skill.Start {
		t.Fatalf("an unranked role is matched as %+v", r)
	}
	p.Skill = map[string]skill.Rating{"tank": {Mu: 3000, Sigma: skill.SettledSigma, Games: 50}}
	if r := MMR(p, "tank"); r.Mu != 3000 {
		t.Fatalf("a kept hidden rating lost to the SR: %+v", r)
	}
}
