// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	sgraph "openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// p110_present: since 2e88cccb the remote-synced HUD presenters of an entity no client controls (a made entity, an undriven
// body pet) go to every client with its plain frames. Who sees one is the client's own rule: a presenter registers only when
// its context m_content evaluates (a null context returns before the register and makes no
// view model). A layer root (STUStatescriptUXView) and a slot of an expression (the mode entity's InWorldRoot, the local player's HUD)
// evaluate on every client; a slot of an entity variable (STUStatescriptUXViewModel m_parentVM) evaluates only where that variable holds a
// presenter handle. The owner HUD's handles (#10964, #11815, #11820, #11821, #29073...) are written by client-only roots behind
// a switch "STUConfigVarGetLocalPlayerPossessedView() == owner()" (1CF n78 -> n74/n79, 1684 n30 -> n31, 1268 n4, 1536 n16, 1A3 n23, 25B4 n6): the local
// player is the owner only on the owner's client, and the server never writes them. So a presenter of an owned entity that
// reaches an enemy's client draws there only if it is a root or an expression slot, or hangs under a handle the frames carry.

// presenterShows reports whether the client can register a presenter state of an entity from what the server sent it alone,
// and why not when it cannot: (inst, state) is the client's instance and the state's m_states index.
func presenterShows(a *bench, v *clientview.Client, id uint32, inst, state int, depth int) (bool, string) {
	ce := v.Entity(id)
	g := a.m.deps.Graphs.Graph(ce.Body.Instances[inst])
	if g == nil || depth > 8 {
		return false, "no graph"
	}
	n := g.State(state)
	if n == nil || !n.Presenter() || !ce.Body.States[[2]int{inst, state}] {
		return false, fmt.Sprintf("%X s%d not an active presenter", g.Index, state)
	}
	ctx, _ := n.Fields[stuname.M_content].(data.Object)
	class, _ := ctx["$"].(string)
	if class == stuname.STUStatescriptUXView {
		return true, "a layer root"
	}
	parent, _ := ctx[stuname.M_parentVM].(data.Object)
	if parent == nil {
		return false, "no parent"
	}
	idv, ok := parent["identifier"]
	if !ok {
		idv, ok = parent["m_identifier"]
	}
	if !ok {
		return true, "a slot of an expression"
	}
	scope := data.Int(parent[stuname.M_global])
	graphOf := g.Index
	if scope == 1 {
		graphOf = 0
	}
	h, isHandle := v.Var(id, graphOf, data.Int(idv)).(expr.Handle)
	if !isHandle {
		return false, fmt.Sprintf("parent #%d unset", data.Int(idv))
	}
	if h.Kind != 4 {
		return false, fmt.Sprintf("parent #%d is %v", data.Int(idv), h)
	}
	ok, why := presenterShows(a, v, id, h.Instance, h.State, depth+1)
	return ok, fmt.Sprintf("parent #%d -> %s", data.Int(idv), why)
}

// ownerGatedWriters reports whether every node of the entity's graphs that writes the handle variable (m_out_ViewModelHandle) is
// client-only and begun only through the true side of a switch "STUConfigVarGetLocalPlayerPossessedView() == owner()" (or carries that condition).
func ownerGatedWriters(t *testing.T, a *bench, graphs []int, variable int) (writers int, gated bool) {
	gated = true
	for _, gi := range graphs {
		g := a.m.deps.Graphs.Graph(gi)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			h, _ := n.Fields[stuname.M_out_ViewModelHandle].(data.Object)
			if h == nil {
				continue
			}
			idv, ok := h["identifier"]
			if !ok {
				idv = h["m_identifier"]
			}
			if data.Int(idv) != variable {
				continue
			}
			writers++
			if !n.ClientOnly || !behindOwnerGate(a, g, n.Pos, map[int]bool{}) {
				t.Logf("writer %X n%d of #%d: client-only %v, not behind an owner gate", gi, n.Pos, variable, n.ClientOnly)
				gated = false
			}
		}
	}
	return writers, gated
}

