// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// pe2: not ported (needs main-only server API or a duplicate of an existing test): TestHisClientHasSprintsSpeedBonus
package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// soldierFacing is Soldier: 76 and a Reaper of the other team standing ahead of him (yaw 0: along +z) as offset says,
// with no training bots; tune, when set, tunes the deps.
func soldierFacing(t *testing.T, offset [3]float64, tune func(*Deps)) (a *bench, s, other *Player) {
	a = newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = beamFloor(t) // pe4: the stock world always has the map (beamFloor)
		if tune != nil {
			tune(d)
		}
	})
	s, other = a.join(1, "Soldier", 0), a.join(2, "Other", 1)
	a.spawn(s)
	a.spawn(other)
	a.pick(s, guidname.HeroSoldier76)
	a.pick(other, guidname.HeroReaper)
	a.run(1)
	outOfSpawnRoom(s) // pe4: as pe3 did for Echo, Moira and Symmetra
	here := s.mover.Position
	other.mover.Relocate([3]float64{here[0] + offset[0], here[1] + offset[1], here[2] + offset[2]})
	a.play(s, 0, 0.2)
	return a, s, other
}

// aimed sends the player's commands for ticks of 16 ms at a pitch (65536 units a turn, down positive), the buttons on the
// first.
func (a *bench) aimed(p *Player, buttons, pitch, ticks int) {
	frame := p.lastCommand.Frame
	for i := range ticks {
		b := 0
		if i == 0 {
			b = buttons
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Pitch: pitch, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
}

// The Heavy Pulse Rifle (0x254 n23): 20 a shot (#476, n117), twice at the head (m_critScalarOverride 2 off the visor), full to 30 m
// and down to 0.3 of it from 50 m (m_modifyHealthFalloffMinDist, m_modifyHealthFalloffMaxDist, m_modifyHealthScalarAtFalloffMaxDist).
func TestTheRifleDealsTwentyTwiceAtTheHeadAndFallsOffToThreeTenths(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		distance float64
		pitch    int
		want     float64
	}{{10, 0, 40}, {10, 1200, 20}, {60, 0, 12}} { // level, at his head volume (1.56..1.65 m, r 0.2): the eyes are as high
		a, s, other := soldierFacing(t, [3]float64{0, 0, c.distance}, nil)
		before := benchHealthOf(a, other)
		a.aimed(s, btnPrimary, c.pitch, 1)
		a.play(s, 0, 0.2)
		if lost := before - benchHealthOf(a, other); lost < c.want-0.001 || lost > c.want+0.001 {
			t.Errorf("a shot at %v m, pitch %d, took %v, want %v", c.distance, c.pitch, lost, c.want)
		}
	}
}

// A rifle hit tells its victim's client 25000 with the contact set of the rifle's bullet (+0xCA): 0x30D, the m_contactSet of its
// projectile definitions 0x3D4 and 0x1C85 (STUProjectileVisualComponent). The victim's client plays that set's impact on the
// material struck, with its sounds, only for a set the message names: live 2026-11-29 (hitfx probe, a Soldier bot's 9 hits on the
// player), 0 made no impact on the victim's side, 0x30D one contact effect 0x0920000000001219 (three sound keys) a hit.
func TestARifleHitTellsItsVictimTheBulletsContactSet(t *testing.T) {
	t.Parallel()
	a, s, other := soldierFacing(t, [3]float64{0, 0, 10}, nil)
	box := a.boxes[other]
	box.sent = nil
	a.aimed(s, btnPrimary, 0, 1)
	a.play(s, 0, 0.2)
	var taken jamcodec.Message
	for _, m := range box.sent {
		if m.id == combat.TakenNotice {
			taken = m.value
		}
	}
	if taken == nil {
		t.Fatal("the victim's client was told nothing of the hit")
	}
	if got := taken["+0xCA"]; got != uint64(0x30D) {
		t.Fatalf("25000 names the contact set %v, want 0x30D (the rifle bullet's)", got)
	}
}

// Catches: a splash victim heard no impact (player report 2026-12-04, "you can't tell when you are being hit"). A blast's 25000
// named contact set 0, with which the victim's client plays none (tellTaken). Helix Rocket at an enemy 10 m ahead: its blast's
// 25000 names the definition's m_explosionGetHitContactSet, 0x0120000000000015.
func TestABlastTellsItsVictimTheExplosionsContactSet(t *testing.T) {
	t.Parallel()
	a, s, other := soldierFacing(t, [3]float64{0, 0, 10}, nil)
	box := a.boxes[other]
	box.sent = nil
	a.aimed(s, btnSecondary, 0, 1)
	a.play(s, 0, 1)
	var sets []any
	for _, m := range box.sent {
		if m.id == combat.TakenNotice {
			sets = append(sets, m.value["+0xCA"])
		}
	}
	if !slices.Contains(sets, any(uint64(0x15))) {
		t.Fatalf("the victim's 25000s name the contact sets %v, want one 0x15 (the Helix blast's)", sets)
	}
}

// Catches: a victim of a melee or a beam heard no impact (player report 2026-12-04, "you can't tell when you are being hit"). A
// graph's ModifyHealth told its victim contact set 0 in 25000 (tellTaken), with which the client plays none; the set is the
// one the strike's Detect contact states name (nodes.ContactSetOn). Each strike held on a Reaper ahead must name one.
// Catches too: a beam whose set is the client's surface contact (Zarya, Symmetra, Moira's grasp) named it in every 25000, and
// its sounds stayed on the victim after the beam was gone until respawn (player report 2026-12-05). Those must name none.
func TestAStrikeWithNoProjectileTellsItsVictimAContactSet(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		hero     uint64
		button   int
		seconds  float64
		distance float64
		want     uint64
	}{
		{"quick melee", guidname.HeroSoldier76, btnMelee, 1, 1.5, 0x5EE},    // 0x43 n0, Soldier's #676
		{"Rocket Hammer", guidname.HeroReinhardt, btnPrimary, 1.5, 2, 0x65}, // 0x48 n11
		{"Tesla Cannon", guidname.HeroWinston, btnPrimary, 1, 4, 0xCF},
		{"Particle Cannon", guidname.HeroZarya, btnPrimary, 1, 5, 0}, // 0x241 n75, a surface contact: none
		{"Photon Projector", guidname.HeroSymmetra, btnPrimary, 1.5, 4, 0},
		{"Biotic Grasp", guidname.HeroMoira, btnSecondary, 1, 6, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) { d.Bots = &bots.Table{}; d.Collision = beamFloor(t) })
			s, other := a.join(1, "Striker", 0), a.join(2, "Other", 1)
			a.spawn(s)
			a.spawn(other)
			a.pick(s, c.hero)
			a.pick(other, guidname.HeroReaper)
			a.run(1)
			outOfSpawnRoom(s)
			here := s.mover.Position
			other.mover.Relocate([3]float64{here[0], here[1], here[2] + c.distance})
			a.play(s, 0, 0.3)
			box := a.boxes[other]
			box.sent = nil
			frame := s.lastCommand.Frame
			for range int(c.seconds / 0.016) {
				frame++
				s.TakeCommands([]commands.Command{{Frame: frame, Buttons: c.button, Subframe: commands.NoSubframe}})
				a.run(0.016)
			}
			a.play(s, 0, 0.5)
			n := 0
			for _, m := range box.sent {
				if m.id != combat.TakenNotice {
					continue
				}
				n++
				if set := m.value["+0xCA"]; set != c.want {
					t.Errorf("25000 names the contact set %v, want %#x", set, c.want)
				}
			}
			if n == 0 {
				t.Fatal("the strike told its victim nothing")
			}
		})
	}
}

