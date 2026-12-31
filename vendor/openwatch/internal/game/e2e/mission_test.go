// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"fmt"
	"slices"

	"openwatch/internal/game/messages"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// The mission run: a cooperative mode (one team of several seats and no other, as the Archives missions are hosted) opens on
// its own story before its players have bodies: a movie whose skip is a vote of every player holding the skip (the jump
// button, match/lineup.go), then a hero select of its own whose picks wait for the mode graph's play stage. play's timeline
// (heroes 40 s in) does not fit it, so its run holds the skip and picks at once, each player a hero of the team's own list no
// teammate has, waits for every body, then walks and fires among the mission's units for missionPlay seconds, and leaves.

const (
	missionEntryWait = 200.0 // seconds a mission may take to give every player a body (Retribution's movie alone is 117 s)
	missionPlay      = 60.0  // seconds the players walk and fire once they have bodies
	missionFireEvery = 3.0   // seconds between a player's bursts of fire
)

// cooperative reports whether a hosted mode seats one team of several players and no other: a PvE mission.
func cooperative(spec gamehost.MapSpec) bool {
	return !spec.Practice && !spec.FreeForAll && spec.TeamSizes[0] > 1 && spec.TeamSizes[1] == 0
}

func (r *run) playMission() error {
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
	bodies := func() bool {
		for i := range r.games {
			if _, ok := r.placeOf(i); !ok {
				return false
			}
		}
		return true
	}
	for until := r.seconds() + missionEntryWait; r.seconds() < until && !bodies(); {
		for _, g := range r.games {
			if len(g.press) == 0 {
				r.press(g, jump, 60, "the skip (held)")
			}
		}
		if err := r.step(); err != nil {
			return err
		}
	}
	if !bodies() {
		return fmt.Errorf("a player of the mission has no body %.0f s in", r.seconds())
	}
	r.note("every player has a body %.0f s in", r.seconds())
	mode := r.spec.ModeGUID
	world := r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
	r.walks = len(r.games) > 1
	next := r.seconds()
	for end := r.seconds() + missionPlay; r.seconds() < end; {
		if r.seconds() >= next {
			for _, g := range r.games {
				r.press(g, fire|buttonInteract, 30, "fire and interact")
			}
			next += missionFireEvery
		}
		r.stroll(world)
		if err := r.step(); err != nil {
			return err
		}
	}
	return r.leave(r.games[0])
}

// teamHero is the i-th hero of the install's table that the game's team entry in the mode lets a player play (graph.HeroList.Allows,
// the client's test), so that every player of a mission whose list is short (a story's four) has a hero of his own.
func (r *run) teamHero(g *game, i int) string {
	mode, ok := r.s.deps.Graphs.Mode(r.spec.ModeGUID)
	if !ok || len(mode.Teams) == 0 {
		return r.heroFor(g, "Cassidy")
	}
	team := mode.Teams[0]
	for _, t := range mode.Teams {
		if t.Team == r.teamNumber(slices.Index(r.games, g)) {
			team = t
		}
	}
	var allowed []string
	for _, h := range r.s.deps.Heroes.All() {
		if team.Heroes.Allows(h.GUID) {
			allowed = append(allowed, h.Name)
		}
	}
	if len(allowed) == 0 {
		return r.heroFor(g, "Cassidy")
	}
	return allowed[i%len(allowed)]
}
