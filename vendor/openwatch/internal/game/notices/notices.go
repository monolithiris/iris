// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package notices triggers the chat notices of a match: a player joined or left the game, and a hero switch. The
// clients have the texts (in their own language); the server only triggers them.
//
// verified in client behavior:
//
// - 20308 {4 flags, card} keeps the card and, with +0x78 and +0x7B on, posts the card's name and
// a text: " left the game." (112C.07C) with +0x79 off, else " joined the game." (112B) with +0x7A on or " started
// spectating." (2C0B) with +0x7A off. These are the only "<name> + text" lines of a match; the client's other
// ones come from the lobby: friends, groups, custom games.
// - "%1$s switched to %2$s (was %3$s)." (0AA4.07C) is graph data: the PvP controller graph 0C90 stores three
// instance variables from game message 037F.025, the old hero (v4513), the new one (v4514) and the player
// (v4515), and a client-only Watch on v4514 posts the line when v4514
// differs from the value it saw last and the old hero is a hero that differs. The name is that entity's
// component 29 m_battleTag, and the line shows only if the controller running the graph is the
// local player or a teammate. Retail most likely sent 037F to the switching player's controller
// (288B takes its new hero as his pick), and every client saw the three on its copy of that 0C90. Our clients
// run 0C90 only on their own controller, so the server sets the variables there: on the switching player's and
// on each teammate's. The line is the same; it is attached to the reader's own card rather than the
// switcher's.
// - We send controller frames whole, and a full frame first clears the variables the network set, telling the
// Watch at once, then sets the new ones. Sent again in a later frame, the
// three would make the Watch fire on the clearing and post the line again; after other values, it would fire
// twice. So they go in one frame only, and only to a client whose last frame had none of them.
package notices

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/statescript"
	"openwatch/internal/jamcodec"
)

// PlayerCard is the message that carries a card and the notice flags.
const PlayerCard = messages.PlayerCardID

// switchModes are the retail modes whose teams' controller graph is 0C90 (0C5 m_teams[].m_controllerScript): only
// these have the switch notice. Free for all (0F74), capture the flag (0CA2), elimination (0D2A) and the rest have
// other controllers without it.
func switchMode(mode uint64) bool {
	switch mode {
	case guidname.ModeSkirmish, guidname.ModeAssault, guidname.ModeEscort, guidname.ModeHybrid,
		guidname.ModeControl, guidname.ModeRecorded, guidname.ModeAssaultTest:
		return true
	}
	return false
}

// 0C90's presence bits (its m_syncVars entries with an identifier and the instance scope, in order) of v4513 (the
// old hero), v4514 (the new hero) and v4515 (the player).
const (
	OldHeroBit = 4
	NewHeroBit = 6
	PlayerBit  = 7
)

// NoticeGap is how long a frame of ours waits after the last one: the client has to have every controller frame
// sent before it, and a little more, because the Watch's events of one frame have to run before the next frame
// changes the variables again.
const NoticeGap = 0.1

// CardMessage is 20308 with a card and no text.
func CardMessage(card jamcodec.Message) jamcodec.Message {
	return jamcodec.Message{"+0x78": false, "+0x80": card}
}

// JoinedMessage is 20308: "<name> joined the game." (+0x79 and +0x7A on).
func JoinedMessage(card jamcodec.Message) jamcodec.Message {
	return jamcodec.Message{"+0x78": true, "+0x79": true, "+0x7A": true, "+0x7B": true, "+0x80": card}
}

// LeftMessage is 20308: "<name> left the game." (+0x79 off).
func LeftMessage(card jamcodec.Message) jamcodec.Message {
	return jamcodec.Message{"+0x78": true, "+0x79": false, "+0x7A": false, "+0x7B": true, "+0x80": card}
}

// Switch is a hero switch: the old and the new hero GUIDs, and the switching player's controller entity, whose
// component 29 has his name.
type Switch struct {
	Old, New uint64
	Player   uint32
}

// Presence are the 0C90 presence bits that show the switch.
func (s Switch) Presence() map[int]statescript.Value {
	return map[int]statescript.Value{
		OldHeroBit: statescript.Asset(s.Old), NewHeroBit: statescript.Asset(s.New), PlayerBit: statescript.Entity(s.Player),
	}
}

// Player is what the notices read of a player of the match; the match's player implements it.
type Player interface {
	Slot() int
	// Entity is the player's controller entity.
	Entity() uint32
	Team() int
	// Card is the player's card (20308).
	Card() jamcodec.Message
	// Connected says whether the player's client is there.
	Connected() bool
	// Shown says whether this player's client has the other entity (the viewer's shown list).
	Shown(entity uint32) bool
	// QueueReliable queues a reliable message on the player's client.
	QueueReliable(msgID uint32, value jamcodec.Message)
	Spawned() bool
	StepsDone() int
	// Hero is the GUID of the hero the player plays.
	Hero() uint64
	// ControllerDelivered and ControllerDataLast are the player's controller stream: the last chunk the client
	// acknowledged and the last one with data.
	ControllerDelivered() int
	ControllerDataLast() int
}

