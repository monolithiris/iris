// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
	"openwatch/internal/testutil"
)

// Catches: an NPC a player plays whose attack its AI controller alone would start (the Zomnic, the Shock-Tire, the Detonator, the
// Assassin), or whose beam meets nothing (the Slicer), when the player fires at a foe in its reach; an NPC that blew itself up and
// does not come back; and an Assassin that keeps her pin after the button is let go.
func TestAPlayersNPCAttacksOnTheFireButton(t *testing.T) {
	t.Parallel()
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), installedGamePathFile(t), testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	mode := uint64(guidname.ModePracticeRange)
	if library.WorldFor(guidname.MapPracticeRange, "Practice Range", true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	for _, c := range []struct {
		name    string
		reach   float64 // m to the foe
		least   float64 // damage in 3 s
		blowsUp bool
	}{
		{"Zomnic", 1.5, 20, true}, {"Shock-Tire", 1.5, 20, true}, {"Detonator", 1.5, 20, true}, {"Assassin", 2, 100, false}, {"Slicer", 6, 200, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var npc uint64
			for _, h := range testDeps(t).Spawnable.All() {
				if h.NPC && h.Name == c.name {
					npc = h.GUID
				}
			}
			if npc == 0 {
				t.Skip("the install has no such NPC")
			}
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", chargeHero, 0})
			p, m := s.order[0], s.a.m
			m.SwitchHero(p, npc)
			s.drive(1.5, actor{p, steady(input{yaw: p.mover.Yaw})})
			foe := spawnBotOf(t, s, p, guidname.HeroReinhardt, gamehost.BotOptions{Passive: true})
			// out of the spawn room, where a body takes no damage of its own
			place := [3]float64{38, 2.05, 10}
			foe.mover.Relocate(place)
			p.mover.Relocate([3]float64{place[0], place[1], place[2] + c.reach})
			yaw := wrapYaw(32768) // toward -z
			s.drive(0.5, actor{p, steady(input{yaw: yaw})})
			at, from := foe.feet(), p.feet()
			if d := math.Hypot(at[0]-from[0], at[2]-from[2]); m.inSpawnRoom(p) || math.Abs(d-c.reach) > 0.5 {
				t.Fatalf("the player stands %.1f m from the foe (in a spawn room: %v), want %.1f m", d, m.inSpawnRoom(p), c.reach)
			}
			health := func() float64 {
				v := m.combat.Vitals(foe.body)
				return v.Now[0] + v.Now[1] + v.Now[2]
			}
			whole, body := health(), p.body
			s.drive(1, actor{p, steady(input{yaw: yaw})})
			if health() != whole {
				t.Fatalf("the foe lost %.0f before the player fired", whole-health())
			}
			s.drive(3, actor{p, steady(input{yaw: yaw, buttons: fireBit, held: true})})
			took := whole - health()
			t.Logf("%s took %.1f of %.0f in 3 s; dead %v", c.name, took, whole, m.combat.IsDead(p) || p.body != body)
			if took < c.least {
				t.Errorf("the foe %.1f m away lost %.1f in 3 s of fire, want at least %.0f", c.reach, took, c.least)
			}
			if c.blowsUp {
				for i := 0; i < 25*62 && (m.combat.IsDead(p) || p.body == body); i++ {
					s.drive(0.016, actor{p, steady(input{yaw: yaw})})
				}
				if m.combat.IsDead(p) || p.body == body || p.hero.GUID != npc {
					t.Errorf("after it blew up the player plays %s (dead %v, new body %v)", p.hero.Name, m.combat.IsDead(p), p.body != body)
				}
				return
			}
			s.drive(0.5, actor{p, steady(input{yaw: yaw})})
			left := health()
			s.drive(1, actor{p, steady(input{yaw: yaw})})
			if health() < left {
				t.Errorf("the foe still loses health (%.1f in a second) after the button is let go", left-health())
			}
		})
	}
}

