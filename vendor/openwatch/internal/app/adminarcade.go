// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"fmt"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
)

// The acts on the Arcade menu: seven slots, each with a group of cards that the client shows as one tile. The game's own
// composition fills them; the operator can put another group in a slot, or nothing, for everybody.

func (srv *Server) registerArcadeActs(a *admin.Server) {
	a.Handle("arcade", srv.showArcade)
	a.HandleAudited("arcade.set", srv.setArcadeSlot, "slot", "group")
	a.HandleAudited("arcade.reset", srv.resetArcade, "slot")
}

const menuNote = "The clients take the change without a new login. A Play screen that is open now may show the former menu until it is " +
	"opened again; that was not checked in the game."

type namedCard struct {
	Card string `json:"card"`
	Name string `json:"name"`
}

type arcadeSlot struct {
	Slot     int         `json:"slot"`
	Group    string      `json:"group,omitempty"`
	Name     string      `json:"name,omitempty"`
	Cards    []namedCard `json:"cards"`
	Why      string      `json:"why"`
	Event    string      `json:"event,omitempty"`
	Own      *namedCard  `json:"own,omitempty"`
	Plays    bool        `json:"plays"`
	PlaysWhy string      `json:"plays_why,omitempty"`
}

type arcadeCandidate struct {
	Group     string   `json:"group"`
	Name      string   `json:"name"`
	Cards     []string `json:"cards"`
	Source    string   `json:"source"`
	Available bool     `json:"available"`
	Why       string   `json:"why,omitempty"`
	Slot      int      `json:"slot,omitempty"`
	Plays     bool     `json:"plays"`
}

type arcadeReply struct {
	Account    string            `json:"account"`
	Event      string            `json:"event"`
	Capacity   int               `json:"capacity"`
	Slots      []arcadeSlot      `json:"slots"`
	Candidates []arcadeCandidate `json:"candidates"`
}

// cardGUIDs are the cards of Arcade indexes.
func cardGUIDs(indexes ...int) []uint64 {
	cards := make([]uint64, len(indexes))
	for i, index := range indexes {
		cards[i] = guidname.TypeCard | uint64(index)
	}
	return cards
}

func (srv *Server) namedCard(index int) namedCard {
	card := cardGUIDs(index)[0]
	return namedCard{guid.Format(card), srv.mm.CardName(card)}
}

// groupPlays says whether a match can be made for one of the cards, and why not: the reason of the first card.
func (srv *Server) groupPlays(cards []uint64) (plays bool, why string) {
	for i, card := range cards {
		choice, known := srv.mm.Card(card)
		switch {
		case known && choice.Pairs > 0:
			return true, ""
		case i > 0:
			continue
		case !known:
			why = "the queue table does not know the card"
			continue
		}
		why = "no map has the modes of the card"
		for _, m := range srv.mm.CardModes(card) {
			if m.Pairs == 0 {
				why = m.Name + ": " + m.Why
				break
			}
		}
	}
	return false, why
}

func (srv *Server) showArcade(args map[string]string) (any, error) {
	if _, err := fieldsArg(args["fields"], nil); err != nil {
		return nil, err
	}
	arcade := srv.lobby.Content.Arcade
	reply := arcadeReply{Account: "template", Event: eventOff, Capacity: arcade.Capacity(), Slots: []arcadeSlot{}, Candidates: []arcadeCandidate{}}
	if name := args["account"]; name != "" {
		if err := accounts.ValidName(name); err != nil {
			return nil, err
		}
		reply.Account = name
	}
	var slots []content.Slot
	var choices map[int]int
	err := srv.locked(func() error {
		p, err := srv.arcadeProfile(args["account"])
		if err != nil {
			return err
		}
		if _, ok := catalog.ActiveEvent(p.Events, withChange); ok {
			reply.Event, _ = catalog.ActiveEventName(p.Events)
		}
		slots, choices = srv.lobby.Content.ArcadeSlots(p, withChange), arcade.Choices()
		return nil
	})
	if err != nil {
		return nil, err
	}
	slotOf := map[int]int{} // by the lead of its group
	for _, s := range slots {
		row := arcadeSlot{Slot: s.Number, Cards: []namedCard{}, Why: s.Why, Event: s.Event}
		if row.Why == "" {
			row.Why = "none"
			if _, chosen := choices[s.Number]; chosen {
				row.Why = content.WhyOperator
			}
		}
		if s.Lead != 0 {
			lead := srv.namedCard(s.Lead)
			row.Group, row.Name = lead.Card, lead.Name
			slotOf[s.Lead] = s.Number
		}
		for _, card := range s.Cards {
			row.Cards = append(row.Cards, srv.namedCard(card))
		}
		if row.Why == content.WhyOperator && s.Own != 0 {
			own := srv.namedCard(s.Own)
			row.Own = &own
		}
		row.Plays, row.PlaysWhy = srv.groupPlays(cardGUIDs(s.Cards...))
		reply.Slots = append(reply.Slots, row)
	}
	for _, g := range arcade.Groups() {
		lead := srv.namedCard(g.Lead)
		row := arcadeCandidate{Group: lead.Card, Name: lead.Name, Source: g.Why, Slot: slotOf[g.Lead]}
		switch {
		case len(g.Events) > 0:
			row.Source = "event:" + strings.Join(g.Events, ",")
		case g.Why == "":
			row.Source = "card"
		}
		for _, card := range cardGUIDs(g.Cards...) {
			row.Cards = append(row.Cards, srv.mm.CardName(card))
		}
		row.Available, row.Why = g.Serves()
		row.Plays, _ = srv.groupPlays(cardGUIDs(g.Cards...))
		reply.Candidates = append(reply.Candidates, row)
	}
	return reply, nil
}

