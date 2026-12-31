// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/scripttest"
)

// The AI states this package registers are the role table's ai family, less the three it models elsewhere or not at all: the
// candidates (the point finder), the fire request (aifire.go) and the history keeper.
func TestTheAIStatesAreTheRoleFamily(t *testing.T) {
	t.Parallel()
	want := slices.DeleteFunc(scripttest.Names().AI().Classes(), func(c string) bool {
		return c == "STUStatescriptStateRegisterEntitySpawnLocations" || c == "STUStatescriptStateAIFaceAim" || c == probePlaceClass ||
			c == RegisterSpawnRequestClass || c == DeclareSpawnFamilyClass || c == trackAtoBClass || c == trackFlowProgressClass ||
			c == JumpDownClass || c == "STUStatescriptStateShowAFKWarning"
	})
	got := slices.Sorted(slices.Values(aiStateClasses))
	if !slices.Equal(got, want) {
		t.Errorf("registered %v,\nthe family %v", got, want)
	}
}

// The training bots' AI controller graph 0C10 is a bot stage (STUStatescriptStateDoNotPerceiveAllies) holding behaviours (STUStatescriptStateOverridePerceptionRange, STUStatescriptStateAIUseSingleGroundRay,
// STUStatescriptStateAIUseAggessiveLookahead) and an order (STUStatescriptStateAIFaceVelocity): every one is a request of the ai family, none a plain state the engine's AI
// never sees (siblings under STUStatescriptState with no client implementation).
func TestTheBotControllerStatesAreAIStates(t *testing.T) {
	t.Parallel()
	family := scripttest.Names().AI().Classes()
	for _, c := range []string{"STUStatescriptStateDoNotPerceiveAllies", "STUStatescriptStateOverridePerceptionRange", "STUStatescriptStateAIUseSingleGroundRay", "STUStatescriptStateAIUseAggessiveLookahead", "STUStatescriptStateAIFaceVelocity"} {
		if !slices.Contains(family, c) || !slices.Contains(aiStateClasses, c) {
			t.Errorf("%s: in the role family %v, registered %v", c, slices.Contains(family, c), slices.Contains(aiStateClasses, c))
		}
	}
}

// The heaviest server-only bot states of the missing list (mt1): the client has no implementation for them
// (schema descriptors only) and builds them as its shared plain state (codec winner
// ), so each is a request of the ai family whose config the engine's AI reads: STUStatescriptStateAlliesTargetFilter its slot
// m_targetingID (parent STUStatescriptStateTargetFilterBase) and m_rejectAllies, STUStatescriptStateTargetSelectorScriptedBonus the slot (parent STUStatescriptStateTargetSelectorBase) and its two config vars;
// STUStatescriptStatePathGoal_CapturePoint a behaviour (under STUStatescriptStatePathGoal_Preference) whose weight m_maxPreference PickBehaviour reads.
func TestTheServerOnlyBotStatesAreAIRequests(t *testing.T) {
	t.Parallel()
	ai := scripttest.Names().AI()
	for _, c := range []struct {
		class, kind string
		ins         []string
	}{
		{"STUStatescriptStateAlliesTargetFilter", "request", []string{"m_targetingID", "m_rejectAllies"}},
		{"STUStatescriptStateTargetSelectorScriptedBonus", "request", []string{"m_targetingID", "m_forEntity", "m_scriptedModifier"}},
		{"STUStatescriptStateTargetSelectorRange", "request", nil},
		{"STUStatescriptStatePathGoal_CapturePoint", "behaviour", []string{"m_maxPreference"}},
		{"STUStatescriptStateSuspendAIPerception", "request", []string{"m_onEntity"}}, // Change an entity: its entity
	} {
		spec, ok := ai.Spec(c.class)
		if !ok || spec.Kind != c.kind || !slices.Contains(aiStateClasses, c.class) {
			t.Errorf("%s: in the family %v, kind %q (want %q), registered %v", c.class, ok, spec.Kind, c.kind, slices.Contains(aiStateClasses, c.class))
		}
		for _, in := range c.ins {
			if !slices.Contains(spec.Ins, in) {
				t.Errorf("%s: config %v lacks %s", c.class, spec.Ins, in)
			}
		}
	}
}

