// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

func animOf(alias, category uint64) string {
	f := fmt.Sprintf(`, "m_anim": {"$": "STUConfigVarAnimAlias", "m_animAlias": "0x%016X", "m_resourceKey": null}`, alias)
	if category != 0 {
		f += fmt.Sprintf(`, "m_animCategory": {"$": "STUConfigVarAnimCategory", "m_category": "0x%016X", "m_resourceKey": null}`, category)
	}
	return f
}

// ownSetRig is a component of one graph of the given states over graph data that holds one blend-tree set, whose alias plays a
// clip of seconds, set as the entity's own model's set (AnimSets[0], as the driver sets it for a body); frame 0 is run.
func ownSetRig(t *testing.T, set, alias uint64, seconds float32, states int, nodeList ...string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	const clip = 0x0060000000004DF8
	raw, err := json.Marshal(animset.Set{Aliases: []uint64{alias}, Items: []*animset.Tree{{Clips: []uint64{clip}}},
		Seconds: map[uint64]float32{clip: seconds}})
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for i := 0; i < states; i++ {
		list = append(list, fmt.Sprint(i))
	}
	text := fmt.Sprintf(`{"graphs": [{"index": 1, "fields": {}, "states": [%s], "entries": [], "nodes": [%s]}], "bodies": {},
		"blendSets": {"0x%016X": %s}}`, strings.Join(list, ", "), strings.Join(nodeList, ",\n"), set, raw)
	store, err := graph.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	c, inst := componentOf(t, victim, &runtime.BaseWorld{}, store, nil)
	c.AnimSets[0] = set
	c.RunFrame(0, nil)
	return c, inst
}

// endsAfter runs frames 1..last and gives, for each state, the frame after which it was first seen off (-1: still on).
func endsAfter(c *runtime.Component, inst *runtime.Instance, last int, states ...int) []int {
	out := make([]int, len(states))
	for i := range out {
		out[i] = -1
	}
	for frame := 1; frame <= last; frame++ {
		c.RunFrame(frame, nil)
		for i, s := range states {
			if out[i] < 0 && !inst.State(s).Active {
				out[i] = frame
			}
		}
	}
	return out
}

// An Anim state that names no duration and no ApplyBlendSet answers plays for its clip's length in the set its entity's own
// model plays from, times its speed: the shape of the roll into the ball, graph 0x1203, whose
// state 25 (n43: alias 0x5A5 under the category 0x6E, m_looping 0) ends at the clip's 0.6 s and begins the loop, state 24
// (n42: the same alias with no category, m_looping 1), which stays on. A duration of 0 plays the clip too; a duration of its
// own plays that. After commit b1a43d5d (blendset_test.go TestAnAnimPlaysItsClipFromItsModelsOwnSet).
func TestAnAnimPlaysItsClipFromItsModelsOwnSet(t *testing.T) {
	t.Parallel()
	const set, alias, rollIn = guidname.SetWreckingBallBlend, guidname.AnimBallRollIn, guidname.AnimCategoryFullBody
	c, inst := ownSetRig(t, set, alias, 0.6, 5,
		stateNode(0, "STUStatescriptStateAnim", animOf(alias, rollIn)+`, "m_looping": `+boolVar(0)+`, "m_onEndPlug": `+plug(1)),
		stateNode(1, "STUStatescriptStateAnim", animOf(alias, 0)+`, "m_looping": `+boolVar(1)),
		stateNode(2, "STUStatescriptStateAnim", animOf(alias, rollIn)+`, "m_speedScalar": `+floatVar(0.5)),
		stateNode(3, "STUStatescriptStateAnim", animOf(alias, rollIn)+`, "m_playOverDuration": `+floatVar(0)),
		stateNode(4, "STUStatescriptStateAnim", animOf(alias, rollIn)+`, "m_playOverDuration": `+floatVar(0.1)))
	for _, s := range []int{0, 2, 3, 4} {
		inst.State(s).Begin(0)
	}
	if got, want := endsAfter(c, inst, 60, 0, 2, 3, 4), []int{38, 19, 38, 7}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the anims end after frames %v, want %v", got, want)
	}
	if !inst.State(1).Active {
		t.Fatal("the loop did not begin at the roll's end")
	}

	// An entity whose model's set is not known leaves the state on.
	c, inst = ownSetRig(t, set, alias, 0.6, 1, stateNode(0, "STUStatescriptStateAnim", animOf(alias, rollIn)))
	c.AnimSets[0] = 0
	inst.State(0).Begin(0)
	if got := endsAfter(c, inst, 60, 0); got[0] != -1 {
		t.Fatalf("an anim whose model's set is not known ended after frame %d", got[0])
	}

	// A known set that does not answer the alias (graph 0x2C5 n51's 0x43C on Wrecking Ball): no duration, so 0 s (
	// reads +280 with the default 0.0 and keeps it when the clip length is <= 0); the state ends at once.
	c, inst = ownSetRig(t, set, alias, 0.6, 1, stateNode(0, "STUStatescriptStateAnim", animOf(guidname.AnimIdleFidget, rollIn)))
	inst.State(0).Begin(0)
	if got := endsAfter(c, inst, 60, 0); got[0] < 0 || got[0] > 1 {
		t.Fatalf("an anim whose alias no known set answers ended after frame %d, want at once", got[0])
	}
}

