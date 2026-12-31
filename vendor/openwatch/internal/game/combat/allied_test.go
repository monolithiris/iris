// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import "testing"

// ffaArena is madeArena in a free-for-all.
type ffaArena struct{ madeArena }

func (ffaArena) FreeForAll() bool { return true }

// ownerOf is a shooter whose player entity is 7.
type ownerOf struct{ shooterOf }

func (ownerOf) PlayerEntity() uint32 { return 7 }

// playerOf is a player whose player entity is entity.
type playerOf struct {
	shooterOf
	entity uint32
}

func (p playerOf) PlayerEntity() uint32 { return p.entity }

// Catches: in a free-for-all the shooter's own turret or mine taken as an enemy's (knocked, struck or met by the shooter's own
// fire), and a turret's fire taken as an enemy's by its owner. Asserts: in a free-for-all only the shooter's own pets, and for a
// pet's fire its owner, are on the shooter's side; in a match of teams the team decides; a made entity of no team is no
// player's ally.
func TestOnlyYourOwnPetIsAnAllyInAFreeForAll(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		ffa  bool
		t    Target
		want bool
	}{
		{"free-for-all, own pet", true, Target{Entity: 9, Team: 4, Pet: true, Master: 7}, true},
		{"free-for-all, another player's pet", true, Target{Entity: 9, Team: 4, Pet: true, Master: 8}, false},
		{"free-for-all, another player", true, Target{Entity: 9, Team: 4}, false},
		{"free-for-all, a pet of no master", true, Target{Entity: 9, Team: 4, Pet: true}, false},
		{"free-for-all, own made entity of no team (Ashe's Dynamite)", true, Target{Entity: 9, Team: -1, Pet: true, Master: 7}, false},
		{"teams, own made entity of no team (Ashe's Dynamite)", false, Target{Entity: 9, Team: -1, Pet: true, Master: 7}, false},
		{"free-for-all, the owner of the firing pet (a turret's shot)", true, Target{Entity: 3, Team: 4, Player: playerOf{entity: 7}}, true},
		{"free-for-all, another player than the firing pet's owner", true, Target{Entity: 3, Team: 4, Player: playerOf{entity: 8}}, false},
		{"teams, a teammate's pet", false, Target{Entity: 9, Team: 0, Pet: true, Master: 8}, true},
		{"teams, an enemy's pet", false, Target{Entity: 9, Team: 1, Pet: true, Master: 8}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			shooter := ownerOf{shooterOf{team: 0}}
			var arena Arena = madeArena{}
			if c.ffa {
				arena, shooter = ffaArena{}, ownerOf{shooterOf{team: 4}}
			}
			comb := &Combat{cfg: Config{Arena: arena}}
			if got := comb.allied(shooter, c.t); got != c.want {
				t.Errorf("allied %v, want %v", got, c.want)
			}
		})
	}
}
