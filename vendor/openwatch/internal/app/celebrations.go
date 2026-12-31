// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/catalog"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
)

// The acts on the lobby events and hero challenges of the accounts. An account runs one event at a time, and at most one
// challenge with it.

// eventOff is the event argument that switches an account's event off.
const eventOff = "off"

// withChange is passed to catalog.ActiveEvent for caller compatibility.
const withChange = true

// registerEventActs registers the acts that pick the accounts' event.
func (srv *Server) registerEventActs(a *admin.Server) {
	a.Handle("events", srv.listEvents)
	a.HandleAudited("event.set", ofAccount(srv.setEvent), "account", "event", "week")
	a.HandleAudited("event.all", srv.setEveryonesEvent, "event", "week")
	a.HandleAudited("event.greet", ofAccount(srv.greetAgain), "account")
}

// registerChallengeActs registers the acts that pick the accounts' hero challenge.
func (srv *Server) registerChallengeActs(a *admin.Server) {
	a.Handle("challenges", listChallenges)
	a.HandleAudited("challenge.set", ofAccount(srv.setChallenge), "account", "challenge")
}

// ofAccount is forAccount for the acts that call the argument account.
func ofAccount(act func(name string, args map[string]string) (any, error)) admin.Act {
	return func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		return act(name, args)
	}
}

// eventRow is one event of the list the admin surface gives.
type eventRow struct {
	Name        string       `json:"name"`
	Celebration string       `json:"celebration"`
	ResourceKey string       `json:"resource_key,omitempty"`
	Greets      bool         `json:"greets"` // it greets an account with a splash or a loot box when it starts
	Addon       string       `json:"addon,omitempty"`
	Available   bool         `json:"available"`
	Why         string       `json:"why,omitempty"`
	Active      bool         `json:"active"`         // new accounts get it
	Cards       []eventCard  `json:"cards,omitzero"` // omitzero keeps the [] of a field that was asked for
	MapSwaps    []mapSwapRow `json:"map_swaps,omitzero"`
}

type eventCard struct {
	namedCard
	Group int `json:"group"` // from 1; the cards of a group take one slot of the Arcade
}

type mapSwapRow struct {
	Base        string `json:"base"`
	BaseName    string `json:"base_name"`
	Variant     string `json:"variant"`
	VariantName string `json:"variant_name"`
}

