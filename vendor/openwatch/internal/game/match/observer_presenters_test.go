// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
)

// TestAnotherPlayersViewOfAHeroHoldsItsRemotePresenters: the observer frames carry every state the data marks remote-synced,
// the HUD presenters (UXPresenter) too (user 2026-11-03: strip nothing stock would send). Before, observers.Replica dropped a
// hero body's presenters from every client but the owner's ("no spectators here", a rule of ours, not the data's).
func TestAnotherPlayersViewOfAHeroHoldsItsRemotePresenters(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Hero", tankHero, 0}, sceneHero{"Foe", tankHero, 1})
	s.acked = map[*Player]int{}
	hero, foe := s.order[0], s.order[1]
	s.placeFrom(hero, hero, [3]float64{0, 0, 0})
	s.placeFrom(foe, hero, [3]float64{0, 0, 8})
	views := map[*Player]*clientview.Client{foe: viewOf(t, s.a, foe), hero: viewOf(t, s.a, hero)}
	s.drive(1.0, actor{hero, steady(input{})}, actor{foe, steady(input{})})
	server := map[[2]int]bool{}
	for _, inst := range hero.bodyScript.Comp.Instances() {
		for _, n := range inst.Graph.RemoteStates() {
			if st := inst.MadeState(n.State); n.Presenter() && st != nil && st.Active {
				server[[2]int{inst.Graph.Index, n.State}] = true
			}
		}
	}
	if len(server) == 0 {
		t.Fatal("the hero's body holds no active remote presenter: nothing to check")
	}
	ce := views[foe].Entity(hero.body)
	if ce == nil || ce.Body == nil {
		t.Fatal("the foe's client has no statescript of the hero's body")
	}
	seen := map[[2]int]bool{}
	for k, on := range ce.Body.States {
		if on {
			seen[[2]int{ce.Body.Instances[k[0]], k[1]}] = true
		}
	}
	for k := range server {
		if !seen[k] {
			t.Errorf("presenter %X s%d is on in the hero's body but not in the foe's view", k[0], k[1])
		}
	}
}
