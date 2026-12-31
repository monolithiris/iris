// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import "openwatch/internal/game/script/runtime"

// uxPresenterChildren are the front-end / HUD screens whose stock class is a STUStatescriptStateUXPresenter child (own fields
// from +0x148, after the presenter's m_out_ViewModelHandle at +0x140) and whose begin is the presenter's own begin: it links
// m_out_ViewModelHandle to the handle {kind 4, instance, state, 0} through, as for the presenter itself (cosmeticEntity). Their
// end is the presenter's or a screen end that only adds the client manager's or the UI's work around it
// ; slot 25 is the presenter's, and their own slots
// (57 and up, some 14-18) are UI view hooks that call none of the state's variable writers, the var-op
// family or the message senders.
var uxPresenterChildren = []string{
	"STUStatescriptStateUXPOTGCam",                          // Play of the Game overlay
	"STUStatescriptStateUXConsoleLoadPreferences",           // Loading status
	"STUStatescriptStateUXConsoleStartScreen",               // Show the version
	"STUStatescriptStateUXLobbyBNetAuthenticator",           // Authenticator screen
	"STUStatescriptStateUXReportPlayerCategory",             // Report a player
	"STUStatescriptStateUXLobbyBNetLoginCredentials",        // Login screen
	"STUStatescriptStateUXLobbyBNetCaptcha",                 // Captcha screen
	"STUStatescriptStateUXCustomGameSettingsSingleHero",     // Custom game hero settings
	"STUStatescriptStateUXLobbyShowModeSplashScreen",        // Screen stage
	"STUStatescriptStateUXCustomGameSettingsScripting",      // Custom game settings page
	"STUStatescriptStateUXLobbyPlayCardRankedViewSecondary", // Queue card
	"STUStatescriptStateUXLobbyPlayCardRankedView",          // Queue cards
	"STUStatescriptStateUXCustomGameScreen",                 // Menu layer
	"STUStatescriptStateUXCustomGameBrowserFilter",          // Screen stage
	"STUStatescriptStateUXKillCamOverlay",                   // Respawn screen
	"STUStatescriptStateUXLobbyRankedDetails",               // Queue card
	"STUStatescriptStateUXEndorsementsRewards",              // Screen stage
	"STUStatescriptStateUXMenuControlsSettings",             // Controls options
	"STUStatescriptStateUXSimpleCheckout",                   // Purchase screen
	"STUStatescriptStateUXMenuSocialSettings",               // Social options
	"STUStatescriptStateUXMenuLinkAccountSettings",          // Link account options
	"STUStatescriptStateUXCustomGameSettingsModes",          // Custom game mode settings
	// mt5: same begin / slot 25. Their own slots call and
	// , which mt4 skipped as variable writers: appends a client-manager pointer
	// (+0x9d0) to the instance's list at +0x148+0x18 when +0x1b3 is set, and forwards the state to the instance at +0x78
	// ; neither reaches the variable write path (mt5).
	"STUStatescriptStateUXCustomGameSettingsPresets",      // Custom game settings page
	"STUStatescriptStateUXCustomGameSettingsUserSettings", // Custom game settings page
	"STUStatescriptStateUXCustomGameDetails",              // STUStatescriptStateUXCustomGameDetails
	// mt6: same begin / end behaviour; inspection of every own
	// slot finds no variable writer, var-op or message sender. Not
	// added: 82811BF6, 8FD62912 and FE50BBFC.
	"STUStatescriptStateUXHighlightErrorDialog",         // Saving error
	"STUStatescriptStateUXCustomGameSettingsLobby",      // Custom game lobby settings
	"STUStatescriptStateUXCustomGameSettingsHeroRoster", // Custom game settings page
	"STUStatescriptStateUXHighlightsRecordDialog",       // Highlight settings
	"STUStatescriptStateUXVoiceChat",                    // Social menu
	"STUStatescriptStateUXCustomGameSettingsHeroes",     // Custom game settings page
	"STUStatescriptStateUXCustomGameSettingsSingleMode", // Custom game mode settings
	"STUStatescriptStateUXLobbyBlizzardInventoryScreen", // Waiting screen
	"STUStatescriptStateUXHighlightRenameDialog",        // Highlight name
	"STUStatescriptStateUXMenuOptions",                  // Escape menu
	"STUStatescriptStateUXCustomGameSettingsMaps",       // Custom game settings page
	"STUStatescriptStateUXCustomGameSettings",           // Settings summary
	"STUStatescriptStateUXMenuGamePlaySettings",         // Gameplay options
	// vq27: begin, end; slot 25 calls the presenter's then UI widgets (
	//); own slots 57, 58 / 66 (config reads, UI).
	"STUStatescriptStateUXMatchPlayer", // Show a player card
	// s22: the Ok / Cancel dialog: begin, end, slot 25; slot 66 reads its
	// config for the view, slot 58 the presenter's. Its slot 18 is the UI
	// command handler: command 0D8:609A CancelCommand follows the plugs at +0x158 then +0x160, 0D8:6521 OkCommand +0x150 then
	// +0x160, then ends the state (vt+0x138). HYPOTHESIS: those commands come from the client's own UI only, so the server's
	// copy never follows them (the 111 server-run instances of the sort2 census keep the screen on until their parent ends it).
	"STUStatescriptStateUXDialogBoxPresenter", // Show on screen (Ok / Cancel dialog)
	// sc1: two more presenter children and two dialog children (slot 18 the
	// dialog's, end, slot 25; 9EED9FD8 begins, A4368A1E, which publishes the
	// same handle and watches a global variable for the view). Own slots: 0A7690BB 58
	// , CB6C0ED7 58, 9EED9FD8 57 / 66: UI view work, no variable writer, var-op, sender,
	// finish or plug follow among their callees (decomp.sh, sc1).
	"STUStatescriptStateUXEndOfMatchGroupUp",      // End of match group up
	"STUStatescriptStateUXScreenSpaceAngle",       // Screen-space angle marker
	"STUStatescriptStateUXCustomGameSaveSettings", // Text entry screen
	"STUStatescriptStateUXRankedWelcomeDialog",    // Confirm dialog
}

// registerUXChildren models the presenter children no other file models as the presenter is modelled.
func registerUXChildren(r *runtime.Registry) {
	for _, class := range uxPresenterChildren {
		if r.Models(class) {
			continue
		}
		r.State(func(s *runtime.State) runtime.Hooks {
			return &cosmeticEntity{Base: runtime.Base{State: s}, kind: 4, field: "m_out_ViewModelHandle"}
		}, class)
	}
}
