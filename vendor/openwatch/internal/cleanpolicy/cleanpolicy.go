// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package cleanpolicy is the clean-install policy a server sends a signed-in launcher (signon kind 4): what the player's
// client install must hold, which the launcher checks before it starts the client.
//
//	{"version":3, "build":"1.0.0.1",
//	 "code":[{"path":"_retail_/app.exe","size":4096,"sha256":"..."}],
//	 "data":"hash", "data_files":[{"path":"data/casc/data/data.000","size":8192,"sha256":"..."}],
//	 "optional":[{"path":"helper.exe","size":2048,"sha256":"..."}],
//	 "no_stray_executables":true, "allow_extra":[]}
//
// The policy checks only what matters. "code": every required executable (*.exe, *.dll) of the install, by size and
// SHA-256. "data_files": the storage's archives and indexes (data/casc/data), which with "data":"hash" must match by
// size and SHA-256 too (hashed once by the launcher, which caches the result for later checks); an archive or index
// there that data_files does not name (data.*, *.idx) fails the check. "optional": executables an operator explicitly
// marks as optional when generating or authoring a policy; absent is fine, present must match one entry of its path by
// size and SHA-256, and it is not flagged as stray. With "no_stray_executables" the launcher walks the whole install
// and fails on any *.exe/*.dll that neither "code" nor "optional" names unless an allow_extra glob permits it;
// allow_extra is empty in a generated policy. Everything else (shortcuts, text, logs, per-player records, UI resources,
// locales) is ignored. Paths are slash paths inside the install.
//
// The policy in force is the operator's file (local/clean_policy.json) when there is one, else the one generated from
// the server's own install (--game), else none, and launchers skip the check. The check runs in the launcher only: the
// server never sees the install, so a modified launcher can skip it. Versions 2 ("data":"index", data by size only) and
// 1 (all of _retail_ in "files") are still read; this package writes version 3, data by hash.
package cleanpolicy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"openwatch/internal/casc"
)

// Version is the format version this package writes. Versions 2 and 1 are still read.
const Version = 3

// DataHash is the "data" mode that checks the storage's data files by size and SHA-256 (what Generate writes).
const DataHash = "hash"

// DataIndex is the version-2 "data" mode that checks the storage's data files by size only; still read, never written.
const DataIndex = "index"

// FileName is the operator's policy file in the server's local folder.
const FileName = "clean_policy.json"

// File is a file the install must (or, in "optional", may) hold with this size and SHA-256 (lower-case hex).
type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// DataFile is a storage file the install must hold with this size, and with "data":"hash" this SHA-256.
type DataFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
}

// Policy is the whole policy.
type Policy struct {
	Version            int        `json:"version"`
	Build              string     `json:"build"`
	Code               []File     `json:"code,omitempty"`
	Files              []File     `json:"files,omitempty"` // version 1 only: the old "every file in _retail_" list
	Data               string     `json:"data"`
	DataFiles          []DataFile `json:"data_files,omitempty"`
	Optional           []File     `json:"optional,omitempty"`
	NoStrayExecutables bool       `json:"no_stray_executables"`
	AllowExtra         []string   `json:"allow_extra"`
}

// hashWorkers is how many files are hashed at once: a few, as the disk, not the CPU, is the limit.
var hashWorkers = min(4, max(1, runtime.NumCPU()))

const hashBufferSize = 256 << 10

// code is the executable list the policy checks: "code", or "files" when an old version-1 policy is read.
func (p Policy) code() []File {
	if len(p.Code) == 0 && p.Version == 1 {
		return p.Files
	}
	return p.Code
}

// IsExecutable reports whether a slash path names an executable (an *.exe or *.dll), without regard to letter case.
func IsExecutable(rel string) bool {
	ext := strings.ToLower(path.Ext(rel))
	return ext == ".exe" || ext == ".dll"
}

// IsDataFile reports whether a file name directly in data/casc/data is one of the storage's archives or indexes
// (lower-case name starts with "data." or ends with ".idx"): the files "data_files" names.
func IsDataFile(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, "data.") || strings.HasSuffix(name, ".idx")
}

func validSHA(s string) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == sha256.Size && s == strings.ToLower(s)
}

