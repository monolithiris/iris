// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

func TestDVasFirstMechCreatesHealthAndItsPlayerLink(t *testing.T) {
	sizes := [2]int{1, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots, d.Collision = &bots.Table{}, floorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	dva, foe := s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1)
	s.order = []*Player{dva, foe}
	view := viewOf(t, s.a, foe)
	s.a.spawn(foe)
	s.a.pick(foe, guidname.HeroSoldier76)
	s.a.spawn(dva)
	s.a.pick(dva, guidname.HeroDVa)
	idle := steady(input{})
	s.drive(2, actor{dva, idle}, actor{foe, idle})
	if dva.driven() == nil {
		t.Fatal("D.Va never took control of the first mech")
	}
	check := func(t *testing.T, mech uint32) {
		t.Helper()
		box := s.a.boxes[foe]
		seen := creates(t, box)
		pet, player := seen[mech], seen[dva.entity]
		if pet.create == nil || player.create == nil {
			t.Fatal("the opponent did not receive both the mech and its player controller")
		}
		master, _ := pet.create.Components.Uint(72, 0)
		if master != uint64(dva.entity) {
			t.Errorf("the mech names master %08X, want %08X", master, dva.entity)
		} else if name, _ := player.create.Components[29][1].(string); name == "" {
			t.Error("the mech's master carries no battle tag")
		}
		if now, most, known := view.Health(mech); !known || now <= 0 || now != most {
			t.Errorf("the unhurt mech has %v/%v health, known %v", now, most, known)
		}
		link := -1
		for i, u := range box.entities {
			if u.Entity != dva.entity || u.Op != world.OpUpdate || box.records[u] == nil {
				continue
			}
			components, err := servertest.ReadUpdate(box.records[u])
			if err != nil {
				t.Fatal(err)
			}
			if target, _ := components.Uint(44, 0); target == uint64(mech) {
				link = i
				break
			}
		}
		t.Logf("mech %08X flags %02X queue positions controller=%d mech=%d control-link=%d primary=%08X",
			mech, pet.create.Flags, player.at, pet.at, link, dva.possessionSlots()[2])
		if pet.create.Flags&world.PlayerPath != 0 {
			t.Errorf("the mech carries PlayerPath (flags %02X), breaking remote possessor/hero resolution", pet.create.Flags)
		}
		if link <= pet.at || link <= player.at {
			t.Error("the opponent should receive the control link after both creates")
		}
	}
	oldMech, oldPilot := dva.driven().pet.ID, dva.body
	t.Run("first", func(t *testing.T) { check(t, oldMech) })
	if !s.a.m.combat.KillByWorld(dva) {
		t.Fatal("the world kill did not remove the first life")
	}
	s.drive(7, actor{dva, idle}, actor{foe, idle})
	if dva.driven() == nil || dva.body == oldPilot || dva.driven().pet.ID == oldMech {
		t.Fatal("a respawn did not bring a new pilot and mech")
	}
	t.Run("respawned", func(t *testing.T) { check(t, dva.driven().pet.ID) })
}

func TestDVasMechSurvivesItsLethalCriticalUntilEjection(t *testing.T) {
	s, dva, foe := mechVersus(t, guidname.HeroSoldier76)
	view := viewOf(t, s.a, foe)
	mech := dva.driven().pet
	idle := steady(input{})
	feet := mech.Mover().Position
	mover, _ := s.a.m.deps.Movers.Data(foe.bodyGUID())
	from := foe.mover.Position
	dx, dy, dz := feet[0]-from[0], feet[1]+1.75-from[1]-mover.Eye, feet[2]+0.73-from[2]
	yaw := int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi)))
	pitch := int(math.Round(-math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)))
	fire := steady(input{buttons: btnPrimary, held: true, yaw: yaw, pitch: pitch})
	var depleted bool
	for range 6 * 62 {
		s.drive(0.016, actor{dva, idle}, actor{foe, fire})
		if vitals := s.a.m.combat.Vitals(mech.ID); vitals != nil && vitals.NoHealthLeft() {
			depleted = true
			break
		}
	}
	if !depleted {
		t.Fatal("Soldier's shots did not deplete the mech")
	}
	var lastHit jamcodec.Message
	for _, msg := range s.a.boxes[foe].sent {
		if msg.id == combat.HitMessage {
			hit := jamcodec.MessageAt(msg.value, "+0x78")
			if jamcodec.UintAt(jamcodec.MessageAt(hit, "+0x0"), "+0x0") == uint64(mech.ID) {
				lastHit = hit
			}
		}
	}
	if flags := jamcodec.UintAt(lastHit, "+0x8"); flags&combat.Critical == 0 || flags&combat.Killing != 0 {
		t.Fatalf("the last mech hit should be a held critical hit, flags %X", flags)
	}
	for tick := range 56 {
		foe.Queue(s.a.m.RemoteMovements(foe)...)
		if mech.Gone() || !view.Exists(mech.ID) || dva.driving == nil {
			t.Fatalf("the mech disappeared %d ticks after depletion (gone=%v client=%v driven=%v)", tick, mech.Gone(), view.Exists(mech.ID), dva.driving != nil)
		}
		if mech.ConcealBits() != 0 || view.State(mech.ID, 0xB2F, 16) {
			t.Fatalf("the mech turned invisible %d ticks after depletion", tick)
		}
		if movement := view.Entity(mech.ID).Movement; movement == nil || movement.Position != mech.Mover().Position {
			t.Fatalf("the opponent lost the mech's movement record %d ticks after depletion", tick)
		}
		s.drive(0.016, actor{dva, idle}, actor{foe, idle})
	}
	// A held mech shows combat's heldHealth (0x1p-16), not 0: at 0 (or below expr.Epsilon) the client counts it dead or fires 0x1CF #253 <= 0 before ejection.
	if now, most, known := view.Health(mech.ID); !known || now != 0x1p-16 || most <= 0 {
		t.Errorf("the opponent's depleted mech health is %v/%v known %v", now, most, known)
	}
	if !view.State(mech.ID, 0x276, 10) {
		t.Error("the surviving mech's depletion animation did not reach the opponent")
	}
	s.drive(0.3, actor{dva, idle}, actor{foe, idle})
	if dva.driving != nil || !view.State(dva.body, 0x26A, 27) {
		t.Error("the critical-hit ejection did not return the pilot with her animation")
	}
}

