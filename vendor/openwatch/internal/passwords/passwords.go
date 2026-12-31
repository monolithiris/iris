// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package passwords keeps the password records of the server's accounts in one file on the server's own machine: for
// each account its verifier (salt, verifier and iteration count), whether it is banned or suspended (until when, and the
// admin's reason) and whether it is a local admin; and one secret from which the records of unknown accounts are made. A
// password itself never reaches this package.
package passwords

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"openwatch/internal/accounts"
	"openwatch/internal/fileutil"
	"openwatch/internal/srp"
)

const (
	formatName  = "openwatch-passwords-1"
	secretLen   = 32 // bytes of a new secret, and the fewest a stored one may have
	maxNameLen  = 255
	minSaltLen  = 8
	maxSaltLen  = 64
	verifierLen = 384 // bytes of V, one element of the group
	filePerm    = 0o600

	// MaxReasonLen is the longest reason of a ban or a suspension, in bytes.
	MaxReasonLen = 1024
)

// ErrUnknown is what Delete, SetBanned, SetSuspended and SetAdmin return for a name that is not an account.
var ErrUnknown = errors.New("passwords: no such account")

// ErrBanned is what SetSuspended returns for a banned account: a ban holds without end, so it is lifted first.
var ErrBanned = errors.New("passwords: the account is banned")

// Why a name or a record is refused. The texts say what is wrong and never show the value.
var (
	errName       = errors.New("name must be 1 to 255 bytes of valid UTF-8")
	errSalt       = errors.New("salt must be 8 to 64 bytes")
	errVerifier   = errors.New("verifier must be 384 bytes")
	errIterations = fmt.Errorf("iteration count must be %d to %d", srp.AbsoluteMinIterations, srp.MaxIterations)
	errReason     = fmt.Errorf("reason must be at most %d bytes of valid UTF-8", MaxReasonLen)
)

// Store is the records of one file. It is safe for concurrent use and must not be copied. Every change writes the whole
// file before it returns. Printing a Store shows no record, even a copy of one and with a verb that does not fit: the
// secret sits behind a pointer to a string and the records behind an atomic pointer, which fmt prints as an address.
type Store struct {
	path       string
	secret     *string
	iterations uint32
	writing    sync.Mutex // one change at a time
	records    atomic.Pointer[table]
}

// table is never changed once it is in Store.records: a change is made on a copy and replaces it.
type table map[string]record

type record struct {
	salt, v    []byte
	iterations uint32
	banned     bool
	suspended  time.Time // the end of a suspension; zero for none. A record is banned or suspended, never both
	reason     string    // the admin's reason for the ban or the suspension
	admin      bool
}

// blocked reports whether the record may not play at now: it is banned, or its suspension runs.
func (r record) blocked(now time.Time) bool {
	return r.banned || r.suspended.After(now)
}

func (r record) verifier() srp.Verifier {
	return srp.Verifier{Salt: bytes.Clone(r.salt), V: bytes.Clone(r.v), Iterations: r.iterations}
}

