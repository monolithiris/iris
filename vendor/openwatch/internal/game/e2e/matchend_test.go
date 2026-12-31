// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stockcheck"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// The match to its end: one mode of each kind (the first hosted cell of the sweep's list whose mode has the kind's name) played
// by two idle players until the mode graph has ended the match, played its end (the sequencer's STUStatescriptActionEndMatch) and sent every game
// back to the menu (20304), then each game leaves (FIN), as the stock client does at the menu. Every e2e rule and the sweep's
// stock checks judge the run (match_running aside: the end is the point here).
//
// The end is reached through the mode graph itself: every few seconds the script gives the lobby's test command that sets the
// time the current phase has left (SetRemainingTime: the mode graph's own phase timer, which its stages count down), so each
// stage times out as the graph has it (assembly, setup, each round's attack, overtime) and the graph walks its own stages to its
// game over, its record (STUStatescriptActionRoundChangeEvent), the post-game cards and its end sequence (0x180A). A stage with no phase timer (a
// Control point held by nobody) is not shortened: such a mode reaches its end only by its own clock, or the cap.
//
// It runs only with OPENWATCH_MATCHEND=1 (one match at a time: memory). OPENWATCH_MATCHEND_ONLY keeps the kinds whose name holds
// the text, OPENWATCH_MATCHEND_CAP is the match seconds a run may take (default 1200), OPENWATCH_MATCHEND_OUT the reports'
// directory, OPENWATCH_MATCHEND_NATURAL=1 gives no test command (the mode's own clock: Escort ~12 min, kr3's live path). A run that does not reach the end, or breaks a rule, fails the test.

// matchEndKinds are the mode kinds by the names the queue cards give their modes.
var matchEndKinds = []string{"Assault", "Escort", "Hybrid", "Control", "Elimination", "Deathmatch", "Team Deathmatch", "Capture the Flag", "Junkenstein"}

func TestMatchToEnd(t *testing.T) {
	if os.Getenv("OPENWATCH_MATCHEND") == "" {
		t.Skip("the match-to-end runs with OPENWATCH_MATCHEND=1")
	}
	s := load(t)
	s.deps.Settings.NoAFK = true
	cells := sweepCells(t, s)
	capSeconds := 1200.0
	if v, err := strconv.ParseFloat(os.Getenv("OPENWATCH_MATCHEND_CAP"), 64); err == nil && v > 0 {
		capSeconds = v
	}
	dir := os.Getenv("OPENWATCH_MATCHEND_OUT")
	if dir == "" {
		dir = filepath.Join(reportDir(t), "matchend")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	defs := newDefinitions(t, s)
	src := gamedatatest.Source(t)
	stock := stockcheck.New(s.deps.Graphs, src.OfType(0x400))
	placeables := stockcheck.NewPlaceables(src)
	only := os.Getenv("OPENWATCH_MATCHEND_ONLY")
	var reports []*report
	for _, kind := range matchEndKinds {
		if only != "" && !strings.Contains(kind, only) {
			continue
		}
		i := slices.IndexFunc(cells, func(c sweepCell) bool {
			return c.why == "" && (c.mode == kind || kind == "Junkenstein" && strings.HasPrefix(c.mode, kind))
		})
		if i < 0 {
			t.Errorf("%s: no hosted cell", kind)
			continue
		}
		c := cells[i]
		r := &run{hosted: c.hosted, s: s}
		var err error
		func() {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("the run panicked: %v", p)
				}
			}()
			if err = r.begin(2); err == nil {
				err = r.playToEnd(capSeconds, objectiveKinds[kind])
			}
			for n := 2; err == nil && n <= matchEndGames(); n++ {
				r.note("match %d: the same accounts are matched again", n)
				if err = r.rematch(n); err == nil {
					err = r.playToEnd(r.seconds()+capSeconds, objectiveKinds[kind])
				}
			}
			if r.srv != nil {
				r.srv.EndRecordings()
			}
		}()
		rep := &report{run: r, err: err}
		rep.check(defs)
		for _, rl := range sweepRules(rep, stock, placeables) {
			if rl.name != "match_running" {
				rep.rules = append(rep.rules, rl)
			}
		}
		reports = append(reports, rep)
		t.Logf("%s: %.1f match s: %s %s", rep.name, r.seconds(), map[bool]string{true: "PASS", false: "FAIL"}[rep.passed()], rep.firstFailure())
		if !rep.passed() {
			t.Errorf("%s: %s", rep.name, rep.firstFailure())
		}
		kdir := filepath.Join(dir, kind)
		if err := os.MkdirAll(kdir, 0o755); err != nil {
			t.Fatal(err)
		}
		if r.log != nil {
			r.log.mu.Lock()
			var lines []string
			for _, line := range r.log.lines {
				if strings.Contains(line, "phase time set") {
					continue
				}
				if len(lines) < 3000*matchEndGames() && !strings.Contains(line, "[>>>]") && !strings.Contains(line, "[<<<]") && !strings.Contains(line, "27500") {
					lines = append(lines, line)
				}
			}
			r.log.mu.Unlock()
			_ = os.WriteFile(filepath.Join(kdir, "server_log_end.txt"), []byte(strings.Join(lines, "\n")), 0o644)
		}
		writeReports(t, kdir, []*report{rep})
		reports[len(reports)-1] = nil // the frames of a long match: free them before the next one
	}
}

