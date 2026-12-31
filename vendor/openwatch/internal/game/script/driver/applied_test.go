// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
)

// ackRig is a standing body whose chunks the test acknowledges by hand: each step runs a command (in a datagram of its own,
// unless the test gives the datagram's last frame) and builds the owner's frame of it. After commit
// 9dc94f71 (driver/applied_test.go).
type ackRig struct {
	t       *testing.T
	script  *driver.BodyScript
	unacked []int
}

func newAckRig(t *testing.T) *ackRig {
	script := loadFixture(t).body(t, guidname.HeroSoldier76, entityID, start)
	script.AssumeCreated()
	trees, err := script.SpawnFrames()
	if err != nil {
		t.Fatal(err)
	}
	script.Stream.Arrived(trees[0].ChunkLast)
	r := &ackRig{t: t, script: script}
	for i := 0; i < driver.SettleFrames+3; i++ { // past the first owner frame's settle: a chunk at every step from here
		r.step()
		r.ack()
	}
	return r
}

func (r *ackRig) step() { r.stepIn(0) }

// stepIn runs the next command, of a datagram whose last command frame is datagram (0: its own).
func (r *ackRig) stepIn(datagram int) {
	position := [3]float64{10, 0, 5}
	frame := r.script.Frame + 1
	r.script.Run(driver.Command{Frame: frame, Datagram: datagram, View: &driver.View{}, Position: &position})
	for _, u := range frames(r.t, r.script) {
		r.unacked = append(r.unacked, u.ChunkLast)
	}
}

// ack acknowledges every chunk built so far: the next step's datagram carries it.
func (r *ackRig) ack() {
	for _, last := range r.unacked {
		r.script.Stream.Arrived(last)
	}
	r.unacked = nil
}

// A chunk counts as applied at the last command frame of the datagram that acknowledged it (the client resolves what it
// wrote at the end of that datagram's last step; vm's ba77661b, MEASURED on the 2026-10-16 18:05 session), and a datagram that
// acknowledges two chunks applied each (vm's 9dc94f71); no acknowledgement yet, no apply frame.
func TestAChunkIsAppliedAtTheLastCommandOfTheDatagramThatAcknowledgedIt(t *testing.T) {
	t.Parallel()
	r := newAckRig(t)
	r.step()
	pair := r.script.Frame // its chunk is acknowledged by a datagram of two commands
	r.ack()
	r.stepIn(pair + 2)
	r.stepIn(pair + 2)
	r.step()
	older := r.script.Frame // the chunks of this frame and the next, acknowledged by one datagram
	r.step()
	r.ack()
	r.step()
	if _, ok := r.script.World.AppliedAt(r.script.Frame); ok {
		t.Errorf("the chunk of %d counts as applied before it was acknowledged", r.script.Frame)
	}
	for _, c := range []struct{ frame, want int }{{pair, pair + 2}, {older, older + 2}, {older + 1, older + 2}} {
		if got, ok := r.script.World.AppliedAt(c.frame); !ok || got.Frame != c.want {
			t.Errorf("the chunk of %d was applied at %+v (%v), want frame %d", c.frame, got, ok, c.want)
		}
	}
	var _ nodes.ChunkClock = r.script.World
}

// The apply frame is decided when the datagram that acknowledged a chunk ends two or more frames after the chunk's frame,
// and undecided (the frame after it is as likely) when it ends one frame after it (BodyWorld.AppliedAt: the client receives
// before it sends; vm's 9dc94f71, S75). A datagram that acknowledges two chunks gives each its own verdict. After
// commit 9dc94f71 (its test of the same name).
func TestAnAcknowledgementAFrameAfterTheChunkLeavesTheApplyFrameUndecided(t *testing.T) {
	t.Parallel()
	r := newAckRig(t)
	r.step()
	undecided := r.script.Frame // the chunk of this frame, acknowledged by the next datagram
	r.ack()
	r.step()
	r.step()
	decided := r.script.Frame // the chunk of this frame, acknowledged by the datagram after the next
	chunk := r.unacked
	r.unacked = nil
	r.step() // its datagram acknowledges nothing
	for _, last := range chunk {
		r.script.Stream.Arrived(last)
	}
	r.step()
	r.step()
	older := r.script.Frame // the chunks of this frame and the next, acknowledged by one datagram
	r.step()
	r.ack()
	r.step()
	for _, c := range []struct {
		frame int
		want  nodes.Applied
	}{
		{undecided, nodes.Applied{Frame: undecided + 1, Undecided: true}},
		{decided, nodes.Applied{Frame: decided + 2}},
		{older, nodes.Applied{Frame: older + 2}},
		{older + 1, nodes.Applied{Frame: older + 2, Undecided: true}},
	} {
		if got, ok := r.script.World.AppliedAt(c.frame); !ok || got != c.want {
			t.Errorf("the chunk of %d was applied at %+v (%v), want %+v", c.frame, got, ok, c.want)
		}
	}
	if r.script.ServerMoves() {
		t.Error("the owner is corrected though no evaluation read an undecided apply frame")
	}
}

