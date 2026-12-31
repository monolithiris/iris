// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// A chunk that will never reach the client tells its stream so (Lost), so that a wait for that chunk's own acknowledgement
// (driver.Stream.Watch: a controller's C = 1) ends on it and never on a timer shorter than the round trip: a delta a newer one
// replaced while it waited, whole or in parts, and a lost datagram's record that is not sent again. A record that is sent
// again is not lost.
func TestAChunkThatNeverArrivesIsToldLost(t *testing.T) {
	t.Run("replaced while it waits", func(t *testing.T) {
		for _, long := range []bool{false, true} {
			s := driver.NewStream(1)
			c := loggingClient()
			first := deltaOf(1, s, 1)
			if long {
				first = longDelta(1, s, 1)
			}
			s.Watch(1)
			c.QueueEntities([]*world.EntityUpdate{first})
			c.QueueEntities([]*world.EntityUpdate{deltaOf(1, s, 2)})
			if f := s.Fate(1); f != driver.FateLost {
				t.Errorf("in parts %v: the replaced chunk's fate is %d, want lost", long, f)
			}
		}
	})
	t.Run("its datagram lost", func(t *testing.T) {
		s, again := driver.NewStream(1), driver.NewStream(2)
		c := loggingClient()
		c.inFlight = map[uint32]*inFlight{}
		delta, full := deltaOf(1, s, 7), deltaOf(2, again, 3)
		full.Resend = true
		s.Watch(7)
		again.Watch(3)
		c.inFlight[5] = &inFlight{records: []*world.EntityUpdate{delta, full}}
		c.flightOrder = []uint32{5}
		c.acked(6, 0) // the client's newest is 6, and 5 is not in its bits
		if f := s.Fate(7); f != driver.FateLost {
			t.Errorf("the delta's fate is %d, want lost", f)
		}
		if f := again.Fate(3); f != driver.FateOnItsWay {
			t.Errorf("the full frame that goes again: fate %d, want on its way", f)
		}
		if len(c.entities) != 1 || c.entities[0] != full {
			t.Errorf("%d records go again, want the full frame alone", len(c.entities))
		}
	})
	t.Run("its datagram arrived", func(t *testing.T) {
		s := driver.NewStream(1)
		c := loggingClient()
		c.inFlight = map[uint32]*inFlight{}
		s.Watch(7)
		c.inFlight[5] = &inFlight{records: []*world.EntityUpdate{deltaOf(1, s, 7)}}
		c.flightOrder = []uint32{5}
		c.acked(6, 1)
		if f := s.Fate(7); f != driver.FateArrived {
			t.Errorf("fate %d, want arrived", f)
		}
	})
}
