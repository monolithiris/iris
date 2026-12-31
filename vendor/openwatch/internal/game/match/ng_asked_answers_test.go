// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"sort"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// askedStaysNull are the (class, target kind) pairs whose null the client's own evaluator gives: no value written, so null + a number is the client's too.
var askedStaysNull = map[string]bool{
	// : component 43 or 44's player record; none: al = 1 with no write. A bot's body and a made entity have neither.
	stuname.STUConfigVarHasHighlightStat + "/made": true,
	stuname.STUConfigVarHasHighlightStat + "/bot":  true,
}

// Catches the class behind null + number (Steel Trap's #501): an asked class a world leaves unanswered. expr's table of entity facts, asked of a player's
// body, a bot, its controller and a made entity by both a body's graph and a made entity's graph: null tells every client 0 for a vector and the constant
// alone for a number. A class that needs more than its entity (a hard point) is asked with the body's hard point.
func TestEveryAskedClassAnswersEveryKindOfEntity(t *testing.T) {
	t.Parallel()
	a, p, b, _, press := nzTrapScene(t, 3)
	var trap uint32
	press(30, func(int) {
		if id := nzTrap(a); id != 0 {
			trap = id
		}
	})
	if trap == 0 {
		t.Fatal("no trap")
	}
	made := a.m.made.Get(trap)
	var madeInst, bodyInst *runtime.Instance
	for _, inst := range made.Component().Instances() {
		madeInst = inst
		break
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		bodyInst = inst
		break
	}
	if madeInst == nil || bodyInst == nil {
		t.Fatal("no instance to ask with")
	}
	targets := map[string]uint32{"body": p.body, "bot": b.Entity, "controller": b.NoticeEntity, "made": trap}
	var faults []string
	for class, field := range expr.AskedEntityFields() {
		for kind, entity := range targets {
			key := class + "/" + kind
			if askedStaysNull[key] || askedNeedsMore[class] || kind == "controller" && !askedOfController[class] {
				continue
			}
			cfg := expr.Config{"$": class, field: expr.Entity{ID: entity}}
			for asker, inst := range map[string]*runtime.Instance{"body": bodyInst, "made": madeInst} {
				if v := inst.Evaluate(cfg, nil); v == nil {
					faults = append(faults, fmt.Sprintf("%s graph asks %s of the %s: null", asker, class, kind))
				}
			}
		}
	}
	sort.Strings(faults)
	for _, f := range faults {
		t.Error(f)
	}
}

// askedNeedsMore are the classes this test cannot put a question to with an entity alone.
var askedNeedsMore = map[string]bool{
	stuname.STUConfigVarGetEntityHardPointPosition: true, stuname.STUConfigVarGetEntityHasHardPoint: true, stuname.STUConfigVarGetEntityVisualHardPointPosition: true, stuname.STUConfigVarGetEntityHardPointZAxis: true, stuname.STUConfigVarGetEntityVisualHardPointZAxisYaw: true, // m_hardPoint
	stuname.STUConfigVarGroundPitch:     true,                                                                                                                     // m_offset, points
	stuname.STUConfigVarGetEntityHealth: true, stuname.STUConfigVarGetEntityCurrentRestorableHealth: true, stuname.STUConfigVarGetEntityMaxRestorableHealth: true, // a pool's index
}

// askedOfController are the classes whose client answer for an AI's controller is read: its transform and filter word are not on the match's books (not read).
var askedOfController = map[string]bool{stuname.STUConfigVarHasHighlightStat: true, stuname.STUConfigVarGetPrimaryPossessorEntity: true, stuname.STUConfigVarIsEntityAIBot: true, stuname.STUConfigVarAIIsPathFollowing: true, stuname.STUConfigVarGetEntityHero: true, stuname.STUConfigVarGetEntityVisualPitchInDegrees: true, stuname.STUConfigVarGetEntityVisualYawInDegrees: true}
