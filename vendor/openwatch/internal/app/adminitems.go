// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/guid"
	"openwatch/internal/lobby"
)

// The acts on what an account owns: its items, and its balances, level and loot boxes.

func (srv *Server) registerItemActs(a *admin.Server) {
	a.Handle("items", srv.listItems)
	a.HandleAudited("account.give", forAccount(srv.giveItems), "name", "items", "hero", "kind")
	a.HandleAudited("account.take", forAccount(srv.takeItems), "name", "items", "hero", "kind")
	a.HandleAudited("account.balance", forAccount(srv.changeBalance), "name", "credits", "comp_points", "league_tokens", "level", "boxes", "box_type")
}

type item struct {
	GUID   string `json:"guid"`
	Name   string `json:"name"`
	Rarity string `json:"rarity"`
	Owned  *bool  `json:"owned,omitempty"`
}

type itemKind struct {
	Kind  string `json:"kind"`
	Items []item `json:"items"`
}

type itemGroup struct {
	Hero  string     `json:"hero,omitempty"`
	Name  string     `json:"name"`
	Kinds []itemKind `json:"kinds"`
}

type itemsReply struct {
	Account    string      `json:"account,omitempty"`
	Total      int         `json:"total"`
	Owned      *int        `json:"owned,omitempty"`
	Groups     []itemGroup `json:"groups"`
	NamesError string      `json:"names_error,omitempty"`
}

// checkPassword refuses an account that has no password record: the acts on items and balances are for players' accounts.
func (srv *Server) checkPassword(name string) error {
	if len(srv.security.passwords.Spellings(name)) == 0 {
		return fmt.Errorf("no account called %q has a password: openwatch admin accounts lists those that have one", name)
	}
	return nil
}

// itemFilter reads the arguments hero and kind.
func (srv *Server) itemFilter(args map[string]string) (content.Filter, error) {
	var f content.Filter
	collection := srv.lobby.Content.Collection
	switch hero := strings.TrimSpace(args["hero"]); strings.ToLower(hero) {
	case "":
	case "none", "account":
		f.OnlyHero = true
	default:
		id, err := guid.ParseLoose(hero)
		if err != nil {
			id, _ = collection.Items.HeroByName(hero)
		}
		if id == 0 || !collection.HasHero(id) {
			return f, fmt.Errorf("no hero is called %q: openwatch admin heroes lists them, and none stands for the account's own items", hero)
		}
		f.Hero, f.OnlyHero = id, true
	}
	if kind := strings.TrimSpace(args["kind"]); kind != "" {
		itemType, ok := content.KindType(kind)
		if !ok {
			names := make([]string, len(content.Kinds))
			for i, k := range content.Kinds {
				names[i] = k.Name
			}
			return f, fmt.Errorf("no kind of item is called %q: %s", kind, strings.Join(names, ", "))
		}
		f.Kind = itemType
	}
	return f, nil
}

func (srv *Server) listItems(args map[string]string) (any, error) {
	name := args["account"]
	var owned map[uint64]bool
	collection := srv.lobby.Content.Collection
	if name != "" {
		if err := accounts.ValidName(name); err != nil {
			return nil, err
		}
		if err := srv.checkPassword(name); err != nil {
			return nil, err
		}
	}
	filter, err := srv.itemFilter(args)
	if err != nil {
		return nil, err
	}
	if name != "" {
		if owned, err = srv.ownedItems(name); err != nil {
			return nil, err
		}
	}
	chosen := collection.Select(filter)
	ids := make([]uint64, len(chosen))
	for i, u := range chosen {
		ids[i] = u.GUID
	}
	reply := itemsReply{Account: name, Total: len(chosen), Groups: []itemGroup{}}
	names, err := srv.itemNames(ids)
	if err != nil {
		reply.NamesError = err.Error()
	}
	type place struct {
		hero     uint64
		itemType string
	}
	have := 0
	placed := map[place][]item{}
	for _, u := range chosen {
		row := item{GUID: guid.Format(u.GUID), Name: names[u.GUID], Rarity: u.Rarity}
		if owned != nil {
			owns := owned[u.GUID]
			row.Owned = &owns
			if owns {
				have++
			}
		}
		at := place{collection.ListHero(u.GUID), u.Type}
		placed[at] = append(placed[at], row)
	}
	if owned != nil {
		reply.Owned = &have
	}
	for i := range len(collection.Heroes) + 1 { // the last one is the account's own list
		var hero uint64
		group := itemGroup{Name: "Account"}
		if i < len(collection.Heroes) {
			hero = collection.Heroes[i]
			group.Hero, group.Name = guid.Format(hero), collection.Items.HeroName(hero)
		}
		for _, k := range content.Kinds {
			if items := placed[place{hero, k.Type}]; items != nil {
				group.Kinds = append(group.Kinds, itemKind{content.KindName(k.Type), items})
			}
		}
		if group.Kinds != nil {
			reply.Groups = append(reply.Groups, group)
		}
	}
	return reply, nil
}

