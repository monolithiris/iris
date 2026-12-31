// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// The C bit of a controller's owner frames.
//
// An owner frame with C = 1 is a correction: the client undoes its records of the entity, takes the frame as the state at the frame
// number CmFD and runs the frames after it again. One with C = 0 is laid on top of what the client has. A body's frames are all
// C = 1, since the client predicts it from the input at every frame. A controller (the script on the player's own entity, which runs
// hero select) is not predicted: a sampler on a live client (2026-10-16) found no record of it through hero select. A C = 0 frame confirms
// nothing; a record 40 command frames older than the client's current frame makes the client undo and re-simulate on its
// own, at every frame while that record lasts (0xa0b200).
//
// While it re-simulates, the client neither makes nor removes a cosmetic entity, so a C = 1 the controller does not need costs
// something. With every frame C = 1 the preview models of hero select were never taken away, and the skin list, which the graph
// empties for one tick, never showed it: both ticks came in one frame.
//
// So what counts is who made a change. A key whose last change was the server's own stepping of the component is one the client may
// have predicted another way: the next frame corrects. What came from outside (a message of the client, the mode or another entity, a
// variable the match wrote) or followed from that in the graph, however many steps later (runtime.Event.Told), the client cannot have
// predicted: the frame informs. The C++ server took only what a message changes at once as told. The screen closes some steps after
// the message that closes it, so that frame was a correction there, and it left one
// preview model (the C++ server's notes on the Practice Range).
//
// Such a change gets no C = 1 of its own later either. One used to follow within 32 command frames, for the records the client makes
// after a C = 0 frame (its own graphs react to what it applied), and it left hero select's preview models standing in the match:
// a C = 1 re-simulates the client's last round trip, record or not, and a preview script (graph 0x2906) started in it never saw the
// screen close (measured in the game on 2026-12-22 at 185 ms: 24 of 73 models stayed, 6 of 242 without that C = 1). The two of those 6
// a client probe logged came of the client's own undo (below), which re-simulates as a C = 1 does: 10 of 27 stayed when hero select was opened in the round trip before it.
// So a frame names a CmFD past the client's own frame, which leaves it nothing to re-simulate (names): 0 of 26 stayed then.
//
// The client undoes such a record itself, undoAge frames after it (0xa0b200), and nothing puts back what the record's frame had changed: #12318
// of 0xC90 (the player is alive) went back to false after every respawn (same runs). So what a C = 0 frame changed goes again, with
// C = 0, in every frame from just before the client undoes the first record it can have made of it to just after the last (repeats).

// repeatBefore and repeatAfter are how many command frames before the first undo and after the last one a change goes again. The
// client records at the frame it runs when it applies the change: the change's own, up to a round trip and its input buffer later, or
// after a C = 1 at that frame's CmFD (names).
const (
	repeatBefore = 2
	repeatAfter  = 8
)

// namedPast is how many command frames past the client's own a frame's CmFD is (names): a quarter of a second without a frame arriving.
const namedPast = 16

// confirmStale is how many command frames a C = 1 whose fate the transport never told (Stream.Fate) is waited for: two seconds,
// past any round trip a game keeps (a lost datagram is told within one round trip, link.Delivery).
const confirmStale = 125

// rollback decides the C bit of a controller's owner frames.
type rollback struct {
	seen     *Snapshot    // the capture of the last look
	seenSent bool         // a frame was made from it: others hold it
	gen      uint64       // the component's Generation at that look
	sentHeld *Snapshot    // what the client holds after the newest owner frame, nil before the first
	stepped  map[Key]bool // the keys changed since the last frame whose last change was the stepping's (note)
	changes  []Key        // scratch for comparisons within a controller
	// sinceConfirm holds each key's last command frame until an acknowledged C = 1 covers it.
	sinceConfirm map[Key]int
	// confirms are the C = 1 frames on their way, oldest first: each chunk is watched on the stream (Stream.Watch), since only
	// its own acknowledgement says the client applied a C = 1; a later C = 0 the client acknowledged carries no C bit.
	confirms []confirm
	// told holds each key a C = 0 frame changed, until it has gone again (repeats); again is repeats' answer.
	told  map[Key]toldKey
	again map[Key]int
	named int // the CmFD of the last frame (names)
	// ended holds the instances the server ended and the client still has, each with the command frame of its end, 0 once an
	// acknowledged C = 1 told that end (holds).
	ended map[int]int
}

