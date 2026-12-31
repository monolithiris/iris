// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

// Told: which changes of a frame the component did not come to by its own stepping.
//
// A driver that sends an entity whose owner does not predict it from input (a player's controller) has to split what
// changed in a frame. The component's own stepping the client may have predicted in the same way. What follows from
// something handed in from outside it cannot have: a game message, whoever sent it (the client's own pick is one), a
// variable the match sets, a change of a held message's sources. Those changes are told, however many graph steps lie
// between the cause and the change.
//
// Told spreads three ways:
//   - by events: a told event runs told, and whatever is posted during it is told (a watcher's Changed, a begin, a
//     check, a timer). A Changed or a Check that waits already becomes told.
//   - by states: one that begins told stays told until it ends, in its ticks and its deferred runs.
//   - by values: a tick or a deferred run that reads a variable with a fresh told change is told, with all it posts and
//     changes. Graph 0xC90 needs it: its polled Stack at position 21 copies DesiredHero to LockedHeroSelection.
//
// The driver listens through Component.Mark: true comes before a told run (the changes up to there were the stepping's),
// false after it.

type toldState struct {
	// running: RunFrame is at work; told: a told run is on
	running, told bool
	// ranFrame: the component has run a frame (RunFrame); a launch before its first frame begins in that frame
	ranFrame bool
	// toldFrame is the frame of the last told variable change plus 1, 0 for none
	toldFrame int
	// watching: a state's own run is on whose kind shows only in what it reads (runOwn); readTold: it read a told change
	watching, readTold bool
	// what a watched run posted, changed and began
	posted  []*Event
	changed []*Var
	began   []*State
	// gen counts everything that may change what a client holds (Generation)
	gen uint64
}

// Generation is a counter of what may change what a client holds: a variable, a state's begin or end, a stack link, an
// instance made or gone, a node run. Between two equal readings nothing changed, but for a payload that its class alters
// by itself: that is not counted and shows only at the next real look.
func (c *Component) Generation() uint64 { return c.gen }

// recent reports whether a stamp (a frame plus 1, 0 for none) is at most one frame old: the match writes between two
// frames, and its writes carry the earlier one's number.
func (c *Component) recent(at int) bool { return at != 0 && at >= c.Frame }

// underTold runs fn, as a told run when told says so and none is on yet.
func (c *Component) underTold(told bool, fn func()) {
	if told && !c.told {
		mark := func(on bool) {
			if c.Mark != nil {
				c.Mark(on)
			}
			c.told = on
		}
		mark(true)
		defer mark(false)
	}
	fn()
}

// runOwn runs a state's own work of a frame, its tick or its deferred run. When nothing settles beforehand whether that
// is told, the run is watched and judged by what it read.
func (c *Component) runOwn(s *State, fn func()) {
	told := s.Told || s.Polled
	if told || c.told || c.Mark == nil || !c.recent(c.toldFrame) || c.watching {
		c.underTold(told, fn)
		return
	}
	c.Mark(true)
	c.watching, c.readTold = true, false
	c.posted, c.changed, c.began = nil, nil, nil
	fn()
	if c.readTold {
		for i := range c.began {
			c.began[i].Told = true
		}
		for i := range c.posted {
			c.posted[i].Told = true
		}
		next := c.Frame + 1
		for i := range c.changed {
			c.changed[i].toldAt = next
		}
	}
	c.watching = false
	c.posted, c.changed, c.began = nil, nil, nil
	c.Mark(!c.readTold)
}

// noteChange stamps a variable's told change. A change outside RunFrame is always told: the match made it.
func (c *Component) noteChange(v *Var) {
	stepping := c.running && !c.told
	if stepping && c.watching {
		c.changed = append(c.changed, v)
	}
	if !stepping {
		c.toldFrame = c.Frame + 1
		v.toldAt = c.toldFrame
	}
}

// noteRead makes the watched run told when the variable it reads has a fresh told change.
func (c *Component) noteRead(v *Var) {
	if c.watching && c.recent(v.toldAt) {
		c.readTold = true
	}
}

// notePost keeps an event the watched run posts.
func (c *Component) notePost(e *Event) {
	if c.watching && !e.Told {
		c.posted = append(c.posted, e)
	}
}

// noteBegin gives a state that begins the kind of the run it begins in.
func (c *Component) noteBegin(s *State) {
	s.Told = c.told
	if c.watching {
		c.began = append(c.began, s)
	}
}
