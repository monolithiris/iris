// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package replays keeps the whole-match replays of the Replays tab on disk and streams them to the game's replay viewer.
//
// A replay is one finished reel file (reel.Write's layout, a snapshot frame at every key tick; the game server hands it over with
// gamehost.ReplaySaved) and one entry of a small index, index.json, with what the tab lists it by and its link code. The rules
// keep the last PerPlayer matches and training sessions of every player, and the replays someone pinned. Past the folder's byte
// cap the oldest replay nobody pinned goes first. A link code (CodeLength letters) lets another account find a replay and view it.
//
// The lobby runs its handlers under one state lock, so nothing here that a handler calls touches the disk: a change is made in
// memory and the index is written by Run's goroutine a moment later (Flush writes it at once). File, which moves a reel file in,
// and the stream route read and write files; they run on goroutines of their own. Safe for use by several goroutines.
package replays

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"openwatch/internal/fileutil"
	"openwatch/internal/game/guidname"
	"openwatch/internal/logx"
)

const (
	// PerPlayer is how many of a player's newest matches keep their replay (retail keeps a player's last 10).
	PerPlayer = 10
	// DefaultMaxBytes caps the replays on disk, pinned ones included.
	DefaultMaxBytes = 1 << 30
	// MaxPinsPerAccount is how many replays one account may pin.
	MaxPinsPerAccount = 5
	// PinLifetime is how long a saved replay is retained from the time it is pinned.
	PinLifetime = 365 * 24 * time.Hour
	// tokenBytes is the random part of a file name: 128 bits.
	tokenBytes = 16
	indexFile  = "index.json"
	fileSuffix = ".prp"
	tmpSuffix  = ".tmp"
)

// Player is one player of a stored match.
type Player struct {
	Account uint64 `json:"account"`
	Name    string `json:"name"`
	Team    int    `json:"team"`
	Hero    uint64 `json:"hero,omitempty"`
	Bot     bool   `json:"bot,omitempty"`
}

// Entry is one stored replay.
type Entry struct {
	Match [2]uint64 `json:"match"` // the match id, which names the replay everywhere
	File  string    `json:"file"`  // the file's name in the folder: 128 random bits in hex
	Bytes int64     `json:"bytes"`
	Card  uint64    `json:"card,omitempty"`
	Map   uint64    `json:"map"`
	Mode  uint64    `json:"mode"`
	// Instance is the client's InstanceType of the match (the lobby's, from the card), FreeForAll whether the card plays the
	// mode free for all.
	Instance   int       `json:"instance"`
	FreeForAll bool      `json:"ffa,omitempty"`
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	Seconds    float64   `json:"seconds"`
	// Winner is the team that won, 0 a draw, -1 a match the mode never ended (gamehost.ReplaySaved).
	Winner  int      `json:"winner"`
	Players []Player `json:"players"`
	// Code is the link code once a player shared the replay; CodeBy who, CodeAt when.
	Code   string    `json:"code,omitempty"`
	CodeBy uint64    `json:"code_by,omitempty"`
	CodeAt time.Time `json:"code_at,omitzero"`
	// PinnedBy are the accounts that pinned it, ImportedBy those who found it by its code (they may view and pin it).
	PinnedBy   []uint64             `json:"pinned_by,omitempty"`
	ImportedBy []uint64             `json:"imported_by,omitempty"`
	Notes      map[uint64]string    `json:"notes,omitempty"`
	PinExpires map[uint64]time.Time `json:"pin_expires,omitempty"`
}

// Has tells whether an account played in the match (a bot is no account).
func (e Entry) Has(account uint64) bool {
	return slices.ContainsFunc(e.Players, func(p Player) bool { return !p.Bot && p.Account == account })
}

// Training reports whether the replay used a built-in training mode.
func (e Entry) Training() bool {
	return e.Mode == guidname.ModePracticeRange || e.Mode == guidname.ModeTutorial
}

// Pinned tells whether an account pinned the replay.
func (e Entry) Pinned(account uint64) bool { return slices.Contains(e.PinnedBy, account) }

// PinExpiry returns the saved replay's deadline for this account.
func (e Entry) PinExpiry(account uint64) time.Time { return e.PinExpires[account] }

// Imported tells whether an account found the replay by its code.
func (e Entry) Imported(account uint64) bool { return slices.Contains(e.ImportedBy, account) }

type index struct {
	Replays     []*Entry     `json:"replays"`
	LinkReports []linkReport `json:"link_reports,omitempty"`
}

// Store is the replay folder.
type Store struct {
	dir      string
	maxBytes int64
	log      logx.Logger

	feedbackClosed bool // guarded by mu, set before the writer's final flush

	mu          sync.Mutex
	entries     map[[2]uint64]*Entry
	codes       map[string][2]uint64
	linkReports []linkReport
	gone        []string // files of dropped replays, removed with the next index write
	dirty       bool
	wake        chan struct{}
	writing     sync.Mutex // one index write at a time
}