// names returns the account names in byte order.
func (t table) names() []string {
	names := make([]string, 0, len(t))
	for name := range t {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Open reads the file at path, or creates it with a new secret of 32 bytes read from rand when it does not exist.
// A file that exists and does not read as a store is an error naming the problem, and is never replaced. The folder
// must exist. rand is read only to make a new secret.
func Open(path string, rand io.Reader) (*Store, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return create(path, rand)
	}
	if err != nil {
		return nil, refuse(err)
	}
	found, err := decode(raw)
	if err != nil {
		return nil, fmt.Errorf("passwords: %s does not read as a password store: %w", path, err)
	}
	return assemble(path, found.secret, found.iterations, found.records), nil
}

func create(path string, rand io.Reader) (*Store, error) {
	if rand == nil {
		return nil, errors.New("passwords: a new store needs a random source")
	}
	secret := make([]byte, secretLen)
	if _, err := io.ReadFull(rand, secret); err != nil {
		return nil, fmt.Errorf("passwords: reading a new secret: %w", err)
	}
	if len(bytes.TrimLeft(secret, "\x00")) == 0 {
		return nil, errors.New("passwords: the random source gave only zero bytes")
	}
	s := assemble(path, secret, srp.DefaultIterations, table{})
	if err := s.save(*s.records.Load()); err != nil {
		return nil, err
	}
	return s, nil
}

func assemble(path string, secret []byte, iterations uint32, records table) *Store {
	held := string(secret)
	s := &Store{path: path, secret: &held, iterations: iterations}
	s.records.Store(&records)
	return s
}

func (s *Store) secretBytes() []byte {
	return []byte(*s.secret)
}

// refuse puts the package's name on a reason.
func refuse(err error) error {
	return fmt.Errorf("passwords: %w", err)
}

func checkName(name string) error {
	if len(name) < 1 || len(name) > maxNameLen || !utf8.ValidString(name) {
		return errName
	}
	return nil
}

func checkReason(reason string) error {
	if len(reason) > MaxReasonLen || !utf8.ValidString(reason) {
		return errReason
	}
	return nil
}

func checkRecord(salt, v []byte, iterations uint32) error {
	switch {
	case len(salt) < minSaltLen || len(salt) > maxSaltLen:
		return errSalt
	case len(v) != verifierLen:
		return errVerifier
	case iterations < srp.AbsoluteMinIterations || iterations > srp.MaxIterations:
		return errIterations
	}
	return nil
}

// SetVerifier creates or replaces an account's verifier and keeps its flags, its suspension and its reason.
func (s *Store) SetVerifier(name string, v srp.Verifier) error {
	if err := checkName(name); err != nil {
		return refuse(err)
	}
	if err := checkRecord(v.Salt, v.V, v.Iterations); err != nil {
		return refuse(err)
	}
	fresh := record{salt: bytes.Clone(v.Salt), v: bytes.Clone(v.V), iterations: v.Iterations}
	return s.update(func(t table) error {
		old := t[name]
		fresh.banned, fresh.suspended, fresh.reason, fresh.admin = old.banned, old.suspended, old.reason, old.admin
		t[name] = fresh
		return nil
	})
}

// Delete removes an account with its flags. It returns ErrUnknown when there is no such account.
func (s *Store) Delete(name string) error {
	if err := checkName(name); err != nil {
		return refuse(err)
	}
	return s.update(func(t table) error {
		if _, ok := t[name]; !ok {
			return ErrUnknown
		}
		delete(t, name)
		return nil
	})
}

// SetBanned bans an account with the admin's reason ("" for none), in place of a suspension it has, or lifts its ban and
// the reason. It returns ErrUnknown when there is no such account.
func (s *Store) SetBanned(name string, banned bool, reason string) error {
	if err := checkReason(reason); err != nil {
		return refuse(err)
	}
	return s.modify(name, func(r *record) error {
		switch {
		case banned:
			r.banned, r.suspended, r.reason = true, time.Time{}, reason
		case r.banned:
			r.banned, r.reason = false, ""
		}
		return nil
	})
}

// SetSuspended suspends an account until a time with the admin's reason ("" for none), or lifts its suspension and the
// reason (a zero until). A suspension that has ended stays in the record and holds nothing. It returns ErrUnknown when
// there is no such account, and ErrBanned for a banned one.
func (s *Store) SetSuspended(name string, until time.Time, reason string) error {
	if err := checkReason(reason); err != nil {
		return refuse(err)
	}
	return s.modify(name, func(r *record) error {
		switch {
		case r.banned && !until.IsZero():
			return ErrBanned
		case !r.banned:
			r.suspended, r.reason = until.UTC().Truncate(time.Second), reason // as the file keeps it
			if until.IsZero() {
				r.reason = ""
			}
		}
		return nil
	})
}

// SetAdmin makes an account a local admin or takes that back. It returns ErrUnknown when there is no such account.
func (s *Store) SetAdmin(name string, admin bool) error {
	return s.modify(name, func(r *record) error {
		r.admin = admin
		return nil
	})
}

func (s *Store) modify(name string, change func(*record) error) error {
	if err := checkName(name); err != nil {
		return refuse(err)
	}
	return s.update(func(t table) error {
		r, ok := t[name]
		if !ok {
			return ErrUnknown
		}
		if err := change(&r); err != nil {
			return err
		}
		t[name] = r
		return nil
	})
}

func (s *Store) lookup(name string) (record, bool) {
	r, ok := (*s.records.Load())[name]
	return r, ok
}

// Known reports whether the name is an account, banned or not.
func (s *Store) Known(name string) bool {
	_, ok := s.lookup(name)
	return ok
}

// Banned reports whether the name is a banned account.
func (s *Store) Banned(name string) bool {
	r, ok := s.lookup(name)
	return ok && r.banned
}

// Sanction is what keeps an account from playing: a ban, or a suspension until a time; Reason is the admin's.
type Sanction struct {
	Banned bool
	Until  time.Time // the end of a suspension; zero for a ban
	Reason string
}

// Sanction is the ban, or the suspension that runs at now, of the name's record; ok is false when neither holds.
func (s *Store) Sanction(name string, now time.Time) (Sanction, bool) {
	r, found := s.lookup(name)
	if !found || !r.blocked(now) {
		return Sanction{}, false
	}
	if r.banned {
		return Sanction{Banned: true, Reason: r.reason}, true
	}
	return Sanction{Until: r.suspended, Reason: r.reason}, true
}

// SanctionAnySpelling is Sanction for every record of the account the name stands for, as BannedAnySpelling: a ban
// before a suspension, and of suspensions the one that ends last.
func (s *Store) SanctionAnySpelling(name string, now time.Time) (Sanction, bool) {
	var held Sanction
	ok := false
	for _, spelling := range s.Spellings(name) {
		if sanction, found := s.Sanction(spelling, now); found && (!ok || sanction.Banned || !held.Banned && sanction.Until.After(held.Until)) {
			held, ok = sanction, true
		}
	}
	return held, ok
}

// Admin reports whether the name is a local admin.
func (s *Store) Admin(name string) bool {
	r, ok := s.lookup(name)
	return ok && r.admin
}

// Names returns the account names in byte order.
func (s *Store) Names() []string {
	return s.records.Load().names()
}

// Spellings are the names of the records that are the account the name stands for, in byte order: the names alike once
// their letters are lower-cased and the spaces round them taken off, as the accounts' ids and profiles take them. The
// records keep their names apart, so an account may have several.
func (s *Store) Spellings(name string) []string {
	var out []string
	for _, spelling := range s.records.Load().names() {
		if accounts.SameName(spelling, name) {
			out = append(out, spelling)
		}
	}
	return out
}

// AdminAnySpelling reports whether a record of the account the name stands for is a local admin's.
func (s *Store) AdminAnySpelling(name string) bool {
	if s.Admin(name) {
		return true
	}
	for spelling, r := range *s.records.Load() {
		if r.admin && accounts.SameName(spelling, name) {
			return true
		}
	}
	return false
}

// BannedAnySpelling reports whether a record of the account the name stands for is banned: a ban holds for the one
// account that every spelling stands for.
func (s *Store) BannedAnySpelling(name string) bool {
	for _, spelling := range s.Spellings(name) {
		if s.Banned(spelling) {
			return true
		}
	}
	return false
}

// FirstReply is the record the sign-in answers an identity's first message with, as the srp package's caller rules ask:
// the fake record is computed for every name; a known account gets its own record, an unknown name the fake, so the two
// cost the same and differ only at the proof. A banned or suspended account gets its own record too: a wrong password
// fails at the proof as for any name, and the right one is refused at the game's Battle.net logon, where the client
// shows its own screen for a ban or a suspension (D46). A fake takes an iteration count the real records have
// (fakeIterations). A name that cannot be an account is refused, so that nothing long or malformed is hashed.
func (s *Store) FirstReply(name string) (srp.Verifier, error) {
	if err := checkName(name); err != nil {
		return srp.Verifier{}, refuse(err)
	}
	t := *s.records.Load()
	fake, err := srp.FakeVerifier(s.secretBytes(), name, fakeIterations(t, s.secretBytes(), name, s.iterations))
	if err != nil {
		return srp.Verifier{}, err
	}
	if r, ok := t[name]; ok {
		return r.verifier(), nil
	}
	return fake, nil
}

// fakeIterations is the iteration count of name's fake record: one of the counts the records have, chosen by the name
// and weighted by how many records have each, so that the counts of unknown names are spread as the accounts' are and
// a count tells no more than the records do; the store's own count when it holds no record. It costs the same for
// every name.
func fakeIterations(t table, secret []byte, name string, stored uint32) uint32 {
	counts := map[uint32]uint64{}
	for _, r := range t {
		counts[r.iterations]++
	}
	if len(counts) == 0 {
		return stored
	}
	sorted := slices.Sorted(maps.Keys(counts))
	if len(sorted) == 1 {
		return sorted[0]
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("iterations"))
	mac.Write([]byte(name))
	pick := binary.BigEndian.Uint64(mac.Sum(nil)) % uint64(len(t))
	for _, count := range sorted {
		if pick < counts[count] {
			return count
		}
		pick -= counts[count]
	}
	return sorted[len(sorted)-1]
}

// Iterations is the count new verifiers are made with, and the fakes' while the store holds no record:
// srp.DefaultIterations unless the file says otherwise.
func (s *Store) Iterations() uint32 {
	return s.iterations
}

// String says how many accounts the store holds and nothing else.
func (s *Store) String() string {
	return fmt.Sprintf("passwords.Store{accounts: %d}", len(*s.records.Load()))
}

// Format prints String whatever the verb, so printing a Store shows no record.
func (s *Store) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, s.String())
}

