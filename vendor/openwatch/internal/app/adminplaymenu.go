// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"openwatch/internal/admin"
	"openwatch/internal/guid"
	"openwatch/internal/lobby/matchmaker"
)

// The acts on the Play menu: how many players start a match, and which maps and modes each queue card plays. The matchmaker's
// setters end by placing the waiting players again, so they run under the lobby's state lock.

func (srv *Server) registerMatchActs(a *admin.Server) {
	a.Handle("match", func(map[string]string) (any, error) {
		reply := matchReply{srv.mm.MinimumPlayers(), []cardNumbers{}}
		for _, m := range srv.mm.Modes() {
			reply.Cards = append(reply.Cards, cardNumbers{guid.Format(m.Card), srv.mm.CardName(m.Card), m.PlayersToStart, m.FillRunning})
		}
		return reply, nil
	})
	pictures := &mapPictures{install: srv.installReader()} // one for all calls: it remembers what it found
	a.Handle("maps", func(args map[string]string) (any, error) { return srv.listMaps(args, pictures) })
	a.HandleAudited("match.set", srv.setMatch, "card", "players", "fill")
	a.Handle("card", srv.showCard)
	a.HandleAudited("card.maps", srv.switchCardMaps, "card", "state", "map", "mode")
	a.HandleAudited("card.only", srv.leaveOnePair, "card", "map", "mode")
	a.HandleAudited("card.reset", srv.resetCard, "card")
}

type cardNumbers struct {
	Card           string `json:"card"`
	Name           string `json:"name"`
	PlayersToStart int    `json:"players_to_start"`
	FillRunning    bool   `json:"fill_running"`
}

type matchReply struct {
	PlayersToStart int           `json:"players_to_start"`
	Cards          []cardNumbers `json:"cards"`
}

const maxPlayersToStart = 64

func (srv *Server) setMatch(args map[string]string) (any, error) {
	players, err := numberArg("players", args["players"], 0, maxPlayersToStart)
	if err != nil {
		return nil, err
	}
	fill := word(args["fill"])
	if strings.TrimSpace(args["card"]) == "" {
		if fill != "" {
			return nil, errors.New("fill belongs to a card: name the card, or leave fill out")
		}
		if err := srv.locked(func() error { return srv.mm.SetMinimumPlayers(players) }); err != nil {
			return nil, err // the matchmaker says itself that the number is set but not kept
		}
		return struct {
			matchReply
			Message string `json:"message"`
		}{matchReply{players, []cardNumbers{}}, "a match of a card without a number of its own starts with " + playersText(players)}, nil
	}
	card, err := srv.cardArg(args)
	if err != nil {
		return nil, err
	}
	var fills bool
	switch fill {
	case "on", "true":
		fills = true
	case "off", "false", "":
	default:
		return nil, fmt.Errorf("fill is %q, not on or off", args["fill"])
	}
	if err := srv.locked(func() error { return srv.mm.SetMode(card, players, fills) }); err != nil {
		return nil, notKept(err)
	}
	name, joins := srv.mm.CardName(card), "do not join"
	if fills {
		joins = "join"
	}
	starts := playersText(players)
	if players == 0 {
		starts = "the server-wide number of players"
	}
	return struct {
		cardNumbers
		Message string `json:"message"`
	}{cardNumbers{guid.Format(card), name, players, fills},
		fmt.Sprintf("%s starts with %s; searching players %s its running matches", name, starts, joins)}, nil
}

func playersText(n int) string {
	switch n {
	case 0:
		return "full teams"
	case 1:
		return "1 player"
	}
	return fmt.Sprintf("%d players", n)
}

// cardArg is the queue card that the argument card names.
func (srv *Server) cardArg(args map[string]string) (uint64, error) { return srv.findCard(args["card"]) }

func (srv *Server) findCard(text string) (uint64, error) {
	text = strings.TrimSpace(text)
	if text == "" { // the queue table has a card without a name, which an empty text would find
		return 0, errors.New("no queue card is named: openwatch admin card lists them")
	}
	return srv.mm.FindCard(text)
}

type mapRow struct {
	GUID    string               `json:"guid"`
	Name    string               `json:"name"`
	Modes   []matchmaker.MapMode `json:"modes,omitzero"` // omitzero keeps the [] of a field that was asked for
	Cards   []matchmaker.MapCard `json:"cards,omitzero"`
	Picture string               `json:"picture,omitempty"`
}

type mapsReply struct {
	Maps         []mapRow `json:"maps"`
	PictureError string   `json:"picture_error,omitempty"`
}

