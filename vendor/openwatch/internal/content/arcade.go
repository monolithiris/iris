// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
	"openwatch/internal/jamgroups"
)

// The Arcade: its cards (39802), their dates (39810) and how busy each one is (39804).
//
// The cards follow the active events: the events' card groups first, then the everyday cards, up to the seven
// slots the Arcade screen has. An operator's choices come on top (arcadeslots.go). The list is flat: the client puts a card
// under the topmost group of its menu node, so the cards of a group always go together.
//
// A card is the wire form of its 0C7 asset (data/arcade_cards_174.json). The server adds how long it stays and
// whether it is permanent. 39802 also carries the Quick Play card (+0x18) and the season's competitive cards
// (+0xD0) in the same form.

const (
	arcadeSlots = 7
	defaultBusy = 0.1
)

// A card group is the 0C7 indexes the Arcade menu files under one node; each group takes one slot.
type cardGroup []int

func rangeGroup(from, to int) []int {
	var out []int
	for i := from; i < to; i++ {
		out = append(out, i)
	}
	return out
}

func join(parts ...[]int) cardGroup {
	var out cardGroup
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

var (
	lunarBrawls         = cardGroup{0x1A3, 0x25, 0x10C} // Bounty Hunter, Capture the Flag, CTF Blitz
	competitiveCTFCards = cardGroup{0x1C3}
	// Freezethaw, Snowball Deathmatch, Yeti Hunter (two cards), Snowball Offensive.
	winterBrawls = cardGroup{0x98, 0x107, 0x4B, 0x5B, 0x1F}
	junkenstein  = join([]int{0x3C, 0x3D, 0x4A, 0x3E}, // Junkenstein's Revenge
		[]int{0x43, 0x44, 0x49, 0x45}, // Endless Revenge
		rangeGroup(0x16B, 0x171))      // its challenges
	lucioball       = cardGroup{0x132, 0x35, 0x1AD}                               // Lucioball Remix, Lucioball, Copa Lucioball
	missionArchives = join([]int{0x29, 0x24, 0x2A, 0x2B, 0x2C, 0x28, 0x2D, 0x2E}, // Uprising
		[]int{0x58, 0x3A, 0x59, 0x5A, 0x66, 0x67, 0x68, 0x69}, // Retribution
		rangeGroup(0x8A, 0x92))                                // Storm Rising
	challengeMissions = cardGroup{0x119, 0x112, 0x1A9, 0x116, 0x127, 0x1AA, 0x111, 0x11B, 0x1AB}
	seasonalBrawls    = []cardGroup{winterBrawls, junkenstein, lucioball, missionArchives, lunarBrawls}
)

// The card groups an event brings: those of its type, then those of its celebration. They follow from the event's data and not
// from its name, so an add-on's edition of a yearly event brings the cards of that event.
var (
	typeCards = map[uint64][]cardGroup{
		catalog.KindLunar:     {lunarBrawls},
		catalog.KindWinter:    {winterBrawls},
		catalog.KindHalloween: {junkenstein},
		catalog.KindSummer:    {lucioball},
		catalog.KindArchives:  {missionArchives, challengeMissions},
		// The anniversary brought back every seasonal brawl.
		catalog.KindAnniversary: seasonalBrawls,
	}
	celebrationCards = map[uint64][]cardGroup{
		0x105: {competitiveCTFCards}, // the season of Lunar New Year 2022 alone
		0xFA:  {{0x1AE}, {0x1B0}},    // Malevento Deathmatch, Malevento Team Deathmatch
	}
)

func groupsOf(event catalog.EventDef) []cardGroup {
	return slices.Concat(typeCards[event.Kind], celebrationCards[event.Celebration])
}

// The everyday cards: Kanezaka Deathmatch and Team Deathmatch every day, more daily modes that change with the
// date (No Limits among them) in the slots events leave free, then Quick Play Classic and Mystery Heroes. Each card
// is its own menu group. With five event groups (the anniversary) those last two do not fit.
var (
	fixedDaily    = []int{0x15C, 0x34} // Kanezaka Deathmatch, Team Deathmatch
	rotatingDaily = []int{
		0x1C, // No Limits
		0x64, // CTF: Ayutthaya Only
		0xAD, // Mirrored Deathmatch
		0x1,  // Total Mayhem
		0x33, // Low Gravity
		0x1E, // Elimination
		0x3B, // Deathmatch
		0x1D, // Mystery Duel
		0x30, // Limited Duel
		0xA6, // Hero Gauntlet
		0x7A, // Petra Deathmatch
		0x47, // Chateau Deathmatch
	}
	permanent = []int{0xEF, 0x2}                                // Quick Play Classic, Mystery Heroes
	flag12    = map[int]bool{0x1C: true, 0xEF: true, 0x2: true} // card flag 12 is set on No Limits, Quick Play Classic, Mystery Heroes
)

// isDaily: shown with 24 hours left.
func isDaily(card int) bool {
	return slices.Contains(fixedDaily, card) || slices.Contains(rotatingDaily, card)
}

// arcadeCard is a card asset in data/arcade_cards_174.json.
type arcadeCard struct {
	Identifier string   `json:"identifier"`
	Display    string   `json:"display"`
	Rewards    []string `json:"rewards"`
	Flags      []bool   `json:"flags"`
	Roles      bool     `json:"roles"`
	Passes     string   `json:"passes"`
}

// Arcade builds the Arcade messages.
type Arcade struct {
	ranked *Ranked
	cards  map[string]arcadeCard
	mu     sync.Mutex    // guards chosen
	chosen map[int]Group // the operator's choices by slot; a Group without cards leaves the slot empty
}

// NewArcade reads the card assets from dataDir.
func NewArcade(ranked *Ranked, dataDir string) (*Arcade, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, "arcade_cards_174.json"))
	if err != nil {
		return nil, err
	}
	a := &Arcade{ranked: ranked}
	if err := json.Unmarshal(raw, &a.cards); err != nil {
		return nil, fmt.Errorf("arcade cards: %w", err)
	}
	return a, nil
}

