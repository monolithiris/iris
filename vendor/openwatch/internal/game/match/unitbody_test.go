// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/vec"
)

// unitScene is a player with a foe 6 m ahead who has a unit's body: a bot's, or (you) a player's who asked for it.
func unitScene(t *testing.T, name string, you bool) (s *scene, p, unit *Player) {
	t.Helper()
	var hero uint64
	for _, h := range testDeps(t).Spawnable.All() {
		if h.Name == name {
			hero = h.GUID
		}
	}
	library := floorLibrary(t, practice([2]int{1, 1}))
	s = newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", heroGUID(t, testDeps(t), "Soldier: 76"), 0}, sceneHero{"Bravo", strikeHero, 1})
	p, unit = s.order[0], s.order[1]
	s.drive(1, actor{p, steady(input{})}, actor{unit, steady(input{})})
	if you {
		s.a.m.SwitchHero(unit, hero)
	} else {
		unit = spawnBotOf(t, s, p, hero, gamehost.BotOptions{Team: gamehost.BotEnemy})
	}
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	s.placeFrom(unit, p, [3]float64{0, 0, 6})
	for range 3 * 62 { // some come in unhurt
		if you {
			s.drive(0.016, actor{p, steady(input{})}, actor{unit, steady(input{})})
		} else {
			s.drive(0.016, actor{p, steady(input{})})
		}
		s.a.m.combat.VitalsOf(p).Heal(1000)
	}
	return s, p, unit
}

func varOf(comp *runtime.Component, graph, id int) expr.Value {
	if inst := comp.Running(graph); inst != nil {
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
			return v.Value()
		}
	}
	return nil
}

// Catches: a unit a player or a bot plays that never flinches, breaks no part and has no death clip, as its body was told of no hit
// (0x77A, 0x788) and had not the stance its death clip is found by (live 2026-12-29).
func TestAUnitAPlayerOrABotPlaysReactsToHits(t *testing.T) {
	t.Parallel()
	// a hit each flinches at (0x1231 n6, 0xE54 n32, 0x14D1 n10); 0xE75 n5 names none
	for name, flinch := range map[string]float64{"Eradicator": 0, "Trooper": 50, "Nulltrooper": 70, "Sniper": 210, "Heavy Assault": 70} {
		for _, you := range []bool{false, true} {
			t.Run(name+map[bool]string{false: " bot", true: " player"}[you], func(t *testing.T) {
				t.Parallel()
				s, p, unit := unitScene(t, name, you)
				m, comp := s.a.m, unit.bodyScript.Comp
				drive := func(seconds float64, in input) {
					actors := []actor{{p, steady(in)}}
					if you {
						actors = append(actors, actor{unit, steady(input{})}) // its back to the shooter
					}
					s.drive(seconds, actors...)
				}
				blast := func(amount float64) {
					at := unit.mover.Position
					m.combat.ExplodeTagged(p, combat.Vec{at[0], at[1] + 1, at[2]}, func(float64) float64 { return amount }, 3, nil)
					drive(0.05, input{})
				}
				if v := comp.EntityVar(unitStanceVar, false); v == nil || assetOf(v.Value()) != 0x0280000000000210 {
					t.Errorf("its stance is %v", v)
				}
				if flinch > 0 {
					m.combat.VitalsOf(unit).Heal(1000)
					had := m.combat.VitalsOf(unit).Total()
					if blast(flinch); m.combat.IsDead(unit) || varOf(comp, 0xE20, 9565) == nil {
						t.Errorf("a hit of %.0f that took %.0f of %.0f did not reach its hit graph 0xE20", flinch, had-m.combat.VitalsOf(unit).Total(), had)
					}
				} else if you { // its arms and head: 0xE75 n23, n24, n32
					hurt := 0.0
					for i := 0; i < 5*62; i++ {
						m.combat.VitalsOf(unit).Heal(1000)
						at, eye := unit.mover.Position, p.mover.Position
						eye[1] += eyeHeight(p)
						yaw, pitch := wayAngles(eye, [3]float64{at[0] + 0.8*math.Sin(float64(i)/20), at[1] + 1.8, at[2]})
						in := input{buttons: btnPrimary, held: true}
						in.yaw, in.pitch = commandAngles(yaw, pitch)
						drive(0.016, in)
					}
					for _, id := range []int{9809, 9810, 9812} {
						hurt += expr.Float(varOf(comp, 0xE75, id))
					}
					if hurt == 0 {
						t.Error("no part of it took a hit")
					}
				}
				blast(9999)
				if !m.combat.IsDead(unit) {
					t.Fatal("it is not dead")
				}
				if inst := comp.Running(0xE20); inst == nil || !nodeOn(inst, 27) {
					t.Error("it plays no death (0xE20 n27)")
				}
			})
		}
	}
}

