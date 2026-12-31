// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package onfire

import (
	"fmt"
	"math"
	"strconv"
)

// Toast is a named group from 003F.054. A zero Batch sends the points at once.
type Toast struct {
	Text    uint64
	Batch   float32
	Seconds float64
	Minimum float32
}

type toastRow struct {
	Text    string  `json:"text"`
	Action  string  `json:"action"`
	Events  []int   `json:"events"`
	Batch   float32 `json:"batch"`
	Seconds float64 `json:"seconds"`
	Minimum float32 `json:"minimum"`
}

func (t *Table) loadToasts(rows []toastRow) error {
	t.eventToasts, t.actionToasts = map[int]Toast{}, map[uint64]Toast{}
	for _, row := range rows {
		text, err := strconv.ParseUint(row.Text, 0, 64)
		if err != nil || text == 0 || row.Batch < 0 || row.Seconds < 0 || row.Minimum < 0 {
			return fmt.Errorf("onfire: invalid toast for text %q", row.Text)
		}
		toast := Toast{Text: text, Batch: row.Batch, Seconds: row.Seconds, Minimum: row.Minimum}
		for _, event := range row.Events {
			t.eventToasts[event] = toast
		}
		if row.Action != "" {
			id, err := strconv.ParseUint(row.Action, 0, 64)
			if err != nil || id == 0 {
				return fmt.Errorf("onfire: invalid toast action %q", row.Action)
			}
			t.actionToasts[id] = toast
		}
	}
	return nil
}

// EventToast is what the client shows for a stat event.
func (t *Table) EventToast(event int) Toast {
	if t == nil {
		return Toast{}
	}
	return t.eventToasts[event]
}

// ActionToast is what the client shows for a graph's scored action.
func (t *Table) ActionToast(action uint64) Toast {
	if t == nil {
		return Toast{}
	}
	return t.actionToasts[action]
}

type pendingToast struct {
	group  Toast
	points float32
	due    float64
}

// AddToast returns the whole points ready to show and keeps any smaller batch for later.
func (t *Tracker) AddToast(group Toast, points float32, now float64) uint16 {
	if group.Text == 0 || !(points > 0) || math.IsInf(float64(points), 1) {
		return 0
	}
	if group.Batch == 0 {
		return toastPoints(group, points)
	}
	for i := range t.toasts {
		if pending := &t.toasts[i]; pending.group.Text == group.Text {
			return pending.add(points, now)
		}
	}
	pending := pendingToast{group: group, due: now + group.Seconds}
	show := pending.add(points, now)
	if pending.points > 0 {
		t.toasts = append(t.toasts, pending)
	}
	return show
}

func (p *pendingToast) add(points float32, now float64) uint16 {
	if p.points == 0 {
		p.due = now + p.group.Seconds
	}
	p.points += points
	if p.points < p.group.Batch {
		return 0
	}
	batches := float32(math.Floor(float64(p.points / p.group.Batch)))
	show := batches * p.group.Batch
	p.points -= show
	p.due = now + p.group.Seconds
	return toastPoints(p.group, show)
}

// FlushToasts releases batches whose time window ended.
func (t *Tracker) FlushToasts(now float64, send func(uint64, uint16)) {
	keep := t.toasts[:0]
	for _, pending := range t.toasts {
		if pending.due > now && pending.points > 0 {
			keep = append(keep, pending)
		} else if points := toastPoints(pending.group, pending.points); points != 0 {
			send(pending.group.Text, points)
		}
	}
	t.toasts = keep
}

func toastPoints(group Toast, points float32) uint16 {
	if points < group.Minimum {
		return 0
	}
	return uint16(min(math.Round(float64(points)), 0xFFFF))
}