// Open opens (or makes) the replay folder dir. maxBytes caps the replays on disk (0: DefaultMaxBytes). Entries whose file is
// missing or of another size are dropped, and so are the reel and temporary files the index does not name (a crash during a
// write). log may be nil.
func Open(dir string, maxBytes int64, log logx.Logger) (*Store, error) {
	if log == nil {
		log = quiet{}
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("the replay folder: %w", err)
	}
	s := &Store{dir: dir, maxBytes: maxBytes, log: log, entries: map[[2]uint64]*Entry{}, codes: map[string][2]uint64{},
		wake: make(chan struct{}, 1)}
	var ix index
	switch raw, err := os.ReadFile(filepath.Join(dir, indexFile)); {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(raw, &ix); err != nil {
			return nil, fmt.Errorf("the replay index %s is not readable (%v): move it away to start with no replays", filepath.Join(dir, indexFile), err)
		}
	}
	s.linkReports = ix.LinkReports
	dropped := 0
	now := time.Now().UTC()
	for _, e := range ix.Replays {
		if e == nil || !randomName(e.File) {
			dropped++
			continue
		}
		if st, err := os.Stat(filepath.Join(dir, e.File)); err != nil || st.Size() != e.Bytes {
			dropped++
			continue
		}
		s.entries[e.Match] = e
		if e.Code != "" {
			s.codes[codeKey(e.Code)] = e.Match
		}
		for _, account := range e.PinnedBy {
			if !e.PinExpiry(account).IsZero() {
				continue
			}
			expiry := e.End.Add(PinLifetime)
			if expiry.Unix() < now.Unix() {
				expiry = now.Add(PinLifetime)
			}
			e.setPinExpiry(account, expiry)
			s.dirty = true
		}
	}
	names, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, e := range s.entries {
		keep[e.File] = true
	}
	for _, n := range names {
		name := n.Name()
		if n.IsDir() || keep[name] || !(strings.HasSuffix(name, fileSuffix) || strings.HasSuffix(name, tmpSuffix)) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			log.Warnf("[replays] Could not remove %s, which the index does not name: %v", name, err)
		}
	}
	if dropped > 0 {
		log.Warnf("[replays] %d replay(s) of the index had no file and were dropped", dropped)
		s.dirty = true
	}
	s.pruneExpiredPinsLocked(now)
	return s, s.Flush()
}

type quiet struct{}

func (quiet) Infof(string, ...any) {}
func (quiet) Warnf(string, ...any) {}

// Dir is the folder.
func (s *Store) Dir() string { return s.dir }

// Path is an entry's file path.
func (s *Store) Path(e Entry) string { return filepath.Join(s.dir, e.File) }

// fileName is a new replay's file name: 128 random bits in hex, so a file name never follows from a match id.
func fileName() (string, error) {
	var b [tokenBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]) + fileSuffix, nil
}

// randomName tells whether a file name is one fileName makes.
func randomName(name string) bool {
	token, ok := strings.CutSuffix(name, fileSuffix)
	if !ok || len(token) != 2*tokenBytes {
		return false
	}
	_, err := hex.DecodeString(token)
	return err == nil
}

// ErrTaken is File's error for a match that has a replay already.
var ErrTaken = errors.New("that match has a replay already")

// File moves the finished reel file at src into the folder and keeps e as its entry (File and Bytes are filled in), then
// applies the retention rules and writes the index. It returns the stored entry and the replays the rules dropped (the new
// one among them when it is kept by nobody). It reads and writes files: never call it under the lobby's state lock.
func (s *Store) File(e Entry, src string, now time.Time) (Entry, []Entry, error) {
	s.mu.Lock()
	_, taken := s.entries[e.Match]
	s.mu.Unlock()
	if taken {
		return Entry{}, nil, ErrTaken
	}
	name, err := fileName()
	if err != nil {
		return Entry{}, nil, err
	}
	dst := filepath.Join(s.dir, name)
	if err := moveFile(src, dst); err != nil {
		return Entry{}, nil, err
	}
	st, err := os.Stat(dst)
	if err != nil {
		return Entry{}, nil, err
	}
	e.File, e.Bytes = name, st.Size()
	e.Code, e.CodeBy, e.CodeAt, e.PinnedBy, e.ImportedBy = "", 0, time.Time{}, nil, nil
	e.Notes = nil
	e.PinExpires = nil
	s.mu.Lock()
	stored := e
	s.entries[e.Match] = &stored
	s.expirePinsLocked(now)
	dropped := s.pruneLocked()
	s.dirty = true
	s.mu.Unlock()
	return stored, dropped, s.Flush()
}

