// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/jamcodec"
)

// gameMessageTo is a client's 21616 as STUStatescriptActionSendGameMessageToServer sends it: the message addressed to an entity, its bag, the instance.
func gameMessageTo(entity uint32, message uint64, bag []byte, instance int) jamcodec.Message {
	return jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": entity}, "+0x80": bag, "+0xA8": message, "+0xB0": instance}
}

// pickedOnScreen is one player with a body of chargeHero on a Practice Range of two, the other joined beside him.
func pickedOnScreen(t *testing.T) (*bench, *Player, *Player) {
	t.Helper()
	a := newBenchWith(t, practice([2]int{2, 0}), nil)
	p, q := a.join(1, "blue", 0), a.join(2, "red", 0)
	a.spawn(p)
	a.spawn(q)
	a.pick(p, chargeHero)
	for i := 0; i < 30*62 && (!p.hasBody || p.hero.GUID != chargeHero); i++ {
		a.step()
	}
	if !p.hasBody || p.hero.GUID != chargeHero {
		t.Fatalf("no body of the first pick")
	}
	a.run(1)
	return a, p, q
}

// Catches: a client's hero select message addressed to an entity not its own taken as its own pick (GameMessage gave 1361 to the
// sender's controller whatever entity it named). The client's sender STUStatescriptActionSendGameMessageToServer addresses its instance's own entity, so a pick
// to another player's entity is no stock client's: dropped and counted; the same pick to the sender's own entity is taken.
func TestAClientPickAddressedToAnotherPlayerIsDropped(t *testing.T) {
	t.Parallel()
	a, p, q := pickedOnScreen(t)
	a.m.GameMessage(p, gameMessageTo(q.entity, guidname.MessagePickHero, heroselect.PickBag(strikeHero), screenInstance(p)), a.now)
	a.run(5)
	if p.hero.GUID != chargeHero || q.hero.GUID == strikeHero {
		t.Fatalf("a pick addressed to %s's entity changed the heroes: %s plays %X, %s %X", q.name, p.name, p.hero.GUID, q.name, q.hero.GUID)
	}
	if p.refused.total != 1 {
		t.Fatalf("%d of %s's messages counted as dropped, want 1", p.refused.total, p.name)
	}
	a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessagePickHero, heroselect.PickBag(strikeHero), screenInstance(p)), a.now)
	for i := 0; i < 10*62 && p.hero.GUID != strikeHero; i++ {
		a.step()
	}
	if p.hero.GUID != strikeHero || p.refused.total != 1 {
		t.Fatalf("the pick to his own entity: %s plays %X with %d drops (want %X, 1)", p.name, p.hero.GUID, p.refused.total, strikeHero)
	}
}

// Catches: a parameter bag the client never sends taken. STUStatescriptActionSendGameMessageToServer sends its bag only while it is under 0x191
// bytes; a longer one is dropped, the same pick in a bag of the client's size taken.
func TestAClientBagOver400BytesIsDropped(t *testing.T) {
	t.Parallel()
	a, p, _ := pickedOnScreen(t)
	bag := heroselect.PickBag(strikeHero)
	big := append(append([]byte{}, bag...), make([]byte, clientBagMax+1-len(bag))...)
	a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessagePickHero, big, screenInstance(p)), a.now)
	a.run(5)
	if p.hero.GUID != chargeHero || p.refused.total != 1 {
		t.Fatalf("a %d-byte bag: %s plays %X with %d drops (want %X, 1)", len(big), p.name, p.hero.GUID, p.refused.total, chargeHero)
	}
}

// Catches: a message no graph on the sender's entity lists in its whitelist of client messages (m_validClientToServerGameMessages) taken from the
// client. The controller's hero select 0x288B lists 0x142E, which passes; 0x687, the mode's answer to a spawn request that the
// controller's 0xC90 n2 waits for, is listed by no graph, so no stock client sends it: dropped and counted.
func TestAClientMessageNoGraphOnItsEntityListsIsDropped(t *testing.T) {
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
	if !p.hasBody || !a.m.fromGraph(p) {
		t.Fatalf("no body from the controller's graph after a minute")
	}
	a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessageAskClose, nil, screenInstance(p)), a.now)
	a.run(1)
	if p.refused.total != 0 {
		t.Fatalf("the hero select's 0x142E to his own entity was dropped (%d)", p.refused.total)
	}
	a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessageSpawnAnswer, nil, 0), a.now)
	a.run(1)
	if p.refused.total != 1 {
		t.Fatalf("0x687 from the client: %d drops, want 1", p.refused.total)
	}
}

// atTheComputer puts the player at the Practice Range computer and gives the computer's entity and the id of the per-target
// section-126 instance of 0x265F (the gallery's) it made on his entity.
func atTheComputer(t *testing.T) (*scene, *Player, *Player, uint32, int, uint64) {
	t.Helper()
	s, p, partner := practicePartner(t)
	m := s.a.m
	soldier := heroGUID(t, m.deps, "Soldier: 76")
	var at [3]float64
	var computer uint32
	for _, entity := range m.objects.All() {
		if r := m.objects.Runner(entity); r.Comp != nil && r.Comp.Running(0x265F) != nil {
			at, computer = r.Position, entity
		}
	}
	if computer == 0 {
		t.Fatal("no map object runs the computer's graph 0x265F")
	}
	s.a.pick(p, soldier)
	s.drive(0.2, actor{p, steady(input{})})
	p.mover.Relocate([3]float64{at[0] + 0.5, at[1], at[2]})
	s.drive(0.5, actor{p, steady(input{})})
	instance := 0
	for _, inst := range (objectHost{m}).LaunchOn(nil, p.entity).Instances() {
		if inst.Graph != nil && inst.Graph.Index == 0x265F && inst.Section == 126 { // the gallery's child (n25), which sends the pick
			instance = inst.ID
		}
	}
	if instance == 0 {
		t.Fatalf("the player at the computer got no section-126 instance of 0x265F on his entity")
	}
	return s, p, partner, computer, instance, soldier
}

// newPartner is the dummy bot the computer runs now.
func newPartner(m *Match) *Player {
	var now *Player
	for _, b := range m.heroBots() {
		if b.bot.dummy && !b.gone {
			now = b
		}
	}
	return now
}

// Catches: the computer's 0x1213 taken addressed to the computer itself (objectClientMessage took any object entity whose graph
// lists the message). The client sends it from the per-target instance the computer made on the player (0x265F n23), so to the
// player's own entity (TestThePlayerAtTheComputerGetsItsGalleryAndHisPickRepicksThePartner); the computer's own entity is no
// stock client's target: dropped, the partner stays.
func TestTheComputersMessageAddressedToTheComputerIsDropped(t *testing.T) {
	t.Parallel()
	s, p, partner, computer, instance, soldier := atTheComputer(t)
	m := s.a.m
	m.GameMessage(p, gameMessageTo(computer, guidname.MessagePartnerPick, partnerPickBag(soldier), instance), s.a.now)
	s.drive(1, actor{p, steady(input{})})
	if now := newPartner(m); now != partner || p.refused.total != 1 {
		t.Fatalf("0x1213 to the computer's entity: partner %v (want the first, %v), %d drops (want 1)", now, partner, p.refused.total)
	}
}
