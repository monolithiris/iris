// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

// viewerClasses are the config var classes whose answer is the local player's own on each client: the client's evaluator starts
// from ctx vt+0x40 (the local player) or the client's settings, so every client answers them for itself.
// - LocalViewClass STUConfigVarGetLocalPlayerPossessedView and LocalTeamClass STUConfigVarGetLocalPlayerPossessedViewTeam: the local player's view and its team.
// - STUConfigVarIsEntityPossessedByLiveGameLocalPlayer and STUConfigVarIsEntityViewedFirstPerson: whether an entity is the one the local player views / watches.
// - STUConfigVarShouldApplyConsoleBalanceAdjustments, STUConfigVarGetLocalPlayerPrimaryPossessable, STUConfigVarGetCosmeticEntity: flags of the local player.
// - STUConfigVarGetLocalPlayer: the local player's controller entity; STUConfigVarGetLocalPlayer1PEntity: the entity the local player's view holds;
// STUConfigVarIsCurrentInstanceOfType: a state of the local view against an enum.
// - PlayerSettingClass STUConfigVarGetLocalPPlayerSetting and STUConfigVarBacklitColor: the local player's settings.
var viewerClasses = map[string]bool{
	LocalViewClass: true,
	LocalTeamClass: true,
	"STUConfigVarIsEntityPossessedByLiveGameLocalPlayer": true,
	"STUConfigVarIsEntityViewedFirstPerson":              true,
	"STUConfigVarShouldApplyConsoleBalanceAdjustments":   true,
	"STUConfigVarGetLocalPlayerPrimaryPossessable":       true,
	"STUConfigVarGetCosmeticEntity":                      true,
	"STUConfigVarGetLocalPlayer":                         true,
	"STUConfigVarGetLocalPlayer1PEntity":                 true,
	"STUConfigVarIsCurrentInstanceOfType":                true,
	PlayerSettingClass:                                   true,
	"STUConfigVarBacklitColor":                           true,
}

// ViewerClass reports whether a config var class answers for the local player of the client that evaluates it.
func ViewerClass(class string) bool { return viewerClasses[class] }

// ReadsViewer reports whether a config var (a parsed field: maps and lists of maps) reads, anywhere in its tree, a class that each
// client answers for its own local player (ViewerClass): its value then depends on the viewer, and the server's answer is no
// client's. A constant or an expression over the owner's facts and variables reads none.
func ReadsViewer(cfg any) bool {
	switch v := cfg.(type) {
	case map[string]any:
		if class, _ := v["$"].(string); viewerClasses[class] {
			return true
		}
		for _, item := range v {
			if ReadsViewer(item) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if ReadsViewer(item) {
				return true
			}
		}
	}
	return false
}