// confirm is a C = 1 frame on its way: its chunk, its command frame (it covers what the frames up to it carried).
type confirm struct{ chunk, frame int }

// toldKey is the first and the last command frame at which C = 0 frames changed a key: the client undoes all its records with the
// oldest, so every change goes again from the undo of the first change of any key on.
type toldKey struct{ first, last int }

// newRollback starts from the body as it stands, and has the component tell it where told changes begin and end within a frame.
func newRollback(b *BodyScript) *rollback {
	r := &rollback{seen: b.capture(), gen: b.Comp.Generation(), stepped: map[Key]bool{}, sinceConfirm: map[Key]int{},
		told: map[Key]toldKey{}, again: map[Key]int{}, ended: map[int]int{}}
	b.Comp.Mark = func(stepping bool) { r.look(b, stepping) }
	return r
}

// look notes what changed since the last look: the stepping's when stepping is set, else told. An equal generation says nothing
// did, which spares the capture at nearly every look.
func (r *rollback) look(b *BodyScript, stepping bool) {
	gen := b.Comp.Generation()
	if gen == r.gen {
		return
	}
	r.gen = gen
	r.note(b, b.capture(), stepping)
}

// note takes what changed from the last look to now as the stepping's or as told, and makes now what the last look saw. A
// told change only takes its key out of stepped, so while stepped is empty a told look lists no keys: nearly every look is a
// told run's that changed nothing (no difference at 303,148 of 303,306 captures over 6000 ticks of the 133A replay).
func (r *rollback) note(b *BodyScript, now *Snapshot, stepping bool) {
	if stepping || len(r.stepped) > 0 {
		for _, k := range r.heldChanges(r.seen, now) {
			if stepping {
				r.stepped[k] = true
			} else {
				delete(r.stepped, k)
			}
		}
	}
	r.replaceSeen(b, now)
}

// replaceSeen makes now what the last look saw. A capture only looks saw, which no frame was made from, is free for the next capture:
// a controller captures several times a frame, and sends one of them.
func (r *rollback) replaceSeen(b *BodyScript, now *Snapshot) {
	if !r.seenSent {
		b.spareCapture = r.seen
	}
	r.seen, r.seenSent = now, false
}

// step runs one command frame of the component between two looks: what changed since the frame before is told, what the run leaves
// changed after the last told part of it (Mark) is the stepping's.
func (r *rollback) step(b *BodyScript, run func()) {
	r.look(b, false)
	run()
	r.look(b, true)
}

// decide is the C bit of the owner frame about to go: set when the stepping made the last change of a key the client holds, or when
// the client still has an instance that ended. The first owner frame corrects nothing: its caller passes proposed = false.
func (r *rollback) decide(b *BodyScript, proposed bool) bool {
	// The generation is taken and not compared: a change that did not count (a payload its class changed on its own) is found
	// here, and taken as told, since no look saw the stepping make it.
	r.gen = b.Comp.Generation()
	r.note(b, b.capture(), false)
	r.settle(b)
	r.noteEnded(b)
	if !proposed {
		return false
	}
	cause := ""
	if len(r.stepped) > 0 { // else no key of the difference is the stepping's
		for _, k := range r.heldChanges(r.sentHeld, r.seen) {
			if r.stepped[k] {
				cause = "the stepping changed " + k.String()
				break
			}
		}
	}
	for id, at := range r.ended {
		if cause == "" && r.holds(id) && !slices.ContainsFunc(r.confirms, func(c confirm) bool { return c.frame >= at }) {
			cause = fmt.Sprintf("instance %d ended", id)
		}
	}
	if cause == "" {
		return false
	}
	b.traceRollback("C = 1: %s", cause)
	return true
}