func (srv *Server) ownedItems(name string) (map[uint64]bool, error) {
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	p, err := srv.lobby.Accounts.ProfileOf(name)
	if err != nil {
		return nil, err
	}
	return srv.lobby.Content.Collection.OwnedSet(p), nil
}

// itemsArg reads the arguments items, hero and kind as the items they choose.
func (srv *Server) itemsArg(args map[string]string) ([]uint64, error) {
	filter, err := srv.itemFilter(args)
	if err != nil {
		return nil, err
	}
	collection := srv.lobby.Content.Collection
	text := strings.TrimSpace(args["items"])
	if text == "" {
		return nil, errors.New("items is empty: give GUIDs with commas between them, or all")
	}
	if word(text) != "all" {
		filter.Items = map[uint64]bool{}
		for part := range strings.SplitSeq(text, ",") {
			id, err := guid.Parse(strings.TrimSpace(part))
			if err != nil {
				return nil, fmt.Errorf("items has %q, which is no GUID", part)
			}
			if _, ok := collection.Listed(id); !ok {
				return nil, fmt.Errorf("no item has the GUID %s: openwatch admin items lists them", guid.Format(id))
			}
			filter.Items[id] = true
		}
	}
	var ids []uint64
	for _, u := range collection.Select(filter) {
		ids = append(ids, u.GUID)
	}
	if len(ids) == 0 {
		return nil, errors.New("no item fits items, hero and kind together")
	}
	return ids, nil
}

// itemChange answers account.give and account.take.
type itemChange struct {
	Account   string   `json:"account"`
	Changed   int      `json:"changed"`
	Already   int      `json:"already,omitempty"`
	Kept      int      `json:"kept,omitempty"`
	Announced int      `json:"announced,omitempty"`
	Items     []string `json:"items,omitempty"`
	Online    bool     `json:"online"`
	Message   string   `json:"message"`
	Note      string   `json:"note"`
}

// maxItemsNamed is how many changed items the reply names one by one.
const maxItemsNamed = 20

func (c *itemChange) name(ids []uint64) {
	c.Changed = len(ids)
	if len(ids) > maxItemsNamed {
		return
	}
	for _, id := range ids {
		c.Items = append(c.Items, guid.Format(id))
	}
}

const (
	giveNote = "A connected client is sent each new item (24901 for a hero's, 24301 for the account's) and the whole lists (24900, 24300) " +
		"at once; a player who is not connected has them after the next sign-in. That the client marks such an item as new is known from " +
		"another project only and was never seen with this server."
	takeNote = "A connected client is sent the whole lists (24900, 24300) at once, and worn items are off. HYPOTHESIS: it keeps showing " +
		"an item it had until its next sign-in; one live session in which the item vanishes at once would refute that."
)

func (srv *Server) giveItems(name string, args map[string]string) (any, error) {
	if err := srv.checkPassword(name); err != nil {
		return nil, err
	}
	ids, err := srv.itemsArg(args)
	if err != nil {
		return nil, err
	}
	collection := srv.lobby.Content.Collection
	reply := itemChange{Account: name, Note: giveNote}
	reply.Online, err = srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		owned := collection.OwnedSet(p)
		for _, id := range ids {
			if owned[id] {
				reply.Already++
			}
		}
		given := collection.Give(p, ids)
		reply.name(given)
		return given, nil
	})
	if err != nil {
		return nil, err
	}
	reply.Message = fmt.Sprintf("items given to %s: %d; asked for but owned before: %d", name, reply.Changed, reply.Already)
	switch {
	case reply.Changed > lobby.MaxAnnounced:
		reply.Message += fmt.Sprintf("; more than %d new items are not announced one by one", lobby.MaxAnnounced)
	case reply.Online:
		reply.Announced = reply.Changed
	}
	return reply, nil
}

func (srv *Server) takeItems(name string, args map[string]string) (any, error) {
	if err := srv.checkPassword(name); err != nil {
		return nil, err
	}
	ids, err := srv.itemsArg(args)
	if err != nil {
		return nil, err
	}
	reply := itemChange{Account: name, Note: takeNote}
	reply.Online, err = srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		taken, kept := srv.lobby.Content.Collection.Take(p, ids)
		reply.name(taken)
		reply.Kept = len(kept)
		reply.Already = len(ids) - len(taken) - len(kept)
		return nil, nil
	})
	if err != nil {
		return nil, err
	}
	reply.Message = fmt.Sprintf("items taken from %s: %d; asked for but not owned: %d", name, reply.Changed, reply.Already)
	if reply.Kept > 0 {
		reply.Message += fmt.Sprintf("; kept, as its starting set, its level or an unlocked profile gives them: %d", reply.Kept)
	}
	return reply, nil
}