func (srv *Server) listEvents(args map[string]string) (any, error) {
	want, err := fieldsArg(args["fields"], []string{"cards", "map_swaps"})
	if err != nil {
		return nil, err
	}
	var active string
	err = srv.locked(func() error {
		template, err := srv.lobby.Accounts.Template()
		if err == nil {
			active, _ = catalog.ActiveEventName(template.Events)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	rows := []eventRow{}
	for _, p := range catalog.Presets() {
		row := eventRow{Name: p.Name, Celebration: fmt.Sprintf("0x%X", p.Celebration), Greets: greets(p.EventDef), Addon: p.Addon,
			Available: p.Available, Why: p.Why, Active: p.Available && p.Name == active}
		if p.ResourceKey != 0 {
			row.ResourceKey = fmt.Sprintf("0x%X", p.ResourceKey)
		}
		if want["cards"] {
			row.Cards = []eventCard{}
			for i, group := range srv.lobby.Content.Arcade.EventCards(p.Name) {
				for _, card := range group {
					row.Cards = append(row.Cards, eventCard{srv.namedCard(card), i + 1})
				}
			}
		}
		if want["map_swaps"] {
			row.MapSwaps = []mapSwapRow{}
			for _, s := range srv.lobby.Content.Celebrations.MapSwaps(p.Kind) {
				row.MapSwaps = append(row.MapSwaps, mapSwapRow{guid.Format(s.Base), srv.mapName(s.Base), guid.Format(s.Variant), srv.mapName(s.Variant)})
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// greets reports whether an event greets an account when it starts.
func greets(event catalog.EventDef) bool { return event.Box >= 0 || event.Splash }

// mapName is a map's name, or its GUID when the data has none.
func (srv *Server) mapName(id uint64) string {
	if name, ok := srv.mm.MapName(id); ok {
		return name
	}
	return guid.Format(id)
}

// eventReply answers event.set and event.all.
type eventReply struct {
	Event         string `json:"event"`
	Sees          string `json:"sees,omitempty"`
	WithoutChange int    `json:"without_change"`
	Warning       string `json:"warning,omitempty"`
	Message       string `json:"message"`
}

// newEventReply is the reply without its message, for the event of one account, or of all of them for "".
func (srv *Server) newEventReply(events []string, account string) eventReply {
	reply := eventReply{Event: eventText(events)}
	addon, edition, ok := catalog.UnpatchedSees(events)
	if addon == "" {
		return reply
	}
	sees := "no event"
	reply.Sees = eventOff
	if ok {
		reply.Sees, sees = edition.Name, "1.74's "+edition.Name
	}
	for _, session := range srv.lobby.Sessions() {
		player := session.Account()
		if player != nil && session.LoggedIn() && !session.Ident().Patched && (account == "" || accounts.SameName(player.Name, account)) {
			reply.WithoutChange++
		}
	}
	if reply.WithoutChange > 0 {
		reply.Warning = fmt.Sprintf("connected players whose game lacks the change of the add-on %s: %d; in place of the event %s they see %s",
			addon, reply.WithoutChange, reply.Event, sees)
	}
	return reply
}

func (srv *Server) setEvent(name string, args map[string]string) (any, error) {
	events, week, err := eventArgs(args)
	if err != nil {
		return nil, err
	}
	challenge, err := srv.switchEvent(name, events, week)
	if err != nil {
		return nil, err
	}
	reply := srv.newEventReply(events, name)
	reply.Message = fmt.Sprintf("%s's event is %s", name, reply.Event)
	if challenge != "" {
		reply.Message += ", challenge " + challenge
	}
	return reply, nil
}

// accountsConnectedFirst are the names of every saved account, those in the lobby first: each account a change saves takes some
// milliseconds, so a server with a thousand of them would keep its players waiting for seconds.
func (srv *Server) accountsConnectedFirst() []string {
	online := map[string]bool{}
	for _, sess := range srv.lobby.Sessions() {
		if account := sess.Account(); account != nil {
			online[account.Name] = true
		}
	}
	names := srv.lobby.Accounts.AllSaved()
	return append(slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !online[name] }),
		slices.DeleteFunc(names, func(name string) bool { return online[name] })...)
}

// setEveryonesEvent switches the template first, so that an account made meanwhile has the event too, then every saved account. New
// accounts get the event without a challenge: the template takes only events.
func (srv *Server) setEveryonesEvent(args map[string]string) (any, error) {
	events, week, err := eventArgs(args)
	if err != nil {
		return nil, err
	}
	if _, err := eventWeek(events, week, ""); err != nil {
		return nil, err
	}
	if err := srv.lobby.Accounts.SetTemplateEvents(events); err != nil {
		return nil, fmt.Errorf("no account's event was changed: the one of new accounts could not be saved: %w", err)
	}
	names := srv.accountsConnectedFirst()
	_, err = setEach(names, func(name string) error {
		_, err := srv.switchEvent(name, events, week)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("%w; new accounts have the event: event.all again switches the rest", err)
	}
	reply := srv.newEventReply(events, "")
	reply.Message = fmt.Sprintf("the event of %d accounts and of new accounts is %s", len(names), reply.Event)
	return reply, nil
}

// switchEvent switches an account to one event, or none, with the event's hero challenge (week, from 1; 0 for the
// account's when it runs in the event, else the first), and gives the title of that challenge. The event it had stops: one
// event runs at a time.
func (srv *Server) switchEvent(name string, events []string, week int) (challenge string, err error) {
	_, err = srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		title, err := eventWeek(events, week, p.Challenge)
		if err != nil {
			return nil, err
		}
		p.Events = slices.Clone(events) // event.all gives every account the same list
		setChallengeOf(p, title)
		challenge = title
		return nil, nil
	})
	return challenge, err
}

// greetAgain lets an account's event greet it once more: at once when it is in the lobby, else at its next login.
func (srv *Server) greetAgain(name string, _ map[string]string) (any, error) {
	message := name + "'s event greets again"
	_, err := srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		event, ok := catalog.ActiveEvent(p.Events, withChange)
		if !ok {
			return nil, fmt.Errorf("the account %q has no event", name)
		}
		shown := []catalog.EventDef{event}
		if edition, ok := catalog.ActiveEvent(p.Events, !withChange); ok {
			shown = append(shown, edition)
		}
		if !slices.ContainsFunc(shown, greets) {
			return nil, fmt.Errorf("the event %s never greets: it has neither a loot box nor a splash", eventText(p.Events))
		}
		if slices.ContainsFunc(shown, func(e catalog.EventDef) bool { return e.Box >= 0 }) {
			message += ", and its loot box comes again with that"
		}
		p.GreetedEvents = slices.DeleteFunc(p.GreetedEvents, func(greeted int) bool {
			return slices.ContainsFunc(shown, func(e catalog.EventDef) bool { return greeted == int(e.Celebration) })
		})
		return nil, nil
	})
	return answer(message, err)
}

// eventArgs reads the arguments event and week.
func eventArgs(args map[string]string) (events []string, week int, err error) {
	if events, err = eventNames(args["event"]); err != nil {
		return nil, 0, err
	}
	text := strings.TrimSpace(args["week"])
	if text == "" {
		return events, 0, nil
	}
	if len(events) == 0 {
		return nil, 0, fmt.Errorf("week is %q, but a week is one of an event's, and the event is %s", text, eventOff)
	}
	if week, err = strconv.Atoi(text); err != nil || week < 1 {
		return nil, 0, fmt.Errorf("the week %q is not a number from 1", text)
	}
	return events, week, nil
}

// eventNames is the profile event list an admin act's event argument gives: the one event, or none for "off". An
// unknown name is refused, so that a typo does not quietly leave the players without an event.
func eventNames(event string) ([]string, error) {
	events := []string{}
	name := word(event)
	if name == eventOff {
		return events, nil
	}
	events = append(events, name)
	why := catalog.Unavailable(name)
	if _, runs := catalog.ActiveEvent(events, withChange); !runs && why == "" {
		why = fmt.Sprintf("no event is called %q: openwatch admin events lists them", name)
	}
	if why != "" {
		return nil, errors.New(why)
	}
	return events, nil
}

func eventText(events []string) string {
	if len(events) == 0 {
		return eventOff
	}
	return events[0]
}

// eventWeek is the hero challenge an account takes with events: week (from 1) of the event; for week 0 the account's
// own challenge when that runs in the event, else the first week, else none.
func eventWeek(events []string, week int, own string) (string, error) {
	var weeks []catalog.Challenge
	if len(events) > 0 {
		weeks = catalog.EventChallenges(events[0])
	}
	if week > 0 {
		if week > len(weeks) {
			return "", fmt.Errorf("the event %s has %d weeks of hero challenges", eventText(events), len(weeks))
		}
		return weeks[week-1].Title, nil
	}
	if slices.ContainsFunc(weeks, func(c catalog.Challenge) bool { return c.Title == own }) {
		return own, nil
	}
	if len(weeks) > 0 {
		return weeks[0].Title, nil
	}
	return "", nil
}

// setChallengeOf gives a profile a hero challenge, its wins counted from 0 when the challenge changes.
func setChallengeOf(p *accounts.Profile, title string) {
	if p.Challenge != title {
		p.Challenge, p.ChallengeWins = title, 0
	}
}

// challengeRow is one challenge of the list the admin surface gives.
type challengeRow struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Celebration string `json:"celebration"`
	TierWins    int    `json:"tier_wins"` // the wins a reward tier takes
	Event       string `json:"event"`     // the event it runs in; switching an account to the event gives the first week
}

func listChallenges(map[string]string) (any, error) {
	rows := make([]challengeRow, 0, len(catalog.Challenges))
	for _, c := range catalog.Challenges {
		rows = append(rows, challengeRow{Name: c.Name, Title: c.Title, Celebration: fmt.Sprintf("0x%X", c.Event.Celebration),
			TierWins: catalog.ChallengeTierWins, Event: c.Of})
	}
	return rows, nil
}

// setChallenge gives an account a hero challenge and the event the challenge runs in; off takes the challenge alone.
func (srv *Server) setChallenge(name string, args map[string]string) (any, error) {
	var c catalog.Challenge
	if pick := word(args["challenge"]); pick != eventOff {
		var ok bool
		if c, ok = catalog.ChallengeByName(pick); !ok {
			return nil, fmt.Errorf("no challenge is called %q: openwatch admin challenges lists them", pick)
		}
	}
	_, err := srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		setChallengeOf(p, c.Title)
		if c.Of != "" {
			p.Events = []string{c.Of}
		}
		return nil, nil
	})
	return answer(fmt.Sprintf("%s's challenge is %s", name, cmp.Or(c.Title, eventOff)), err)
}

// accountFieldNames are the fields that accounts and players give of a profile when they are asked for.
var accountFieldNames = []string{"event", "challenge", "side", "balance"}

// accountFields are those fields, each as the act that sets it takes it back.
type accountFields struct {
	Event     string         `json:"event,omitempty"`
	Challenge string         `json:"challenge,omitempty"`
	Side      string         `json:"side,omitempty"`
	Balance   *balanceFields `json:"balance,omitempty"`
}

// profileFields reads the wanted fields. The caller holds the lobby's state lock.
func profileFields(p *accounts.Profile, want map[string]bool) accountFields {
	var f accountFields
	for _, field := range accountFieldNames {
		if !want[field] {
			continue
		}
		switch field {
		case "event": // also one that cannot run now: the operator sees what is set
			f.Event, _ = catalog.ActiveEventName(p.Events)
			f.Event = cmp.Or(f.Event, eventOff)
		case "challenge":
			set, _ := catalog.ChallengeByTitle(p.Challenge)
			f.Challenge = cmp.Or(set.Name, eventOff)
		case "side":
			side, _ := gamehost.ParseSide(p.Side)
			f.Side = cmp.Or(string(side), "none")
		case "balance":
			f.Balance = balanceOf(p)
		}
	}
	return f
}
