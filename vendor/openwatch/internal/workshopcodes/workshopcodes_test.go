// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshopcodes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// slack is the clock's grain between the fetcher's wait and the test server's stamps (Windows timers: about 1 ms).
const slack = 10 * time.Millisecond

const export = "settings\n{\n\tmain\n\t{\n\t\tDescription: \"test\"\n\t}\n}\n"

// site is a stand-in for workshop.codes: CODE.json names the snippet, get-snippet/CODE is the export.
type site struct {
	mu    sync.Mutex
	times []time.Time
	paths []string
	heads []http.Header
}

func (s *site) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.times, s.paths, s.heads = append(s.times, time.Now()), append(s.paths, r.URL.Path), append(s.heads, r.Header.Clone())
	s.mu.Unlock()
	switch r.URL.Path {
	case "/ABCD.json":
		_, _ = w.Write([]byte(`{"code":"ABCD","title":"t","snippet_url":"http://` + r.Host + `/get-snippet/ABCD"}`))
	case "/get-snippet/ABCD":
		_, _ = w.Write([]byte(export))
	case "/EVIL.json":
		_, _ = w.Write([]byte(`{"code":"EVIL","snippet_url":"http://elsewhere.invalid/x"}`))
	case "/HUGE.json":
		_, _ = w.Write([]byte(`{"code":"HUGE","snippet_url":"http://` + r.Host + `/get-snippet/HUGE"}`))
	case "/get-snippet/HUGE":
		_, _ = w.Write([]byte(strings.Repeat("{", maxSnippet+1)))
	default:
		http.NotFound(w, r)
	}
}

func newTest(t *testing.T) (*Fetcher, *site) {
	s := &site{}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	f := New(t.TempDir())
	f.Base, f.Delay = srv.URL, 150*time.Millisecond
	return f, s
}

func TestAFetchedCodeIsKeptAndAskedPolitely(t *testing.T) {
	f, s := newTest(t)
	text, from, err := f.Get(context.Background(), "abcd")
	if err != nil || text != export || from != "fetched" {
		t.Fatalf("Get = %q, %q, %v", text, from, err)
	}
	if strings.Join(s.paths, " ") != "/ABCD.json /get-snippet/ABCD" {
		t.Fatalf("requests %v", s.paths)
	}
	if gap := s.times[1].Sub(s.times[0]); gap < f.Delay-slack {
		t.Fatalf("the snippet came %v after the JSON, want at least %v", gap, f.Delay)
	}
	for _, h := range s.heads {
		if h.Get("User-Agent") != DefaultUserAgent || h.Get("Cookie") != "" || h.Get("Referer") != "" {
			t.Fatalf("headers %v", h)
		}
	}
	if raw, err := os.ReadFile(f.Path("ABCD")); err != nil || string(raw) != export {
		t.Fatalf("kept file %q, %v", raw, err)
	}
	// Later imports read the folder, even offline.
	f.Offline = func() bool { return true }
	if text, from, err := f.Get(context.Background(), "ABCD"); err != nil || text != export || from != "kept" || len(s.paths) != 2 {
		t.Fatalf("second Get = %q, %q, %v after %d requests", text, from, err, len(s.paths))
	}
}

