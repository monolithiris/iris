// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/admin"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/guid"
	"openwatch/internal/logx"
)

// The acts on the competitive season, one for the whole server. A season runs only when its cards have a record: those of the first
// 32 seasons are in the server's data, later ones are read from the player's install. The order of the two locks is always the
// lobby's state lock, then the install's; opening the install takes long, so it is opened under its own lock alone.

func (srv *Server) registerSeasonActs(a *admin.Server) {
	a.Handle("season", srv.showSeason)
	a.HandleAudited("season.set", srv.setSeason, "season")
}

const seasonNote = "The clients take the season without a new login (36300, 39802). A competitive screen that is open now may show the former " +
	"season until it is opened again; that was not checked in the game."

// Where the record of a season's card is from.
const (
	recordNone    = "none"
	recordData    = "data"
	recordInstall = "install"
)

type seasonText struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type seasonItem struct {
	Item string `json:"item"`
	Name string `json:"name"`
}

type seasonCard struct {
	Card       string       `json:"card"`
	Record     string       `json:"record"`
	Name       seasonText   `json:"name"`
	Second     seasonText   `json:"second"`
	Competitor []seasonItem `json:"competitor"` // the rewards for playing
	Hero       []seasonItem `json:"hero"`       // the rewards for the Top 500
	Start      string       `json:"start,omitempty"`
	End        string       `json:"end,omitempty"`
}

type seasonRow struct {
	Season   int         `json:"season"`
	Roles    bool        `json:"roles"`
	Card     seasonCard  `json:"card"`
	Open     *seasonCard `json:"open,omitempty"`
	Current  bool        `json:"current"`
	Plays    bool        `json:"plays"`
	PlaysWhy string      `json:"plays_why,omitempty"`
}

type seasonChoice struct {
	Season   int    `json:"season"`
	Card     string `json:"card"`
	OpenCard string `json:"open_card,omitempty"`
	Name     string `json:"name"`
	Record   string `json:"record"`
	Current  bool   `json:"current"`
}

type seasonReply struct {
	Season  seasonRow      `json:"season"`
	Default int            `json:"default"`
	Choices []seasonChoice `json:"choices"`
	Install string         `json:"install,omitempty"`
}

// openInstall opens the install before the lobby's state lock is taken. An error here comes again, at once, to who reads next.
func (srv *Server) openInstall() {
	in := srv.installReader()
	in.mu.Lock()
	defer in.mu.Unlock()
	_ = in.open()
}

// readRecord is the content.RecordReader over the install; it notes the cards whose records come from there. The caller holds
// the lobby's state lock.
func (srv *Server) readRecord(card uint64) (catalog.SeasonCard, bool, error) {
	in := srv.installReader()
	in.mu.Lock()
	defer in.mu.Unlock()
	if err := in.open(); err != nil {
		return catalog.SeasonCard{}, false, err
	}
	record, ok, err := in.src.SeasonRecord(in.reg, card)
	if err == nil && ok && !srv.lobby.Content.Ranked.HasRecord(card) {
		if srv.installRecords == nil {
			srv.installRecords = map[uint64]bool{}
		}
		srv.installRecords[card] = true
	}
	return record, ok, err
}

// cardRecord is what is known of a season's card, read under the lobby's state lock.
type cardRecord struct {
	card   uint64
	from   string
	record catalog.SeasonCard
}

func (srv *Server) cardRecord(card uint64) cardRecord {
	record, ok := srv.lobby.Content.Ranked.Record(card)
	from := recordData
	switch {
	case !ok:
		from = recordNone
	case srv.installRecords[card]:
		from = recordInstall
	}
	return cardRecord{card, from, record}
}

// seasonRecords are a season and its cards; open.card is 0 for a season without a card for open queue.
type seasonRecords struct {
	season     content.Season
	main, open cardRecord
}

func (srv *Server) seasonRecords(s content.Season) seasonRecords {
	r := seasonRecords{season: s, main: srv.cardRecord(s.Card)}
	if s.OpenCard != 0 {
		r.open = srv.cardRecord(s.OpenCard)
	}
	return r
}

// from is where the records of both cards are from: a season without one of them cannot run.
func (r seasonRecords) from() string {
	for _, kind := range []string{recordNone, recordInstall} {
		if r.main.from == kind || r.open.from == kind {
			return kind
		}
	}
	return recordData
}

// installTexts gives the English text of a string and the name of an item, both empty when the install does not open. The caller
// holds the install's lock and no other.
func (p *install) installTexts() (text, name func(id uint64) string, err error) {
	if err := p.open(); err != nil {
		none := func(uint64) string { return "" }
		return none, none, err
	}
	return p.text, p.nameOf, nil
}

