// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"encoding/binary"
	"errors"
	"fmt"

	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
)

// A highlight (Career > Highlights: Today's Top 5 and Recently Captured) is three things on the wire, in this order (handlers
// of the ClientInCombat switch, jump table, case n = 25000 + n):
// - 25015: opens a pending highlight keyed by its record's UUID (+0x78 +0x0); +0x8E set makes it a
// capture (Recently Captured), else a Top 5 one; with five Top 5 highlights saved the lowest +0x7C score is marked for
// replacement. It takes the map, mode and mission from the session's game info, so it is sent while the match runs.
// - 25014: {UUID, HeroData} appends a hero to the pending highlight with that UUID (its file's hero list).
// - a kind 3 transfer whose 25010 +0x78 is the UUID: the client finds the pending
// highlight, takes the bytes, lists it at once and queues its own file write; no pending highlight, no highlight.
//
// 25015 goes first in the ordered stream so the client holds the pending highlight before the transfer completes. The client
// prunes a Top 5 highlight whose +0x48 is more than a day off its clock, so +0x48
// is Unix seconds. MEASURED (a client run, 2026-11-08): this message set, with the reel's section holding the hero list
// (WithHeroes), saved one Top 5 card per player that played in full from the menu; that run's reel body was compressed (flags
// 0x0B), see gap-highlight-menu-playback.

// Message ids of a highlight (ClientInCombat, server to client).
const (
	HeroPreloadID     = messages.HighlightHeroPreloadID // {HeroData, list bool, seconds f32}:
	HighlightHeroID   = messages.HighlightHeroDataID    // {UUID, HeroData}:
	HighlightID       = messages.HighlightPendingID     // a new pending highlight:
	HighlightAnswerID = messages.HighlightAnswerID      // the answer to a capture request:
)

// Answer is 25018, the server's answer to the player's capture request (ClientOutInstance 21622, sent by the capture key:
// ). Its layout is the game's instance schema: +0x78 i32, +0x7C i32, +0x80 u64[2], +0x90 / +0x91 /
// +0x92 bools. Read by (a static read of the client, not run): +0x78 is the request's id (the request's own +0x78, the
// manager's counter +0x1A8), +0x80 the capture's UUID, +0x90 true shows "Highlight requested!" (string 635F) and opens the request
// the kind 3 reel of that UUID completes, +0x92 true "Highlights unavailable." (6694), neither "Highlight limit reached!" (6361).
// +0x7C and +0x91 are not read there: sent 0 (HYPOTHESIS that nothing else reads them).
type Answer struct {
	Request     int32
	UUID        [2]uint64
	Requested   bool // the capture is coming
	Unavailable bool // nothing to capture
}

// Message is the answer's fields for the instance schema of 25018; neither flag is the limit's answer.
func (a Answer) Message() jamcodec.Message {
	m := jamcodec.Message{"+0x78": int64(a.Request), "+0x80": jamcodec.Message{"+0x0": []any{a.UUID[0], a.UUID[1]}}}
	if a.Requested {
		m["+0x90"] = true
	}
	if a.Unavailable {
		m["+0x92"] = true
	}
	return m
}

// HeroData is the 0x68-byte record of 25013 +0x78 and 25014 +0x88 (the game's instance schema): one hero of a highlight with its
// cosmetics, the entry of the reel section's array (WithHeroes) and of the highlight file's hero list. The unlocks are the low 32
// bits of their GUIDs. INFERRED (the field order and the retail files' values, one per player: the hero, the skin, the weapon
// skin, the intro's low bits, three lists of one to four, a last i32 of 0 or 1): +0x8 skin, +0xC weapon skin, +0x10 intro,
// +0x18 sprays, +0x30 voice lines, +0x48 emotes; +0x60 unknown.
type HeroData struct {
	Hero                       uint64
	Skin, WeaponSkin, Intro    uint32
	Sprays, VoiceLines, Emotes []uint32
	Last                       int32
}

// Value is the record's fields for the instance schema (25014 +0x88).
func (h HeroData) Value() jamcodec.Message {
	list := func(ids []uint32) []any {
		out := make([]any, len(ids))
		for i, id := range ids {
			out[i] = id
		}
		return out
	}
	return jamcodec.Message{"+0x0": h.Hero, "+0x8": h.Skin, "+0xC": h.WeaponSkin, "+0x10": h.Intro,
		"+0x18": list(h.Sprays), "+0x30": list(h.VoiceLines), "+0x48": list(h.Emotes), "+0x60": int64(h.Last)}
}

// appendJAM writes the record as JAM writes it: its fields in offset order, little-endian, a u32 count before each list's
// elements (the same coding 25014 +0x88 has on the wire, jamcodec).
func (h HeroData) appendJAM(out []byte) []byte {
	out = binary.LittleEndian.AppendUint64(out, h.Hero)
	for _, v := range []uint32{h.Skin, h.WeaponSkin, h.Intro} {
		out = binary.LittleEndian.AppendUint32(out, v)
	}
	for _, ids := range [][]uint32{h.Sprays, h.VoiceLines, h.Emotes} {
		out = binary.LittleEndian.AppendUint32(out, uint32(len(ids)))
		for _, id := range ids {
			out = binary.LittleEndian.AppendUint32(out, id)
		}
	}
	return binary.LittleEndian.AppendUint32(out, uint32(h.Last))
}

// heroListMost bounds one list of a HeroData read back: a hero wears four of each at most.
const heroListMost = 64