// moveFile renames src to dst, or copies it and removes src when they lie on different volumes.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + tmpSuffix
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	in.Close()
	return os.Remove(src)
}

// pruneLocked keeps each player's newest PerPlayer matches and PerPlayer training sessions. Pins survive both limits.
// Older training recordings go first over the byte cap. The next index write removes the dropped files.
func (s *Store) pruneLocked() []Entry {
	all := s.sortedLocked()
	keep := map[[2]uint64]bool{}
	matches, training := map[uint64]int{}, map[uint64]int{}
	for _, e := range all { // newest first
		if len(e.PinnedBy) > 0 {
			keep[e.Match] = true
		}
		count := matches
		if e.Training() {
			count = training
		}
		for _, p := range e.Players {
			if p.Bot || p.Account == 0 {
				continue
			}
			if count[p.Account] < PerPlayer {
				keep[e.Match] = true
			}
			count[p.Account]++
		}
	}
	var total int64
	for _, e := range all {
		if keep[e.Match] {
			total += e.Bytes
		}
	}
	for _, training := range []bool{true, false} {
		for k := len(all) - 1; k >= 0 && total > s.maxBytes; k-- {
			e := all[k]
			if e.Training() == training && keep[e.Match] && len(e.PinnedBy) == 0 {
				keep[e.Match] = false
				total -= e.Bytes
			}
		}
	}
	var dropped []Entry
	for _, e := range all {
		if keep[e.Match] {
			continue
		}
		dropped = append(dropped, *e)
		delete(s.entries, e.Match)
		if e.Code != "" {
			delete(s.codes, codeKey(e.Code))
		}
		s.gone = append(s.gone, e.File)
	}
	return dropped
}

// sortedLocked is the entries newest first.
func (s *Store) sortedLocked() []*Entry {
	all := make([]*Entry, 0, len(s.entries))
	for _, e := range s.entries {
		all = append(all, e)
	}
	slices.SortFunc(all, func(a, b *Entry) int {
		if c := b.End.Compare(a.End); c != 0 {
			return c
		}
		return strings.Compare(a.File, b.File)
	})
	return all
}

// changed marks the index for Run's next write.
func (s *Store) changedLocked() {
	s.dirty = true
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run writes the index whenever it changed, until done is closed, and once more then. Start it on a goroutine of its own.
func (s *Store) Run(done <-chan struct{}) {
	for {
		select {
		case <-done:
			s.mu.Lock()
			s.feedbackClosed = true
			s.mu.Unlock()
			if err := s.Flush(); err != nil {
				s.log.Warnf("[replays] The replay index could not be written: %v", err)
			}
			return
		case <-s.wake:
			if err := s.Flush(); err != nil {
				s.log.Warnf("[replays] The replay index could not be written: %v", err)
			}
		}
	}
}

// Flush writes the index now when it changed, and removes the files of dropped replays.
func (s *Store) Flush() error {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	if !s.dirty {
		s.mu.Unlock()
		return nil
	}
	raw, err := json.MarshalIndent(index{Replays: s.sortedLocked(), LinkReports: s.linkReports}, "", " ")
	gone := s.gone
	s.gone, s.dirty = nil, false
	s.mu.Unlock()
	if err == nil {
		err = fileutil.WriteAtomic(filepath.Join(s.dir, indexFile), raw, 0o600)
	}
	if err != nil {
		s.mu.Lock()
		s.dirty, s.gone = true, append(gone, s.gone...)
		s.mu.Unlock()
		return err
	}
	for _, name := range gone {
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warnf("[replays] Could not remove the dropped replay %s: %v", name, err)
		}
	}
	return nil
}

func copies(list []*Entry) []Entry {
	out := make([]Entry, len(list))
	for k, e := range list {
		out[k] = *e
	}
	return out
}

// Recent returns an account's newest PerPlayer matches and all its pinned replays, newest first.
func (s *Store) Recent(account uint64, now time.Time) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneExpiredPinsLocked(now)
	var out []*Entry
	n := 0
	for _, e := range s.sortedLocked() {
		played := !e.Training() && e.Has(account)
		if (played && n < PerPlayer) || e.Pinned(account) {
			out = append(out, e)
		}
		if played {
			n++
		}
	}
	return copies(out)
}

// Shared is the replays an account made a link code for, newest code first.
func (s *Store) Shared(account uint64) []Entry {
	return s.byCode(func(e *Entry) bool { return e.CodeBy == account })
}

// ImportsOf is the replays an account found by their link code, newest code first.
func (s *Store) ImportsOf(account uint64) []Entry {
	return s.byCode(func(e *Entry) bool { return e.Imported(account) })
}

func (s *Store) byCode(take func(*Entry) bool) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Entry
	for _, e := range s.entries {
		if e.Code != "" && take(e) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b *Entry) int { return b.CodeAt.Compare(a.CodeAt) })
	return copies(out)
}