// The graph data holds the set each body's own model plays from (its model component's m_animBlendTreeSet, the modelSets
// section): MEASURED (d41) all 39 bodies name one, and the ball body 0x200B's set 0x84A plays the roll-in alias 0x5A5 under
// the category 0x6E (graph 0x1203 st25) for 0.6 s, which no ApplyBlendSet of the body answers.
func TestTheBodiesOwnSetsAreInTheGraphData(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	const ballBody, ballSet, alias, rollIn = guidname.EntityWreckingBall, guidname.SetWreckingBallBlend, guidname.AnimBallRollIn, guidname.AnimCategoryFullBody
	for guid := range store.Bodies() {
		if store.ModelBlendSet(guid) == 0 {
			t.Errorf("body %016X names no set of its own", guid)
		}
	}
	if got := store.ModelBlendSet(ballBody); got != ballSet {
		t.Fatalf("body %016X's own set is %X, want %X", uint64(ballBody), got, uint64(ballSet))
	}
	if seconds, ok := store.BlendSet(ballSet).Length(alias, rollIn); !ok || math.Abs(float64(seconds)-0.6) > 1e-3 {
		t.Fatalf("the roll-in plays %v s (%v), want 0.6", seconds, ok)
	}
}

// An Anim that plays a clip sends the time since it began, as the client's writer does; one that names no clip
// sends its counter alone, and so does an ended one. After commit 5daa1767 (blendset_test.go).
func TestAnAnimPlayingAClipSendsItsTime(t *testing.T) {
	t.Parallel()
	const set, alias, sitDown = guidname.SetSitDown644, guidname.AnimSitDown, guidname.AnimCategoryFullBody
	c, inst := ownSetRig(t, set, alias, 10, 2,
		stateNode(0, "STUStatescriptStateAnim", animOf(alias, sitDown)),
		stateNode(1, "STUStatescriptStateAnim", ""))
	inst.State(0).Begin(0)
	inst.State(1).Begin(0)
	endsAfter(c, inst, 5)
	clip, none := inst.State(0), inst.State(1)
	if got, want := clip.H.Payload(), (runtime.Payload{"counter": clip.Counter, "clip": true, "time": c.Now - clip.Start}); !reflect.DeepEqual(got, want) || c.Now-clip.Start <= 0 {
		t.Fatalf("the clip's payload is %v, want %v", got, want)
	}
	if got := none.H.Payload(); len(got) != 1 {
		t.Fatalf("an anim with no clip sends %v, want its counter alone", got)
	}
	clip.End(false)
	if got := clip.H.Payload(); len(got) != 1 {
		t.Fatalf("an ended anim sends %v, want its counter alone", got)
	}
}
