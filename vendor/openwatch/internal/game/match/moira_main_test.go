// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// pe2: not ported (needs main-only server API or a duplicate of an existing test): TestMoirasClientGetsHerBodysStateThroughAFade
package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Moira is a spec-free hero: everything she does comes from her graphs (Biotic Grasp 0x0F76 with its heal over time
// 0x10B4 and 0x10B3, Biotic Orb 0x10E4 with its orbs 0x10FF and 0x1100 and their auras 0x1102 and 0x1101, Fade 0x0F7C,
// Coalescence 0x1007).
const Moira uint64 = guidname.HeroMoira

// Her buttons: Fade is ability 1, Biotic Orb ability 2 (then primary picks the healing orb, secondary the damage orb).
const (
	moiraFade = 0x08
	moiraOrb  = 0x10
)

// moiraVersus is Moira, an ally of hers (a Reaper) 5 m in front and an enemy Reaper where offset says from her (yaw 0
// aims along +z), in the practice range without its training bots, over a collision library (nil: the flat floor).
func moiraVersus(t *testing.T, offset [3]float64, library *collision.Library) (a *bench, m, ally, enemy *Player) {
	t.Helper()
	a = newBenchWith(t, practice([2]int{2, 1}), func(d *Deps) {
		d.Bots = &bots.Table{}
		if library == nil {
			library = beamFloor(t) // pe4: the stock world always has the map (beamFloor)
		}
		if library != nil {
			d.Collision = library
		}
	})
	m = a.join(1, "Moira", 0)
	ally = a.join(2, "Ally", 0)
	enemy = a.join(3, "Enemy", 1)
	for _, p := range []*Player{m, ally, enemy} {
		a.spawn(p)
	}
	a.pick(m, Moira)
	a.pick(ally, guidname.HeroReaper)
	a.pick(enemy, guidname.HeroReaper)
	a.run(1)
	// pe3: out of the team's spawn room, where main's scene stood (outOfSpawnRoom).
	outOfSpawnRoom(m)
	here := m.mover.Position
	ally.mover.Relocate([3]float64{here[0], here[1], here[2] + 5})
	enemy.mover.Relocate([3]float64{here[0] + offset[0], here[1] + offset[1], here[2] + offset[2]})
	a.run(0.2)
	return a, m, ally, enemy
}

// moiraHurt takes amount off a player's health, their statescript told.
func moiraHurt(a *bench, p *Player, amount float64) {
	v := a.m.combat.VitalsOf(p)
	v.Damage(amount)
	p.bodyScript.SetHealth(v.Total(), v.MostTotal())
}

// moiraFrame is the last command frame a player sent, from 400000 for one who sent none.
func moiraFrame(p *Player) uint32 {
	if p.lastCommand == nil {
		return 400000
	}
	return p.lastCommand.Frame
}

// aside moves the ally 10 m to her right, out of the way.
func aside(a *bench, m, ally *Player) {
	here := m.mover.Position
	ally.mover.Relocate([3]float64{here[0] + 10, here[1], here[2]})
	a.run(0.2)
}

// everyone is one command frame of every player given, the first with its buttons and forward throttle, the others idle:
// a body's statescript runs only on its own commands, the auras on it too.
func everyone(a *bench, p *Player, buttons, forward int, others ...*Player) {
	for _, o := range others {
		o.TakeCommands([]commands.Command{{Frame: moiraFrame(o) + 1, Subframe: commands.NoSubframe}})
	}
	p.TakeCommands([]commands.Command{{Frame: moiraFrame(p) + 1, Buttons: buttons, Forward: forward, Subframe: commands.NoSubframe}})
	a.run(0.016)
}

// hold is frames of everyone with the same buttons held.
func hold(a *bench, frames, buttons int, p *Player, others ...*Player) {
	for i := 0; i < frames; i++ {
		everyone(a, p, buttons, 0, others...)
	}
}

// moiraVar is a variable of the instance of one of her graphs (scope 0), nil when it has none.
func moiraVar(p *Player, graphIndex, id int) expr.Value {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == graphIndex {
			if v := inst.FindVar(0, id, false); v != nil {
				return v.Value()
			}
		}
	}
	return nil
}

