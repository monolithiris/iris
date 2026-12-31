// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/gamehost"
)

const btnUltimate = 0x20

// ultimateProbe plays one hero's ultimate: a body with a full charge presses the ultimate with an enemy bot and an ally bot in front
// of it (a target for the ultimates that need one), the match runs seconds more, and the probe returns what is on at the end that
// was not on before, apart from the value writers.
type ultimateResult struct {
	started bool     // the charge was spent
	left    []string // states still on that were off before
	client  []string // states whose owner's view differs from the server's
	notes   []string // what each of the states left is (nodeNote)
	auras   int      // auras on the body at the end
}

func ultimateProbe(t *testing.T, name string, guid uint64, seconds float64, press, fire bool) ultimateResult {
	t.Helper()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	_ = deps
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	view := viewOf(t, s.a, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(1, nil)
	// an enemy and an ally in front: the target the ultimates that need one are given
	for _, team := range []gamehost.BotTeam{gamehost.BotEnemy, gamehost.BotSelf} {
		if _, err := s.a.m.SpawnBot(p, chargeHero, gamehost.BotOptions{Team: team}); err != nil {
			t.Fatalf("%s: a bot: %v", name, err)
		}
	}
	drive(1, nil)
	base := activeStates(p)
	if _, err := s.a.m.FillUltimate(p, 1); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	drive(0.2, nil)
	var res ultimateResult
	steered := func() float64 {
		_, sc := p.steered()
		if sc == nil {
			return -1
		}
		return ultCharge(sc)
	}
	before := steered()
	clientBase := map[string]bool{}
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if st.Networked() && st.Active != view.State(p.body, inst.Graph.Index, st.Index) {
				clientBase[fmt.Sprintf("g%X:n%d", inst.Graph.Index, st.Node.Pos)] = true
			}
		}
	}
	baseAuras, quiet := len(p.bodyScript.Comp.Auras()), 0
	for i := 0; i < int(seconds/0.016); i++ {
		in := input{}
		if i == 0 && press {
			in.buttons = btnUltimate
		}
		if fire && i >= 63 && i < 66 {
			in.buttons = 0x01 // the primary fire: a placement ultimate puts its device down where the body looks
		}
		drive(0.016, &in)
		// tf3: every wait of a graph is a state that is on (a Wait node, a duration), so a body with nothing on beyond what it had
		// before the press, the kept ones and the auras it started with has nothing more to come: the rest of the 35 s is idle.
		// Brigitte's 30 s armour pool is such a state and plays out. A made thing's own timers end on it, not on this body.
		if press && i%31 == 0 && i >= ultimateSettles && settled(p, base, baseAuras) {
			quiet++
			if quiet >= 3 {
				break
			}
		} else if i%31 == 0 {
			quiet = 0
		}
		if os.Getenv("OW_TIMELINE") != "" && press && i%63 == 62 {
			var now []string
			for k := range activeStates(p) {
				if !base[k] && !valueWriter(k) {
					now = append(now, k)
				}
			}
			sort.Strings(now)
			t.Logf("%s t=%ds: %s", name, (i+1)/63, strings.Join(now, " "))
		}
	}
	res.started = before > 0 && steered() < before
	res.auras = len(p.bodyScript.Comp.Auras())
	for k := range activeStates(p) {
		if !base[k] && (!valueWriter(k) || os.Getenv("OW_ALL") != "") {
			res.left = append(res.left, k)
		}
	}
	sort.Strings(res.left)
	for _, k := range res.left {
		res.notes = append(res.notes, nodeNote(p, k))
	}
	for _, k := range strings.Fields(os.Getenv("OW_NOTE")) {
		t.Log(nodeNote(p, k))
	}
	if g := os.Getenv("OW_GRAPH"); g != "" {
		var index int
		fmt.Sscanf(g, "%x", &index)
		t.Logf("graph %X of %s:\n%s\n%s", index, name, graphOutline(p, index), subgraphOutline(p, index))
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if !st.Networked() {
				continue
			}
			key := fmt.Sprintf("g%X:n%d", inst.Graph.Index, st.Node.Pos)
			if _, ok := inst.Graph.OwnerSlot(st.Index); ok && st.Active != view.State(p.body, inst.Graph.Index, st.Index) && !clientBase[key] && st.Node.Class != "STUStatescriptStateBooleanSwitch" {
				res.client = append(res.client, key)
			}
		}
	}
	return res
}