// Check refuses a policy a launcher could not read.
func (p Policy) Check() error {
	if p.Version != Version && p.Version != 2 && p.Version != 1 {
		return fmt.Errorf("cleanpolicy: version %d, this server knows %d, 2 and 1", p.Version, Version)
	}
	switch p.Data {
	case DataHash:
		if p.Version != 3 {
			return fmt.Errorf("cleanpolicy: \"data\":%q needs version 3", DataHash)
		}
	case DataIndex, "":
	default:
		return fmt.Errorf("cleanpolicy: data %q, want %q, %q or none", p.Data, DataHash, DataIndex)
	}
	if p.Data == "" && len(p.DataFiles) > 0 {
		return errors.New("cleanpolicy: data_files without \"data\"")
	}
	if len(p.Optional) > 0 && p.Version != 3 {
		return errors.New("cleanpolicy: \"optional\" needs version 3")
	}
	seen := map[string]bool{}
	check := func(rel string, once bool) error {
		if !fs.ValidPath(rel) || rel == "." || strings.Contains(rel, "\\") {
			return fmt.Errorf("cleanpolicy: %q is not a slash path inside the install", rel)
		}
		if !once {
			return nil
		}
		if key := strings.ToLower(rel); seen[key] {
			return fmt.Errorf("cleanpolicy: %q is named twice", rel)
		} else {
			seen[key] = true
		}
		return nil
	}
	for _, f := range p.code() {
		if err := check(f.Path, true); err != nil {
			return err
		}
		if !validSHA(f.SHA256) {
			return fmt.Errorf("cleanpolicy: the sha256 of %q is not 64 lower-case hex digits", f.Path)
		}
		if f.Size < 0 {
			return fmt.Errorf("cleanpolicy: %q has a negative size", f.Path)
		}
	}
	for _, f := range p.DataFiles {
		if err := check(f.Path, true); err != nil {
			return err
		}
		if f.Size < 0 {
			return fmt.Errorf("cleanpolicy: %q has a negative size", f.Path)
		}
		if (p.Data == DataHash || f.SHA256 != "") && !validSHA(f.SHA256) {
			return fmt.Errorf("cleanpolicy: the sha256 of data file %q is not 64 lower-case hex digits", f.Path)
		}
	}
	// An optional path may have several entries (versions of the file), and may also appear in "code"; "code" then rules.
	for _, f := range p.Optional {
		if err := check(f.Path, false); err != nil {
			return err
		}
		if !validSHA(f.SHA256) {
			return fmt.Errorf("cleanpolicy: the sha256 of optional %q is not 64 lower-case hex digits", f.Path)
		}
		if f.Size < 0 {
			return fmt.Errorf("cleanpolicy: %q has a negative size", f.Path)
		}
	}
	for _, pat := range p.AllowExtra {
		if _, err := path.Match(strings.ReplaceAll(pat, "**", "*"), ""); err != nil || pat == "" || strings.Contains(pat, "\\") {
			return fmt.Errorf("cleanpolicy: allow_extra %q is not a pattern", pat)
		}
	}
	return nil
}

// Read reads and checks an operator's policy file.
func Read(file string) (Policy, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return Policy{}, err
	}
	var p Policy
	if err := json.Unmarshal(raw, &p); err != nil {
		return Policy{}, fmt.Errorf("cleanpolicy: %s: %w", file, err)
	}
	if err := p.Check(); err != nil {
		return Policy{}, fmt.Errorf("%s: %w", file, err)
	}
	return p, nil
}

// Generate makes the version-3 policy of the install at root. Optional slash paths (relative to root) may be passed so
// those executables are hashed from the install into "optional" instead of "code".
func Generate(root string, optional ...string) (Policy, error) {
	return GenerateWithOptional(root, optional)
}

