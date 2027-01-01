// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package replays

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openwatch/internal/sendpace"
)

// RequestsPerMinute is the requests one client address may make a minute: a ten-minute match is about sixty chunks, which
// the viewer fetches ahead, and it fetches the manifest again every 5 s while it plays (MEASURED).
const RequestsPerMinute = 600

// LoopbackRequestsPerMinute is the loopback address's: every game of the server's own PC and a reverse proxy on it
// (`--replays-url`) come from there, so it is ten clients' worth, still a bound on a proxy's flood.
const LoopbackRequestsPerMinute = 10 * RequestsPerMinute

// OverflowRequestsPerMinute is the requests a minute all the senders the budget table has no room for share.
const OverflowRequestsPerMinute = 4 * RequestsPerMinute

// streamCacheSize is how many built streams are kept: a viewer fetches the manifest and then every chunk of one replay;
// streamCacheBytes bounds what they hold together, and streamBuilds how many are built at once (each reads its whole file).
const (
	streamCacheSize  = 8
	streamCacheBytes = 512 << 20
	streamBuilds     = 2
)

// Handler is the View route: GET r/<id +0>-<id +8>/manifest.json and r/<id +0>-<id +8>/<chunk hash> of a stored replay, and
// a 404 for anything else. A replay is found by its match id only, which the lobby gives only to its players and to whoever
// found it by its code. Every request is logged in one line (rate limited per address and replay). Each address is held to
// RequestsPerMinute, loopback to LoopbackRequestsPerMinute; an IPv6 address counts as its /64 (budgetKey). Past the table's
// lookupKeys senders a new one is not refused: the senders the table has no room for share OverflowRequestsPerMinute, so
// whoever fills the table with addresses holds up only the others that came after it, and only to that shared bound.
func (s *Store) Handler() http.Handler {
	return &streamHandler{store: s, budget: map[string]window{}, cache: map[[2]uint64]*Stream{},
		building: map[[2]uint64]chan struct{}{}, builds: make(chan struct{}, streamBuilds)}
}

type streamHandler struct {
	store *Store

	mu       sync.Mutex
	budget   map[string]window
	overflow window // the senders past the table's bound, together (count's full)
	cache    map[[2]uint64]*Stream
	order    [][2]uint64
	bytes    int
	lines    requestLines
	// building is closed when the stream of its match is built (one build a match at a time), builds the builds under way
	building map[[2]uint64]chan struct{}
	builds   chan struct{}
	buildFn  func(context.Context, Entry, [2]uint64) (*Stream, error) // nil: h.build (tests may override)
}

// downloads is the rate remote replay downloads share, so that one does not fill the connection the game datagrams leave by
// (#647). Loopback downloads (the PC's own game viewer) are not paced: they stay on the machine and have no remote pacer to
// share. A replay's chunk is up to about a megabyte.
var downloads = sendpace.New(2 << 20)

// sliceTimeout is how long the client may take to read what it was sent, counted again for each slice.
const sliceTimeout = time.Minute

type requestLines struct {
	mu     sync.Mutex
	counts map[string]uint64
}

// due counts one more line of key and tells whether it is logged: the first time and then at each power of two.
func (l *requestLines) due(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.counts == nil || len(l.counts) >= lookupKeys {
		l.counts = map[string]uint64{}
	}
	l.counts[key]++
	n := l.counts[key]
	return n&(n-1) == 0
}

// budgetKey is the key a sender's requests count under: its address, an IPv6 one as its /64 (one network's, where a sender
// may take any address).
func budgetKey(from string) string {
	ip, err := netip.ParseAddr(from)
	if err != nil || !ip.Is6() || ip.Is4In6() || ip.IsLoopback() {
		return from
	}
	p, err := ip.Prefix(64)
	if err != nil {
		return from
	}
	return p.String()
}