// thrownView is a thrown projectile in flight that is an entity (an orb): where it is and the way it goes.
type thrownView struct{ at, going [3]float64 }

func orbs(a *bench) []thrownView {
	var out []thrownView
	for _, r := range a.m.combat.Rockets() {
		if r.Entity != 0 {
			// pe7: going is how it flies now (Velocity); Direction stays how it left her hand.
			going, n := r.Direction, math.Sqrt(sq(r.Velocity[0])+sq(r.Velocity[1])+sq(r.Velocity[2]))
			if n > 0 {
				going = [3]float64{r.Velocity[0] / n, r.Velocity[1] / n, r.Velocity[2] / n}
			}
			out = append(out, thrownView{r.Position, going})
		}
	}
	return out
}

func dist(p, q [3]float64) float64 { return math.Sqrt(sq(p[0]-q[0]) + sq(p[1]-q[1]) + sq(p[2]-q[2])) }

// The damage beam (secondary, 0F76 st106's search, its ModifyHealth st22 50 a second) hurts the enemy it holds: its
// gate (st92) asks STUConfigVarGetEntityExists whether the target is a valid entity, which the body's world answered false for every
// other player's body, and the beam hurt no one. Moira heals herself 24 a second meanwhile while the target is a hero
// (st99, ModifyHealth st45).
func TestMoirasBeamHurtsItsTargetAndHealsHer(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 8}, nil)
	moiraHurt(a, m, 100)
	hold(a, 12, 0x02, m, ally, enemy) // the beam pays every 12 frames: a second of it is read from one payout on
	before, self := benchHealthOf(a, enemy), benchHealthOf(a, m)
	hold(a, 60, 0x02, m, ally, enemy)
	if got := before - benchHealthOf(a, enemy); math.Abs(got-50) > 3 {
		t.Fatalf("a second of the beam took %.1f off the enemy, want 50", got)
	}
	if got := benchHealthOf(a, m) - self; math.Abs(got-24) > 3 {
		t.Fatalf("a second of the beam healed her %.1f, want 24", got)
	}
	if benchHealthOf(a, ally) != 250 {
		t.Fatalf("the ally the beam passes is at %.1f, want untouched", benchHealthOf(a, ally))
	}
}

// The healing spray (primary, 0F76 st6: 20 projectiles a second at 40 m/s, 3.5 each) heals the allies its projectiles
// pass through and hurts no enemy (its hit heals, m_behavior clear, and passes bodies, m_modifyHealthEnemies clear), where every
// projectile was a 3.5 strike on the enemy and healed no one. Each hit also puts the aura 0x2C8 on the ally, whose 10B3
// gives 35 over the next 2 s (ModifyHealth st4's period #215), not all of it at once.
func TestMoirasSprayHealsAlliesOverTimeAndHurtsNoEnemy(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 8}, nil)
	moiraHurt(a, ally, 200)
	before := benchHealthOf(a, ally)
	hold(a, 30, 0x01, m, ally, enemy)
	if direct := benchHealthOf(a, ally) - before; direct < 15 || direct > 40 {
		t.Fatalf("half a second of spray healed %.1f, want the shots' 3.5 each and the first of the heal over time", direct)
	}
	if benchHealthOf(a, enemy) != 250 {
		t.Fatalf("the enemy behind the ally is at %.1f, want untouched", benchHealthOf(a, enemy))
	}
	mid := benchHealthOf(a, ally)
	hold(a, 30, 0, m, ally, enemy)
	early := benchHealthOf(a, ally) - mid
	hold(a, 120, 0, m, ally, enemy)
	late := benchHealthOf(a, ally) - mid
	if early >= 25 || late < 35 || late > 48 { // 35, and the shots still in the air
		t.Fatalf("after the last press the heal over time gave %.1f in 0.5 s and %.1f in 2.4 s, want 35 spread over 2 s", early, late)
	}
	if got := expr.Float(moiraVar(m, 0x0F76, 87)); got >= 100 {
		t.Fatalf("her biotic energy is %v after spraying, want it spent", got)
	}
}