// noteEnded notes the instances the client holds that the server ended since the last frame.
func (r *rollback) noteEnded(b *BodyScript) {
	if r.sentHeld != nil {
		for id := range r.sentHeld.Instances {
			if _, live := r.seen.Instances[id]; !live {
				if _, known := r.ended[id]; !known {
					r.ended[id] = b.Frame
				}
			}
		}
	}
	for id, at := range r.ended {
		if _, live := r.seen.Instances[id]; live { // the id goes to another instance
			delete(r.ended, id)
		} else if at == 0 {
			if _, _, held := b.Stream.MayHaveOnOf(id); !held { // it went, and the client acknowledged that
				delete(r.ended, id)
			}
		}
	}
}

// holds reports whether an ended instance must stay on the client, with its states off, until a C = 1 that told its end is
// acknowledged. The client ends an instance itself when a timer of it runs out, and its undo (0xA0F5D0) uses the instance each record
// names without a check that it exists (0x99CAF0, 0x1B93140): one destroyed while a record names it crashed the game at the next C = 1
// or at the client's own undo (Baptiste's cooldown script 0x293E, 26 s after each Immortality Field, 2026-12-23). A C = 1 undoes and
// frees every record while the instance is there, and an instance with no state on makes no other.
func (r *rollback) holds(id int) bool { return r.ended[id] != 0 }

// names is the CmFD the owner frame about to go names: past the client's own frame when it applies it. After an undo, a C = 1's or its
// own, the client plays its inputs after the newest CmFD again (0xa0a780), and an opening of hero select among them left its preview
// model standing in the match. Past the client's frame there are none, and it predicts nothing of a controller they would have to bring
// back. The client skips a frame whose CmFD is not past the last one's, so it never goes back.
func (r *rollback) names(b *BodyScript) int {
	frame := b.Frame
	if done := b.Stream.Confirmed(); done > 0 {
		frame += min(b.Frame-done, confirmStale) + namedPast
	}
	r.named = max(r.named+1, frame)
	return r.named
}

// repeats are the keys whose change the client may undo about now, for the C = 0 frame about to go to carry again.
func (r *rollback) repeats(b *BodyScript) map[Key]int {
	clear(r.again)
	// The first grows while the client is silent, and applies what it was sent late; the second is where a C = 1 makes it record (names).
	late := max(b.Frame-b.Stream.Confirmed(), r.named-b.Frame)
	oldest := b.Frame
	for _, at := range r.told {
		oldest = min(oldest, at.first) // the client undoes every record with its oldest
	}
	for key, at := range r.told {
		switch {
		case b.Frame-at.last > undoAge+late+repeatAfter:
			delete(r.told, key)
		case b.Frame-oldest >= undoAge-repeatBefore:
			r.again[key] = at.last
		}
	}
	return r.again
}

// sent notes an owner frame that went: held is the client's state with it, keys what it carried, correction its C bit and chunk its
// number on the stream.
func (r *rollback) sent(b *BodyScript, held *Snapshot, keys KeySet, correction bool, chunk int) {
	before := r.sentHeld
	r.sentHeld = held
	clear(r.stepped)
	for key := range keys {
		if key.Kind != KindRM {
			r.sinceConfirm[key] = b.Frame
		}
	}
	if correction {
		r.confirms = append(r.confirms, confirm{chunk, b.Frame})
		b.Stream.Watch(chunk)
		return
	}
	changed := r.heldChanges(before, held)
	for _, key := range changed {
		if key.Kind != KindInstance { // the client undoes no instance a server frame made (0xA093E0)
			at, known := r.told[key]
			if !known {
				at.first = b.Frame
			}
			at.last = b.Frame
			r.told[key] = at
		}
	}
	if len(changed) > 0 && b.stateTrace {
		b.traceRollback("C = 0: told %s", keyList(changed))
	}
}

