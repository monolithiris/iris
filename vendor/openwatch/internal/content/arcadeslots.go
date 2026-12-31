// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
)

// The Arcade's slots: seven places for one card group each. The account's event and the date fill them, and an operator can
// put another group in a slot, or nothing, for every account.

// Why a slot shows its group.
const (
	WhyEvent     = "event"          // the account's event brings it
	WhyFixed     = "daily-fixed"    // a daily card that is there every day
	WhyRotating  = "daily-rotating" // a daily card of the rotation
	WhyPermanent = "permanent"
	WhyOperator  = "operator" // the operator chose it
)

// Slot is one place of the Arcade as a client is shown it. A slot that shows nothing has no Lead, Cards and Why.
type Slot struct {
	Number int
	Lead   int // the group's first card, which names it
	Cards  []int
	Why    string
	Event  string // the profile's event, for WhyEvent
	Own    int    // the lead of the group the game itself has here
}

// Group is a card group that a slot can show.
type Group struct {
	Lead   int
	Cards  []int
	Events []string // the presets whose event brings it
	Why    string   // what puts it in the Arcade without an operator; "" for a card that is never there
}

// ofGame reports whether every client can be shown the group: it is no event's, or one of 1.74's own events has it.
func (g Group) ofGame() bool {
	return len(g.Events) == 0 || slices.ContainsFunc(catalog.EventPresets, func(p catalog.EventPreset) bool {
		return slices.Contains(g.Events, p.Name)
	})
}

// Serves reports whether the server can show the group now, and why not.
func (g Group) Serves() (ok bool, why string) {
	if g.ofGame() {
		return true, ""
	}
	rows := slices.DeleteFunc(catalog.Presets(), func(p catalog.PresetRow) bool { return !slices.Contains(g.Events, p.Name) })
	reasons := make([]string, len(rows))
	for i, p := range rows {
		ok = ok || p.Available
		reasons[i] = p.Why
	}
	if ok {
		return true, ""
	}
	return false, strings.Join(reasons, "; ")
}

// Capacity is the number of slots.
func (a *Arcade) Capacity() int { return arcadeSlots }

// Groups are all groups that a slot could show: those of the events, then the everyday cards, then every other card the
// data has, on a tile of its own.
func (a *Arcade) Groups() []Group {
	var groups []Group
	listed := map[int]bool{quickPlayCard: true} // Quick Play has a place of its own beside the slots
	for _, row := range catalog.Presets() {
		for _, cards := range groupsOf(row.EventDef) {
			i := slices.IndexFunc(groups, func(g Group) bool { return g.Lead == cards[0] })
			if i < 0 {
				i = len(groups)
				groups = append(groups, Group{Lead: cards[0], Cards: slices.Clone(cards), Why: WhyEvent})
			}
			groups[i].Events = append(groups[i].Events, row.Name)
			for _, card := range cards {
				listed[card] = true
			}
		}
	}
	alone := func(why string, cards []int) {
		for _, card := range cards {
			if !listed[card] {
				groups = append(groups, Group{Lead: card, Cards: []int{card}, Why: why})
				listed[card] = true
			}
		}
	}
	alone(WhyFixed, fixedDaily)
	alone(WhyRotating, rotatingDaily)
	alone(WhyPermanent, permanent)
	var known []int
	for key := range a.cards {
		if index, err := guid.Parse(key); err == nil {
			known = append(known, int(index))
		}
	}
	slices.Sort(known)
	alone("", known)
	return groups
}

// groupWith is the one of the Groups that has a card. No card is in two.
func groupWith(groups []Group, card int) (Group, error) {
	if card == quickPlayCard {
		return Group{}, errors.New("the card Quick Play has a place of its own beside the Arcade's slots and cannot be put in one")
	}
	for _, g := range groups {
		if slices.Contains(g.Cards, card) {
			return g, nil
		}
	}
	return Group{}, fmt.Errorf("no card has the number 0x%X: openwatch admin card lists the cards", card)
}

