// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Zarya's kit as upstream's pull request #106 (opened by JessicaBoom, its commit 4638c43f by LizRollin) has it, as acceptance
// tests of the graphs the VM runs: that pull request hand-coded a hero module (a falling surge, a bubble's health, an energy
// log), and these tests ask the same things of the game's own graphs on this line, where no hero has code of its own. The
// scenes are the pull request's own (its zarya_test.go); each test says what that pull request found.
const (
	zBtnE        = 0x10 // Ability2, the Projected Barrier
	zBtnUltimate = 0x20 // the Graviton Surge

	// the entities her graphs make (definitions)
	zParticleBarrier  uint64 = guidname.EntityParticleBarrier  // 0x0244 n8's Pet
	zProjectedBarrier uint64 = guidname.EntityProjectedBarrier // 0x025C n26's Pet

	zEnergy = 87 // her body's energy #87
)

// zaryaScene is Zarya (team 0) and an enemy (team 1) 30 m out on the floor, the second 8 m in front of her aim.
type zaryaScene struct {
	*scene
	zarya, other, foe *Player
}

// newZaryaScene joins Zarya and a second body on the stage's flat floor: the other is an enemy, or an ally with ally set.
func newZaryaScene(t *testing.T, ally bool, offset [3]float64) *zaryaScene {
	t.Helper()
	game := practice([2]int{2, 1})
	library := floorLibrary(t, game)
	who := []sceneHero{{"Zarya", guidname.HeroZarya, 0}, {"Other", tankHero, 1}}
	if ally {
		who = []sceneHero{{"Zarya", guidname.HeroZarya, 0}, {"Other", tankHero, 0}, {"Foe", tankHero, 1}}
	}
	s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision = library }, who...)
	z := &zaryaScene{scene: s, zarya: s.order[0], other: s.order[1], foe: s.order[len(s.order)-1]}
	s.placeFrom(z.zarya, z.zarya, [3]float64{0, 0, 30})
	s.placeFrom(z.other, z.zarya, offset)
	return z
}

// madeOf are the made entities of a definition that stand now.
func (s *scene) madeOf(definition uint64) []*entities.Entity {
	var out []*entities.Entity
	if s.a.m.made == nil {
		return nil
	}
	for _, e := range s.a.m.made.Entities() {
		if e.Definition == definition {
			out = append(out, e)
		}
	}
	return out
}

func zaryaEnergy(p *Player) float64 {
	if v := p.bodyScript.Comp.EntityVar(zEnergy, false); v != nil {
		return expr.Float(v.Value())
	}
	return 0
}

func distance3(a, b [3]float64) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}

// Her Particle Barrier (shift) keeps the hits off her while it is up: her barrier status makes her Invulnerable, takes the
// hit as Blocked and hands it to the bubble, whose graph (0x0256) takes it into its 200 health and tells her (0x0146):
// her energy gains a fifth of it. That pull request's finding: the bubble took nothing, she was hurt and gained nothing.
func TestZaryasParticleBarrierTakesTheHitsAndChargesHer(t *testing.T) {
	t.Parallel()
	z := newZaryaScene(t, false, [3]float64{0, 0, 8})
	z.play(0.3, input{buttons: btnShift})
	bubbles := z.madeOf(zParticleBarrier)
	if len(bubbles) != 1 {
		t.Fatalf("after the shift press there are %d bubbles", len(bubbles))
	}
	bubble := bubbles[0]
	health := healthOf(z.scene, z.zarya)
	feet := z.zarya.mover.Position
	blast := func(amount float64) {
		z.a.m.combat.Explode(z.foe, [3]float64{feet[0], feet[1] + 1, feet[2]}, func(float64) float64 { return amount }, 3)
		z.play(0.1, input{})
	}
	blast(50)
	if got := healthOf(z.scene, z.zarya); got != health {
		t.Fatalf("behind her bubble she went from %.1f to %.1f", health, got)
	}
	if v := z.a.m.combat.Vitals(bubble.ID); v == nil || v.Total() != 150 {
		t.Fatalf("the bubble's pools after a 50 hit: %+v", v)
	}
	if energy := zaryaEnergy(z.zarya); energy != 10 {
		t.Fatalf("her energy after the bubble took 50 is %v, want 10", energy)
	}
	blast(250)
	if got := zaryaEnergy(z.zarya); got != 40 {
		t.Fatalf("energy after the hit broke the barrier = %v, want 40", got)
	}
	z.play(1, input{})
	if n := len(z.madeOf(zParticleBarrier)); n != 0 {
		t.Fatalf("a second after its 200 were taken %d bubbles are left", n)
	}
	if got := healthOf(z.scene, z.zarya); got != health {
		t.Fatalf("the hit that broke the bubble reached her: %.1f to %.1f", health, got)
	}
	blast(50)
	if got := healthOf(z.scene, z.zarya); got != health-50 {
		t.Fatalf("with the bubble gone a 50 hit took her from %.1f to %.1f", health, got)
	}
}

