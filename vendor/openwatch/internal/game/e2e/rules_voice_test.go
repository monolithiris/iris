// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/graph"
)

// A speaker's voice set as its client has it: a graph's STUStatescriptStateOverrideVoiceDef on the speaker puts its set m_override
// in place of the definition's while the state is on (CODE: begin pushes it on m_target's voice component, end
// pops it; nodes/presentation.go). A mission's body script does so (0xF45 n103, the story's set for a hero), so the
// voice rule takes the set from the state the client was sent, not from the server's choice. Only a literal set
// (STUConfigVoiceDefinition m_voiceDef) on the speaker itself (STUConfigVarGetOwner) is read; any other override leaves the
// definition's set, so the rule is never looser than the client.

// voiceOverride is the set an active override state of the client's copy of the body puts on the body; 0 for none.
func voiceOverride(store *graph.Store, body *decode.ClientBody) uint64 {
	var set uint64
	for key, on := range body.States {
		if !on {
			continue
		}
		g := store.Graph(body.Instances[key[0]])
		if g == nil {
			continue
		}
		node := g.State(key[1])
		if node == nil || node.Class != "STUStatescriptStateOverrideVoiceDef" {
			continue
		}
		if data.Str(data.Obj(node.Field("m_target"))["$"]) != "STUConfigVarGetOwner" {
			continue
		}
		if voice := data.Obj(node.Field("m_override")); data.Str(voice["$"]) == "STUConfigVoiceDefinition" {
			set = data.GUID(voice["m_voiceDef"])
		}
	}
	return set
}

// voiceChange is the set an override puts on a speaker from a tick on (0: the definition's own again).
type voiceChange struct {
	tick int
	set  uint64
}

// voiceChanges are the overrides a game's copy of the speaker's body went through, in order.
func (rep *report) voiceChanges(g *game, entity uint32, definition uint64) []voiceChange {
	initial, _ := rep.initialGraphs(entity, false, definition, nil)
	if initial == nil {
		return nil
	}
	var changes []voiceChange
	_ = rep.bodyChunks(g, entity, func(d *decode.Decoder) (*decode.ClientBody, error) { return d.NewClientBody(initial), nil },
		func(tick int, body *decode.ClientBody) {
			set := voiceOverride(rep.s.deps.Graphs, body)
			if len(changes) == 0 || changes[len(changes)-1].set != set {
				changes = append(changes, voiceChange{tick, set})
			}
		})
	return changes
}

// overrideAt is the set the speaker had before the tick; 0 for none.
func overrideAt(changes []voiceChange, tick int) uint64 {
	set := uint64(0)
	for _, c := range changes {
		if c.tick >= tick {
			break
		}
		set = c.set
	}
	return set
}

// Catches: the voice rule judged a line by the speaker's definition alone, and failed the story hero's lines of the set a
// mission's body script puts on him (the Retribution run: Reaper's body 0x22 saying lines of 0x19F). An override state that
// is on gives its set; off, or with no literal set, none.
func TestTheVoiceRuleTakesTheOverrideTheClientHasOn(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs":[{"index":10,"states":[0,1],"entries":[],"nodes":[
	{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateOverrideVoiceDef","fields":{"m_target":{"$":"STUConfigVarGetOwner"},
	 "m_override":{"$":"STUConfigVoiceDefinition","m_voiceDef":"0x07A000000000019F"}}},
	{"pos":1,"rid":1,"state":1,"remote":-1,"class":"STUStatescriptStateOverrideVoiceDef","fields":{"m_target":{"$":"STUConfigVarGetOwner"},
	 "m_override":{"$":"STUConfigVarDynamic","m_identifier":5}}}]}],"bodies":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	body := &decode.ClientBody{Instances: map[int]int{1: 10}, States: map[[2]int]bool{{1, 0}: true, {1, 1}: true}}
	if got := voiceOverride(store, body); got != 0x07A000000000019F {
		t.Fatalf("the override on: %X, want 7A000000000019F", got)
	}
	body.States[[2]int{1, 0}] = false
	if got := voiceOverride(store, body); got != 0 {
		t.Fatalf("the override off (the dynamic one on): %X, want none", got)
	}
	changes := []voiceChange{{10, 0}, {20, 0x19F}, {30, 0}}
	for tick, want := range map[int]uint64{5: 0, 20: 0, 25: 0x19F, 30: 0x19F, 35: 0} {
		if got := overrideAt(changes, tick); got != want {
			t.Errorf("tick %d: %X, want %X", tick, got, want)
		}
	}
}
