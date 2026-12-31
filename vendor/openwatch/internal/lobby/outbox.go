// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"errors"
	"net"
	"sync"
	"time"
)

// What may wait for one client to read before it is dropped. A client that reads has a few frames waiting at any moment,
// and a whole login is about a hundred kilobytes. The frames are two runs (MaxRun) and the reserve: the echoes of an edit's
// rule parts still wait when the snapshot that closes it sends all of them again, as a large send is spread (writeRate).
const (
	maxQueuedFrames = 2*MaxRun + runReserveFrames
	maxQueuedBytes  = 4 << 20
)

// A run (Server.SendRun) is many frames queued at once, such as a room's whole rule tree, faster than any connection
// carries them: it is queued only when the reserve stays free after it, for what else the client is sent meanwhile, so that a
// run never fills the outbox and drops a client that reads at its own pace.
const (
	runReserveFrames = 2048
	runReserveBytes  = maxQueuedBytes / 4
)

// MaxRun is the most messages one run may hold.
const MaxRun = 3072

var errBackedUp = errors.New("lobby: too many frames wait for the client")

// outbox is the frames waiting to be written to one client, framed and encrypted, oldest first. Any number of goroutines
// add to it and one writer takes from it.
type outbox struct {
	mu     sync.Mutex // guards the fields below
	moved  *sync.Cond // broadcast when a frame is added or written and when the outbox ends
	single [1][]byte
	frames [][]byte // the first may be in the middle of its write: it leaves when the write is done
	size   int      // bytes in frames
	taken  uint64   // frames ever added: a frame's place is the count with it
	sent   uint64   // frames ever written
	ended  bool
}

func newOutbox() *outbox {
	o := &outbox{}
	o.moved = sync.NewCond(&o.mu)
	o.frames = o.single[:0]
	return o
}

// push adds a frame and returns its place, the number of frames added with it. It fails with net.ErrClosed once the
// outbox has ended, and with errBackedUp when the frames waiting with this one pass the bounds; a frame that finds the
// outbox empty is always taken.
func (o *outbox) push(frame []byte) (uint64, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	switch {
	case o.ended:
		return 0, net.ErrClosed
	case len(o.frames) > 0 && (len(o.frames) >= maxQueuedFrames || o.size+len(frame) > maxQueuedBytes):
		return 0, errBackedUp
	}
	o.frames = append(o.frames, frame)
	o.size += len(frame)
	o.taken++
	o.moved.Broadcast()
	return o.taken, nil
}

// roomFor reports whether frames more frames, of size bytes in all, leave the run reserve free.
func (o *outbox) roomFor(frames, size int) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.frames)+frames <= maxQueuedFrames-runReserveFrames && o.size+size <= maxQueuedBytes-runReserveBytes
}

// pushRun adds frames in order as one step; the caller checked roomFor first, and since the writer only takes frames out,
// the room is still there. It fails with net.ErrClosed once the outbox has ended.
func (o *outbox) pushRun(frames [][]byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.ended {
		return net.ErrClosed
	}
	o.frames = append(o.frames, frames...)
	for _, frame := range frames {
		o.size += len(frame)
	}
	o.taken += uint64(len(frames))
	o.moved.Broadcast()
	return nil
}

// next waits for a frame and returns it, which stays in the outbox until written is called. It returns false once the
// outbox has ended.
func (o *outbox) next() ([]byte, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for len(o.frames) == 0 && !o.ended {
		o.moved.Wait()
	}
	if o.ended {
		return nil, false
	}
	return o.frames[0], true
}

// written takes the first frame out, once its write is done.
func (o *outbox) written() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.ended {
		return
	}
	o.size -= len(o.frames[0])
	o.frames[0] = nil
	o.single[0] = nil
	if len(o.frames) == 1 {
		o.frames = o.single[:0]
	} else {
		o.frames = o.frames[1:]
	}
	o.sent++
	o.moved.Broadcast()
}

// end drops the frames that wait and takes no more.
func (o *outbox) end() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ended = true
	o.frames, o.size = nil, 0
	o.single[0] = nil
	o.moved.Broadcast()
}

// drain waits until every frame has been written, the outbox has ended, or limit has passed.
func (o *outbox) drain(limit time.Duration) {
	o.wait(limit, func() bool { return len(o.frames) == 0 })
}

// drainTo waits until the frame at place (push) has been written, the outbox has ended, or limit has passed; frames added
// after it are not waited for.
func (o *outbox) drainTo(place uint64, limit time.Duration) {
	o.wait(limit, func() bool { return o.sent >= place })
}

// wait waits until done, asked with o.mu held, reports true, the outbox has ended, or limit has passed.
func (o *outbox) wait(limit time.Duration, done func() bool) {
	started := time.Now()
	o.mu.Lock()
	defer o.mu.Unlock()
	remaining := limit - time.Since(started)
	if remaining <= 0 || done() || o.ended {
		return
	}
	late := false
	timer := time.AfterFunc(remaining, func() {
		o.mu.Lock()
		late = true
		o.moved.Broadcast()
		o.mu.Unlock()
	})
	defer timer.Stop()
	for !done() && !o.ended && !late {
		o.moved.Wait()
	}
}

// waiting is how many frames, and how many bytes of them, wait.
func (o *outbox) waiting() (frames, size int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.frames), o.size
}
