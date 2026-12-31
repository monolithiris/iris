// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/binary"
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
)

// Catches: the training partner made facing yaw 0 whatever way her spawn point faces. The computer 0x265F gives Create Dummy
// Bot the point's facing (n6 0x27A = STUConfigVarGetEntityFacingVector of the point 0x3992); the objects' world had no answer for a placed entity
// (live 2026-10-29 06:12, serve_w59.log "a graph reads STUConfigVarGetEntityFacingVector: the server has no answer"), so she faced +z.
func TestTheTrainingPartnerFacesHerSpawnPointsWay(t *testing.T) {
	t.Parallel()
	s, _, partner := practicePartner(t)
	m := s.a.m
	want, found := 0, false
	host := objectHost{m}
	for entity := range m.modePlay.points {
		at, _ := host.PlaceOf(entity)
		if math.Hypot(at[0]-34.24, at[2]-22.97) < 0.2 {
			q, _ := host.FacingOf(entity)
			x, y, z, w := q[0], q[1], q[2], q[3]
			want, found = dummyYaw(2*(x*z+w*y), 1-2*(x*x+y*y)), true
		}
	}
	for _, o := range m.statics.list {
		if !found && math.Hypot(o.Position[0]-34.24, o.Position[2]-22.97) < 0.2 {
			x, y, z, w := o.Rotation[0], o.Rotation[1], o.Rotation[2], o.Rotation[3]
			want, found = dummyYaw(2*(x*z+w*y), 1-2*(x*x+y*y)), true
		}
	}
	if !found {
		t.Fatal("no placed entity at the spawn point 0x3992 (34.24, 22.97)")
	}
	t.Logf("partner yaw %d, the point's %d", partner.bot.yaw, want)
	if want == 0 || partner.bot.yaw != want {
		t.Fatalf("the partner was made facing yaw %d, her spawn point faces %d", partner.bot.yaw, want)
	}
}

// partnerPickBag is the bag the computer's gallery sends with 0x1213 (0x265F n18): {0x8E6: the hero, 0x8E7: confirm}, laid out
// as the client's bags are (driver.ReadBag): three zero words, a flag byte, the count, each key as a compact u64 and a tagged
// value, then the sender and the instigator.
func partnerPickBag(hero uint64) []byte {
	bag := []byte{0, 0, 0, 0, 2, 0x03, 0xE6, 0x08, 4}
	bag = binary.LittleEndian.AppendUint64(bag, hero)
	bag = append(bag, 0x03, 0xE7, 0x08, 1, 1)
	return append(bag, make([]byte, 8)...)
}

// Catches: the computer's re-pick never reaching the server live. The computer runs its interact button and gallery per player
// at it (0x265F n2, STUStatescriptStateForEachTarget) on the player's own component, which the objects' world could not reach (live 2026-10-29
// 06:13, "per-target state: A0000102 runs no statescript here"): the client never had the gallery's instance and sent no 0x1213.
// Here the player walks to the computer, gets the gallery's section-126 child on his entity's statescript (his body's here: no
// controller graph runs), and sends 0x1213 as the client does: 21616 to his own entity, the child's id, the gallery's bag,
// through Match.GameMessage; the child takes it (sectionClientMessage), not the computer's whole graph.
func TestThePlayerAtTheComputerGetsItsGalleryAndHisPickRepicksThePartner(t *testing.T) {
	t.Parallel()
	s, p, partner := practicePartner(t)
	m := s.a.m
	var soldier uint64
	for _, h := range m.spawnable().All() {
		if h.Name == "Soldier: 76" {
			soldier = h.GUID
		}
	}
	var at [3]float64
	found := false
	for _, entity := range m.objects.All() {
		if r := m.objects.Runner(entity); r.Comp != nil && r.Comp.Running(0x265F) != nil {
			at, found = r.Position, true
		}
	}
	if !found {
		t.Fatal("no map object runs the computer's graph 0x265F")
	}
	s.a.pick(p, heroGUID(t, m.deps, "Soldier: 76")) // live the player plays a hero
	s.drive(0.2, actor{p, steady(input{})})
	p.mover.Relocate([3]float64{at[0] + 0.5, at[1], at[2]})
	s.drive(0.5, actor{p, steady(input{})})
	instance := 0
	comp := objectHost{m}.LaunchOn(nil, p.entity) // the controller's where it runs from its graph, else the body's (live: the body's)
	if comp == nil {
		t.Fatal("the match runs no component for the player's entity")
	}
	for _, inst := range comp.Instances() {
		if inst.Graph != nil && inst.Graph.Index == 0x265F && inst.Section == 126 { // the gallery's child (n25), which sends the pick
			instance = inst.ID
		}
	}
	if instance == 0 {
		t.Fatalf("the player at the computer (%v, he stands at %v) got no instance of 0x265F on his controller", at, p.mover.Position)
	}
	m.GameMessage(p, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": uint32(p.entity)}, "+0x80": partnerPickBag(soldier),
		"+0xA8": uint64(guidname.MessagePartnerPick), "+0xB0": instance}, s.a.now)
	s.drive(1, actor{p, steady(input{})})
	var now *Player
	for _, b := range m.heroBots() {
		if b.bot.dummy && !b.gone {
			now = b
		}
	}
	if now == nil || now.hero.GUID != soldier || now == partner {
		t.Fatalf("after the client's 0x1213 the partner is %v (want a new Soldier: 76)", now)
	}
}

// Catches: a client's game message from a per-target section child that names its own child's id (REWatch numbers its children
// itself, vm.rs spawn_section) lost on the server, whose child on the player has another id: the pick 0x1213 goes to the
// server's child of the section whose entry takes it (0x265F n28, section 126), not to the computer's whole graph.
func TestAPickNamingTheClientsOwnChildIdReachesTheSectionChild(t *testing.T) {
	t.Parallel()
	s, p, partner, _, instance, soldier := atTheComputer(t)
	m := s.a.m
	other := 0x7FFF
	for (objectHost{m}).LaunchOn(nil, p.entity).Instance(other) != nil {
		other--
	}
	if other == instance {
		t.Fatal("no free instance id")
	}
	m.GameMessage(p, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": uint32(p.entity)}, "+0x80": partnerPickBag(soldier),
		"+0xA8": uint64(guidname.MessagePartnerPick), "+0xB0": other}, s.a.now)
	s.drive(1, actor{p, steady(input{})})
	if now := newPartner(m); now == nil || now.hero.GUID != soldier || now == partner {
		t.Fatalf("after the client's 0x1213 naming id %d (the server's child is %d) the partner is %v (want a new Soldier: 76)", other, instance, now)
	}
}
