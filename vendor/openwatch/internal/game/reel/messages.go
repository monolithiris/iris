// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"errors"
	"fmt"

	"openwatch/internal/jamcodec"
)

// Message ids (ClientInCombat, server to client).
const (
	AnnouncementID = 25010 // a transfer:
	ViewpointID    = 25011 // the kill cam's viewpoint: (global component 0x0C)
	CandidateID    = 25012 // a Play of the Game candidate: (global component 0x0D)
)

// Announcement is 25010. Only the first announcement of a transfer id counts;
// the bytes come as raw pieces (Split), before or after it.
type Announcement struct {
	// Key is +0x78, stored at the transfer's +0x30: 0 for a kill cam and the Play of the Game (not read there); a highlight's
	// UUID for kind 3, by which the arrival finds the pending highlight 25015 opened (compares it with that
	// highlight's first record's +0x0; none found: the reel is dropped).
	Key      [2]uint64
	Transfer uint16 // +0x88 (i32 on the wire, compared with the pieces' u16)
	Count    int    // +0x8C i16: pieces
	Size     int    // +0x90 u32: the reel's bytes, the sum of the pieces' lengths
	Kind     int    // +0x94 i8 (KindGoal for Lúcioball)
	ReplayID int32  // +0x98 i32: the id the graphs play (kill cam: var 0x55E; POTG: 25012 +0x84)
	Extra    uint64 // +0xA0: camera graph
	Blob     []byte // +0xA8: message for the replay world, passed with its length at +0xBC
}

// Announce is the announcement of reel bytes split for transfer: count and size from the split.
func Announce(transfer uint16, kind int, replayID int32, reel []byte) (Announcement, [][]byte, error) {
	bodies, err := Split(transfer, reel)
	if err != nil {
		return Announcement{}, nil, err
	}
	return Announcement{Transfer: transfer, Count: len(bodies), Size: len(reel), Kind: kind, ReplayID: replayID}, bodies, nil
}

// Message is the announcement's fields for the instance schema of 25010.
func (a Announcement) Message() (jamcodec.Message, error) {
	switch {
	case a.Transfer == 0 || a.Transfer > IDMax:
		return nil, fmt.Errorf("reel: transfer %d outside 1..0x7fff", a.Transfer)
	case a.Count < 1 || a.Count > IDMax:
		return nil, fmt.Errorf("reel: count %d outside 1..0x7fff", a.Count)
	case a.Size <= 0:
		return nil, errors.New("reel: size 0 never completes")
	case a.Kind < 0 || a.Kind > 4:
		return nil, fmt.Errorf("reel: kind %d outside 0..4 (5 is not a replay record)", a.Kind)
	}
	return jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{a.Key[0], a.Key[1]}},
		"+0x88": int64(a.Transfer),
		"+0x8C": int64(a.Count),
		"+0x90": uint64(a.Size),
		"+0x94": int64(a.Kind),
		"+0x98": int64(a.ReplayID),
		"+0xA0": a.Extra,
		"+0xA8": a.Blob,
	}, nil
}

// Viewpoint is 25011: the kill cam's viewpoint entity at +0x78. The other fields (+0x7C entity, +0x80
// string, +0xA8 u32, +0xB0/+0xB8 u64, +0xC0 entity list, +0xD8 i32, +0xDC entity, +0xE0 u64) are not read: HYPOTHESIS the
// string and the u64 are the overlay's killer name, hero and skin.
type Viewpoint struct {
	Killer uint32
	Name   string // +0x80 (HYPOTHESIS)
	Hero   uint64 // +0xB0 (HYPOTHESIS)
}

// Message is the viewpoint's fields for the instance schema of 25011.
func (v Viewpoint) Message() jamcodec.Message {
	return jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": uint64(v.Killer)},
		"+0x80": v.Name,
		"+0xB0": v.Hero,
	}
}

