// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// makerWorld keeps what its graphs ask it to make.
type makerWorld struct {
	runtime.BaseWorld
	made []nodes.Making
}

func (w *makerWorld) MakeEntity(m nodes.Making) (uint32, bool) {
	w.made = append(w.made, m)
	return 0x40000100 + uint32(len(w.made)), true
}

func (w *makerWorld) ReleaseEntity(maker, entity uint32) {}

type heroMakerWorld struct{ makerWorld }

func (*heroMakerWorld) HeroBody(hero uint64) (uint64, bool) {
	if hero == 0x02E0000000000173 {
		return 0x0400000000001775, true
	}
	return 0, false
}

func TestCreateEntityResolvesADynamicHeroThroughTheRoster(t *testing.T) {
	w := &heroMakerWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionCreateEntity", `, "m_aiHero": `+dynamicVar(8398)+`, "m_controllerDef": `+dynamicVar(9318)), []runtime.VarValue{
		{ID: 8398, Value: expr.Asset{GUID: 0x02E0000000000173}},
		{ID: 9318, Value: expr.Asset{GUID: 0x0400000000001AA1}},
	})
	if len(w.made) != 1 || w.made[0].Definition != 0x0400000000001775 {
		t.Fatalf("hero spawn requests %+v, want its body, independently of the AI controller override", w.made)
	}
	if w.made[0].Controller != 0x0400000000001AA1 {
		t.Fatalf("dynamic AI controller %X, want the graph's override", w.made[0].Controller)
	}
}

// A CreateEntity's m_rotationYaw turns the made entity that many radians about up, as the client's own creation
// builds its rotation (half the value into cosf/sinf); without it the entity has no facing of the node's.
func TestACreateEntitysTurnFieldFacesTheEntityThatManyRadians(t *testing.T) {
	t.Parallel()
	def := `, "m_isAction": 1, "m_controllerDef": {"$": "STUConfigVarEntityDefinition", "m_entityDef": "0x0030000000000ABC"}`
	w := &makerWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionCreateEntity", def+`, "m_rotationYaw": `+floatVar(math.Pi/2)), nil)
	if len(w.made) != 1 {
		t.Fatalf("made %d entities, want 1", len(w.made))
	}
	f := w.made[0].Facing
	if !w.made[0].HasFacing || math.Abs(f.X-1) > 1e-6 || math.Abs(f.Z) > 1e-6 {
		t.Errorf("facing %+v (has %v), want (1, 0, 0)", f, w.made[0].HasFacing)
	}
	w2 := &makerWorld{}
	entryThen(t, w2, actionNode(1, "STUStatescriptActionCreateEntity", def), nil)
	if len(w2.made) != 1 || w2.made[0].HasFacing {
		t.Errorf("no turn field: %+v, want one entity without a facing", w2.made)
	}
}

func TestACreateEntityCarriesItsAuthoredAIDifficulty(t *testing.T) {
	w := &makerWorld{}
	fields := `, "m_entityDef":{"$":"STUConfigVarEntityDefinition","m_resourceKey":null,"m_entityDef":"0x0400000000000010"},
		"m_aiDifficulty":{"$":"STUConfigVarIdentifier","m_resourceKey":null,"m_identifier":"0x0D80000000001960"}`
	entryThen(t, w, actionNode(1, "STUStatescriptActionCreateEntity", fields), nil)
	if len(w.made) != 1 || w.made[0].Difficulty != 0x0D80000000001960 {
		t.Fatalf("the creation lost its difficulty: %+v", w.made)
	}
}

// Catches: the mission's OR14 and Bastion in their default look: 0D1C n13 names their theme in m_aiSkinTheme.
func TestACreateEntityCarriesItsAuthoredSkinTheme(t *testing.T) {
	w := &heroMakerWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionCreateEntity", `, "m_aiHero": `+dynamicVar(8398)+`, "m_aiSkinTheme": `+dynamicVar(8172)), []runtime.VarValue{
		{ID: 8398, Value: expr.Asset{GUID: 0x02E0000000000173}},
		{ID: 8172, Value: expr.Asset{GUID: 0x0A50000000001B61}},
	})
	if len(w.made) != 1 || w.made[0].SkinTheme != 0x1B61 {
		t.Fatalf("the creation lost its skin theme: %+v", w.made)
	}
}

// Catches: a CreateEntity's m_spawnOnOwnerTeam not read. The client's full create gives the new entity the team m_explicitSpawnTeam
// names, else with m_spawnOnOwnerTeam set its maker's team, else none (p110_word4): the node's flag is taken only without a team.
func TestACreateEntityTakesItsMakersTeamOnlyWhenItNamesNone(t *testing.T) {
	t.Parallel()
	def := `, "m_isAction": 1, "m_controllerDef": {"$": "STUConfigVarEntityDefinition", "m_entityDef": "0x0030000000000ABC"}`
	for _, c := range []struct {
		fields  string
		inherit bool
	}{{`, "m_spawnOnOwnerTeam": 1`, true}, {`, "m_spawnOnOwnerTeam": 0`, false}, {`, "m_spawnOnOwnerTeam": 1, "m_explicitSpawnTeam": ` + floatVar(1), false}} {
		w := &makerWorld{}
		entryThen(t, w, actionNode(1, "STUStatescriptActionCreateEntity", def+c.fields), nil)
		if len(w.made) != 1 || w.made[0].InheritTeam != c.inherit {
			t.Errorf("%s: made %+v, want one entity with InheritTeam %v", c.fields, w.made, c.inherit)
		}
	}
}

