// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

const (
	multikillGraph    = 0x215
	multikillStimulus = 10122
	multikillPulser   = 21
	doubleKill        = 0x0EE000000000058A
)

// The client plays these announcements from the controller's stimulus and pulser.
func TestMultikillAnnouncementsReachTheOwner(t *testing.T) {
	t.Parallel()
	t.Run("Deathmatch", func(t *testing.T) {
		a, players := deathmatchBench(t, 4, nil)
		checkMultikillSpeaker(t, a.m)
		player := players[0]
		view := viewOf(t, a, player)
		a.ackDelay(player, 2, nil)
		a.run(0.5)
		for i, victim := range players[1:] {
			before := len(view.Entity(player.entity).Applied)
			a.m.combat.Kill(victim, player)
			a.run(0.2)
			checkMultikillPulse(t, view, player.entity, before, i+1)
		}
	})
	t.Run("Practice Range", func(t *testing.T) {
		testPracticeMultikill(t, 2, false)
	})
	t.Run("Practice Range with late ACK and a lost Double Kill chunk", func(t *testing.T) {
		testPracticeMultikill(t, pingTrip, true)
	})
}

func testPracticeMultikill(t *testing.T, trip int, loseDouble bool) {
	t.Helper()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	checkMultikillSpeaker(t, a.m)
	player := a.join(1, "Player", 0)
	sent := viewOf(t, a, player)
	view := sent
	lostChunk := 0
	var lose func(*world.EntityUpdate) bool
	if loseDouble {
		view = viewOf(t, a, player)
		pull := view.Pull
		view.Pull = func() []clientview.Sent {
			return slices.DeleteFunc(pull(), func(s clientview.Sent) bool {
				return lostChunk != 0 && s.Update.Entity == player.entity &&
					s.Update.Stream == player.controller.Stream && s.Update.ChunkLast == lostChunk
			})
		}
		lose = func(u *world.EntityUpdate) bool {
			if lostChunk != 0 || u.Entity != player.entity || player.controller == nil || u.Stream != player.controller.Stream {
				return false
			}
			instance := sent.Instance(player.entity, multikillGraph)
			for _, chunk := range sent.Entity(player.entity).Applied {
				if chunk.Frame.Last != u.ChunkLast || !chunk.Frame.Owner {
					continue
				}
				part := chunk.Frame.Instances[instance]
				if part != nil && part.States[multikillPulser].Payload["count"] == 1 {
					lostChunk = u.ChunkLast
					return true
				}
			}
			return false
		}
	}
	a.ackDelay(player, trip, lose)
	a.spawn(player)
	a.pick(player, strikeHero)
	a.run(3)
	checkMultikillPossession(t, a.boxes[player], player)
	killed := 0
	for _, bot := range a.m.bots {
		at := bot.Position
		at[1]++
		before := len(view.Entity(player.entity).Applied)
		hits := a.m.combat.Explode(player, at, func(d float64) float64 {
			if d < 0.5 {
				return 1e6
			}
			return 0
		}, 0.5)
		if hits == 0 || !bot.Dead {
			continue
		}
		killed++
		a.run(0.6)
		checkMultikillPulse(t, view, player.entity, before, killed)
		if killed == 3 {
			if loseDouble && lostChunk == 0 {
				t.Fatal("did not drop the Double Kill chunk")
			}
			return
		}
	}
	t.Fatalf("killed %d training bots, want 3", killed)
}

func checkMultikillSpeaker(t *testing.T, m *Match) {
	t.Helper()
	record, err := m.gameModeCreate(0)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := record.Bytes()
	create, err := servertest.ReadCreate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !create.Components.Has(114) {
		t.Fatal("the announcer's create lacks the master entity's component")
	}
	voices := m.deps.Comms
	set, ok := voices.SetOf(create.Definition)
	if !ok || !voices.Answers(set, doubleKill) || !voices.Answers(set, doubleKill+1) {
		t.Fatalf("the master entity's voice set %X lacks a multikill line", set)
	}
}

// 0215 n78 compares the local view with the body the controller controls.
func checkMultikillPossession(t *testing.T, box *testBox, player *Player) {
	t.Helper()
	var slots [3]uint64
	for _, update := range box.entities {
		raw := box.records[update]
		if update.Entity != player.entity || raw == nil {
			continue
		}
		var components servertest.Components
		var err error
		switch update.Op {
		case world.OpCreate:
			var create *servertest.Create
			create, err = servertest.ReadCreate(raw)
			if err == nil {
				components = create.Components
			}
		case world.OpUpdate:
			components, err = servertest.ReadUpdate(raw)
		}
		if err != nil {
			t.Fatal(err)
		}
		for i := range slots {
			if value, ok := components.Uint(44, i); ok {
				slots[i] = value
			}
		}
	}
	body := uint64(player.body)
	if body == 0 || slots != [3]uint64{body, body, body} {
		t.Fatalf("controller slots %X do not name its body %X", slots, body)
	}
}

func checkMultikillPulse(t *testing.T, view *clientview.Client, entity uint32, before, kills int) {
	t.Helper()
	instance := view.Instance(entity, multikillGraph)
	if instance == 0 {
		t.Fatal("the owner has no 0215 controller instance")
	}
	owner := view.Entity(entity)
	instances := 0
	for _, graph := range owner.Body.Instances {
		if graph == multikillGraph {
			instances++
		}
	}
	if instances != 1 {
		t.Fatalf("the owner has %d 0215 controller instances, want 1", instances)
	}
	for _, chunk := range owner.Applied[before:] {
		part := chunk.Frame.Instances[instance]
		if part == nil || !chunk.Frame.Owner {
			continue
		}
		state := part.States[multikillPulser]
		if !state.Active {
			continue
		}
		if kills == 1 {
			t.Fatal("the first kill produced a multikill pulse")
		}
		want := expr.Asset{GUID: doubleKill + uint64(kills-2)}
		if state.Payload["count"] == kills-1 && state.Payload["fresh"] == true && part.Vars[multikillStimulus].Value == want {
			return
		}
	}
	if kills > 1 {
		t.Fatalf("the owner got no fresh multikill pulse and stimulus for %d kills", kills)
	}
}
