// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Set is the running objects of a match.
type Set struct {
	Runners  []*Runner
	byEntity map[uint32]*Runner
	// dynamic are the tags the objects' graphs gave entities, counted (two states may give the same tag).
	dynamic map[uint32]map[uint64]int
}

// NewSet is a set of running objects.
func NewSet(runners ...*Runner) *Set {
	s := &Set{Runners: runners, byEntity: map[uint32]*Runner{}, dynamic: map[uint32]map[uint64]int{}}
	for _, r := range runners {
		s.byEntity[r.Entity()] = r
	}
	return s
}

// Step runs every object for a frame. Each object's step is contained on its own (Runner.contained): one whose graph panics is
// dropped, and the objects after it are stepped all the same.
func (s *Set) Step(frame int) {
	for _, r := range s.Runners {
		r.Step(frame)
	}
}

// All are the entities of the objects that are not gone, in entity order.
func (s *Set) All() []uint32 { return s.AppendAll(make([]uint32, 0, len(s.Runners))) }

// AppendAll is All in the room of out, an empty list.
func (s *Set) AppendAll(out []uint32) []uint32 {
	for _, r := range s.Runners {
		if !r.Gone {
			out = append(out, r.Entity())
		}
	}
	slices.Sort(out)
	return out
}

// Runner is the object with that entity id; nil when there is none.
func (s *Set) Runner(entity uint32) *Runner { return s.byEntity[entity] }

// Deliver gives a game message to the object it is for; false when the entity is no object of the set, or is gone. Every instance
// of the object's component gets it, as the client's component delivery does (: a loop over every
// instance calling, OR of "taken", no break; itself goes on to the next entry after binding one, jump back
// to): there is no stop at the first taker in stock code (tb12; the "until an entry takes it" of
// training-partner.md 4 has no client evidence).
func (s *Set) Deliver(entity uint32, message uint64, params *runtime.Params, sender uint32) bool {
	r := s.byEntity[entity]
	if r == nil || r.Gone {
		return false
	}
	r.Deliver(message, params, sender)
	return true
}

// Touching finds the nearest pickup a body touches and its player can take.
func (s *Set) Touching(reach Reach, team int, player uint32) (uint32, bool) {
	var best uint32
	bestD, found := 0.0, false
	for _, r := range s.Runners {
		if r.Gone {
			continue
		}
		if d, ok := r.Touches(reach, team, player); ok && (!found || d < bestD) {
			best, bestD, found = r.Entity(), d, true
		}
	}
	return best, found
}

// Broadcast gives a game message to every object that is not gone. The sender gets it as well, for the reason package modescript's
// World.Broadcast gives.
func (s *Set) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	for _, r := range s.Runners {
		if !r.Gone {
			r.Deliver(message, params, sender)
		}
	}
}

// Tagged are the objects that carry the tag, in entity order: the table's own tags and the ones graphs gave them.
func (s *Set) Tagged(tag uint64) []uint32 {
	var out []uint32
	for _, r := range s.Runners {
		if r.Gone {
			continue
		}
		if tags, _ := s.TagsOf(r.Entity()); tags[tag] {
			out = append(out, r.Entity())
		}
	}
	slices.Sort(out)
	return out
}

// TagsOf are the tags of an object; false when the entity is no object of the set (or is gone).
func (s *Set) TagsOf(entity uint32) (map[uint64]bool, bool) {
	r := s.byEntity[entity]
	if r == nil || r.Gone {
		return nil, false
	}
	tags := map[uint64]bool{}
	for _, tag := range r.Tags {
		tags[tag] = true
	}
	for tag, n := range s.dynamic[entity] {
		if n > 0 {
			tags[tag] = true
		}
	}
	return tags, true
}

// AddTags gives an object tags; RemoveTags takes them back (a tag stays while another state gave it too).
func (s *Set) AddTags(entity uint32, tags []uint64) {
	if s.byEntity[entity] == nil {
		return
	}
	if s.dynamic[entity] == nil {
		s.dynamic[entity] = map[uint64]int{}
	}
	for _, tag := range tags {
		s.dynamic[entity][tag]++
	}
}

func (s *Set) RemoveTags(entity uint32, tags []uint64) {
	for _, tag := range tags {
		if s.dynamic[entity][tag] > 0 {
			s.dynamic[entity][tag]--
		}
	}
}

// Signal gives one object a change of a signal another entity holds for it; false when the entity is no object of the set, or is gone.
func (s *Set) Signal(target uint32, change nodes.SignalChange, d runtime.Delivery) bool {
	r := s.byEntity[target]
	if r == nil || r.Gone {
		return false
	}
	r.Signal(change, d)
	return true
}

// SignalAll gives every object that is not gone a change of a signal held for the world.
func (s *Set) SignalAll(change nodes.SignalChange, d runtime.Delivery) {
	for _, r := range s.Runners {
		if !r.Gone {
			r.Signal(change, d)
		}
	}
}

// EntityVar is a variable of an object: one of its entity variables, else an instance variable of one of its graphs (the
// mode reads the phase ends' by the number the graphs use); nil when the entity is no object, is one that failed (its component
// is not read again) or has no value for it.
func (s *Set) EntityVar(entity uint32, id int) expr.Value {
	r := s.byEntity[entity]
	if r == nil || r.Failed {
		return nil
	}
	if v := r.Comp.EntityVar(id, false); v != nil && v.Value() != nil {
		return v.Value()
	}
	for _, inst := range r.Comp.Instances() {
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil && v.Value() != nil {
			return v.Value()
		}
	}
	return nil
}
