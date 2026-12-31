// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package aimsheet reads the aim sheets a body's blend-tree set poses its bones with: from the game install at run time when
// there is one (the set's items, graphmap.Mapper.BlendSet with each item's animation list animset.Tree.Listed, and the clips
// the item's aim grids play, animset.Set.AimClipsPlaying, props.ReadClip), else from the graph data a pack carries (Data:
// graph.Store.BlendSet with the aim items' lists and graph.Store.AimSheet, graphmap.AimSheets), so a server run from a pack
// poses an aimed bone as one with the install: Reinhardt's barrier hold (set 0x44 item 119) poses his bone 0x8C by 0x94D.
package aimsheet

import (
	"sync"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/props"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/tasks"
)

// Data is the graph data's side of the sheets (graph.Store): a set with its aim items' lists, and a clip's aim sheet by GUID.
type Data interface {
	BlendSet(guid uint64) *animset.Set
	AimSheet(clip uint64) *props.Sheet
}

// Reader reads aim sheets from the install root gives (opened once, on the first use or Warm), or from data without one.
type Reader struct {
	root func() (string, bool)
	data Data
	// Block reads a set or clip on the caller's goroutine when it is first asked for (tests); otherwise the first ask starts
	// the read in the background and answers nothing until it is done, so a match tick never waits on the install.
	Block bool
	// Log is told of a background read that panicked; that read answers nothing and the process goes on. Nil tells no one.
	Log tasks.Warner

	mu      sync.Mutex
	opened  bool
	src     *gamedata.Source
	mapper  *graphmap.Mapper
	reg     *schema.Registry
	sets    map[uint64]*animset.Set
	sheets  map[uint64]*props.Sheet
	pending map[uint64]bool
}

// New is a reader over the install root names (collision.Library.GameRoot); with a nil root, one that answers false or an
// install that does not open it reads data (nil data: nothing).
func New(root func() (string, bool), data Data) *Reader {
	return &Reader{root: root, data: data, sets: map[uint64]*animset.Set{}, sheets: map[uint64]*props.Sheet{}, pending: map[uint64]bool{}}
}

// Warm opens the install in the background (about 2 s), so the first ask does not wait for it.
func (r *Reader) Warm() {
	if r == nil {
		return
	}
	go tasks.Contain(r.Log, "opening the aim sheets", func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.open()
	})
}

// open opens the install once (under mu); false when there is none.
func (r *Reader) open() bool {
	if r.opened {
		return r.src != nil
	}
	r.opened = true
	if r.root == nil {
		return false
	}
	root, ok := r.root()
	if !ok {
		return false
	}
	opened.Lock()
	src, known := sources[root]
	if !known {
		src, _ = gamedata.OpenSource(root) // nil when it does not open: remembered, not retried
		sources[root] = src
	}
	opened.Unlock()
	if src == nil {
		return false
	}
	reg, err := schema.Builtin()
	if err != nil {
		return false
	}
	r.src, r.reg, r.mapper = src, reg, graphmap.NewMapper(reg)
	return true
}

// sources are the installs opened so far by root, shared by every match's reader of the process (one open per install).
var (
	opened  sync.Mutex
	sources = map[string]*gamedata.Source{}
)

// Sheets are the aim sheets that pose a body of the set while alias plays (or, with no alias, the clip plays): the frames of
// the clips animset.Set.AimClipsPlaying names, in its order. Nil until they are read (see Block) or when there are none.
func (r *Reader) Sheets(set, alias, clip uint64) []*props.Sheet {
	if r == nil || set == 0 {
		return nil
	}
	r.mu.Lock()
	if r.noInstall() {
		r.mu.Unlock()
		return r.fromData(set, alias, clip)
	}
	s, read := r.sets[set]
	if !read {
		if r.Block {
			s = r.readSet(set)
		} else if !r.pending[set] {
			r.pending[set] = true
			go tasks.Contain(r.Log, "reading an aim set", func() { r.readSetUnlocked(set) })
		}
	}
	var out []*props.Sheet
	if s != nil {
		for _, c := range s.AimClipsPlaying(alias, clip) {
			if sh := r.sheet(c); sh != nil {
				out = append(out, sh)
			}
		}
	}
	r.mu.Unlock()
	return out
}

