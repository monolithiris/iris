// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a presentation-only class of the role table (evidence CODE) that the server leaves unmodelled ("has no model"), a
// presentation state that begins as something else than the base state's behaviour, and a presentation action that does not
// go on through m_outPlug. Runs the nodes on the real hero graphs (states begun, actions run), three or more graphs each.
func TestPresentationRolesRunOnRealHeroGraphs(t *testing.T) {
	t.Parallel()
	pres := map[string]bool{}
	tab := roles.Default()
	for _, m := range tab.Members("presentation") {
		if strings.Contains(tab.Roles[m.Role].Evidence, "CODE") {
			pres[m.Class] = true
		}
	}
	reg := nodes.New()
	store := scripttest.Graphs(t)
	states, actions := map[int]bool{}, map[int]bool{}
	classes := map[string]bool{}
	for _, guid := range store.BodyGUIDs() {
		body := store.Bodies()[guid]
		indexes := append([]int(nil), body.Weapons...)
		for _, bg := range body.Graphs {
			indexes = append(indexes, bg.Graph)
		}
		for _, index := range indexes {
			g := store.Graph(index)
			if g == nil {
				continue
			}
			for _, n := range g.Nodes {
				if n == nil || !pres[n.Class] || n.ClientOnly {
					continue
				}
				if !reg.Models(n.Class) {
					t.Fatalf("%s graph %d node %d: presentation class %s has no model", body.Name, index, n.Pos, n.Class)
				}
				c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &castWorld{}, Registry: reg, Graphs: store})
				inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
				if err != nil {
					t.Fatalf("%s graph %d: %v", body.Name, index, err)
				}
				c.RunFrame(0, nil)
				if n.IsState() && n.State >= 0 {
					s := inst.State(n.State)
					s.Begin(0)
					if _, ok := s.H.(*nodes.PresentationState); !ok {
						continue // another file models the class with its own behaviour
					}
					states[index] = true
				} else if !n.IsState() {
					if !inst.RunNode(n, nil) {
						t.Fatalf("%s graph %d node %d %s: took no path", body.Name, index, n.Pos, n.Class)
					}
					actions[index] = true
				}
				classes[n.Class] = true
			}
		}
	}
	if len(states) < 3 || len(actions) < 3 {
		t.Fatalf("ran presentation states in %d graphs, actions in %d (want >= 3 each)", len(states), len(actions))
	}
	t.Logf("presentation classes run: %d; state graphs %d, action graphs %d", len(classes), len(states), len(actions))
}

// Catches: the mt3 local-view classes (Spectator camera 75BCC7F3, Set a switch 329A38B2, Change an entity 680F6816, End for an entity
// 8F9DAB7E) left unmodelled, and the front-end actions that only call the client manager; their client code only touches
// the local player's view or local services, so the server models them as presentation.
func TestLocalViewClassesArePresentation(t *testing.T) {
	t.Parallel()
	reg := nodes.New()
	for _, c := range []string{stuname.STUStatescriptStateSpectatorCamera, stuname.STUStatescriptActionSpectateSelf, stuname.STUStatescriptActionUnhideEntity, "STUStatescriptActionHideEntity",
		stuname.STUStatescriptActionUXLoginFlowReset, stuname.STUStatescriptActionSendLootBoxBIInfo, stuname.STUStatescriptActionDismissHighlight, stuname.STUStatescriptActionUXOpenURL, stuname.STUStatescriptActionSetSeenRankedRulesetRewards, stuname.STUStatescriptActionUXLobbyDevLogin, stuname.STUStatescriptActionUXLobbyLeaveCustomGame, stuname.STUStatescriptActionUXLobbyJoinCustomGame, stuname.STUStatescriptActionUXReportCustomGameLink, stuname.STUStatescriptActionSetLocalPPlayerSetting} {
		if !reg.Models(c) {
			t.Fatalf("%s has no model", c)
		}
	}
}

// Catches: a presentation role registered with the base behaviour that the registry does not flag as a stub (the client's
// implementation list would count it as modelled), and a modelled class flagged as one.
func TestPresentationRolesAreFlaggedStub(t *testing.T) {
	t.Parallel()
	reg := nodes.New()
	stubs := 0
	for _, c := range reg.Classes() {
		if reg.Stub(c) {
			stubs++
			if _, ok := reg.Factory(c)(&runtime.State{}).(*nodes.PresentationState); !ok && reg.Factory(c) != nil {
				t.Errorf("%s is flagged stub but its state is not a PresentationState", c)
			}
		}
	}
	if stubs == 0 {
		t.Fatal("no class flagged stub: registerPresentationRoles registers some")
	}
	if reg.Stub("STUStatescriptEntry") {
		t.Error("the entry class is modelled, not a stub")
	}
}

