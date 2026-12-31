// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

// pocketScene is a player outside the spawn room with a bodyguard of the hero 3 m off, and a foe that stands 9 m ahead.
func pocketScene(t *testing.T, hero string) (s *scene, p, guard, foe *Player) {
	t.Helper()
	return pocketSceneOf(t, heroGUID(t, testDeps(t), hero), quiet{})
}

func pocketSceneOf(t *testing.T, hero uint64, log logx.Logger) (s *scene, p, guard, foe *Player) {
	t.Helper()
	library := floorLibrary(t, practice([2]int{1, 1}))
	s = newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision, d.Log = library, log }, sceneHero{"Alpha", strikeHero, 0})
	p = s.order[0]
	guard = spawnBotOf(t, s, p, hero, gamehost.BotOptions{Pocket: true})
	foe = spawnBotOf(t, s, p, heroGUID(t, testDeps(t), "Roadhog"), gamehost.BotOptions{Passive: true})
	s.drive(1, actor{p, steady(input{})})
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	s.placeFrom(guard, p, [3]float64{-3, 0, 0})
	s.placeFrom(foe, p, [3]float64{0, 0, 9})
	return s, p, guard, foe
}

// Catches: a support bodyguard that fights on while its charge is hurt, or heals another ally who is worse off first.
func TestASupportBodyguardHealsItsChargeFirst(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Mercy", "Ana", "Moira", "Baptiste", "Zenyatta", "Lúcio", "Brigitte"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s, p, guard, _ := pocketScene(t, hero)
			m := s.a.m
			other := spawnBotOf(t, s, p, chargeHero, gamehost.BotOptions{Team: gamehost.BotSelf, Passive: true})
			s.placeFrom(other, p, [3]float64{4, 0, 0})
			s.drive(1, actor{p, steady(input{})})
			m.combat.VitalsOf(p).Damage(60)
			m.combat.VitalsOf(other).Damage(300)
			hurt, worse := m.combat.VitalsOf(p).Total(), m.combat.VitalsOf(other).Total()
			full := 0.0
			for i := 0; i < 10*62 && full == 0; i++ {
				s.drive(0.016, actor{p, steady(input{})})
				if v := m.combat.VitalsOf(p); v.Total() >= chargeHealBelow*v.MostTotal() {
					full = float64(i) * 0.016
				}
			}
			t.Logf("POCKET %-10s charge %.0f -> %.0f, full after %.1f s; the other ally %.0f -> %.0f; %.1f m off", hero, hurt,
				m.combat.VitalsOf(p).Total(), full, worse, m.combat.VitalsOf(other).Total(), flat(guard.mover.Position, p.mover.Position))
			if full == 0 {
				t.Errorf("the bodyguard did not heal its charge fully in 10 s")
			}
		})
	}
}

// Catches: a Mercy bodyguard that leaves her unhurt charge without the damage boost, or that boosts on while they are hurt.
func TestAMercyBodyguardBoostsHerUnhurtCharge(t *testing.T) {
	t.Parallel()
	s, p, _, _ := pocketScene(t, "Mercy")
	m := s.a.m
	boost := func() float64 { return hk20Factors(p)[0] }
	s.drive(3, actor{p, steady(input{})})
	if got := boost(); math.Abs(got-1.3) > 1e-6 {
		t.Fatalf("the unhurt charge deals x%.2f, want x1.30", got)
	}
	on := 0
	for range 5 * 62 {
		s.drive(0.016, actor{p, steady(input{})})
		if boost() > 1 {
			on++
		}
	}
	m.combat.VitalsOf(p).Damage(100)
	healed := 0.0
	for i := 0; i < 8*62 && healed == 0; i++ {
		s.drive(0.016, actor{p, steady(input{})})
		if v := m.combat.VitalsOf(p); v.Total() >= chargeHealBelow*v.MostTotal() {
			healed = float64(i+1) * 0.016
		}
	}
	s.drive(1.5, actor{p, steady(input{})})
	t.Logf("POCKET Mercy boosted for %d%% of 5 s, healed 100 in %.1f s, then deals x%.2f", 100*on/(5*62), healed, boost())
	if on < 5*62*8/10 {
		t.Errorf("the boost was on for %d of %d ticks", on, 5*62)
	}
	if healed == 0 {
		t.Error("the hurt charge was not healed in 8 s")
	}
	if got := boost(); math.Abs(got-1.3) > 1e-6 {
		t.Errorf("healed, the charge deals x%.2f, want x1.30 again", got)
	}
}

