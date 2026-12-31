// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
)

// The hero that stands in the main menu.
//
// A profile can ask for a hero by name, "random", "none", or a PvE character. A picked hero goes to the client
// through a retail config key that can put any loaded hero record in the menu (MenuHeroKey). The client
// applies it live, so a change shows at once. PvE characters have no lobby idle animation and
// stand in a bind pose.

// pveNPCs are the PvE characters, with the index of their hero record.
var pveNPCs = []struct {
	Name  string
	Index uint64
}{
	{"Null Sector Eradicator", 0x173},
	{"Null Sector Slicer", 0x178},
	{"Null Sector Nulltrooper", 0x179},
	{"Null Sector Detonator", 0x17C},
	{"Talon Trooper", 0x1AC},
	{"Talon Sniper", 0x1B8},
	{"Talon Heavy Assault", 0x1BA},
	{"Talon Assassin", 0x1BB},
	{"Talon Enforcer", 0x1CE},
	{"Junkenstein Zomnic", 0x175},
	{"Junkenstein Shock-Tire", 0x176},
	{"Junkenstein Zombardier", 0x177},
	{"B.O.B.", 0x21D},
}

// PVENames are the PvE characters that can stand in the lobby.
func PVENames() []string {
	names := make([]string, len(pveNPCs))
	for i, n := range pveNPCs {
		names[i] = n.Name
	}
	return names
}

// PVECharacter is the GUID of the PvE character chosen as the menu hero, or 0.
func PVECharacter(p *accounts.Profile) uint64 {
	wanted := strings.ToLower(strings.TrimSpace(p.LobbyHero))
	for _, n := range pveNPCs {
		if strings.ToLower(n.Name) == wanted {
			return guidname.TypeHero | n.Index
		}
	}
	return 0
}

// MenuHero decides which hero stands in a player's main menu.
type MenuHero struct {
	collection *Collection
	pick       func(n int) int // a random index below n

	mu          sync.Mutex        // guards randomPicks and lastChoice
	randomPicks map[string]uint64 // player name to hero, kept until the next login
	lastChoice  map[string]string // player name to the lobby_hero seen last time
}

// NewMenuHero returns a MenuHero. pick chooses a random index below n; nil means the system's random numbers.
func NewMenuHero(c *Collection, pick func(n int) int) *MenuHero {
	if pick == nil {
		pick = rand.IntN
	}
	return &MenuHero{collection: c, pick: pick, randomPicks: map[string]uint64{}, lastChoice: map[string]string{}}
}

// Choose is the hero GUID for the party card and career stats, or 0 for "none". A PvE character is not a
// catalog hero, so it gets the random pick here.
func (m *MenuHero) Choose(p *accounts.Profile) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.choose(p)
}

func (m *MenuHero) choose(p *accounts.Profile) uint64 {
	choice := strings.TrimSpace(p.LobbyHero)
	if choice == "" {
		choice = "random"
	}
	if last, seen := m.lastChoice[p.PlayerName]; !seen || last != choice {
		m.lastChoice[p.PlayerName] = choice
		delete(m.randomPicks, p.PlayerName) // switching to "random" picks a new hero
	}
	switch strings.ToLower(choice) {
	case "none":
		return 0
	case "random":
	default:
		if hero, ok := m.heroByNameOrGUID(choice); ok && m.collection.HasHero(hero) {
			return hero
		}
	}
	if hero, ok := m.randomPicks[p.PlayerName]; ok {
		return hero
	}
	heroes := m.collection.Heroes
	hero := heroes[m.pick(len(heroes))]
	m.randomPicks[p.PlayerName] = hero
	return hero
}

// Picked is the hero the profile picked for the menu, or 0 for random, none or a PvE character.
func (m *MenuHero) Picked(p *accounts.Profile) uint64 {
	switch strings.ToLower(strings.TrimSpace(p.LobbyHero)) {
	case "", "random", "none":
		return 0
	}
	if hero, ok := m.heroByNameOrGUID(strings.TrimSpace(p.LobbyHero)); ok && m.collection.HasHero(hero) {
		return hero
	}
	return 0
}

// MenuGUID is the hero record to put in the menu through MenuHeroKey, or 0 to leave it alone.
//
// Only a hero the player picked goes through the key. With "random" or "none" the menu keeps what the event
// scene brings, such as the OWL lobby's hero.
func (m *MenuHero) MenuGUID(p *accounts.Profile) uint64 {
	if npc := PVECharacter(p); npc != 0 {
		return npc
	}
	choice := strings.ToLower(strings.TrimSpace(p.LobbyHero))
	if choice == "" || choice == "random" || choice == "none" {
		return 0
	}
	return m.Choose(p)
}

// Reroll forgets the random pick, so the next Choose picks again.
func (m *MenuHero) Reroll(p *accounts.Profile) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.randomPicks, p.PlayerName)
}

func (m *MenuHero) heroByNameOrGUID(choice string) (uint64, bool) {
	if hero, ok := m.collection.Items.HeroByName(choice); ok {
		return hero, true
	}
	if strings.HasPrefix(strings.ToLower(choice), "0x") {
		if n, err := strconv.ParseUint(choice[2:], 16, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}