// readSet reads a set and the sheets of all its aim grids (under mu, the Block path); nil when it does not read.
func (r *Reader) readSet(set uint64) *animset.Set {
	r.sets[set] = nil
	if !r.open() {
		return nil
	}
	s, sheets := r.fetchSet(set, r.sheets)
	for file, sh := range sheets {
		r.sheets[file] = sh
	}
	r.sets[set] = s
	return s
}

// readSetUnlocked is the background read: the install is read without mu, which is taken only to look up what is done and to
// file the result, so a tick's Sheets never waits on the install. MEASURED 2026-11-23: holding mu through the read made the
// tick that asked next wait for it, 96 to 101 ms for Mei's set 0x464 (22 clips, first Cryo-Freeze) and 271 to 281 ms for
// Reinhardt's set 0x44 (62 clips), once per set per process.
func (r *Reader) readSetUnlocked(set uint64) {
	r.mu.Lock()
	r.sets[set] = nil
	ok := r.open()
	done := make(map[uint64]*props.Sheet, len(r.sheets))
	for file, sh := range r.sheets {
		done[file] = sh
	}
	r.mu.Unlock()
	var s *animset.Set
	var sheets map[uint64]*props.Sheet
	if ok {
		s, sheets = r.fetchSet(set, done)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for file, sh := range sheets {
		if _, filed := r.sheets[file]; !filed {
			r.sheets[file] = sh
		}
	}
	r.sets[set] = s
}

// fetchSet reads a set and the sheets of its aim grids that done does not hold yet (each read clip is in the map, nil when it
// is no aim sheet); it touches no field under mu but the opened source, mapper and registry, set once by open.
func (r *Reader) fetchSet(set uint64, done map[uint64]*props.Sheet) (*animset.Set, map[uint64]*props.Sheet) {
	opened.Lock() // the source is shared by every reader of the process
	defer opened.Unlock()
	raw, err := r.src.Open(set)
	if err != nil {
		return nil, nil
	}
	doc, err := stu.Decode(raw, r.reg)
	if err != nil {
		return nil, nil
	}
	s, err := r.mapper.BlendSet(doc)
	if err != nil {
		return nil, nil
	}
	sheets := map[uint64]*props.Sheet{}
	for _, c := range s.AimClips() {
		file := props.ClipGUID(c)
		if _, known := done[file]; known {
			continue
		}
		if _, known := sheets[file]; known {
			continue
		}
		sheets[file] = nil
		if data, err := r.src.Open(file); err == nil {
			if clip, err := props.ReadClip(data); err == nil {
				if sh := props.SheetOf(clip); len(sh.Frames) > 1 {
					sheets[file] = sh
				}
			}
		}
	}
	return s, sheets
}

// From names where the sheets come from: "install" when there is one to read, else "graph data" (the pack's).
func (r *Reader) From() string {
	if r == nil {
		return "none"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.noInstall() {
		return "graph data"
	}
	return "install"
}

// noInstall is whether there is no install to read (under mu): no root, a root that answers false, or one that did not open.
func (r *Reader) noInstall() bool {
	if r.opened {
		return r.src == nil
	}
	if r.root == nil {
		r.opened = true
		return true
	}
	if _, ok := r.root(); !ok {
		r.opened = true
		return true
	}
	return false
}

// fromData is Sheets read from the graph data: the set's AimClipsPlaying, each clip's packed sheet.
func (r *Reader) fromData(set, alias, clip uint64) []*props.Sheet {
	if r.data == nil {
		return nil
	}
	var out []*props.Sheet
	for _, c := range r.data.BlendSet(set).AimClipsPlaying(alias, clip) {
		if sh := r.data.AimSheet(c); sh != nil {
			out = append(out, sh)
		}
	}
	return out
}

func (r *Reader) sheet(clip uint64) *props.Sheet { return r.sheets[props.ClipGUID(clip)] }