// Catches: a bodyguard that does not fight, or that stays at a fight when its charge goes.
func TestABodyguardFightsAndComesAlong(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Soldier: 76", "Reinhardt", "Ana"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s, p, guard, foe := pocketScene(t, hero)
			m := s.a.m
			before := m.combat.VitalsOf(foe).Total()
			s.drive(6, actor{p, steady(input{})})
			took := before - m.combat.VitalsOf(foe).Total()
			if m.combat.IsDead(foe) {
				took = before
			}
			near := flat(guard.mover.Position, p.mover.Position)
			s.placeFrom(p, p, [3]float64{0, 0, -30})
			gone := flat(guard.mover.Position, p.mover.Position)
			back := 0.0
			for i := 0; i < 12*62 && back == 0; i++ {
				s.drive(0.016, actor{p, steady(input{})})
				time.Sleep(time.Millisecond) // the way is searched off the tick
				if flat(guard.mover.Position, p.mover.Position) <= followArrive+0.5 {
					back = float64(i) * 0.016
				}
			}
			t.Logf("POCKET %-12s hurt the foe by %.0f in 6 s, %.1f m from its charge; left %.0f m behind it was back after %.1f s", hero, took, near, gone, back)
			if took <= 0 {
				t.Error("the bodyguard did not hurt the foe 9 m ahead")
			}
			if near > chargeLeash+closeTo+1 {
				t.Errorf("the bodyguard fought %.1f m from its charge", near)
			}
			if back == 0 {
				t.Errorf("the bodyguard is still %.1f m from its charge after 12 s", flat(guard.mover.Position, p.mover.Position))
			}
		})
	}
}

// Catches: an NPC bodyguard that never fires, ends itself by its own AI graphs, or stays behind; the bombs blow up at the foe and
// come back.
func TestAnNPCBodyguardFightsAndComesAlong(t *testing.T) {
	t.Parallel()
	for _, h := range testDeps(t).Spawnable.All() {
		if !h.NPC || h.NoMover {
			continue
		}
		t.Run(fmt.Sprintf("%03X_%s", h.GUID&0xFFF, h.Name), func(t *testing.T) {
			t.Parallel()
			s, p, guard, foe := pocketSceneOf(t, h.GUID, quiet{})
			m := s.a.m
			bomb := heroAttacks[h.Name] == attackTouch && h.Name != "Assassin"
			last, took, body := m.combat.VitalsOf(foe).Total(), 0.0, guard.body
			for i := 0; i < 8*62; i++ {
				s.drive(0.016, actor{p, steady(input{})})
				now := m.combat.VitalsOf(foe).Total()
				took, last = took+max(0, last-now), now
			}
			if !bomb && guard.body != body {
				t.Error("the bodyguard ended itself")
			}
			s.placeFrom(p, p, [3]float64{0, 0, -30})
			back := 0.0
			for i := 0; i < 20*62 && back == 0; i++ {
				s.drive(0.016, actor{p, steady(input{})})
				time.Sleep(time.Millisecond)
				if !m.combat.IsDead(guard) && flat(guard.mover.Position, p.mover.Position) <= chargeLeash { // a unit stands where it may fight
					back = float64(i+1) * 0.016
				}
			}
			t.Logf("POCKET %-13s hurt the foe by %.0f in 8 s; back after %.1f s", h.Name, took, back)
			armed := h.GUID != guidname.HeroTrainingBot16F && h.GUID != guidname.HeroTrainingBot170 // the tutorial's robots have no gun (DATA)
			if took > 0 != armed {
				t.Errorf("the bodyguard has a gun: %v, and hurt the foe 9 m ahead by %.0f", armed, took)
			}
			if back == 0 {
				t.Errorf("the bodyguard is still %.1f m from its charge after 20 s", flat(guard.mover.Position, p.mover.Position))
			}
		})
	}
}

