// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package audit is a tamper-evident, append-only log of administrative acts.
//
// The file holds one JSON object per line, each ending in "\n", with the keys seq (from 1), time (UTC, RFC 3339 with
// nine fractional digits), actor, act, fields (keys sorted), prev and hash, in that order and without white space.
// hash is the hex SHA-256 of the line without its hash field, and prev is the previous entry's hash, 64 zeros for
// the first. Open and Verify accept a line only in exactly this form.
//
// What the chain shows: an edit, insertion, reordering or removal of an entry that is followed by another entry,
// unless whoever edits the file also recomputes the hashes that follow. It cannot show the removal of the last
// entries, a rewritten last entry, or a rewrite of the whole chain by someone who can write the file; the caller
// records Head elsewhere. Under the local-peer model a process of the same user can do all of these: the log is for
// accountability and against mistakes, not against the machine's own user.
//
// The caller's rule: an admin act runs only after its entry is appended. Then an act that is not in the log did not
// happen, and the half-written last line that a crash leaves is an act that did not run.
//
// A Log is the one writer of its file: Open fails with ErrBusy while another Open, in this process or another, holds
// it, and Verify still reads it. The clock never blocks an entry: Append records the later of the clock's time and the
// last entry's, adds the field clock with the clock's own reading when the two differ, and tells WithClockBehind's
// function. A crash in the middle of an append leaves a last line without its newline: Open and Verify report
// ErrHalfWritten, and Repair writes the mended log whole beside it and renames it over the log, so that a crash at
// any step leaves the old log or the mended one.
package audit

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	timeLayout = "2006-01-02T15:04:05.000000000Z"
	zeroHash   = "0000000000000000000000000000000000000000000000000000000000000000"
	maxLine    = 1 << 16 // a line with its newline
	hexRun     = 32      // this many hex digits in a row look like a key, a salt or a verifier
	hexDigits  = "0123456789abcdef"
	repairAct  = "repair"
	clockField = "clock"
)

// maxTime is the latest time a line can hold.
var maxTime = time.Date(9999, 12, 31, 23, 59, 59, 999_999_999, time.UTC)

// Errors of the log. Errors that report a damaged file or a refused entry wrap ErrCorrupt, ErrHalfWritten or
// ErrRefused, so that errors.Is tells them from I/O errors.
var (
	// ErrCorrupt is wrapped by every error that reports a file which is not a valid chain, except a half-written
	// last line.
	ErrCorrupt = errors.New("audit: log is corrupt")
	// ErrHalfWritten is wrapped by the error for a last line without its newline when the chain before it is sound,
	// which is what a crash in the middle of an append leaves. Repair mends it.
	ErrHalfWritten = errors.New("audit: the last line is half written")
	// ErrRefused is wrapped by every error of an entry that Append will not write.
	ErrRefused = errors.New("audit: entry refused")
	// ErrClosed is the error of an Append to a closed log.
	ErrClosed = errors.New("audit: log is closed")
	// ErrBusy is wrapped by the error of an Open or Repair of a log that another Open holds for writing.
	ErrBusy = errors.New("audit: log is open for writing elsewhere")
	// ErrNothingToRepair is the error of a Repair of a log whose chain is sound.
	ErrNothingToRepair = errors.New("audit: nothing to repair")
	// ErrNilOption is the error of an Open that is given a nil Option.
	ErrNilOption = errors.New("audit: nil option")
)

var (
	keyOrder    = [...]string{"seq", "time", "actor", "act", "fields", "prev", "hash"}
	secretWords = [...]string{"password", "secret", "token", "verifier", "salt"}
)

// Entry is one act in the log.
type Entry struct {
	Seq        uint64
	Time       time.Time
	Actor, Act string
	Fields     map[string]string
	Prev, Hash string
}

// appendJSON appends the entry's JSON object, with its hash field when withHash is set.
func (e Entry) appendJSON(b []byte, withHash bool) []byte {
	b = append(b, `{"seq":`...)
	b = strconv.AppendUint(b, e.Seq, 10)
	b = append(b, `,"time":"`...)
	b = e.Time.UTC().AppendFormat(b, timeLayout)
	b = append(b, `","actor":`...)
	b = appendString(b, e.Actor)
	b = append(b, `,"act":`...)
	b = appendString(b, e.Act)
	b = append(b, `,"fields":{`...)
	for i, k := range slices.Sorted(maps.Keys(e.Fields)) {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendString(b, k)
		b = append(b, ':')
		b = appendString(b, e.Fields[k])
	}
	b = append(b, `},"prev":`...)
	b = appendString(b, e.Prev)
	if withHash {
		b = append(b, `,"hash":`...)
		b = appendString(b, e.Hash)
	}
	return append(b, '}')
}