// settle takes what the transport told of the C = 1 frames on their way. One acknowledged covers what the frames up to its own
// carried, and every older one with it, so the next C = 1 need not carry that again (sinceConfirm). One lost (or replaced in the
// queue, or never told of for confirmStale frames) covers nothing: the next C = 1 carries it all. Only its own acknowledgement
// counts: a later C = 0's (BaseLast) does not say the client applied it.
func (r *rollback) settle(b *BodyScript) {
	upTo, arrived := 0, false
	kept := r.confirms[:0]
	for _, c := range r.confirms {
		switch fate := b.Stream.Fate(c.chunk); {
		case fate == FateArrived:
			upTo, arrived = max(upTo, c.frame), true
			b.Stream.Unwatch(c.chunk)
		case fate == FateLost || b.Frame-c.frame >= confirmStale:
			b.Stream.Unwatch(c.chunk)
		default:
			kept = append(kept, c)
		}
	}
	r.confirms = kept
	if !arrived {
		return
	}
	for key, frame := range r.sinceConfirm {
		if frame <= upTo {
			delete(r.sinceConfirm, key)
		}
	}
	for id, at := range r.ended {
		if at <= upTo {
			r.ended[id] = 0
		}
	}
	r.confirms = slices.DeleteFunc(r.confirms, func(c confirm) bool {
		if c.frame <= upTo {
			b.Stream.Unwatch(c.chunk)
			return true
		}
		return false
	})
}

// traceRollback logs a line of the C bit's decisions while the state trace is on.
func (b *BodyScript) traceRollback(format string, args ...any) {
	if !b.stateTrace || b.Comp.Warn() == nil || b.Comp.Warn().Log == nil {
		return
	}
	b.Comp.Warn().Log("[rollback] [frame %d] entity 0x%X %s", b.Frame, b.Entity, fmt.Sprintf(format, args...))
}

func (r *rollback) heldChanges(before, now *Snapshot) []Key {
	r.changes = appendHeldChanges(r.changes[:0], before, now)
	return r.changes
}

// appendHeldChanges appends the changed keys of what the client holds: an instance made, gone or moved, a
// variable's value or bindings, a networked state's being on or its payload. Timers are left out, since each side counts them itself.
// A nil before is a client that holds nothing yet.
func appendHeldChanges(out []Key, before, now *Snapshot) []Key {
	if before == nil {
		before = &Snapshot{}
	}
	// Each kind's changed keys are found from the two maps directly and only those are sorted: the union map and its sorted list
	// of every key, made per snapshot per tick, were a tenth of a tick. Same keys, same order (kind, then key).
	start := len(out)
	for id, a := range before.Instances {
		b, bOK := now.Instances[id]
		if !bOK || !sameInstance(a, b) {
			out = append(out, Key{Kind: KindInstance, A: id})
		}
	}
	for id := range now.Instances {
		if _, aOK := before.Instances[id]; !aOK {
			out = append(out, Key{Kind: KindInstance, A: id})
		}
	}
	if len(out) > start+1 {
		slices.SortFunc(out[start:], func(a, b Key) int { return cmp.Compare(a.A, b.A) })
	}
	WalkVars(before, now, func(k VarKey, a, b *SnapVar) {
		if a == nil || b == nil || !sameVar(a, b) {
			out = append(out, Key{Kind: KindVar, A: k[0], B: k[1]})
		}
	})
	// Compare states directly to avoid a call for each unchanged state.
	a, b := before.States.Flat(), now.States.Flat()
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		key := a[i].Key
		switch {
		case key == b[j].Key:
			equal := sameState(&a[i].Value, &b[j].Value)
			i, j = i+1, j+1
			if equal {
				continue
			}
		case comparePair(key, b[j].Key) < 0:
			i++
		default:
			key = b[j].Key
			j++
		}
		out = append(out, Key{Kind: KindState, A: key[0], B: key[1]})
	}
	for ; i < len(a); i++ {
		key := a[i].Key
		out = append(out, Key{Kind: KindState, A: key[0], B: key[1]})
	}
	for ; j < len(b); j++ {
		key := b[j].Key
		out = append(out, Key{Kind: KindState, A: key[0], B: key[1]})
	}
	return out
}

// String is the key as the trace writes it: "var 1/2114" is variable 2114 of instance 1, and instance 0 has the entity's variables.
func (k Key) String() string { return fmt.Sprintf("%v %d/%d", k.Kind, k.A, k.B) }

// keyList is the keys' texts in one line.
func keyList(keys []Key) string {
	texts := make([]string, len(keys))
	for i, k := range keys {
		texts[i] = k.String()
	}
	return strings.Join(texts, ", ")
}