// Catches: a bodyguard that cannot move, or one put on the other team.
func TestABodyguardIsAnAllyThatCanMove(t *testing.T) {
	t.Parallel()
	s, p := botScene(t, strikeHero)
	for _, h := range testDeps(t).Spawnable.All() {
		if !h.NoMover {
			continue
		}
		if _, err := s.a.m.SpawnBot(p, h.GUID, gamehost.BotOptions{Pocket: true}); !errors.Is(err, gamehost.ErrUnknownHero) {
			t.Errorf("%s as a bodyguard: %v, want ErrUnknownHero", h.Name, err)
		}
	}
	if b := spawnBotOf(t, s, p, chargeHero, gamehost.BotOptions{Pocket: true, Team: gamehost.BotEnemy}); b.team != p.team {
		t.Errorf("the bodyguard is on team %d, its charge on %d", b.team, p.team)
	}
}

// Catches: a Heavy Assault bodyguard whose gun, which fires 10 s once begun, sprays where he walks when he has lost his foe.
func TestAHeavyAssaultBodyguardsBurstStaysWhereHeSawHisFoe(t *testing.T) {
	t.Parallel()
	s, p, guard, foe := pocketSceneOf(t, guidname.HeroHeavyAssault, quiet{})
	for i := 0; i < 3*62; i++ {
		s.drive(0.016, actor{p, steady(input{})})
	}
	if !firesNow(guard.bodyScript.Comp) {
		t.Fatal("the bodyguard does not fire at the foe ahead")
	}
	last := foe.mover.Position
	for _, x := range slices.Clone(s.a.m.players) { // a foe left to see would end the burst with a reload
		if x.team == foe.team {
			s.a.m.Leave(x, "test")
		}
	}
	fired, off, from := 0, 0, guard.mover.Position
	for i := 0; i < 6*62; i++ {
		s.drive(0.016, actor{p, steady(input{side: 127})}) // the charge walks off
		if !firesNow(guard.bodyScript.Comp) {
			continue
		}
		fired++
		at := guard.mover.Position
		yaw, _ := wayAngles(at, last)
		if math.Abs(math.Remainder(yaw-float64(guard.mover.Yaw)*2*math.Pi/65536, 2*math.Pi)) > deg(6) {
			off++
		}
	}
	walked := flat(from, guard.mover.Position)
	t.Logf("POCKET Heavy Assault fired %d ticks with no foe, %d of them away from where the foe was; walked %.1f m", fired, off, walked)
	if walked < 5 {
		t.Errorf("he walked %.1f m after his charge", walked)
	}
	if fired < 62 || off > 0 {
		t.Errorf("%d of %d ticks of fire went elsewhere", off, fired)
	}
}

// Catches: a Heavy Assault bot whose gun is not told his target (0x114F n58, n63 STUConfigVarGetAITarget): he then never ends a
// burst with a reload for a new foe. His AI keeps one foe for 5 to 7 s (0x1251 n42), then takes another. And one a player made who does
// so: his owner wants him to reload when his burst is over, not in the middle of a fight.
func TestAHeavyAssaultReloadsBetweenHisFoesButNotForAPlayer(t *testing.T) {
	t.Parallel()
	for _, owned := range []bool{false, true} {
		t.Run(map[bool]string{false: "the match's", true: "a player's"}[owned], func(t *testing.T) {
			t.Parallel()
			foesInTurn(t, owned)
		})
	}
}