// Match is what the notices read of the match.
type Match interface {
	Tick() int
	Players() []Player
	// PvPController says whether the match's controller is the PvP one (0C90).
	PvPController() bool
	ModeGUID() uint64
	FreeForAll() bool
	// SendController sends the player a controller frame. It asks Notices.Presence for the bits of a switch.
	SendController(p Player)
}

// Notices tracks who joined and left and which hero switches wait to be shown.
type Notices struct {
	match   Match
	entered map[int]int      // player slot -> the tick he came into the world
	waiting map[int][]Switch // player slot -> switches still to show him
	chunk   map[int]int      // player slot -> the chunk of his last notice frame
	sentAt  map[int]float64  // player slot -> when we last sent him a frame
	sending *sending
}

type sending struct {
	slot int
	sw   Switch
}

// New returns the notices of a match.
func New(m Match) *Notices {
	return &Notices{match: m, entered: map[int]int{}, waiting: map[int][]Switch{}, chunk: map[int]int{}, sentAt: map[int]float64{}}
}

// SwitchNotices says whether this match shows hero switches.
func (n *Notices) SwitchNotices() bool {
	return n.match.PvPController() && switchMode(n.match.ModeGUID())
}

// EnteredWorld notes the tick a player came into the world (the first time).
func (n *Notices) EnteredWorld(p Player) {
	if _, ok := n.entered[p.Slot()]; !ok {
		n.entered[p.Slot()] = n.match.Tick()
	}
}

func (n *Notices) enteredAt(slot, tick int) int {
	if t, ok := n.entered[slot]; ok {
		return t
	}
	return tick
}

// Card is the 20308 that first gives the viewer's client another player's card: "joined the game" when he came into
// the world after the viewer.
func (n *Notices) Card(viewer, other Player) jamcodec.Message {
	tick := n.match.Tick()
	if n.enteredAt(other.Slot(), tick) > n.enteredAt(viewer.Slot(), tick) {
		return JoinedMessage(other.Card())
	}
	return CardMessage(other.Card())
}

// Left sends the "left the game" line to the clients that have the player, before they drop him, and forgets him: his
// slot may be another's later (a bot's). A game that never came into the world was never shown, so it gets no line.
func (n *Notices) Left(p Player) {
	for _, viewer := range n.match.Players() {
		if viewer.Slot() != p.Slot() && viewer.Connected() && viewer.Shown(p.Entity()) {
			viewer.QueueReliable(PlayerCard, LeftMessage(p.Card()))
		}
	}
	n.Forget(p)
}

// Forget forgets a player who goes with no "left the game" line (a mission unit: no client ever had his card, only his
// name-only entity for the kill notices, and a line named him as a player who left, live): his slot may be another's later.
func (n *Notices) Forget(p Player) {
	delete(n.entered, p.Slot())
	delete(n.waiting, p.Slot())
	delete(n.chunk, p.Slot())
	delete(n.sentAt, p.Slot())
}

// Presence are the 0C90 presence bits of a switch, in the one controller frame that shows it; none otherwise.
func (n *Notices) Presence(p Player) map[int]statescript.Value {
	if n.sending == nil || n.sending.slot != p.Slot() {
		return nil
	}
	return n.sending.sw.Presence()
}

// HeroSwitched handles a switch from one hero to another: the player and the teammates whose clients have his entity
// (its component 29 gives the name) get the line; the next update sends it. The first pick is not a switch
// (oldHero 0).
func (n *Notices) HeroSwitched(p Player, oldHero uint64) {
	newHero := p.Hero()
	if oldHero == 0 || oldHero == newHero || !n.SwitchNotices() {
		return
	}
	sw := Switch{oldHero, newHero, p.Entity()}
	freeForAll := n.match.FreeForAll() // everyone is an enemy
	for _, reader := range n.match.Players() {
		same := reader.Slot() == p.Slot()
		teammate := reader.Team() == p.Team() && !freeForAll && reader.Shown(p.Entity())
		if !same && !teammate {
			continue
		}
		if reader.Spawned() && reader.Connected() && reader.StepsDone() >= 4 {
			n.waiting[reader.Slot()] = append(n.waiting[reader.Slot()], sw)
		}
	}
}

// Update sends the waiting switches, one controller frame each, once the client has every controller frame sent
// before. When his last one was a notice frame, a plain controller frame goes first: it clears the three (the old
// hero goes too, so that posts nothing).
func (n *Notices) Update(now float64) {
	for _, p := range n.match.Players() {
		waiting := n.waiting[p.Slot()]
		if len(waiting) == 0 {
			continue
		}
		if !p.Connected() {
			delete(n.waiting, p.Slot())
			continue
		}
		if p.ControllerDelivered() < p.ControllerDataLast() || now < n.sentAt[p.Slot()]+NoticeGap {
			continue
		}
		if last, ok := n.chunk[p.Slot()]; ok && p.ControllerDataLast() == last {
			n.match.SendController(p)
		} else {
			n.waiting[p.Slot()] = waiting[1:]
			n.sending = &sending{p.Slot(), waiting[0]}
			n.match.SendController(p)
			n.sending = nil
			n.chunk[p.Slot()] = p.ControllerDataLast()
		}
		n.sentAt[p.Slot()] = now
	}
}