// Catches: hit sounds missing on a loaded server (live 2026-11-28, 12 players, 28,800 skipped ticks). Graph 0x1C7 plays them on
// the shooter's client only as RM items of his owner chunk (OwnerMessages), loose, and no later chunk carries them: a chunk that
// never reached the client took its sound with it (a waiting delta a newer one replaced in the queue, one the next delta covered,
// a lost datagram). Soldier: 76's shot at an enemy while his owner chunks are lost for three ticks: its hit sound (0x1C7 n120 on
// the body, n51 at the head) must still reach his client, and once.
func TestAHitSoundOfALostOwnerChunkGoesInTheNext(t *testing.T) {
	t.Parallel()
	a, s, _ := soldierFacing(t, [3]float64{0, 0, 10}, nil)
	box, stream := a.boxes[s], s.bodyScript.Stream
	from, lost := len(box.entities), map[int]bool{}
	a.ackDelay(s, 4, func(u *world.EntityUpdate) bool {
		if u.Stream != stream || u.Chunk == nil || len(lost) == 3 || slices.Index(box.entities, u) < from {
			return false
		}
		lost[u.ChunkLast] = true
		return true
	})
	a.aimed(s, btnPrimary, 0, 1)
	a.play(s, 0, 0.5)
	inLost, arrived := 0, 0
	for _, r := range s.bodyScript.Reports() {
		for _, item := range r.RM {
			if inst := s.bodyScript.Comp.Instance(item.Instance); inst == nil || inst.Graph.Index != 0x1C7 || item.Node.Pos != 120 && item.Node.Pos != 51 {
				continue
			}
			if lost[r.Last] {
				inLost++
			} else {
				arrived++
			}
		}
	}
	if inLost == 0 {
		t.Fatal("no lost owner chunk carried the hit sound: the test lost the wrong chunks")
	}
	if arrived != 1 {
		t.Fatalf("the hit sound went in %d owner chunks that reached the client, want 1", arrived)
	}
}