// boxCount is how many unopened loot boxes of a type an account has.
type boxCount struct {
	Type  int    `json:"type"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// balanceFields are an account's balances, level and loot boxes, in the replies of account.balance, accounts and players.
type balanceFields struct {
	Level        int        `json:"level"`
	Credits      int        `json:"credits"`
	CompPoints   int        `json:"comp_points"`
	LeagueTokens int        `json:"league_tokens"`
	Boxes        []boxCount `json:"boxes"`
}

// balanceOf reads a profile's balances. The caller holds the lobby's state lock.
func balanceOf(p *accounts.Profile) *balanceFields {
	b := &balanceFields{p.Level, p.Credits, p.CompPoints, p.LeagueTokens, []boxCount{}}
	for _, t := range catalog.BoxTypes {
		if n := p.BoxCount(t.ID); n > 0 {
			b.Boxes = append(b.Boxes, boxCount{t.ID, t.Name, n})
		}
	}
	return b
}

// boxTypeArg reads a loot box type: its number, its name or its short label; Standard when there is none.
func boxTypeArg(text string) (catalog.BoxType, error) {
	want := word(text)
	if want == "" {
		want = "standard"
	}
	known := make([]string, len(catalog.BoxTypes))
	for i, t := range catalog.BoxTypes {
		if want == strconv.Itoa(t.ID) || want == strings.ToLower(t.Name) || want == strings.ToLower(t.Label) {
			return t, nil
		}
		known[i] = fmt.Sprintf("%s (%d)", t.Name, t.ID)
	}
	return catalog.BoxType{}, fmt.Errorf("no loot box is called %q: %s", text, strings.Join(known, ", "))
}

const balanceNote = "A connected client shows the balances (24307, 24308, 24309), the level with its frame (24313, 24300) and added loot boxes " +
	"(24302) at once. Boxes that were taken away stay on its screen until its next sign-in, because 24302 cannot take one away. This comes " +
	"from another project's work on the client and was not tested with this server."

func (srv *Server) changeBalance(name string, args map[string]string) (any, error) {
	if err := srv.checkPassword(name); err != nil {
		return nil, err
	}
	asked := func(what string) bool { return strings.TrimSpace(args[what]) != "" }
	if !asked("credits") && !asked("comp_points") && !asked("league_tokens") && !asked("level") && !asked("boxes") {
		return nil, errors.New("nothing to change: give credits, comp_points, league_tokens, level or boxes")
	}
	box, err := boxTypeArg(args["box_type"])
	if err != nil {
		return nil, err
	}
	reply := struct {
		Account string `json:"account"`
		*balanceFields
		Online  bool   `json:"online"`
		Message string `json:"message"`
		Note    string `json:"note"`
	}{Account: name, Note: balanceNote}
	var now []string // what the account has after the change, of what was asked for
	reply.Online, err = srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		level := p.Level
		for _, b := range []struct {
			arg, title string
			value      *int
			low, high  int
		}{
			{"credits", "credits", &p.Credits, 0, accounts.MaxBalance},
			{"comp_points", "competitive points", &p.CompPoints, 0, accounts.MaxBalance},
			{"league_tokens", "league tokens", &p.LeagueTokens, 0, accounts.MaxBalance},
			{"level", "level", &p.Level, 1, accounts.MaxLevel},
		} {
			if !asked(b.arg) {
				continue
			}
			value, err := accounts.Change(b.arg, *b.value, args[b.arg], b.low, b.high)
			if err != nil {
				return nil, err
			}
			*b.value = value
			if b.arg == "level" {
				now = append(now, fmt.Sprintf("level %d", value))
			} else {
				now = append(now, fmt.Sprintf("%d %s", value, b.title))
			}
		}
		if p.Level != level {
			p.FrameGUID = 0 // the portrait frame of the new level shows
		}
		if asked("boxes") {
			have := p.BoxCount(box.ID)
			count, err := accounts.Change("boxes", have, args["boxes"], 0, have+accounts.MaxBoxesPerAct)
			if err != nil {
				return nil, err
			}
			added, removed := p.SetBoxes(box.ID, count)
			now = append(now, fmt.Sprintf("%d %s boxes (%d added, %d taken out)", count, box.Name, len(added), removed))
		}
		reply.balanceFields = balanceOf(p)
		return nil, nil
	})
	reply.Message = name + " now has " + strings.Join(now, ", ")
	return answer(reply, err)
}
