// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package workshopcodes finds the Workshop text export of a retail share code: from the server's folder of kept codes
// (local/workshop-codes/CODE.txt, a file the site gave earlier or one the operator put there), else from workshop.codes,
// whose answer is kept in that folder so the next import of the code needs no network.
//
// The site is asked politely: one request at a time, at least Delay apart (its robots.txt asks Crawl-delay 3), with a
// User-Agent that names the project, a timeout and a size bound. Nothing but the code goes to it: no cookie, no
// referrer, no account or player name.
package workshopcodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// The site's defaults.
const (
	DefaultBase         = "https://workshop.codes"
	DefaultUserAgent    = "OpenWatch-workshop-import/1.0"
	DefaultDelay        = 3 * time.Second  // robots.txt: Crawl-delay 3
	DefaultTimeout      = 15 * time.Second // per request
	DefaultMaxKeptFiles = 500              // at most this many cached exports in local/workshop-codes/
	DefaultMaxKeptBytes = 64 << 20         // at most 64 MiB of cached exports on disk
	maxJSON             = 64 << 10
	maxSnippet          = 2 << 20 // an export is text; the largest seen are a few hundred KB
)

// ErrOffline is a code the folder does not hold while fetching is off.
var ErrOffline = errors.New("workshop codes: not kept here, and fetching is off")

// Fetcher finds codes. The zero value is not usable: make one with New.
type Fetcher struct {
	Dir       string // the folder of kept codes (CODE.txt)
	Base      string // the site (DefaultBase)
	UserAgent string
	Delay     time.Duration // between two requests to the site
	Client    *http.Client
	// Offline reports whether fetching is off now (nil: never); kept codes are still found.
	Offline func() bool
	// MaxKeptFiles and MaxKeptBytes cap the local/workshop-codes/ cache directory (zero uses defaults).
	MaxKeptFiles int
	MaxKeptBytes int64

	semOnce sync.Once
	sem     chan struct{} // 1-buffered semaphore serializing fetches while honoring ctx.Done()
	last    time.Time     // when the last request to the site was sent (guarded by sem)
}

// New is a Fetcher of the site that keeps its codes in dir.
func New(dir string) *Fetcher {
	f := &Fetcher{
		Dir:          dir,
		Base:         DefaultBase,
		UserAgent:    DefaultUserAgent,
		Delay:        DefaultDelay,
		MaxKeptFiles: DefaultMaxKeptFiles,
		MaxKeptBytes: DefaultMaxKeptBytes,
		Client: &http.Client{
			Timeout:       DefaultTimeout,
			CheckRedirect: sameOriginRedirect,
		},
	}
	return f
}

func sameOriginRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("workshop codes: too many redirects")
	}
	origin := via[0].URL
	if !strings.EqualFold(req.URL.Scheme, origin.Scheme) || !strings.EqualFold(req.URL.Host, origin.Host) {
		return fmt.Errorf("workshop codes: refused cross-origin redirect to %s://%s", req.URL.Scheme, req.URL.Host)
	}
	return nil
}

