// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"slices"
	"time"

	"openwatch/internal/accounts"
)

// The client's letters (STUPlayerNotification, asset type 0EB; traced in the 1.74 image and shown in the client
// 2026-11-20): 43000 of jamgroups.Letters fills the client's list of letters, and its login popups (graph 01B/0C75) show
// the first in the letter's own screen while the list is not empty. Its OK removes it, sends 43100 of
// jamgroups.LettersOut {id, 0EB} and shows the next one. A letter's text is the client's own, fixed per patch.

// letterBase is the GUID of asset type 0EB, index 0.
const letterBase = 0x0570000000000000

// A LetterType is a letter the server gives: its 0EB and how many days it waits to be read (m_notificationLifetimeDays).
type LetterType struct {
	Name  string
	Index uint64
	Days  int
}

// LetterTypes are the 1.74 letters that show a screen. 5 (a permanent ban from competitive play) has none, and 7, 8, 9,
// 0xC, 0xD and 0xE are read by the client at once with no text.
var LetterTypes = []LetterType{
	{"thanks", 0x1, 90},           // a player you reported was punished (07C/7657, 7588)
	{"thanks-several", 0x3, 90},   // several players you reported were punished (7656, 75D7)
	{"thanks-cheating", 0x10, 90}, // a player you reported for cheating was punished (10B5F, 10B60)
	{"chat", 0x2, 90},             // a warning for abusive chat (7658, 7589)
	{"sabotage", 0x4, 90},         // a warning for inactivity or gameplay sabotage (7659, 765A)
	{"avoid", 0x6, 7},             // a warning that many players avoid you as a teammate (823A, 823B)
}

// LetterTypeNamed is the letter type of that name.
func LetterTypeNamed(name string) (LetterType, bool) {
	i := slices.IndexFunc(LetterTypes, func(t LetterType) bool { return t.Name == name })
	if i < 0 {
		return LetterType{}, false
	}
	return LetterTypes[i], true
}

// Letters is 43000: the player's letters not yet read and not past their days, oldest first. Each is {+0x0 id (the
// client sends it back in 43100), +0x10 the 0EB, +0x18 text pairs (not known, sent empty)}.
func (c *Content) Letters(p *accounts.Profile) Message {
	now := time.Unix(int64(c.clock()), 0)
	list := []any{}
	for _, l := range p.Letters {
		i := slices.IndexFunc(LetterTypes, func(t LetterType) bool { return t.Index == l.Type })
		if i < 0 || now.After(time.Unix(l.Sent, 0).AddDate(0, 0, LetterTypes[i].Days)) {
			continue
		}
		list = append(list, Message{
			"+0x0":  Message{"+0x0": []any{l.ID, uint64(0)}},
			"+0x10": letterBase | l.Type,
			"+0x18": []any{},
		})
	}
	return Message{"+0x78": list}
}

// LetterOf is the letter type of a 0EB GUID the client names.
func LetterOf(guid uint64) (uint64, bool) {
	return guid &^ letterBase, guid&^0xFFFFFFFF == letterBase
}
