// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/eventlog"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// punchGraph is the graph whose three movement mods (states 42, 44 and 74) are server-only in the install, with the pin
// marker STUStatescriptStateSuppressMovementPrediction at state 67 (graph cache, decoder 30).
const punchGraph = 0xD06

// punchStates is a body that runs graph 0xD06 alone, with the instance's states the test turns on by hand.
func punchStates(t *testing.T) (*driver.BodyScript, *runtime.Instance) {
	t.Helper()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) { c.Initial = []int{punchGraph} })
	for _, inst := range b.Comp.Instances() {
		if inst.Graph.Index == punchGraph {
			return b, inst
		}
	}
	t.Fatalf("no instance of graph %#x", punchGraph)
	return nil, nil
}

// TestServerMovesFollowsTheServerOnlyMovementState: the owner is told its body's state only while a state of the server_move
// family whose node is server-only is on (the movement mod of 0xD06 state 42), and the frame after the last command run with
// it on is ServerMovedUntil; with no such state on nothing moves the body the client cannot predict.
func TestServerMovesFollowsTheServerOnlyMovementState(t *testing.T) {
	t.Parallel()
	b, inst := punchStates(t)
	if b.ServerMoves() || b.ServerMovedUntil() != 0 {
		t.Fatalf("before any state: ServerMoves %v, until %d; want false, 0", b.ServerMoves(), b.ServerMovedUntil())
	}
	mod := inst.State(42)
	if mod == nil || !mod.Node.ServerOnly {
		t.Fatalf("0xD06 state 42 is %+v; want the server-only movement mod", mod)
	}
	mod.Active = true
	if !b.ServerMoves() {
		t.Fatal("a server-only movement mod is on: ServerMoves false")
	}
	mod.Active = false
	if b.ServerMoves() {
		t.Fatal("no server-moved state on and no chunk built while one was: ServerMoves true")
	}
}

// TestServerMovesHoldsWhileThePinMarkerIsOn: a state of the server_position family (the pin marker, 0xD06 state 67, not
// server-only) holds the owner's body for the server's states, so the owner is corrected while it is on.
func TestServerMovesHoldsWhileThePinMarkerIsOn(t *testing.T) {
	t.Parallel()
	b, inst := punchStates(t)
	pin := inst.State(67)
	if pin == nil || pin.Node.Class != stuname.STUStatescriptStateSuppressMovementPrediction || pin.Node.ServerOnly {
		t.Fatalf("0xD06 state 67 is %+v; want the pin marker, not server-only", pin)
	}
	pin.Active = true
	if !b.ServerMoves() {
		t.Fatal("the pin marker is on: ServerMoves false")
	}
	pin.Active = false
	if b.ServerMoves() {
		t.Fatal("the pin marker is off: ServerMoves true")
	}
}

