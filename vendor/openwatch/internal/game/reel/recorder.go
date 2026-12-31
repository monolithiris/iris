// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import "sort"

// Recorder keeps, per viewer, the records of the last Keep ticks: the inputs a reel is built from. A reel is not the bytes a
// client was sent (kill-cam-and-highlights.md 17.1: the own hero is predicted and never sent to its owner, the
// framing and alignment differ, and a reel starts from a snapshot), so what is kept is the per-tick records before framing;
// reel.Write turns a window into "prp" bytes (file.go).
type Recorder[T any] struct {
	Keep  int // ticks kept per viewer
	views map[uint32]*ring[T]
	// dropped is told each frame Add and Forget let go; nil: nobody asks
	dropped func(ticked[T])
}

type ticked[T any] struct {
	tick    int
	records []T
	block   *block // what the records' parts are in (Views.Entities; nil for a recorder of anything else)
}

// ring is a viewer's frames, oldest first, from head on: the ones before head were dropped, and the kept ones move to the front
// once the dropped are more, so a tick moves one frame on average, not the whole window.
type ring[T any] struct {
	frames []ticked[T]
	head   int
	last   int // the records of the viewer's tick before the newest: room a new tick's frame starts with, so its joins seldom grow it
	// spare are the emptied lists of the frames dropped, for new frames. Whoever reads the kept frames (Window, window, since) is
	// through with their lists before the next Add.
	spare [][]T
}

// room is an empty list for at least n records: a spare one, or a new one that a tick of some more records also fits.
func (v *ring[T]) room(n int) []T {
	for len(v.spare) > 0 {
		s := v.spare[len(v.spare)-1]
		v.spare = v.spare[:len(v.spare)-1]
		if cap(s) >= n {
			return s
		}
	}
	return make([]T, 0, (n+7)&^7)
}

// kept are the ring's frames, oldest first.
func (v *ring[T]) kept() []ticked[T] { return v.frames[v.head:] }

// NewRecorder keeps keep ticks per viewer (the stock kill cam needs up to 10.5 s, the Play of the Game 12 s).
func NewRecorder[T any](keep int) *Recorder[T] {
	return &Recorder[T]{Keep: keep, views: map[uint32]*ring[T]{}}
}

// Add records what viewer was given at tick. Ticks only go forward per viewer; records of the same tick join.
func (r *Recorder[T]) Add(viewer uint32, tick int, records ...T) {
	v := r.views[viewer]
	if v == nil {
		v = &ring[T]{}
		r.views[viewer] = v
	}
	if f := v.kept(); len(f) > 0 && f[len(f)-1].tick == tick {
		f[len(f)-1].records = append(f[len(f)-1].records, records...)
	} else if len(f) == 0 || f[len(f)-1].tick < tick {
		if len(f) > 0 {
			v.last = len(f[len(f)-1].records)
		}
		// a viewer is given a tick's records in parts (one per body, observers.finish), and a part that grows the frame copies
		// it: MEASURED 2026-12-19, e2e TestPerfFight at 60 s, 160 MB of the fight's allocation was those copies
		v.frames = append(v.frames, ticked[T]{tick: tick, records: append(v.room(max(len(records), v.last)), records...)})
	}
	f := v.kept()
	drop := 0
	for drop < len(f) && f[drop].tick <= tick-r.Keep {
		if r.dropped != nil {
			r.dropped(f[drop])
		}
		clear(f[drop].records)
		v.spare = append(v.spare, f[drop].records[:0])
		drop++
	}
	clear(f[:drop]) // their records go
	v.head += drop
	if v.head > len(v.frames)/2 {
		n := copy(v.frames, v.frames[v.head:])
		clear(v.frames[n:])
		v.frames, v.head = v.frames[:n], 0
	}
}

// Window returns viewer's records of the ticks from..to (inclusive), by tick, oldest first.
func (r *Recorder[T]) Window(viewer uint32, from, to int) (ticks []int, records [][]T) {
	v := r.views[viewer]
	if v == nil {
		return nil, nil
	}
	for _, f := range v.kept() {
		if f.tick >= from && f.tick <= to {
			ticks = append(ticks, f.tick)
			records = append(records, f.records)
		}
	}
	return ticks, records
}

// newest is viewer's newest frame, nil when it has none.
func (r *Recorder[T]) newest(viewer uint32) *ticked[T] {
	v := r.views[viewer]
	if v == nil || len(v.kept()) == 0 {
		return nil
	}
	return &v.frames[len(v.frames)-1]
}

// window is Window's frames themselves.
func (r *Recorder[T]) window(viewer uint32, from, to int) []ticked[T] {
	v := r.views[viewer]
	if v == nil {
		return nil
	}
	frames := v.kept()
	first := sort.Search(len(frames), func(i int) bool { return frames[i].tick >= from })
	end := sort.Search(len(frames), func(i int) bool { return frames[i].tick > to })
	return frames[first:max(first, end)]
}

// Forget drops a viewer (a player who left).
func (r *Recorder[T]) Forget(viewer uint32) {
	if v := r.views[viewer]; v != nil && r.dropped != nil {
		for _, f := range v.kept() {
			r.dropped(f)
		}
	}
	delete(r.views, viewer)
}