func (srv *Server) listMaps(args map[string]string, pictures *mapPictures) (any, error) {
	want, err := fieldsArg(args["fields"], []string{"modes", "cards", "picture"})
	if err != nil {
		return nil, err
	}
	var cards map[uint64][]matchmaker.MapCard
	if want["cards"] {
		cards = srv.mm.MapCards()
	}
	reply := mapsReply{Maps: []mapRow{}}
	unread, first := 0, ""
	for _, choice := range srv.mm.MapChoices() {
		row := mapRow{GUID: choice.GUID, Name: choice.Name}
		id, err := guid.Parse(choice.GUID)
		if err != nil {
			return nil, err
		}
		if want["modes"] {
			row.Modes = srv.mm.MapModes(id)
		}
		if want["cards"] {
			row.Cards = append([]matchmaker.MapCard{}, cards[id]...)
		}
		if want["picture"] && reply.PictureError == "" {
			picture, err := pictures.texture(id)
			var closed errInstall
			switch {
			case errors.As(err, &closed):
				reply.PictureError = err.Error()
			case err != nil:
				if unread++; first == "" {
					first = fmt.Sprintf("%s: %v", choice.Name, err)
				}
			case picture != 0:
				row.Picture = guid.Format(picture)
			}
		}
		reply.Maps = append(reply.Maps, row)
	}
	if unread > 0 {
		reply.PictureError = fmt.Sprintf("the pictures of %d maps could not be read; the first is %s", unread, first)
	}
	return reply, nil
}

type unhostedMode struct {
	Mode string `json:"mode"`
	Name string `json:"name"`
	Why  string `json:"why"`
}

type cardRow struct {
	matchmaker.CardChoice
	Modes       []matchmaker.ModeInfo `json:"modes,omitzero"`
	Competitive *bool                 `json:"competitive,omitempty"`
	Shown       string                `json:"shown,omitempty"`
	Live        *bool                 `json:"live,omitempty"`
	HostableWhy []unhostedMode        `json:"hostable_why,omitzero"`
	PairList    []matchmaker.Pair     `json:"pair_list,omitempty"`
}

func (srv *Server) showCard(args map[string]string) (any, error) {
	want, err := fieldsArg(args["fields"], []string{"modes", "competitive", "shown", "live", "hostable_why"})
	if err != nil {
		return nil, err
	}
	var card uint64
	which := word(args["card"])
	if which != "" && which != "all" {
		if card, err = srv.cardArg(args); err != nil {
			return nil, err
		}
	}
	fill, err := srv.cardFields(want)
	if err != nil {
		return nil, err
	}
	if card != 0 {
		choice, _ := srv.mm.Card(card)
		return struct {
			Card  cardRow           `json:"card"`
			Pairs []matchmaker.Pair `json:"pairs"`
		}{fill(card, choice), srv.mm.Pairs(card)}, nil
	}
	rows := []cardRow{}
	for _, choice := range srv.mm.Cards() {
		id, err := guid.Parse(choice.Card)
		if err != nil {
			return nil, err
		}
		row := fill(id, choice)
		if which == "all" {
			row.PairList = srv.mm.Pairs(id)
		}
		rows = append(rows, row)
	}
	return map[string][]cardRow{"cards": rows}, nil
}