// readHeroData reads one appendJAM record and returns the bytes after it.
func readHeroData(b []byte) (HeroData, []byte, error) {
	var h HeroData
	if len(b) < 20 {
		return h, nil, errors.New("a hero record cut short")
	}
	h.Hero = binary.LittleEndian.Uint64(b)
	h.Skin, h.WeaponSkin, h.Intro = binary.LittleEndian.Uint32(b[8:]), binary.LittleEndian.Uint32(b[12:]), binary.LittleEndian.Uint32(b[16:])
	b = b[20:]
	for _, list := range []*[]uint32{&h.Sprays, &h.VoiceLines, &h.Emotes} {
		if len(b) < 4 {
			return h, nil, errors.New("a hero record cut short")
		}
		n := int(binary.LittleEndian.Uint32(b))
		if n > heroListMost || len(b) < 4+4*n {
			return h, nil, fmt.Errorf("a hero list of %d", n)
		}
		for i := 0; i < n; i++ {
			*list = append(*list, binary.LittleEndian.Uint32(b[4+4*i:]))
		}
		b = b[4+4*n:]
	}
	if len(b) < 4 {
		return h, nil, errors.New("a hero record cut short")
	}
	h.Last = int32(binary.LittleEndian.Uint32(b))
	return h, b[4:], nil
}

// Highlight is 25015: the 0xE0-byte record at +0x78 (the one 25012 carries, Candidate) with a highlight's own fields. Read by the
// client: +0x0 the UUID (non-zero; the file's name is its GUID string), +0x48 the
// timestamp, +0x7C the score, +0x8E the capture flag; +0x8C the Play of the Game bit (the card's title); +0x40 the highlight's
// type, INFERRED the category GUID of its score (0830, the title the card shows: SHARPSHOOTER, LIFESAVER, ...); +0xB8 a second
// string, INFERRED the name again. Info's Index and Flag belong to 25012 and are not sent.
type Highlight struct {
	UUID   [2]uint64
	Info   Candidate
	Type   uint64  // +0x40
	Time   uint64  // +0x48: Unix seconds
	Score  float32 // +0x7C: Today's Top 5 keeps the five best
	Manual bool    // +0x8E: a capture (Recently Captured), not a Top 5 highlight
}

// Message is the highlight's fields for the instance schema of 25015.
func (h Highlight) Message() (jamcodec.Message, error) {
	switch {
	case h.UUID == [2]uint64{}:
		return nil, errors.New("reel: a highlight needs a UUID (its file is named by it)")
	case h.Info.Hero == 0:
		return nil, errors.New("reel: a highlight without a hero shows no card")
	}
	record := h.Info.record()
	record["+0x0"] = jamcodec.Message{"+0x0": []any{h.UUID[0], h.UUID[1]}}
	record["+0x40"] = h.Type
	record["+0x48"] = h.Time
	record["+0x7C"] = float64(h.Score)
	if h.Manual {
		record["+0x8E"] = true
	}
	if h.Info.Name != "" {
		record["+0xB8"] = h.Info.Name
	}
	return jamcodec.Message{"+0x78": record}, nil
}

// PreloadHeroes is 25013 for each of heroes: the client loads a hero's cosmetics (its skin, intro, sprays, voice lines and
// emotes, the lists' low bits under the unlock prefix 0x025) and keeps them for seconds. READ in the 1.74 client (a static read of
// its memory image, 2026-11-12): the handler hands +0x78 to the preloader, the only one besides 25012's
// ; +0xE4 is the lifetime in seconds; +0xE0 false
// puts the entry on the active list at once (true: a pending list moved in on a condition not read). A spray whose asset is not
// loaded is given up when its state arrives, and a reel's spray is placed while it plays: HYPOTHESIS that
// this is why a Play of the Game showed no spray its replay of the same views showed.
func PreloadHeroes(to Sender, heroes []HeroData, seconds float64) {
	for _, hero := range heroes {
		to.QueueReliable(HeroPreloadID, jamcodec.Message{"+0x78": hero.Value(), "+0xE4": seconds})
	}
}

// SendHighlight sends a highlight to one connection: 25015, one 25014 for each of heroes, then the reel as a kind 3 transfer
// keyed by the highlight's UUID (h.Info.ReplayID its replay id). file is the reel as it goes, its section's hero list already set
// (WithHeroes). It returns the transfer id.
func SendHighlight(to Sender, ids *IDs, h Highlight, heroes []HeroData, file []byte) (uint16, error) {
	info, err := h.Message()
	if err != nil {
		return 0, err
	}
	id, ok := ids.Next()
	if !ok {
		return 0, errors.New("reel: the match has used every transfer id")
	}
	a, bodies, err := Announce(id, KindHighlight, h.Info.ReplayID, file)
	if err != nil {
		return 0, err
	}
	a.Key = h.UUID
	announcement, err := a.Message()
	if err != nil {
		return 0, err
	}
	to.QueueReliable(HighlightID, info)
	key := jamcodec.Message{"+0x0": []any{h.UUID[0], h.UUID[1]}}
	for _, hero := range heroes {
		to.QueueReliable(HighlightHeroID, jamcodec.Message{"+0x78": key, "+0x88": hero.Value()})
	}
	to.QueueReliable(AnnouncementID, announcement)
	for _, b := range bodies {
		to.QueuePiece(b, false)
	}
	return id, nil
}