func TestZaryaBarriersAccumulateFractionalEnergy(t *testing.T) {
	t.Parallel()
	for _, projected := range []bool{false, true} {
		name := "particle"
		if projected {
			name = "projected"
		}
		t.Run(name, func(t *testing.T) {
			z := newZaryaScene(t, projected, [3]float64{0, 0, 7})
			owner := newRemoteView(t, z.a, z.zarya, z.zarya.Body(), guidname.HeroZarya)
			z.a.onTick = func() { owner.take(z.a.tick) }
			target, buttons := z.zarya, btnShift
			if projected {
				target, buttons = z.other, zBtnE
				z.placeFrom(z.foe, target, [3]float64{0, 0, 6})
			}
			z.play(0.35, input{buttons: buttons})
			def := zParticleBarrier
			if projected {
				def = zProjectedBarrier
			}
			bubbles := z.madeOf(def)
			if len(bubbles) != 1 {
				t.Fatalf("got %d barriers, want one", len(bubbles))
			}
			for i := 1; i <= 3; i++ {
				z.blastAt(target, 2)
				z.play(0.08, input{})
				want := float64(i) * 0.4
				if got := zaryaEnergy(z.zarya); math.Abs(got-want) > 1e-5 {
					t.Errorf("server energy after hit %d = %v, want %v", i, got, want)
				}
				if got := owner.client.Vars[[2]int{0, zEnergy}]; got == nil || math.Abs(expr.Float(got)-want) > 1e-5 {
					t.Errorf("owner frame energy after hit %d = %v, want %v", i, got, want)
				}
			}
			if v := z.a.m.combat.Vitals(bubbles[0].ID); v == nil || v.Total() != 194 {
				t.Fatalf("barrier health after three 2-damage hits: %+v", v)
			}
		})
	}
}

// play drives Zarya by in for seconds, and every other body of the scene with no input (a body's statescript runs on its
// own commands).
func (z *zaryaScene) play(seconds float64, in input) {
	z.t.Helper()
	actors := []actor{{z.zarya, steady(in)}}
	for _, p := range z.order[1:] {
		actors = append(actors, actor{p, steady(input{})})
	}
	z.drive(seconds, actors...)
}

// blastAt is a blast of the foe's of the given amount at a body's middle.
func (z *zaryaScene) blastAt(p *Player, amount float64) {
	f := p.mover.Position
	z.a.m.combat.Explode(z.foe, [3]float64{f[0], f[1] + 1, f[2]}, func(float64) float64 { return amount }, 3)
}

// Her Projected Barrier (E) goes on the ally she aims at: its search (0x025C n18) is a cone round her aim that admits
// allies only (m_acceptRelativeBitmask 1, a filter with no kinds of its own), and the barrier takes the hits off the ally as her own
// does off her, charging her. That pull request found the cone empty (#9595 written by nothing) and the enemy aimed at
// taken for an ally.
func TestZaryasProjectedBarrierGoesOnTheAllySheAimsAt(t *testing.T) {
	t.Parallel()
	z := newZaryaScene(t, true, [3]float64{0, 0, 7})
	z.play(0.7, input{buttons: zBtnE})
	bubbles := z.madeOf(zProjectedBarrier)
	if len(bubbles) != 1 {
		t.Fatalf("after E aimed at the ally there are %d projected bubbles", len(bubbles))
	}
	health := healthOf(z.scene, z.other)
	z.blastAt(z.other, 50)
	z.play(0.1, input{})
	if got := healthOf(z.scene, z.other); got != health {
		t.Fatalf("behind her bubble the ally went from %.1f to %.1f", health, got)
	}
	if v := z.a.m.combat.Vitals(bubbles[0].ID); v == nil || v.Total() != 150 {
		t.Fatalf("the bubble's pools after a 50 hit: %+v", v)
	}
	if energy := zaryaEnergy(z.zarya); energy != 10 {
		t.Fatalf("her energy after the ally's bubble took 50 is %v, want 10", energy)
	}
}

