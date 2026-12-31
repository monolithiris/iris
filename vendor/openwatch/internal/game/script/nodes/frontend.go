// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/runtime"

	"openwatch/internal/game/stu/stuname"
)

// frontendActions are the menu / front-end actions whose stock evaluator (slot 10) only calls the client's own managers
// and writes no graph variable, so on the server they only go on through m_outPlug:
// - STUStatescriptActionUXSetNewPlayerState "Set two modes": manager +0x238, (&m_state byte, m_setState int) builds a message.
// - STUStatescriptActionUXDisconnect "Set switches": evaluates m_fromInstance/m_fromLobby/m_exitApp/m_clearActiveUser, hands them to a manager.
// - STUStatescriptActionCustomGameAction "End": manager +0x220, (m_action).
// - STUStatescriptActionUXLobbyJoinMatchmakingRuleset "Join a queue": m_rulesetQueue to.
// - STUStatescriptActionUXLobbyCreateCustomGame "Name the game": four text/config fields to the custom-game front end.
// - STUStatescriptActionUXLobbyBNetLegalSubmit, STUStatescriptActionUXLobbyCancelMatchmaking, STUStatescriptActionUXLobbyBNetStartLoginFlow ("Action without settings"): one manager call each.
// - STUStatescriptActionUXLobbyShowStoreUI "Open the store" (no own evaluator in the catalog; m_productId only).
// - STUStatescriptActionUXMarkAllHeroUnlocksSeen "Equip a cosmetic": m_optionalUnlocks to the client manager.
// - STUStatescriptActionUXCopyStringToClipboard "Copy a code": m_string to the platform object.
// - STUStatescriptActionUXSaveCustomGame "Read typed text": m_settingsName/m_settingsSlot/m_optionalLinkCode to the client managers (
// ); it calls none of the state's variable writers (0x1b72xxx).
var frontendActions = []string{
	stuname.STUStatescriptActionUXSetNewPlayerState, stuname.STUStatescriptActionUXDisconnect, stuname.STUStatescriptActionCustomGameAction, stuname.STUStatescriptActionUXLobbyJoinMatchmakingRuleset, stuname.STUStatescriptActionUXLobbyCreateCustomGame,
	stuname.STUStatescriptActionUXLobbyBNetLegalSubmit, stuname.STUStatescriptActionUXLobbyCancelMatchmaking, stuname.STUStatescriptActionUXLobbyBNetStartLoginFlow, stuname.STUStatescriptActionUXLobbyShowStoreUI,
	stuname.STUStatescriptActionUXMarkAllHeroUnlocksSeen, stuname.STUStatescriptActionUXCopyStringToClipboard, stuname.STUStatescriptActionUXSaveCustomGame,
}

// frontendStates are front-end states with no server part:
// - STUStatescriptStateUXLobbyBNetLegal "Show a menu link" (m_allLegalsAccepted, a UI link).
// - STUStatescriptStateForceSceneHighLOD "Screen-side stage": begin, end and slot 25 are the empty; own slots 56/57 only.
// - STUStatescriptStateUXDisableToggleUX "Mission stage": begin takes a handle from the client manager into
// +0x1c0, end lets it go.
//
// STUStatescriptStateUXCustomGameSaveSettings and STUStatescriptStateUXRankedWelcomeDialog are presenter children (uxchildren.go): their
// begin publishes the presenter's m_out_ViewModelHandle handle, which the server keeps.
var frontendStates = []string{stuname.STUStatescriptStateUXLobbyBNetLegal, stuname.STUStatescriptStateForceSceneHighLOD, stuname.STUStatescriptStateUXDisableToggleUX}

// registerFrontend models the front-end classes no other file models: actions follow m_outPlug, states are the base state.
func registerFrontend(r *runtime.Registry) {
	for _, class := range frontendActions {
		if !r.Models(class) {
			r.Handler(followOutOnly, class)
		}
	}
	for _, class := range frontendStates {
		if !r.Models(class) {
			r.State(func(s *runtime.State) runtime.Hooks { return &PresentationState{Base: runtime.Base{State: s}} }, class)
		}
	}
}