// Catches: a unit bot whose body reads its own variables for its AI controller's: the Eradicator then never takes its combat stance
// (0xE75 n2, its controller's #9705, the target within 25 m).
func TestAUnitBotsBodyHearsItsAI(t *testing.T) {
	t.Parallel()
	s, p, unit := unitScene(t, "Eradicator", false)
	on := false
	for i := 0; i < 6*62 && !on; i++ {
		s.a.m.combat.VitalsOf(p).Heal(1000)
		s.drive(0.016, actor{p, steady(input{})})
		on = nodeOn(unit.bodyScript.Comp.Running(0xE75), 1)
	}
	if !on {
		t.Error("the Eradicator 6 m from its foe never took its combat stance")
	}
}

// Catches: a unit bodyguard its owner's client draws no teammate's outline on (live 2026-12-29).
func TestAUnitBodyguardHasATeammatesOutline(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(*Deps) {}, sceneHero{"Alpha", strikeHero, 0})
	p := s.order[0]
	view, drive := viewOf(t, s.a, p), ackedDrive(s, p)
	drive(1, nil)
	for _, name := range []string{"Eradicator", "Heavy Assault", "Trooper"} {
		for _, h := range testDeps(t).Spawnable.All() {
			if h.Name != name {
				continue
			}
			unit := spawnBotOf(t, s, p, h.GUID, gamehost.BotOptions{Pocket: true})
			drive(1, nil)
			if view.Instance(unit.body, outlineGraph) == 0 || !view.State(unit.body, outlineGraph, 38) {
				t.Errorf("the client runs no outline on the %s", name)
			}
		}
	}
}

// Catches: a bot's shot of several projectiles whose clients lose them all where the first one lands (live 2026-12-29, the Eradicator's
// three): each ends for them when the server's own does.
func TestEachProjectileOfAnEradicatorsShotEndsAlone(t *testing.T) {
	t.Parallel()
	t.Run("a pocket's", func(t *testing.T) {
		t.Parallel()
		eachProjectileEndsAlone(t, eradicatorPocket)
	})
	t.Run("another player's", func(t *testing.T) {
		t.Parallel()
		eachProjectileEndsAlone(t, func(t *testing.T) (*scene, *Player, *Player, *Player, func()) {
			s, p, unit := unitScene(t, "Eradicator", true)
			box, acked := s.a.boxes[p], 0
			return s, p, unit, p, func() {
				s.drive(0.017, actor{p, steady(input{})}, actor{unit, steady(input{buttons: btnSecondary, held: true, yaw: -32768})}) // it looks at the player
				for ; acked < len(box.entities); acked++ {                                                                            // a client without the body's stream is given no shot of it
					if stream, ok := box.entities[acked].Stream.(interface{ Arrived(int) }); ok {
						stream.Arrived(box.entities[acked].ChunkLast)
					}
				}
			}
		})
	})
}

