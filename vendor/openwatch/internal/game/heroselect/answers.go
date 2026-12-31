// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package heroselect

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The config var classes answered here, about the player whose controller asks.
const (
	// classInternalBuild is false in the client on every platform (0xcef730).
	classInternalBuild = stuname.STUConfigVarIsInternalBuild
	// classHeroOf is STUConfigVarGetEntityHero (0xcdf220): m_entity null (index 0x1fffffff) or not held by the world (world vt+0x60 ->
	// vt+0x168 fails) is unanswered (the evaluator returns false and writes nothing: none); else the id at +0xd0 of the
	// entity's component 75 (descriptor 0xbc9ae0: word 1 bit 11), else of its component 59 (0xbc9a80: word 0 bit 59, the
	// command predictor only the local client has), else id 0, answered (0xf67090). So a player entity before its first body
	// answers asset 0, and 288B n237 (asset 0 == unwritten v13161) is false under the stock EQ: n238 writes asset 0 in stock too.
	// Component 75 field 0 is the hero the possession update names (entities.go possessionOf).
	classHeroOf = stuname.STUConfigVarGetEntityHero
	// classCanUse (0x9315b0) is the client's CanUseHero of m_hero and m_controller (0x7f4750, in it 0xda0c70).
	classCanUse = stuname.STUConfigVarIsHeroPlayable
	// classUsable is a generic list of the client (0x1b78280; constructor 0x974f60, vtable 0x2628e88): its begin 0x93a0e0 fills it by
	// 0x7f1190 with the heroes of the client's table, and its next 0x93a490 gives those CanUseHero takes. HYPOTHESIS: the match's hero
	// table is that list (the client keeps the heroes whose byte +0x1bc and Asset_IsAvailable allow it); refuted by a hero it leaves out.
	classUsable = stuname.STUConfigVarGetPlayableHeroes
	// classShown (0x923d80) is false for no m_entity or one the client does not have, else true, unless bit 0 of the byte +0x230 of one of
	// its components is set and a second component agrees. HYPOTHESIS: that is a visibility flag, which the server never sets (the
	// component was not decoded); refuted by an entity the client hides.
	classShown = stuname.STUConfigVarGetEntityExistsAndIsLoaded
	// classInSpawnRoom (0xcf1f40) is whether the byte +0xf6 of component 74 (0x4A), its field 6, is set; the server sends 1
	// (match/entities.go).
	classInSpawnRoom = stuname.STUConfigVarGetHeroSelectCanSelectHero
	// classSkinOf {m_entity, m_hero} is the skin theme that player wears on that hero. The client has no class for it (its factory ends at
	// the base config var, 0x1b7fc40), so the answer is the server's alone. 288B pos 295, a watch of the owner's variable 0x3369 under
	// state 120, stores it in 0x8793, which is synced, and state 120 hands it to the client's code as the code value 0x8016. There
	// 0x6775d0 reads it: while a pick is held (0x7A7B) it takes this one, not field 1 of component 75 (+0xd8), and looks the theme up
	// (0x67be90, 0xbb0c70). HYPOTHESIS: it is the equipped skin; refuted by a preview in a skin the player does not have on.
	classSkinOf = stuname.STUConfigVarGetHeroSelectedSkinTheme
	// classSkinPair is STUConfigVarGetHeroSelectedWeapon {m_entity, m_hero}, STUConfigVarGetHeroSelectedSkinTheme's pair, again with no class of its own in the client (the
	// base config var): 288B pos 292 writes it into the instance's 0x8017, which state 120 hands the client as code value
	// 0x8017; 0x6775D0 reads it at 0x67950E as a weapon asset. Without a selected hero it reads component 75 field
	// 2 (+0xE0) instead.
	classSkinPair = stuname.STUConfigVarGetHeroSelectedWeapon
	// classHeroRole is STUConfigVarGetHeroCategory {m_hero (m_hero, +0x20)} (evaluator 0xce79e0): m_hero as an asset id (0xf65540),
	// looked up (0x173ba30) and, when it is a hero (IsA 0x2da3470, StuType_Hero), the asset id at its +0x58, the hero's role
	// category (01C 0x84E damage, 0x850 tank, 0x851 support: OpenWatchClient docs/HERO_SELECT.md, 0xda0ce5); else id 0.
	// It writes that id and succeeds either way (0xce7a99..0xce7aa6). 0C90 n44 hands it to the game message 0x70B.
	classHeroRole = stuname.STUConfigVarGetHeroCategory
	// classTeamPlayers is STUConfigVarGetNumPlayersOnTeam {m_teamIdx}: Answers.TeamPlayers.
	classTeamPlayers = stuname.STUConfigVarGetNumPlayersOnTeam
)

