// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// Catches: the Biotic Grenade's splash not healing a hurt teammate or not hurting an enemy by the graph's own amount, or a
// status not starting. B99 n0 (friend) heals by its instance var 420 and C72 n0 (enemy) hurts by var 476, both passed by C71's
// PlayScript; the statuses are the combat mod filters B99 n8 (healing taken x1.5, m_modification) and C72 n17 (x0, anti-heal).
func TestBioticGrenadeHealsAndHurtsByItsAmountAndStartsBothStatuses(t *testing.T) {
	t.Parallel()
	var ana uint64
	for _, h := range testDeps(t).Spawnable.All() {
		if h.Name == "Ana" && !h.NPC {
			ana = h.GUID
		}
	}
	if ana == 0 {
		t.Skip("no Ana in the data")
	}
	for _, c := range []struct {
		name          string
		team          gamehost.BotTeam
		graph, amount int // the branch graph and its amount var
		status        int // the branch's combat mod filter node
		sign          float64
		pitch         int
	}{{"teammate", gamehost.BotSelf, 0xB99, 420, 8, 1, 3000}, {"enemy", gamehost.BotEnemy, 0xC72, 476, 17, -1, -1000}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			library := floorLibrary(t, practice([2]int{1, 1}))
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", ana, 0})
			p := s.order[0]
			b := spawnBotOf(t, s, p, strikeHero, gamehost.BotOptions{Team: c.team}) // no armour: the amount lands whole (a Reinhardt took 60 - 5)
			s.drive(1, actor{p, steady(input{})})
			if c.sign > 0 { // a teammate at full health takes no heal: hurt him first
				v := s.a.m.combat.VitalsOf(b)
				v.Damage(120)
			}
			dx, dz := b.mover.Position[0]-p.mover.Position[0], b.mover.Position[2]-p.mover.Position[2]
			yaw := wrapYaw(int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))))
			s.drive(0.1, actor{p, steady(input{yaw: yaw, pitch: c.pitch})})
			before := healthOf(s, b)
			s.drive(0.05, actor{p, steady(input{buttons: 0x10, held: true, yaw: yaw, pitch: c.pitch})})
			for i := 0; i < 250 && !runsGraph(b, c.graph); i++ {
				s.drive(0.016, actor{p, steady(input{yaw: yaw, pitch: c.pitch})})
			}
			s.drive(0.2, actor{p, steady(input{yaw: yaw, pitch: c.pitch})})
			for _, inst := range b.bodyScript.Comp.Instances() {
				if inst.Graph == nil || inst.Graph.Index != c.graph {
					continue
				}
				amount := math.NaN()
				for _, v := range inst.Vars() {
					if v.ID == c.amount && v.Instance == inst.ID {
						amount = expr.ToFloat(v.Base(), math.NaN())
					}
				}
				got := healthOf(s, b) - before
				t.Logf("%s: amount var %d = %v, health %v -> %v", c.name, c.amount, amount, before, healthOf(s, b))
				if math.IsNaN(amount) || amount <= 0 {
					t.Fatalf("graph %X has no positive amount var %d (%v)", c.graph, c.amount, amount)
				}
				// the teammate also heals by himself: he stands in his spawn room, whose heal (0xC8E n35 ModifyHealth, amount 400 a
				// second, match/points.go roomHeal) is stock (pl10 probe: 80 -> 150 in 0.16 s), so his rise is at least the
				// amount, up to Genji's 200; the enemy loses the amount exactly
				if c.sign > 0 && got < min(amount, 200-before)-0.5 || c.sign < 0 && math.Abs(got+amount) > 0.5 {
					t.Errorf("health changed by %v, want %v", got, c.sign*amount)
				}
				if st := inst.NodeState(inst.Graph.Node(c.status)); st == nil || !st.Active {
					t.Errorf("status n%d (combat mod filter) not active", c.status)
				}
				return
			}
			t.Fatalf("the %s never ran graph %X", c.name, c.graph)
		})
	}
}

// Catches: Ana's dart dealing its damage too fast (user 2026-12-04: "too fast and instant"; the server gave 28 of its 70 at
// the hit, a whole update ahead, and all of it within 0.4 s). Retail's tooltip on the Overwatch wiki times the dart as 75
// over 0.592 s, [2.4, 7.2, 28.8, 28.8, 7.8] with [0.048, 0.192, 0.192, 0.16] s between: one frame's share at the hit, the
// next within 12 frames, then 12 frames apart, the rest at the Wait of 0.6 s that holds 0B95 n0 (nodes rateDue).
func TestAnasDartHurtsAsRetailsTicks(t *testing.T) {
	t.Parallel()
	var ana uint64
	for _, h := range testDeps(t).Spawnable.All() {
		if h.Name == "Ana" && !h.NPC {
			ana = h.GUID
		}
	}
	if ana == 0 {
		t.Skip("no Ana in the data")
	}
	library := floorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", ana, 0})
	p := s.order[0]
	b := spawnBotOf(t, s, p, strikeHero, gamehost.BotOptions{Team: gamehost.BotEnemy}) // no armour: the dart lands whole
	s.drive(1, actor{p, steady(input{})})
	dx, dz := b.mover.Position[0]-p.mover.Position[0], b.mover.Position[2]-p.mover.Position[2]
	yaw := wrapYaw(int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))))
	s.drive(0.1, actor{p, steady(input{yaw: yaw})})
	type drop struct {
		tick   int
		amount float64
	}
	var drops []drop
	tick, last := 0, healthOf(s, b)
	s.a.onTick = func() {
		tick++
		if now := healthOf(s, b); now < last-1e-6 {
			drops = append(drops, drop{tick, last - now})
			last = now
		}
	}
	s.drive(0.05, actor{p, steady(input{buttons: btnPrimary, held: true, yaw: yaw})})
	s.drive(1.5, actor{p, steady(input{yaw: yaw})})
	t.Logf("drops (tick, amount): %v", drops)
	if len(drops) < 4 {
		t.Fatalf("the dart hurt in %d steps %v, want its first frame's share, then 12-frame updates", len(drops), drops)
	}
	total := 0.0
	for _, d := range drops {
		total += d.amount
	}
	if math.Abs(total-70) > 0.5 {
		t.Errorf("the dart took %v in all, want 70", total)
	}
	if first := drops[0].amount; math.Abs(first-70*0.016/0.5) > 0.05 {
		t.Errorf("the hit took %v at once, want one frame's share (%v)", first, 70*0.016/0.5)
	}
	if gap := drops[1].tick - drops[0].tick; gap < 1 || gap > 12 {
		t.Errorf("the second step came %d ticks after the hit, want within 12", gap)
	}
	for i := 2; i < len(drops)-1; i++ {
		if gap := drops[i].tick - drops[i-1].tick; gap != 12 {
			t.Errorf("step %d came %d ticks after the last, want 12: %v", i, gap, drops)
		}
	}
	if end := drops[len(drops)-1].tick - drops[0].tick; end < 30 {
		t.Errorf("the dart was spent %d ticks after the hit, want about the Wait's 0.6 s (37)", end)
	}
}