// playToEnd loads the map, picks a hero for each game, and then shortens the mode graph's phase timer every 2 s until every game
// was sent back to the menu (20304) after the end of the match had been played; each game then leaves (FIN).
func (r *run) playToEnd(capSeconds float64, walk bool) error {
	for _, g := range r.games {
		if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
			return err
		}
	}
	if err := r.until(r.seconds() + 1); err != nil {
		return err
	}
	for _, g := range r.games {
		g.sending = true
	}
	heroes := []string{"Soldier: 76", "Reinhardt"}
	picked := make([]string, len(r.games))
	for i, g := range r.games {
		picked[i] = r.heroFor(g, heroes[i%2])
		r.pick(g, picked[i])
	}
	seen := make([]int, len(r.games))
	home := make([]bool, len(r.games))
	errs := map[string]bool{}
	played := false
	var goal objectiveWalk
	r.log.mu.Lock()
	from := len(r.log.lines) // this match's lines (a rematch's log holds the earlier match's end)
	scanned := from
	r.log.mu.Unlock()
	for next := r.seconds() + 3; r.seconds() < capSeconds; next += 2 {
		if walk {
			for r.seconds() < next {
				r.walkToObjective(&goal)
				if err := r.step(); err != nil {
					return err
				}
			}
		} else if err := r.until(next); err != nil {
			return err
		}
		// A round's reset (0x669: the controller clears its hero, v940 = 0, and its StateHero ends, 0xC90 n27 -> n72) drops the pawn
		// and the graph opens the hero select again (n66 -> n65, 0x738); the next body comes only from the pick the client sends
		// there (0x685 -> 0x687, nodes/spawn.go heroState). The stock client picks again on that screen, so the run does too, with
		// the hero it played (Capture the Flag's sudden-death round, ctf2).
		var again []int
		r.log.mu.Lock()
		for _, line := range r.log.lines[scanned:] {
			if strings.Contains(line, "the end of the match has been played") {
				played = true
			}
			if strings.Contains(line, "is gone: the controller's StateHero ended") {
				for i, g := range r.games {
					if strings.Contains(line, ": "+g.name+"'s pawn ") {
						again = append(again, i)
					}
				}
			}
		}
		scanned = len(r.log.lines)
		r.log.mu.Unlock()
		for _, i := range again {
			if !played {
				r.note("%s's pawn dropped at a round's reset: picking %s again", r.games[i].name, picked[i])
				r.pick(r.games[i], picked[i])
			}
		}
		all := true
		for i, g := range r.games {
			for _, f := range g.frames[seen[i]:] {
				for _, m := range f.frame.Reliable {
					if m.ID == messages.LeaveGameID && !home[i] {
						home[i] = true
						r.note("%s's game is sent back to the menu (20304)", g.name)
					}
				}
			}
			seen[i] = len(g.frames)
			all = all && home[i]
		}
		if all {
			if !played {
				return fmt.Errorf("the games were sent back to the menu at %.1f s before the end of the match was played", r.seconds())
			}
			for _, g := range r.games {
				if err := r.leave(g); err != nil {
					return err
				}
			}
			return nil
		}
		if played || os.Getenv("OPENWATCH_MATCHEND_NATURAL") != "" {
			continue
		}
		pt, err := call(r, func(ctx context.Context) (gamehost.PhaseTime, error) {
			return r.srv.SetRemainingTime(ctx, r.games[0].account, 1)
		})
		if err != nil && !errs[err.Error()] {
			errs[err.Error()] = true
			r.note("the phase time is not set: %v", err)
		} else if err == nil && pt.Seconds == 0 {
			r.note("the phase time set to 0")
		}
	}
	return fmt.Errorf("the match did not end in %.0f s (end played: %v, sent home: %v)", capSeconds, played, home)
}