// EventCards are the card groups a preset's event brings, by the preset's name; nil for none.
func (a *Arcade) EventCards(event string) [][]int {
	var groups [][]int
	for _, row := range catalog.Presets() {
		if row.Name == event {
			for _, cards := range groupsOf(row.EventDef) {
				groups = append(groups, slices.Clone(cards))
			}
		}
	}
	return groups
}

// ShownFunc tells of a card when the Arcade shows it without an operator: "always", "event:" with the presets that bring it,
// "daily" or "never". The events are read once, here.
func (a *Arcade) ShownFunc() func(index int) string {
	events := map[int]string{}
	for _, g := range a.Groups() {
		if g.Why == WhyEvent {
			for _, card := range g.Cards {
				events[card] = "event:" + strings.Join(g.Events, ",")
			}
		}
	}
	return func(index int) string {
		switch {
		case index == quickPlayCard || slices.Contains(fixedDaily, index) || slices.Contains(permanent, index):
			return "always"
		case events[index] != "":
			return events[index]
		case slices.Contains(rotatingDaily, index):
			return "daily"
		}
		return "never"
	}
}

// gameOrder are the groups for a client in the game's own order. The first ones are its slots; the rest fill the slots whose
// group an operator put elsewhere.
func gameOrder(p *accounts.Profile, now float64, patched bool) []Slot {
	var order []Slot
	if event, ok := catalog.ActiveEvent(p.Events, patched); ok {
		name, _ := catalog.ActiveEventName(p.Events)
		for _, cards := range groupsOf(event) {
			order = append(order, Slot{Lead: cards[0], Cards: cards, Why: WhyEvent, Event: name})
		}
	}
	free := max(arcadeSlots-len(order)-len(fixedDaily)-len(permanent), 0)
	alone := func(why string, cards []int) {
		for _, card := range cards {
			order = append(order, Slot{Lead: card, Cards: []int{card}, Why: why})
		}
	}
	days := len(rotatingDaily)
	first := (int(math.Floor(now/Day))%days + days) % days // a server date before 1970 has a day below 0
	rotation := slices.Concat(rotatingDaily[first:], rotatingDaily[:first])
	alone(WhyFixed, fixedDaily)
	alone(WhyRotating, rotation[:free])
	alone(WhyPermanent, permanent)
	alone(WhyRotating, rotation[free:])
	return order
}

// choicesFor are the operator's choices that hold for a client.
func (a *Arcade) choicesFor(patched bool) map[int]Group {
	a.mu.Lock()
	choices := maps.Clone(a.chosen)
	a.mu.Unlock()
	for slot, g := range choices {
		if g.ofGame() {
			continue
		}
		if ok, _ := g.Serves(); !ok || !patched {
			delete(choices, slot)
		}
	}
	return choices
}

// Slots are the Arcade's slots for a client, all of them, the empty ones included. No group is in two.
func (a *Arcade) Slots(p *accounts.Profile, now float64, patched bool) []Slot {
	order, choices := gameOrder(p, now, patched), a.choicesFor(patched)
	taken := map[int]bool{} // by an operator's choice
	for _, g := range choices {
		taken[g.Lead] = true
	}
	slots, spare := order[:arcadeSlots:arcadeSlots], order[arcadeSlots:]
	for i := range slots {
		own := slots[i].Lead
		if g, chosen := choices[i+1]; chosen {
			slots[i] = Slot{Lead: g.Lead, Cards: g.Cards}
			if g.Lead != 0 {
				slots[i].Why = WhyOperator
			}
		} else if taken[own] {
			slots[i] = Slot{}
			for slots[i].Lead == 0 && len(spare) > 0 {
				if !taken[spare[0].Lead] {
					slots[i] = spare[0]
				}
				spare = spare[1:]
			}
		}
		slots[i].Number, slots[i].Own, slots[i].Cards = i+1, own, slices.Clone(slots[i].Cards)
	}
	return slots
}

// Cards are the cards of all slots, in the slots' order.
func (a *Arcade) Cards(p *accounts.Profile, now float64, patched bool) []int {
	var cards []int
	for _, s := range a.Slots(p, now, patched) {
		cards = append(cards, s.Cards...)
	}
	return cards
}