// appendString appends s as a JSON string with only the escapes JSON requires (\" \\ \n \r \t, and \u00xx in
// lower case for the other control characters). Every other byte, multi-byte UTF-8 included, passes as it is.
func appendString(b []byte, s string) []byte {
	b = append(b, '"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b = append(b, '\\', c)
		case c == '\n':
			b = append(b, '\\', 'n')
		case c == '\r':
			b = append(b, '\\', 'r')
		case c == '\t':
			b = append(b, '\\', 't')
		case c < 0x20:
			b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
		default:
			b = append(b, c)
		}
	}
	return append(b, '"')
}

// hash is the hex SHA-256 of the entry's JSON without its hash field.
func (e Entry) hash() string {
	sum := sha256.Sum256(e.appendJSON(nil, false))
	return hex.EncodeToString(sum[:])
}

type logFile interface {
	io.Writer
	Sync() error
	Close() error
}

// Option configures a Log. Open fails with ErrNilOption if one is nil.
type Option func(*Log)

// WithClock sets the source of entry times, time.Now by default. A nil clock is ignored.
func WithClock(now func() time.Time) Option {
	return func(l *Log) {
		if now != nil {
			l.clock = now
		}
	}
}

// WithClockBehind sets f, which Append calls with the clock's reading and the time it recorded instead, after it has
// written the entry and let go of the log, whenever the two differ: the clock was behind the last entry's time, or
// past the year 9999. f may call the log.
func WithClockBehind(f func(clock, recorded time.Time)) Option {
	return func(l *Log) { l.onBehind = f }
}

// Log appends entries to a file. It is safe for concurrent use.
type Log struct {
	clock    func() time.Time
	onBehind func(clock, recorded time.Time)

	mu   sync.Mutex // guards all fields below
	file logFile
	seq  uint64
	hash string
	last time.Time
	err  error // the first failed write: the log takes no more entries after it
}

func newLog(opts []Option) (*Log, error) {
	l := &Log{clock: time.Now, hash: zeroHash}
	for _, opt := range opts {
		if opt == nil {
			return nil, ErrNilOption
		}
		opt(l)
	}
	return l, nil
}

// Open opens the log at path for writing, creating the file if it is absent. An existing file is verified from its
// first line to its last, and Open fails if the chain is broken: with ErrHalfWritten if only the last line is, which
// Repair mends. It also fails, at once, with an error that wraps ErrBusy if another Open holds the file; Verify can
// still read it.
func Open(path string, opts ...Option) (*Log, error) {
	l, err := newLog(opts)
	if err != nil {
		return nil, err
	}
	f, err := openLocked(path, false)
	if err != nil {
		return nil, err
	}
	st, err := verifyStream(f, nil)
	if err != nil {
		f.Close()
		return nil, err
	}
	l.file, l.seq, l.hash, l.last = f, st.seq, st.hash, st.last
	return l, nil
}

// Close closes the file. Appends after it fail with ErrClosed.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

// Head returns the sequence number and hash of the last entry: 0 and 64 zeros for an empty log.
func (l *Log) Head() (seq uint64, hash string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seq, l.hash
}

// Append writes an entry and syncs the file before it returns. It refuses an actor or act that is empty or holds a
// control character, text that is not UTF-8, a field named clock, a field whose key contains password, secret, token,
// verifier or salt (in any case) and a field whose value holds 32 hex digits in a row. That screen catches slips,
// nothing more.
//
// The clock never blocks an entry. Append records the later of the clock's time and the last entry's, and never one
// past the year 9999. When that is not the clock's reading, the entry also gets the field clock, which holds the
// reading, and the function of WithClockBehind is told. After a failed write the log takes no more entries. Append
// copies fields first, and screens and writes the copy.
func (l *Log) Append(actor, act string, fields map[string]string) (Entry, error) {
	own := maps.Clone(fields)
	if err := check(actor, act, own); err != nil {
		return Entry{}, err
	}
	e, clock, err := l.append(actor, act, own)
	if err == nil && l.onBehind != nil && !e.Time.Equal(clock) {
		l.onBehind(clock, e.Time)
	}
	return e, err
}

