// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"strconv"
	"strings"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// ParseWithheld reads a list of `graph:state` pairs, graph in hex, separated by commas (`none` for none): states the
// server runs but keeps from the client. It is for finding which state of a graph does harm on the client (a black
// screen) without a code change.
func ParseWithheld(text string) map[[2]int]bool {
	found := map[[2]int]bool{}
	for _, item := range strings.Split(text, ",") {
		graphText, stateText, _ := strings.Cut(strings.TrimSpace(item), ":")
		graph, err1 := strconv.ParseInt(strings.TrimPrefix(strings.ToLower(graphText), "0x"), 16, 64)
		state, err2 := strconv.Atoi(stateText)
		if err1 == nil && err2 == nil {
			found[[2]int{int(graph), state}] = true
		}
	}
	return found
}

// TrustedNative reports whether the server's answer to a world config var is the client's for a human player's own
// body (computed, or answered null/false). A BooleanSwitch that reads any other one is uncertain and is not sent.
func TrustedNative(class string) bool {
	if strings.HasSuffix(class, runtime.HeldSuffix) { // asked of an entity the owner's client holds: its answer is ours (runtime.heldNatives)
		return true
	}
	switch class {
	case "STUConfigVarGetLocalPlayerPossessedView", // GetLocalPlayerPossessedView: the body
		"STUConfigVarGetThrottle",               // GetThrottle: the command's throttles
		"STUConfigVarGetGameMode",               // GetGameMode: the match's mode
		"STUConfigVarIsGameModeLegacy",          // always false
		"STUConfigVarIsInTutorialMode",          // false
		"STUConfigVarGetMasterEntity",           // the game mode's settings: no ability or weapon is turned off in our modes (the mode entity when the mode runs from its graph)
		"STUConfigVarGetPrimaryPossessorEntity", // Sprint's #2333: IsEntityAIBot(the possessor) false for a player ...
		"STUConfigVarAIIsPathFollowing",         // ... GetPrimaryPossessorEntity ...
		"STUConfigVarGetPrimaryPossessedEntity", // an entity's pawn: component 44 as the match sends it to the player's own client
		"STUConfigVarGetEntityViewTarget",       // an entity's view target: component 44 as the match sends it, the spectator camera's free cam test (055A n50)
		"STUConfigVarGetEntityVelocityVector",   // the body's own velocity: the client's evaluator reads its own mover's (roles trusted_native.entity_velocity)
		"STUConfigVarIsEntityAIBot",             // ... AIIsPathFollowing: unused for a player
		"STUConfigVarGetEquippedUnlock",         // the unlock in a slot of the player's component 65, which the match sends (roles trusted_native.equipped_unlock)
		"STUConfigVarDoesUnlockHaveTag",         // whether that unlock lists a target tag, from the install's unlock data (roles trusted_native.unlock_has_tag)
		// the barred way down from a point: the body's place and the map's barred volumes, both
		// the client's; not sent, Meteor Strike's 0xC51 n109 went off at every C = 1 frame (barredBelowNative, meteor_barred_test)
		"STUConfigVarIsAboveKillVolume",
		// HasTag, from definition tags and ApplyTargetTags states as the
		// server keeps them. Withheld, Moira's 0xF76 n55/n204 left their sent children on past n58's abort, so her grasp ray
		// n69 baked a floor hit (rayprobe 2026-11-18); sent, the Moira/Orisa/Symmetra rows showed no flip of any such switch
		"STUConfigVarDoesEntityHaveTag":
		return true
	}
	return false
}

// PolledSwitch reports whether a state class re-checks a condition the world answers.
func PolledSwitch(class string) bool {
	return class == "STUStatescriptStateBooleanSwitch" || class == stuname.STUStatescriptStateSwitch
}
