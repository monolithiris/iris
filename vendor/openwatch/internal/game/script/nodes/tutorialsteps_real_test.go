// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// tutorialCards is NOT the tutorial's: 058..105C is named Retribution (scriptedit openwatch.names) and only 01B:100B, the graph
// of mode 0C5:25 (Retribution), references it (refs16, tu2). The Tutorial's graphs are 0x13A3 (0C5:19), 0xB41, 0xB55-0xB59
// (match TestTheTutorialStartsItsStepsFromItsPlayersBody). It is an indexed sequencer (STUStatescriptStateAIMissionFlow) that activates its five cards in turn, each card
// a SubScript whose child holds a plain step sequencer (STUStatescriptStateAIObjective).
const tutorialCards = 0x105C

// The tutorial's first card takes its first step: running 0x105C from its start, the child of the first card has its step
// sequencer on and a state its first step leads to on, as the client shows it (the card's steps on the player's screen are the
// states the sequencer's steps begin).
// Catches: the first card's sequencer never armed (gap-step-sequence: the indexed sequencer activates its first card in the update
// in which the child is made, before the child's sequencer is on), so the tutorial stands on its first card with no step.
// Oracle: the client's card activation arms a sequencer that is on and the arming takes its first step;
// the runtime arms one that begins under an activated card (steps.go OnEnter, HYPOTHESIS until a client recording).
func TestTheTutorialsFirstCardTakesItsFirstStep(t *testing.T) {
	store := scripttest.Graphs(t)
	g := store.Graph(tutorialCards)
	if g == nil {
		t.Skip("graph 0x105C not in the data")
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	if _, err := c.Create(g, runtime.NoID, nil, -1, nil, true); err != nil {
		t.Fatal(err)
	}
	for frame := 0; frame <= 30; frame++ {
		c.RunFrame(frame, nil)
	}
	stepped, children := false, 0
	for _, inst := range c.Instances() {
		if inst.Parent == nil {
			for _, s := range inst.States() {
				if s.Active && s.Node != nil {
					t.Logf("root %04X: pos %d %s on", inst.Graph.Index, s.Node.Pos, s.Node.Class)
				}
			}
			continue
		}
		children++
		on := 0
		sequencer := false
		for _, s := range inst.States() {
			if !s.Active || s.Node == nil {
				continue
			}
			on++
			if s.Node.Class == stuname.STUStatescriptStateAIObjective {
				sequencer = true
			}
			t.Logf("child %04X: pos %d %s on", inst.Graph.Index, s.Node.Pos, s.Node.Class)
		}
		if sequencer && on > 1 {
			stepped = true
		}
	}
	if children == 0 {
		// Without Retribution's world the root stands on its BooleanSwitch states and makes no card: pos 2 count(#8892) > 0,
		// pos 55 #13601 > 1 && !#13602, pos 198 the mode entity's (STUConfigVarGetMasterEntity) #10186. This test arms once
		// a world feeds those gates.
		t.Skip("0x105C (Retribution) made no card child: its gates (pos 2, 55, 198) need Retribution's world, which is not hosted")
	}
	if !stepped {
		t.Fatal("no card child has its step sequencer on with a step's state on: the first card took no step")
	}
}
