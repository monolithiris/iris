// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/jamcodec"
)

func TestPracticeRangeNotifiesOnlyThePlayerWhoTriesToOpenSelectOutsideSpawn(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{2, 0}), nil)
	p, other := a.join(1, "First", 0), a.join(2, "Second", 0)
	a.spawn(p)
	a.spawn(other)
	a.pick(p, chargeHero)
	a.run(2)
	if !p.hasBody || !a.m.fromGraph(p) || !a.m.inSpawnRoom(p) {
		t.Fatal("expected a living Practice Range player with a graph controller in spawn")
	}

	send := func(open bool) {
		a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessageOpenOrClose, openBag(open), screenInstance(p)), a.now)
	}
	send(true)
	if got := len(sentMessagesOf(a.boxes[p], messages.SystemNoticeID)); got != 0 {
		t.Fatalf("opening in spawn sent %d notices", got)
	}
	p.mover.Position[0] += 1000
	if a.m.inSpawnRoom(p) {
		t.Fatal("expected a position outside spawn")
	}
	send(false)
	send(true)
	notices := sentMessagesOf(a.boxes[p], messages.SystemNoticeID)
	if len(notices) != 1 || jamcodec.UintAt(notices[0], "+0x78") != 0x0DE000000000043F {
		t.Errorf("requester's notices = %v, want the localized spawn room notice once", notices)
	}
	if got := len(sentMessagesOf(a.boxes[other], messages.SystemNoticeID)); got != 0 {
		t.Errorf("the other player received %d notices", got)
	}
}

// openBag is the parameter bag of the stock client's H message, game message 1360.025 {1442: open}: the message's three
// zero words and flag byte, one parameter, its key (a mask of two bytes: 0x05A2), a bool and the sender and instigator.
// The Rust client builds the same bytes (ow-net heroes::open_or_close_message).
func openBag(open bool) []byte {
	bag := []byte{0, 0, 0, 0, 1, 0x03, 0xA2, 0x05, 1, 0}
	if open {
		bag[len(bag)-1] = 1
	}
	return append(bag, make([]byte, 8)...)
}

// The client's {1442: open} bag is read the same by both of the server's readers: the hand-written controller's WantedOpen (the
// Practice Range) and the graph path's ReadBag (param.select_open, 0x05A2).
// Catches: the two controllers reading the client's H message differently.
func TestBothReadersTakeTheClientsOpenBag(t *testing.T) {
	t.Parallel()
	for _, open := range []bool{true, false} {
		bag := openBag(open)
		if got, found := heroselect.WantedOpen(bag); !found || got != open {
			t.Errorf("WantedOpen(%v) = %v, %v", open, got, found)
		}
		params, err := driver.ReadBag(bag)
		if err != nil {
			t.Fatal(err)
		}
		if got := params.ByID[0x05A2]; got != open {
			t.Errorf("ReadBag(%v) holds %v at 1442", open, got)
		}
	}
}

// The client's open-or-close message, with the wanted state in its bag {1442: open}, reaches a graph-driven controller's entry
// for 1360 (288B), which binds the parameter to the open flag v2438 (ids param.select_open): the flag takes the state the client
// asks for, and the bag the client used to send (no parameters) leaves it alone. The server does not need the hand-written
// controller's WantedOpen for these players. Oracle: the graph's own entry (data/statescript_ids_174.json, param.select_open).
// Catches: the screen's flag ignoring the wanted state, which the client's H flow (n200 sets 1442 to the opposite of the flag)
// relies on to close the screen it has open.
func TestTheOpenOrCloseBagDrivesAGraphControllersOpenFlag(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	players := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range players {
		a.spawn(p)
	}
	for _, p := range players {
		a.pick(p, chargeHero)
	}
	p := players[0]
	for i := 0; i < 60*62 && (!p.hasBody || p.hero.GUID != chargeHero); i++ {
		a.step()
	}
	if !p.hasBody || p.controller == nil {
		t.Fatalf("no body from the controller's graph after a minute")
	}
	open := ids.Default().Var("heroselect.open")
	flag := func() bool {
		v := p.controller.Comp.EntityVar(open, false)
		return v != nil && expr.Truthy(v.Value())
	}
	send := func(bag []byte) {
		entity := jamcodec.Message{"+0x0": uint32(p.entity)}
		a.m.GameMessage(p, jamcodec.Message{"+0x78": entity, "+0x80": bag, "+0xA8": uint64(guidname.MessageOpenOrClose), "+0xB0": screenInstance(p)}, a.now)
		a.run(2)
	}
	if !a.m.inSpawnRoom(p) {
		t.Skip("the player is not in its spawn room, where the graph lets the screen open")
	}
	before := flag()
	send(openBag(true))
	if !flag() {
		t.Errorf("{1442: true} left the screen's flag off (before: %v)", before)
	}
	send(make([]byte, 8)) // the bag the client used to send: no parameters
	if !flag() {
		t.Errorf("a message with no parameters changed the flag")
	}
	send(openBag(false))
	if flag() {
		t.Errorf("{1442: false} left the screen's flag on")
	}
}
