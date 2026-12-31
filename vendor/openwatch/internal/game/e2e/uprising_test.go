// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"fmt"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
)

// Uprising's case (docs/UPRISING.md): the generic mission run (playMission) ends a minute after the bodies come, which on Uprising is
// before the mission plays (a pick gives the body at once in its hero select). This run goes on until the clients have the
// mission's first Null Sector units (bodies of NPC hero records, made by the wave graph 0xD1C), then fights among them, so every
// datagram of the mission's first wave is checked against what the client accepts.

const (
	uprisingUnitsWait = 300.0 // seconds the run waits for the first unit: the movie, the hero select's countdown, the first wave
	uprisingFight     = 60.0  // seconds the players fire among the units
)

// Catches: an Uprising match whose units never reach the clients, or reach them in a form the client refuses.
func TestUprisingEndToEnd(t *testing.T) { uprisingEndToEnd(t, guidname.ModeUprising) }

// Catches: the same for the mission with every hero, whose clients see no opening movie and pick from every hero.
func TestUprisingAllHeroesEndToEnd(t *testing.T) { uprisingEndToEnd(t, guidname.ModeUprisingAllHeroes) }

func uprisingEndToEnd(t *testing.T, mode uint64) {
	t.Helper()
	s := load(t)
	var h hosted
	for _, run := range hostedRuns(t, s) {
		if run.spec.ModeGUID == mode {
			h = run
		}
	}
	if h.spec.ModeGUID == 0 {
		t.Fatalf("Uprising's mode %X is not hosted", mode)
	}
	r := &run{hosted: h, s: s}
	err := r.begin(2)
	if err == nil {
		err = r.playUprising()
	}
	if r.srv != nil {
		r.srv.EndRecordings()
	}
	if r.replay != nil { // the detached server never ends the match's replay: its open .prp.part failed TempDir's cleanup on Windows
		r.replay.EndReplay(3 * time.Second)
	}
	rep := &report{run: r, err: err}
	rep.check(newDefinitions(t, s))
	summary := writeReports(t, reportDir(t), []*report{rep})
	if !rep.passed() {
		t.Errorf("%s: %s", rep.name, rep.firstFailure())
	}
	t.Logf("%s", summary)
}

// playUprising is playMission's entry (the map loaded, a story hero each, the skip held), then the wait for the first units and
// the fight among them.
func (r *run) playUprising() error {
	for _, g := range r.games {
		if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
			return err
		}
	}
	if err := r.until(1); err != nil {
		return err
	}
	for i, g := range r.games {
		g.sending = true
		r.pick(g, r.teamHero(g, i))
	}
	units := func() int {
		n := 0
		for _, seen := range r.games[0].World {
			if seen.Alive && seen.Create != nil {
				if body, ok := r.s.deps.Graphs.Bodies()[seen.Create.Definition]; ok && body.NPC {
					n++
				}
			}
		}
		return n
	}
	for until := r.seconds() + uprisingUnitsWait; r.seconds() < until && units() == 0; {
		for _, g := range r.games {
			if len(g.press) == 0 {
				r.press(g, jump, 60, "the skip (held)")
			}
		}
		if err := r.step(); err != nil {
			return err
		}
	}
	if units() == 0 {
		return fmt.Errorf("no Null Sector unit reached the client %.0f s in", r.seconds())
	}
	r.note("the client has %d Null Sector units %.0f s in", units(), r.seconds())
	mode := r.spec.ModeGUID
	world := r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
	r.walks = len(r.games) > 1
	next := r.seconds()
	for end := r.seconds() + uprisingFight; r.seconds() < end; {
		if r.seconds() >= next {
			for _, g := range r.games {
				r.press(g, fire, 30, "fire")
			}
			next += missionFireEvery
		}
		r.stroll(world)
		if err := r.step(); err != nil {
			return err
		}
	}
	r.note("the client has %d Null Sector units at the end", units())
	return r.leave(r.games[0])
}