func TestZaryaBarriersChargeFromJunkratGrenades(t *testing.T) {
	t.Parallel()
	for _, shot := range []struct {
		name      string
		projected bool
		splash    bool
		friendly  bool
		offset    float64
	}{
		{name: "particle direct"},
		{name: "particle edge", offset: 0.95},
		{name: "particle splash", splash: true, offset: 1.65},
		{name: "projected direct", projected: true},
		{name: "projected edge", projected: true, offset: 0.95},
		{name: "projected splash", projected: true, splash: true, offset: 1.65},
		{name: "friendly splash", projected: true, splash: true, friendly: true, offset: 1.65},
	} {
		t.Run(shot.name, func(t *testing.T) {
			sizes := [2]int{3, 1}
			anchorTeam, junkratTeam := 0, 1
			if shot.friendly {
				anchorTeam, junkratTeam = 1, 0
			}
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice(sizes)) },
				sceneHero{"Zarya", guidname.HeroZarya, 0}, sceneHero{"Ally", tankHero, 0},
				sceneHero{"Splash anchor", tankHero, anchorTeam}, sceneHero{"Junkrat", heroNamed(t, "Junkrat"), junkratTeam})
			zarya, ally, anchor, junkrat := s.order[0], s.order[1], s.order[2], s.order[3]
			s.placeFrom(zarya, zarya, [3]float64{0, 0, 30})
			s.placeFrom(ally, zarya, [3]float64{0, 0, 7})
			target, buttons, definition := zarya, btnShift, zParticleBarrier
			if shot.projected {
				target, buttons, definition = ally, zBtnE, zProjectedBarrier
			}
			s.placeFrom(junkrat, target, [3]float64{shot.offset, 0, 6})
			s.placeFrom(anchor, target, [3]float64{1.65, 0, -0.5})
			s.drive(0.5, actor{junkrat, steady(input{yaw: 32768})})
			s.drive(0.35, actor{zarya, steady(input{buttons: buttons})}, actor{junkrat, steady(input{yaw: 32768})})
			bubbles := s.madeOf(definition)
			if len(bubbles) != 1 {
				t.Fatalf("got %d barriers, want one", len(bubbles))
			}
			before := healthOf(s, target)
			anchorBefore := healthOf(s, anchor)
			s.drive(0.05, actor{zarya, steady(input{})}, actor{junkrat, steady(input{buttons: btnPrimary, yaw: 32768})})
			s.drive(0.45, actor{zarya, steady(input{})}, actor{junkrat, steady(input{yaw: 32768})})
			if shot.splash && healthOf(s, anchor) >= anchorBefore {
				t.Fatal("the grenade missed the splash anchor")
			}
			if got := healthOf(s, target); got != before {
				t.Errorf("protected target health = %v, want %v", got, before)
			}
			v := s.a.m.combat.Vitals(bubbles[0].ID)
			if shot.friendly {
				if v == nil || v.Total() != 200 || zaryaEnergy(zarya) != 0 {
					t.Errorf("friendly splash changed barrier health %+v or energy %v", v, zaryaEnergy(zarya))
				}
				return
			}
			if v == nil || v.Total() >= 200 {
				t.Fatalf("the grenade took no barrier health: %+v, energy = %v", v, zaryaEnergy(zarya))
			}
			absorbed := 200 - v.Total()
			if shot.splash && absorbed > 80 || !shot.splash && absorbed != 120 {
				t.Errorf("the barrier absorbed %v damage", absorbed)
			}
			if energy := zaryaEnergy(zarya); math.Abs(energy-absorbed*0.2) > 1e-4 {
				t.Errorf("absorbed %v damage and gained %v energy, want %v", absorbed, energy, absorbed*0.2)
			}
		})
	}
}