// arcadeProfile is the profile whose Arcade is asked for: a known account's, or the one new accounts copy. The caller holds the
// lobby's state lock.
func (srv *Server) arcadeProfile(name string) (*accounts.Profile, error) {
	if name == "" {
		return srv.lobby.Accounts.Template()
	}
	if err := srv.checkKnown(name); err != nil {
		return nil, err
	}
	return srv.lobby.Accounts.ProfileOf(name)
}

// arcadeCardArg reads a card as its Arcade index; 0 for none, an empty slot.
func (srv *Server) arcadeCardArg(text string) (int, error) {
	if word(text) == "none" {
		return 0, nil
	}
	card, err := guid.Parse(strings.TrimSpace(text))
	if err != nil {
		if card, err = srv.findCard(text); err != nil {
			return 0, fmt.Errorf("%w; none empties the slot", err)
		}
	}
	index := card & 0xFFFFFFFF
	if card != guidname.TypeCard|index || index == 0 {
		return 0, fmt.Errorf("group is %q, which is not the GUID of a queue card", text)
	}
	return int(index), nil
}

func (srv *Server) setArcadeSlot(args map[string]string) (any, error) {
	arcade := srv.lobby.Content.Arcade
	slot, err := numberArg("slot", args["slot"], 1, arcade.Capacity())
	if err != nil {
		return nil, err
	}
	index, err := srv.arcadeCardArg(args["group"])
	if err != nil {
		return nil, err
	}
	reply := struct {
		Slot      int    `json:"slot"`
		Group     string `json:"group,omitempty"`
		Name      string `json:"name,omitempty"`
		MovedFrom int    `json:"moved_from,omitempty"`
		Pushed    int    `json:"pushed"`
		Relogin   bool   `json:"relogin"`
		Warning   string `json:"warning,omitempty"`
		Message   string `json:"message"`
		Note      string `json:"note"`
	}{Slot: slot, Note: menuNote}
	var group content.Group
	err = srv.locked(func() (err error) {
		if group, reply.MovedFrom, err = arcade.Choose(slot, index); err != nil {
			return err
		}
		reply.Pushed, err = srv.keepAndPush()
		return err
	})
	if err != nil {
		return nil, err
	}
	if index == 0 {
		reply.Message = fmt.Sprintf("slot %d of the Arcade shows nothing", slot)
		return reply, nil
	}
	lead := srv.namedCard(group.Lead)
	reply.Group, reply.Name = lead.Card, lead.Name
	reply.Message = fmt.Sprintf("slot %d of the Arcade shows %s (cards: %d)", slot, lead.Name, len(group.Cards))
	if reply.MovedFrom != 0 {
		reply.Message += fmt.Sprintf(", which was in slot %d; that slot is the game's own again", reply.MovedFrom)
	}
	if plays, why := srv.groupPlays(cardGUIDs(group.Cards...)); !plays {
		reply.Warning = fmt.Sprintf("no match can be made for %s: %s", lead.Name, why)
	}
	return reply, nil
}

func (srv *Server) resetArcade(args map[string]string) (any, error) {
	arcade := srv.lobby.Content.Arcade
	reply := struct {
		Slot    int    `json:"slot,omitempty"`
		Reset   int    `json:"reset,omitempty"`
		Pushed  int    `json:"pushed"`
		Relogin bool   `json:"relogin"`
		Message string `json:"message"`
		Note    string `json:"note"`
	}{Note: menuNote}
	where := "every slot of the Arcade is"
	if strings.TrimSpace(args["slot"]) != "" {
		var err error
		if reply.Slot, err = numberArg("slot", args["slot"], 1, arcade.Capacity()); err != nil {
			return nil, err
		}
		where = fmt.Sprintf("slot %d of the Arcade is", reply.Slot)
	}
	err := srv.locked(func() (err error) {
		if reply.Reset, err = arcade.Reset(reply.Slot); err != nil {
			return err
		}
		reply.Pushed, err = srv.keepAndPush()
		return err
	})
	if err != nil {
		return nil, err
	}
	reply.Message = fmt.Sprintf("%s the game's own (choices taken out: %d)", where, reply.Reset)
	return reply, nil
}

// arcadeChoiceRow is one choice of the operator, in the acts changes and arcade.
type arcadeChoiceRow struct {
	Slot  int    `json:"slot"`
	Group string `json:"group,omitempty"`
	Name  string `json:"name,omitempty"`
}

// arcadeChoices are the operator's choices by slot.
func (srv *Server) arcadeChoices() []arcadeChoiceRow {
	arcade := srv.lobby.Content.Arcade
	choices := arcade.Choices()
	rows := []arcadeChoiceRow{}
	for slot := 1; slot <= arcade.Capacity(); slot++ {
		lead, chosen := choices[slot]
		if !chosen {
			continue
		}
		row := arcadeChoiceRow{Slot: slot}
		if lead != 0 {
			card := srv.namedCard(lead)
			row.Group, row.Name = card.Card, card.Name
		}
		rows = append(rows, row)
	}
	return rows
}