// Catches: D.Va's in-mech comm wheel and equipped voice lines speaking from her hidden pilot body instead of
// her driven mech (missing mech origin/1P perspective and mech voice filter/0x191E in-mech criteria), or her mech
// carrying PlayerPath on remote clients so hero-name lookups broke.
func TestDVasInMechVoiceLinesSpeakFromTheMech(t *testing.T) {
	t.Parallel()
	s, dva, foe := mechVersus(t, guidname.HeroSoldier76)
	idle := steady(input{})
	d := dva.driven()
	if d == nil {
		t.Fatal("D.Va is not driving her mech")
	}
	mech := d.pet.ID
	s.drive(0.2, actor{dva, idle}, actor{foe, idle})

	// Pick any valid D.Va voice line unlock from comms data and equip it in slot 0.
	var voiceUnlock uint64
	if s.a.m.deps.Comms != nil && s.a.m.voice != nil {
		for unlock, stim := range s.a.m.deps.Comms.Unlocks {
			if _, ok := s.a.m.voice.Say(comms.Ask{Body: d.definition, Stimulus: stim}); ok {
				voiceUnlock = unlock
				break
			}
		}
	}
	if voiceUnlock != 0 {
		dva.cosmetics = map[uint64]gamehost.Cosmetics{dva.heroGUID(): {VoiceLines: []uint64{voiceUnlock}}}
	}

	voiceSpeakers := func(box *testBox, from int) ([]uint32, []uint64) {
		var speakers []uint32
		var lines []uint64
		for _, msg := range box.sent[from:] {
			if msg.id != messages.VoiceLineID {
				continue
			}
			speakers = append(speakers, uint32(jamcodec.UintAt(jamcodec.MessageAt(msg.value, "+0x78"), "+0x0")))
			lines = append(lines, jamcodec.UintAt(msg.value, "+0x90"))
		}
		return speakers, lines
	}

	const helloOption uint64 = 0x0A9000000000016B
	for _, tc := range []struct {
		name   string
		option uint64
	}{
		{"Hello", helloOption},
		{"Acknowledge", guidname.SlotAcknowledge},
	} {
		start := len(s.a.boxes[dva].sent)
		s.a.m.WheelChoice(dva, jamcodec.Message{"+0x78": tc.option, "+0x80": false, "+0x84": jamcodec.Message{"+0x0": uint32(0)}})
		s.drive(0.4, actor{dva, idle}, actor{foe, idle})
		speakers, lines := voiceSpeakers(s.a.boxes[dva], start)
		if len(speakers) == 0 {
			t.Fatalf("%s: no 27500 voice line sent to D.Va", tc.name)
		}
		for i, sp := range speakers {
			if sp != mech {
				t.Errorf("%s: voice line %016X spoke from %08X (pilot=%08X), want mech %08X", tc.name, lines[i], sp, dva.body, mech)
			}
		}
		s.drive(3.0, actor{dva, idle}, actor{foe, idle})
	}

	if voiceUnlock != 0 {
		start := len(s.a.boxes[dva].sent)
		s.a.m.WheelChoice(dva, jamcodec.Message{"+0x78": comms.VoiceRing[0], "+0x80": false, "+0x84": jamcodec.Message{"+0x0": uint32(0)}})
		s.drive(0.4, actor{dva, idle}, actor{foe, idle})
		speakers, lines := voiceSpeakers(s.a.boxes[dva], start)
		if len(speakers) == 0 {
			t.Fatal("equipped voice line: no 27500 sent to D.Va")
		}
		for i, sp := range speakers {
			if sp != mech {
				t.Errorf("equipped voice line %016X spoke from %08X, want mech %08X", lines[i], sp, mech)
			}
		}
	}

	// Self-Destruct (explicit pilot-body line) must still fire from D.Va's pilot body when she ejects.
	if _, err := s.a.m.FillUltimate(dva, 1); err != nil {
		t.Fatal(err)
	}
	start := len(s.a.boxes[dva].sent)
	s.drive(0.05, actor{dva, steady(input{buttons: btnUltimate})}, actor{foe, idle})
	s.drive(0.4, actor{dva, idle}, actor{foe, idle})
	speakers, _ := voiceSpeakers(s.a.boxes[dva], start)
	var pilotSpoke bool
	for _, sp := range speakers {
		if sp == dva.body {
			pilotSpoke = true
		}
	}
	if !pilotSpoke {
		t.Errorf("Self-Destruct did not speak from D.Va's pilot body %08X (got speakers %X)", dva.body, speakers)
	}
}