// A Helix Rocket (0x254 n35) deals 40 on a direct hit and 80 in its blast, and its direct hit is never critical (its
// m_critScalarOverride is 1; m_damageClass's 2 made it 80 at the head, 160 in all).
func TestAHelixRocketDealsAHundredAndTwentyAtTheHeadToo(t *testing.T) {
	t.Parallel()
	a, s, other := soldierFacing(t, [3]float64{0, 0, 10}, nil)
	before := benchHealthOf(a, other)
	a.play(s, 0x02, 1.0)
	if lost := before - benchHealthOf(a, other); lost != 120 {
		t.Fatalf("a rocket at his head took %v, want 120 (40 and 80)", lost)
	}
}

// A Helix Rocket at his own feet costs him half its blast (m_selfModifyHealthScalar 0.5: 40) and lifts him (its package's push 4 and
// lift 6, his explosion's self scale 1), as his client does to its own body when its rocket goes off.
func TestAHelixRocketAtHisFeetHurtsHimHalfItsBlastAndLiftsHim(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 0})
	a := newBenchWith(t, game, func(d *Deps) { d.Bots = &bots.Table{}; d.Collision = stageLibrary(t, game) })
	p := a.join(1, "Soldier", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	a.run(1)
	outOfSpawnRoom(p)
	a.play(p, 0, 0.2)
	a.aimed(p, 0, 16000, 5)
	before, y := benchHealthOf(a, p), p.mover.Position[1]
	lift := 0.0
	frame := p.lastCommand.Frame
	for i := range 40 {
		b := 0
		if i == 0 {
			b = 0x02
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Pitch: 16000, Subframe: commands.NoSubframe}})
		a.run(0.016)
		lift = max(lift, p.mover.Velocity[1])
	}
	if lost := before - benchHealthOf(a, p); lost != 40 {
		t.Errorf("a rocket at his feet cost him %v, want 40", lost)
	}
	if lift < 5.9 || p.mover.Position[1] < y-0.01 {
		t.Errorf("the rocket lifted him at %.2f m/s, want about 6", lift)
	}
}

// Under the Tactical Visor the rifle's shots go to the target its search keeps (0x259 n9 into #921): the volley's own
// direction (m_overrideAimDir) is the line from the eye to the target's hard point, wherever the camera looks, and they cannot
// crit (m_critScalarOverride 1 under #842).
func TestTheVisorsShotsGoToItsTargetWhereverTheCameraLooks(t *testing.T) {
	t.Parallel()
	a, s, other := soldierFacing(t, [3]float64{0, 0, 10}, nil)
	s.bodyScript.SetUltCharge(s.bodyScript.UltCost())
	a.play(s, 0x20, 1.5)
	before := benchHealthOf(a, other)
	a.aimed(s, btnPrimary, -3000, 1) // 16 degrees up, over his head
	a.play(s, 0, 0.2)
	if lost := before - benchHealthOf(a, other); lost != 20 {
		t.Fatalf("a shot over his head under the visor took %v, want 20", lost)
	}
}

