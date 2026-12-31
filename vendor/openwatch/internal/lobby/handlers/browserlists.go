// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"slices"
	"strings"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

// Game browser code lists: 40702/40602 (Recent), 40701/40601 (Favorites), and 40700/40600 (All Games).
// Each entry has {+0x0 link identity, +0x98 last played, +0xA0 lobby count, +0xA4 flags, +0xA8 text}.
// 40704 toggles favorites; 40604 replies with result code (0 ok, 1 max favorites reached, 2-3 error).
const (
	recentListID    = 40602
	favoriteListID  = 40601
	allGamesListID  = 40600
	favoriteID      = 40704
	favoriteResult  = 40604
	maxRecentCodes  = 20
	maxFavorites    = 50
	favoritesFull   = 1
	favoritesFailed = 2
)

// codeEntry is the browser's entry of a shared code; false when no profile has the code.
func codeEntry(s *lobby.Server, code string, played int64, lobbies int) (jamcodec.Message, bool) {
	data := findCode(s, code)
	if data == nil {
		return nil, false
	}
	header, err := s.Schemas.Decode(jamgroups.CustomPresets, presetID, data, true)
	if err != nil {
		return nil, false
	}
	link := jamcodec.MessageAt(jamcodec.MessageAt(header, "+0xB8"), "+0x128")
	if link != nil {
		link["+0x48"] = masked(s, jamcodec.StringAt(link, "+0x48")) // a code shared before the filter
	}
	return jamcodec.Message{
		"+0x0": link, "+0x98": uint64(played), "+0xA0": int64(lobbies), "+0xA8": jamcodec.StringAt(link, "+0x48"),
	}, true
}

// sendCodeList sends one of the browser's lists.
func sendCodeList(sess *lobby.Session, id uint32, entries []any) {
	sess.Send(jamgroups.GameBrowser, id, jamcodec.Message{
		"+0x78": int64(0), "+0x80": int64(len(entries)), "+0x84": false, "+0x88": entries,
	})
}

// visibleCodeRooms counts the lobbies for each code in the order the viewer can find them.
func visibleCodeRooms(sess *lobby.Session) (map[string]int, []string) {
	counts := map[string]int{}
	var codes []string
	for _, party := range sess.Server.Social.CustomRooms() {
		code := roomCode(party.Custom)
		if code == "" || !mayFind(party, sess.Account()) {
			continue
		}
		if counts[code] == 0 {
			codes = append(codes, code)
		}
		counts[code]++
	}
	return counts, codes
}

// recentCodes is 40702: the codes the player played or imported, the newest first.
func recentCodes(sess *lobby.Session, _ jamcodec.Message) {
	recent := sess.Profile().RecentCodes
	entries := make([]any, 0, len(recent))
	if len(recent) == 0 {
		sendCodeList(sess, recentListID, entries)
		return
	}
	counts, _ := visibleCodeRooms(sess)
	for _, r := range recent {
		if e, ok := codeEntry(sess.Server, r.Code, r.Time, counts[strings.ToUpper(r.Code)]); ok {
			entries = append(entries, e)
		}
	}
	sendCodeList(sess, recentListID, entries)
}

// favoriteCodes is 40701: the player's favorite codes.
func favoriteCodes(sess *lobby.Session, _ jamcodec.Message) {
	favorites := sess.Profile().FavoriteCodes
	entries := make([]any, 0, len(favorites))
	if len(favorites) == 0 {
		sendCodeList(sess, favoriteListID, entries)
		return
	}
	counts, _ := visibleCodeRooms(sess)
	for _, code := range favorites {
		if e, ok := codeEntry(sess.Server, code, playedAt(sess.Profile(), code), counts[strings.ToUpper(code)]); ok {
			entries = append(entries, e)
		}
	}
	sendCodeList(sess, favoriteListID, entries)
}

// allGames is 40700: every code a room plays now, the most played first.
func allGames(sess *lobby.Session, _ jamcodec.Message) {
	counts, codes := visibleCodeRooms(sess)
	slices.SortStableFunc(codes, func(a, b string) int { return counts[b] - counts[a] })
	entries := make([]any, 0, len(codes))
	for _, code := range codes {
		if e, ok := codeEntry(sess.Server, code, playedAt(sess.Profile(), code), counts[code]); ok {
			entries = append(entries, e)
		}
	}
	sendCodeList(sess, allGamesListID, entries)
}

// playedAt is when the player last played or imported the code, 0 for never.
func playedAt(p *accounts.Profile, code string) int64 {
	if i := slices.IndexFunc(p.RecentCodes, func(r accounts.RecentCode) bool { return r.Code == code }); i >= 0 {
		return p.RecentCodes[i].Time
	}
	return 0
}

// playedCode puts the code first in the player's recent codes.
func playedCode(sess *lobby.Session, code string) {
	if code == "" {
		return
	}
	p := sess.Profile()
	p.RecentCodes = slices.DeleteFunc(p.RecentCodes, func(r accounts.RecentCode) bool { return r.Code == code })
	p.RecentCodes = append([]accounts.RecentCode{{Code: code, Time: time.Now().Unix()}}, p.RecentCodes...)
	if len(p.RecentCodes) > maxRecentCodes {
		p.RecentCodes = p.RecentCodes[:maxRecentCodes]
	}
	sess.Save()
}

// roomCode is the code the room's settings came from, "" for none.
func roomCode(room *services.CustomRoom) string {
	return strings.ToUpper(jamcodec.StringAt(jamcodec.MessageAt(room.Settings, "+0x128"), "+0x70"))
}

// markFavorite is 40704: the code of the link identity becomes a favorite or stops being one.
func markFavorite(sess *lobby.Session, value jamcodec.Message) {
	code := strings.ToUpper(jamcodec.StringAt(jamcodec.MessageAt(value, "+0x78"), "+0x70"))
	p := sess.Profile()
	result := int64(0)
	switch on := value["+0x110"] == true; {
	case code == "" || findCode(sess.Server, code) == nil:
		result = favoritesFailed
	case !on:
		p.FavoriteCodes = slices.DeleteFunc(p.FavoriteCodes, func(c string) bool { return c == code })
	case slices.Contains(p.FavoriteCodes, code):
	case len(p.FavoriteCodes) >= maxFavorites:
		result = favoritesFull
	default:
		p.FavoriteCodes = append(p.FavoriteCodes, code)
	}
	if result == 0 {
		sess.Save()
	}
	sess.Send(jamgroups.GameBrowser, favoriteResult, jamcodec.Message{"+0x78": result})
}