// Candidate is 25012: a 0xE0-byte record at +0x78, its index +0x158 and a flag +0x15C, the three handed to.
// Read in the record: +0x10 the hero GUID (zero leaves an empty slot), +0x74 the viewpoint entity, +0x84 the replay id, and +0x38
// the highlight intro: the store hands +0x10/+0x18/+0x20/+0x38 to the preload, which resolves +0x38
// , IsA-tests it against STUUnlock_POTGAnimation and loads the hero with the unlock's
// animation (+0xF8); without it the intro has only the hero's fallback (hero +0x88), not the player's intro pose.
// +0x90 is the star's account name: the POTG overlay node STUStatescriptStateUXPOTGCam's data method sets UI var AccountName 0x5FE5
// from it and falls back to the hero's name when it is empty (the banner then reads "SOLDIER: 76 AS SOLDIER: 76").
// +0x8C is the play-of-the-game flag: sets UI var 0x1D24 from the byte; the overlay screen 0x09A.0170's
// only bool binding it fills is IsPotG, which picks "PLAY OF THE GAME BY" (0x0DE...0DF4) over "HIGHLIGHT BY" (38D3) (POTM,
// 48A8, is the screen's IsRanked state). A replay of the match's best play sets it; a saved highlight leaves it 0.
// +0x50/+0x5C/+0x68 (three f32 vec3) place the intro's posing hero: the intro graph 0x3CA n6 plays 0x3B6, whose n17
// CosmeticEntity (entity 0x04000000000014DF) takes m_offset (position) from STUConfigVarHighlightGetPosition,
// m_vOrientationForward (forward) from STUConfigVarHighlightGetFacing and m_vOrientationUp (up) from STUConfigVarHighlightGetUp; the
// field roles are the game data's (Roadhog/Brigitte cosmetics feed m_vOrientationForward VectorForward/TravelDir and m_vOrientationUp
// VectorUp). Unsent, forward and up were zero: no orientation, and the hero was not drawn in the intro.
// +0x18 is the star's skin theme (an STUSkinTheme GUID, type 0A5): the candidate model load resolves it through
// (with +0x88) and IsA-tests the result against STUSkinTheme before it gives the intro hero
// (the entity tree it makes under the map's intro marker, tag 0x0D6000000000007D) its look; without it the tree had no mesh.
type Candidate struct {
	Index    int32
	Flag     bool
	Hero     uint64
	Skin     uint64 // the star's skin theme for Hero (+0x18); 0 leaves it out
	Intro    uint64 // STUUnlock_POTGAnimation GUID; 0 leaves +0x38 out
	Name     string // the star's account name (+0x90); "" leaves it out
	POTG     bool   // +0x8C: the match's Play of the Game (title PLAY OF THE GAME), not a highlight
	Entity   uint32
	ReplayID int32
	Pose     *Pose // the intro's posing transform (+0x50/+0x5C/+0x68); nil leaves the three out
}

// Pose is where the highlight intro poses the hero: a world position, a forward and an up direction.
type Pose struct {
	At, Forward, Up [3]float64
}

func vec3(v [3]float64) jamcodec.Message {
	return jamcodec.Message{"+0x0": v[0], "+0x4": v[1], "+0x8": v[2]}
}

// Message is the candidate's fields for the instance schema of 25012.
func (c Candidate) Message() (jamcodec.Message, error) {
	if c.Hero == 0 {
		return nil, errors.New("reel: a playable candidate needs a hero")
	}
	return c.wireMessage(), nil
}

func (c Candidate) wireMessage() jamcodec.Message {
	return jamcodec.Message{
		"+0x78":  c.record(),
		"+0x158": int64(c.Index),
		"+0x15C": c.Flag,
	}
}

// record is the candidate's 0xE0-byte record, the one 25012 and 25015 (Highlight) both carry at +0x78.
func (c Candidate) record() jamcodec.Message {
	record := jamcodec.Message{
		"+0x10": c.Hero,
		"+0x74": jamcodec.Message{"+0x0": uint64(c.Entity)},
		"+0x84": int64(c.ReplayID),
	}
	if c.Intro != 0 {
		record["+0x38"] = c.Intro
	}
	if c.Skin != 0 {
		record["+0x18"] = c.Skin
	}
	if c.Name != "" {
		record["+0x90"] = c.Name
	}
	if c.POTG {
		record["+0x8C"] = true
	}
	if c.Pose != nil {
		record["+0x50"], record["+0x5C"], record["+0x68"] = vec3(c.Pose.At), vec3(c.Pose.Forward), vec3(c.Pose.Up)
	}
	return record
}

// KillCamSeconds is the kill cam's reel length for a respawn time of r seconds: min(10.5, 0.7 r), from the death script
// 0x1CB.
func KillCamSeconds(r float64) float64 { return min(10.5, 0.7*r) }