func (h *streamHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-OpenWatch-License", "LicenseRef-OpenWatch-Snapshot-1.0")
	start := time.Now()
	from, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		from = r.RemoteAddr
	}
	status, size := http.StatusOK, 0
	match, name, ok := ParseStreamPath(r.URL.Path)
	defer func() {
		key := from + " " + strconv.Itoa(status)
		if ok {
			key += " " + StreamPath(match)
		}
		if h.lines.due(key) {
			h.store.log.Infof("[replays] HTTP %s %q from %s: %d, %d bytes in %s (agent %q)", r.Method, r.URL.Path, from, status,
				size, time.Since(start).Round(time.Millisecond), r.Header.Get("X-Powered-By"))
		}
	}()
	loopback := false
	if ip, err := netip.ParseAddr(from); err == nil {
		loopback = ip.Unmap().IsLoopback()
	}
	most := RequestsPerMinute
	if loopback {
		most = LoopbackRequestsPerMinute
	}
	h.mu.Lock()
	n := count(h.budget, budgetKey(from), start, time.Minute)
	if n == full {
		if start.Sub(h.overflow.start) >= time.Minute {
			h.overflow = window{start: start}
		}
		h.overflow.n++
		n, most = h.overflow.n, OverflowRequestsPerMinute
	}
	h.mu.Unlock()
	if n > most {
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many requests", status)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		status = http.StatusMethodNotAllowed
		http.Error(w, "method not allowed", status)
		return
	}
	if !ok {
		status = http.StatusNotFound
		http.NotFound(w, r)
		return
	}
	st, err := h.stream(r.Context(), match)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusRequestTimeout
			if r.Context().Err() == nil {
				http.Error(w, "request canceled", status)
			}
			return
		}
		status = http.StatusNotFound
		http.NotFound(w, r)
		if !errors.Is(err, ErrNoReplay) {
			h.store.log.Warnf("[replays] The replay %s cannot be streamed: %v", StreamPath(match), err)
		}
		return
	}
	var body []byte
	if name == manifestFileName {
		body = st.Manifest
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
	} else if body, ok = st.Chunks[strings.ToLower(name)]; ok {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	} else {
		status = http.StatusNotFound
		http.NotFound(w, r)
		return
	}
	size = len(body)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodGet {
		deadline := http.NewResponseController(w)
		for part := range slices.Chunk(body, sendpace.Slice) {
			if r.Context().Err() != nil {
				return
			}
			if !loopback {
				downloads.Wait(r.Context(), len(part))
				if r.Context().Err() != nil {
					return
				}
			}
			_ = deadline.SetWriteDeadline(time.Now().Add(sliceTimeout)) // the wait is not the client's; no deadline to set in a test's recorder
			if _, err := w.Write(part); err != nil {
				return
			}
		}
	}
}

// stream is the stream of the stored replay of match, built once and kept among the last streamCacheSize (streamCacheBytes in
// all). A request for a stream being built waits for that build; at most streamBuilds are built at once. A replay the store
// dropped is not served from the cache.
func (h *streamHandler) stream(ctx context.Context, match [2]uint64) (*Stream, error) {
	e, ok := h.store.Get(match)
	if !ok {
		return nil, ErrNoReplay
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h.mu.Lock()
		if st, ok := h.cache[match]; ok {
			h.mu.Unlock()
			return st, nil
		}
		wait, busy := h.building[match]
		if !busy {
			done := make(chan struct{})
			h.building[match] = done
			h.mu.Unlock()
			defer func() {
				h.mu.Lock()
				delete(h.building, match)
				close(done)
				h.mu.Unlock()
			}()
			if h.buildFn != nil {
				return h.buildFn(ctx, e, match)
			}
			return h.build(ctx, e, match)
		}
		h.mu.Unlock()
		select {
		case <-wait: // its build ended: the cache has it, or this request builds it again
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// build reads and builds match's stream, one of at most streamBuilds at once, and keeps it.
func (h *streamHandler) build(ctx context.Context, e Entry, match [2]uint64) (*Stream, error) {
	select {
	case h.builds <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-h.builds }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.ReadFile(h.store.Path(e))
	if err != nil {
		return nil, err
	}
	st, err := BuildStream(file, match)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cache[match] = st
	h.order = append(h.order, match)
	h.bytes += st.Bytes()
	for len(h.order) > 1 && (len(h.order) > streamCacheSize || h.bytes > streamCacheBytes) {
		old := h.order[0]
		h.order = h.order[1:]
		h.bytes -= h.cache[old].Bytes()
		delete(h.cache, old)
	}
	return st, nil
}