// Facts is what the match knows of its players, for Answers.
type Facts interface {
	// HeroOf is the hero the entity plays; 0: none.
	HeroOf(entity uint32) uint64
	// InSpawnRoom is field 6 of the entity's component 74.
	InSpawnRoom(entity uint32) bool
	// Shown says the match has the entity and shows it.
	Shown(entity uint32) bool
	// CanUse says the controller's player may play the hero.
	CanUse(controller uint32, hero uint64) bool
	// UsableHeroes are the heroes CanUse takes, in the order of the match's table.
	UsableHeroes(controller uint32) []uint64
	// AppearanceOf gives the hero's equipped skin theme and weapon asset.
	AppearanceOf(entity uint32, hero uint64) (theme, weapon uint64)
	// RoleOf is a hero's role category (the 01C id STUHero carries at +0x58); 0 for a value that is no hero.
	RoleOf(hero uint64) uint64
}

// Answers is the hero select's part of a controller's world (driver.BodyWorld.Select). It answers the classes above and leaves every other
// to the rest of that world, which for this controller has the filter and the team (STUConfigVarGetEntityPassesFilter,
// STUConfigVarGetTeam), the mode (STUConfigVarGetGameMode) and STUConfigVarIsEntityAIBot (component 92) among its
// answers, and the settings entity (STUConfigVarGetMasterEntity). STUConfigVarIsProbe, which the client builds from no class of its own, is
// runtime's (false, runtime.HeroSelectHeldClass). A target set (STUStatescriptGameMessageTargetSpecific) is package expr's in every world: its m_targets.
type Answers struct {
	Facts Facts
	// TeamPlayers is how many players a team has, for a controller that boots the player of a full team who does not pick (0xCA2 n6); nil:
	// not answered.
	TeamPlayers func(team int) int
}

// Native implements driver.Answerer.
func (a Answers) Native(cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	class, _ := cfg["$"].(string)
	entity := func(field string) uint32 { return expr.ToEntity(instance.Evaluate(cfg[field], nil)) }
	switch class {
	case classInternalBuild:
		return false, true
	case classHeroOf:
		e := entity("m_entity")
		if e == 0 || !a.Facts.Shown(e) {
			return nil, true // stock 0xcdf220: no entity, or one the world does not hold, answers nothing
		}
		return expr.Asset{GUID: a.Facts.HeroOf(e)}, true
	case classShown:
		return a.Facts.Shown(entity("m_entity")), true
	case classInSpawnRoom:
		return a.Facts.InSpawnRoom(entity(stuname.M_possessor)), true
	case classCanUse:
		hero, ok := heroOf(instance.Evaluate(cfg["m_hero"], nil))
		return ok && a.Facts.CanUse(entity("m_controller"), hero), true
	case classUsable:
		list := expr.Array{}
		for _, hero := range a.Facts.UsableHeroes(entity("m_controller")) {
			list = append(list, expr.Asset{GUID: hero})
		}
		return list, true
	case classSkinOf, classSkinPair:
		hero, ok := heroOf(instance.Evaluate(cfg["m_hero"], nil))
		if !ok {
			return instance.AnswerNone(), true // no hero picked: no skin, and nothing to send
		}
		theme, weapon := a.Facts.AppearanceOf(entity("m_entity"), hero)
		if class == classSkinPair {
			theme = weapon
		}
		if theme != 0 {
			return expr.Asset{GUID: theme}, true
		}
		return instance.AnswerNone(), true
	case classHeroRole:
		hero, ok := heroOf(instance.Evaluate(cfg["m_hero"], nil))
		if !ok {
			return expr.Asset{}, true
		}
		return expr.Asset{GUID: a.Facts.RoleOf(hero)}, true
	case classTeamPlayers:
		if team := instance.Evaluate(cfg[stuname.M_teamIdx], nil); a.TeamPlayers != nil && team != nil {
			return a.TeamPlayers(expr.Int(team)), true
		}
	}
	return nil, false
}

// heroOf is the hero a value names; false for a value that names none.
func heroOf(v expr.Value) (uint64, bool) {
	switch x := v.(type) {
	case expr.Asset:
		return x.GUID, x.GUID != 0
	case uint64:
		return x, x != 0
	}
	return 0, false
}

// Playable answers STUConfigVarIsHeroPlayable (classCanUse) alone, in a world that is no hero select's: a body's graphs ask it
// (Echo's Duplicate 0x19EB n127 of the hero copied). Every other class is left to the rest of the world.
type Playable struct {
	// CanUse says whether the player of the entity given may play the hero.
	CanUse func(controller uint32, hero uint64) bool
}

// Native implements driver.Answerer.
func (a Playable) Native(cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if class, _ := cfg["$"].(string); class != classCanUse || a.CanUse == nil {
		return nil, false
	}
	hero, ok := heroOf(instance.Evaluate(cfg["m_hero"], nil))
	if !ok {
		return false, true
	}
	return a.CanUse(expr.ToEntity(instance.Evaluate(cfg["m_controller"], nil)), hero), true
}