// An evaluation that read an undecided apply frame (BodyWorld.CorrectUndecided) has the owner corrected (ServerMoves, the
// owner's decision D44) until the client acknowledged a chunk built after it; a body no evaluation marked is not corrected.
// After commit 9dc94f71 (its test of the same name).
func TestAnUndecidedApplyFrameCorrectsTheOwnerUntilTheClientHasTheChunkAfterIt(t *testing.T) {
	t.Parallel()
	for _, mark := range []bool{false, true} {
		r := newAckRig(t)
		if mark {
			r.script.World.CorrectUndecided(nodes.UndecidedCause{What: "a test's evaluation", Graph: -1, Node: -1})
		}
		r.step()
		marked := r.script.ServerMoves()
		r.step() // the chunk after the marked frame, not yet acknowledged
		held := r.script.ServerMoves()
		r.step()
		r.ack()
		r.step()
		r.step()
		r.ack()
		r.step()
		after := r.script.ServerMoves()
		if marked != mark || held != mark || after {
			t.Errorf("marked %v: corrected in the frame %v, until the acknowledgement %v, after it %v; want %v, %v, false", mark,
				marked, held, after, mark, mark)
		}
	}
}

// A body's owner frame goes as an acknowledgement (C = 0, no instance, no variable) when the frame changes nothing the client
// holds, and as C = 1 when it does: each C = 1 undoes the client's records and replays them, and its abort of a state the chunk
// turns off stamps the frame's start time, so a C = 1 at every frame took back the client's own end
// times (uppercut DD8 st3/st4 35528 vs 35520). An acknowledgement goes at most AckRun frames after the last chunk with data,
// and none once a later acknowledgement shows a chunk with data lost (the next frame resends its data as C = 1). After
// glorp-doom's owner frame acks.
func TestABodysUnchangedOwnerFrameGoesAsAnAcknowledgement(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	script := f.body(t, guidname.HeroSoldier76, entityID, start)
	script.AssumeCreated()
	c := f.client(t, guidname.HeroSoldier76)
	trees, err := script.SpawnFrames()
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range trees {
		c.apply(u)
		script.Stream.Arrived(u.ChunkLast)
	}
	// step runs a command and returns its owner frame's kind: 'C' (C = 1), '.' (an acknowledgement) or 'd' (C = 0 with data).
	step := func(buttons int, arrives bool) byte {
		t.Helper()
		position := [3]float64{10, 0, 5}
		script.Run(driver.Command{Frame: script.Frame + 1, Buttons: buttons, View: &driver.View{}, Position: &position})
		kind := byte(0)
		for _, u := range frames(t, script) {
			if !arrives {
				continue
			}
			fr := c.apply(u)
			if !fr.Owner {
				continue
			}
			switch {
			case fr.Correction:
				kind = 'C'
			case len(fr.Instances) == 0 && len(fr.EntityVars) == 0:
				kind = '.'
			default:
				kind = 'd'
			}
			script.Stream.Arrived(u.ChunkLast)
		}
		return kind
	}
	for range driver.SettleFrames + 10 {
		step(0, true)
	}
	var standing []byte
	for range 3 * driver.AckRun {
		standing = append(standing, step(0, true))
	}
	run, acks := 0, 0
	for _, k := range standing {
		if k == '.' {
			acks++
			run++
			if run > driver.AckRun {
				t.Fatalf("more than %d acknowledgements in a row: %s", driver.AckRun, standing)
			}
		} else {
			run = 0
		}
	}
	if acks < len(standing)*9/10 {
		t.Errorf("a standing body sent %d acknowledgements in %d frames, want most: %s", acks, len(standing), standing)
	}
	if k := step(1, true); k != 'C' {
		t.Errorf("the frame that fires went as %q, want C = 1", k)
	}
	for range driver.AckRun {
		step(0, true)
	}
	for range driver.AckRun { // the shots end
		step(0, true)
	}
	script.SetUltCharge(10)
	step(0, false) // the chunk with the charge never arrives
	step(0, true)  // its successor is acknowledged first, so the stream knows the chunk lost
	if k := step(0, true); k != 'C' {
		t.Errorf("the frame after a chunk with data was known lost went as %q, want C = 1 (the charge again)", k)
	}
}