func foesInTurn(t *testing.T, owned bool) {
	s, p, guard, foe := pocketSceneOf(t, guidname.HeroHeavyAssault, quiet{})
	guard.bot.pocket = false
	if !owned {
		guard.bot.owner = nil
	}
	second := spawnBotOf(t, s, p, heroGUID(t, testDeps(t), "Ana"), gamehost.BotOptions{Passive: true})
	const reloads = 51 // the gun's reload, 0x114F n66
	target, since, switches := uint32(0), 0, 0
	for i := 0; i < 18*62; i++ {
		second.mover.Relocate([3]float64{p.mover.Position[0] + 12, p.mover.Position[1], p.mover.Position[2] + 10})
		for _, f := range []*Player{foe, second} {
			s.a.m.combat.VitalsOf(f).Heal(1000)
		}
		s.drive(0.016, actor{p, steady(input{})})
		if guard.bot.brain == nil || guard.bot.brain.target == target {
			continue
		}
		if target != 0 {
			held := float64(i-since) * 0.016
			fired := firesNow(guard.bodyScript.Comp)
			s.drive(0.1, actor{p, steady(input{})})
			gun := guard.bodyScript.Comp.Running(0x114F)
			v := gun.FindVar(expr.InstanceScope, reloads, false)
			reloading := v != nil && expr.Truthy(v.Value())
			switch now := firesNow(guard.bodyScript.Comp); {
			case !owned && (!reloading || now):
				t.Errorf("after %.1f s on a foe he took another and did not reload", held)
			case owned && fired && !now:
				t.Errorf("after %.1f s on a foe he took another and stopped his burst", held)
			}
			if held < 4 {
				t.Errorf("he kept a foe for %.1f s, want 5 to 7", held)
			}
			switches++
		}
		target, since = guard.bot.brain.target, i
	}
	if switches == 0 {
		t.Errorf("he never took his other foe in 18 s: target %X, foes %X and %X", target, foe.body, second.body)
	}
}

// Catches: a player's Heavy Assault bot that begins its next burst with no reload (live 2026-12-30), or whose burst a new foe cuts
// short.
func TestAPlayersHeavyAssaultReloadsAfterEachBurst(t *testing.T) {
	t.Parallel()
	for _, pocket := range []bool{true, false} {
		t.Run(map[bool]string{true: "pocket", false: "bot"}[pocket], func(t *testing.T) {
			t.Parallel()
			s, p, guard, foe := pocketSceneOf(t, guidname.HeroHeavyAssault, quiet{})
			guard.bot.pocket = pocket
			second := spawnBotOf(t, s, p, heroGUID(t, testDeps(t), "Ana"), gamehost.BotOptions{Passive: true})
			const volley, reload = 48, 15 // 0x114F: the burst's 10 s, the reload's animation
			bursts, firing, reloading, foes := 0, 0, 0, map[uint32]bool{}
			for i := 0; i < 32*62 && bursts < 3; i++ {
				second.mover.Relocate([3]float64{p.mover.Position[0] + 6, p.mover.Position[1], p.mover.Position[2] + 10})
				for _, f := range []*Player{foe, second} {
					s.a.m.combat.VitalsOf(f).Heal(1000)
				}
				s.drive(0.016, actor{p, steady(input{})})
				gun := guard.bodyScript.Comp.Running(0x114F)
				if nodeOn(gun, volley) {
					if firing == 0 {
						if bursts++; bursts > 1 && float64(reloading)*0.016 < 1.9 {
							t.Errorf("burst %d began after %.2f s of reload, want the gun's 2 s", bursts, float64(reloading)*0.016)
						}
					}
					firing++
					foes[guard.bot.brain.target], reloading = true, 0
					continue
				}
				if held := float64(firing) * 0.016; firing > 0 && held < 9.9 {
					t.Errorf("burst %d ended after %.2f s, want 10", bursts, held)
				}
				firing = 0
				if nodeOn(gun, reload) {
					reloading++
				}
			}
			if bursts < 3 || len(foes) < 2 {
				t.Errorf("%d bursts at %d foes, want 3 at 2", bursts, len(foes))
			}
		})
	}
}

