// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"sort"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
)

// The competitive leaderboard (Top 500): message 39000, the answer to 39100.
//
// The client asks for a page by key and page number, and keeps the answer for 15 s under that key and page, so
// the answer repeats both. The Top 500 screen packs its filters into the key:
//
//	bits 0-15 season, 24-31 role (0 before role queue, 1 damage, 2 tank, 3 support, 4 all roles),
//	32-47 friends only, 48-63 region (1 Americas, 2 Europe, 3 Asia; 5 with friends only)
//
// (the role numbers are the ones the client's group check uses). Open queue and event card (Competitive CTF,
// a cup) boards name a card instead: card in bits 0-31, 2 in bits 40-47, region in bits 48-55
// (0x00010200000001B4 is season 32's open queue in the Americas).
//
// An entry is a player summary, the same as 39002. The screen sorts the entries by the f64 at +0xB8, highest
// first, and takes names and icons from the client's player card cache.
//
// The game's own rules for the board: the best 500 of each region, Battle.net SMS Protect on, 25 matches
// completed, and only the region with the most matches counts (ours is the account's game region), at any
// rating. Ours keep the match count (season card +0x110) and add a diamond floor (3000): with few players, every placed
// player would be "Top 500".

const (
	// Top is how many places a board has.
	Top       = 500
	cardBoard = 2
)

// ratingNeeded is diamond, 3000.
var ratingNeeded = tierFloors[3]

// OnBoard reports whether the profile qualifies for a queue's board.
func (r *Ranked) OnBoard(p *accounts.Profile, queue string) bool {
	return p.SMSProtect && p.RatedSeason == r.Current().Number && !r.Placing(p, queue) && MatchesOf(p, queue) >= r.TopMatchesOf(queue) &&
		RatingOf(p, queue) >= ratingNeeded
}

// BoardPlayer is a player a board can list.
type BoardPlayer struct {
	Name     string
	Profile  *accounts.Profile
	Identity Identity
}

// Filters are what a 39100 key asks for.
type Filters struct {
	Card        uint64 // 0: a season board
	Season      int
	Role        int // a RoleNumbers key; anything else lists every role
	Region      int // 0: any
	FriendsOnly bool
}

// FiltersFromKey reads the filters a 39100 key packs.
func FiltersFromKey(key uint64) Filters {
	if key>>40&0xFF == cardBoard {
		return Filters{Card: guidname.TypeCard | key&0xFFFFFFFF, Region: int(key >> 48 & 0xFF)}
	}
	friendsOnly := key>>32&0xFFFF != 0
	region := 0
	if !friendsOnly {
		region = int(key >> 48 & 0xFFFF)
	}
	return Filters{Season: int(key & 0xFFFF), Role: int(key >> 24 & 0xFF), Region: region, FriendsOnly: friendsOnly}
}

// Leaderboard builds the Top 500 boards.
type Leaderboard struct {
	player *PlayerMessages
	ranked *Ranked
}

// NewLeaderboard returns a Leaderboard.
func NewLeaderboard(p *PlayerMessages, r *Ranked) *Leaderboard {
	return &Leaderboard{player: p, ranked: r}
}

type boardRow struct {
	rating int
	card   uint64
	role   uint64
	player BoardPlayer
}

// Page is 39000 for a 39100 request {key, page}: the players the filters keep, best rating first. friends holds
// the lower-case names of me's friends.
func (l *Leaderboard) Page(request Message, readPlayers func() []BoardPlayer, me BoardPlayer, friends map[string]bool) Message {
	key, _ := jamcodec.Uint(request["+0x0"])
	filters := FiltersFromKey(key)
	boards := l.Boards(filters, me.Profile)
	var players []BoardPlayer
	if len(boards) != 0 {
		players = readPlayers()
	}
	var order []string // names, in the order they were first listed
	best := map[string]boardRow{}
	for _, b := range boards {
		queue := l.ranked.Queue(me.Profile, b.Card, b.Role)
		for _, player := range players {
			if filters.FriendsOnly && player.Name != me.Name && !friends[strings.ToLower(player.Name)] {
				continue
			}
			if filters.Region != 0 && catalog.GameRegionNumber(player.Profile.GameRegion) != filters.Region {
				continue
			}
			if !l.ranked.OnBoard(player.Profile, queue) {
				continue
			}
			rating := RatingOf(player.Profile, queue)
			prior, listed := best[player.Name]
			if !listed {
				order = append(order, player.Name)
			}
			if !listed || rating > prior.rating {
				best[player.Name] = boardRow{rating, b.Card, b.Role, player}
			}
		}
	}
	rows := make([]boardRow, len(order))
	for i, name := range order {
		rows[i] = best[name]
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].rating > rows[j].rating })
	if len(rows) > Top {
		rows = rows[:Top]
	}
	entries := make([]any, len(rows))
	for i, r := range rows {
		entries[i] = l.Entry(r.player, r.card, r.role, r.rating, i+1)
	}
	page, _ := jamcodec.Uint(request["+0x8"])
	return Message{"+0x78": Message{"+0x0": entries, "+0x18": Message{"+0x0": key, "+0x8": page}}}
}

// Places is the profile's place in each queue's board of its own region, for the queues it is in the Top 500
// of.
func (l *Leaderboard) Places(p *accounts.Profile, players []BoardPlayer) map[string]int {
	region := catalog.GameRegionNumber(p.GameRegion)
	var rivals []BoardPlayer
	for _, player := range players {
		if catalog.GameRegionNumber(player.Profile.GameRegion) == region {
			rivals = append(rivals, player)
		}
	}
	places := map[string]int{}
	for _, queue := range QueueNames {
		var board []BoardPlayer
		for _, player := range rivals {
			if l.ranked.OnBoard(player.Profile, queue) {
				board = append(board, player)
			}
		}
		sort.SliceStable(board, func(i, j int) bool {
			return RatingOf(board[i].Profile, queue) > RatingOf(board[j].Profile, queue)
		})
		if len(board) > Top {
			board = board[:Top]
		}
		for i, player := range board {
			if player.Profile == p {
				places[queue] = i + 1
			}
		}
	}
	return places
}

// BoardRef is a card and a role whose ratings a board lists.
type BoardRef struct{ Card, Role uint64 }

// Boards are the ratings, by card and role, that a request lists. Only the running season has any.
func (l *Leaderboard) Boards(f Filters, p *accounts.Profile) []BoardRef {
	season := l.ranked.Current()
	if f.Card != 0 {
		if _, isEvent := eventQueue(f.Card); f.Card == season.OpenCard || isEvent {
			return []BoardRef{{f.Card, 0}}
		}
		return nil
	}
	if f.Season != season.Number {
		return nil
	}
	if !season.HasRoles() {
		return []BoardRef{{season.Card, 0}}
	}
	if role, ok := RoleGUID(f.Role); ok {
		return []BoardRef{{season.Card, role}}
	}
	var all []BoardRef
	for _, r := range RoleNumbers {
		all = append(all, BoardRef{season.Card, r.Role})
	}
	return all
}

// Entry is one board entry.
func (l *Leaderboard) Entry(player BoardPlayer, card, role uint64, rating, place int) Message {
	entry := l.player.Summary(player.Profile, player.Identity)["+0x88"].(Message)
	entry["+0x68"] = Message{
		"+0x0": card, "+0x8": role, "+0x10": rating, "+0x12": place, "+0x14": Tier(rating), "+0x15": 0, "+0x16": true,
	}
	entry["+0xB8"] = float64(rating)
	return entry
}