func isOwnerGate(a *bench, n *sgraph.Node) bool {
	for _, key := range []string{"m_condition", "condition"} {
		if c, ok := n.Fields[key]; ok {
			src := a.m.deps.Names.Source(c, 0)
			if strings.Contains(src, stuname.STUConfigVarGetLocalPlayerPossessedView+"() == owner()") || strings.Contains(src, "owner() == "+stuname.STUConfigVarGetLocalPlayerPossessedView+"()") {
				return true
			}
		}
	}
	return false
}

// behindOwnerGate: every way into the node passes the true side of an owner gate.
func behindOwnerGate(a *bench, g *sgraph.Graph, pos int, seen map[int]bool) bool {
	if seen[pos] {
		return true
	}
	seen[pos] = true
	into := 0
	for _, n := range g.Nodes {
		for path, plug := range n.Plugs() {
			for _, l := range sgraph.LinksOf(plug) {
				if l.Pos != pos {
					continue
				}
				into++
				if isOwnerGate(a, n) && strings.Contains(path, "m_trueSubgraphPlug") {
					continue
				}
				if !behindOwnerGate(a, g, n.Pos, seen) {
					return false
				}
			}
		}
	}
	return into > 0
}

// checkNoPresenterShows fails for each presenter on in the view of an entity that the client could show, and checks that
// each unset parent's writers among the entity's graphs are behind the owner gate. It returns the presenters it saw.
func checkNoPresenterShows(t *testing.T, a *bench, v *clientview.Client, viewer string, id uint32, def uint64, allowed func(gi, pos int) bool) int {
	t.Helper()
	ce := v.Entity(id)
	if ce == nil || ce.Body == nil {
		return 0
	}
	var graphs []int
	for _, gi := range ce.Body.Instances {
		graphs = append(graphs, gi)
	}
	seen := 0
	for key, on := range ce.Body.States {
		if !on {
			continue
		}
		g := a.m.deps.Graphs.Graph(ce.Body.Instances[key[0]])
		if g == nil {
			continue
		}
		n := g.State(key[1])
		if n == nil || !n.Presenter() {
			continue
		}
		seen++
		shows, why := presenterShows(a, v, id, key[0], key[1], 0)
		if shows && !(allowed != nil && allowed(g.Index, n.Pos)) {
			t.Errorf("%s's client can show %08X (def %X)'s presenter %X n%d (%s): %s", viewer, id, def, g.Index, n.Pos, n.Class, why)
		}
		ctx, _ := n.Fields[stuname.M_content].(data.Object)
		if parent, _ := ctx[stuname.M_parentVM].(data.Object); parent != nil && !shows {
			idv, ok := parent["identifier"]
			if !ok {
				idv, ok = parent["m_identifier"]
			}
			if ok && data.Int(parent[stuname.M_global]) == 1 {
				if w, gated := ownerGatedWriters(t, a, graphs, data.Int(idv)); !gated {
					t.Errorf("%08X's presenter %X n%d hangs under #%d, whose %d writers are not all the owner's own HUD", id, g.Index, n.Pos, data.Int(idv), w)
				}
			}
		}
	}
	return seen
}