// matchEndGames is how many matches each kind plays one after another with the same two accounts (OPENWATCH_MATCHEND_GAMES,
// default 1): after the first match has sent its games home (20304) and they left (FIN), the matchmaker makes a new match of the
// same mode for the same accounts, as the lobby does when its players queue again, and that one is played to its end too.
func matchEndGames() int {
	if n, err := strconv.Atoi(os.Getenv("OPENWATCH_MATCHEND_GAMES")); err == nil && n > 1 {
		return n
	}
	return 1
}

// rematch makes match n of the run on the same server for the same accounts (begin's specs) and connects new games for them, on
// new ports (a new game process after the menu); the earlier games are kept aside, the rules judge the new ones.
func (r *run) rematch(n int) error {
	specs := make([]gamehost.PlayerSpec, len(r.games))
	for i, g := range r.games {
		specs[i] = gamehost.PlayerSpec{Account: g.account, Name: g.name, Team: r.first + i%r.teams, Cosmetics: r.wear}
		if r.sides {
			specs[i].Side = gamehost.SideAttack
		}
	}
	handoffs, err := call(r, func(ctx context.Context) ([]gamehost.Handoff, error) { return r.srv.CreateMatch(ctx, r.spec, specs, 7) })
	if err != nil {
		return fmt.Errorf("match %d was not made: %w", n, err)
	}
	r.games, r.finished = nil, nil
	for i, h := range handoffs {
		g, err := newGame(specs[i].Name, specs[i].Account, 40000+100*n+i, r.s.codec, h)
		if err != nil {
			return err
		}
		r.games = append(r.games, g)
	}
	for _, g := range r.games {
		if err := r.connect(g); err != nil {
			return fmt.Errorf("match %d: %w", n, err)
		}
	}
	return nil
}

// objectiveKinds are the kinds whose phases end on what the players do, not on a clock: a capture (Control; Elimination's and
// Capture the Flag's point once the round's timer is out). Their run sends the first game's body onto the objective (the
// map object with an area nearest it that is no spawn room: the point of the round it plays) and keeps the second in its spawn, so that one team
// holds the point unopposed, as the mode graph's own capture search sees it.
var objectiveKinds = map[string]bool{"Control": true, "Elimination": true, "Capture the Flag": true}

// objectiveWalk is the first game's way to the objective: the cells' path and the waypoint it walks to.
type objectiveWalk struct {
	path [][3]float64
	next int
	area int // the placeable it walks to; 0: none chosen yet
	told map[string]bool
	// spawn holds the areas the body stood in when it was first seen (its spawn room's zones, whatever graph runs them): their definitions, which every round's spawn zones share.
	spawn map[uint64]bool
	// at is where the body was at the last search; blocked the waypoints it stood still before (a corner the 1 m cells' centre
	// line passes but the body's capsule catches on): the next searches keep 1.6 m off them (pathSearch).
	at      [3]float64
	blocked [][3]float64
	// failed is the tick of the last search per area that found no way: it is not searched again for 30 s
	failed map[int]int
}

// once notes why the walk cannot go on, once per reason.
func (wk *objectiveWalk) once(r *run, why string) {
	if wk.told == nil {
		wk.told = map[string]bool{}
	}
	if !wk.told[why] {
		wk.told[why] = true
		r.note("the walk to the objective: %s", why)
	}
}