// cardFields is what adds the wanted fields to a card's row. It reads once what all rows of a reply need.
func (srv *Server) cardFields(want map[string]bool) (func(card uint64, choice matchmaker.CardChoice) cardRow, error) {
	var shown func(index int) string
	if want["shown"] {
		shown = srv.lobby.Content.Arcade.ShownFunc()
	}
	var live map[int]bool
	if want["live"] {
		err := srv.locked(func() (err error) {
			live, err = srv.cardsOnScreen()
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return func(card uint64, choice matchmaker.CardChoice) cardRow {
		row := cardRow{CardChoice: choice}
		index := int(card & 0xFFFFFFFF)
		if want["modes"] {
			row.Modes = srv.mm.CardModes(card)
		}
		if want["competitive"] {
			competitive := srv.mm.Competitive(card)
			row.Competitive = &competitive
		}
		if want["shown"] {
			row.Shown = shown(index)
		}
		if want["live"] {
			on := live[index]
			row.Live = &on
		}
		if want["hostable_why"] {
			row.HostableWhy = []unhostedMode{}
			for _, m := range srv.mm.CardModes(card) {
				if m.Pairs == 0 {
					row.HostableWhy = append(row.HostableWhy, unhostedMode{m.Mode, m.Name, m.Why})
				}
			}
		}
		return row
	}, nil
}

// cardsOnScreen are the indexes of the cards that a saved account or a new one is shown now. The caller holds the lobby's state lock.
func (srv *Server) cardsOnScreen() (map[int]bool, error) {
	template, err := srv.lobby.Accounts.Template()
	if err != nil {
		return nil, err
	}
	on := map[int]bool{}
	for _, index := range srv.lobby.Content.ShownCards(template, withChange) {
		on[index] = true
	}
	for _, name := range srv.lobby.Accounts.AllSaved() {
		p, err := srv.lobby.Accounts.ProfileOf(name)
		if err != nil {
			return nil, err
		}
		for _, index := range srv.lobby.Content.ShownCards(p, withChange) {
			on[index] = true
		}
	}
	return on, nil
}

// mapsArg reads one map, several with semicolons between them, or all (nil). one says that a single map was named.
func (srv *Server) mapsArg(text string) (maps []uint64, one bool, err error) {
	if word(text) == "all" {
		return nil, false, nil
	}
	parts := strings.Split(text, ";")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, false, fmt.Errorf("map is %q, which has an empty place: give a map, several with ; between them, or all", text)
		}
		id, err := srv.mm.FindMap(part)
		if err != nil {
			return nil, false, err
		}
		if slices.Contains(maps, id) {
			return nil, false, fmt.Errorf("the map %q is named twice", part)
		}
		maps = append(maps, id)
	}
	return maps, len(parts) == 1, nil
}

// modeArg reads the argument mode as a mode of the card; 0 when there is none, which stands for every mode.
func (srv *Server) modeArg(card uint64, args map[string]string) (uint64, error) {
	text := strings.TrimSpace(args["mode"])
	if text == "" {
		return 0, nil
	}
	return srv.mm.FindModeOf(card, text)
}

type cardChange struct {
	Card    string   `json:"card"`
	Map     string   `json:"map,omitempty"`
	Maps    []string `json:"maps,omitempty"`
	Mode    string   `json:"mode,omitempty"`
	On      bool     `json:"on"`
	Message string   `json:"message"`
}

// modeText is a mode in a message, and the GUID in a reply; the GUID is empty for every mode.
func (srv *Server) modeText(card, mode uint64) (label, id string) {
	if mode == 0 {
		return "every mode", ""
	}
	return srv.mm.ModeLabel(card, mode), guid.Format(mode)
}

func (srv *Server) mapText(id uint64) string {
	name, _ := srv.mm.MapName(id)
	return fmt.Sprintf("%s (%s)", name, guid.Format(id))
}

func (srv *Server) switchCardMaps(args map[string]string) (any, error) {
	card, err := srv.cardArg(args)
	if err != nil {
		return nil, err
	}
	state := word(args["state"])
	if state != "on" && state != "off" {
		return nil, fmt.Errorf("state is %q, not on or off", args["state"])
	}
	maps, one, err := srv.mapsArg(args["map"])
	if err != nil {
		return nil, err
	}
	mode, err := srv.modeArg(card, args)
	if err != nil {
		return nil, err
	}
	var switched []uint64
	err = srv.locked(func() (err error) {
		switched, err = srv.mm.SetPairs(card, maps, mode, state == "on")
		return err
	})
	if err != nil {
		if switched != nil { // the maps come with the error of a failed write, never with a refusal
			err = notKept(err)
		}
		return nil, err
	}
	reply := cardChange{Card: guid.Format(card), On: state == "on"}
	what := fmt.Sprintf("%d maps", len(switched))
	if one {
		reply.Map, what = guid.Format(switched[0]), srv.mapText(switched[0])
	} else {
		for _, id := range switched {
			reply.Maps = append(reply.Maps, guid.Format(id))
		}
	}
	in, modeID := srv.modeText(card, mode)
	reply.Mode = modeID
	reply.Message = fmt.Sprintf("%s: %s switched %s in %s", srv.mm.CardName(card), what, state, in)
	return reply, nil
}

func (srv *Server) leaveOnePair(args map[string]string) (any, error) {
	card, err := srv.cardArg(args)
	if err != nil {
		return nil, err
	}
	mapID, err := srv.mm.FindMap(strings.TrimSpace(args["map"]))
	if err != nil {
		return nil, err
	}
	mode, err := srv.modeArg(card, args)
	if err != nil {
		return nil, err
	}
	in, modeID := srv.modeText(card, mode)
	err = srv.locked(func() error {
		err := srv.mm.OnlyPair(card, mapID, mode)
		if err != nil && onlyOn(srv.mm.Pairs(card), guid.Format(mapID), modeID) {
			return notKept(err)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return cardChange{Card: guid.Format(card), Map: guid.Format(mapID), Mode: modeID, On: true,
		Message: fmt.Sprintf("%s plays only %s, in %s", srv.mm.CardName(card), srv.mapText(mapID), in)}, nil
}

// onlyOn says whether the pairs that are on are those of one map, in one mode when there is one. OnlyPair gives a refusal and a
// failed write as the same kind of error, and only after a failed write the card is like this.
func onlyOn(pairs []matchmaker.Pair, mapID, mode string) bool {
	found := false
	for _, p := range pairs {
		if !p.On {
			continue
		}
		if p.Unplayable || p.Map != mapID || mode != "" && p.Mode != mode {
			return false
		}
		found = true
	}
	return found
}

func (srv *Server) resetCard(args map[string]string) (any, error) {
	card, err := srv.cardArg(args)
	if err != nil {
		return nil, err
	}
	if err := srv.locked(func() error { return srv.mm.ClearPairs(card) }); err != nil {
		return nil, notKept(err)
	}
	return cardChange{Card: guid.Format(card), Message: srv.mm.CardName(card) + " plays the maps and modes of its own data again"}, nil
}
