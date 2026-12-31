// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// Shot Down (criterion 0x1C3D, D.Va's Defense Matrix 0x2CC n40) on the live street of 2026-11-22 (Eichenwalde, Quick Play card
// 0x6D): the mech at (19.5, 6.2, -73.5) by the wall, six passive enemy hero bots W/SW 8 m out, the matrix held facing them, the
// bots fire 150 ticks at her. Each shot the boxes (0x2CC n9) take raises the deflection event with what the shot would have done
// (m_out_ProjectileDamage #6584); n36 -> n37 -> n39 (mode playing) -> n41 add it to #7252, n42 meets the criterion at 1500, and
// the matrix's end (n43) sets #7252 back to 0. Soldier: 76's hitscan is taken by the boxes too (combat.deflectionOn) at its 19
// direct a bullet: six of them fill 1500 inside the matrix's 2 s. Six Pharah do not: only 12 rockets reach the boxes in the
// window and each counts its direct 40 (the 80 of its blast is not in the event), 480 in all.
func TestShotDownOnTheEichenwaldeStreetWithSoldierBots(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchCard(t, game, 0x6D, serverOnly(func(d *Deps) { d.Collision = library; d.Bots = &bots.Table{} }))
	s := &scene{t: t, a: a, frames: map[*Player]uint32{}, acked: map[*Player]int{}} // the mech's controls need the acked create
	p := a.join(1, "Alpha", 0)
	s.order = []*Player{p}
	a.spawn(p)
	a.pick(p, heroNamed(t, "D.Va"))
	for i := 0; i < 250*62 && !a.m.modePlay.playing; i++ {
		a.step()
	}
	a.run(1)
	for i := 0; i < 20 && p.handingOver(); i++ {
		s.drive(0.1, actor{p, steady(input{})})
	}
	if p.driven() == nil {
		t.Fatal("D.Va's controls never reached the mech")
	}
	mv, script := p.steered()
	mv.Relocate([3]float64{19.5, 6.2, -73.5})
	s.drive(0.3, actor{p, steady(input{})})
	var foes []*Player
	for i := range 6 {
		angle := (200 + float64(i)*12) * math.Pi / 180
		at := [3]float64{19.5 + 8*math.Sin(angle), 6.2, -73.5 + 8*math.Cos(angle)}
		info, err := a.m.SpawnBot(p, guidname.HeroSoldier76, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true, Place: &gamehost.BotPlace{At: &at}})
		if err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 600 && len(foes) == i; j++ {
			for _, b := range a.m.heroBots() {
				if b.entity == info.Entity && b.hasBody {
					foes = append(foes, b)
				}
			}
			s.drive(0.016, actor{p, steady(input{})})
		}
	}
	if len(foes) != 6 {
		t.Fatalf("%d of 6 Soldier bots have bodies", len(foes))
	}
	var cx, cz float64
	for _, b := range foes {
		cx, cz = cx+b.mover.Position[0]/6, cz+b.mover.Position[2]/6
	}
	yaw := int(math.Atan2(cx-mv.Position[0], cz-mv.Position[2]) * 32768 / math.Pi)
	matrix := input{held: true, buttons: btnSecondary, yaw: yaw}
	s.drive(0.3, actor{p, steady(matrix)})
	if len(script.DeflectBoxes()) == 0 {
		t.Fatal("the held Defense Matrix has no boxes")
	}
	a.m.TakeProgress()
	most := 0
	a.onTick = func() { most = max(most, expr.ToInt(compVar(script.Comp, 7252), 0)) }
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichEnemy, All: true}, Buttons: 1, Ticks: 150}); err != nil {
		t.Fatal(err)
	}
	s.drive(2.2, actor{p, steady(matrix)})
	met := false
	for _, pr := range a.m.TakeProgress() {
		for _, id := range pr.Criteria {
			met = met || id == 0x0D80000000001C3D
		}
	}
	if most < 1500 || !met {
		t.Fatalf("the matrix took %d of the bots' damage (#7252 at its most), Shot Down met %v: want 1500 and the criterion", most, met)
	}
}