func TestOfflineAndFailures(t *testing.T) {
	f, s := newTest(t)
	f.Offline = func() bool { return true }
	if _, _, err := f.Get(context.Background(), "ABCD"); !errors.Is(err, ErrOffline) || len(s.paths) != 0 {
		t.Fatalf("offline Get: %v after %d requests", err, len(s.paths))
	}
	// A file the operator put in the folder is found offline.
	if err := os.WriteFile(f.Path("USER1"), []byte(export), 0o644); err != nil {
		t.Fatal(err)
	}
	if text, from, err := f.Get(context.Background(), "user1"); err != nil || text != export || from != "kept" {
		t.Fatalf("user file: %q, %q, %v", text, from, err)
	}
	f.Offline = nil
	for _, code := range []string{"AB", "ABCDEFG", "AB/CD", "../x", "AB CD"} {
		if _, _, err := f.Get(context.Background(), code); err == nil {
			t.Fatalf("code %q was taken", code)
		}
	}
	if len(s.paths) != 0 {
		t.Fatalf("bad codes reached the site: %v", s.paths)
	}
	for _, code := range []string{"NONE", "EVIL", "HUGE"} {
		if _, _, err := f.Get(context.Background(), code); err == nil {
			t.Fatalf("code %s: no error", code)
		}
		if _, ok := f.Kept(code); ok {
			t.Fatalf("code %s was kept", code)
		}
	}
	for _, p := range s.paths {
		if strings.Contains(p, "elsewhere") {
			t.Fatalf("followed a snippet off the site: %v", s.paths)
		}
	}
	for i := 1; i < len(s.times); i++ {
		if gap := s.times[i].Sub(s.times[i-1]); gap < f.Delay-slack {
			t.Fatalf("requests %d and %d %v apart", i-1, i, gap)
		}
	}
}

func TestCrossOriginRedirectIsRefused(t *testing.T) {
	otherHit := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHit = true
		_, _ = w.Write([]byte(export))
	}))
	defer other.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/REDR.json":
			http.Redirect(w, r, other.URL+"/secret", http.StatusFound)
		case "/REDS.json":
			_, _ = w.Write([]byte(`{"code":"REDS","snippet_url":"http://` + r.Host + `/get-snippet/REDS"}`))
		case "/get-snippet/REDS":
			http.Redirect(w, r, other.URL+"/secret", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	f := New(t.TempDir())
	f.Base, f.Delay = srv.URL, 0
	for _, code := range []string{"REDR", "REDS"} {
		if _, _, err := f.Get(context.Background(), code); err == nil {
			t.Fatalf("code %s followed cross-origin redirect", code)
		}
	}
	if otherHit {
		t.Fatal("cross-origin redirect target was reached")
	}
}

func TestGetHonorsContextCancellationWhileWaitingForSlot(t *testing.T) {
	inFlight := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/SLOW.json" {
			close(inFlight)
			<-release
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	f := New(t.TempDir())
	f.Base, f.Delay = srv.URL, 0

	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		_, _, _ = f.Get(context.Background(), "SLOW")
	}()
	<-inFlight

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := f.Get(ctx, "WAIT")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked Get returned %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("blocked Get took %v to abort on context cancellation", elapsed)
	}
	close(release)
	<-done1
}

func TestKeptCacheEnforcesFileAndByteCaps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".json") {
			code := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".json")
			_, _ = w.Write([]byte(`{"code":"` + code + `","snippet_url":"http://` + r.Host + `/get-snippet/` + code + `"}`))
			return
		}
		_, _ = w.Write([]byte(export))
	}))
	defer srv.Close()

	dir := t.TempDir()
	f := New(dir)
	f.Base, f.Delay = srv.URL, 0
	f.MaxKeptFiles = 3
	f.MaxKeptBytes = int64(len(export)*2 + 10)

	codes := []string{"AAA1", "BBB2", "CCC3", "DDD4"}
	for i, code := range codes {
		if _, from, err := f.Get(context.Background(), code); err != nil || from != "fetched" {
			t.Fatalf("Get(%s) = %q, %v", code, from, err)
		}
		// Ensure distinct mtimes across fast filesystems.
		mt := time.Now().Add(time.Duration(i) * time.Second)
		_ = os.Chtimes(f.Path(code), mt, mt)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	var totalBytes int64
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".txt") {
			info, err := entry.Info()
			if err != nil {
				t.Fatal(err)
			}
			count++
			totalBytes += info.Size()
		}
	}
	if count > 2 || totalBytes > f.MaxKeptBytes {
		t.Fatalf("cache kept %d files (%d bytes), want <= 2 files and <= %d bytes", count, totalBytes, f.MaxKeptBytes)
	}
	if _, ok := f.Kept("DDD4"); !ok {
		t.Fatal("newest code DDD4 was not kept")
	}
}
