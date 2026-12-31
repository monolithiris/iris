// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package aimstat

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
)

// Summary is a player's aim statistics for a match, as logged and written to the JSON file.
type Summary struct {
	Player string `json:"player"`
	Hero   string `json:"hero,omitempty"`
	Frames int    `json:"frames"`
	Range  bool   `json:"practice_range,omitempty"` // the match was the Practice Range

	Flicks    int `json:"flicks_near_enemy"`
	Snaps     int `json:"snaps"`
	SnapFires int `json:"snap_fires"`

	Reactions    int       `json:"reactions"`
	FastReaction int       `json:"reactions_under_100ms"`
	Preaimed     int       `json:"preaimed_appearances"`
	ReactionMin  float64   `json:"reaction_min_s"`
	ReactionMean float64   `json:"reaction_mean_s"`
	ReactionHist []int     `json:"reaction_hist"` // bins: <100ms <150 <200 <300 <500 <1000 >=1000
	Presses      int       `json:"presses"`
	PressesOn    int       `json:"presses_on_target"`
	PressesFirst int       `json:"presses_first_frames"`
	PSilent      int       `json:"psilent"`
	JerkEngaged  JerkStats `json:"jerk_engaged"`
	JerkRest     JerkStats `json:"jerk_rest"`
	JerkZ        float64   `json:"jerk_z"`

	Clicks     int     `json:"clicks"`
	OffWay     int     `json:"clicks_off_crosshair"`
	OffWayMost float64 `json:"clicks_off_crosshair_most_deg"`

	Turns      int     `json:"small_turns"`
	MouseStep  float64 `json:"mouse_step"`  // units of 65536 to a turn (steps.go)
	MouseShare float64 `json:"mouse_share"` // of Turns in whole steps

	Review bool     `json:"review"`
	Flags  []string `json:"flags,omitempty"`
}

// JerkStats is the mean and standard deviation of log2(1 + jerk) over n frames.
type JerkStats struct {
	N    int     `json:"n"`
	Mean float64 `json:"mean"`
	Std  float64 `json:"std"`
}

// Summary is the collector's numbers with the review flags the thresholds set.
func (c *Collector) Summary(player, hero string) Summary {
	t := c.cfg.Thresholds
	s := Summary{Player: player, Hero: hero, Frames: c.frames, Flicks: c.flicksNear, Snaps: c.snaps, SnapFires: c.snapFires,
		Reactions: c.reactions, FastReaction: c.fast, Preaimed: c.preaimed, Presses: c.presses, PressesOn: c.pressesOn,
		Clicks: c.clicks, OffWay: c.offWay, OffWayMost: round(c.offWayMost), PressesFirst: c.pressesFirst, PSilent: c.psilent, ReactionHist: append([]int(nil), c.reactHist[:]...),
		JerkEngaged: JerkStats{c.engaged.n, round(c.engaged.mean), round(c.engaged.std())},
		JerkRest:    JerkStats{c.rest.n, round(c.rest.mean), round(c.rest.std())}}
	step, share := c.turns.steps()
	s.Turns, s.MouseStep, s.MouseShare = c.turns.n, round(step), round(share)
	if c.reactions > 0 {
		s.ReactionMin = round(c.reactMin)
		s.ReactionMean = round(c.reactSum / float64(c.reactions))
	}
	if c.engaged.n >= t.MinJerkFrames && c.rest.n >= t.MinJerkFrames && c.rest.std() > 0 {
		s.JerkZ = round((c.engaged.mean - c.rest.mean) / c.rest.std())
	}
	if c.flicksNear >= t.MinFlicks && c.snapFires >= t.MinSnapFires && float64(c.snaps) >= t.SnapShare*float64(c.flicksNear) {
		s.Flags = append(s.Flags, fmt.Sprintf("snap: %d of %d flicks ended on an enemy within a frame, %d fired at once", c.snaps, c.flicksNear, c.snapFires))
	}
	if c.reactions >= t.MinReactions && c.fast >= t.MinFast && float64(c.fast) >= t.FastShare*float64(c.reactions) {
		s.Flags = append(s.Flags, fmt.Sprintf("reaction: %d of %d under %.0f ms (min %.0f ms)", c.fast, c.reactions, c.cfg.FastReaction*1000, c.reactMin*1000))
	}
	if c.pressesOn >= t.MinPresses && float64(c.pressesFirst) >= t.TriggerShare*float64(c.pressesOn) {
		s.Flags = append(s.Flags, fmt.Sprintf("trigger: %d of %d presses on a target came in its first %d frames", c.pressesFirst, c.pressesOn, c.cfg.TriggerRun))
	}
	if s.JerkZ != 0 && math.Abs(s.JerkZ) >= t.JerkZ {
		s.Flags = append(s.Flags, fmt.Sprintf("smoothness: engaged jerk %.1f standard deviations from the player's own", s.JerkZ))
	}
	if t.MinPSilent > 0 && c.psilent >= t.MinPSilent {
		s.Flags = append(s.Flags, fmt.Sprintf("psilent: %d click shots diverged sharply from view", c.psilent))
	}
	if t.MinOffWay > 0 && c.offWay >= t.MinOffWay && float64(c.offWay) >= t.OffWayShare*float64(c.clicks) {
		s.Flags = append(s.Flags, fmt.Sprintf("silent aim: %d of %d clicks off the crosshair's way (most %.1f degrees)", c.offWay, c.clicks, c.offWayMost))
	}
	s.Review = len(s.Flags) > 0
	return s
}

func round(v float64) float64 {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0
	}
	return math.Round(v*1000) / 1000
}

// Line is the summary as one log line.
func (s Summary) Line() string {
	verdict := "ok"
	if s.Review {
		verdict = "REVIEW " + strings.Join(s.Flags, "; ")
	}
	return fmt.Sprintf("aimstats %s: frames=%d snaps=%d/%d fired=%d reactions=%d fast=%d min=%.0fms presses=%d on=%d first=%d psilent=%d jerkz=%.1f clicks=%d off=%d %s",
		s.Player, s.Frames, s.Snaps, s.Flicks, s.SnapFires, s.Reactions, s.FastReaction, s.ReactionMin*1000, s.Presses, s.PressesOn,
		s.PressesFirst, s.PSilent, s.JerkZ, s.Clicks, s.OffWay, verdict)
}

// Write puts the summaries in a JSON file.
func Write(path, match string, all []Summary) error {
	b, err := json.MarshalIndent(struct {
		Match   string    `json:"match"`
		Players []Summary `json:"players"`
	}{match, all}, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// Frames is how many command frames the collector took.
func (c *Collector) Frames() int { return c.frames }
