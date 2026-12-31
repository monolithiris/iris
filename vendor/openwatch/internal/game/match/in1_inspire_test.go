// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/jamcodec"
)

// inspireHeal is Inspire's heal 0x11B9, which 0x12D8 n2 plays on each teammate near (and on Brigitte) when 0x12D8 n5 takes "damage
// dealt" 0012.025 with tag WeaponAttack on a victim that is no barrier (n24, n6, n14). It draws the crosses 0x0412 (n2) while the
// one it heals is hurt; so no instance, no crosses.
const inspireHeal = 0x11B9

func inspireScene(t *testing.T, foeHero uint64) (*scene, *Player, *Player, *Player) {
	t.Helper()
	sizes := [2]int{2, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroNamed(t, "Brigitte"), 0}, sceneHero{"Bravo", foeHero, 1}, sceneHero{"Charlie", tankHero, 0})
	a, foe, ally := s.order[0], s.order[1], s.order[2]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(ally, a, [3]float64{-3, 0, 0})
	return s, a, foe, ally
}

// Catches: Inspire started by anything but her own landed weapon hit (a swing at nothing, her being hurt), and the heal that
// stays on her and her teammate after its 6 s, whose crosses would come back at each later hurt (ba1).
func TestInspireTakesALandedSwingAndEndsWithItsSixSeconds(t *testing.T) {
	t.Parallel()
	s, a, foe, ally := inspireScene(t, tankHero)
	s.placeFrom(foe, a, [3]float64{0, 0, -4})
	idle := func(self input) []actor {
		return []actor{{a, steady(self)}, {foe, steady(input{})}, {ally, steady(input{})}}
	}
	s.drive(0.3, idle(input{})...)
	s.a.m.combat.VitalsOf(a).Damage(120)
	s.a.m.combat.VitalsOf(ally).Damage(120)
	selfHurt, allyHurt := healthOf(s, a), healthOf(s, ally)
	s.drive(1, idle(input{buttons: btnPrimary, held: true})...)
	s.drive(0.5, idle(input{})...)
	if runsGraph(a, inspireHeal) || runsGraph(ally, inspireHeal) {
		t.Fatal("Inspire's heal runs after a swing that hit nothing")
	}
	if healthOf(s, a) != selfHurt || healthOf(s, ally) != allyHurt {
		t.Fatalf("healed with no landed hit: self %.1f -> %.1f, ally %.1f -> %.1f", selfHurt, healthOf(s, a), allyHurt, healthOf(s, ally))
	}
	s.placeFrom(foe, a, [3]float64{0, 0, 3})
	foeBefore := healthOf(s, foe)
	started := false
	for i := 0; i < 80 && !started; i++ {
		s.drive(0.016, idle(input{buttons: btnPrimary, held: true})...)
		started = runsGraph(a, inspireHeal) && runsGraph(ally, inspireHeal)
	}
	if !started {
		t.Fatalf("no Inspire on Brigitte and the teammate after the swing (foe %.1f -> %.1f)", foeBefore, healthOf(s, foe))
	}
	if healthOf(s, foe) >= foeBefore {
		t.Fatal("Inspire began before the swing took any health")
	}
	s.drive(7, idle(input{})...)
	if runsGraph(a, inspireHeal) || runsGraph(ally, inspireHeal) {
		t.Fatal("Inspire's heal still runs 7 s after the hit, past its 6 s")
	}
	if got := healthOf(s, ally) - allyHurt; math.Abs(got-90) > 2 {
		t.Fatalf("the teammate gained %.1f from one Inspire, want its 90", got)
	}
}

// Whip Shot (0x1259 n32) puts WeaponAttack third in the damage tags. Inspire (0x12D8 n6) checks the whole list.
func TestInspireTakesALandedWhipShot(t *testing.T) {
	t.Parallel()
	s, a, foe, ally := inspireScene(t, tankHero)
	s.acked = map[*Player]int{}
	view := viewOf(t, s.a, a)
	s.placeFrom(foe, a, [3]float64{0, 0, 10})
	drive := func(seconds float64, self input) {
		s.drive(seconds, actor{a, steady(self)}, actor{foe, steady(input{})}, actor{ally, steady(input{})})
	}
	drive(0.3, input{})
	s.a.m.combat.VitalsOf(a).Damage(120)
	s.a.m.combat.VitalsOf(ally).Damage(120)
	before, selfHurt, allyHurt := healthOf(s, foe), healthOf(s, a), healthOf(s, ally)
	drive(0.15, input{buttons: btnShift, held: true})
	drive(1, input{})
	if healthOf(s, foe) >= before {
		t.Fatal("Whip Shot missed")
	}
	for _, p := range []*Player{a, ally} {
		if !runsGraph(p, inspireHeal) || view.Instance(p.Body(), inspireHeal) == 0 {
			t.Errorf("Inspire missing on %s after Whip Shot hit", p.name)
		}
	}
	drive(5.5, input{})
	self, friend := healthOf(s, a)-selfHurt, healthOf(s, ally)-allyHurt
	if math.Abs(self-90) > 2 || math.Abs(friend-90) > 2 {
		t.Errorf("Inspire healed Brigitte %.1f and teammate %.1f, want 90 each", self, friend)
	}
}

