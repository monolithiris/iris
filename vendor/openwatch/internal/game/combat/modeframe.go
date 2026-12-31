// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"openwatch/internal/bits"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/statescript"
	"sort"

	"openwatch/internal/game/guidname"
)

// scoreboardSender is a mode graph and the index (in its m_states) of its StateSendGameMessage that sends the HUD the
// persistent game message 06DF.025 (m_allowSendingToClientOnlySubgraphs = 0): the HUD's graph 0CC9 listens for it and, while it is there, lets
// the scoreboard (01BE) open (its variable 6699, the permission, is false otherwise, and Tab does nothing). Found in the
// original client's graphs, not in the server's data.
type scoreboardSender struct{ graph, state int }

var (
	practiceSender = scoreboardSender{0x13C0, 6}
	controlSender  = scoreboardSender{0x0EC2, 4}
	pvpSender      = scoreboardSender{0x0F4A, 4} // Assault, Escort and Hybrid; the fallback for the other modes
)

// senderOf is the mode's scoreboard sender: the Practice Range's and Control's own, the PvP one for every other mode.
func senderOf(mode uint64) scoreboardSender {
	switch mode {
	case guidname.ModePracticeRange:
		return practiceSender
	case guidname.ModeControl:
		return controlSender
	}
	return pvpSender
}

// RoundPhase is the phase of a PvP match: Assemble, Setup or Playing.
type RoundPhase int

const (
	PhaseAssemble RoundPhase = 1
	PhaseSetup    RoundPhase = 2
	PhasePlaying  RoundPhase = 3
)

// PhaseState returns the state index in the mode graph for the round phase.
// In 0x0F4A: st14 (assemble, 0x701), st16 (setup, 0x702), st18 (playing, 0x694).
// In 0x0EC2: st15 (assemble, 0x701), st17 (setup, 0x702), st19 (playing, 0x694).
func PhaseState(mode uint64, phase RoundPhase) int {
	switch mode {
	case guidname.ModeControl:
		switch phase {
		case PhaseAssemble:
			return 15
		case PhaseSetup:
			return 17
		case PhasePlaying:
			return 19
		}
	case guidname.ModePracticeRange:
		return -1
	default: // 0x0F4A (Assault, Escort, Hybrid)
		switch phase {
		case PhaseAssemble:
			return 14
		case PhaseSetup:
			return 16
		case PhasePlaying:
			return 18
		}
	}
	return -1
}

// ModeFrame sends the game mode's statescript. Practice Range must use an owner (H=1) full
// frame: the client does not execute non-client-only Entry nodes on server-created instances,
// and the 13C0 Entry at position 41 is what starts its 0CB6 child. A remote (H=0) frame of
// 13C0 cannot turn on state 21 because it is not a remote-synced state, leaving the client
// without the 1FC0 elimination UX. Give the client an explicit child instance parented to
// that state, and include the state in the owner's letters. 0CB6's client-only Entries then
// create its 1FC0 (elimination text) and 0DEA (kill feed) children themselves.
//
// Other modes retain their existing remote mode-frame behavior until their own controller
// hierarchy is independently validated. Each call needs a fresh CmFD for the mode entity.
func ModeFrame(encoder *statescript.Encoder, graphs *graph.Store, mode uint64, entityVars map[int]float64, cmfd int, activeStates ...int) (*bits.Writer, error) {
	vars := map[int]statescript.VarWire{}
	for id, value := range entityVars {
		vars[id] = statescript.VarWire{Value: value}
	}
	sender := senderOf(mode)
	modeGraph := graphs.Graph(sender.graph)
	ui := graphs.Graph(ModeUI)
	if modeGraph == nil {
		if ui == nil {
			return nil, fmt.Errorf("no mode graph %04X or UI graph %04X", sender.graph, ModeUI)
		}
		return encoder.RemoteFullFrame([]*statescript.InstanceWire{statescript.NewInstanceWire(1, ui, nil)}, vars, statescript.Graphs{1: ui})
	}

	if mode == guidname.ModePracticeRange {
		if ui == nil {
			return nil, fmt.Errorf("missing Practice Range UI graph %04X", ModeUI)
		}
		// 13C0's state 21 (node at position 40) is the SubScript that starts 0CB6.
		const uiState = 21
		if node := modeGraph.State(uiState); node == nil || node.Class != statescript.SubscriptClass {
			return nil, fmt.Errorf("the Practice Range graph %04X has no UI SubScript at state %d", modeGraph.Index, uiState)
		}
		senderSlot, ok := modeGraph.OwnerSlot(sender.state)
		if !ok {
			return nil, fmt.Errorf("no owner scoreboard state %d", sender.state)
		}
		uiSlot, ok := modeGraph.OwnerSlot(uiState)
		if !ok {
			return nil, fmt.Errorf("no owner UI state %d", uiState)
		}
		// The owner's active-state bit for the SubScript contains the child's wire ID 2.
		senderPayload, uiPayload := &bits.Writer{}, &bits.Writer{}
		if err := encoder.WritePayload(senderPayload, modeGraph.State(sender.state).Class, nil, cmfd*16, 16); err != nil {
			return nil, err
		}
		if err := encoder.WritePayload(uiPayload, modeGraph.State(uiState).Class, statescript.Payload{"child": 2}, cmfd*16, 16); err != nil {
			return nil, err
		}
		entity := make([]statescript.Variable, 0, len(entityVars))
		for _, id := range sortedModeVars(entityVars) {
			entity = append(entity, statescript.Variable{ID: id, Value: statescript.Float(entityVars[id])})
		}
		return statescript.OwnerFullFrame(cmfd, []statescript.Instance{
			{Index: 1, Graph: statescript.Graph{Index: modeGraph.Index, OwnerStates: len(modeGraph.OwnerStates()), SyncVars: len(modeGraph.PresenceVars()), NodeBits: modeGraph.NodesBits()}, Active: map[int]*bits.Writer{senderSlot: senderPayload, uiSlot: uiPayload}},
			{Index: 2, Parent: &[2]int{1, uiState}, Graph: statescript.Graph{Index: ui.Index, OwnerStates: len(ui.OwnerStates()), SyncVars: len(ui.PresenceVars()), NodeBits: ui.NodesBits()}},
		}, entity)
	}

	instance := statescript.NewInstanceWire(1, modeGraph, nil)
	toActivate := map[int]bool{sender.state: true}
	for _, st := range activeStates {
		if st >= 0 {
			toActivate[st] = true
		}
	}
	for _, node := range modeGraph.States {
		if node != nil && toActivate[node.State] {
			instance.States[node.State] = statescript.StateWire{Class: node.Class, Active: true}
		}
	}
	return encoder.RemoteFullFrame([]*statescript.InstanceWire{instance}, vars, statescript.Graphs{1: modeGraph})
}

func sortedModeVars(vars map[int]float64) []int {
	result := make([]int, 0, len(vars))
	for id := range vars {
		result = append(result, id)
	}
	sort.Ints(result)
	return result
}