// Her Projected Barrier aimed at an enemy goes on no one.
func TestZaryasProjectedBarrierSkipsTheEnemySheAimsAt(t *testing.T) {
	t.Parallel()
	z := newZaryaScene(t, false, [3]float64{0, 0, 7})
	z.play(0.7, input{buttons: zBtnE})
	if n := len(z.madeOf(zProjectedBarrier)); n != 0 {
		t.Fatalf("after E aimed at an enemy there are %d projected bubbles", n)
	}
}

// Her Particle Cannon's beam (0x0241: its ModifyHealth st10 under the ray st43) hurts the first enemy along her aim for as
// long as she holds it, 75 a second with no energy; aimed away it hurts nothing. That pull request found the beam dealt
// nothing on the server (the ModifyHealth state is the engine's, and the ray was not run) and hand-coded a table entry.
func TestZaryasBeamHurtsWhatSheAimsAt(t *testing.T) {
	t.Parallel()
	z := newZaryaScene(t, false, [3]float64{0, 0, 7})
	before := healthOf(z.scene, z.other)
	z.play(1, input{buttons: btnPrimary, held: true, yaw: 20000})
	if after := healthOf(z.scene, z.other); after != before {
		t.Fatalf("aimed away for a second the enemy went from %.1f to %.1f", before, after)
	}
	z.play(1, input{buttons: btnPrimary, held: true})
	lost := before - healthOf(z.scene, z.other)
	t.Logf("the beam took %.1f in a second", lost)
	if lost < 50 || lost > 100 {
		t.Fatalf("a second of the beam on the enemy took %.1f of its %.1f", lost, before)
	}
}

// selfBlastScene is Zarya looking at her feet on the flat floor.
func selfBlastScene(t *testing.T) *zaryaScene {
	t.Helper()
	return newZaryaScene(t, false, [3]float64{0, 0, 40})
}

// Her Particle Cannon's grenade (0x0241 n41) hurts her when it bursts at her feet: the explosion's own share (m_selfModifyHealthScalar,
// 0.5) is what its shooter takes, up to half its 47. That pull request's fix for Soldier's Helix Rocket is the same share.
func TestZaryasGrenadeHurtsHer(t *testing.T) {
	t.Parallel()
	z := selfBlastScene(t)
	health, lowest := healthOf(z.scene, z.zarya), healthOf(z.scene, z.zarya)
	z.a.onTick = func() { lowest = min(lowest, healthOf(z.scene, z.zarya)) }
	z.play(1, input{buttons: btnSecondary, pitch: 15000})
	lost := health - lowest
	if lost <= 0 || lost > 47*0.5+1 {
		t.Fatalf("her grenade at her feet took %.1f of her %.1f, want up to half its 47", lost, health)
	}
}

// Behind her own bubble her grenade at her feet hurts the bubble, not her, and gives her no energy: the bubble's graph
// tells her of a hit (0x0256 n10, 0x146) only when its attacker is not her (n22: #392 != #6617).
func TestZaryasGrenadeOnHerBubbleGivesNoCharge(t *testing.T) {
	t.Parallel()
	z := selfBlastScene(t)
	z.play(0.4, input{buttons: btnShift})
	bubbles := z.madeOf(zParticleBarrier)
	if len(bubbles) != 1 {
		t.Fatal("no bubble")
	}
	health := healthOf(z.scene, z.zarya)
	z.play(1, input{buttons: btnSecondary, pitch: 15000})
	if got := healthOf(z.scene, z.zarya); got != health {
		t.Fatalf("behind her bubble her grenade took her from %.1f to %.1f", health, got)
	}
	if v := z.a.m.combat.Vitals(bubbles[0].ID); v == nil || v.Total() >= 200 {
		t.Fatalf("her bubble's pools after her grenade: %+v", v)
	}
	if energy := zaryaEnergy(z.zarya); energy != 0 {
		t.Fatalf("her energy after her bubble took her own grenade is %v, want 0", energy)
	}
}