// update makes a change on a copy of the records, writes the file from the copy and only then puts the copy in place,
// so that a failed write leaves the records, like the file, as they were.
func (s *Store) update(edit func(t table) error) error {
	s.writing.Lock()
	defer s.writing.Unlock()
	next := maps.Clone(*s.records.Load())
	if err := edit(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.records.Store(&next)
	return nil
}

func (s *Store) save(t table) error {
	data, err := encode(s.secretBytes(), s.iterations, t)
	if err != nil {
		return err
	}
	if err := fileutil.WriteAtomic(s.path, data, filePerm); err != nil {
		return fmt.Errorf("passwords: writing the store: %w", err)
	}
	return nil
}

// The file is JSON, its keys in the order of these fields, the accounts sorted by name and the bytes in lowercase hex.
// Reading wants every key, and the banned and admin flags are pointers so that one left out is noticed. Only an account
// with a suspension has suspended_until (RFC 3339, UTC), and only one with a reason has reason, so a file of a server
// before them reads the same.
type fileDoc struct {
	Format     string        `json:"format"`
	Secret     string        `json:"secret"`
	Iterations uint32        `json:"iterations"`
	Accounts   []fileAccount `json:"accounts"`
}

type fileAccount struct {
	Name       string `json:"name"`
	Salt       string `json:"salt"`
	Verifier   string `json:"verifier"`
	Iterations uint32 `json:"iterations"`
	Banned     *bool  `json:"banned"`
	Suspended  string `json:"suspended_until,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Admin      *bool  `json:"admin"`
}

func encode(secret []byte, iterations uint32, t table) ([]byte, error) {
	doc := fileDoc{
		Format:     formatName,
		Secret:     hex.EncodeToString(secret),
		Iterations: iterations,
		Accounts:   make([]fileAccount, 0, len(t)),
	}
	for _, name := range t.names() {
		r := t[name]
		suspended := ""
		if !r.suspended.IsZero() {
			suspended = r.suspended.UTC().Format(time.RFC3339)
		}
		doc.Accounts = append(doc.Accounts, fileAccount{
			Name:       name,
			Salt:       hex.EncodeToString(r.salt),
			Verifier:   hex.EncodeToString(r.v),
			Iterations: r.iterations,
			Banned:     &r.banned,
			Suspended:  suspended,
			Reason:     r.reason,
			Admin:      &r.admin,
		})
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("passwords: encoding the store: %w", err)
	}
	return out.Bytes(), nil
}

type contents struct {
	secret     []byte
	iterations uint32
	records    table
}

// decode reads a file's bytes. What it refuses it names without quoting the file, so an error never shows a record.
func decode(raw []byte) (*contents, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("the file is not valid UTF-8")
	}
	var doc fileDoc
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, describe(err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("data follows the store")
	}
	if doc.Format != formatName {
		return nil, fmt.Errorf("the format is not %q", formatName)
	}
	secret, err := hex.DecodeString(doc.Secret)
	if err != nil {
		return nil, errors.New("the secret is not hexadecimal")
	}
	if len(secret) < secretLen {
		return nil, fmt.Errorf("the secret is shorter than %d bytes", secretLen)
	}
	if doc.Iterations < srp.AbsoluteMinIterations || doc.Iterations > srp.MaxIterations {
		return nil, fmt.Errorf("the store's %w", errIterations)
	}
	if doc.Accounts == nil {
		return nil, errors.New("the list of accounts is missing")
	}
	records := make(table, len(doc.Accounts))
	position := make(map[string]int, len(doc.Accounts))
	for i, a := range doc.Accounts {
		r, err := a.parse()
		if err != nil {
			return nil, fmt.Errorf("account %d: %w", i+1, err)
		}
		if first, dup := position[a.Name]; dup {
			return nil, fmt.Errorf("account %d has the same name as account %d", i+1, first)
		}
		position[a.Name] = i + 1
		records[a.Name] = r
	}
	return &contents{secret: secret, iterations: doc.Iterations, records: records}, nil
}

func (a fileAccount) parse() (record, error) {
	if err := checkName(a.Name); err != nil {
		return record{}, err
	}
	salt, err := hex.DecodeString(a.Salt)
	if err != nil {
		return record{}, errors.New("salt is not hexadecimal")
	}
	v, err := hex.DecodeString(a.Verifier)
	if err != nil {
		return record{}, errors.New("verifier is not hexadecimal")
	}
	if err := checkRecord(salt, v, a.Iterations); err != nil {
		return record{}, err
	}
	if a.Banned == nil || a.Admin == nil {
		return record{}, errors.New("banned and admin must both be given")
	}
	var suspended time.Time
	if a.Suspended != "" {
		if suspended, err = time.Parse(time.RFC3339, a.Suspended); err != nil {
			return record{}, errors.New("suspended_until is not an RFC 3339 time")
		}
	}
	if *a.Banned && !suspended.IsZero() {
		return record{}, errors.New("a banned account has no suspension")
	}
	if err := checkReason(a.Reason); err != nil {
		return record{}, err
	}
	return record{salt: salt, v: v, iterations: a.Iterations, banned: *a.Banned, suspended: suspended, reason: a.Reason,
		admin: *a.Admin}, nil
}

// describe says what is wrong with a file the JSON decoder refused. The decoder's own texts can quote a byte of the
// file, so they are not passed on.
func describe(err error) error {
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return errors.New("the file is empty or ends too soon")
	case errors.As(err, &syntax):
		return fmt.Errorf("not valid JSON (error at byte %d)", syntax.Offset)
	case errors.As(err, &kind):
		if kind.Field == "" {
			return errors.New("the top level is not an object")
		}
		return fmt.Errorf("the value of %q has the wrong type or size", kind.Field)
	case strings.HasPrefix(err.Error(), "json: unknown field"):
		return errors.New("a key the format does not have")
	}
	return errors.New("not valid JSON")
}
