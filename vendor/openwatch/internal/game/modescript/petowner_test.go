// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// Catches (F76C486C): the mode world leaving STUConfigVarGetPetMaster (the owner an entity's pet component names) unanswered. The client's
// answers every entity: its component 72's master, else the null entity; the match's entity facts give a
// made entity's master (PetMaster).
func TestTheModeWorldAnswersThePetOwnerOfAnEntity(t *testing.T) {
	t.Parallel()
	const pet, master, stranger = 0x2001, 0x101, 0xBEEF
	facts := func(entity uint32) (driver.EntityFacts, bool) {
		if entity == pet {
			return driver.EntityFacts{PetMaster: master}, true
		}
		return driver.EntityFacts{}, false
	}
	for _, c := range []struct{ entity, want uint32 }{{pet, master}, {stranger, 0}} {
		r, err := Start(Config{Graphs: madeGraphs(t, nil, setVar(1, 5, `{"$": "STUConfigVarGetPetMaster", "m_petEntity": `+dynamic(9)+`}`)),
			Names: scripttest.Names(), Mode: madeMode, Entity: modeEntity, Facts: twoTeams(), EntityFacts: facts})
		if err != nil {
			t.Fatal(err)
		}
		r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 9}, true, expr.Entity{ID: c.entity})
		runFor(r, 0, 2)
		if e, ok := varOf(r, 5).(expr.Entity); !ok || e.ID != c.want {
			t.Errorf("the pet owner of %X is %v, want entity %X", c.entity, varOf(r, 5), c.want)
		}
	}
}