// ultimateSettles is the ticks (2 s, past the placement press at a second) before an ultimate can count as over.
const ultimateSettles = 125

// settled reports a body with no state on that it did not have before the press, leaving out the value writers and ultimateStays.
func settled(p *Player, base map[string]bool, auras int) bool {
	if len(p.bodyScript.Comp.Auras()) > auras {
		return false
	}
now:
	for k := range activeStates(p) {
		if base[k] || valueWriter(k) {
			continue
		}
		for _, stay := range ultimateStays {
			if strings.HasPrefix(k, stay.prefix) {
				continue now
			}
		}
		return false
	}
	return true
}

// ultimateStays are the states an ultimate may leave on 35 s after it, for a reason the install's graphs give. Nothing else may be on
// that was not on in a control run of the same body that never pressed the ultimate.
var ultimateStays = []struct{ prefix, why string }{
	{"g2C5:", "the idle fidget (a Wait of 6 to 12 s drawn at random, then an animation, while no ability holds the stack): which of its two states is on at an instant is the random draw, not the ultimate"},
	{"gB8B:", "the ultimate charge graph starts its charge gain again after the ultimate spent it"},
	{"gC51:n94:", "Doomfist: a server-only filter of the entities its ultimate targeted (" + stuname.STUStatescriptStateFilterArray + ", n94 of graph 0xC51), begun by an action with no end plug in the data; it holds a list variable only itself reads"},
	{"g73A:n0:", "Lucio: ApplyAura of the Sound Barrier (n0 of graph 0x73A), begun by an action with no end plug; it lets go of every aura when the targets list empties, which the aura count of the body checks"},
	{"g26A:n133:", "D.Va: the mech's one-second poll Wait (n133 of graph 0x26A) that re-reads whether the self-destruct is on, which starts again by itself"},
	{"gC8E:n33:", "D.Va: after the self-destruct she is on foot in the spawn room the probe stands in (the control run stays in the mech, whose driver's own body gets no room message), so the room's message 0x723 (n30 of graph 0xC8E) holds its phase-out"},
	{"gC8E:n35:", "as gC8E:n33: the room's heal"},
	{"gC8E:n42:", "as gC8E:n33: the message that allows the hero select in the room"},
	{"gC8E:n149:", "as gC8E:n33: the client's part under n42"},
}

// Catches: an ultimate that leaves its states on for good (a body that stays in the ability's mode after the ability is over): Brigitte's armour
// pool, D.Va's mech states, a placement ultimate, an aura that is never let go of. Over every playable hero (a body with a full charge, an
// enemy and an ally bot in front of it): the ultimate is pressed and 35 s go by (Brigitte's armour pool is held by a Wait of 30 s in the data,
// 0x12C1 n23), and what is on is compared with a control run of the same hero that pressed nothing. Placement ultimates (Baptiste's matrix,
// Symmetra's teleporter) wait for the primary fire, which is pressed a second after. Echo's Duplicate needs an enemy hero (the player
// kind, which no body of the match carries) in the crosshair and is not started here with bots: TestEchoDuplicateStartsWithAnEnemyHeroInTheCrosshairAndEnds
// runs it, and gap-sv3 says why.
func TestEveryUltimateEndsOrLeavesOnlyWhatTheDataKeeps(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, h := range deps.Heroes.All() {
		h := h
		t.Run(h.Name, func(t *testing.T) {
			t.Parallel()
			placed := h.Name == "Baptiste" || h.Name == "Symmetra"
			r := ultimateProbe(t, h.Name, h.GUID, 35, true, placed)
			if !r.started {
				if h.Name != "Echo" {
					t.Errorf("%s: the ultimate was not spent", h.Name)
				}
				return
			}
			var c ultimateResult
			if len(r.left) > 0 || r.auras > 0 { // the control run only forgives what is left: with nothing left it can change nothing
				c = ultimateProbe(t, h.Name, h.GUID, 35, false, false)
			}
		left:
			for i, k := range r.left {
				if slices.Contains(c.left, k) {
					continue
				}
				for _, stay := range ultimateStays {
					if strings.HasPrefix(k, stay.prefix) {
						continue left
					}
				}
				if strings.Contains(r.notes[i], "clientOnly=true") || strings.Contains(k, ":"+strings.TrimPrefix(stuname.STUStatescriptStateClientOnlyPulser, "STUStatescript")) {
					continue // presentation the server does not run: the pulser class is the client-only one (ClientOnlyPulser, nodes/presentation.go), begun here by the end of a weapon volley
				}
				t.Errorf("%s: 35 s after the ultimate this is still on and was not in the control run: %s", h.Name, r.notes[i])
			}
			if r.auras > c.auras {
				t.Errorf("%s: %d auras on the body 35 s after the ultimate, %d in the control run", h.Name, r.auras, c.auras)
			}
			if len(r.client) > 0 {
				t.Errorf("%s: the owner's client holds other states than the server: %v", h.Name, r.client)
			}
		})
	}
}