// surgeScene is Zarya with her ultimate full and an enemy 7 m in front of her aim, another 4 m to its side.
func surgeScene(t *testing.T) *zaryaScene {
	t.Helper()
	z := newZaryaScene(t, false, [3]float64{0, 0, 7})
	z.zarya.bodyScript.SetUltCharge(z.zarya.bodyScript.UltCost())
	z.play(0.2, input{})
	return z
}

// The Graviton Surge's projectile falls by its motion (0x25F st0, #7389 m/s^2) and leaves the surge (0x03E2) where it comes
// down, which pulls the enemies within its 6 m toward it for 4 s (the status 0x04A0...A3, whose graph 0x261 adds a velocity
// toward a point 1.5 m from the surge). That pull request's server flew the projectile as a rocket and made nothing.
func TestZaryasGravitonSurgePullsAnEnemyPlayer(t *testing.T) {
	t.Parallel()
	z := surgeScene(t)
	z.play(0.5, input{buttons: zBtnUltimate, pitch: 500})
	surges := z.madeOf(guidname.EntityGravitonSurge)
	if len(surges) != 1 {
		t.Fatalf("half a second after the ultimate there are %d surges, want 1", len(surges))
	}
	centre := surges[0].Position
	at := [3]float64{centre.X, centre.Y, centre.Z}
	// the enemy stands 4 m to the side of where it came down, on the floor, in reach of the pull
	z.other.mover.Relocate([3]float64{at[0] + 4, z.other.Feet()[1], at[2]})
	start := distance3(at, z.other.Feet())
	z.play(1.5, input{})
	if d := distance3(at, z.other.Feet()); d > start-1.5 {
		t.Fatalf("1.5 s into the surge the enemy is %.2f m from it (%.2f before)", d, start)
	}
	z.play(3.5, input{})
	if n := len(z.madeOf(guidname.EntityGravitonSurge)); n != 0 {
		t.Fatalf("5 s after the ultimate %d surges are still there", n)
	}
}

// Her Graviton Surge hurts what it holds: its pull's graph on each body it reaches (0x0261, an aura) has a ModifyHealth (st1)
// of 5 that repeats each second (m_loopModification, m_overTimeSeconds). That pull request found it dealt nothing on the server and gave her
// fight table an entry for it, dealing the 5 in whole hits a second apart; here a repeating ModifyHealth is a rate spread over
// the updates (nodes.modifyHealthState), so the enemy loses 5 for each second the pull holds it, a little under 4 s.
func TestZaryasGravitonSurgeHurtsWhatItHolds(t *testing.T) {
	t.Parallel()
	z := surgeScene(t)
	z.play(0.5, input{buttons: zBtnUltimate, pitch: 500})
	surges := z.madeOf(guidname.EntityGravitonSurge)
	if len(surges) != 1 {
		t.Fatal("no surge")
	}
	centre := surges[0].Position
	z.other.mover.Relocate([3]float64{centre.X + 4, z.other.Feet()[1], centre.Z})
	before := healthOf(z.scene, z.other)
	z.play(4.5, input{})
	lost := before - healthOf(z.scene, z.other)
	if lost < 15 || lost > 20 {
		t.Fatalf("over the surge the enemy it held lost %.1f, want 5 for each of the 3.5 to 4 s it was held", lost)
	}
}

// botSurgeScene is Zarya on the Practice Range 7 m in front of a red shooter bot, aimed at it, her ultimate full, with a
// second red shooter 4 m beyond the first.
type botSurgeScene struct {
	a             *bench
	zarya         *Player
	struck, other *bots.Bot
	frame         uint32
}