// The bot preferences (mt12): STUStatescriptStateMoveMutatorAvoidEdges, STUStatescriptStateMoveMutatorBoidSeparation and STUStatescriptStateMoveMutatorSineWave share the client begin (it files a
// preference built from the config with the entity's AI component), slot 25 (refresh) and end
// (withdraw), and nothing in them writes a var or sends, so each is a request whose config the engine's AI reads; m_weight is
// hash 9CDDC24D in both preferences (scriptedit text {m_weight}), m_width is 600E3C59's 5DC5168B (read_slots.csv).
func TestTheBotPreferencesAreAIRequests(t *testing.T) {
	t.Parallel()
	ai := scripttest.Names().AI()
	for class, ins := range map[string][]string{
		"STUStatescriptStateMoveMutatorAvoidEdges":     {"m_lookaheadDistance", "m_width", "m_weight", "m_updateBotPositionDiff", "m_updateRate"},
		"STUStatescriptStateMoveMutatorBoidSeparation": {"m_maxDistanceToNeighbors", "m_weight"},
		"STUStatescriptStateMoveMutatorSineWave":       {"m_amplitude", "m_frequency", "m_phaseDegrees"},
	} {
		spec, ok := ai.Spec(class)
		if !ok || spec.Kind != "request" || !slices.Contains(aiStateClasses, class) {
			t.Errorf("%s: in the family %v, kind %q, registered %v", class, ok, spec.Kind, slices.Contains(aiStateClasses, class))
			continue
		}
		if !slices.Equal(spec.Ins, ins) {
			t.Errorf("%s: config %v, want %v", class, spec.Ins, ins)
		}
	}
}

// The bot behaviour STUStatescriptStateAIOrientationMouseSimulation (mt14): client begin (class slot 12) resolves m_bodyEntity (+0xe8) and files a
// behaviour record with the target entity's AI component, end withdraws it; nothing in slots
// 12/24/55 writes a var or sends, so it is a behaviour whose config the engine's AI reads.
func TestTheBotBehaviourCF8C7CC5IsAnAIBehaviour(t *testing.T) {
	t.Parallel()
	spec, ok := scripttest.Names().AI().Spec("STUStatescriptStateAIOrientationMouseSimulation")
	if !ok || spec.Kind != "behaviour" || !slices.Contains(aiStateClasses, "STUStatescriptStateAIOrientationMouseSimulation") {
		t.Fatalf("in the family %v, kind %q, registered %v", ok, spec.Kind, slices.Contains(aiStateClasses, "STUStatescriptStateAIOrientationMouseSimulation"))
	}
	if !slices.Equal(spec.Ins, []string{"m_bodyEntity"}) {
		t.Errorf("config %v, want [m_bodyEntity]", spec.Ins)
	}
}

// The bot stage STUStatescriptStateDisableRagdollReset (mt14): client begin increments the counter +0x4ec of the entity's AI component (
// type mask) and end decrements it; no field, no var writer or sender: a marker.
func TestTheBotStage064D4DE7IsAnAIMarker(t *testing.T) {
	t.Parallel()
	spec, ok := scripttest.Names().AI().Spec("STUStatescriptStateDisableRagdollReset")
	if !ok || spec.Kind != "marker" || len(spec.Ins) != 0 || !slices.Contains(aiStateClasses, "STUStatescriptStateDisableRagdollReset") {
		t.Fatalf("in the family %v, kind %q, config %v, registered %v", ok, spec.Kind, spec.Ins, slices.Contains(aiStateClasses, "STUStatescriptStateDisableRagdollReset"))
	}
}

// Catches: the formation preference left out of the factory, so the Trooper's controller 0x102F n87 never made the request whose
// maths driver.MoveMutators ports. The client's class begins as the mt12 preferences do and its
// request builder reads m_ignoreBeyondDistance (+0x108) and m_leader (+0x110).
func TestTheFormationPreferenceIsAnAIRequest(t *testing.T) {
	t.Parallel()
	const class = "STUStatescriptStateMoveMutatorFormation"
	spec, ok := scripttest.Names().AI().Spec(class)
	if !ok || spec.Kind != "request" || !slices.Contains(aiStateClasses, class) {
		t.Fatalf("in the family %v, kind %q, registered %v", ok, spec.Kind, slices.Contains(aiStateClasses, class))
	}
	if !slices.Equal(spec.Ins, []string{"m_ignoreBeyondDistance", "m_leader"}) {
		t.Errorf("config %v, want [m_ignoreBeyondDistance m_leader]", spec.Ins)
	}
}