// Choose puts the group that has a card in a slot for every account; card 0 empties the slot. A group that was chosen for
// another slot moves, and moved is that slot, else 0. The caller saves the choice (KeptChoices) and sends it to the clients.
func (a *Arcade) Choose(slot, card int) (g Group, moved int, err error) {
	if card != 0 {
		if g, err = groupWith(a.Groups(), card); err != nil {
			return Group{}, 0, err
		}
		if ok, why := g.Serves(); !ok {
			return Group{}, 0, errors.New(why)
		}
	}
	if moved, err = a.put(slot, g); err != nil {
		return Group{}, 0, err
	}
	return g, moved, nil
}

// put sets the choice of a slot and takes the group out of the slot it was chosen for before.
func (a *Arcade) put(slot int, g Group) (moved int, err error) {
	if err := checkSlot(slot); err != nil {
		return 0, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for other, had := range a.chosen {
		if other != slot && g.Lead != 0 && had.Lead == g.Lead {
			delete(a.chosen, other)
			moved = other
		}
	}
	if a.chosen == nil {
		a.chosen = map[int]Group{}
	}
	g.Cards = slices.Clone(g.Cards) // the caller's stay his own
	a.chosen[slot] = g
	return moved, nil
}

func checkSlot(slot int) error {
	if slot < 1 || slot > arcadeSlots {
		return fmt.Errorf("the Arcade has no slot %d: its slots are 1 to %d", slot, arcadeSlots)
	}
	return nil
}

// Reset takes the choice of a slot out, or every choice for slot 0, and returns how many there were.
func (a *Arcade) Reset(slot int) (int, error) {
	if slot != 0 {
		if err := checkSlot(slot); err != nil {
			return 0, err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	before := len(a.chosen)
	maps.DeleteFunc(a.chosen, func(chosen int, _ Group) bool { return slot == 0 || chosen == slot })
	return before - len(a.chosen), nil
}

// Choices are the operator's choices: slot to the lead of its group, 0 for a slot that was emptied.
func (a *Arcade) Choices() map[int]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	leads := make(map[int]int, len(a.chosen))
	for slot, g := range a.chosen {
		leads[slot] = g.Lead
	}
	return leads
}

// keptEmpty is a slot without cards in the saved choices.
const keptEmpty = "none"

// KeptChoices are the operator's choices as they are saved: the slot's number to the lead's GUID, or none; nil for no choice.
func (a *Arcade) KeptChoices() map[string]string {
	var kept map[string]string
	for slot, lead := range a.Choices() {
		if kept == nil {
			kept = map[string]string{}
		}
		text := keptEmpty
		if lead != 0 {
			text = guid.Format(guidname.TypeCard | uint64(lead))
		}
		kept[strconv.Itoa(slot)] = text
	}
	return kept
}

// RestoreChoices sets saved choices, with an error for each entry that is none. The slots go by rising number, so a group that
// a file edited by hand has twice is in the last one.
func (a *Arcade) RestoreChoices(kept map[string]string) []error {
	groups := a.Groups()
	var failed []error
	for _, slot := range slices.Sorted(maps.Keys(kept)) { // of one digit each, so by number
		if err := a.restore(groups, slot, kept[slot]); err != nil {
			failed = append(failed, fmt.Errorf("slot %q with %q: %w", slot, kept[slot], err))
		}
	}
	return failed
}

func (a *Arcade) restore(groups []Group, slot, text string) error {
	number, _ := strconv.Atoi(slot)
	if strconv.Itoa(number) != slot {
		return errors.New("the slot is not a number")
	}
	var g Group
	if text != keptEmpty {
		card, err := guid.Parse(text)
		if err != nil {
			return errors.New("the group is neither a card's GUID nor " + keptEmpty)
		}
		index := card & 0xFFFFFFFF
		if card != guidname.TypeCard|index || index == 0 {
			return errors.New("the group is no card's GUID")
		}
		if g, err = groupWith(groups, int(index)); err != nil {
			return err
		}
	}
	_, err := a.put(number, g)
	return err
}