// TestTheMatrixLogNamesThePinMarkersWindow: with the matrix log on, the owner chunk that first sees the pin marker on writes a
// held begin with the command frame and the first that sees it off a held end, so a desync log can drop the client's
// move_noprediction rows inside the window (ds7: the client keeps no predicted mover record there). Not parallel: eventlog.On.
func TestTheMatrixLogNamesThePinMarkersWindow(t *testing.T) {
	b, inst := punchStates(t)
	var got []string
	eventlog.SetSink(func(l string) { got = append(got, l) })
	defer eventlog.SetSink(nil)
	was := eventlog.On
	eventlog.On = true
	defer func() { eventlog.On = was }()
	pin := inst.State(67)
	b.NoteServerMoves(1)
	pin.Active = true
	b.Frame = 100
	b.NoteServerMoves(2)
	b.Frame = 101
	b.NoteServerMoves(3)
	pin.Active = false
	b.Frame = 140
	b.NoteServerMoves(4)
	want := []string{"matrix: held begin class=" + stuname.STUStatescriptStateSuppressMovementPrediction + " frame=100", "matrix: held end class=" + stuname.STUStatescriptStateSuppressMovementPrediction + " frame=140"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestTheMatrixLogMarksAHeldEndTheServerCaused: a hold whose end a server-only node caused (Rocket Punch's hit, 0xD06 n161 ->
// n166 aborts n10 and the pin st67 under it) writes an "unpredicted" line beside its held end: the client does not end the pin
// itself, so it predicts the frames after the end with the pin still on (no record, move_noprediction) until it applies the
// chunk that carries the end. A hold the client ends itself writes no such line. Not parallel: eventlog.On.
func TestTheMatrixLogMarksAHeldEndTheServerCaused(t *testing.T) {
	b, inst := punchStates(t)
	var got []string
	eventlog.SetSink(func(l string) { got = append(got, l) })
	defer eventlog.SetSink(nil)
	was := eventlog.On
	eventlog.On = true
	defer func() { eventlog.On = was }()
	pin := inst.State(67)
	pin.Active = true
	b.Frame = 100
	b.NoteServerMoves(1)
	pin.Active = false
	b.Frame = 108
	b.NoteServerMoves(2) // the client's own end: no mark
	pin.Active = true
	b.Frame = 130
	b.NoteServerMoves(3)
	b.NoteServerAbort(140)
	pin.Active = false
	b.Frame = 140
	b.NoteServerMoves(4)
	want := []string{"matrix: held begin class=STUStatescriptStateSuppressMovementPrediction frame=100", "matrix: held end class=STUStatescriptStateSuppressMovementPrediction frame=108",
		"matrix: held begin class=STUStatescriptStateSuppressMovementPrediction frame=130", "matrix: held end class=STUStatescriptStateSuppressMovementPrediction frame=140",
		"matrix: held end unpredicted class=STUStatescriptStateSuppressMovementPrediction frame=140"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// TestTheMatrixLogNamesAnUltimateCast: with the matrix log on, the frame whose run takes the ultimate charge (#342e) from its
// cost (#338e) to under it writes one ultimate line; a charge that only grows writes none. An ultimate with no Ability state
// (Death Blossom 0x44) shows its cast by this line alone. Not parallel: eventlog.On.
func TestTheMatrixLogNamesAnUltimateCast(t *testing.T) {
	b, _ := punchStates(t)
	var got []string
	eventlog.SetSink(func(l string) { got = append(got, l) })
	defer eventlog.SetSink(nil)
	was := eventlog.On
	eventlog.On = true
	defer func() { eventlog.On = was }()
	b.Comp.Set(338, expr.F32(2100))
	b.SetUltCharge(1000)
	b.Run(driver.Command{Frame: start + 1})
	b.SetUltCharge(2100)
	b.Run(driver.Command{Frame: start + 2})
	b.SetUltCharge(0)
	b.Run(driver.Command{Frame: start + 3})
	b.Run(driver.Command{Frame: start + 4})
	want := []string{"matrix: ultimate spent entity=2684354817 charge=0.0 cost=2100.0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestATeleportOfTheBodyIsAServerMove: the client runs TeleportTo as the base action, which moves nothing, so a teleport of the
// body in a command frame has the owner corrected from that frame on (ServerMovedUntil is the frame after it).
func TestATeleportOfTheBodyIsAServerMove(t *testing.T) {
	t.Parallel()
	b, _ := punchStates(t)
	if _, err := b.Frames(); err != nil { // an owner reads the frames (none before the body's create arrived)
		t.Fatal(err)
	}
	b.World.ServerMoves = true
	b.World.Origin = &expr.Vec3{}
	if !b.World.Teleport(entityID, expr.Vec3{X: 3}) {
		t.Fatal("the body's own world did not take the teleport")
	}
	b.Run(driver.Command{Frame: start + 1})
	if !b.ServerMoves() || b.ServerMovedUntil() != start+2 {
		t.Fatalf("after a teleport in frame %d: ServerMoves %v, until %d; want true, %d", start+1, b.ServerMoves(), b.ServerMovedUntil(), start+2)
	}
}

// TestATeleportOfAScriptWithNoOwnerCountsForItsRunAlone: a script whose owner frames nobody asks for (a training bot's, a made
// entity's) builds no owner chunk to end the teleport's server move, so the move counts for the run it happened in and the
// later runs neither hold ServerMoves nor push ServerMovedUntil on, where both held for good.
func TestATeleportOfAScriptWithNoOwnerCountsForItsRunAlone(t *testing.T) {
	t.Parallel()
	b, _ := punchStates(t)
	b.World.ServerMoves = true
	b.World.Origin = &expr.Vec3{}
	if !b.World.Teleport(entityID, expr.Vec3{X: 3}) {
		t.Fatal("the body's own world did not take the teleport")
	}
	b.Run(driver.Command{Frame: start + 1})
	if b.ServerMovedUntil() != start+2 {
		t.Fatalf("after a teleport in frame %d: until %d, want %d", start+1, b.ServerMovedUntil(), start+2)
	}
	for f := start + 2; f <= start+4; f++ {
		b.Run(driver.Command{Frame: f})
	}
	if b.ServerMoves() || b.ServerMovedUntil() != start+2 {
		t.Fatalf("three runs on: ServerMoves %v, until %d; want false, %d", b.ServerMoves(), b.ServerMovedUntil(), start+2)
	}
}

// TestATeleportOfTheBodyIsAJump: the match raises the body's break counter once for a teleport the client does not run
// (TakeJump, mover.Discontinue), so the owner's client cuts to the destination instead of fading a re-simulated correction in.
func TestATeleportOfTheBodyIsAJump(t *testing.T) {
	t.Parallel()
	b, _ := punchStates(t)
	b.World.ServerMoves = true
	b.World.Origin = &expr.Vec3{}
	b.Run(driver.Command{Frame: start + 1})
	if b.TakeJump() {
		t.Fatal("a frame with no teleport is a jump")
	}
	if !b.World.Teleport(entityID, expr.Vec3{X: 3}) {
		t.Fatal("the body's own world did not take the teleport")
	}
	b.Run(driver.Command{Frame: start + 2})
	if !b.TakeJump() || b.TakeJump() {
		t.Fatal("a teleport is not taken as one jump")
	}
}
