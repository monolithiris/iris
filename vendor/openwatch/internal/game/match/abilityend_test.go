// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// activeStates are the states of the body's graphs that are on, by graph, node and class.
func activeStates(p *Player) map[string]bool {
	out := map[string]bool{}
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if st.Active {
				out[fmt.Sprintf("g%X:n%d:%s", inst.Graph.Index, st.Node.Pos, strings.TrimPrefix(st.Node.Class, "STUStatescript"))] = true
			}
		}
	}
	return out
}

// valueWriter says whether a state's class only writes variables (a stack entry, a chase, a data flow mapping: the cooldowns,
// the readouts), which shows the player nothing and ends nothing.
func valueWriter(key string) bool {
	for _, class := range []string{"StateStack", "StateChaseVar", "StateDataFlowMapping", "StateAbility", "StateBooleanSwitch"} {
		if strings.HasSuffix(key, ":"+class) {
			return true
		}
	}
	return false
}

// Catches (live Widowmaker_ability1 runs 20261115-100351/-100421): at the grapple's pull end the MoveTo's end plug (0x5A n2 ->
// n70) writes the cooldown #61 while the Ability (n69) holds no link to it. The client's Ability update reads #61 through
// with itself as the reader, which makes it a watcher; the write wakes it
// and its update restarts the cooldown at once, so
// the client's #61 is bound in the MoveTo's end frame (the server's was bound a frame later: a real ss_rollback row). And the
// catch writes the bone id m_out_CollisionBone (#8695): the client's is 0x0880000000000000 for a hook
// caught on the map (bone 0), the server left it empty (a second real row at the catch).
func TestWidowmakersPullEndRestartsTheCooldownInItsFrameAndTheCatchWritesTheBone(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	var guid uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "Widowmaker" {
			guid = h.GUID
		}
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(1, nil)
	var caught, ended bool
	for i := 0; i < 160 && !ended; i++ {
		in := input{pitch: 1400}
		if i == 0 {
			in.buttons = 0x08
		}
		drive(0.016, &in)
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0x5A {
				continue
			}
			pull := inst.State(1)
			if !caught && pull.Active {
				caught = true
				bone := inst.FindVar(0, 8695, false)
				if bone == nil || bone.Value() != (expr.Asset{GUID: 0x0880000000000000}) {
					t.Errorf("the catch left the bone #8695 %v; the client's end writes the id 0x0880000000000000", bone)
				}
			}
			if caught && !pull.Active && pull.Counter > 0 {
				ended = true
				if v := inst.FindVar(0, 61, false); v == nil || len(v.Links) == 0 {
					t.Errorf("frame %d: the pull ended and wrote #61 = %v, yet the Ability holds no link to it in that frame", p.bodyScript.Comp.Frame, v)
				}
			}
		}
	}
	if !caught || !ended {
		t.Fatalf("the hook caught %v, the pull ended %v", caught, ended)
	}
}

// Catches: an ability that never ends on the server, so that no frame ever tells the client to end its own side: the hook's
// rope of Widowmaker (0x5A n3; Wrecking Ball's claw 0x14E4 n2 is the other) is a ChaseVar toward a bone of the hero's model
// (the hand), which the chase did not model and left standing at its start, holding the ability's states on. Over four heroes
// (the hook, the Recall, a shield, the second ability of Sigma) the ability is pressed, twelve seconds pass, and nothing but a
// value writer is left on; the owner's client, whose frames carry the state, has the same states on as the server.
func TestAbilitiesThatEndOnTheServerEndAndTheOwnersClientIsTold(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	for _, c := range []struct {
		name  string
		btn   int
		graph int // a graph whose chase toward a bone must be over (0: none)
	}{{"Widowmaker", 0x08, 0x5A}, {"Wrecking Ball", 0x10, 0}, {"Tracer", 0x10, 0}, {"Sigma", 0x10, 0}} {
		var guid uint64
		for _, h := range deps.Spawnable.All() {
			if h.Name == c.name {
				guid = h.GUID
			}
		}
		s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
		p := s.a.join(1, "A", 0)
		s.order = append(s.order, p)
		view := viewOf(t, s.a, p)
		s.a.spawn(p)
		s.a.pick(p, guid)
		drive := ackedDrive(s, p)
		drive(1, nil)
		base := activeStates(p)
		clientBase := map[string]bool{}
		for _, inst := range p.bodyScript.Comp.Instances() {
			for _, st := range inst.States() {
				if st.Active != view.State(p.body, inst.Graph.Index, st.Index) {
					clientBase[fmt.Sprintf("g%X:n%d", inst.Graph.Index, st.Node.Pos)] = true
				}
			}
		}
		pitch := -4000
		for i := 0; i < int(12/0.016); i++ {
			in := input{pitch: pitch}
			if i == 0 {
				in.buttons = c.btn
			}
			drive(0.016, &in)
		}
		var left []string
		for k := range activeStates(p) {
			if !base[k] && !valueWriter(k) {
				left = append(left, k)
			}
			if c.graph != 0 && strings.HasPrefix(k, fmt.Sprintf("g%X:", c.graph)) && strings.HasSuffix(k, "StateChaseVar") && !base[k] {
				// the cooldown readouts are chases too; the rope's is the one that names a bone
				for _, inst := range p.bodyScript.Comp.Instances() {
					if inst.Graph.Index != c.graph {
						continue
					}
					for _, st := range inst.States() {
						if st.Active && st.Node.Class == "STUStatescriptStateChaseVar" && st.Node.Field("m_destinationBone") != nil {
							left = append(left, "a chase toward a bone is still on: "+k)
						}
					}
				}
			}
		}
		sort.Strings(left)
		if len(left) > 0 {
			t.Errorf("%s: after the ability and 12 s these states are still on: %v", c.name, left)
		}
		for _, inst := range p.bodyScript.Comp.Instances() {
			for _, st := range inst.States() {
				key := fmt.Sprintf("g%X:n%d", inst.Graph.Index, st.Node.Pos)
				if !st.Networked() || clientBase[key] {
					continue
				}
				if _, ok := inst.Graph.OwnerSlot(st.Index); ok && st.Active != view.State(p.body, inst.Graph.Index, st.Index) {
					t.Errorf("%s: state %s is %v on the server and %v on the owner's client", c.name, key, st.Active, !st.Active)
				}
			}
		}
	}
}