// The healing orb (10E4 n20) flies through the bodies it meets and heals the hurt allies within 5 m 65 a second (its
// aura 0x2A1, 1102), slowing to 0.275 of its 20 m/s while it has one (10FF st4, STUStatescriptStateModifyProjectile), and goes once it gave 300
// (10FF n15 to n6, told what it gave as the source of the aura's heal). Its search took no one (the candidates' health
// had no answer), and its pool, 300 times its thrower's #0x314A (a ruleset key no answer named), was 0: it destroyed
// itself at once.
func TestMoirasHealingOrbHealsSlowsAndIsSpent(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 30}, nil)
	everyone(a, m, moiraOrb, 0, ally, enemy)
	hold(a, 10, 0, m, ally, enemy)
	everyone(a, m, 0x01, 0, ally, enemy)
	// pe11: the rate is the aura's 65 a second, counted from its first heal (the orb's first 3 frames give nothing: its aura
	// begins on its third frame, and its first payout comes one update later). 1102 n0 names update rate 3 (m_updateRate, 0.2 s; nodes/pickups.go updateEvery), so it heals
	// in payouts of the time since the last one: the rate is what the payouts after the first gave over the time between the
	// first and the fourth, a window of whole updates (a fixed frame window catches one payout more or less).
	given, first, atFirst := 0.0, -1, 0.0
	payouts, checked := 0, false
	for i := 0; i < 400 && len(orbs(a)) > 0; i++ {
		at := orbs(a)[0].at
		ally.mover.Relocate([3]float64{at[0], at[1] - 1.7, at[2] + 1}) // with the orb, and always hurt: it heals all it can
		moiraHurt(a, ally, 100)
		before := benchHealthOf(a, ally)
		everyone(a, m, 0, 0, ally, enemy)
		got := benchHealthOf(a, ally) - before
		given += got
		if first < 0 && given > 0 {
			first = i
		}
		if first == i {
			atFirst = given
		}
		if got > 0 && first >= 0 && i > first {
			payouts++
		}
		if payouts == 3 && !checked {
			checked = true
			os := orbs(a)
			if len(os) == 0 || math.Abs(dist(os[0].at, at)/0.016-5.5) > 0.3 {
				t.Fatalf("healing, the orb flies %+v, want 0.275 of 20 m/s", os)
			}
			if rate := (given - atFirst) / (float64(i-first) * 0.016); math.Abs(rate-65) > 1 {
				t.Fatalf("the orb healed %.1f a second, want 65", rate)
			}
		}
	}
	// its aura begins on its third frame and pays first one update (0.2 s, 13 frames) after its search first finds the ally. The
	// search (10FF n1, update rate 3: a scan every 12 frames) scans on the frames its hash of the node and the entity names
	// , so the first scan falls up
	// to a period after the aura begins, by the orb's id: with the Practice Range's health packs made first (their models, graph
	// 0x0046 n40) the orb is A0040004, not A0040000, and its first heal moved from frame 15 to 23.
	if first < 0 || first > 3+12+13 || !checked {
		t.Fatalf("the orb's first heal came at frame %d (rate checked %v), want one update after its search's first scan from its third", first, checked)
	}
	// 10FF n15 -> n3 adds each heal (message 0044) to #10379 and n5 ends the orb once it reaches 300 (#10380): the payout
	// that crosses 300 is given whole, so it gives 300 to 300 plus one update (65 x 0.21)
	if len(orbs(a)) != 0 || given < 299 || given > 300+14 {
		t.Fatalf("the orb gave %.1f and is still out: %v, want it gone at 300 (plus at most one update)", given, len(orbs(a)) != 0)
	}
}

