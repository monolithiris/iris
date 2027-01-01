// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package replays

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/sendpace"
)

// manifestDoc mirrors manifest.json with strict types: integers for u32 fields and decimals for float fields.
type manifestDoc struct {
	Version int  `json:"version"`
	Final   bool `json:"final"`
	Header  struct {
		Magic, Build, Map, Mode, Flags, TickMS, StepMS uint32
		InstanceID                                     struct {
			SeqHi uint32 `json:"seq_hi"`
			SeqLo uint32 `json:"seq_lo"`
			SrcHi uint32 `json:"src_hi"`
			SrcLo uint32 `json:"src_lo"`
		} `json:"instance_id"`
	} `json:"header"`
	Channels []struct {
		Channel int `json:"channel"`
		Chunks  []struct {
			Offset    uint64      `json:"offset"`
			Time      json.Number `json:"time"`
			End       json.Number `json:"end"`
			Size      uint32      `json:"size"`
			Hash      string      `json:"hash"`
			Keyframes []struct {
				T json.Number `json:"t"`
				O uint32      `json:"o"`
			} `json:"keyframes"`
		} `json:"chunks"`
	} `json:"channels"`
}

func decodeManifest(t *testing.T, raw []byte) manifestDoc {
	t.Helper()
	var doc manifestDoc
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("manifest %s: %v", raw, err)
	}
	return doc
}

func isDouble(n json.Number) bool { return strings.ContainsAny(string(n), ".eE") }

func TestTheStreamIsAManifestTheClientsStrictReaderTakesAndChunksThatStartAtSnapshots(t *testing.T) {
	file := reelFile(t, 2000, heroSelect)
	id := [2]uint64{0x16ac2d93056c83bd, 0x2c51dd562d3823fd}
	st, err := BuildStream(file, id)
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeManifest(t, st.Manifest)
	h := doc.Header
	if doc.Version != 1 || !doc.Final || h.Magic != binary.LittleEndian.Uint32(file) || h.Build != ClientBuild ||
		h.Map != 0x66D || h.Mode != 0x17 || h.Flags != 0 || h.TickMS != 16 {
		t.Fatalf("header %+v", h)
	}
	if got := [2]uint64{uint64(h.InstanceID.SeqHi)<<32 | uint64(h.InstanceID.SeqLo), uint64(h.InstanceID.SrcHi)<<32 |
		uint64(h.InstanceID.SrcLo)}; got != id {
		t.Fatalf("instance id %x, want the folder's %x", got, id)
	}
	if len(doc.Channels) != 1 || doc.Channels[0].Channel != 1 || len(doc.Channels[0].Chunks) < 2 {
		t.Fatalf("channels %+v", doc.Channels)
	}
	number, offset := uint32(0), uint64(0)
	for k, c := range doc.Channels[0].Chunks {
		if !isDouble(c.Time) || !isDouble(c.End) {
			t.Fatalf("chunk %d: time %s and end %s need a decimal point", k, c.Time, c.End)
		}
		data, ok := st.Chunks[c.Hash]
		sum := sha256.Sum256(data)
		if !ok || hex.EncodeToString(sum[:]) != c.Hash || int(c.Size) != len(data) || c.Offset != offset {
			t.Fatalf("chunk %d: named %s, %d bytes, offset %d", k, c.Hash, c.Size, c.Offset)
		}
		body, err := unzstdRaw(data)
		if err != nil {
			t.Fatalf("chunk %d: %v", k, err)
		}
		offset += uint64(len(body))
		if len(c.Keyframes) == 0 || c.Keyframes[0].O != 0 || c.Keyframes[0].T != c.Time {
			t.Fatalf("chunk %d does not start at a snapshot: %+v", k, c.Keyframes)
		}
		for _, kf := range c.Keyframes {
			if !isDouble(kf.T) || binary.LittleEndian.Uint32(body[kf.O:])&snapshotBit == 0 {
				t.Fatalf("chunk %d: seek point %+v is not a snapshot", k, kf)
			}
		}
		// every frame of the chunk reads back with the reel's grammar, numbered one after the other
		for pos := 0; pos < len(body); {
			n := binary.LittleEndian.Uint32(body[pos:]) &^ snapshotBit
			if n != number+1 {
				t.Fatalf("chunk %d: frame number %d after %d", k, n, number)
			}
			number = n
			pos += frameHeaderSize + int(binary.LittleEndian.Uint32(body[pos+8:]))
		}
		if k == 0 {
			if c.Time != "0.0" {
				t.Fatalf("the stream starts at %s, not 0", c.Time)
			}
			// snapshots at frames 0, 63, 126 and 189; the players come at frame 150, so the first with them is 189
			if tick := binary.LittleEndian.Uint32(body[4:]); tick != 1000+189 {
				t.Fatalf("the stream starts at tick %d, want the first snapshot with a player (1189)", tick)
			}
		}
		if last := k == len(doc.Channels[0].Chunks)-1; !last {
			start, _ := c.Time.Float64()
			end, _ := c.End.Float64()
			if end-start < ChunkSeconds {
				t.Fatalf("chunk %d holds %.3f s", k, end-start)
			}
		}
	}
	if number != 2000-189 {
		t.Fatalf("%d frames streamed, want %d", number, 2000-189)
	}
}