// walkToObjective steers the first game one tick: the way to the nearest area object that is no spawn room is searched again every 4 s (the round's
// point changes with the round), and the body stands once it is inside the area.
func (r *run) walkToObjective(wk *objectiveWalk) {
	g, other := r.games[0], r.games[1%len(r.games)] // a game's own body is predicted: the other game's record of it steers
	own, ok := g.ownBody()
	if !ok || other.World[own.ID] == nil || other.World[own.ID].Last == nil {
		wk.once(r, "the first game's body is not seen yet")
		return
	}
	p := other.World[own.ID].Last.Position
	if wk.path == nil || r.tick%250 == 0 {
		best, bestD := -1, math.Inf(1)
		objs := r.s.deps.Objects.Objects(r.spec.MapGUID, r.spec.ModeGUID)
		room := r.s.deps.Names.SpawnRoom().Graph
		for i, o := range objs {
			if wk.spawn == nil {
				wk.spawn = map[uint64]bool{}
				for _, o := range objs {
					if o.Inside(p) {
						wk.spawn[o.Definition] = true
					}
				}
			}
			if _, ok := o.Runs(room); ok || wk.spawn[o.Definition] {
				continue // a spawn room's zone (graph map.spawn_room, or an area the body was made in) is no objective
			}
			for _, b := range o.Area {
				if d := math.Hypot(b.Centre[0]-p[0], b.Centre[2]-p[2]); d < bestD {
					best, bestD = i, d
				}
			}
		}
		if best < 0 {
			wk.once(r, fmt.Sprintf("none of the map's %d objects has an area", len(objs)))
			return
		}
		o := objs[best]
		wk.once(r, fmt.Sprintf("objective %d (definition %016X, %d boxes) nearest at %.1f m; body at (%.1f, %.1f, %.1f), inside: %v", o.Placeable, o.Definition, len(o.Area), bestD, p[0], p[1], p[2], o.Inside(p)))
		if o.Inside(p) {
			wk.path = nil
			g.command = servertest.Command{Yaw: g.command.Yaw}
			return
		}
		if wk.path != nil && wk.area == o.Placeable && math.Hypot(p[0]-wk.at[0], p[2]-wk.at[2]) < 0.5 {
			to := wk.path[wk.next]
			wk.blocked = append(wk.blocked, to)
			r.note("the walk to the objective: the body stood still at (%.1f, %.1f, %.1f) for 4 s: the waypoint (%.1f, %.1f, %.1f) is kept off", p[0], p[1], p[2], to[0], to[1], to[2])
		}
		wk.at = p
		mode := r.spec.ModeGUID
		w := r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
		c := o.Area[0].Centre
		if at, ok := wk.failed[o.Placeable]; ok && r.tick-at < 1875 {
			return // a search to this area found none less than 30 s ago: the cells have not changed
		}
		// the goal is any cell whose ground (or a body's middle above it) is in the area's boxes, as the mode's capture test
		// sees a body: the area's first box centre can be in a pocket no walk gets into (Ayutthaya's point 491, 28 cells
		// behind a knee-high rim, with walkable cells of the area 3 m off it)
		found, ok := pathSearch(w, p, func(x, y, z float64) bool {
			return o.Inside([3]float64{x, y, z}) || o.Inside([3]float64{x, y + 1, z}) || math.Hypot(x-c[0], z-c[2]) <= 1.0
		}, 0, wk.blocked...)
		if !ok {
			if wk.failed == nil {
				wk.failed = map[int]int{}
			}
			wk.failed[o.Placeable] = r.tick
			wk.once(r, fmt.Sprintf("no path from (%.1f, %.1f, %.1f) to the area of %d at (%.1f, %.1f, %.1f)", p[0], p[1], p[2], o.Placeable, c[0], c[1], c[2]))
			return
		}
		if wk.area != o.Placeable {
			r.note("%s walks %d cells to the objective %d at (%.1f, %.1f, %.1f)", g.name, len(found), o.Placeable, c[0], c[1], c[2])
		}
		wk.path, wk.next, wk.area = found, 1, o.Placeable
	}
	if len(wk.path) < 2 {
		g.command = servertest.Command{Yaw: g.command.Yaw}
		return
	}
	for wk.next < len(wk.path)-1 && math.Hypot(wk.path[wk.next][0]-p[0], wk.path[wk.next][2]-p[2]) < fallOnPath {
		wk.next++
	}
	to := wk.path[wk.next]
	if wk.next == len(wk.path)-1 && math.Hypot(to[0]-p[0], to[2]-p[2]) < fallOnPath {
		g.command = servertest.Command{Yaw: g.command.Yaw} // on the point: stands
		return
	}
	g.command.Yaw, g.command.Forward = int(int16(math.Round(math.Atan2(to[0]-p[0], to[2]-p[2])*32768/math.Pi))), 127
}