// nodeNote describes the node of a state key (gXXX:nN:Class) for the probe's table: its class, its plain fields, and what its
// plugs link to and what links to it.
func nodeNote(p *Player, key string) string {
	var graphIndex, pos int
	var class string
	if _, err := fmt.Sscanf(strings.Replace(strings.Replace(key, ":n", " ", 1), ":", " ", 1), "g%X %d %s", &graphIndex, &pos, &class); err != nil {
		return key
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index != graphIndex {
			continue
		}
		var out strings.Builder
		for _, n := range inst.Graph.Nodes {
			if n.Pos != pos {
				continue
			}
			fmt.Fprintf(&out, "%s %s clientOnly=%v serverOnly=%v\n", key, n.Class, n.ClientOnly, n.ServerOnly)
			for k, v := range n.Fields {
				if graph.IsPlug(v) {
					continue
				}
				text := fmt.Sprint(v)
				if len(text) > 1600 {
					text = text[:1600]
				}
				fmt.Fprintf(&out, "    %s = %s\n", k, text)
			}
			plugs := n.Plugs()
			names := make([]string, 0, len(plugs))
			for k := range plugs {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				for _, l := range graph.LinksOf(plugs[k]) {
					target := "?"
					for _, m := range inst.Graph.Nodes {
						if m.Pos == l.Pos {
							target = m.Class
						}
					}
					fmt.Fprintf(&out, "    plug %s -> n%d %s (%s)\n", k, l.Pos, target, l.Input)
				}
			}
			for _, m := range inst.Graph.Nodes {
				for k, plug := range m.Plugs() {
					for _, l := range graph.LinksOf(plug) {
						if l.Pos == pos {
							fmt.Fprintf(&out, "    in from n%d %s plug %s\n", m.Pos, m.Class, k)
						}
					}
				}
			}
		}
		return out.String()
	}
	return key + " (no instance)"
}

// graphOutline lists a graph's nodes with their class and links, for reading what a state is part of.
func graphOutline(p *Player, index int) string {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index != index {
			continue
		}
		var out strings.Builder
		for _, n := range inst.Graph.Nodes {
			state := ""
			if n.IsState() {
				state = "S"
			}
			fmt.Fprintf(&out, "n%d %s%s co=%v so=%v", n.Pos, state, strings.TrimPrefix(n.Class, "STUStatescript"), n.ClientOnly, n.ServerOnly)
			plugs := n.Plugs()
			names := make([]string, 0, len(plugs))
			for k := range plugs {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				var to []string
				for _, l := range graph.LinksOf(plugs[k]) {
					to = append(to, fmt.Sprintf("n%d", l.Pos))
				}
				if len(to) > 0 {
					fmt.Fprintf(&out, " %s->%s", k, strings.Join(to, ","))
				}
			}
			out.WriteString("\n")
		}
		return out.String()
	}
	return "(no such graph)"
}

// subgraphOutline lists, for each state of a graph, the states each of its subgraph-like plugs names (the data's m_subgraphStateIndices).
func subgraphOutline(p *Player, index int) string {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index != index {
			continue
		}
		var out strings.Builder
		for _, n := range inst.Graph.Nodes {
			plugs := n.Plugs()
			names := make([]string, 0, len(plugs))
			for k := range plugs {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				if !strings.Contains(strings.ToLower(k), "subgraph") && k != stuname.M_onAbilityStop && k != stuname.M_onAbilityStart && k != stuname.M_abilitySubgraph {
					continue
				}
				var members []string
				for _, st := range inst.FollowStates(n, k) {
					members = append(members, fmt.Sprintf("n%d", st.Node.Pos))
				}
				fmt.Fprintf(&out, "n%d %s %s -> %s\n", n.Pos, strings.TrimPrefix(n.Class, "STUStatescript"), k, strings.Join(members, ","))
			}
		}
		return out.String()
	}
	return "(no such graph)"
}