// The visor's mark: its search puts the aura 0x25A on a training bot it keeps, whose pulser (st4) the client runs once per pulse
// to show the mark on the bot (n5 -> n3, when the aura's owner is its own body). A client reading the state for the first time
// pulses only when the pulse is fresh, and that was counted from the aura's own start, so the mark never showed (live
// recording 2026-10-25 17:39). Counted from the bot's script's start, the pulse of an aura put on it in play is fresh.
func TestTheVisorsMarkOnABotPulsesOnTheClients(t *testing.T) {
	t.Parallel()
	//PE13 t.Skip("pe11: kept (budget): the mark pulser payload has fresh false, main wants true; pulser fresh bit source not yet verified in client behavior")
	a := newBench(t, practice([2]int{1, 0}))
	s := a.join(1, "Soldier", 0)
	a.spawn(s)
	a.pick(s, guidname.HeroSoldier76)
	a.run(1)
	var bot *bots.Bot
	for _, b := range a.m.bots {
		if b.Team == 1 && !b.Shooter() && !b.Dead {
			bot = b
			break
		}
	}
	turn := bot.Yaw * 2 * math.Pi / 65536
	at := [3]float64{bot.Position[0] + math.Sin(turn)*8, bot.Position[1], bot.Position[2] + math.Cos(turn)*8}
	frame := uint32(200000)
	step := func(buttons int) {
		s.mover.Relocate(at)
		frame++
		s.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Yaw: int(bot.Yaw) + 32768, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	for range 30 {
		step(0)
	}
	s.bodyScript.SetUltCharge(s.bodyScript.UltCost())
	step(0x20)
	for range 200 {
		step(0)
		host := a.m.statusHost(bot)
		if host == nil || host.script == nil {
			continue
		}
		snap := host.script.Snapshot()
		for id, info := range snap.Instances {
			if info.Graph != 0x25A {
				continue
			}
			pulser, _ := snap.States.Get(driver.StateKey{id, 4})
			fresh := false
			for _, item := range pulser.Payload {
				if item.Name == "fresh" {
					fresh = item.Value == true
				}
			}
			if !pulser.Active || !fresh {
				t.Fatalf("the mark's pulser on the bot: on %v, fresh %v (payload %v)", pulser.Active, fresh, pulser.Payload)
			}
			return
		}
	}
	t.Fatal("the visor put no mark on the bot")
}

// Tactical Visor's search empties its list when it ends (0x259 n11's end plug -> n13, ArrayClear of #2337e), so the rifle's
// shots go where he looks again: with the list kept, they went on to the visor's last target after its end.
func TestTheVisorsTargetsAreLetGoWhenItEnds(t *testing.T) {
	t.Parallel()
	a := newBench(t, practice([2]int{1, 0}))
	s := a.join(1, "Soldier", 0)
	a.spawn(s)
	a.pick(s, guidname.HeroSoldier76)
	a.run(1)
	var bot *bots.Bot
	for _, b := range a.m.bots {
		if b.Team == 1 && !b.Shooter() && !b.Dead {
			bot = b
			break
		}
	}
	turn := bot.Yaw * 2 * math.Pi / 65536
	at := [3]float64{bot.Position[0] + math.Sin(turn)*8, bot.Position[1], bot.Position[2] + math.Cos(turn)*8}
	frame := uint32(200000)
	step := func(buttons int) {
		s.mover.Relocate(at)
		frame++
		s.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Yaw: int(bot.Yaw) + 32768, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	list := func() int {
		if v := s.bodyScript.Comp.EntityVar(2337, false); v != nil {
			if items, ok := v.Value().(expr.Array); ok {
				return len(items)
			}
		}
		return 0
	}
	visor := func() bool {
		v := s.bodyScript.Comp.EntityVar(842, false)
		return v != nil && v.Value() == true
	}
	s.bodyScript.SetUltCharge(s.bodyScript.UltCost())
	step(0x20)
	held := false
	for i := 0; i < 600 && (!held || visor()); i++ {
		step(0)
		held = held || list() > 0
	}
	if !held || visor() {
		t.Fatalf("the visor's search held targets %v; the visor still on %v", held, visor())
	}
	step(0)
	if n := list(); n != 0 {
		t.Fatalf("after the visor its list holds %d targets", n)
	}
}