func (f *Fetcher) acquire(ctx context.Context) error {
	f.semOnce.Do(func() {
		f.sem = make(chan struct{}, 1)
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case f.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *Fetcher) release() { <-f.sem }

// Valid reports whether code is a code: 4 to 6 letters and digits.
func Valid(code string) bool {
	if len(code) < 4 || len(code) > 6 {
		return false
	}
	for _, c := range code {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// Path is where the code's export is kept.
func (f *Fetcher) Path(code string) string { return filepath.Join(f.Dir, strings.ToUpper(code)+".txt") }

// Kept is the code's export from the folder; false when the folder has none.
func (f *Fetcher) Kept(code string) (string, bool) {
	if !Valid(code) {
		return "", false
	}
	raw, err := os.ReadFile(f.Path(code))
	if err != nil || len(raw) == 0 {
		return "", false
	}
	return string(raw), true
}

// Get is the code's export and where it came from ("kept" or "fetched"). A code the folder does not hold is asked of the
// site (unless Offline) and kept once it came.
func (f *Fetcher) Get(ctx context.Context, code string) (string, string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !Valid(code) {
		return "", "", fmt.Errorf("workshop codes: %q is not a code (4 to 6 letters and digits)", code)
	}
	if text, ok := f.Kept(code); ok {
		return text, "kept", nil
	}
	if f.Offline != nil && f.Offline() {
		return "", "", ErrOffline
	}
	if err := f.acquire(ctx); err != nil {
		return "", "", err
	}
	defer f.release()
	if text, ok := f.Kept(code); ok { // another import fetched it meanwhile
		return text, "kept", nil
	}
	base, err := url.Parse(f.Base)
	if err != nil {
		return "", "", err
	}
	raw, err := f.request(ctx, base.JoinPath(code+".json").String(), maxJSON)
	if err != nil {
		return "", "", err
	}
	var info struct {
		Code       string `json:"code"`
		Title      string `json:"title"`
		SnippetURL string `json:"snippet_url"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return "", "", fmt.Errorf("workshop codes: %s: %w", code, err)
	}
	snippet, err := base.Parse(info.SnippetURL)
	if err != nil || info.SnippetURL == "" || snippet.Host != base.Host || snippet.Scheme != base.Scheme {
		return "", "", fmt.Errorf("workshop codes: %s: snippet_url %q is not on %s", code, info.SnippetURL, base.Host)
	}
	text, err := f.request(ctx, snippet.String(), maxSnippet)
	if err != nil {
		return "", "", err
	}
	if !strings.Contains(string(text), "{") {
		return "", "", fmt.Errorf("workshop codes: %s: the snippet is no export", code)
	}
	if err := f.keep(f.Path(code), text); err != nil {
		return "", "", err
	}
	return string(text), "fetched", nil
}

// request GETs u, at least Delay after the last request; f.sem is held.
func (f *Fetcher) request(ctx context.Context, u string, limit int64) ([]byte, error) {
	for wait := time.Until(f.last.Add(f.Delay)); wait > 0; wait = time.Until(f.last.Add(f.Delay)) {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f.last = time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", f.UserAgent)
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout, CheckRedirect: sameOriginRedirect}
	} else if client.CheckRedirect == nil {
		copied := *client
		copied.CheckRedirect = sameOriginRedirect
		client = &copied
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("workshop codes: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("workshop codes: %s: %s", u, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("workshop codes: %w", err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("workshop codes: %s: more than %d bytes", u, limit)
	}
	return body, nil
}

// keep writes the export through a temporary file while enforcing MaxKeptFiles and MaxKeptBytes on Dir.
func (f *Fetcher) keep(path string, text []byte) error {
	maxFiles := f.MaxKeptFiles
	if maxFiles <= 0 {
		maxFiles = DefaultMaxKeptFiles
	}
	maxBytes := f.MaxKeptBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxKeptBytes
	}
	if int64(len(text)) > maxBytes {
		return nil // single export exceeds the configured cache cap; serve without persisting
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := pruneCache(dir, filepath.Base(path), maxFiles, maxBytes, int64(len(text))); err != nil {
		return err
	}
	tmp := path + ".part"
	if err := os.WriteFile(tmp, text, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

type cacheEntry struct {
	path    string
	name    string
	size    int64
	modTime time.Time
}

func pruneCache(dir, incomingName string, maxFiles int, maxBytes, incomingSize int64) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var kept []cacheEntry
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
			continue
		}
		if strings.EqualFold(entry.Name(), incomingName) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		kept = append(kept, cacheEntry{
			path:    filepath.Join(dir, entry.Name()),
			name:    entry.Name(),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
		total += info.Size()
	}
	sort.Slice(kept, func(i, j int) bool {
		if !kept[i].modTime.Equal(kept[j].modTime) {
			return kept[i].modTime.Before(kept[j].modTime)
		}
		return kept[i].name < kept[j].name
	})
	remaining := len(kept)
	for _, item := range kept {
		if remaining < maxFiles && total+incomingSize <= maxBytes {
			break
		}
		if os.Remove(item.path) == nil {
			remaining--
			total -= item.size
		}
	}
	return nil
}