// seasonRow writes a season out with the texts of the install. The error is the install's; the row then lacks only the texts.
func (srv *Server) seasonRow(r seasonRecords, current bool) (seasonRow, error) {
	row := seasonRow{Season: r.season.Number, Roles: r.season.HasRoles(), Current: current}
	row.Plays, row.PlaysWhy = srv.groupPlays([]uint64{r.main.card})
	in := srv.installReader()
	in.mu.Lock()
	defer in.mu.Unlock()
	text, name, err := in.installTexts()
	card := func(c cardRecord) seasonCard {
		out := seasonCard{Card: guid.Format(c.card), Record: c.from, Competitor: []seasonItem{}, Hero: []seasonItem{}}
		if c.from == recordNone {
			return out
		}
		out.Name = seasonText{guid.Format(c.record.Name), text(c.record.Name)}
		out.Second = seasonText{guid.Format(c.record.Description), text(c.record.Description)}
		for _, item := range c.record.Lists[0x50] {
			out.Competitor = append(out.Competitor, seasonItem{guid.Format(item), name(item)})
		}
		for _, item := range c.record.Lists[0x68] {
			out.Hero = append(out.Hero, seasonItem{guid.Format(item), name(item)})
		}
		date := func(unix int64) string {
			if unix == 0 {
				return ""
			}
			return time.Unix(unix, 0).UTC().Format(time.RFC3339)
		}
		out.Start, out.End = date(c.record.Dates[catalog.SeasonStart]), date(c.record.Dates[catalog.SeasonEnd])
		return out
	}
	row.Card = card(r.main)
	if r.open.card != 0 {
		open := card(r.open)
		row.Open = &open
	}
	return row, err
}

func (srv *Server) showSeason(map[string]string) (any, error) {
	srv.openInstall()
	reply := seasonReply{Default: content.DefaultSeason, Choices: []seasonChoice{}}
	ranked := srv.lobby.Content.Ranked
	var all []seasonRecords
	var now seasonRecords
	_ = srv.locked(func() error {
		if _, err := ranked.FillRecords(srv.readRecord); err != nil {
			reply.Install = err.Error()
		}
		for _, number := range slices.Sorted(maps.Keys(ranked.Seasons)) {
			all = append(all, srv.seasonRecords(ranked.Seasons[number]))
		}
		now = srv.seasonRecords(ranked.Current())
		return nil
	})
	row, err := srv.seasonRow(now, true)
	if err != nil {
		reply.Install = cmp.Or(reply.Install, err.Error())
	}
	reply.Season = row
	names := srv.seasonNames(all)
	for i, r := range all {
		choice := seasonChoice{Season: r.season.Number, Card: guid.Format(r.main.card), Name: names[i], Record: r.from(),
			Current: r.season.Number == now.season.Number}
		if r.open.card != 0 {
			choice.OpenCard = guid.Format(r.open.card)
		}
		reply.Choices = append(reply.Choices, choice)
	}
	return reply, nil
}

// seasonNames are the names the client shows for the seasons' main cards, "" without a record or an install.
func (srv *Server) seasonNames(all []seasonRecords) []string {
	in := srv.installReader()
	in.mu.Lock()
	defer in.mu.Unlock()
	text, _, _ := in.installTexts()
	names := make([]string, len(all))
	for i, r := range all {
		names[i] = text(r.main.record.Name)
	}
	return names
}

func (srv *Server) setSeason(args map[string]string) (any, error) {
	number, err := strconv.Atoi(strings.TrimSpace(args["season"]))
	if err != nil {
		return nil, fmt.Errorf("season is %q, not a whole number; openwatch admin season lists the seasons", args["season"])
	}
	reply := struct {
		Season  seasonRow `json:"season"`
		Pushed  int       `json:"pushed"`
		Relogin bool      `json:"relogin"`
		Message string    `json:"message"`
		Note    string    `json:"note"`
	}{Note: seasonNote}
	srv.openInstall()
	ranked := srv.lobby.Content.Ranked
	var now seasonRecords
	err = srv.locked(func() (err error) {
		if err := ranked.Choose(number, srv.readRecord); err != nil {
			return fmt.Errorf("%w; openwatch admin season lists the seasons", err)
		}
		now = srv.seasonRecords(ranked.Current())
		reply.Pushed, err = srv.keepAndPush()
		return err
	})
	if err != nil {
		return nil, err
	}
	reply.Season, _ = srv.seasonRow(now, true) // without the install only the texts are missing
	reply.Message = fmt.Sprintf("competitive season %d runs, on the card %s", number, srv.mm.CardName(now.main.card))
	if name := reply.Season.Card.Name.Text; name != "" {
		reply.Message += ", which the client calls " + name
	}
	if !reply.Season.Plays {
		reply.Message += "; no match can be made for it: " + reply.Season.PlaysWhy
	}
	return reply, nil
}

// restoreSeason runs the season kept from the last run, at the start. The server starts with the default when that one cannot run.
func (srv *Server) restoreSeason(number int, log logx.Logger) {
	if number == 0 || number == content.DefaultSeason {
		return
	}
	srv.openInstall()
	err := srv.locked(func() error { return srv.lobby.Content.Ranked.Choose(number, srv.readRecord) })
	if err != nil {
		log.Warnf("The competitive season %d kept from the last run cannot run (%v): season %d runs. The next change of any choice "+
			"that is kept forgets season %d", number, err, content.DefaultSeason, number)
	}
}