// Catches: an owned made entity's HUD presenter drawn on an enemy's client. Torbjörn's turret (0x28B7), Junkrat's
// Concussion Mine (0xF9B) and Ashe's B.O.B. (0x25C3, an NPC body made as an entity: 1CF n173 health bar slot under #11815,
// n174 the bar under n173's handle #23429) are seen by an enemy and by their makers' teammates: no presenter the frames give
// may register on those clients (their parents stay unset; the handle #23429 the server writes points at n173, which itself
// cannot register).
func TestAnEnemysViewOfTheTurretTheMineAndBobHoldsNoPresenterItCanShow(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{3, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{3, 1})) },
		sceneHero{"Torb", p110hero(t, "Torbj"), 0}, sceneHero{"Junk", p110hero(t, "Junkrat"), 0}, sceneHero{"Ashe", p110hero(t, "Ashe"), 0},
		sceneHero{"Foe", tankHero, 1})
	s.acked = map[*Player]int{}
	torb, junk, ashe, foe := s.order[0], s.order[1], s.order[2], s.order[3]
	s.placeFrom(torb, torb, [3]float64{0, 0, 30})
	s.placeFrom(junk, torb, [3]float64{4, 0, 30})
	s.placeFrom(ashe, torb, [3]float64{-4, 0, 30})
	s.placeFrom(foe, torb, [3]float64{0, 0, 8})
	views := map[*Player]*clientview.Client{foe: viewOf(t, s.a, foe), torb: viewOf(t, s.a, torb), junk: viewOf(t, s.a, junk), ashe: viewOf(t, s.a, ashe)}
	if _, err := s.a.m.FillUltimate(ashe, 1); err != nil {
		t.Fatal(err)
	}
	look := input{pitch: 4000, held: true}
	all := func(tor, jr, as input) []actor {
		return []actor{{torb, steady(tor)}, {junk, steady(jr)}, {ashe, steady(as)}, {foe, steady(input{})}}
	}
	s.drive(0.3, all(look, look, look)...)
	shift, ult := look, look
	shift.buttons, ult.buttons = btnShift, btnUltimate
	s.drive(0.05, all(shift, shift, ult)...)
	made := map[uint64]bool{}
	presenters := 0
	for step := 0; step < 6; step++ {
		s.drive(0.5, all(look, look, look)...)
		for _, e := range s.madeAll() {
			made[e.Definition] = true
			for p, v := range views {
				if s.a.m.masterOf(e.Master) == p {
					continue // the maker's own client: its HUD is the presenter's place
				}
				presenters += checkNoPresenterShows(t, s.a, v, p.name, e.ID, e.Definition, nil)
			}
		}
	}
	for _, def := range []uint64{guidname.EntityTorbjornTurret, guidname.EntityConcussionMine, guidname.EntityBob} {
		if !made[def] {
			t.Errorf("no %X was made (made: %v)", def, made)
		}
	}
	if presenters == 0 {
		t.Errorf("no presenter of a made entity was on in any view: B.O.B.'s 1CF n173/n174 are sent (the check checked nothing)")
	}
}

// Catches: the Tutorial guide's (0x350B, an NPC body no client drives) owner-HUD slots (1CF n173/n174, 0x16 n66, 0x1A n75,
// 0x24 n78, 0x34 n49 under #10964/#11815) showing in the player's view, while her speaker marker 0x956 n44 (a slot of the mode
// entity's InWorldRoot #14206, every client's) can.
func TestTheTutorialGuidesOwnerHUDPresentersCannotShowInThePlayersView(t *testing.T) {
	t.Parallel()
	a, p := oursTutorialBench(t)
	view := viewOf(t, a, p)
	a.m.MapLoaded(p, a.now)
	seen, presenters := 0, 0
	marker := func(gi, pos int) bool { return gi == 0x956 && pos == 44 }
	for step := 0; step < 160; step++ {
		a.run(0.25)
		box := a.boxes[p]
		for ; seen < len(box.entities); seen++ {
			if ack, ok := box.entities[seen].Stream.(interface{ Arrived(int) }); ok {
				ack.Arrived(box.entities[seen].ChunkLast)
			}
		}
		if g := a.tutorialGuide(); g != nil && step%8 == 0 {
			presenters += checkNoPresenterShows(t, a, view, p.name, g.ID, g.Definition, marker)
		}
	}
	if presenters == 0 {
		t.Errorf("no presenter of the guide was on in the player's view (the check checked nothing)")
	}
}

func p110hero(t *testing.T, prefix string) uint64 {
	t.Helper()
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, prefix) {
			return h.GUID
		}
	}
	t.Fatalf("no hero %s", prefix)
	return 0
}
