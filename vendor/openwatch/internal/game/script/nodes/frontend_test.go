// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a front-end class (sg2: Set two modes, Set switches, End, Join a queue, Name the game, Open the store, the three
// "Action without settings", Show a menu link) left unmodelled or not going on through m_outPlug, and "When a button is
// pressed" (STUStatescriptStateLogicalButtonClientOnly) not registering as a button listener at its begin or failing on its button's edges. Runs every
// such node of every real graph that holds one; >= 3 graphs per group.
func TestFrontendAndButtonPressedRunOnRealGraphs(t *testing.T) {
	t.Parallel()
	front := map[string]bool{}
	for _, c := range []string{stuname.STUStatescriptActionUXSetNewPlayerState, stuname.STUStatescriptActionUXDisconnect, stuname.STUStatescriptActionCustomGameAction, stuname.STUStatescriptActionUXLobbyJoinMatchmakingRuleset, stuname.STUStatescriptActionUXLobbyCreateCustomGame,
		stuname.STUStatescriptActionUXLobbyBNetLegalSubmit, stuname.STUStatescriptActionUXLobbyCancelMatchmaking, stuname.STUStatescriptActionUXLobbyBNetStartLoginFlow, stuname.STUStatescriptActionUXLobbyShowStoreUI, stuname.STUStatescriptStateUXLobbyBNetLegal,
		stuname.STUStatescriptActionUXMarkAllHeroUnlocksSeen, stuname.STUStatescriptActionUXCopyStringToClipboard, stuname.STUStatescriptActionUXSaveCustomGame, stuname.STUStatescriptStateForceSceneHighLOD, stuname.STUStatescriptStateUXDisableToggleUX, stuname.STUStatescriptStateUXCustomGameSaveSettings, stuname.STUStatescriptStateUXRankedWelcomeDialog} {
		front[c] = true
	}
	reg := nodes.New()
	for class := range front {
		if !reg.Models(class) {
			t.Fatalf("%s has no model", class) // most sit in front-end 058 graphs the hero store does not hold
		}
	}
	store := scripttest.Graphs(t)
	frontGraphs, buttonGraphs := map[int]bool{}, map[int]bool{}
	seen := map[string]bool{}
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || (!front[n.Class] && n.Class != stuname.STUStatescriptStateLogicalButtonClientOnly) {
				continue
			}
			if !reg.Models(n.Class) {
				t.Fatalf("graph %d node %d: %s has no model", index, n.Pos, n.Class)
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &castWorld{}, Registry: reg, Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatalf("graph %d: %v", index, err)
			}
			c.RunFrame(0, nil)
			seen[fmt.Sprintf("%s co=%v", n.Class, n.ClientOnly)] = true
			switch {
			case n.Class == stuname.STUStatescriptStateLogicalButtonClientOnly && n.IsState() && n.State >= 0:
				s := inst.State(n.State)
				s.Begin(0)
				if got := fmt.Sprintf("%T", s.H); got != "*nodes.buttonPressed" {
					t.Fatalf("graph %d node %d: "+stuname.STUStatescriptStateLogicalButtonClientOnly+" runs as %s", index, n.Pos, got)
				}
				if !slices.Contains(inst.ButtonListeners, s) {
					t.Fatalf("graph %d node %d: begun "+stuname.STUStatescriptStateLogicalButtonClientOnly+" is not a button listener", index, n.Pos)
				}
				if p := s.H.Payload(); p["button"].(int) < 0 {
					t.Fatalf("graph %d node %d: "+stuname.STUStatescriptStateLogicalButtonClientOnly+" has no button (fields %v)", index, n.Pos, n.Fields)
				}
				var edges []runtime.Edge
				for b := 0; b < 96; b++ {
					edges = append(edges, runtime.Edge{Button: b, Pressed: true})
				}
				c.RunFrame(1, edges)
				for i := range edges {
					edges[i].Pressed = false
				}
				c.RunFrame(2, edges)
				buttonGraphs[index] = true
			case n.IsState() && n.State >= 0:
				s := inst.State(n.State)
				s.Begin(0)
				if _, ok := s.H.(*nodes.PresentationState); !ok {
					t.Fatalf("graph %d node %d: %s begins as %T", index, n.Pos, n.Class, s.H)
				}
				frontGraphs[index] = true
			case !n.IsState():
				if !inst.RunNode(n, nil) {
					t.Fatalf("graph %d node %d %s: took no path", index, n.Pos, n.Class)
				}
				frontGraphs[index] = true
			}
		}
	}
	if len(frontGraphs) < 3 || len(buttonGraphs) < 3 {
		t.Fatalf("front-end nodes ran in %d graphs, "+stuname.STUStatescriptStateLogicalButtonClientOnly+" in %d (want >= 3 each); classes %v", len(frontGraphs), len(buttonGraphs), seen)
	}
	t.Logf("classes %v, front-end graphs %d, button-pressed graphs %d", seen, len(frontGraphs), len(buttonGraphs))
}
