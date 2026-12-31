// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package cleanpolicy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"openwatch/internal/casc"
	"openwatch/internal/fileutil"
)

const cacheVersion = 1

// CacheEntry records the last verified size, modification time (Unix nanoseconds), and lowercase SHA-256 digest of a file.
type CacheEntry struct {
	Size    int64  `json:"size"`
	MtimeNS int64  `json:"mtime_ns"`
	SHA256  string `json:"sha256"`
}

// Cache memoizes file SHA-256 digests keyed by slash-separated install-relative paths so unchanged large data archives
// do not need to be re-hashed on every launch. Entries are invalidated whenever a file's size or mtime changes.
type Cache struct {
	mu      sync.Mutex
	Version int                   `json:"version"`
	Entries map[string]CacheEntry `json:"entries"`
}

// VerifyError reports one or more differences found between an install directory and a clean-install policy.
type VerifyError struct {
	Diffs []string
}

func (e *VerifyError) Error() string {
	if len(e.Diffs) == 0 {
		return "cleanpolicy: verification failed"
	}
	return fmt.Sprintf("cleanpolicy: install does not match policy (%d differences): %s", len(e.Diffs), strings.Join(e.Diffs, "; "))
}

// PolicySHA256 returns the lowercase 64-hex SHA-256 digest of raw policy bytes.
func PolicySHA256(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// LoadCache reads a persisted hash cache from path. If path does not exist, an empty non-nil Cache and nil error are returned.
func LoadCache(path string) (*Cache, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Cache{Version: cacheVersion, Entries: map[string]CacheEntry{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Cache
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("cleanpolicy: cache %s: %w", path, err)
	}
	if c.Version != 0 && c.Version != cacheVersion {
		return &Cache{Version: cacheVersion, Entries: map[string]CacheEntry{}}, nil
	}
	c.Version = cacheVersion
	if c.Entries == nil {
		c.Entries = map[string]CacheEntry{}
	}
	return &c, nil
}

// Save writes the cache atomically to path with mode 0600, creating parent directories if needed.
func (c *Cache) Save(path string) error {
	if c == nil {
		return errors.New("cleanpolicy: nil cache")
	}
	c.mu.Lock()
	snap := struct {
		Version int                   `json:"version"`
		Entries map[string]CacheEntry `json:"entries"`
	}{
		Version: cacheVersion,
		Entries: make(map[string]CacheEntry, len(c.Entries)),
	}
	for k, v := range c.Entries {
		snap.Entries[k] = v
	}
	c.mu.Unlock()

	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	return fileutil.WriteAtomic(path, raw, 0o600)
}

func (c *Cache) get(rel string) (CacheEntry, bool) {
	if c == nil {
		return CacheEntry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Entries == nil {
		return CacheEntry{}, false
	}
	e, ok := c.Entries[rel]
	return e, ok
}

func (c *Cache) set(rel string, entry CacheEntry) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Entries == nil {
		c.Entries = map[string]CacheEntry{}
	}
	c.Version = cacheVersion
	c.Entries[rel] = entry
}

func (c *Cache) remove(rel string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.Entries, rel)
}

// hashFileHook is an optional test hook invoked whenever VerifyCached actually hashes a file from disk.
var hashFileHook func(rel string)

// VerifyCached checks root against p using cache to skip re-hashing files whose size and modification time have not
// changed. Every required code file, data file, optional file, extra data check, and no_stray_executables rule is still
// verified. When cache is nil, VerifyCached falls back cleanly to hashing all files directly.
func VerifyCached(root string, p Policy, cache *Cache) error {
	diffs, err := verifyDiffsCached(root, p, cache)
	if err != nil {
		return err
	}
	if len(diffs) > 0 {
		return &VerifyError{Diffs: diffs}
	}
	return nil
}

func verifyDiffsCached(root string, p Policy, cache *Cache) ([]string, error) {
	var diffs []string
	if p.Build != "" {
		build, err := casc.BuildVersion(root)
		if err != nil {
			build = "unknown"
		}
		if build != p.Build {
			diffs = append(diffs, fmt.Sprintf("build %s, the policy plays %s", build, p.Build))
		}
	}
	named := map[string]bool{}
	var rels []string
	var want []File
	for _, f := range p.code() {
		named[strings.ToLower(f.Path)] = true
		rels, want = append(rels, f.Path), append(want, f)
	}
	nCode := len(rels)
	byHash := p.Data == DataHash
	var sizeOnly []DataFile
	if p.Data == DataHash || p.Data == DataIndex {
		for _, f := range p.DataFiles {
			if byHash {
				rels, want = append(rels, f.Path), append(want, File(f))
			} else {
				sizeOnly = append(sizeOnly, f)
			}
		}
	}
	optional := map[string][]File{}
	var optRels []string
	for _, f := range p.Optional {
		key := strings.ToLower(f.Path)
		if named[key] {
			continue
		}
		if _, ok := optional[key]; !ok {
			optRels = append(optRels, f.Path)
		}
		optional[key] = append(optional[key], f)
	}

	got, err := hashAllCached(root, append(append([]string{}, rels...), optRels...), cache)
	if err != nil {
		return nil, err
	}
	for i, w := range want {
		g := got[i]
		switch {
		case g.Size < 0:
			diffs = append(diffs, "missing: "+w.Path)
		case g.Size != w.Size:
			diffs = append(diffs, fmt.Sprintf("changed: %s (%d bytes, should be %d)", w.Path, g.Size, w.Size))
		case (i < nCode || w.SHA256 != "") && !strings.EqualFold(g.SHA256, w.SHA256):
			diffs = append(diffs, "changed: "+w.Path)
		}
	}
	for _, g := range got[len(rels):] {
		if g.Size < 0 {
			continue // optional files may be absent
		}
		ok := false
		for _, o := range optional[strings.ToLower(g.Path)] {
			ok = ok || (o.Size == g.Size && strings.EqualFold(o.SHA256, g.SHA256))
		}
		if !ok {
			diffs = append(diffs, "changed: "+g.Path+" (an optional file, but not the game's copy)")
		}
	}
	for _, f := range sizeOnly {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(f.Path)))
		if errors.Is(err, fs.ErrNotExist) {
			diffs = append(diffs, "missing: "+f.Path)
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Size() != f.Size {
			diffs = append(diffs, fmt.Sprintf("changed: %s (%d bytes, should be %d)", f.Path, info.Size(), f.Size))
		}
	}
	if p.Data == DataHash || p.Data == DataIndex {
		listed := map[string]bool{}
		for _, f := range p.DataFiles {
			listed[strings.ToLower(f.Path)] = true
		}
		entries, err := os.ReadDir(filepath.Join(root, "data", "casc", "data"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, e := range entries {
			rel := "data/casc/data/" + e.Name()
			if e.Type().IsRegular() && IsDataFile(e.Name()) && !listed[strings.ToLower(rel)] {
				diffs = append(diffs, "not part of the game (extra data file): "+rel)
			}
		}
	}
	if p.NoStrayExecutables {
		err := filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(root, full)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			key := strings.ToLower(rel)
			if !IsExecutable(rel) || named[key] || optional[key] != nil || Allowed(p.AllowExtra, rel) {
				return nil
			}
			diffs = append(diffs, "stray executable, not part of the game: "+rel)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(diffs)
	return diffs, nil
}

func hashAllCached(root string, rels []string, cache *Cache) ([]File, error) {
	if len(rels) == 0 {
		return nil, nil
	}
	out := make([]File, len(rels))
	errs := make([]error, len(rels))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(hashWorkers, len(rels)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, hashBufferSize)
			for i := range next {
				rel := rels[i]
				f, err := hashFileCached(root, rel, buf, cache)
				f.Path = rel
				out[i], errs[i] = f, err
			}
		}()
	}
	for i := range rels {
		next <- i
	}
	close(next)
	wg.Wait()
	return out, errors.Join(errs...)
}

func hashFileCached(root, rel string, buf []byte, cache *Cache) (File, error) {
	full := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Stat(full)
	if errors.Is(err, fs.ErrNotExist) {
		cache.remove(rel)
		return File{Size: -1}, nil
	}
	if err != nil {
		return File{}, err
	}
	size := info.Size()
	mtime := info.ModTime().UnixNano()
	if cached, ok := cache.get(rel); ok && cached.Size == size && cached.MtimeNS == mtime && validSHA(cached.SHA256) {
		return File{Size: cached.Size, SHA256: cached.SHA256}, nil
	}
	if hook := hashFileHook; hook != nil {
		hook(rel)
	}
	f, err := hashFile(full, buf)
	if errors.Is(err, fs.ErrNotExist) {
		cache.remove(rel)
		return File{Size: -1}, nil
	}
	if err != nil {
		return File{}, err
	}
	// Re-stat after hashing to avoid caching a digest if the file was modified concurrently while reading.
	if after, statErr := os.Stat(full); statErr == nil && after.Size() == f.Size && after.ModTime().UnixNano() == mtime {
		cache.set(rel, CacheEntry{Size: f.Size, MtimeNS: mtime, SHA256: f.SHA256})
	}
	return f, nil
}
