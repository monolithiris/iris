// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

const floorIsLavaCriterion = 0x0D80000000001C47

// The Floor Is Lava (Lúcio, criterion 1C47) is graph 0x263 n34: each Eliminated (0x93) of a playing match (#7059, n36) whose
// victim passes the enemy filter (n33) and that is the killing blow (#1798, n35) adds one to #6966 (n38) when #8782 > 0 (n31);
// at 3 (n40) n37 sends the criterion. #8782 is a ChaseVar of the switch n54 on the wall flag #1204 (TrackMovement's
// WallContact): toward 1 at 1 a second while he touches a wall (from at least 0.3, n56), toward 0 at 1 a second off it (n57).
// So a kill counts on the wall and for as long after it as #8782 takes to run down (up to a second after a ride of 0.7 s or
// more), and #6966 is reset only by his death (0x3E, n41 -> n39): the three kills need not come in one ride. A kill on the
// ground or in a plain jump counts nothing: the live tries of 2026-11-22 (round 23) ran along the ride axis, parallel to the
// wall, and jumped; the input replay of that match has #1204 never set, and their three kills in 0.4 s met nothing.
func TestTheFloorIsLavaCountsKillsOnTheWallAndJustAfterIt(t *testing.T) {
	s, l := luScene(t)
	var foes []*Player
	for i := range 4 {
		info, err := s.a.m.SpawnBot(l, guidname.HeroSoldier76, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true,
			Place: &gamehost.BotPlace{At: &[3]float64{30 + 3*float64(i), 1, 30}}})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range s.a.m.heroBots() {
			if b.entity == info.Entity {
				foes = append(foes, b)
			}
		}
	}
	for i := 0; i < 10*62 && !allBodied(foes); i++ {
		s.a.step()
	}
	if len(foes) != 4 || !allBodied(foes) {
		t.Fatalf("%d bots with bodies", len(foes))
	}
	met := func() bool {
		for _, pr := range s.a.m.TakeProgress() {
			for _, id := range pr.Criteria {
				if id == floorIsLavaCriterion {
					return true
				}
			}
		}
		return false
	}
	kill := func(b *Player, when string) {
		t.Helper()
		if !s.a.m.combat.Kill(b, l) {
			t.Fatalf("%s: the kill was refused", when)
		}
		s.drive(luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true, buttons: luJump})})
	}
	s.a.m.TakeProgress()
	kill(foes[0], "on the ground") // before the run: #8782 is 0
	if v := compVar(l.bodyScript.Comp, 6966); expr.Float(v) != 0 {
		t.Fatalf("a kill on the ground counted: #6966 %v", v)
	}
	s.drive(112*luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true})})
	for i := 0; i < 90; i++ { // jump held into the wall: the ride
		s.drive(luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true, buttons: luJump})})
	}
	if !luRiding(l) {
		t.Fatalf("Lúcio is not on the wall: block %+v", l.mover.ClimbBlock())
	}
	kill(foes[1], "on the wall")
	kill(foes[2], "on the wall")
	if met() {
		t.Fatal("the criterion came after two kills")
	}
	for i := 0; i < 30 && luRiding(l); i++ { // let go: he jumps off
		s.drive(luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true})})
	}
	s.drive(0.3, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true})})
	if luRiding(l) || expr.Truthy(compVar(l.bodyScript.Comp, 1204)) {
		t.Fatal("Lúcio is still on the wall")
	}
	kill(foes[3], "0.3 s off the wall")
	if !met() {
		t.Fatalf("no criterion after two kills on the wall and one 0.3 s off it: #6966 %v, #8782 %v",
			compVar(l.bodyScript.Comp, 6966), compVar(l.bodyScript.Comp, 8782))
	}
}