// Catches: a class of readStates (stock code read, no server work) left a stub or modelled as something else than ReadState.
func TestReadStatesAreModelledNotStub(t *testing.T) {
	t.Parallel()
	reg := nodes.New()
	for _, c := range []string{"STUStatescriptStateDataFlowMapping", "STUStatescriptStateClientOnlyController", "STUStatescriptStatePopulateTips", "STUStatescriptStateForceSyncVars", "STUStatescriptStateSoundImportanceThreat", "STUStatescriptStateOverrideModelLook", "STUStatescriptStateAimSpeed", "STUStatescriptStatePublishGlobalDataFlow", "STUStatescriptStateGlobalSound", "STUStatescriptStateAnimatedCamera", "STUStatescriptStateOwnerPhysicsGravityScalar", "STUStatescriptStateCamera3P", "STUStatescriptStateCameraTransform", "STUStatescriptStateOverrideVoiceDef", "STUStatescriptStateBeamEffect", "STUStatescriptDisableGyroUntilIronsight", "STUStatescriptStateDetachFirstPerson", "STUStatescriptStateContactSet", "STUStatescriptStateModifyThrottle", "STUStatescriptStateOverrideContactSet", "STUStatescriptStateOverrideFoleySet",
		"STUStatescriptStateCameraLookAt", "STUStatescriptStateSpectatorCamera", "STUStatescriptStateForceSoundImportance", "STUStatescriptStateSuppressLowHealthEffect"} {
		if !reg.Models(c) || reg.Stub(c) {
			t.Errorf("%s: modelled %v stub %v, want modelled and no stub", c, reg.Models(c), reg.Stub(c))
			continue
		}
		if _, ok := reg.Factory(c)(&runtime.State{}).(*nodes.ReadState); !ok {
			t.Errorf("%s is not a ReadState", c)
		}
	}
}

// Catches: a node on the second branch (m_clientOnlySubgraphPlug) of STUStatescriptStateClientOnlyController that is not client-only. The stock client runs that
// plug from its own slots 56/57 while the server's model (ReadState) does not follow it: right only while every node it links
// is one the server's node filter skips. Every graph of the install.
func TestStageSecondBranchLinksOnlyClientNodes(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	nodesSeen, links := 0, 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != "STUStatescriptStateClientOnlyController" {
				continue
			}
			nodesSeen++
			plug, ok := n.Field("m_clientOnlySubgraphPlug").(data.Object)
			if !ok || !graph.IsPlug(plug) {
				continue
			}
			for _, link := range graph.LinksOf(plug) {
				target := g.Node(link.Pos)
				if link.Pos < 0 || target == nil {
					continue
				}
				links++
				if !target.ClientOnly {
					t.Errorf("graph %04X node %d: m_clientOnlySubgraphPlug links node %d %s, which is not client-only", index, n.Pos, target.Pos, target.Class)
				}
			}
		}
	}
	if nodesSeen < 100 || links < 100 {
		t.Fatalf("read %d STUStatescriptStateClientOnlyController nodes, %d links (want >= 100 each)", nodesSeen, links)
	}
	t.Logf("%d nodes, %d links, all client-only", nodesSeen, links)
}

// Catches: a variable of STUStatescriptStateForceSyncVars's m_vars ("Send values from the server") that its graph does not sync. The client never
// makes the class (no impl record; the codec has no payload), so the variables reach it through the graph's own m_syncVars,
// which the server sends whatever the state: right only while every listed variable is one of them. Every graph of the install.
func TestSendValuesStateListsOnlySyncedVariables(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	nodesSeen, listed := 0, 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != "STUStatescriptStateForceSyncVars" || n.ClientOnly {
				continue
			}
			nodesSeen++
			for _, v := range data.Lst(n.Field("m_vars")) {
				ref, ok := expr.Lvalue(v)
				if !ok {
					t.Errorf("graph %04X node %d: m_vars entry %v is no variable", index, n.Pos, v)
					continue
				}
				listed++
				if !slices.ContainsFunc(g.SyncVars, func(s graph.SyncVar) bool { return s.Var == ref.ID && s.Scope == ref.Scope }) {
					t.Errorf("graph %04X node %d: m_vars lists %v, which the graph does not sync", index, n.Pos, ref)
				}
			}
		}
	}
	if nodesSeen < 30 || listed < 30 {
		t.Fatalf("read %d STUStatescriptStateForceSyncVars nodes, %d listed variables (want >= 30 each)", nodesSeen, listed)
	}
	t.Logf("%d nodes, %d listed variables, all synced by their graph", nodesSeen, listed)
}

// Catches: a node of STUStatescriptActionGlobalSound (play an effect) that the server runs with no remote-sync index. The server keeps that the
// action ran (playEffect -> KeepPlay) for the RM item that tells the other clients to play it; a node without one would be
// kept for nothing. Every graph of the install.
func TestPlayEffectActionsTheServerRunsHaveARemoteIndex(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	run := 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != "STUStatescriptActionGlobalSound" || n.ClientOnly {
				continue
			}
			run++
			if n.Remote < 0 {
				t.Errorf("graph %04X node %d: STUStatescriptActionGlobalSound has no remote-sync index", index, n.Pos)
			}
		}
	}
	if run < 30 {
		t.Fatalf("read %d STUStatescriptActionGlobalSound nodes the server runs (want >= 30)", run)
	}
	if reg := nodes.New(); reg.Stub("STUStatescriptActionGlobalSound") {
		t.Error("STUStatescriptActionGlobalSound is still a stub")
	}
}

// Catches: a read action (readActions: its stock execute was read and does no server work) left flagged stub or unmodelled.
func TestReadActionsAreModelledNotStub(t *testing.T) {
	t.Parallel()
	r := nodes.New()
	for _, c := range []string{"STUStatescriptActionCancelToggleCrouch", "STUStatescriptActionBlockRewinding", "STUStatescriptActionRestartAnim", "STUStatescriptActionPauseAnim",
		"STUStatescriptActionSpectateSelf", "STUStatescriptActionSetLocalPPlayerSetting", "STUStatescriptActionCancelCustomSpectatorOptions",
		"STUStatescriptActionRestoreCustomSpectatorOptionsToDefaults", "STUStatescriptActionReplayTogglePause", "STUStatescriptActionSaveCameraBookmark"} {
		if !r.Models(c) || r.Stub(c) {
			t.Errorf("%s: modelled %v, stub %v", c, r.Models(c), r.Stub(c))
		}
	}
}