// The damage orb (10E4 n21) hurts the enemies within 4 m 50 a second through its aura (0x2D5, 1101), not by striking
// them: its volley's 100 is no hit (m_modifyHealthEnemies clear), where the server struck the first enemy it met for 100 and ended
// the orb there. The aura's ModifyHealth updates every 0.2 s (m_updateRate = 3), so a frame loses at most one update's
// worth (50 x 0.21), far from the strike's 100.
func TestMoirasDamageOrbHurtsByItsAuraAlone(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 8}, nil)
	aside(a, m, ally)
	before := benchHealthOf(a, enemy)
	everyone(a, m, moiraOrb, 0, ally, enemy)
	hold(a, 10, 0, m, ally, enemy)
	everyone(a, m, 0x02, 0, ally, enemy)
	worst := 0.0
	for i := 0; i < 120; i++ {
		h := benchHealthOf(a, enemy)
		everyone(a, m, 0, 0, ally, enemy)
		worst = max(worst, h-benchHealthOf(a, enemy))
	}
	if worst > 12 {
		t.Fatalf("the enemy lost %.1f in one frame, want only the aura's 50 a second (one 0.2 s update at most)", worst)
	}
	if got := before - benchHealthOf(a, enemy); got < 40 {
		t.Fatalf("the damage orb took %.1f in 2 s, want its aura's", got)
	}
}

// An orb comes back off a wall as a mirror sends it (no share of its speed written: it keeps it all, and no gravity: it
// rests on nothing), where it stopped dead at the wall.
func TestMoirasOrbBouncesOffAWall(t *testing.T) {
	t.Parallel()
	// pe7: main's wall (face z 52) moved the 30 m she stands out of the spawn room (outOfSpawnRoom): 10 m ahead of her.
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 30}, stageLibrary(t, practice([2]int{2, 1}), block{20, 90, 1, 40, 82, 83}))
	aside(a, m, ally)
	everyone(a, m, moiraOrb, 0, ally, enemy)
	hold(a, 10, 0, m, ally, enemy)
	everyone(a, m, 0x02, 0, ally, enemy)
	hold(a, 50, 0, m, ally, enemy) // 0.8 s at 20 m/s: the wall 10 m ahead, and back
	os := orbs(a)
	if len(os) != 1 || os[0].going[2] > -0.99 || os[0].at[2] > 82 {
		t.Fatalf("after the wall the orb is %+v, want it coming back along -z in front of the wall", os)
	}
}

// Coalescence (1007) heals the allies along its beam 140 a second (st18, its 4 degree search st17) and hurts the enemies
// 70 (st20): a narrow cone missed the ally 5 m ahead whose capsule it ran through over its centre line.
func TestMoirasCoalescenceHealsAndHurtsAlongItsBeam(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 9}, nil)
	moiraHurt(a, ally, 200)
	m.bodyScript.SetUltCharge(m.bodyScript.UltCost())
	hold(a, 10, 0, m, ally, enemy)
	everyone(a, m, 0x20, 0, ally, enemy)
	hold(a, 40, 0, m, ally, enemy) // its cast
	ha, he := benchHealthOf(a, ally), benchHealthOf(a, enemy)
	hold(a, 50, 0, m, ally, enemy)
	if got := (benchHealthOf(a, ally) - ha) / 0.8; math.Abs(got-140) > 8 {
		t.Fatalf("Coalescence healed the ally %.1f a second, want 140", got)
	}
	if got := (he - benchHealthOf(a, enemy)) / 0.8; math.Abs(got-70) > 5 {
		t.Fatalf("Coalescence hurt the enemy %.1f a second, want 70", got)
	}
}

// Healing charges the healer's ultimate (0x0B8B n31 takes the engine's "healing given"), which only the Biotic Field told
// before: her spray's heal charged nothing.
func TestMoirasHealingChargesHerUltimate(t *testing.T) {
	t.Parallel()
	rose := map[bool]float64{}
	for _, hurt := range []bool{false, true} {
		a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 30}, nil)
		if hurt {
			moiraHurt(a, ally, 200)
		}
		before := ultOf(m)
		hold(a, 30, 0x01, m, ally, enemy)
		rose[hurt] = ultOf(m) - before
	}
	if rose[true] <= rose[false]+1 {
		t.Fatalf("spraying a hurt ally charged %.2f, a whole one %.2f: healing charges nothing", rose[true], rose[false])
	}
}

