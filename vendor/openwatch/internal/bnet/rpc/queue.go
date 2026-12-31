// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rpc

import (
	"slices"
	"sync"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/bnet/protocol"
)

// The login queue. A logon beyond the limit is answered, and its OnLogonComplete waits until a place is free;
// meanwhile the client is told how many wait ahead of it (OnLogonQueueUpdate) when that changes and every
// queueRefresh. The client gives up if an update arrives late.

// queueRefresh is how often a waiting client is told again. It is also the wait each update announces, so the client,
// which times out 5 s after the announced end (at earliest 45 s after the update), hears again first.
const queueRefresh = 20 * time.Second

// Queue holds the places of a limit on the accounts signed in at once, and the logons that wait for one. Servers that
// share a Queue share its limit: an account holds one place through any number of its connections on any of them.
// A connection's place and its turn belong to the queue's mu; its wait and what it sends to the connection's mu. A
// connection's goroutine takes its own mu, then the queue's; nothing takes a connection's mu under the queue's.
type Queue struct {
	// Admin reports whether an account is an admin (nil: none is), which never waits: it gets a place over the limit too, and counts
	// as any other then. It is set before the first logon, and runs with mu held.
	Admin func(account string) bool

	mu      sync.Mutex
	limit   int
	placed  map[*conn]bool // the connections whose logon holds a place
	waiting []*conn        // the logons that wait for a place, in order
}

// NewQueue returns an empty queue with a limit; 0: no limit, every logon gets a place.
func NewQueue(limit int) *Queue { return &Queue{limit: max(limit, 0), placed: map[*conn]bool{}} }

// Limit is the most accounts signed in at once; 0: no limit.
func (q *Queue) Limit() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.limit
}

// SetLimit changes the limit. A higher one gives the free places to the queue in its order; a lower one takes no place
// from anyone who holds one.
func (q *Queue) SetLimit(limit int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.limit = max(limit, 0)
	q.advance()
}

// Counts are how many accounts hold a place and how many logons wait.
func (q *Queue) Counts() (signedIn, waiting int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.accounts(), len(q.waiting)
}

// wait gives the connection's account a place, or puts the connection at the end of the queue and reports how many
// wait ahead of it.
func (q *Queue) wait(c *conn) (ahead int, waits bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.placed[c] || q.limit == 0 || q.holds(c.account) || len(q.waiting) == 0 && q.accounts() < q.limit || q.isAdmin(c.account) {
		q.placed[c] = true
		return 0, false
	}
	q.waiting = append(q.waiting, c)
	c.told = len(q.waiting) - 1
	c.wake = time.AfterFunc(queueRefresh, func() { q.tell(c) })
	return c.told, true
}

// leave takes a closed connection's place, or its turn, back, and reports which of the two it had.
func (q *Queue) leave(c *conn) (placed, waited bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	placed, waited = q.placed[c], slices.Contains(q.waiting, c)
	freed := placed || waited
	delete(q.placed, c)
	q.waiting = slices.DeleteFunc(q.waiting, func(w *conn) bool { return w == c })
	if freed {
		q.advance()
	}
	return placed, waited
}

// advance gives the free places to the queue in its order, and wakes each waiting connection that got one or whose
// count ahead changed.
func (q *Queue) advance() {
	rest := q.waiting[:0]
	for _, w := range q.waiting {
		if q.free(w.account) {
			q.placed[w] = true
			w.wake.Reset(0)
		} else {
			rest = append(rest, w)
		}
	}
	clear(q.waiting[len(rest):])
	q.waiting = rest
	for i, w := range q.waiting {
		if w.told != i {
			w.wake.Reset(0)
		}
	}
}

// free reports whether the account may have a place: there is no limit, one is free, it holds one already, or it is an admin.
func (q *Queue) free(account string) bool {
	return q.limit == 0 || q.accounts() < q.limit || q.holds(account) || q.isAdmin(account)
}

func (q *Queue) isAdmin(account string) bool { return q.Admin != nil && q.Admin(account) }

// holds reports whether a connection of the account holds a place.
func (q *Queue) holds(account string) bool {
	for c := range q.placed {
		if accounts.SameName(c.account, account) {
			return true
		}
	}
	return false
}

// accounts is how many accounts hold a place.
func (q *Queue) accounts() int {
	ids := map[uint64]bool{}
	for c := range q.placed {
		ids[accounts.ID(c.account)] = true
	}
	return len(ids)
}

// tell runs on a waiting connection's timer: it signs the connection in once it has a place, else tells it again how
// many wait ahead of it.
func (q *Queue) tell(c *conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.waiting {
		return
	}
	q.mu.Lock()
	if !q.placed[c] && q.isAdmin(c.account) { // made one while it waits
		q.advance()
	}
	placed, ahead := q.placed[c], slices.Index(q.waiting, c)
	if ahead >= 0 {
		c.told = ahead
		c.wake.Reset(queueRefresh)
	}
	q.mu.Unlock()
	switch {
	case placed:
		c.waiting = false
		c.server.signIn(c, nil)
	case ahead >= 0:
		q.sendPosition(c, ahead)
	}
}

// sendPosition tells a waiting client how many wait ahead of it. The wait ends, as far as the server can tell, at its
// next update in server time microseconds, matching Connect's server_time unit. The client displays the count once at
// least 10 wait with an end at least 5 s away, or from 1000 onward.
func (q *Queue) sendPosition(c *conn, ahead int) {
	end := c.server.cfg.Now().Add(queueRefresh).UnixMicro()
	c.sendNotification(protocol.AuthenticationClient, protocol.OnLogonQueueUpdate,
		protocol.LogonQueueUpdate(uint32(ahead), uint64(end), 0))
	c.logf("   -> OnLogonQueueUpdate with %d ahead", ahead)
}