func cardKey(index uint64) string { return fmt.Sprintf("0x%X", index) }

// HasRoles reports whether a mode card (a full 0C7 key or its index) is a role queue.
func (a *Arcade) HasRoles(card uint64) bool {
	entry, ok := a.cards[cardKey(card&0xFFFFFFFF)]
	return ok && entry.Roles
}

// PassPool is the priority pass pool of a mode card, 0 when it takes no passes.
func (a *Arcade) PassPool(card uint64) uint64 {
	entry, ok := a.cards[cardKey(card&0xFFFFFFFF)]
	if !ok {
		return 0
	}
	text := entry.Passes
	if text == "" {
		text = "0x0"
	}
	n, err := guid.Parse(text)
	if err != nil {
		return 0
	}
	return n
}

// Messages are 39802, 39810 and 39804 for the profile's Arcade, in that order.
func (a *Arcade) Messages(p *accounts.Profile, now float64, patched bool) (out []Msg, err error) {
	defer guard(&err)
	cards := a.Cards(p, now, patched)
	lists := a.cardLists(cards, p)
	windows := make([]any, len(cards))
	for i, card := range cards {
		windows[i] = window(card, now)
	}
	return []Msg{
		{jamgroups.Arcade, 39802, lists},
		{jamgroups.Arcade, 39810, Message{"+0x78": windows}},
		{jamgroups.Arcade, 39804, a.busy(cards)},
	}, nil
}

// CompetitiveCards are the competitive cards among the Arcade's (asset flag 0, card +0xA9), full 0C7 keys.
// The group finder offers each as a game type, and each runs a season.
// The running season's own cards are left out, which an operator can put in a slot too: the ranked state lists them already.
func (a *Arcade) CompetitiveCards(p *accounts.Profile, now float64, patched bool) []uint64 {
	var out []uint64
	season := a.seasonCards()
	for _, card := range a.Cards(p, now, patched) {
		if slices.Contains(season, card) {
			continue
		}
		if entry := a.cards[cardKey(uint64(card))]; len(entry.Flags) > 0 && entry.Flags[0] {
			out = append(out, guidname.TypeCard|uint64(card))
		}
	}
	return out
}