// Fade (0F7C) holds #530e (IsPhased) up for its 0.75 s, and a phased body is no enemy anyone hits: the enemy's shotgun at
// point blank hurts her before and not during it.
func TestMoirasFadeMakesHerUntouchable(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 3}, nil)
	aside(a, m, ally)
	shoot := func(fade bool) float64 {
		if fade { // fading from the frame before the shot
			everyone(a, m, moiraFade, 0, ally, enemy)
			everyone(a, m, 0, 0, ally, enemy)
		}
		before := benchHealthOf(a, m)
		for i := 0; i < 20; i++ {
			ally.TakeCommands([]commands.Command{{Frame: moiraFrame(ally) + 1, Subframe: commands.NoSubframe}})
			enemy.TakeCommands([]commands.Command{{Frame: moiraFrame(enemy) + 1, Buttons: 0x01, Yaw: turnAround, Subframe: commands.NoSubframe}})
			m.TakeCommands([]commands.Command{{Frame: moiraFrame(m) + 1, Subframe: commands.NoSubframe}})
			a.run(0.016)
		}
		return before - benchHealthOf(a, m)
	}
	if lost := shoot(false); lost <= 0 {
		t.Fatal("the shotgun at point blank hurt her nothing")
	}
	hold(a, 90, 0, m, ally, enemy)
	if lost := shoot(true); lost != 0 {
		t.Fatalf("fading, she lost %.1f to the shotgun, want none", lost)
	}
}

// Fade's movement mods (0F7C st19: speed +2.5, jump speed +6, no collision with bodies) are the mover's own: it takes her
// 3.5 times as far as she walks.
func TestMoirasFadeSpeedsHerUp(t *testing.T) {
	t.Parallel()
	walked := func(fade bool) float64 {
		a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, -30}, nil)
		aside(a, m, ally)
		for i := 0; i < 30; i++ { // up to speed
			everyone(a, m, 0, 127, ally, enemy)
		}
		start := m.mover.Position
		for i := 0; i < 40; i++ {
			buttons := 0
			if fade && i == 0 {
				buttons = moiraFade
			}
			everyone(a, m, buttons, 127, ally, enemy)
		}
		return dist(start, m.mover.Position)
	}
	plain, faded := walked(false), walked(true)
	if faded < 2.5*plain {
		t.Fatalf("in 0.64 s she walked %.2f m and faded %.2f m, want Fade 3.5 times as fast", plain, faded)
	}
}

// The damage orb hurts the training bots too: its aura on a bot (1101) takes its instigator from the orb's thrower (n13,
// STUConfigVarGetProjectileOwner of its sender), which a bot's world did not know the thrown entities to answer, so the aura's ModifyHealth
// dealt for no one and the orb hurt no bot (live: "damage orb doesn't do any damage").
func TestMoirasDamageOrbHurtsATrainingBot(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	m := a.join(1, "Moira", 0)
	a.spawn(m)
	a.pick(m, Moira)
	a.run(1)
	var target int = -1
	for i, b := range a.m.bots {
		if b.Team != m.team && !b.Dead && (target < 0 || math.Abs(b.Position[1]-m.mover.Position[1]) < 3) {
			target = i
		}
	}
	b := a.m.bots[target]
	m.mover.Relocate([3]float64{b.Position[0], b.Position[1], b.Position[2] - 8})
	a.run(0.3)
	subject, _ := a.m.combat.Resolve(b.Entity)
	before := subject.Vitals.Total()
	everyone(a, m, moiraOrb, 0)
	hold(a, 10, 0, m)
	everyone(a, m, 0x02, 0)
	hold(a, 120, 0, m)
	if got := before - subject.Vitals.Total(); got < 40 {
		t.Fatalf("the damage orb took %.1f off the training bot in 2 s, want its aura's 50 a second", got)
	}
}