// All is every stored replay, newest first.
func (s *Store) All() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return copies(s.sortedLocked())
}

// Get is a replay by its match.
func (s *Store) Get(match [2]uint64) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[match]
	if !ok {
		return Entry{}, false
	}
	return *e, true
}

// Lookup is the replay of a link code, as the player typed it.
func (s *Store) Lookup(code string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	match, ok := s.codes[codeKey(code)]
	if !ok {
		return Entry{}, false
	}
	return *s.entries[match], true
}

// The errors of Share and Pin.
var (
	ErrNoReplay = errors.New("no stored replay of that match")
	ErrNotYours = errors.New("not a replay of that account")
	ErrPinLimit = errors.New("the account pinned as many replays as it may")
)

// Share is the replay with its link code, made now when it has none: one code per replay, so whoever shares it again gets
// the same code. by must have played in the match.
func (s *Store) Share(match [2]uint64, by uint64, now time.Time) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[match]
	switch {
	case !ok:
		return Entry{}, ErrNoReplay
	case !e.Has(by):
		return Entry{}, ErrNotYours
	case e.Code != "":
		return *e, nil
	}
	for range 100 {
		code, err := newCode()
		if err != nil {
			return Entry{}, err
		}
		if _, taken := s.codes[codeKey(code)]; taken {
			continue
		}
		e.Code, e.CodeBy, e.CodeAt = code, by, now.UTC()
		s.codes[codeKey(code)] = match
		s.changedLocked()
		return *e, nil
	}
	return Entry{}, errors.New("no free link code: too many replays are shared")
}

// Import notes that an account found a replay by its code: it may view and pin it, and its imported list shows it.
func (s *Store) Import(match [2]uint64, account uint64) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[match]
	if !ok {
		return Entry{}, ErrNoReplay
	}
	if !e.Has(account) && !e.Imported(account) {
		e.ImportedBy = append(e.ImportedBy, account)
		s.changedLocked()
	}
	return *e, nil
}

// Pin pins a replay for an account. It needs the account in the match or the replay found by its code, at most
// MaxPinsPerAccount pins, and the pinned replays within half the byte cap (they are never dropped for it, so they may not
// crowd out every recent match).
func (s *Store) Pin(match [2]uint64, account uint64, now time.Time) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneExpiredPinsLocked(now)
	e, ok := s.entries[match]
	switch {
	case !ok:
		return Entry{}, ErrNoReplay
	case e.Pinned(account):
		return *e, nil
	case !e.Has(account) && !e.Imported(account):
		return Entry{}, ErrNotYours
	}
	pins, pinnedBytes := 0, int64(0)
	for _, other := range s.entries {
		if other.Pinned(account) {
			pins++
		}
		if len(other.PinnedBy) > 0 {
			pinnedBytes += other.Bytes
		}
	}
	if pins >= MaxPinsPerAccount || len(e.PinnedBy) == 0 && pinnedBytes+e.Bytes > s.maxBytes/2 {
		return Entry{}, ErrPinLimit
	}
	e.PinnedBy = append(e.PinnedBy, account)
	e.setPinExpiry(account, now.UTC().Add(PinLifetime))
	s.changedLocked()
	return *e, nil
}

// Unpin takes an account's pin off a replay, which the retention rules may then drop. A replay it never pinned is no error.
func (s *Store) Unpin(match [2]uint64, account uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[match]
	if !ok {
		return ErrNoReplay
	}
	if !e.Pinned(account) {
		return nil
	}
	e.removePin(account)
	s.pruneLocked()
	s.changedLocked()
	return nil
}

func (e *Entry) setPinExpiry(account uint64, expiry time.Time) {
	e.PinExpires = maps.Clone(e.PinExpires)
	if e.PinExpires == nil {
		e.PinExpires = map[uint64]time.Time{}
	}
	e.PinExpires[account] = expiry
}

func (e *Entry) removePin(account uint64) {
	e.PinnedBy = slices.DeleteFunc(slices.Clone(e.PinnedBy), func(a uint64) bool { return a == account })
	e.PinExpires = maps.Clone(e.PinExpires)
	delete(e.PinExpires, account)
}

func (s *Store) expirePinsLocked(now time.Time) bool {
	changed := false
	for _, e := range s.entries {
		for _, account := range e.PinnedBy {
			if e.PinExpiry(account).Unix() < now.Unix() {
				e.removePin(account)
				changed = true
			}
		}
	}
	return changed
}

func (s *Store) pruneExpiredPinsLocked(now time.Time) {
	if s.expirePinsLocked(now) {
		s.pruneLocked()
		s.changedLocked()
	}
}

// Usage is the replays kept and their bytes.
func (s *Store) Usage() (count int, bytes int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.entries {
		count++
		bytes += e.Bytes
	}
	return count, bytes
}