func newBotSurgeScene(t *testing.T) *botSurgeScene {
	t.Helper()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	s := &botSurgeScene{a: a, zarya: a.join(1, "Zarya", 0)}
	a.spawn(s.zarya)
	a.pick(s.zarya, guidname.HeroZarya)
	a.run(1)
	for _, b := range a.m.bots {
		if !b.Shooter() || b.Team != 1 || b.Dead {
			continue
		}
		if s.struck == nil {
			s.struck = b
		} else if s.other == nil {
			s.other = b
		}
	}
	if s.struck == nil || s.other == nil {
		t.Fatal("the Practice Range has no two red shooters")
	}
	at := s.struck.Position
	s.other.Position = [3]float64{at[0], at[1], at[2] + 4}
	s.zarya.mover.Relocate([3]float64{at[0], at[1], at[2] - 7})
	a.run(0.3)
	s.zarya.bodyScript.SetUltCharge(s.zarya.bodyScript.UltCost())
	s.frame = uint32(a.tick) // the command frames are in the tick's domain, as a client's are
	return s
}

// play sends ticks commands of Zarya's aimed along +z, a little down (the surge falls), the buttons on the first.
func (s *botSurgeScene) play(buttons, ticks int) {
	for i := 0; i < ticks; i++ {
		s.frame++
		s.zarya.TakeCommands([]commands.Command{{Frame: s.frame, Buttons: buttons, Pitch: 500, Subframe: commands.NoSubframe}})
		s.a.run(0.016)
		buttons = 0
	}
}

// The Graviton Surge pulls the training bots within its 6 m toward it for its 4 s and then goes, the bots it lifted coming
// back down to their floor. That pull request moved a bot by the status's movement mod (bots.Pull, bots.Settle), where a bot
// stood still; here the bot's own statescript carries the status like a hero's.
func TestZaryasGravitonSurgePullsTheBotsAroundIt(t *testing.T) {
	t.Parallel()
	s := newBotSurgeScene(t)
	before := s.other.Position
	s.play(zBtnUltimate, 30)
	surges := (&scene{a: s.a}).madeOf(guidname.EntityGravitonSurge)
	if len(surges) != 1 {
		t.Fatalf("half a second after the ultimate there are %d surges, want 1", len(surges))
	}
	centre := surges[0].Position
	at := [3]float64{centre.X, centre.Y, centre.Z}
	if d := distance3(at, s.struck.Position); d > 2 {
		t.Fatalf("the surge came down %.2f m from the bot it struck", d)
	}
	start := distance3(at, before)
	s.play(0, 90)
	if d := distance3(at, s.other.Position); d > start-1.5 {
		t.Fatalf("1.5 s into the surge the bot %.2f m from the centre is %.2f m from it now", start, d)
	}
	s.play(0, 200)
	if n := len((&scene{a: s.a}).madeOf(guidname.EntityGravitonSurge)); n != 0 {
		t.Fatalf("5 s after the ultimate %d surges are still there", n)
	}
	for _, b := range []*bots.Bot{s.struck, s.other} {
		if b.Position[1] != before[1] {
			t.Fatalf("the surge over, the bot %08X stands at %.3f, its floor is %.3f", b.Entity, b.Position[1], before[1])
		}
	}
}

