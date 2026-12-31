// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/messages"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// Catches: a jittery line moving a body unevenly although the clients lead by a frame (issue #682). A Soldier walks, his datagrams
// come up to a tick late at random, and the other game is shown his body with no delay (OW174_SHOWN_DELAY 0), so each record is
// where the server had him at its tick. With a command run when it comes, ticks go by with no step and with two; with
// OW174_COMMAND_LEAD 1, each is run at its frame's tick, and every tick has one step.
func TestAJitteryLineMovesABodyEvenlyWithALead(t *testing.T) {
	s := load(t)
	for _, c := range []struct {
		lead string
		even bool
	}{{"0", false}, {"1", true}} {
		t.Run("lead "+c.lead, func(t *testing.T) {
			none, two, ticks := jitterySteps(t, s, c.lead)
			t.Logf("lead %s: of %d ticks %d had no step and %d two", c.lead, ticks, none, two)
			if even := none == 0 && two == 0; even != c.even {
				t.Errorf("lead %s: of %d ticks %d had no step and %d two, want even %v", c.lead, ticks, none, two, c.even)
			}
		})
	}
}

// jitterySteps walks a body on a line that delays its datagrams by up to a tick, and counts its ticks with no step and with two.
func jitterySteps(t *testing.T, s setup, lead string) (none, two, ticks int) {
	t.Helper()
	deps := *s.deps
	was := deps.Settings.Body
	deps.Settings.Body = bodyscript.NewSettings(func(name string) string {
		switch name {
		case bodyscript.EnvCommandLead:
			return lead
		case bodyscript.EnvShownDelay:
			return "0"
		}
		return was.Text(name)
	})
	s.deps = &deps
	p := catalog.PracticeRange
	r := &run{s: s, hosted: hosted{name: "jitter", spec: gamehost.MapSpec{MapGUID: p.MapGUID, ModeGUID: p.ModeGUID, ModeName: p.ModeName, TeamSizes: p.TeamSizes, Practice: true}}}
	if err := r.begin(2); err != nil {
		t.Fatal(err)
	}
	if r.replay != nil {
		t.Cleanup(func() { r.replay.EndReplay(3 * time.Second) })
	}
	for _, g := range r.games {
		if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
			t.Fatal(err)
		}
		g.sending = true
	}
	if err := r.until(3); err != nil {
		t.Fatal(err)
	}
	r.pick(r.games[0], "Soldier: 76")
	r.pick(r.games[1], "Soldier: 76")
	if err := r.until(6); err != nil {
		t.Fatal(err)
	}
	walker, other := r.games[0], r.games[1]
	if lead == "1" {
		walker.hitch(1) // as the time dilation leads the client's clock there
		other.hitch(1)
	}
	random := rand.New(rand.NewPCG(1, 2))
	var late []byte
	var last [3]float64
	for i := range 150 {
		walker.command.Forward, walker.command.Yaw = 127, 32767 // back into the room: a wall is 3 m ahead
		r.tick++
		r.now += 0.016
		r.srv.TickAt(r.now)
		if late != nil { // it came just after its tick
			r.srv.HandleDatagram(late, walker.addr)
			late = nil
		}
		walker.take(r.net, r.tick)
		other.take(r.net, r.tick)
		if at, ok := r.placeOf(0); ok {
			if i > 20 { // at full speed
				ticks++
				switch step := math.Hypot(at[0]-last[0], at[2]-last[2]); { // a step of a run is 0.088 m
				case step < 0.04:
					none++
				case step > 0.13:
					two++
				}
			}
			last = at
		}
		mine, err := walker.answer()
		if err != nil {
			t.Fatal(err)
		}
		if random.IntN(2) == 0 {
			late = mine
		} else {
			r.srv.HandleDatagram(mine, walker.addr)
		}
		theirs, err := other.answer()
		if err != nil {
			t.Fatal(err)
		}
		r.srv.HandleDatagram(theirs, other.addr)
	}
	return none, two, ticks
}