// Catches: a Detonator whose blast (0x0DA4 n41) is a shell that flies at 1 m/s from its place: the damage, the push and the shell's own
// explosion then come when the shell meets something, 1 s or more after the Detonator went off, or never (4 m off).
func TestADetonatorsBlastHurtsAsItGoesOff(t *testing.T) {
	t.Parallel()
	const detonator = 0x02E000000000017C
	library := floorLibrary(t, practice([2]int{1, 1}))
	for _, pocket := range []bool{false, true} {
		for _, reach := range []float64{2, 4} {
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", strikeHero, 0})
			p, m := s.order[0], s.a.m
			bomb, in := p, input{buttons: fireBit, held: true}
			if pocket {
				bomb, in = spawnBotOf(t, s, p, detonator, gamehost.BotOptions{Pocket: true}), input{}
			} else {
				m.SwitchHero(p, detonator)
			}
			foe := spawnBotOf(t, s, p, guidname.HeroReinhardt, gamehost.BotOptions{Passive: true})
			s.drive(1, actor{p, steady(input{})})
			s.placeFrom(p, p, [3]float64{0, 0, 30}) // out of the spawn room
			if pocket {
				s.placeFrom(bomb, p, [3]float64{-1, 0, 0})
			}
			s.placeFrom(foe, bomb, [3]float64{0, 0, reach})
			whole := m.combat.VitalsOf(foe).Total()
			for i := 0; i < 6*62 && !m.combat.IsDead(bomb); i++ {
				s.drive(0.016, actor{p, steady(in)})
			}
			if !m.combat.IsDead(bomb) || m.combat.VitalsOf(foe).Total() != whole {
				t.Fatalf("pocket %v, %.0f m: went off %v, the foe has %.0f of %.0f", pocket, reach, m.combat.IsDead(bomb), m.combat.VitalsOf(foe).Total(), whole)
			}
			near := flat(bomb.feet(), foe.feet()) < 2.5 // the outer push ring
			s.drive(2*0.016, actor{p, steady(input{})})
			if m.combat.VitalsOf(foe).Total() >= whole || len(m.combat.Rockets()) != 0 {
				t.Errorf("pocket %v, %.0f m: two ticks after the blast the foe has %.0f of %.0f, %d shells still fly", pocket, reach,
					m.combat.VitalsOf(foe).Total(), whole, len(m.combat.Rockets()))
			}
			if v := foe.mover.Velocity; near && math.Hypot(v[0], v[2]) < 1 {
				t.Errorf("pocket %v, %.0f m: two ticks after the blast the foe moves at %v", pocket, reach, v)
			}
		}
	}
}

// Catches: a player's Heavy Assault that begins his next burst with no reload, or that reloads on the server while
// his own client, which predicts the gun, fires on: it must have the reload's variable before the pause after the last shot is over.
func TestAPlayersHeavyAssaultReloadsOnHisOwnClientToo(t *testing.T) {
	t.Parallel()
	library := floorLibrary(t, practice([2]int{1, 0}))
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", chargeHero, 0})
	p := s.order[0]
	view := viewOf(t, s.a, p)
	s.a.ackDelay(p, pingTrip, nil)
	s.a.m.SwitchHero(p, guidname.HeroHeavyAssault)
	s.drive(2, actor{p, steady(input{})})
	gun := p.bodyScript.Comp.Running(heavyGun)
	const volley, reload = 47, 15       // the shots, the reload's animation
	const pause, reloads = 0.3, 2 - 0.1 // s: the least of n4, #581 (n43)
	client := func(node int) bool { return view.State(p.body, heavyGun, gun.Graph.Node(node).State) }
	bursts, fired, reloading, told := 0, 0, 0, 0
	for i := 0; i < 40*62 && bursts < 3; i++ {
		s.drive(0.016, actor{p, steady(input{buttons: commands.Fire, held: true})})
		for name, node := range map[string]int{"volley": volley, "reload": reload} {
			if server := nodeOn(gun, node); client(node) != server {
				t.Fatalf("at %.2f s the %s is on for the client: %v, on the server: %v", float64(i)*0.016, name, client(node), server)
			}
		}
		switch {
		case nodeOn(gun, volley):
			if fired == 0 {
				if bursts++; bursts > 1 && float64(reloading)*0.016 < reloads {
					t.Errorf("burst %d began after %.2f s of reload, want the gun's 2 s", bursts, float64(reloading)*0.016)
				}
			}
			fired++
			reloading, told = 0, 0
		case nodeOn(gun, reload):
			if reloading++; reloading == 1 && float64(told)*0.016 < pause {
				t.Errorf("the client had the reload's variable %.2f s before the reload, want %.1f", float64(told)*0.016, pause)
			}
		default:
			if burst := float64(fired) * 0.016; fired > 0 && burst < 9.9 {
				t.Errorf("burst %d ended after %.2f s, want 10", bursts, burst)
			}
			fired = 0
			if expr.Truthy(view.Var(p.body, heavyGun, heavyReloadVar)) {
				told++
			}
		}
	}
	if bursts < 3 {
		t.Errorf("%d bursts in 40 s, want 3", bursts)
	}
}

