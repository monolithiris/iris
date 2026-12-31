// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	_ "embed"
	"strings"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// Read mode table per (consumer class, config-var field). A config-var field is read either by value
// (narrowing a list to its first element) or by reference (keeping the whole list). Because the consumer
// chooses the read mode, read_slots.csv records the mode per (consumer class, field) pair. Pairs marked
// "both" or absent from the table defer to the call site's default choice.

//go:embed read_slots.csv
var readSlotsTable string

var (
	readSlotsOnce sync.Once
	readSlots     map[[2]string]bool
)

func readSlotFacts() map[[2]string]bool {
	readSlotsOnce.Do(func() {
		readSlots = map[[2]string]bool{}
		for _, line := range strings.Split(readSlotsTable, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			p := strings.Split(line, ",")
			if len(p) != 3 || (p[2] != "ref" && p[2] != "value") {
				continue
			}
			readSlots[[2]string{p[0], p[1]}] = p[2] == "ref"
		}
	})
	return readSlots
}

// StockReadsRef is whether the stock consumer class reads its config-var field by reference (slot 5: byRef) or by value
// (slot 4); known is false when the scan has no fact for the pair.
func StockReadsRef(class, field string) (byRef, known bool) {
	byRef, known = readSlotFacts()[[2]string{class, field}]
	return byRef, known
}

// ReadSlotFacts calls f for every (class, field, by reference) fact of the table.
func ReadSlotFacts(f func(class, field string, byRef bool)) {
	for k, r := range readSlotFacts() {
		f(k[0], k[1], r)
	}
}

// ReadsRef is the read a consumer makes of its field: the stock slot when the table knows the pair, else callSite.
func ReadsRef(class, field string, callSite bool) bool {
	if r, ok := StockReadsRef(class, field); ok {
		return r
	}
	return callSite
}

// EvalFieldOf reads the config-var field name of a consumer (class, fields) the way stock does: by reference or by value
// per the read-slot table, else as the call site asks (byRef).
func (i *Instance) EvalFieldOf(class string, fields data.Object, name string, watcher *State, byRef bool) expr.Value {
	if ReadsRef(class, name, byRef) {
		return i.EvaluateRef(fields[name], watcher)
	}
	return i.Evaluate(fields[name], watcher)
}

// EvalField is State.Evaluate of the node's field name, read by the stock slot when the table knows the pair.
func (s *State) EvalField(name string, watch bool) expr.Value { return s.evalField(name, watch, false) }

// EvalFieldRef is State.EvaluateRef of the node's field name, read by the stock slot when the table knows the pair.
func (s *State) EvalFieldRef(name string, watch bool) expr.Value {
	return s.evalField(name, watch, true)
}

func (s *State) evalField(name string, watch, byRef bool) expr.Value {
	var watcher *State
	if watch {
		watcher = s
	}
	read := s.readOf(name, byRef)
	if read.ref {
		if read.reading.Has() {
			return s.Inst.evaluateReadingRef(read.cfg, read.reading, watcher)
		}
		return s.Inst.EvaluateRef(read.cfg, watcher)
	}
	if read.reading.Has() {
		return s.Inst.evaluateReading(read.cfg, read.reading, watcher)
	}
	return s.Inst.Evaluate(read.cfg, watcher)
}

// fieldRead is what EvalFieldOf finds out about a field of the node before reading it, which stays so: a state polled every update reads
// the same one or two fields.
type fieldRead struct {
	name     string
	callSite bool
	ref      bool
	cfg      any
	reading  expr.Reading // cfg's, found once: the graph data is not changed
}

func (s *State) readOf(name string, byRef bool) *fieldRead {
	for i := range s.reads {
		if r := &s.reads[i]; r.callSite == byRef && r.name == name {
			return r
		}
	}
	cfg := s.Node.Fields[name]
	s.reads = append(s.reads, fieldRead{name, byRef, ReadsRef(s.Node.Class, name, byRef), cfg, expr.ReadingOf(cfg)})
	return &s.reads[len(s.reads)-1]
}
