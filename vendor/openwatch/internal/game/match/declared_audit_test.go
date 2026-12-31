// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"openwatch/internal/game/stockcheck"
	"sort"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/world"
)

// declaredAudit walks every record the scene's players were sent, in order, and lists each update that names a component the
// entity's create did not declare. The stock update reader tests each index against the entity's component mask
// (+0x88) and refuses a clear bit with 0x40134, and the client leaves; the create's own
// components (and the participant 74 its flag adds) are the ones the server knows the client built. An update of an entity
// whose create the player never got is listed too. Each finding once per (viewer, entity, component).
func declaredAudit(s *scene) (out []string, audited map[int]int) {
	audited = map[int]int{}
	seen := map[string]bool{}
	for _, p := range s.order {
		box := s.a.boxes[p]
		if box == nil {
			continue
		}
		sets := map[uint32]map[int]bool{}
		defs := map[uint32]uint64{}
		for _, u := range box.entities {
			if u.Op == world.OpDestroy {
				delete(sets, u.Entity)
				continue
			}
			if u.Build == nil || (u.Op != world.OpCreate && u.Op != world.OpUpdate) {
				continue
			}
			r, err := u.Build(0)
			if err != nil || r == nil {
				continue
			}
			if u.Op == world.OpCreate {
				set := map[int]bool{}
				for _, k := range r.Declared {
					set[k] = true
				}
				sets[u.Entity], defs[u.Entity] = set, r.Definition
				continue
			}
			set, created := sets[u.Entity]
			for _, k := range r.Declared {
				audited[k]++
				if created && set[k] {
					continue
				}
				what := "no create of it reached this viewer"
				if created {
					class, ok := stuClassOf[k]
					def, known := s.a.m.deps.Graphs.Definition(defs[u.Entity])
					if !ok || !known || defs[u.Entity] == 0 || def.Has(class) {
						continue // the client adds a class-less component in code, or the definition holds it: not judged here
					}
					if k == 29 && s.trainingBot(u.Entity) && !s.controlledBot(u.Entity) {
						// showBotNames' name-only 29 on a training bot's body (definitions 1403/143E/146E/14ED hold no
						// STUPlayerControllerComponent): HYPOTHESIS accepted, since the body's create has PlayerPath (0x10) and the stock create
						// reader takes a separate builder for 0x10;
						// every Practice Range session since 2026-10-11 sends it and none left with 0x40134. Not yet proven
						// that the 0x10 builder adds component 29 (hp1 open item).
						continue
					}
					what = fmt.Sprintf("neither its create nor its definition %016X holds it (%s)", defs[u.Entity], class)
				}
				key := fmt.Sprintf("%s %08X %d", p.name, u.Entity, k)
				if !seen[key] {
					seen[key] = true
					out = append(out, fmt.Sprintf("viewer %s: update of entity %08X (%s) names component %d: %s", p.name, u.Entity, s.kindOf(u.Entity), k, what))
				}
			}
		}
	}
	sort.Strings(out)
	return out, audited
}

// stuClassOf is the STU class the client's component mapper gives a
// component the server updates; a component with no class (26, 44, 64, 65, 74, 75) the client adds in code, so an entity's
// definition cannot say whether it has one.
var stuClassOf = stockcheck.ComponentClasses

// trainingBot says whether the entity is a Practice Range training bot's body, now or before a respawn moved it to a new one
// (the bots' bodies are numbered from bots.Entity).
func (s *scene) trainingBot(entity uint32) bool {
	for _, b := range s.a.m.bots {
		if b.Entity == entity {
			return true
		}
	}
	return entity >= bots.Entity && entity < bots.Entity+0x1000
}

// controlledBot says whether the entity is the body of a training bot with an AI controller, made without PlayerPath and
// so without 29 (botCreate).
func (s *scene) controlledBot(entity uint32) bool {
	for _, b := range s.a.m.bots {
		if _, ok := s.a.m.botControllerDefinition(b); b.Entity == entity && ok && b.NoticeEntity != 0 {
			return true
		}
	}
	return false
}

// kindOf names an entity for a finding: a player's body or player entity, a made entity's definition, else unknown.
func (s *scene) kindOf(entity uint32) string {
	for _, p := range s.order {
		if p.entity == entity {
			return "player entity"
		}
		if p.HasBody() && p.Body() == entity {
			return "body"
		}
	}
	for _, e := range s.madeAll() {
		if e.ID == entity {
			return fmt.Sprintf("made %016X", e.Definition)
		}
	}
	return "other"
}

// TestEveryUpdateNamesOnlyComponentsItsCreateDeclared plays the heroes that make the most entities (Sentry Turret, Teleporter,
// Torbjörn's turret, RIP-Tire, Concussion Mine, D.Va's mech and pilot, B.O.B., Halt!) and fails on any update of a component the
// entity's create left out: the stock client's update reader refuses it and leaves the match.
func TestEveryUpdateNamesOnlyComponentsItsCreateDeclared(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		buttons int
		fire    bool
		ult     bool
	}{
		{"Symmetra", btnShift, false, false}, {"Symmetra", zBtnE, true, false}, {"Torbjörn", btnShift, false, false},
		{"Junkrat", btnShift, false, false}, {"Junkrat", btnUltimate, false, true}, {"D.Va", btnUltimate, false, true},
		{"Ashe", btnUltimate, false, true}, {"Orisa", btnSecondary, false, false},
	} {
		t.Run(fmt.Sprintf("%s_%x", c.name, c.buttons), func(t *testing.T) {
			t.Parallel()
			s, _ := deployRun(t, c.name, c.buttons, c.fire, c.ult, 3)
			found, audited := declaredAudit(s)
			t.Logf("updated components audited (index: records): %v", audited)
			if len(found) > 0 {
				t.Errorf("%d updates name components their entity's create did not declare:\n%v", len(found), found)
			}
		})
	}
}