// append writes the entry and returns it with the clock's reading.
func (l *Log) append(actor, act string, fields map[string]string) (Entry, time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return Entry{}, time.Time{}, ErrClosed
	}
	if l.err != nil {
		return Entry{}, time.Time{}, l.err
	}
	e, line, clock, err := l.next(actor, act, fields)
	if err != nil {
		return Entry{}, clock, err
	}
	n, err := l.file.Write(line)
	if err == nil && n != len(line) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = l.file.Sync()
	}
	if err != nil {
		l.err = fmt.Errorf("audit: appending entry %d failed, the log takes no more entries: %w", e.Seq, err)
		return Entry{}, clock, l.err
	}
	l.seq, l.hash, l.last = e.Seq, e.Hash, e.Time
	return e, clock, nil
}

// next builds the entry that follows the log's last, and its line, with the time held as the clock requires. It
// returns the clock's reading too. It takes fields over. The caller holds the lock or owns the log.
func (l *Log) next(actor, act string, fields map[string]string) (Entry, []byte, time.Time, error) {
	clock := l.clock().UTC()
	at := clock
	if at.Before(l.last) {
		at = l.last
	}
	if at.After(maxTime) {
		at = maxTime
	}
	if fields == nil {
		fields = map[string]string{}
	}
	if !at.Equal(clock) {
		fields[clockField] = clock.Format(timeLayout)
	}
	e := Entry{Seq: l.seq + 1, Time: at, Actor: actor, Act: act, Fields: fields, Prev: l.hash}
	e.Hash = e.hash()
	line := append(e.appendJSON(nil, true), '\n')
	if len(line) > maxLine {
		return Entry{}, nil, clock, fmt.Errorf("%w: the entry is longer than %d bytes", ErrRefused, maxLine)
	}
	return e, line, clock, nil
}