// GenerateWithOptional makes the version-3 policy of the install at root: every executable (*.exe, *.dll) in the
// install by size and SHA-256 (putting paths listed in optional into "optional" and all others into "code") and the
// storage's archives and indexes (data/casc/data) by size and SHA-256 ("data":"hash"). allow_extra is empty;
// no_stray_executables rejects unlisted executables.
func GenerateWithOptional(root string, optional []string) (Policy, error) {
	optSet := make(map[string]bool, len(optional))
	for _, rel := range optional {
		if !fs.ValidPath(rel) || rel == "." || strings.Contains(rel, "\\") {
			return Policy{}, fmt.Errorf("cleanpolicy: optional path %q is not a slash path inside the install", rel)
		}
		optSet[strings.ToLower(rel)] = true
	}
	build, err := casc.BuildVersion(root)
	if err != nil {
		return Policy{}, fmt.Errorf("cleanpolicy: %w", err)
	}
	p := Policy{Version: Version, Build: build, Data: DataHash, Code: []File{}, NoStrayExecutables: true, AllowExtra: []string{}}
	var exes []string
	err = filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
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
		if IsExecutable(rel) {
			exes = append(exes, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return Policy{}, fmt.Errorf("cleanpolicy: %w", err)
	}
	dataDir := filepath.Join(root, "data", "casc", "data")
	data, err := os.ReadDir(dataDir)
	if err != nil {
		return Policy{}, fmt.Errorf("cleanpolicy: %w", err)
	}
	var dataRels []string
	for _, e := range data {
		if e.Type().IsRegular() && IsDataFile(e.Name()) {
			dataRels = append(dataRels, "data/casc/data/"+e.Name())
		}
	}
	all, err := hashAll(root, append(append([]string{}, exes...), dataRels...))
	if err != nil {
		return Policy{}, fmt.Errorf("cleanpolicy: %w", err)
	}
	// Skip any file that disappeared between directory enumeration and hashing (Size -1).
	for _, f := range all[:len(exes)] {
		if f.Size < 0 {
			continue
		}
		if optSet[strings.ToLower(f.Path)] {
			p.Optional = append(p.Optional, f)
		} else {
			p.Code = append(p.Code, f)
		}
	}
	for _, f := range all[len(exes):] {
		if f.Size >= 0 {
			p.DataFiles = append(p.DataFiles, DataFile(f))
		}
	}
	slices.SortFunc(p.Code, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	slices.SortFunc(p.Optional, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	slices.SortFunc(p.DataFiles, func(a, b DataFile) int { return strings.Compare(a.Path, b.Path) })
	return p, p.Check()
}

// hashAll hashes the files at the slash paths rels under root, hashWorkers at a time; the result is in rels' order.
// A missing file has Size -1.
func hashAll(root string, rels []string) ([]File, error) {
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
				f, err := hashFile(filepath.Join(root, filepath.FromSlash(rels[i])), buf)
				if errors.Is(err, fs.ErrNotExist) {
					f, err = File{Size: -1}, nil
				}
				f.Path = rels[i]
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

// Verify is the check the launcher runs, offered here so an operator can run it against an install with the server
// binary: the build, the code (every "code" file present with its size and SHA-256), the data files (by size, and by
// SHA-256 with "data":"hash"), the optional files (each present one matching an entry of its path), and, when
// no_stray_executables is set, every *.exe/*.dll in the install that neither "code" nor "optional" names and allow_extra
// does not allow. It returns the differences as sorted human-readable lines; an empty slice means the install is clean.
func Verify(root string, p Policy) ([]string, error) {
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
	// Optional paths named in "code" are checked there; the rest once each, against every entry of the path.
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
	got, err := hashAll(root, append(append([]string{}, rels...), optRels...))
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
			continue // an optional file may be absent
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
		// An archive or index the policy does not name (one an install add-on wrote, say) is not part of the game.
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

func hashFile(full string, buf []byte) (File, error) {
	f, err := os.Open(full)
	if err != nil {
		return File{}, err
	}
	defer f.Close()
	h := sha256.New()
	// Hide File.WriteTo so CopyBuffer uses the worker's buffer.
	n, err := io.CopyBuffer(h, struct{ io.Reader }{f}, buf)
	if err != nil {
		return File{}, err
	}
	return File{Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// Allowed reports whether the slash path rel matches one of the patterns, without regard to letter case: "**" matches
// any number of path parts (none too), any other part as path.Match does.
func Allowed(patterns []string, rel string) bool {
	parts := strings.Split(strings.ToLower(rel), "/")
	for _, p := range patterns {
		if matchParts(strings.Split(strings.ToLower(p), "/"), parts) {
			return true
		}
	}
	return false
}

func matchParts(pat, parts []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := 0; i <= len(parts); i++ {
				if matchParts(pat[1:], parts[i:]) {
					return true
				}
			}
			return false
		}
		if len(parts) == 0 {
			return false
		}
		if ok, _ := path.Match(pat[0], parts[0]); !ok {
			return false
		}
		pat, parts = pat[1:], parts[1:]
	}
	return len(parts) == 0
}

// Origin is where a Source's policy comes from.
type Origin int

const (
	FromNone     Origin = iota // no operator's file and no install: launchers skip the check
	FromOperator               // the operator's file
	FromInstall                // made from the server's game install
)

// ErrPolicyPending reports that a Source is still preparing its policy in the background.
var ErrPolicyPending = errors.New("cleanpolicy: policy is still being prepared")

// Source gives the policy a server sends: the operator's file when there is one, else the one made from the server's
// install. Start makes it in the background (hashing the install takes tens of seconds); Bytes waits for it, and
// WaitBytes waits until the policy is ready or ctx ends. With neither, Bytes fails.
type Source struct {
	operator string // the operator's file
	install  string // the game install's root, "" for none
	generate func(string) (Policy, error)

	mu      sync.Mutex
	started bool
	done    chan struct{}

	policy Policy
	text   []byte
	err    error
}

// NewSource is the policy of the operator's file, else of the install at root ("" for none).
func NewSource(operatorFile, root string) *Source {
	return &Source{operator: operatorFile, install: root}
}

// Origin says where the policy comes from.
func (s *Source) Origin() Origin {
	if s == nil {
		return FromNone
	}
	if _, err := os.Stat(s.operator); err == nil {
		return FromOperator
	}
	if s.install != "" {
		return FromInstall
	}
	return FromNone
}

// OperatorFile is the operator's file's path; Install is the install's root ("" for none).
func (s *Source) OperatorFile() string { return s.operator }

// Install is the root of the install a policy is made from when there is no operator's file ("" for none).
func (s *Source) Install() string { return s.install }

// Available reports whether the source can give a policy: there is an operator's file or an install.
func (s *Source) Available() bool { return s.Origin() != FromNone }

func (s *Source) ensureStarted() <-chan struct{} {
	s.mu.Lock()
	if !s.started {
		s.started = true
		done := make(chan struct{})
		s.done = done
		gen := s.generate
		if gen == nil {
			gen = func(root string) (Policy, error) { return Generate(root) }
		}
		go func() {
			defer close(done)
			switch s.Origin() {
			case FromOperator:
				s.policy, s.err = Read(s.operator)
			case FromInstall:
				s.policy, s.err = gen(s.install)
			default:
				s.err = errors.New("cleanpolicy: no operator's policy and no game install to make one from")
			}
			if s.err == nil {
				s.text, s.err = json.Marshal(s.policy)
			}
		}()
	}
	ch := s.done
	s.mu.Unlock()
	return ch
}

// Start makes (or reads) the policy in the background and calls done, if not nil, when it is ready or failed.
func (s *Source) Start(done func(Policy, error)) {
	ch := s.ensureStarted()
	if done != nil {
		go func() {
			<-ch
			done(s.policy, s.err)
		}()
	}
}

// Policy is the policy, made, or the operator's file read and checked, once; a second caller waits for the first.
func (s *Source) Policy() (Policy, error) {
	<-s.ensureStarted()
	return s.policy, s.err
}

// Bytes is the policy as the JSON sent; it waits for Start's work when that is still going.
func (s *Source) Bytes() ([]byte, error) {
	<-s.ensureStarted()
	return s.text, s.err
}

// WaitBytes starts preparing the policy if it has not started yet and waits until it is ready or ctx ends.
// If ctx ends while the policy is still being prepared, it returns ErrPolicyPending while the background work continues.
func (s *Source) WaitBytes(ctx context.Context) ([]byte, error) {
	ch := s.ensureStarted()
	select {
	case <-ch:
		return s.text, s.err
	default:
	}
	select {
	case <-ch:
		return s.text, s.err
	case <-ctx.Done():
		return nil, ErrPolicyPending
	}
}
