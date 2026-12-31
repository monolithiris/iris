// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build glorpdoompending

// Ported from glorp-doom with the rest of doomfist_test.go; these need code main does not have yet (the build tag keeps them out
// of the build until it is ported).

package match

import (
	"openwatch/internal/game/guidname"

	"openwatch/internal/game/bots"
	"testing"

	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// PENDING (not Doomfist): the Sleep Dart's and the turret's rows of the live test of the same name. Main gives both a server
// projectile named in the shot record, after the frame; the turret on purpose (combat's FiredAs: a record naming no entity left
// the client a turret it never drew), so its row contradicts main, and the Sleep Dart's is open (Ana's volley, not checked here).
// An observer's client draws another body's SHOTS_ONLY shot from its shot record alone, in that volley state's own code:
// its tick and its end run the record pass, which plays every record of
// the state's key and activation as the shooter's own shot job, each projectile an entity of its own
// client. So it needs no entity and no ids, and one record a shot: two would draw the
// shot twice. A server entity that a record names would fly as one more projectile. Each volley here
// begins and ends its activation in the tick it shot; the client begins and ends it in the catch-up of the frame that
// carries its payload, so the record goes ahead of that frame, and the payload's volley counter, which
// keys the state there, is the record's. Three volleys of a projectile: the Hand Cannon (0D0A n5, its entity in #1752),
// Ana's Sleep Dart (0BDD n14, none kept) and Symmetra's turret (157E n30, thrown, a volley her client does not predict);
// before, the first gave the other client an entity and a record naming it after the frame, the second nothing. Her own
// client still gets the turret's create and a record naming it (a guard: whether the other clients' client plays the
// turret's record is not read, gap-thrown-entity-copies).
func TestAnObserverGetsEachShotsOnlyShotAsOneRecordAheadOfItsFrameOtherHeroes(t *testing.T) {
	for _, c := range []struct {
		name                  string
		hero                  uint64
		buttons, graph, state int
		least                 int  // shots in 90 commands
		owned                 bool // the owner's client gets a create and a record naming it, one a shot
	}{
		{"the Sleep Dart", guidname.HeroAna, 0x08 /* Ability1 */, 0xBDD, 6, 1, false},
		{"the turret", Symmetra, 0x08, 0x157E, 12, 1, true},
	} {
		game := practice([2]int{1, 1})
		a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game); d.Bots = &bots.Table{} })
		p, other := a.join(1, "Shooter", 0), a.join(2, "Target", 1)
		a.spawn(p)
		a.spawn(other)
		a.pick(p, c.hero)
		a.pick(other, reaper)
		a.run(1)
		here := p.mover.Position
		other.mover.Relocate([3]float64{here[0], here[1], here[2] + 5})
		a.run(0.2)
		inst := instanceOf(p, c.graph)
		if inst == nil {
			t.Fatalf("%s: the body has no instance of %04X", c.name, c.graph)
		}
		volley := inst.State(c.state)
		box, ownDone, done := a.boxes[other], 0, 0
		command := func(buttons int) {
			a.press(p, buttons, 1, 1, 0, 0)
			a.m.RemoteMovements(other) // the transport's call: the other client has the body from the frame after its create
			ack(a.boxes[p], &ownDone)
			ack(box, &done)
		}
		for range 30 {
			command(0)
		}
		if !a.m.combat.Observers().Has(other, p.body) {
			t.Fatalf("%s: the other client has no statescript of the body", c.name)
		}
		from, ownFrom := len(box.entities), len(a.boxes[p].entities)
		var shots []shotRead // each activation as the server's state has it
		counter := volley.Counter
		for range 90 {
			command(c.buttons)
			if volley.Counter != counter {
				counter = volley.Counter
				volleys := volley.H.(*nodes.WeaponVolley).Volleys & 0xFF
				shots = append(shots, shotRead{instance: inst.ID, state: volley.Index, activation: counter & 63, volleys: volleys})
			}
		}
		if len(shots) < c.least {
			t.Fatalf("%s: %d shots in 90 commands, want %d or more", c.name, len(shots), c.least)
		}
		dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
		client, err := dec.BodyForHero(c.hero)
		if err != nil {
			t.Fatal(err)
		}
		type at struct{ index, volleys int }
		framed := map[int]at{} // an activation -> the first frame of the body that carries it, and its volley counter
		var recordAt []int     // each record's place among the updates, and what it reads
		var read []shotRead
		creates := 0
		for i, u := range box.entities {
			if i >= from && u.Op == world.OpCreate && u.Entity >= projectiles.SeenFirst && u.Entity < projectiles.SeenFirst+projectiles.SeenSpan {
				creates++ // the bots are off: nothing else is made there
			}
			if u.Entity != p.body {
				continue
			}
			if u.Chunk != nil { // every frame from the full one on, as the other client applies them
				raw, _ := u.Chunk.Bytes()
				frame, err := client.Apply(raw, u.Chunk.Len())
				if err != nil {
					t.Fatalf("%s: the other client cannot read the body's frame %d: %v", c.name, i, err)
				}
				if item := frame.Instances[inst.ID]; item != nil && i >= from {
					if st, ok := item.States[volley.Index]; ok {
						n, _ := st.Payload["counter"].(int)
						v, _ := st.Payload["volleys"].(int)
						if _, seen := framed[n&63]; !seen {
							framed[n&63] = at{i, v}
						}
					}
				}
			}
			if u.Ch2 != nil && i >= from {
				raw, _ := u.Ch2.Bytes()
				s, ok := readShot(raw)
				if !ok {
					t.Fatalf("%s: update %d: the body's ch2 holds no shot record of form 2", c.name, i)
				}
				recordAt = append(recordAt, i)
				read = append(read, s)
			}
		}
		if creates != 0 {
			t.Errorf("%s: the other client got %d server projectiles, want none", c.name, creates)
		}
		if len(read) != len(shots) {
			t.Errorf("%s: the other client got %d shot records for %d shots, want one a shot", c.name, len(read), len(shots))
			continue
		}
		for k, want := range shots {
			if read[k] != want {
				t.Errorf("%s: shot %d: the record reads %+v, want %+v (no ids)", c.name, k, read[k], want)
			}
			frame, ok := framed[want.activation]
			switch {
			case !ok:
				t.Errorf("%s: shot %d: no frame of the body carries activation %d", c.name, k, want.activation)
			case recordAt[k] > frame.index:
				t.Errorf("%s: shot %d: its record went at update %d, after the frame of its activation (%d)", c.name, k, recordAt[k], frame.index)
			case frame.volleys != want.volleys:
				t.Errorf("%s: shot %d: the frame keys the volley %d, the record %d", c.name, k, frame.volleys, want.volleys)
			}
		}
		if !c.owned {
			continue
		}
		owned, named := 0, 0
		for _, u := range a.boxes[p].entities[ownFrom:] {
			if u.Op == world.OpCreate && u.Entity >= projectiles.SeenFirst && u.Entity < projectiles.SeenFirst+projectiles.SeenSpan {
				owned++
			}
			if u.Entity == p.body && u.Ch2 != nil {
				raw, _ := u.Ch2.Bytes()
				if s, ok := readShot(raw); ok && s.ids {
					named++
				}
			}
		}
		if owned != len(shots) || named != len(shots) {
			t.Errorf("%s: the owner's client got %d creates and %d records with ids for %d shots, want one of each a shot", c.name, owned, named, len(shots))
		}
	}
}
