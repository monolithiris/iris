// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

const deathReelGraph, deathReelState = 0x1CB, 2

func TestDeathKillCamDefersViewPossessionUntilTheReelEnds(t *testing.T) {
	a, killer, victim, view := deathKillCamBench(t)
	body := victim.body
	if !a.m.combat.Kill(victim, killer) {
		t.Fatal("victim did not die")
	}
	liveAcked(a, 5, killer, victim)
	if !view.State(body, deathReelGraph, deathReelState) || expr.Int(view.Var(body, deathReelGraph, killCamIDVar)) <= 0 {
		t.Fatal("the victim has no active death reel")
	}

	box := a.boxes[victim]
	start := len(box.entities)
	checkViews := func(want ...uint32) {
		t.Helper()
		var got []uint32
		for _, update := range box.entities[start:] {
			if update.Entity != victim.entity || update.Op != world.OpUpdate || box.records[update] == nil {
				continue
			}
			components, err := servertest.ReadUpdate(box.records[update])
			if err != nil {
				t.Fatal(err)
			}
			if target, ok := components.Uint(44, 1); ok {
				got = append(got, uint32(target))
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("view targets sent = %08X, want %08X", got, want)
		}
		start = len(box.entities)
	}

	possession := matchPossessions{m: a.m}
	possession.Release(body, victim.held.view, false)
	possession.Possess(body, killer.body, false, false)
	liveAcked(a, .1, killer, victim)
	checkViews()
	possession.Release(body, killer.body, false)
	liveAcked(a, .1, killer, victim)
	checkViews()
	if !view.State(body, deathReelGraph, deathReelState) {
		t.Fatal("the reel stopped before both view changes")
	}

	a.m.controllerRespawn(victim, nodes.RespawnRequest{Controller: victim.entity, Targets: []uint32{body}, InPlace: true})
	a.live(.1, killer, victim)
	checkViews()
	if !killCamStopped(view, body) {
		t.Fatal("the client did not receive the end of the reel")
	}
	liveAcked(a, .5, killer, victim)
	checkViews(body)
}

// TestDeathKillCamKeepsThePendingViewThroughAControlChange: a component 44 sent mid-reel for a pet's take or release
// (sendSlots) names the view the client was last told, not the death camera's pending one, which stays pending for
// settlePossessions. Catches: a pet take mid-reel moving the victim's camera to the killer before the reel ends.
func TestDeathKillCamKeepsThePendingViewThroughAControlChange(t *testing.T) {
	a, killer, victim, view := deathKillCamBench(t)
	body := victim.body
	if !a.m.combat.Kill(victim, killer) {
		t.Fatal("victim did not die")
	}
	liveAcked(a, 5, killer, victim)
	if !view.State(body, deathReelGraph, deathReelState) {
		t.Fatal("the victim has no active death reel")
	}
	box := a.boxes[victim]
	start := len(box.entities)
	possession := matchPossessions{m: a.m}
	possession.Release(body, victim.held.view, false)
	possession.Possess(body, killer.body, false, false)
	a.m.sendSlots(victim, nil) // a pet's take or release while the reel plays
	liveAcked(a, .1, killer, victim)
	var got []uint32
	for _, update := range box.entities[start:] {
		if update.Entity != victim.entity || update.Op != world.OpUpdate || box.records[update] == nil {
			continue
		}
		components, err := servertest.ReadUpdate(box.records[update])
		if err != nil {
			t.Fatal(err)
		}
		if target, ok := components.Uint(44, 1); ok {
			got = append(got, uint32(target))
		}
	}
	if !view.State(body, deathReelGraph, deathReelState) {
		t.Fatal("the reel stopped before the control change was checked")
	}
	if slices.Contains(got, killer.body) || len(got) == 0 {
		t.Errorf("view targets sent mid-reel = %08X, want the body's own view and not the killer %08X", got, killer.body)
	}
	if !victim.held.viewDirty || victim.held.view != killer.body {
		t.Errorf("the death camera's view %08X is no longer pending (dirty %v)", victim.held.view, victim.held.viewDirty)
	}
}

func TestDeathKillCamEndsBeforeTheVictimsOldBodyIsRemoved(t *testing.T) {
	for _, exit := range []string{"jump", "natural", "no commands", "disconnect"} {
		t.Run(exit, func(t *testing.T) {
			a, killer, victim, view := deathKillCamBench(t)
			old := victim.body
			if !a.m.combat.Kill(victim, killer) {
				t.Fatal("victim did not die")
			}
			liveAcked(a, 5, killer, victim)
			replay := expr.Int(view.Var(old, deathReelGraph, killCamIDVar))
			if !view.State(old, deathReelGraph, deathReelState) || replay <= 0 {
				t.Fatalf("viewer got no active kill cam: edges %v, reel %d", view.Edges(old, deathReelGraph, deathReelState), replay)
			}

			if exit == "jump" {
				victim.TakeCommands([]commands.Command{{Frame: commandsOf(victim) + 1, Buttons: commands.Jump, Subframe: commands.NoSubframe}})
				liveAcked(a, .2, killer, victim)
				if victim.body == old || view.Exists(old) || !killCamStopped(view, old) {
					t.Fatalf("Jump did not finish replay %d and respawn: body=%08X, old=%08X, spool edges %v", replay, victim.body, old, view.Edges(old, deathReelGraph, deathReelState))
				}
				return
			}

			box := a.boxes[victim]
			start := len(box.entities)
			missed := 0
			dropping := false
			countdown := victim.bodyScript.Comp.EntityVar(0x1792, false)
			if countdown == nil || expr.Float(countdown.Value()) <= 0 {
				t.Fatal("the old body has no live respawn countdown")
			}
			for i := 0; i < 13*63 && victim.body == old; i++ {
				if exit == "natural" && !dropping && expr.Float(countdown.Value()) < .1 {
					view.State(old, deathReelGraph, deathReelState)
					dropping = true
					pull := view.Pull
					view.Pull = func() []clientview.Sent {
						sent := pull()
						kept := sent[:0]
						for _, packet := range sent {
							u := packet.Update
							if u.Entity == old && u.Chunk != nil && !u.Resend {
								missed++
								continue
							}
							kept = append(kept, packet)
						}
						return kept
					}
				}
				a.live(.016, killer, victim)
				if victim.body != old {
					break
				}
				if dropping {
					continue
				}
				for _, u := range box.entities[box.acked:] {
					if receipt, ok := u.Stream.(interface{ Arrived(int) }); ok {
						receipt.Arrived(u.ChunkLast)
					}
				}
				box.acked = len(box.entities)
				start = len(box.entities)
			}
			if victim.body == old || a.m.combat.IsDead(victim) {
				t.Fatal("the server did not respawn the victim while the last replay frame was unacknowledged")
			}
			var stop *world.EntityUpdate
			for _, u := range box.entities[start:] {
				if u.Entity == old && u.Chunk != nil && u.Resend {
					stop = u
				}
			}
			if stop == nil || !view.Exists(old) || !killCamStopped(view, old) {
				t.Fatalf("old body %08X: stop=%v, exists=%v, spool edges %v", old, stop != nil, view.Exists(old), view.Edges(old, deathReelGraph, deathReelState))
			}
			applied := view.Entity(old).Applied
			last := applied[len(applied)-1].Frame
			if !last.Owner || last.Correction || last.Last != stop.ChunkLast {
				t.Fatalf("final body frame does not carry a plain owner stop: H=%v C=%v last=%d stop=%d", last.Owner, last.Correction, last.Last, stop.ChunkLast)
			}

			switch exit {
			case "natural":
				if missed == 0 {
					t.Fatal("the client missed no earlier owner deltas before it applied the terminal stop")
				}
				a.live(.1, killer, victim)
				if !view.Exists(old) {
					t.Fatal("the old body was removed while the stop frame was unacknowledged")
				}
				receipt := stop.Stream.(interface{ Arrived(int) })
				receipt.Arrived(stop.ChunkLast)
				if !view.Exists(old) {
					t.Fatal("the transport acknowledgement alone removed the old body")
				}
				victim.TakeCommands([]commands.Command{{Frame: commandsOf(victim) + 1, Subframe: commands.NoSubframe}})
				if !view.Exists(old) {
					t.Fatal("the first command after the receipt removed the old body")
				}
				a.live(.1, killer, victim)
				if view.Exists(old) || !view.Exists(victim.body) {
					t.Fatal("the old body survived a fresh command after the stop arrived")
				}
			case "no commands":
				a.recorded = map[*Player]bool{victim: true}
				a.run(1.1)
				if view.Exists(old) || stop.Resend {
					t.Fatal("the old body or stop frame survived the timeout without client commands")
				}
			case "disconnect":
				a.m.Leave(victim, "left")
				before := len(box.entities)
				stop.Stream.(interface{ Arrived(int) }).Arrived(stop.ChunkLast)
				a.run(.05)
				if len(box.entities) != before || stop.Resend {
					t.Fatal("a disconnected client was still queued replay cleanup")
				}
			}
		})
	}
}

func TestARegularBodyReplacementDoesNotWaitForReplayExit(t *testing.T) {
	for _, dead := range []bool{false, true} {
		name := "living"
		if dead {
			name = "before playback"
		}
		t.Run(name, func(t *testing.T) {
			a, killer, p, view := deathKillCamBench(t)
			old := p.body
			if dead {
				if !a.m.combat.Kill(p, killer) {
					t.Fatal("victim did not die")
				}
				liveAcked(a, 1, killer, p)
			}
			a.m.switchHero(p, p.hero)
			if old == p.body || view.Exists(old) || !view.Exists(p.body) {
				t.Fatal("a body replacement without an active reel did not retire its old body immediately")
			}
		})
	}
}

func deathKillCamBench(t *testing.T) (*bench, *Player, *Player, *clientview.Client) {
	t.Helper()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	a, players := deathmatchBench(t, 2, func(d *Deps) { d.Messages = codec })
	view := viewOf(t, a, players[1])
	liveAcked(a, 8, players...)
	a.onTick = func() {
		for _, p := range players {
			a.m.RemoteMovements(p)
		}
	}
	return a, players[0], players[1], view
}

func killCamStopped(view *clientview.Client, body uint32) bool {
	edges := view.Edges(body, deathReelGraph, deathReelState)
	return len(edges) > 1 && !edges[len(edges)-1].On
}

// TestDeathKillCamDropsTheViewOfAReleasedPet: a release mid-reel of the pet the client last looked through (Junkrat or an Echo
// copy killed while driving) names the own body as the view, not the pet being let go of. Catches (PR #382 review): the mid-reel
// 44 kept the last told view whatever it named.
func TestDeathKillCamDropsTheViewOfAReleasedPet(t *testing.T) {
	a, killer, victim, view := deathKillCamBench(t)
	body := victim.body
	if !a.m.combat.Kill(victim, killer) {
		t.Fatal("victim did not die")
	}
	liveAcked(a, 5, killer, victim)
	if !view.State(body, deathReelGraph, deathReelState) {
		t.Fatal("the victim has no active death reel")
	}
	possession := matchPossessions{m: a.m}
	possession.Release(body, victim.held.view, false)
	possession.Possess(body, killer.body, false, false)
	if !victim.seen.has(killer.body) {
		t.Fatal("the victim's client has not the entity standing in for the released pet")
	}
	victim.toldView = killer.body // the last 44 looked through an entity the player no longer holds: the released pet
	victim.held.view = 0          // the pending view is the own body's, so only the kept view could name another
	victim.held.viewDirty = true
	a.m.sendSlots(victim, nil)
	if victim.toldView != body {
		t.Errorf("the mid-reel 44 looked through %08X, want the own body %08X", victim.toldView, body)
	}
}