// A fading body is out of the other bodies' way (0F7C st18, STUStatescriptStateInvisible with m_hideModel): an enemy walks through her, where
// her body stops him when she does not fade. An ally never stops at her: the team is one soft group (contacts.Obstacle.Friendly).
func TestAFadingBodyDoesNotStopAnother(t *testing.T) {
	t.Parallel()
	walked := func(fade bool) float64 {
		a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, -30}, nil)
		here := m.mover.Position
		enemy.mover.Relocate([3]float64{here[0], here[1], here[2] + 2})
		a.run(0.2)
		start := enemy.mover.Position
		for i := 0; i < 40; i++ {
			buttons := 0
			if fade && i == 0 {
				buttons = moiraFade
			}
			enemy.TakeCommands([]commands.Command{{Frame: moiraFrame(enemy) + 1, Forward: 127, Yaw: turnAround, Subframe: commands.NoSubframe}})
			ally.TakeCommands([]commands.Command{{Frame: moiraFrame(ally) + 1, Subframe: commands.NoSubframe}})
			m.TakeCommands([]commands.Command{{Frame: moiraFrame(m) + 1, Buttons: buttons, Subframe: commands.NoSubframe}})
			a.run(0.016)
		}
		return dist(start, enemy.mover.Position)
	}
	if blocked, through := walked(false), walked(true); blocked > 2 || through < 3 {
		t.Fatalf("the enemy walked %.2f m into her and %.2f m into her fading, want stopped and through", blocked, through)
	}
}

// The beam refills her biotic energy (#87, synced) 15 a second while it hurts an enemy hero: 0F76 n48 adds 3 for each
// "damage dealt" with the tag 0x3BF, which the engine posts per damage instance, a damage tick of the beam's rate
// (combat's damageTick), not per command frame; once a frame it refilled 100 in about half a second (live). The beam's
// ModifyHealth st21 names update rate 3 (m_updateRate = 0.2 s, nodes/pickups.go updateEvery): 5 events a second, 3 each.
func TestMoirasBeamRefillsHerEnergyFifteenASecond(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 8}, nil)
	aside(a, m, ally)
	hold(a, 300, 0x01, m, ally, enemy) // spray it down
	hold(a, 30, 0, m, ally, enemy)
	before := expr.Float(moiraVar(m, 0x0F76, 87))
	hold(a, 125, 0x02, m, ally, enemy) // 2 s of beam
	after := expr.Float(moiraVar(m, 0x0F76, 87))
	passive := 2 * 2.4 // her regeneration meanwhile (n43: #12096 a second)
	if got := (after - before - passive) / 2; before > 60 || math.Abs(got-15) > 3 {
		t.Fatalf("2 s of the beam took her energy from %.1f to %.1f: %.1f a second over her regeneration, want 15", before, after, got)
	}
}

// Simple Trigonometry's report: a spent healing orb destroys itself (10FF n5 -> n6) and then sends 0x60E (0x358 the criterion
// 30F2) to STUConfigVarGetProjectileOwner(GetOwner) (n13), which 10E4 n61 -> n62 -> n63 takes into #7283 or #7252 (n65/n66). The owner of
// an orb that went this frame had no answer, so the message went nowhere and Moira never heard of the spent orb.
func TestMoirasSpentOrbTellsHerAfterItGoes(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 30}, nil)
	everyone(a, m, moiraOrb, 0, ally, enemy)
	hold(a, 10, 0, m, ally, enemy)
	everyone(a, m, 0x01, 0, ally, enemy)
	for i := 0; i < 400 && len(orbs(a)) > 0; i++ {
		at := orbs(a)[0].at
		ally.mover.Relocate([3]float64{at[0], at[1] - 1.7, at[2] + 1})
		moiraHurt(a, ally, 100)
		everyone(a, m, 0, 0, ally, enemy)
	}
	if len(orbs(a)) != 0 {
		t.Fatal("the orb was not spent")
	}
	hold(a, 2, 0, m, ally, enemy)
	if !expr.Truthy(moiraVar(m, 0x10E4, 7283)) && !expr.Truthy(moiraVar(m, 0x10E4, 7252)) {
		t.Fatalf("10E4 #7283 %v #7252 %v after the spent orb went, want one set by its 0x60E", moiraVar(m, 0x10E4, 7283), moiraVar(m, 0x10E4, 7252))
	}
}