func TestInspireCreditsAnUnfinishedWindowToBrigitte(t *testing.T) {
	t.Parallel()
	const inspireTime, inspireUptime = 0x0860000000000611, 0x0860000000000612
	for _, boundary := range []string{"switch", "match end"} {
		t.Run(boundary, func(t *testing.T) {
			s, p, foe, ally := inspireScene(t, tankHero)
			m := s.a.m
			s.placeFrom(foe, p, [3]float64{0, 0, 3})
			idle := func(player input) []actor {
				return []actor{{p, steady(player)}, {foe, steady(input{})}, {ally, steady(input{})}}
			}
			s.drive(0.3, idle(input{})...)
			var timer *runtime.State
			for i := 0; i < 80 && timer == nil; i++ {
				s.drive(0.016, idle(input{buttons: btnPrimary, held: true})...)
				for _, state := range p.bodyScript.Comp.StatesOf(stuname.STUStatescriptStateTrackStatTime) {
					if state.Active && state.Inst.Graph.Index == 0x12D8 && state.Node.Pos == 22 {
						timer = state
						break
					}
				}
			}
			if timer == nil {
				t.Fatal("no Inspire timer after flail hit")
			}
			s.drive(2, idle(input{})...)
			want := float64(timer.Now()-timer.Start) / 1000
			if want < 1.9 || want > 2.1 || !timer.Active {
				t.Fatalf("Inspire timer active %v, elapsed %.3f, want about 2 before %s", timer.Active, want, boundary)
			}

			brig := p.stats.OfHero(guidname.HeroBrigitte)
			switch boundary {
			case "switch":
				hero, ok := m.deps.Heroes.Get(guidname.HeroSoldier76)
				if !ok {
					t.Fatal("Soldier: 76 missing")
				}
				m.switchHero(p, hero)
				if got := p.stats.OfHero(hero.GUID).Value(inspireTime); got != 0 {
					t.Errorf("Soldier: 76 earned %.3f seconds of Inspire", got)
				}
			case "match end":
				modeEnder{m}.GameOver(0)
				wantUptime := float32(want / brig.Value(guidname.StatTimePlayed))
				var found bool
				for _, msg := range s.a.boxes[p].sent {
					if msg.id != messages.HeroSummaryID {
						continue
					}
					for _, row := range msg.value["+0x78"].(jamcodec.Message)["+0x0"].([]any) {
						entry := row.(jamcodec.Message)
						if jamcodec.UintAt(entry, "+0x0") == inspireUptime {
							found = true
							if got := entry["+0x18"]; got != wantUptime {
								t.Errorf("end summary Inspire Uptime %v, want %v", got, wantUptime)
							}
						}
					}
				}
				if !found {
					t.Error("end summary omitted Inspire Uptime")
				}
				s.drive(5, idle(input{})...)
			}
			if got := brig.Value(inspireTime); got != want {
				t.Errorf("Brigitte's Inspire time after %s %.3f, want %.3f", boundary, got, want)
			}
			if got := p.stats.Value(inspireTime); got != want {
				t.Errorf("match Inspire time after %s %.3f, want %.3f", boundary, got, want)
			}
		})
	}
}

// Catches: a hit on a barrier taken for a hit on a foe: 0x12D8 n14 leaves out a victim with target tag 0x3A. The engine's message is
// told by hand with the flail's tag: in the scene a swing that reaches his barrier also reaches Reinhardt behind it (the swing goes
// on through a barrier), which counts. Its control: the same message naming Reinhardt starts it.
func TestInspireIsNotStartedByAHitOnABarrier(t *testing.T) {
	t.Parallel()
	s, a, foe, ally := inspireScene(t, heroNamed(t, "Reinhardt"))
	s.placeFrom(foe, a, [3]float64{0, 0, 5})
	hold := func(int) input { return input{buttons: btnSecondary, held: true} }
	still := func(n int) {
		for i := 0; i < n; i++ {
			s.drive(0.016, actor{a, steady(input{})}, actor{foe, hold}, actor{ally, steady(input{})})
		}
	}
	still(60)
	var barrier uint32
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x11A && !e.Gone() {
			barrier = e.ID
		}
	}
	if barrier == 0 {
		t.Fatal("no barrier 0x11A after Reinhardt raised it")
	}
	s.a.m.combat.VitalsOf(a).Damage(120)
	tell := func(victim uint32) {
		a.bodyScript.Comp.SendMessage(guidname.MessageDamageDealt, &runtime.Params{ByID: map[int]expr.Value{
			0x13: expr.F32(75), 0x15: expr.Entity{ID: victim}, 0x3D: expr.Array{expr.Asset{GUID: guidname.IdentifierWeaponAttack}},
		}}, a.body)
		still(6)
	}
	tell(barrier)
	if runsGraph(a, inspireHeal) {
		t.Fatal("Inspire's heal runs after a weapon hit on a barrier")
	}
	tell(foe.body)
	if !runsGraph(a, inspireHeal) {
		t.Fatal("the control: no Inspire from the same message naming Reinhardt, so the message is not what the graph takes")
	}
}
