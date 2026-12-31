// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// Catches: a respawned body whose values reach its owner's client two round trips after its create (the full frame waited for
// the create's acknowledgement, the first owner frame for the full frame's): the meter of the kept charge showed blank, the
// cannot-use symbol or the ready glow meanwhile (LIVE 2026-11-29: main showed it in 3 of 4 respawns). The client is pingTrip
// ticks away both ways: its acknowledgements come a trip after the send and its commands name the frame of a trip before. The
// chunks that go within a trip and two ticks of the create, less those the client skips, give it the kept #342e and the cost
// #338e.
func TestARespawnGivesItsClientTheKeptChargeWithinATrip(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Genji", "Mercy"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, a, b, drive := chargeScene(t, name)
			s.a.ackDelay(a, pingTrip, nil)
			box := s.a.boxes[a]
			sent, acks := len(box.entities), s.a.onTick
			s.a.onTick = func() {
				for ; sent < len(box.entities); sent++ { // the tick's datagram (scene.ack)
					if u := box.entities[sent]; u.Chunk != nil {
						if x, ok := u.Stream.(interface{ SentIn(int, int) }); ok {
							x.SentIn(u.ChunkLast, s.a.tick)
						}
					}
				}
				acks()
			}
			drive(0.5)
			_, sc := a.steered()
			sc.SetUltCharge(sc.UltCost() / 4)
			drive(0.1)
			s.a.recorded = map[*Player]bool{a: true} // A's commands are the lagged ones below
			lagged := func() {
				if frame := uint32(s.a.tick + 1 - pingTrip); a.lastCommand == nil || frame > a.lastCommand.Frame {
					a.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}})
				}
				s.drive(0.016, actor{b, steady(input{})})
			}
			old := a.bodyScript
			if !s.a.m.combat.Kill(a, b) {
				t.Fatal("the kill did not land")
			}
			for i := 0; i < 30*62 && (a.bodyScript == old || a.bodyScript == nil); i++ {
				lagged()
			}
			if a.bodyScript == old || a.bodyScript == nil {
				t.Fatal("no respawn")
			}
			kept, cost, body, stream := ultCharge(a.bodyScript), a.bodyScript.UltCost(), a.body, a.bodyScript.Stream
			created := -1
			for i, u := range box.entities {
				if u.Entity == body && u.Op == world.OpCreate {
					created = box.ticks[i]
				}
			}
			for i := 0; i < pingTrip+3; i++ {
				lagged()
			}
			d := &decode.Decoder{Codecs: s.a.m.deps.Encoder.Codecs, Graphs: s.a.m.deps.Graphs}
			client, err := d.BodyForHero(a.hero.GUID)
			if err != nil {
				t.Fatal(err)
			}
			for i, u := range box.entities {
				if u.Entity != body || u.Chunk == nil || box.ticks[i] > created+pingTrip+2 || stream.NeverArrives(u.ChunkLast) {
					continue
				}
				raw, err := u.Chunk.Bytes()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := client.Apply(raw, u.Chunk.Len()); err != nil {
					t.Fatalf("chunk [%d..%d] does not read: %v", u.ChunkFirst, u.ChunkLast, err)
				}
			}
			charge, ok := client.Vars[[2]int{0, 342}]
			if now := ultCharge(a.bodyScript); !ok || expr.Float(charge) < kept-1 || expr.Float(charge) > now+1 { // the passive charge goes on
				t.Fatalf("the client's #342e a trip and two ticks after the create (trip %d ticks): %v, want the kept %.1f to %.1f", pingTrip, charge, kept, now)
			}
			if got := expr.Float(client.Vars[[2]int{0, 338}]); got != cost {
				t.Errorf("the client's #338e %v, want the cost %.0f", client.Vars[[2]int{0, 338}], cost)
			}
		})
	}
}