// The trigger and the reload of a player's Heavy Assault, on the server and on his own client: he fires while the button is down, the 10 s of
// his burst are what he has between two reloads, however he spends them, and R reloads. Catches: a gun that spins up or fires on after the
// release, a new 10 s for each press, and a client that goes on where the server stopped.
func TestAPlayerHoldsTheHeavyAssaultsTriggerAndReloadsHimself(t *testing.T) {
	t.Parallel()
	library := floorLibrary(t, practice([2]int{1, 0}))
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", chargeHero, 0})
	p := s.order[0]
	view := viewOf(t, s.a, p)
	s.a.ackDelay(p, pingTrip, nil)
	s.a.m.SwitchHero(p, guidname.HeroHeavyAssault)
	s.drive(2, actor{p, steady(input{})})
	gun := p.bodyScript.Comp.Running(heavyGun)
	const spin, volley = 36, 47
	fired := 0
	hold := func(seconds float64, buttons int) {
		t.Helper()
		for i := range int(seconds / 0.016) {
			s.drive(0.016, actor{p, steady(input{buttons: buttons, held: true})})
			for _, node := range []int{spin, volley, heavyReload} {
				if server, client := nodeOn(gun, node), view.State(p.body, heavyGun, gun.Graph.Node(node).State); client != server {
					t.Fatalf("n%d %.2f s into buttons %X: on the client %v, on the server %v", node, float64(i)*0.016, buttons, client, server)
				}
			}
			if nodeOn(gun, volley) {
				fired++
			}
		}
	}
	is := func(what string, want int) {
		t.Helper()
		for _, node := range []int{spin, volley, heavyReload} {
			if on := nodeOn(gun, node); on != (node == want) {
				t.Fatalf("%s: n%d is on: %v, want n%d alone", what, node, on, want)
			}
		}
	}
	hold(0.2, commands.Fire)
	is("the button is down", spin)
	hold(0.05, 0)
	is("released in the spin-up", 0)
	hold(3, commands.Fire)
	is("held", volley)
	hold(0.05, 0)
	is("released in the burst", 0)
	hold(1, 0)
	hold(3, commands.Fire)
	is("held again", volley)
	hold(0.05, reloadBit)
	hold(1, 0)
	is("R", heavyReload)
	hold(2, 0)
	is("reloaded, no button", 0)
	fired = 0
	for range 4 {
		hold(2, commands.Fire)
		is("a short burst", volley)
		hold(0.5, 0)
	}
	for i := 0; i < 8*62 && !nodeOn(gun, heavyReload); i++ {
		hold(0.017, commands.Fire)
	}
	if spent := float64(fired) * 0.016; math.Abs(spent-heavyBurstTime) > 0.2 {
		t.Errorf("he fired %.2f s before the gun reloaded by itself, want %v", spent, heavyBurstTime)
	}
}

