// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a UX presenter child left unmodelled or modelled as a plain
// presentation state; stock links m_out_ViewModelHandle to the handle {kind 4, instance, state, 0}, so the server keeps that handle as
// for STUStatescriptStateUXPresenter.
func TestUXPresenterChildrenKeepThePresenterHandle(t *testing.T) {
	t.Parallel()
	r := runtime.NewRegistry()
	registerUXChildren(r)
	for _, class := range uxPresenterChildren {
		if !r.Models(class) {
			t.Fatalf("%s has no model", class)
		}
		hooks := r.Factory(class)(&runtime.State{})
		if c, ok := hooks.(*cosmeticEntity); !ok || c.kind != 4 || c.field != stuname.M_out_ViewModelHandle {
			t.Fatalf("%s: hooks %T, want the presenter's handle state (kind 4, "+stuname.M_out_ViewModelHandle+")", class, hooks)
		}
	}
	full := New()
	for _, class := range uxPresenterChildren {
		if !full.Models(class) {
			t.Fatalf("%s has no model in the full registry", class)
		}
	}
}

// Catches: a presenter or dialog child (UXEndOfMatchGroupUp 0A7690BB, UXScreenSpaceAngle CB6C0ED7, UXCustomGameSaveSettings
// 9EED9FD8, UXRankedWelcomeDialog A4368A1E: stock begin /, both publishing the presenter's handle) modelled in the
// full registry as a plain presentation or front-end state, which drops the kind-4 m_out_ViewModelHandle handle.
func TestEveryPresenterChildKeepsTheHandleInTheFullRegistry(t *testing.T) {
	t.Parallel()
	full := New()
	for _, class := range []string{"STUStatescriptStateUXEndOfMatchGroupUp", "STUStatescriptStateUXScreenSpaceAngle", stuname.STUStatescriptStateUXCustomGameSaveSettings, stuname.STUStatescriptStateUXRankedWelcomeDialog} {
		f := full.Factory(class)
		if f == nil {
			t.Fatalf("%s has no state factory", class)
		}
		if c, ok := f(&runtime.State{}).(*cosmeticEntity); !ok || c.kind != 4 || c.field != stuname.M_out_ViewModelHandle {
			t.Fatalf("%s: hooks %T, want the presenter's handle state", class, f(&runtime.State{}))
		}
	}
}

// Catches: an mt4 front-end action of the role table left without a model.
func TestMT4FrontEndActionsArePresentation(t *testing.T) {
	t.Parallel()
	tab := roles.Default()
	reg := New()
	n := 0
	for _, m := range tab.Members("presentation") {
		if !strings.HasSuffix(tab.Roles[m.Role].Evidence, "(mt4)") {
			continue
		}
		n++
		if !reg.Models(m.Class) {
			t.Fatalf("%s has no model", m.Class)
		}
	}
	if n < 50 {
		t.Fatalf("%d mt4 front-end actions in the role table, want 53", n)
	}
}