// eradicatorPocket is a player with an Eradicator pocket and a foe for it, and what drives them a tick.
func eradicatorPocket(t *testing.T) (s *scene, p, unit, foe *Player, tick func()) {
	library := floorLibrary(t, practice([2]int{1, 1}))
	s = newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", strikeHero, 0})
	p = s.order[0]
	drive := ackedDrive(s, p)
	drive(1, nil)
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	for _, h := range testDeps(t).Spawnable.All() {
		if h.Name == "Eradicator" {
			unit = spawnBotOf(t, s, p, h.GUID, gamehost.BotOptions{Pocket: true})
		}
	}
	foe = spawnBotOf(t, s, p, heroGUID(t, testDeps(t), "Roadhog"), gamehost.BotOptions{Passive: true})
	drive(1, nil)
	s.placeFrom(foe, p, [3]float64{0, 0, 9})
	return s, p, unit, foe, func() { drive(0.017, nil) }
}

func eachProjectileEndsAlone(t *testing.T, scene func(*testing.T) (*scene, *Player, *Player, *Player, func())) {
	s, p, unit, foe, tick := scene(t)
	m, box := s.a.m, s.a.boxes[p]
	read := len(box.entities)
	var made []uint32          // the clients' copies, three a shot
	gone := map[uint32]int{}   // when each was taken away
	var flown []*combat.Rocket // the server's, in the same order
	ended := map[*combat.Rocket]int{}
	for i := 0; i < 8*62; i++ {
		m.combat.VitalsOf(foe).Heal(1000)
		tick()
		m.RemoteMovements(p)
		now := m.combat.Rockets()
		for _, r := range now {
			if r.Shooter.Body() == unit.body && !slices.Contains(flown, r) {
				flown = append(flown, r)
			}
		}
		for _, r := range flown {
			if _, known := ended[r]; !known && !slices.Contains(now, r) {
				ended[r] = i
			}
		}
		for ; read < len(box.entities); read++ {
			switch u := box.entities[read]; {
			case u.Entity&0xFFFF0000 != 0xA00C0000: // projectiles.SeenFirst
			case u.Op == world.OpCreate:
				made = append(made, u.Entity)
			case u.Op == world.OpDestroy:
				gone[u.Entity] = i
			}
		}
	}
	if len(flown) < 9 || len(made) != len(flown) {
		t.Fatalf("the server flew %d projectiles, the client was given %d", len(flown), len(made))
	}
	apart := 0
	for k, r := range flown {
		end, over := ended[r]
		last, told := gone[made[k]]
		if !over || end > 7*62 {
			continue
		}
		if !told || last < end-1 || last > end+12 {
			t.Errorf("projectile %d of shot %d ended at tick %d, for the client at %d (%v)", k%3, k/3, end, last, told)
		}
		for _, other := range flown[k-k%3 : k-k%3+3] {
			if last, over := ended[other]; !over || last != end {
				apart++
			}
		}
	}
	if apart == 0 {
		t.Error("no shot's projectiles ended apart: nothing was tested")
	}
}