// seasonCards are the running season's card and its open queue card, if it has one.
func (a *Arcade) seasonCards() []int {
	season := a.ranked.Current()
	cards := []int{int(season.Card & 0xFFFFFFFF)}
	if season.OpenCard != 0 {
		cards = append(cards, int(season.OpenCard&0xFFFFFFFF))
	}
	return cards
}

func (a *Arcade) cardLists(cards []int, p *accounts.Profile) Message {
	out := make([]any, len(cards))
	for i, card := range cards {
		out[i] = a.card(card)
	}
	return Message{"+0x78": Message{"+0x0": out, "+0x18": a.listed(quickPlayCard, 0), "+0xD0": a.competitive(p)}}
}

// quickPlayCard is the Quick Play card (0C7).
const quickPlayCard = 0xED

// listed is a card of the Quick Play or competitive playlist: permanent (flag 12), its role queue flag (22) as
// its asset says, and parent the card it is listed under (0 for none).
func (a *Arcade) listed(index int, parent uint64) Message {
	card := a.card(index)
	card["+0xA8"] = true
	card["+0xB2"] = a.cards[cardKey(uint64(index))].Roles
	card["+0x80"] = parent
	return card
}

// competitive is the season's cards: its own card, with its open queue card (if any) as a sub-card, then the open
// queue card itself under it.
func (a *Arcade) competitive(p *accounts.Profile) []any {
	season := a.ranked.Current()
	main := a.listed(int(season.Card&0xFFFFFFFF), 0)
	main["+0x88"] = []any{}
	cards := []any{main}
	if season.OpenCard != 0 {
		main["+0x88"] = []any{season.OpenCard}
		cards = append(cards, a.listed(int(season.OpenCard&0xFFFFFFFF), season.Card))
	}
	return cards
}

func (a *Arcade) card(index int) Message {
	data, ok := a.cards[cardKey(uint64(index))]
	if !ok {
		bad("no arcade card 0x%X", index)
	}
	// Flags 12-22: permanent, the seven from the asset, two unused, role queue.
	flags := []bool{flag12[index]}
	flags = append(flags, data.Flags...)
	flags = append(flags, false, false, false)
	identifier, err := guid.Parse(data.Identifier)
	if err != nil {
		bad("arcade card 0x%X: identifier", index)
	}
	display, err := guid.Parse(data.Display)
	if err != nil {
		bad("arcade card 0x%X: display", index)
	}
	rewards := make([]any, len(data.Rewards))
	for i, r := range data.Rewards {
		if rewards[i], err = guid.Parse(r); err != nil {
			bad("arcade card 0x%X: reward", index)
		}
	}
	daily := 0
	if isDaily(index) {
		daily = 24
	}
	card := Message{
		"+0x0": guidname.TypeCard | uint64(index), "+0x8": 0, "+0x10": identifier, "+0x18": display,
		"+0x20": rewards, "+0x38": []any{}, "+0x50": []any{}, "+0x68": []any{}, "+0x80": 0,
		"+0x88": []any{}, "+0xA0": 0, "+0xA4": daily,
	}
	for number, flag := range flags {
		card[fmt.Sprintf("+0x%X", 0xA8+number)] = flag
	}
	return card
}

func window(card int, now float64) Message {
	return Message{"+0x0": guidname.TypeCard | uint64(card), "+0x8": int64(now) - Day, "+0x10": int64(now) + 30*Day}
}

// busy is how busy each card is: one value for every card.
func (a *Arcade) busy(cards []int) Message {
	entries := make([]any, len(cards))
	for i, card := range cards {
		entries[i] = Message{"+0x0": guidname.TypeCard | uint64(card), "+0x8": defaultBusy}
	}
	return Message{"+0x78": entries}
}