// Catches: a bodyguard in a story mission that is one of the mission's own heroes, not the one asked for.
func TestABodyguardInAMissionIsWhoWasAskedFor(t *testing.T) {
	a, p := uprisingReinhardt(t)
	for _, hero := range []string{"Ana", "Genji", "Sigma", "Mercy"} {
		if _, err := a.m.SpawnBot(p, heroGUID(t, testDeps(t), hero), gamehost.BotOptions{Pocket: true}); err != nil {
			t.Fatalf("%s: %v", hero, err)
		}
		a.run(1.5)
		bots := a.m.heroBots()
		if b := bots[len(bots)-1]; b.hero.Name != hero || !b.hasBody || b.team != p.team {
			t.Errorf("asked for %s, got %s (body %v, team %d)", hero, b.hero.Name, b.hasBody, b.team)
		}
	}
	a.m.combat.VitalsOf(p).Damage(150)
	hurt := a.m.combat.VitalsOf(p).Total()
	a.run(6)
	if now := a.m.combat.VitalsOf(p).Total(); now <= hurt {
		t.Errorf("the bodyguards did not heal their charge: %.0f, then %.0f", hurt, now)
	}
}

// Catches: a unit bodyguard whose clients get no aim points: its tracers then fly the way it faced when it was made, at its owner
// (live 2026-12-29, the Heavy Assault).
func TestAUnitBodyguardsClientsAreToldWhereItsGunAims(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Heavy Assault", "Trooper", "Nulltrooper", "Sniper"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var hero uint64
			for _, h := range testDeps(t).Spawnable.All() {
				if h.Name == name {
					hero = h.GUID
				}
			}
			s, p, guard, foe := pocketSceneOf(t, hero, quiet{})
			for _, ahead := range []float64{9, -9} { // the foe ahead, then behind
				foe.mover.Relocate([3]float64{p.mover.Position[0], p.mover.Position[1], p.mover.Position[2] + ahead})
				s.drive(4, actor{p, steady(input{})})
				aim := guard.movement().Aim
				if aim.Count == 0 {
					t.Fatal("its clients get no aim points")
				}
				at, to := guard.mover.Position, foe.mover.Position
				want := math.Atan2(to[0]-at[0], to[2]-at[2])
				got := math.Atan2(aim.Points[0][0], aim.Points[0][2])
				if off := math.Abs(math.Remainder(got-want, 2*math.Pi)); off > deg(25) { // the gun is beside the eye, which shows close up
					t.Errorf("with the foe at %+.0f m its clients aim it %.0f degrees off", ahead, off*180/math.Pi)
				}
			}
		})
	}
}