// TestMT5VarWritingFrontEndClasses: the three presenter children mt4 skipped keep the presenter handle, and the two client-only
// actions that write variables (1D177866 camera, 5F887DF9 hint) are presentation roles with a model.
func TestMT5VarWritingFrontEndClasses(t *testing.T) {
	t.Parallel()
	reg := New()
	for _, c := range []string{stuname.STUStatescriptStateUXCustomGameSettingsPresets, stuname.STUStatescriptStateUXCustomGameSettingsUserSettings, stuname.STUStatescriptStateUXCustomGameDetails, stuname.STUStatescriptActionComputeCameraFit, stuname.STUStatescriptActionPickTip} {
		if !reg.Models(c) {
			t.Fatalf("%s has no model", c)
		}
	}
	tab := roles.Default()
	for _, c := range []string{stuname.STUStatescriptActionComputeCameraFit, stuname.STUStatescriptActionPickTip} {
		found := false
		for _, m := range tab.Members("presentation") {
			if m.Class == c && strings.HasSuffix(tab.Roles[m.Role].Evidence, "(mt5)") {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s is not an mt5 presentation role", c)
		}
	}
	n := 0
	for _, c := range uxPresenterChildren {
		if c == stuname.STUStatescriptStateUXCustomGameSettingsPresets || c == stuname.STUStatescriptStateUXCustomGameSettingsUserSettings || c == stuname.STUStatescriptStateUXCustomGameDetails {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("%d of the 3 mt5 presenter children listed", n)
	}
}

// Catches an mt6 front-end class (own slots and their direct callees work on the client manager and call no
// variable writer, var-op or message sender) left unmodelled: the role table carries it as presentation.
func TestMT6FrontEndClassesArePresentation(t *testing.T) {
	t.Parallel()
	tab := roles.Default()
	reg := New()
	n := 0
	for _, m := range tab.Members("presentation") {
		if !strings.HasSuffix(tab.Roles[m.Role].Evidence, "(mt6)") {
			continue
		}
		n++
		if !reg.Models(m.Class) {
			t.Fatalf("%s has no model", m.Class)
		}
	}
	if n == 0 {
		t.Fatal("no mt6 front-end class in the role table")
	}
}

// TestMT7FrontEndActionsArePresentation: the 28 front-end classes whose own slots and direct callees reach the client
// manager and no var writer / var-op / message sender carry the
// presentation role and are modelled (mt7).
func TestMT7FrontEndActionsArePresentation(t *testing.T) {
	t.Parallel()
	tab := roles.Default()
	reg := New()
	want := strings.Fields("STUStatescriptActionUXLoadCustomGameSettingsLink STUStatescriptActionRoleQueueReadyCheckDecline STUStatescriptActionUXLobbyJoinWaitingRoomRuleset STUStatescriptActionUXAutoSaveCustomGame STUStatescriptActionClearSaveUnsaveReplayRequest STUStatescriptActionClearHotfixingErrors STUStatescriptActionLookingForGroupUpdateCreateParamsFromGroup STUStatescriptActionClearNewHighlightsFlag STUStatescriptActionRequestStoreProducts STUStatescriptActionRestoreCustomSpectatorOptionsToDefaults STUStatescriptActionUXFriendRequest STUStatescriptActionConsumeCelebrationUnlocks STUStatescriptActionUXSetSharedCustomGameOptions STUStatescriptActionUXInviteToParty STUStatescriptActionLookingForGroupCreate STUStatescriptActionClearRequestImportReplayFromLink STUStatescriptStatePauseAFK STUStatescriptActionUXSetHeroPoolSeen STUStatescriptActionUXLobbyClientDrainConfirm STUStatescriptActionUXLobbyJoinWaitingRoomPracticeRange STUStatescriptActionUXLobbyCloneCustomGame STUStatescriptActionLookingForGroupJoin STUStatescriptActionRoleQueueReadyCheckAccept STUStatescriptActionMarkStorePromoSeen STUStatescriptActionClearHighlightErrors STUStatescriptActionRoleQueueClearInfo STUStatescriptActionClearReplayNoteRequest STUStatescriptActionDeleteHighlight STUStatescriptStatePlaySequence")
	got := map[string]bool{}
	for _, m := range tab.Members("presentation") {
		if strings.HasSuffix(tab.Roles[m.Role].Evidence, "(mt7)") {
			got[m.Class] = true
		}
	}
	for _, c := range want {
		if !got[c] {
			t.Fatalf("%s has no mt7 presentation role", c)
		}
		if !reg.Models(c) {
			t.Fatalf("%s has no model", c)
		}
	}
}

// TestMT16ClientLocalClassesArePresentation: the 8 mt16 classes whose own slots act on the local client only (key handle
// , client mode, process counter, highlight recorder, hero preload, console
// /, client-mode request) carry the presentation role and are modelled (mt16).
func TestMT16ClientLocalClassesArePresentation(t *testing.T) {
	t.Parallel()
	tab := roles.Default()
	reg := New()
	got := map[string]bool{}
	for _, m := range tab.Members("presentation") {
		if strings.HasSuffix(tab.Roles[m.Role].Evidence, "(mt16)") {
			got[m.Class] = true
		}
	}
	for _, c := range strings.Fields("STUStatescriptStatePhysicalButtonClientOnly STUStatescriptStateForceClientMode STUStatescriptReplayActiveIntent STUStatescriptStatePlayHighlightReels STUStatescriptStatePreloadHero STUStatescriptActionRunConsoleCommand STUStatescriptStateUXOrbisErrorDialog STUStatescriptAbortReplay") {
		if !got[c] {
			t.Fatalf("%s has no mt16 presentation role", c)
		}
		if !reg.Models(c) {
			t.Fatalf("%s has no model", c)
		}
	}
}

// TestBaseDefaultBotBehaviourIsModelled: STUStatescriptStateAIScaleDesiredDPS has the stock base-default (no own slot), so the
// server models it as the base state (mt7).
func TestBaseDefaultBotBehaviourIsModelled(t *testing.T) {
	t.Parallel()
	reg := New()
	if !reg.Models(stuname.STUStatescriptStateAIScaleDesiredDPS) {
		t.Fatal(stuname.STUStatescriptStateAIScaleDesiredDPS + " has no model")
	}
	if reg.Factory(stuname.STUStatescriptStateAIScaleDesiredDPS) == nil {
		t.Fatal(stuname.STUStatescriptStateAIScaleDesiredDPS + " has no state factory")
	}
}

// TestPushIsModelled: STUStatescriptStateThrottleInDirection is a state of its own.
func TestPushIsModelled(t *testing.T) {
	t.Parallel()
	if New().Factory(pushClass) == nil {
		t.Fatal(stuname.STUStatescriptStateThrottleInDirection + " has no state factory")
	}
}

// TestLeapLaunchIsModelled: STUStatescriptStateLaunchVelocity is a state of its own whose output 0 is
// (to - from) / t - 0.5 * gravity * t + extra and output 1 its length (0 for t <= 0).
func TestLeapLaunchIsModelled(t *testing.T) {
	t.Parallel()
	if New().Factory(leapClass) == nil {
		t.Fatal(stuname.STUStatescriptStateLaunchVelocity + " has no state factory")
	}
	vel, speed := leapLaunch([3]float64{0, 0, 0}, [3]float64{4, 0, 0}, [3]float64{0, -10, 0}, [3]float64{0, 0, 1}, 2)
	if vel != [3]float64{2, 10, 1} || math.Abs(speed-math.Sqrt(105)) > 1e-5 {
		t.Fatalf("launch = %v %v", vel, speed)
	}
	if vel, speed := leapLaunch([3]float64{}, [3]float64{1, 1, 1}, [3]float64{}, [3]float64{}, 0); vel != [3]float64{} || speed != 0 {
		t.Fatalf("t=0 launch = %v %v", vel, speed)
	}
}
