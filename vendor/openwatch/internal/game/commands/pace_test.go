// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package commands

import "testing"

// A player's network drops for some seconds, then every datagram sent meanwhile comes at once, and play goes on. The newest
// command of the burst and every one after it are taken, and the server steps no more than the credit.
// Catches: the burst's oldest commands taking the whole credit (every command refused for 3.1 s in the live match of 2026-12-22), some
// refused of a burst the credit pays for (a dropout of 3.6 to 4.6 s), a gap charged for more frames than the server steps.
func TestTheCommandsAfterADropoutAreTaken(t *testing.T) {
	const step, credit = 65, 288
	for _, c := range []struct{ out, lost int }{ // ticks with nothing from the client; how many of the first commands never come
		{100, 0}, {223, 0}, {240, 0}, {271, 0}, {344, 0}, {344, 60}, {344, 145}, {344, 300}, {2000, 0}, {2000, 1900},
	} {
		p := Pace{Rate: 1, MaxStep: step, MaxCredit: credit, ClientLead: 16}
		var q Queue
		last, stepped := uint32(0), 0
		take := func(frame, tick int) bool {
			taken := q.Take([]Command{{Frame: uint32(frame)}}, func(c Command) bool { return p.Admit(c.Frame, tick) })
			for _, c := range taken {
				if last > 0 {
					stepped += min(int(c.Frame-last), step)
				}
				last = c.Frame
			}
			return len(taken) > 0
		}
		const begin = 1000
		for f := begin; f < begin+500; f++ {
			if !take(f, f) {
				t.Fatalf("%+v: command %d refused before the dropout", c, f)
			}
		}
		from, back := begin+500, begin+500+c.out
		stepped = 0
		newest, refused := false, 0
		for f := from + c.lost; f <= back; f++ {
			if newest = take(f, back); !newest {
				refused++
			}
		}
		if c.out+1+c.lost <= credit-16 && refused > 0 {
			t.Errorf("%+v: %d commands of the burst refused, though the credit %d pays for all of them", c, refused, credit)
		}
		if !newest {
			t.Errorf("%+v: the burst's newest command refused", c)
		}
		if stepped > credit {
			t.Errorf("%+v: the burst stepped %d frames, more than the credit %d", c, stepped, credit)
		}
		for f := back + 1; f < back+300; f++ {
			if !take(f, f) {
				t.Errorf("%+v: command %d refused, %d ticks after the dropout", c, f, f-back)
				break
			}
		}
	}
}

// A client that sends commands faster than real time gets no more than the credit and its rate, however old it says they are.
// Catches: the reserve for the newest commands letting old ones through for nothing.
func TestThePaceBoundsAClientBehindItsClock(t *testing.T) {
	p := Pace{Rate: 1, MaxStep: 65, MaxCredit: 288, ClientLead: 16}
	p.Admit(1000, 1000)
	taken, frame := 0, uint32(1001)
	for tick := 3000; tick < 3400; tick++ {
		for range 10 {
			if p.Admit(frame, tick) {
				taken++
				frame++
			}
		}
	}
	if most := 288 + 400*9/8 + 1; taken > most || taken < 400 {
		t.Errorf("%d commands taken in 400 ticks, want 400 to %d", taken, most)
	}
}

// A player whose commands came late for a while is on time again after a dropout: the burst's newest command and every one after it
// are taken. Catches: the lag learned before the dropout counted against the credit kept for the newest commands (the review of #604:
// every command refused for 0.9 s after the burst).
func TestAPlayerOnTimeAgainAfterADropoutHasNoCommandRefused(t *testing.T) {
	for _, late := range []int{25, 40, 80, 150, 300} {
		for _, out := range []int{100, 150, 200, 271, 344, 600} {
			p := Pace{Rate: 1, MaxStep: 65, MaxCredit: 288, ClientLead: 16}
			frame := 1000
			for ; frame < 1100; frame++ {
				p.Admit(uint32(frame), frame)
			}
			for range max(150, late) { // each command comes late ticks after its time
				p.Admit(uint32(frame), frame+late)
				frame++
			}
			back := frame + late + out // nothing comes until then, then all of it, up to the present
			newest := false
			for ; frame <= back; frame++ {
				newest = p.Admit(uint32(frame), back)
			}
			if !newest {
				t.Errorf("%d late, %d out: the burst's newest command refused", late, out)
			}
			for ; frame < back+300; frame++ {
				if !p.Admit(uint32(frame), frame) {
					t.Errorf("%d late, %d out: the command %d ticks after the burst refused", late, out, frame-back)
					break
				}
			}
		}
	}
}