// viewedZarya is Zarya (and an ally 7 m in front of her aim, when asked) whose client the bench's outbox says what it was sent
// (viewOf): the view is made before the spawn, so that it has the body's create, and the client acknowledges every update.
func viewedZarya(t *testing.T, ally bool) (z, friend *Player, v *clientview.Client, drive func(seconds float64, in *input)) {
	t.Helper()
	game := practice([2]int{2, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	z = s.a.join(1, "Zarya", 0)
	s.order = append(s.order, z)
	if ally {
		friend = s.a.join(2, "Friend", 0)
		s.order = append(s.order, friend)
	}
	v = viewOf(t, s.a, z)
	for _, p := range s.order {
		s.a.spawn(p)
	}
	s.a.pick(z, guidname.HeroZarya)
	if ally {
		s.a.pick(friend, tankHero)
	}
	drive = ackedDrive(s, z)
	drive(1, nil)
	if ally {
		s.placeFrom(z, z, [3]float64{0, 0, 30})
		s.placeFrom(friend, z, [3]float64{0, 0, 7})
	}
	return z, friend, v, drive
}

// Her own frames carry her health #253: her energy readout (0x0242 n74) is under the client-only switch n73 on #253 > 0, which
// the server does not run, and with the owner's health taken for a variable the client derives no frame carried it, so her client
// drew no readout (found in a run of that pull request, which had her spec switch it on).
func TestZaryasFramesCarryHerHealth(t *testing.T) {
	t.Parallel()
	z, _, v, drive := viewedZarya(t, false)
	drive(0.5, nil)
	if got, ok := v.Var(z.body, 0, 253).(float64); !ok || got <= 0 {
		t.Fatalf("her client has her health #253 = %v", v.Var(z.body, 0, 253))
	}
}

// Her own client gets her Projected Barrier's target (0x025C #536), which its casting beam goes to: her body's 0x0B8B keeps a
// #536 of its own to the server, and with the body's shared server-only list no frame carried it, so her client drew the beam
// off in another direction.
func TestZaryasClientGetsHerBarriersTarget(t *testing.T) {
	t.Parallel()
	z, friend, v, drive := viewedZarya(t, true)
	// Her command frames run 26 behind the bench's ticks here (frame 1200 at tick 1226), and her search finds the others where
	// her client drew them for the command (Match.searchView): the ally's placement must be that far behind her first.
	drive(0.6, nil)
	drive(0.016, &input{buttons: zBtnE})
	drive(0.3, nil)
	got, ok := v.Var(z.body, 0x25C, 536).(expr.Entity)
	if !ok || got.ID != friend.body {
		t.Fatalf("her client's barrier target #536 is %v, want the ally %08X", v.Var(z.body, 0x25C, 536), friend.body)
	}
}

// That pull request's fix for Soldier: 76 not taking damage from his Helix Rocket: an explosion's own share (m_selfModifyHealthScalar, 0.5 on
// his) is what its shooter's body takes of it where the explosion reaches the shooter (m_modifyHealthSelf, 1 on his). Shot at the floor
// 2 m ahead of him, the burst takes the share of the ring's scalar there, which his health then wins back.
func TestSoldiersHelixRocketHurtsHimToo(t *testing.T) {
	t.Parallel()
	const soldier uint64 = guidname.HeroSoldier76
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 0})) }, sceneHero{"Soldier", soldier, 0})
	p := s.order[0]
	outOfSpawnRoom(p) // a body in its own spawn room takes no damage, its own included (s34)
	health, lowest := healthOf(s, p), healthOf(s, p)
	s.a.onTick = func() { lowest = min(lowest, healthOf(s, p)) }
	s.drive(1, actor{p, steady(input{buttons: btnSecondary, pitch: 6000})})
	if lost := health - lowest; lost < 20 || lost > 40 {
		t.Fatalf("his Helix Rocket 2 m from his feet took %.1f of his %.1f, want up to half the ring's 80", lost, health)
	}
}

// That pull request's other change to the made entities: a ModifyHealth state whose package is damage (a quick melee's, a
// barrier's own) deals it to a made entity's pools. Sombra's EMP (0x0B32 pos 3, 10000 of it) breaks Winston's barrier, and the
// hack on it goes with it.
func TestSombrasEMPBreaksWinstonsBarrier(t *testing.T) {
	t.Parallel()
	const (
		winston uint64 = guidname.HeroWinston
		sombra  uint64 = guidname.HeroSombra
	)
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Sombra", sombra, 0}, sceneHero{"Winston", winston, 1})
	so, w := s.order[0], s.order[1]
	s.placeFrom(so, so, [3]float64{0, 0, 30})
	s.placeFrom(w, so, [3]float64{0, 0, 8})
	so.bodyScript.SetUltCharge(so.bodyScript.UltCost())
	s.drive(0.5, actor{so, steady(input{})}, actor{w, steady(input{buttons: zBtnE})})
	if len(bodiesMade(s.a.m)) == 0 {
		t.Fatal("Winston's barrier was not made")
	}
	s.drive(0.5, actor{so, steady(input{buttons: zBtnUltimate})}, actor{w, steady(input{})})
	s.drive(2, actor{so, steady(input{})}, actor{w, steady(input{})})
	if n := len(bodiesMade(s.a.m)); n != 0 {
		t.Fatalf("after the EMP %d made entities of the heroes still stand", n)
	}
}