// Catches: a B.O.B. bodyguard whose client draws him in the air: his set poses him in his fall wherever 0x1537 n64 and n65 do not give
// it the category 0x28:21D (live 2026-12-29); and one who charges, or stands for good, as Ashe's does.
func TestABobBodyguardFallsInAndThenWalks(t *testing.T) {
	t.Parallel()
	library := floorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", strikeHero, 0})
	p, m := s.order[0], s.a.m
	view := viewOf(t, s.a, p)
	drive := ackedDrive(s, p)
	drive(1, nil)
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	ground := p.mover.Position[1]
	if _, err := m.SpawnBot(p, bobHero, gamehost.BotOptions{Pocket: true}); err != nil {
		t.Fatal(err)
	}
	bots := m.heroBots()
	bob := bots[len(bots)-1]
	landed, highest, moved := 0.0, 0.0, 0.0
	was := bob.mover.Position
	for i := 1; i <= 12*62; i++ {
		var in *input
		if i > 4*62 && i < 8*62 {
			in = &input{side: 127} // the charge walks off
		}
		drive(0.016, in)
		at := float64(i) * 0.016
		inst := bob.bodyScript.Comp.Running(bobScript)
		if inst == nil {
			t.Fatalf("Ashe's script is off him after %.2f s", at)
		}
		up := bob.mover.Position[1] - ground
		highest = max(highest, up)
		if landed == 0 && !nodeOn(inst, bobFalls) {
			landed = at
		}
		if nodeOn(inst, 33) || nodeOn(inst, 97) {
			t.Fatalf("he charges or stands for good after %.2f s", at)
		}
		if landed == 0 {
			continue
		}
		if up > 0.3 || bob.mover.Airborne() {
			t.Fatalf("he is %.1f m up again after %.2f s, %.2f s after he landed", up, at, at-landed)
		}
		moved += flat(was, bob.mover.Position)
		was = bob.mover.Position
		if at < landed+0.5 {
			continue
		}
		if !view.State(bob.body, bobScript, 46) || !view.State(bob.body, bobScript, 47) || view.State(bob.body, bobScript, 27) {
			t.Fatalf("after %.2f s his client has the stance's states %v and %v, the fall's %v", at, view.State(bob.body, bobScript, 46), view.State(bob.body, bobScript, 47), view.State(bob.body, bobScript, 27))
		}
	}
	far := flat(bob.mover.Position, p.mover.Position)
	t.Logf("POCKET Bob is thrown %.1f m up, stands after %.2f s, walked %.1f m since, %.1f m from his charge", highest, landed, moved, far)
	if landed == 0 || landed > 1.5 {
		t.Errorf("he stands after %.2f s", landed)
	}
	if moved < 3 || far > chargeLeash {
		t.Errorf("he walked %.1f m and is %.1f m from his charge", moved, far)
	}
}

// Catches: a unit bodyguard that steps from side to side while it shoots, which no unit's AI does, or one that does not walk to the
// distance its AI wants (the Enforcer's 5 m).
func TestAUnitBodyguardStandsAndShoots(t *testing.T) {
	t.Parallel()
	for name, near := range map[string]float64{"Heavy Assault": 0, "Sniper": 0, "Trooper": 0, "Slicer": 0, "Eradicator": 0, "Enforcer": 6} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var hero uint64
			for _, h := range testDeps(t).Spawnable.All() {
				if h.Name == name {
					hero = h.GUID
				}
			}
			s, p, guard, foe := pocketSceneOf(t, hero, quiet{})
			s.drive(4, actor{p, steady(input{})})
			sides, way, last, hurt := 0, 0.0, guard.mover.Position, 0.0
			for i := 0; i < 8*62; i++ {
				s.a.m.combat.VitalsOf(foe).Heal(1000)
				full := s.a.m.combat.VitalsOf(foe).Total()
				s.drive(0.016, actor{p, steady(input{})})
				hurt += max(0, full-s.a.m.combat.VitalsOf(foe).Total())
				side := guard.mover.Position[0] - last[0]
				if side*way < 0 {
					sides++
				}
				if side != 0 {
					way = side
				}
				last = guard.mover.Position
			}
			t.Logf("POCKET %s turned %d times in 8 s, %.1f m from the foe, hurt it by %.0f", name, sides, flat(last, foe.mover.Position), hurt)
			if sides > 2 {
				t.Errorf("it stepped from side to side %d times in 8 s", sides)
			}
			if near > 0 && flat(last, foe.mover.Position) > near {
				t.Errorf("it stands %.1f m from the foe, want at most %.0f", flat(last, foe.mover.Position), near)
			}
			if hurt == 0 {
				t.Error("it does not hurt the foe")
			}
		})
	}
}
