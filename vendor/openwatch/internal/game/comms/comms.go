// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package comms is the talk of a match: the communication wheel and its hotkeys, the items a player's slots carry, and the voice
// lines the heroes say.
//
// The client tells the server of a wheel choice (21608) and gets no answer to it. The server hands the choice to the hero as a
// game message, and the hero's own graphs decide what comes of it: whether the press is let through, and which callout, emote
// script or spray it is. So nothing here knows what an option does; it reads the message, answers what the graphs ask of the
// loadout, and draws the voice lines they ask for.
package comms

import (
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// The parameters of the game message a choice becomes. What the graphs use TargetedParam and EntityParam for is a HYPOTHESIS
// from the nodes that read them.
const (
	OptionParam   = 0x8FC
	TargetedParam = 0x3E1
	EntityParam   = 0x644
)

// ItemParam is the usage notice's parameter that holds the item used.
const ItemParam = 0x53B

// The wheel's graph, and two of its nodes by their m_nodes index: CountedPress runs for a press the graph's lock lets through, on
// the way to the callouts (whose pulser plays a worn voice line), and RefusedPress is the state the lock begins on a press it
// turns down.
const (
	WheelGraph   = 0x5AD
	CountedPress = 9
	RefusedPress = 76
)

// LoadoutComponent is the component that carries what a player has in the slots of the three rings.
const LoadoutComponent = 65

// The options of the rings by slot: up, right, down, left. The client holds them in tables at RVA 0x25FB0E0, 0x25FB100 and
// 0x25FB120, which 0x44A7D0, 0x44A980 and 0x44A950 search.
var (
	EmoteRing = [4]uint64{guidname.SlotEmoteUp, guidname.SlotEmoteRight, guidname.SlotEmoteDown, guidname.SlotEmoteLeft}
	VoiceRing = [4]uint64{guidname.SlotVoiceUp, guidname.SlotVoiceRight, guidname.SlotVoiceDown, guidname.SlotVoiceLeft}
	SprayRing = [4]uint64{guidname.SlotSprayUp, guidname.SlotSprayRight, guidname.SlotSprayDown, guidname.SlotSprayLeft}
)

// RingSlot is the slot an option has in a ring, -1 when it is none of the ring's.
func RingSlot(ring [4]uint64, option uint64) int { return slices.Index(ring[:], option) }

// Loadout is a player's items by slot, 0 for an empty slot.
type Loadout struct{ Sprays, Emotes, VoiceLines [4]uint64 }

// LoadoutOf puts the lobby's lists into the slots in their order. A list has no more than four that count.
func LoadoutOf(sprays, emotes, voiceLines []uint64) Loadout {
	var l Loadout
	copy(l.Sprays[:], sprays)
	copy(l.Emotes[:], emotes)
	copy(l.VoiceLines[:], voiceLines)
	return l
}

// Component is the loadout as LoadoutComponent. An empty slot is written as 0 and never left out: the client keeps the value it
// has of a field that does not come (0x1BE0130), which would be the last hero's item, and reads a u64 of no bytes as 0
// (0x1BE0300). The two nil values are fields nobody has read the meaning of.
func (l Loadout) Component() world.Component {
	values := make([]any, 0, 14)
	slots := func(items [4]uint64) {
		for _, item := range items {
			values = append(values, item)
		}
	}
	slots(l.Sprays)
	values = append(values, nil)
	slots(l.Emotes)
	slots(l.VoiceLines)
	values = append(values, nil)
	return world.Component{Index: LoadoutComponent, Values: values}
}

// Choice is what a 21608 says: the option taken, its bool and the entity it names.
type Choice struct {
	Option   uint64
	Targeted bool
	Entity   uint32
}

// ChoiceOf reads a 21608; a field that is missing is 0 or false.
func ChoiceOf(value jamcodec.Message) Choice {
	at := jamcodec.MessageAt(value, "+0x84")
	return Choice{
		Option:   jamcodec.UintAt(value, "+0x78"),
		Targeted: jamcodec.BoolAt(value, "+0x80"),
		Entity:   uint32(jamcodec.UintAt(at, "+0x0")),
	}
}

// VoiceMessage is the 27500 that makes a client play a line: it looks the key up in the voice set of the speaker it has.
func VoiceMessage(speaker, subject, player uint32, stimulus, key uint64) jamcodec.Message {
	id := func(entity uint32) jamcodec.Message { return jamcodec.Message{"+0x0": entity} }
	return jamcodec.Message{
		"+0x78": id(speaker), "+0x7C": id(subject), "+0x80": id(player),
		"+0x88": stimulus, "+0x90": key,
		"+0x98": uint32(0), "+0xA0": uint64(0),
	}
}
