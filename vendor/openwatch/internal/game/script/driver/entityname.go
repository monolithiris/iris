// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "strings"

// EntityName is the name the client's builder gives an entity the world holds (STUConfigVarGetEntityName after its
// lookup, console read whole), from the match's facts. Its sources, in order:
//
// 1. the entity's statescript string variable 0x0D80000000002FCD: not modelled; DATA: only graph 0x3023 n10
// writes it, and no world of the server runs that graph;
// 2. with component 43, its player record gives
// its controller; then (3) that controller's statescript variable 0x2FCD, not modelled as in 1;
// 4. the controller's component 29 name, up to its '#';
// 5. the entity's own component 29 name, likewise;
// 6. component 92 of the controller, else of the entity: the game world's naming service
// names it by 92's hero (+0xD8) when that loads as an
// STUHero, its m_externalName (+0x30), and writes nothing otherwise; its other cases
// (an OverrideAIName the client files on 92 +0xF0, "%s %llu" with 92's number +0xE0 above 1; the training
// hero 0x02E000000000006E's text 0x0DE0000000004225) the server sends nothing for;
// 7. with no 92, component 75 of the controller, else of the entity: its hero (+0xD0) through
// , the hero record's m_externalName (+0x38, the reference's GUID);
// 8. else the empty string.
//
// heroName gives a hero record's m_externalName text (false for no record). False when the facts do not know the entity.
func EntityName(entity uint32, facts func(uint32) (EntityFacts, bool), heroName func(uint64) (string, bool)) (string, bool) {
	if facts == nil {
		return "", false
	}
	own, ok := facts(entity)
	if !ok {
		return "", false
	}
	named := own
	var controller *EntityFacts
	if own.Possessable && own.Controller != 0 && own.Controller != entity {
		if c, ok := facts(own.Controller); ok {
			controller, named = &c, c
		}
	}
	if controller != nil && controller.Name != nil {
		if name := battleName(*controller.Name); name != "" {
			return name, true
		}
	}
	if own.Name != nil {
		if name := battleName(*own.Name); name != "" {
			return name, true
		}
	}
	if named.AIHero != 0 || named.Bot {
		name, _ := heroNameOf(heroName, named.AIHero)
		return name, true
	}
	if named.Player && named.Hero != nil {
		name, _ := heroNameOf(heroName, *named.Hero)
		return name, true
	}
	return "", true
}

// heroNameOf is heroName's text of a hero, "" for none.
func heroNameOf(heroName func(uint64) (string, bool), hero uint64) (string, bool) {
	if hero == 0 || heroName == nil {
		return "", false
	}
	return heroName(hero)
}

// battleName is a component 29 name as the builder copies it: up to its first '#', at most 0x80
// bytes. INFERRED: the client option that keeps the whole tag is off.
func battleName(tag string) string {
	if i := strings.IndexByte(tag, '#'); i >= 0 {
		tag = tag[:i]
	}
	if len(tag) > 0x7F {
		tag = tag[:0x7F]
	}
	return tag
}