func check(actor, act string, fields map[string]string) error {
	for _, name := range [...]struct{ what, text string }{{"actor", actor}, {"act", act}} {
		switch {
		case name.text == "":
			return fmt.Errorf("%w: the %s is empty", ErrRefused, name.what)
		case !utf8.ValidString(name.text):
			return fmt.Errorf("%w: the %s is not valid UTF-8", ErrRefused, name.what)
		case strings.ContainsFunc(name.text, unicode.IsControl):
			return fmt.Errorf("%w: the %s holds a control character", ErrRefused, name.what)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		switch value := fields[key]; {
		case !utf8.ValidString(key) || !utf8.ValidString(value):
			return fmt.Errorf("%w: field %q is not valid UTF-8", ErrRefused, key)
		case strings.EqualFold(key, clockField):
			return fmt.Errorf("%w: the field %q is the log's own", ErrRefused, key)
		case secretKey(key):
			return fmt.Errorf("%w: field %q looks like a secret", ErrRefused, key)
		case secretValue(value):
			return fmt.Errorf("%w: the value of field %q looks like a secret", ErrRefused, key)
		}
	}
	return nil
}

func secretKey(key string) bool {
	lower := strings.ToLower(key)
	for _, word := range secretWords {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

// secretValue flags 32 hex digits in a row. It does not tell a real hash from a key; both are refused, on purpose.
func secretValue(value string) bool {
	run := 0
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' {
			if run++; run >= hexRun {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

// Verify checks the whole chain in the file at path. It returns the number of entries that verified and, if the
// file is not a valid chain, an error that names the line and the reason and wraps ErrCorrupt, or ErrHalfWritten
// for a last line without its newline. It reads a file that a Log holds; but it can then see an append half done.
func Verify(path string) (entries int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := verifyStream(f, nil)
	return st.entries, err
}

// Recent returns entries of the log at path, oldest first, once the whole chain has verified: the last limit ones, or, with
// after above 0, the first limit ones numbered above it. Append lets no secret in, so an entry can be shown as it is. The
// caller sees to it that nothing is appended meanwhile.
func Recent(path string, after uint64, limit int) ([]Entry, error) {
	if limit < 1 {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	_, err = verifyStream(f, func(e Entry) {
		if after > 0 {
			if e.Seq > after && len(out) < limit {
				out = append(out, e)
			}
			return
		}
		if len(out) >= limit && len(out)-limit >= limit { // never the whole of a long log; written so that no limit overflows
			out = out[:copy(out, out[len(out)-limit:])]
		}
		out = append(out, e)
	})
	if err != nil {
		return nil, err
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

// TimeText is the entry's time as the log writes it.
func (e Entry) TimeText() string { return e.Time.UTC().Format(timeLayout) }

// busy is the error for a log that another Open holds.
func busy(path string, cause error) error {
	return fmt.Errorf("%w: %s (%v)", ErrBusy, path, cause)
}

// state is what a verified prefix of the log leaves.
type state struct {
	entries int
	seq     uint64
	hash    string
	last    time.Time
	size    int64 // the bytes of the lines that verified
	partial int   // the bytes of a last line without its newline, when there is one
}

// verifyStream checks the chain read from r and calls visit, if it is not nil, for every entry that verified.
func verifyStream(r io.Reader, visit func(Entry)) (state, error) {
	st := state{hash: zeroHash}
	br := bufio.NewReaderSize(r, maxLine)
	for line := 1; ; line++ {
		raw, err := br.ReadSlice('\n')
		switch {
		case err == nil:
		case errors.Is(err, bufio.ErrBufferFull):
			return st, corrupt(line, "longer than %d bytes", maxLine)
		case err == io.EOF && len(raw) == 0:
			return st, nil
		case err == io.EOF:
			st.partial = len(raw)
			return st, fmt.Errorf("%w: line %d: no trailing newline after %d bytes", ErrHalfWritten, line, len(raw))
		default:
			return st, err
		}
		e, err := st.next(raw[:len(raw)-1])
		if err != nil {
			return st, corrupt(line, "%v", err)
		}
		st.entries++
		st.seq, st.hash, st.last = e.Seq, e.Hash, e.Time
		st.size += int64(len(raw))
		if visit != nil {
			visit(e)
		}
	}
}

func corrupt(line int, format string, args ...any) error {
	return fmt.Errorf("%w: line %d: %s", ErrCorrupt, line, fmt.Sprintf(format, args...))
}

// next checks one line, without its newline, as the entry that follows the state.
func (st *state) next(body []byte) (Entry, error) {
	e, err := decode(body)
	if err != nil {
		return Entry{}, err
	}
	switch {
	case e.Seq != st.seq+1:
		return Entry{}, fmt.Errorf("wrong seq: have %d, want %d", e.Seq, st.seq+1)
	case e.Prev != st.hash:
		return Entry{}, errors.New("wrong prev")
	case e.Hash != e.hash():
		return Entry{}, errors.New("wrong hash")
	case e.Time.Before(st.last):
		return Entry{}, errors.New("time earlier than the previous entry's")
	case !bytes.Equal(e.appendJSON(nil, true), body):
		return Entry{}, errors.New("not in canonical form")
	}
	return e, nil
}

// decode reads the fields of a line. It checks the keys and the types of the values, nothing else.
func decode(body []byte) (Entry, error) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(body, &members); err != nil {
		return Entry{}, fmt.Errorf("invalid JSON: %v", err)
	}
	if members == nil {
		return Entry{}, errors.New("invalid JSON: not an object")
	}
	var unknown []string
	for key := range members {
		if !slices.Contains(keyOrder[:], key) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return Entry{}, fmt.Errorf("unknown key %q", clip(unknown[0]))
	}
	for _, key := range keyOrder {
		if _, ok := members[key]; !ok {
			return Entry{}, fmt.Errorf("missing key %q", key)
		}
	}
	var e Entry
	var when string
	targets := [...]any{&e.Seq, &when, &e.Actor, &e.Act, &e.Fields, &e.Prev, &e.Hash}
	for i, key := range keyOrder {
		raw := members[key]
		if string(raw) == "null" || json.Unmarshal(raw, targets[i]) != nil {
			return Entry{}, fmt.Errorf("invalid value for key %q", key)
		}
	}
	t, err := time.Parse(timeLayout, when)
	if err != nil {
		return Entry{}, errors.New("invalid time")
	}
	e.Time = t
	return e, nil
}

func clip(s string) string {
	if r := []rune(s); len(r) > 32 {
		return string(r[:32]) + "..."
	}
	return s
}
