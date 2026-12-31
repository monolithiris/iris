// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// DATA: the street's sniper at location 334 is the cinematic puppet. Its 0x13FB n17 supplies 0xF45 n110's camera source.
// Once n36 sends 0x6B0 to the mode, n29 destroys the puppet, and its camera must no longer be active on the player.
func TestARetributionSniperCinematicReleasesThePlayer(t *testing.T) {
	const location, cameraState, cameraModel, cameraMessage = 334, 53, 13537, 0x02400000000009DB
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	players := []*Player{p, q}
	views := []*clientview.Client{viewOf(t, a, p), viewOf(t, a, q)}
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.runToPlay()
	liveAcked(a, 2, players...)
	w := a.m.waves
	var body uint32
	for _, loc := range a.m.deps.Graphs.AIPlaceables(a.m.maps.MapGUID) {
		if loc.Index != location {
			continue
		}
		eco := w.spawning.ecology(a.m.deps.Graphs)
		actors := a.m.locationActors(eco, loc)
		if len(actors) != 1 {
			t.Fatalf("location %d brings %d actors, want the cinematic puppet", location, len(actors))
		}
		var ok bool
		body, ok = a.m.bringAtLocation(w, 1, actors[0])
		if !ok {
			t.Fatal("location could not make the cinematic puppet")
		}
		break
	}
	if body == 0 {
		t.Fatal("cinematic spawn location absent")
	}
	seen := make([]bool, len(views))
	for end := a.now + 15; a.now < end; {
		liveAcked(a, 0.05, players...)
		finished := a.m.madeSet().Get(body) == nil
		for i, view := range views {
			p := players[i]
			on := view.State(p.body, introGraph, cameraState)
			if on && expr.ToEntity(view.Var(p.body, introGraph, cameraModel)) == body {
				seen[i] = true
			}
			finished = finished && seen[i] && !on && !view.Exists(body) && !p.bodyScript.Comp.Holds(cameraMessage)
		}
		if finished {
			return
		}
	}
	for i, view := range views {
		p := players[i]
		t.Errorf("%s after 15 s: camera played %v, active %v, puppet still exists %v, camera message held %v", p.name,
			seen[i], view.State(p.body, introGraph, cameraState), view.Exists(body), p.bodyScript.Comp.Holds(cameraMessage))
	}
}

// The road director follows the puppet's intro fight with its Outro, which spawns the fighting Sniper at the balcony.
// ASSISTED: the player is placed in the director's trigger after the breach, and the bench clears the other enemies.
func TestARetributionRoadFightContinuesAfterTheSniperCinematic(t *testing.T) {
	const road, intro = 1422, 0x13FB
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.runToPlay()
	a.live(2, p)
	a.jumpToPhase(archives.PhaseRendezvous)
	d := graphDirector(t, a, road)
	p.mover.Relocate(d.trigger[0].Centre)
	sniper, _ := objectHost{a.m}.HeroBody(guidname.HeroSniper)
	var puppet, fighting uint32
	for end := a.now + 50; a.now < end && !d.done; {
		a.live(0.25, p)
		for e := range a.m.madeSet().Each() {
			if !e.Body || e.Died() || a.m.madeTeam(e) != 1 {
				continue
			}
			if e.Definition == sniper {
				if e.Component().Running(intro) != nil {
					puppet = e.ID
					continue
				}
				if puppet != 0 && e.ID != puppet && a.m.madeSet().Get(puppet) == nil {
					fighting = e.ID
				}
			}
			a.m.scriptHealth(e.ID, -1e6)
		}
	}
	if puppet == 0 || fighting == 0 || !d.done {
		t.Fatalf("road director: puppet %08X, next Sniper %08X, finished %v", puppet, fighting, d.done)
	}
}