func TestARecordingWhosePlayersNeverComeStreamsFromItsFirstFrame(t *testing.T) {
	st, err := BuildStream(reelFile(t, 200, func(int) int { return 2 }), [2]uint64{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeManifest(t, st.Manifest)
	body, _ := unzstdRaw(st.Chunks[doc.Channels[0].Chunks[0].Hash])
	if tick := binary.LittleEndian.Uint32(body[4:]); tick != 1000 {
		t.Fatalf("starts at tick %d", tick)
	}
}

func TestAFileThatIsNoReelIsRefused(t *testing.T) {
	for _, file := range [][]byte{nil, []byte("prp"), bytes.Repeat([]byte{0}, 0xa9), reelFile(t, 3, heroSelect)[:0xa9+10]} {
		if _, err := BuildStream(file, [2]uint64{1, 2}); err == nil {
			t.Fatalf("%d bytes streamed", len(file))
		}
	}
}

func TestTheViewRouteServesTheExactBytesAndAnswersAnythingElseWithA404(t *testing.T) {
	s := openStore(t, 0)
	e := match(7, t0, 10)
	stored, _, err := s.File(e, writeReel(t, t.TempDir(), reelFile(t, 400, heroSelect)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler()) // 127.0.0.1 and a free port
	defer srv.Close()
	get := func(method, path string) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, body
	}
	file, err := os.ReadFile(s.Path(stored))
	if err != nil {
		t.Fatal(err)
	}
	want, err := BuildStream(file, stored.Match)
	if err != nil {
		t.Fatal(err)
	}
	base := "/" + StreamPath(stored.Match)
	if code, body := get("GET", base+"manifest.json"); code != 200 || !bytes.Equal(body, want.Manifest) {
		t.Fatalf("manifest: %d, %d bytes", code, len(body))
	}
	for name, data := range want.Chunks {
		if code, body := get("GET", base+name); code != 200 || !bytes.Equal(body, data) {
			t.Fatalf("chunk %s: %d, %d bytes", name, code, len(body))
		}
		if code, body := get("HEAD", base+strings.ToUpper(name)); code != 200 || len(body) != 0 {
			t.Fatalf("HEAD of chunk %s: %d", name, code)
		}
	}
	for _, path := range []string{
		"/" + StreamPath([2]uint64{8, 8 << 8}) + "manifest.json", // no such replay
		base + strings.Repeat("0", 64),                           // no such chunk
		base, "/", "/" + stored.File, "/r/16ac2d93056c83bd/manifest.json", "/r/xyz-abc/manifest.json",
	} {
		if code, _ := get("GET", path); code != 404 {
			t.Fatalf("GET %s: %d, want 404", path, code)
		}
	}
	if code, _ := get("POST", base+"manifest.json"); code != 405 {
		t.Fatalf("POST: %d", code)
	}
}

// remoteAddrConn and remoteAddrListener make httptest's loopback server see every connection as coming from addr, so tests
// can exercise the remote-client pacing without binding a second interface.
type remoteAddrConn struct {
	net.Conn
	addr net.Addr
}

func (c remoteAddrConn) RemoteAddr() net.Addr { return c.addr }

type remoteAddrListener struct {
	net.Listener
	addr net.Addr
}

func (l remoteAddrListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return remoteAddrConn{c, l.addr}, nil
}

// Catches (review of #651): a remote download cut off by the server's write timeout while it waits for its turn, and a remote
// download that does not wait for its turn. Loopback is exempt from pacing (the PC's own viewer).
func TestADownloadThatWaitsForItsTurnIsNotCutOff(t *testing.T) {
	was := downloads
	defer func() { downloads = was }()
	downloads = sendpace.New(sendpace.Slice)                 // a slice a second
	downloads.Wait(context.Background(), sendpace.Slice*3/4) // another download's: the next waits 750 ms
	s := openStore(t, 0)
	stored, _, err := s.File(match(7, t0, 10), writeReel(t, t.TempDir(), reelFile(t, 400, heroSelect)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(s.Handler())
	srv.Listener = remoteAddrListener{srv.Listener, &net.TCPAddr{IP: net.ParseIP("192.0.2.7"), Port: 50000}}
	srv.Config.WriteTimeout = 200 * time.Millisecond
	srv.Start()
	defer srv.Close()
	start := time.Now()
	resp, err := http.Get(srv.URL + "/" + StreamPath(stored.Match) + "manifest.json")
	if err != nil {
		t.Fatalf("cut off after %v: %v", time.Since(start), err)
	}
	defer resp.Body.Close()
	if body, err := io.ReadAll(resp.Body); err != nil || int64(len(body)) != resp.ContentLength || len(body) == 0 {
		t.Fatalf("%d of %d bytes: %v", len(body), resp.ContentLength, err)
	}
	if took := time.Since(start); took < 400*time.Millisecond {
		t.Errorf("the download came after %v, want it to wait for its turn", took)
	}
}

// TestLoopbackDownloadIsNotPaced: the PC's own game viewer fetches local chunks without waiting on the shared remote pacer.
func TestLoopbackDownloadIsNotPaced(t *testing.T) {
	was := downloads
	defer func() { downloads = was }()
	downloads = sendpace.New(sendpace.Slice)                 // a slice a second
	downloads.Wait(context.Background(), sendpace.Slice*3/4) // a remote download's: a paced loopback request would wait 750 ms
	s := openStore(t, 0)
	stored, _, err := s.File(match(8, t0, 10), writeReel(t, t.TempDir(), reelFile(t, 400, heroSelect)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler()) // 127.0.0.1
	defer srv.Close()
	start := time.Now()
	resp, err := http.Get(srv.URL + "/" + StreamPath(stored.Match) + "manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, err := io.ReadAll(resp.Body); err != nil || int64(len(body)) != resp.ContentLength || len(body) == 0 {
		t.Fatalf("%d of %d bytes: %v", len(body), resp.ContentLength, err)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("loopback download took %v, want it unpaced", took)
	}
}

// TestTheViewRouteHoldsOneAddressToItsRequestBudget: a client past RequestsPerMinute is answered 429; loopback (the games of the
// server's own PC, a reverse proxy on it) only past LoopbackRequestsPerMinute.
func TestTheViewRouteHoldsOneAddressToItsRequestBudget(t *testing.T) {
	s := openStore(t, 0)
	h := s.Handler()
	last := func(remote string, n int) int {
		code := 0
		for range n {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/r/0000000000000001-0000000000000002/manifest.json", nil)
			r.RemoteAddr = remote
			h.ServeHTTP(w, r)
			code = w.Code
		}
		return code
	}
	if got := last("192.0.2.7:50000", RequestsPerMinute+1); got != http.StatusTooManyRequests {
		t.Fatalf("request %d of one address answered %d", RequestsPerMinute+1, got)
	}
	if got := last("192.0.2.8:50000", 1); got != http.StatusNotFound {
		t.Fatalf("another address answered %d", got)
	}
	if got := last("127.0.0.1:50000", 2*RequestsPerMinute); got != http.StatusNotFound {
		t.Fatalf("loopback answered %d after %d requests", got, 2*RequestsPerMinute)
	}
	if got := last("127.0.0.1:50000", LoopbackRequestsPerMinute); got != http.StatusTooManyRequests {
		t.Fatalf("loopback past its bound answered %d", got)
	}
}

// TestTheViewRouteCountsAnIPv6NetworkAsOneSenderAndRefusesNoNewcomerWhenFull: the addresses of one IPv6 /64 share one budget,
// so taking a new address per request gains nothing; and once the table holds lookupKeys senders a new one is still served,
// from the shared OverflowRequestsPerMinute, so filling the table does not shut everyone else out.
func TestTheViewRouteCountsAnIPv6NetworkAsOneSenderAndRefusesNoNewcomerWhenFull(t *testing.T) {
	s := openStore(t, 0)
	h := s.Handler()
	get := func(remote string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/r/0000000000000001-0000000000000002/manifest.json", nil)
		r.RemoteAddr = remote
		h.ServeHTTP(w, r)
		return w.Code
	}
	code := 0
	for i := range RequestsPerMinute + 1 {
		code = get(fmt.Sprintf("[2001:db8:0:1::%x]:50000", i+1))
	}
	if code != http.StatusTooManyRequests {
		t.Fatalf("request %d from one /64, each from a new address, answered %d", RequestsPerMinute+1, code)
	}
	if got := get("[2001:db8:0:2::1]:50000"); got != http.StatusNotFound {
		t.Fatalf("another /64 answered %d", got)
	}
	for i := range lookupKeys {
		get(fmt.Sprintf("198.%d.%d.%d:50000", i>>16&0xFF, i>>8&0xFF, i&0xFF))
	}
	if got := get("203.0.113.9:50000"); got != http.StatusNotFound {
		t.Fatalf("a new sender after the table filled answered %d, want it served", got)
	}
	code = 0
	for range OverflowRequestsPerMinute + 1 {
		code = get("203.0.113.10:50000")
	}
	if code != http.StatusTooManyRequests {
		t.Fatalf("the senders past the table were not held to OverflowRequestsPerMinute: %d", code)
	}
}

// TestManyFirstRequestsForOneReplayBuildItOnce: requests that come together for a replay not built yet wait for one build and
// all get that stream.
func TestManyFirstRequestsForOneReplayBuildItOnce(t *testing.T) {
	s := openStore(t, 0)
	stored, _, err := s.File(match(7, t0, 10), writeReel(t, t.TempDir(), reelFile(t, 400, heroSelect)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler().(*streamHandler)
	got := make([]*Stream, 16)
	var wg sync.WaitGroup
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := h.stream(context.Background(), stored.Match)
			if err != nil {
				t.Error(err)
			}
			got[i] = st
		}()
	}
	wg.Wait()
	for i, st := range got {
		if st == nil || st != got[0] {
			t.Fatalf("request %d got another stream than the first", i)
		}
	}
}

func TestStreamBuildPanicCleansUpAndWakesWaiters(t *testing.T) {
	s := openStore(t, 0)
	stored, _, err := s.File(match(9, t0, 10), writeReel(t, t.TempDir(), reelFile(t, 200, heroSelect)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler().(*streamHandler)
	started := make(chan struct{})
	release := make(chan struct{})
	first := true
	var mu sync.Mutex
	h.buildFn = func(ctx context.Context, e Entry, id [2]uint64) (*Stream, error) {
		mu.Lock()
		isFirst := first
		first = false
		mu.Unlock()
		if isFirst {
			close(started)
			<-release
			panic("boom")
		}
		return h.build(ctx, e, id)
	}

	panicked := make(chan any, 1)
	go func() {
		defer func() { panicked <- recover() }()
		_, _ = h.stream(context.Background(), stored.Match)
	}()
	<-started

	waiterDone := make(chan error, 1)
	go func() {
		st, err := h.stream(context.Background(), stored.Match)
		if err == nil && st == nil {
			err = errors.New("nil stream")
		}
		waiterDone <- err
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)

	if r := <-panicked; r != "boom" {
		t.Fatalf("expected panic boom, got %v", r)
	}
	select {
	case err := <-waiterDone:
		if err != nil {
			t.Fatalf("waiter failed after builder panic: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiter deadlocked after builder panic")
	}
}

func TestStreamHonorsContextCancellationWhileWaitingAndOnSemaphore(t *testing.T) {
	s := openStore(t, 0)
	stored, _, err := s.File(match(10, t0, 10), writeReel(t, t.TempDir(), reelFile(t, 200, heroSelect)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler().(*streamHandler)

	// 1. Cancel while waiting for an in-flight build of the same match.
	block := make(chan struct{})
	h.mu.Lock()
	h.building[stored.Match] = block
	h.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	if _, err := h.stream(ctx, stored.Match); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting on in-flight build returned %v, want context.Canceled", err)
	}
	h.mu.Lock()
	delete(h.building, stored.Match)
	close(block)
	h.mu.Unlock()

	// 2. Cancel while waiting for the builds semaphore.
	for range streamBuilds {
		h.builds <- struct{}{}
	}
	defer func() {
		for range streamBuilds {
			<-h.builds
		}
	}()
	ctx2, cancel2 := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel2()
	}()
	if _, err := h.stream(ctx2, stored.Match); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting on builds semaphore returned %v, want context.Canceled", err)
	}
}
