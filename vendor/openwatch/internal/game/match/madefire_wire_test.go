// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
)

// madeVolley is a made body's weapon volley that has begun on the server, and whether the client holds it on.
type madeVolley struct {
	graph  int
	state  *runtime.State
	client bool
}

// madeVolleys are the body's begun weapon volleys (remote STUStatescriptStateWeaponVolley states), each with what the view holds.
func madeVolleys(view *clientview.Client, e *entities.Entity) []madeVolley {
	var out []madeVolley
	for _, inst := range e.Script().Comp.Instances() {
		for _, node := range inst.Graph.RemoteStates() {
			s := inst.MadeState(node.State)
			if node.Class != "STUStatescriptStateWeaponVolley" || s == nil || s.Counter == 0 {
				continue
			}
			out = append(out, madeVolley{inst.Graph.Index, s, view.State(e.ID, inst.Graph.Index, node.State)})
		}
	}
	return out
}

// Catches (live, Storm Rising: "shoot but do not", a flash at the muzzle with no tracer and no sound; a unit he killed went on
// firing): a made unit's weapon volley was told on to every client from its first begin for the rest of the unit's life
// (entities.Entity.HoldVolleys over observers.Replica), so the client's copy of the Trooper's rifle (0x102E state 23) stayed on
// between its bursts and after its death. Now the client holds it on while the server's is on and through the frame of its last
// shot records, and off after; the shots still reach the client as shot records. Storm Rising, one player as Genji (god mode),
// a Trooper made 12 m off that fires at him; he kills it with his shuriken by commands. The client acknowledges what it gets.
func TestAMadeUnitsVolleyIsOnAtItsClientOnlyWhileItFires(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	p := players[0]
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.stormToPlay(players)
	view := viewOf(t, a, p)
	box := a.boxes[p]
	a.onTick = func() {
		a.m.RemoteMovements(p) // the transport's call: the unit's body is seen from the frame after its create
		for _, u := range box.entities[box.acked:] {
			if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
				s.Arrived(u.ChunkLast)
			}
		}
		box.acked = len(box.entities)
	}
	at := p.feet()
	unit := a.stormMake(guidname.HeroTrooper, [3]float64{at[0] + 12, at[1], at[2]}, at)
	if unit == nil {
		t.Fatal("no Trooper")
	}
	on, offAfter, offWhileFiring, records := 0, 0, 0, 0
	read := len(box.entities)
	for end := a.now + 6; a.now < end; {
		a.step()
		for ; read < len(box.entities); read++ {
			if u := box.entities[read]; u.Entity == unit.ID && u.Ch2 != nil {
				records++
			}
		}
		for _, v := range madeVolleys(view, unit) {
			switch {
			case v.client:
				on++
			case v.state.Active:
				offWhileFiring++
			case on > 0:
				offAfter++
			}
		}
	}
	if on == 0 || records == 0 || offAfter == 0 {
		t.Fatalf("in 6 s of the Trooper's fire its client held a volley on %d ticks, off after %d, off while it fired %d; shot records %d",
			on, offAfter, offWhileFiring, records)
	}
	for end := a.now + 30; a.now < end && !unit.Died(); {
		chest := a.unitFeet(unit)
		chest[1] += 1.2
		yaw, pitch := aimAt(eyeOf(p), chest)
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: handFire,
			Yaw: wrapYaw(int(math.Round(yaw))), Pitch: int(math.Round(pitch))}})
		a.step()
	}
	if !unit.Died() {
		t.Fatal("the Trooper did not die in 30 s of fire")
	}
	a.run(1)
	for _, v := range madeVolleys(view, unit) {
		if v.client {
			t.Errorf("1 s after the Trooper's death its client holds its volley %04X state %d on (on the server: %v)", v.graph, v.state.Index, v.state.Active)
		}
	}
}