// Catches: the Eradicator's three projectiles drawn as one by every client but the shooter's (live 2026-12-29): their shot record gave no
// spread, and the fan turns projectile k of n by (2k/(n-1) - 1) * half the record's spread; and the server's own flown
// up and down where the clients' open sideways (0x0D9E n14 writes no m_angleToRotateInDegrees: default 90).
func TestAWatchingClientFliesAnEradicatorsThreeApart(t *testing.T) {
	t.Parallel()
	for _, whose := range []string{"a pocket's", "a bot's", "a player's"} {
		t.Run(whose, func(t *testing.T) {
			t.Parallel()
			name := "Eradicator"
			if whose == "a pocket's" {
				name = "Roadhog" // its foe
			}
			s, p, unit := unitScene(t, name, whose != "a bot's")
			who := []actor{{p, steady(input{})}}
			switch whose {
			case "a player's":
				who = append(who, actor{unit, steady(input{buttons: btnSecondary, held: true})})
			case "a pocket's":
				who = append(who, actor{unit, steady(input{})})
				for _, h := range testDeps(t).Spawnable.All() {
					if h.Name == "Eradicator" {
						unit = spawnBotOf(t, s, p, h.GUID, gamehost.BotOptions{Pocket: true})
					}
				}
			}
			m, box, read := s.a.m, s.a.boxes[p], 0
			var records []shotLaid
			var flown []*combat.Rocket
			for i := 0; i < 15*62 && len(records) < 3; i++ {
				for _, q := range m.players {
					if q.hasBody {
						m.combat.VitalsOf(q).Heal(1000)
					}
				}
				s.drive(0.016, who...)
				m.RemoteMovements(p)
				for _, r := range m.combat.Rockets() {
					if r.Shooter.Body() == unit.body && !slices.Contains(flown, r) {
						flown = append(flown, r)
					}
				}
				for ; read < len(box.entities); read++ {
					u := box.entities[read]
					if stream, ok := u.Stream.(interface{ Arrived(int) }); ok {
						stream.Arrived(u.ChunkLast)
					}
					if u.Entity == unit.body && u.Ch2 != nil {
						raw, _ := u.Ch2.Bytes()
						if _, laid, ok := readShotLaid(raw); ok {
							records = append(records, laid)
						}
					}
				}
			}
			if len(records) < 3 {
				t.Fatalf("the client was told of %d shots, want 3", len(records))
			}
			for shot, laid := range records {
				if laid.count != 3 {
					t.Fatalf("shot %d names %d projectiles, want 3", shot, laid.count)
				}
				right := vec.Normalize(vec.Cross(laid.aim, [3]float64{0, 1, 0}))
				var ways [3][3]float64
				for k := range ways {
					sin, cos := math.Sincos((float64(k) - 1) * laid.cone / 2)
					for i := range right {
						ways[k][i] = laid.aim[i]*cos + right[i]*sin
					}
					if !slices.ContainsFunc(flown, func(r *combat.Rocket) bool {
						return r.Index == k && degreesApart(r.Aim, laid.aim) < 0.05 && degreesApart(r.Direction, ways[k]) < 0.05
					}) {
						t.Errorf("shot %d: no projectile %d of the server's flies the client's way %.3f", shot, k, ways[k])
					}
				}
				if a, b := degreesApart(ways[0], ways[1]), degreesApart(ways[1], ways[2]); math.Abs(a-7.5) > 0.05 || math.Abs(b-7.5) > 0.05 {
					t.Errorf("shot %d: the client's three fly %.2f and %.2f degrees apart, want 7.5", shot, a, b)
				}
			}
		})
	}
}

func degreesApart(a, b [3]float64) float64 {
	return math.Acos(min(1, vec.Dot(a, b)/(vec.Length(a)*vec.Length(b)))) * 180 / math.Pi
}

// Catches: a player who plays B.O.B. hanging in the air (0x1537 n64), or thrown into the charge.
func TestAPlayerWhoPlaysBobFallsInAndWalks(t *testing.T) {
	t.Parallel()
	s, _, bob := unitScene(t, "Bob", true)
	from := bob.mover.Position
	for i := 0; i < 3*62; i++ {
		if i == 62 {
			from = bob.mover.Position
		}
		s.drive(0.016, actor{bob, steady(input{forward: 127})})
		inst := bob.bodyScript.Comp.Running(bobScript)
		if inst == nil {
			t.Fatal("Ashe's script is not on him")
		}
		if nodeOn(inst, 33) || nodeOn(inst, 97) || nodeOn(inst, bobWaits) {
			t.Fatal("he charges, or waits to")
		}
		if i > 62 && (nodeOn(inst, bobFalls) || !nodeOn(inst, 64) || bob.mover.Airborne()) {
			t.Fatal("he does not stand a second after he came")
		}
	}
	if walked := flat(from, bob.mover.Position); walked < 3.5 || walked > 5 {
		t.Errorf("he walked %.1f m in 2 s, want his 2.2 m/s", walked)
	}
}

func assetOf(v expr.Value) uint64 {
	a, _ := v.(expr.Asset)
	return a.GUID
}