// Catches: a CreateEntity that spawns an AI hero (m_spawnAsAI, m_aiHero; Uprising's wave graph 0xD1C n13, which names no
// m_entityDef) asking for nothing, or losing its controller, difficulty or skin; without m_spawnAsAI the hero is not the AI's.
func TestACreateEntityOfAnAIHeroAsksForThatHero(t *testing.T) {
	t.Parallel()
	// the install's resource config vars all carry m_resourceKey, null (the shared resource evaluator's gate)
	ai := `, "m_isAction": 1, "m_aiHero": {"$": "STUConfigVarHero", "m_hero": "0x02E0000000000179", "m_resourceKey": null},
		"m_controllerDef": {"$": "STUConfigVarEntityDefinition", "m_entityDef": "0x0400000000001AA1", "m_resourceKey": null},
		"m_aiDifficulty": {"$": "STUConfigVarIdentifier", "m_identifier": "0x0D8000000000195F"},
		"m_aiSkinTheme": {"$": "STUConfigVarSkinTheme", "m_skinTheme": "0x0A50000000001B93", "m_resourceKey": null}`
	w := &makerWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionCreateEntity", ai+`, "m_spawnAsAI": 1`), nil)
	if len(w.made) != 1 {
		t.Fatalf("made %d entities, want 1", len(w.made))
	}
	got := w.made[0]
	if got.AIHero != 0x02E0000000000179 || !got.AsAI || got.AIController != 0x0400000000001AA1 || got.AIDifficulty != 0x0D8000000000195F ||
		got.AISkin != 0x0A50000000001B93 || got.Definition != 0x0400000000001AA1 {
		t.Errorf("made %+v", got)
	}
	w2 := &makerWorld{}
	entryThen(t, w2, actionNode(1, "STUStatescriptActionCreateEntity", ai), nil)
	if len(w2.made) != 1 || w2.made[0].AIHero != 0x02E0000000000179 || w2.made[0].AsAI {
		t.Errorf("without m_spawnAsAI: %+v", w2.made)
	}
}

// A SpawnPet action's m_clobberOldestPetThisType is handed to the world with the making (0x017E n5 sets it 1, 0x0BA6 n1
// 0); an action without it is no different from one that sets it. Catches: the spawner's field unread.
func TestASpawnPetHandsOnWhetherTheOldestPetGoes(t *testing.T) {
	t.Parallel()
	def := `, "m_isAction": 1, "m_controllerDef": {"$": "STUConfigVarEntityDefinition", "m_entityDef": "0x04000000000028B7"}`
	for _, tc := range []struct {
		field string
		want  bool
	}{{`, "m_clobberOldestPetThisType": ` + boolVar(1), false}, {`, "m_clobberOldestPetThisType": ` + boolVar(0), true}, {"", false}} {
		w := &makerWorld{}
		entryThen(t, w, actionNode(1, "STUStatescriptActionSpawnPet", def+tc.field), nil)
		if len(w.made) != 1 || w.made[0].NoClobber != tc.want {
			t.Errorf("%q: made %+v, want one with NoClobber %v", tc.field, w.made, tc.want)
		}
	}
}

// Catches: a CreateEntity's m_aiEcologyRosterEntryID and m_spawnJobID left unread, so a world could not tell which unit of the
// active ecology a payload script makes nor the spawn job it belongs to. Retribution's 0x113F n9 names them as #11888[i] (a roster
// id, an identifier 0x0D8...) and #11035 (the job, an int: MECAISpawnData m_spawnJobID); here as two variables.
func TestACreateEntityCarriesItsRosterEntryAndSpawnJob(t *testing.T) {
	t.Parallel()
	w := &makerWorld{}
	fields := `, "m_entityDef": {"$": "STUConfigVarEntityDefinition", "m_resourceKey": null, "m_entityDef": "0x0400000000000010"}, "m_aiEcologyRosterEntryID": ` +
		dynamicVar(11888) + `, "m_spawnJobID": ` + dynamicVar(11035)
	entryThen(t, w, actionNode(1, "STUStatescriptActionCreateEntity", fields), []runtime.VarValue{
		{ID: 11888, Value: expr.Asset{GUID: 0x0D80000000002DBF}},
		{ID: 11035, Value: 7},
	})
	if len(w.made) != 1 || w.made[0].RosterEntry != 0x0D80000000002DBF || !w.made[0].HasSpawnJob || w.made[0].SpawnJob != 7 {
		t.Fatalf("made %+v, want roster entry 0x2DBF of job 7", w.made)
	}
	w2 := &makerWorld{}
	entryThen(t, w2, actionNode(1, "STUStatescriptActionCreateEntity", `, "m_entityDef": {"$": "STUConfigVarEntityDefinition", "m_resourceKey": null, "m_entityDef": "0x0400000000000010"}`), nil)
	if len(w2.made) != 1 || w2.made[0].RosterEntry != 0 || w2.made[0].HasSpawnJob {
		t.Errorf("no roster or job field: %+v, want neither", w2.made)
	}
}

// Catches: a payload script's CreateEntity, which names a roster entry and no hero or definition (0x113F n9), making nothing before
// its world was asked: the world resolves the entry (match's one maker of a unit).
func TestACreateEntityOfARosterEntryAsksItsWorld(t *testing.T) {
	t.Parallel()
	w := &makerWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionCreateEntity", `, "m_aiEcologyRosterEntryID": `+dynamicVar(11888)), []runtime.VarValue{
		{ID: 11888, Value: expr.Asset{GUID: 0x0D80000000002DBF}},
	})
	if len(w.made) != 1 || w.made[0].RosterEntry != 0x0D80000000002DBF || w.made[0].Definition != 0 {
		t.Fatalf("made %+v, want one making of roster entry 0x2DBF and no definition", w.made)
	}
}
