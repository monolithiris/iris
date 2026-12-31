// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

// pickOnScreen sends what a client sends when its player picks a hero on the screen the controller's graph opened.
func pickOnScreen(a *bench, p *Player, hero uint64) {
	a.m.GameMessage(p, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": uint32(p.entity)}, "+0x80": heroselect.PickBag(hero),
		"+0xA8": uint64(guidname.MessagePickHero), "+0xB0": screenInstance(p)}, a.now) // spelled out, not clientPick: the test checks clientPick
}

// A body the controller makes at its spawn point turns its owner's view to the point's facing: on Ilios in Control (0x66D, mode
// 0x17) each team's hero comes at a point of its room, and the match sends 25009 with the new body and the install's rotation of
// that point (a turn about the vertical: the quaternion is the point's own, up to its sign), since the client keeps its own view
// across a new body.
func TestASpawnedBodyTurnsItsOwnersViewToItsPointsFacing(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	players := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range players {
		a.spawn(p)
	}
	for _, p := range players {
		a.pick(p, chargeHero)
	}
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	sent := map[*Player]int{}
	for _, p := range players {
		sent[p] = len(a.boxes[p].sent)
	}
	for i := 0; i < 60*62 && (players[0].hero.GUID != chargeHero || players[1].hero.GUID != chargeHero); i++ {
		a.step()
	}
	for _, p := range players {
		if p.hero.GUID != chargeHero {
			t.Fatalf("%s plays %X after a minute, not the pick", p.name, p.hero.GUID)
		}
		var rotation [4]float64
		found := false
		for _, point := range a.m.modePlay.points {
			if [3]float64{point.Position.X, point.Position.Y, point.Position.Z} == p.spawn.position {
				rotation, found = point.Rotation, true
			}
		}
		if !found {
			t.Fatalf("%s came at %v, none of the install's points", p.name, p.spawn.position)
		}
		var turns []sentMessage
		for _, s := range a.boxes[p].sent[sent[p]:] {
			if s.id == messages.ViewTurnID {
				turns = append(turns, s)
			}
		}
		if len(turns) == 0 {
			t.Fatalf("%s's view is not turned at the spawn at %v", p.name, p.spawn.position)
		}
		turn := turns[len(turns)-1].value
		q, _ := turn["+0x78"].(jamcodec.Message)
		dot := 0.0
		for i, k := range []string{"+0x0", "+0x4", "+0x8", "+0xC"} {
			f, _ := q[k].(float32)
			dot += float64(f) * rotation[i]
		}
		if target, _ := turn["+0x88"].(jamcodec.Message); target["+0x0"] != uint64(p.body) || math.Abs(math.Abs(dot)-1) > 1e-4 {
			t.Errorf("%s's view turns %v at the spawn, want body %X and the point's rotation %v", p.name, turn, p.body, rotation)
		}
		if _, err := codec.Encode(messages.ViewTurnID, turn); err != nil {
			t.Errorf("the view turn does not encode: %v", err)
		}
	}
}

// The screen's pick that names no hero (an empty list at its parameter 0x5D: the take-back of the held pick) reaches the
// controller's graph as the unset hero; a pick of a hero, and a message that carries no 0x5D, are left as they are. After
// commit 488cc6c1 (controller.go controllerMessage).
func TestAPickWithNoHeroIsTheUnsetHero(t *testing.T) {
	t.Parallel()
	empty, err := driver.ReadBag(append([]byte{0, 0, 0, 0, 1, 0xC1, 0x5D, 0x40, 0x0A, 0x0C, 0x00}, make([]byte, 8)...))
	if err != nil {
		t.Fatal(err)
	}
	unsetEmptyPick(guidname.MessagePickHero, empty)
	if got, ok := empty.ByIDOK(heroselect.PickParam); !ok || got != (expr.Asset{}) {
		t.Errorf("an empty pick carries %v (%v), want the unset hero", got, ok)
	}
	picked, err := driver.ReadBag(heroselect.PickBag(strikeHero))
	if err != nil {
		t.Fatal(err)
	}
	unsetEmptyPick(guidname.MessagePickHero, picked)
	if got := picked.ByID[heroselect.PickParam]; got != (expr.Asset{GUID: strikeHero}) {
		t.Errorf("a pick carries %v, want its hero", got)
	}
	none := &runtime.Params{ByID: map[int]expr.Value{}}
	unsetEmptyPick(guidname.MessagePickHero, none)
	if _, ok := none.ByIDOK(heroselect.PickParam); ok {
		t.Error("a pick with no 0x5D was given one")
	}
}
