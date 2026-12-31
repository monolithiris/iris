// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// At two or three ticks between the datagrams (server.EnvSendEvery) each client still gets its owner acks and the mode entity's
// frames, once each and in the datagrams only: nothing of them is queued on a tick that sends none (it would go beside the next
// datagram's and only cover it), a datagram carries at most one owner ack and one mode frame, the mode entity's chunks follow
// each other, and every datagram acknowledges the newest command frame (ownerAck's CmFD). Retribution's controller is the
// hand-written one (its line-up), whose owner acks ownerAck sends; the others' run from their graphs (controllerFromGraph).
func TestFramesEveryFewTicksGoOnceADatagram(t *testing.T) {
	t.Parallel()
	hybrid, ok := testDeps(t).Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "Hybrid", false, []int{1, 1})
	if !ok {
		t.Fatal("King's Row (hybrid) is not in the map list")
	}
	for _, c := range []struct {
		name  string
		bench func() (*bench, []*Player)
		acks  bool // the players' owner acks come from ownerAck
	}{
		{"King's Row (hybrid)", func() (*bench, []*Player) {
			a := newBenchWith(t, hybrid, nil)
			players := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
			for _, p := range players {
				a.spawn(p)
			}
			return a, players
		}, false},
		{"Uprising", func() (*bench, []*Player) {
			a, p := earlierUprisingBench(t)
			return a, []*Player{p}
		}, false},
		{"Retribution", func() (*bench, []*Player) {
			a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
			return a, []*Player{p}
		}, true},
	} {
		for _, every := range []int{2, 3} {
			a, players := c.bench()
			a.every = every
			seen, lastMode, acks, modes := map[*Player]int{}, map[*Player]int{}, map[*Player]int{}, map[*Player]int{}
			arrive := func(p *Player) (ack, mode int) { // the datagram of what was queued since the last arrives
				box := a.boxes[p]
				for _, u := range box.entities[seen[p]:] {
					if u.Stream == any(p.script) && !u.Resend {
						ack++
					}
					if mr := p.modeRemote; mr != nil && u.Stream == any(mr.stream) {
						mode++
						if u.ChunkLast <= lastMode[p] {
							t.Errorf("%s, every %d, tick %d: %s's mode chunk ends at %d, after one that ended at %d", c.name, every, a.tick, p.name, u.ChunkLast, lastMode[p])
						}
						lastMode[p] = u.ChunkLast
					}
					if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
						s.Arrived(u.ChunkLast)
					}
				}
				seen[p] = len(box.entities)
				return ack, mode
			}
			for _, p := range players {
				arrive(p) // what the spawn sent
			}
			for range 20 * 62 {
				for _, p := range players {
					p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe}})
				}
				a.step()
				sends := a.tick%every == 0
				for _, p := range players {
					ack, mode := arrive(p)
					if !sends && ack+mode > 0 {
						t.Fatalf("%s, every %d: tick %d sends no datagram, yet %s was queued %d owner acks and %d mode frames", c.name, every, a.tick, p.name, ack, mode)
					}
					if ack > 1 || mode > 1 {
						t.Fatalf("%s, every %d, tick %d: %s's datagram has %d owner acks and %d mode frames", c.name, every, a.tick, p.name, ack, mode)
					}
					if sends && p.script.DataLast() > 0 && p.script.CMFD() < int(p.queue.LastFrame()) {
						t.Fatalf("%s, every %d, tick %d: %s's datagram acknowledges frame %d, not the newest %d", c.name, every, a.tick, p.name, p.script.CMFD(), p.queue.LastFrame())
					}
					acks[p] += ack
					modes[p] += mode
				}
			}
			for _, p := range players {
				t.Logf("%s, every %d: %s got %d owner acks and %d mode frames in 20 s", c.name, every, p.name, acks[p], modes[p])
				if modes[p] == 0 || c.acks && acks[p] == 0 {
					t.Errorf("%s, every %d: %s got %d owner acks and %d mode frames", c.name, every, p.name, acks[p], modes[p])
				}
			}
		}
	}
}

// A reel cut's window of the input history (dumpHistory) begins at the send rate of its first tick: the newest "every" line
// from before the window is held, as a hero's is.
func TestAHistoryWindowBeginsAtItsSendRate(t *testing.T) {
	h := inputHistory{keep: 10}
	h.add(5, map[string]any{"t": "every", "k": 5, "n": 2}, nil)
	h.add(7, map[string]any{"t": "every", "k": 7, "n": 3}, nil)
	h.add(30, map[string]any{"t": "dg", "k": 30}, nil)
	w := h.window(25, 30)
	if len(w) != 2 || w[0].fields["n"] != 3 || w[1].fields["t"] != "dg" {
		var got []map[string]any
		for _, l := range w {
			got = append(got, l.fields)
		}
		t.Fatalf("the window holds %v, want the rate 3, then the datagram", got)
	}
}