// Catches: a Heavy Assault who reloads after a melee, which cuts his burst off: he fires on once the swing is over, and his next burst that runs
// out still ends in a reload.
func TestAHeavyAssaultsMeleeCostsHimNoReload(t *testing.T) {
	t.Parallel()
	library := floorLibrary(t, practice([2]int{1, 0}))
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", chargeHero, 0})
	p := s.order[0]
	s.a.m.SwitchHero(p, guidname.HeroHeavyAssault)
	s.drive(2, actor{p, steady(input{})})
	gun := p.bodyScript.Comp.Running(heavyGun)
	const swing, reload = 3 * 62, 15
	cut, again := 0, 0
	for i := range 18 * 62 {
		in := input{buttons: commands.Fire, held: true}
		if i >= swing && i < swing+6 {
			in.buttons |= btnMelee
		}
		s.drive(0.016, actor{p, steady(in)})
		switch firing := nodeOn(gun, heavyBurst); {
		case i > swing && cut == 0 && !firing:
			cut = i
		case cut != 0 && again == 0 && firing:
			again = i
		}
		if nodeOn(gun, reload) {
			if again == 0 {
				t.Fatalf("he reloads %.2f s after the melee", float64(i-swing)*0.016)
			}
			if fired := float64(cut-swing+i-again) * 0.016; fired < 7 || fired > 8 { // 2.5 s of the 10 were fired before the swing
				t.Errorf("he reloads %.2f s of fire after the swing, want the 7.5 left", fired)
			}
			return
		}
	}
	t.Errorf("no reload after the burst that ran out (cut off at tick %d, fires again at %d)", cut, again)
}

// Catches: a Heavy Assault who stops to reload though his player has .infammo on.
func TestAHeavyAssaultWithInfiniteAmmoDoesNotReload(t *testing.T) {
	t.Parallel()
	library := floorLibrary(t, practice([2]int{1, 0}))
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", chargeHero, 0})
	p := s.order[0]
	s.a.m.SwitchHero(p, guidname.HeroHeavyAssault)
	s.drive(2, actor{p, steady(input{})})
	if _, err := s.a.m.ToggleBoost(p, gamehost.BoostAmmo, ""); err != nil {
		t.Fatal(err)
	}
	gun := p.bodyScript.Comp.Running(heavyGun)
	bursts, firing := 0, false
	for i := 0; i < 13*62; i++ {
		s.drive(0.016, actor{p, steady(input{buttons: commands.Fire, held: true})})
		if nodeOn(gun, 15) {
			t.Fatalf("he reloads %.2f s in", float64(i)*0.016)
		}
		if on := nodeOn(gun, heavyBurst); on != firing {
			if firing = on; on {
				bursts++
			}
		}
	}
	if bursts != 2 {
		t.Errorf("%d bursts in 13 s, want 2", bursts)
	}
}

// Catches: a bot's unit whose own AI blows it up by a foe and hurts nobody: the dead dealer's harm was dropped, as the blast was not marked.
func TestABotsOwnBlastHurtsItsFoe(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Zomnic", "Shock-Tire"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			library := floorLibrary(t, practice([2]int{1, 1}))
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision, d.Log = library, quiet{} }, sceneHero{"Alpha", chargeHero, 0})
			p, m := s.order[0], s.a.m
			guid := uint64(0)
			for _, h := range m.deps.Spawnable.All() {
				if h.Name == hero {
					guid = h.GUID
				}
			}
			s.drive(1, actor{p, steady(input{})})
			bomb := spawnBotOf(t, s, p, guid)
			s.placeFrom(p, p, [3]float64{0, 0, 30})
			s.placeFrom(bomb, p, [3]float64{0, 0, 2}) // a Zomnic reaches 3 m (0xC89 #6252)
			full, hurt, died := m.combat.VitalsOf(p).Total(), 0.0, false
			for i := 0; i < 12*62 && hurt == 0; i++ {
				s.drive(0.016, actor{p, steady(input{})})
				died = died || m.combat.IsDead(bomb)
				hurt = full - m.combat.VitalsOf(p).Total()
			}
			t.Logf("%s: died %v, hurt the player by %.0f", hero, died, hurt)
			if hurt <= 0 {
				t.Errorf("the bot blew up (%v) and hurt the player by %.0f", died, hurt)
			}
		})
	}
}
