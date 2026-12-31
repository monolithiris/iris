// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"openwatch/internal/fileutil"
	"openwatch/internal/logx"
)

// BotName is the name of the built-in bot, which has no profile file.
const BotName = "Bot"

// key is the name an account is known by: the name in lower case with the spaces round it taken off. The account's id
// and profile take it, so two names with one key are one account.
func key(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// SameName reports whether two names are one account's: they have one key, as its id and profile take it. Anything
// that holds a name against an account (a ban, a kick, the game an account plays) compares names with it.
func SameName(a, b string) bool { return key(a) == key(b) }

// ID is a stable account id derived from the name, so a player keeps their id between runs.
func ID(name string) uint64 {
	return 0x10000000 | uint64(crc32.ChecksumIEEE([]byte(key(name)))&0x0FFFFFFF)
}

// BattleTag is the player's BattleTag: the nickname and 4 digits from the account id ("Jeff#6691"). The client
// shows the part before '#' as the name and the whole tag in the social screens, and players type it to add a
// friend. The digits never change.
func BattleTag(nickname string, accountLo uint64) string {
	return fmt.Sprintf("%s#%d", strings.TrimSpace(nickname), 1000+accountLo%9000)
}

// Account is a player: a login name, an id and a saved profile.
type Account struct {
	Name    string
	ID      uint64 // the low half of the account id
	Profile *Profile
	Path    string
	Virtual bool  // the built-in bot has no file
	Created int64 // Unix time the profile file was made; "offline since" for one never used
	Status  int   // status dropdown for friends: 1 online, 2 away, 3 busy, 4 appear offline

	// writing makes the profile file's writes one at a time, in the order their contents were taken. later is the content
	// SaveLater took that no write has put in the file yet, laterFailed what is told when its write fails. Path changes
	// under writing too (Remove), as WriteLater reads it without the lobby's state lock.
	writing     sync.Mutex
	later       []byte
	laterFailed func(error)
}

// BattleTag is this account's BattleTag.
func (a *Account) BattleTag() string { return BattleTag(a.Profile.PlayerName, a.ID) }

// Save writes the profile, unless the account has no file. A write SaveLater left is made first.
func (a *Account) Save() error {
	if a.Path == "" || a.Virtual {
		return nil
	}
	data, err := a.Profile.encode()
	if err != nil {
		return err
	}
	a.writing.Lock()
	defer a.writing.Unlock()
	a.writeLater()
	return fileutil.WriteAtomic(a.Path, data, 0o644)
}

// SaveLater takes the profile's content now, under the lobby's state lock as Save does, and leaves its write to WriteLater,
// which the caller makes once it has let go of that lock. The writes keep their order: a Save, SaveLater or Remove of the
// account that comes before that WriteLater makes the write first. failed is told when that write fails, whoever makes it.
func (a *Account) SaveLater(failed func(error)) error {
	if a.Path == "" || a.Virtual {
		return nil
	}
	data, err := a.Profile.encode()
	if err != nil {
		return err
	}
	a.writing.Lock()
	defer a.writing.Unlock()
	a.writeLater()
	a.later, a.laterFailed = data, failed
	return nil
}

// WriteLater makes the write SaveLater left, unless another write made it already. It needs no lock of the caller's.
func (a *Account) WriteLater() {
	a.writing.Lock()
	defer a.writing.Unlock()
	a.writeLater()
}

// writeLater is WriteLater with writing held.
func (a *Account) writeLater() {
	if a.later == nil {
		return
	}
	if err := fileutil.WriteAtomic(a.Path, a.later, 0o644); err != nil && a.laterFailed != nil {
		a.laterFailed(err)
	}
	a.later, a.laterFailed = nil, nil
}

// Registry is the saved profiles, loaded on demand. New accounts start as a copy of the template profile.
type Registry struct {
	directory string
	template  string
	log       logx.Logger
	Bot       *Account

	mu       sync.Mutex // guards byName, staged, shown and the list of saved names
	byName   map[string]*Account
	staged   map[string]*staged // by key: what Stage readied for the account's next Get
	saved    []string           // the names of the folder's profile files
	savedIDs map[uint64]string  // by id: an empty name marks a collision
	savedAt  time.Time          // when saved was read; zero: it is read again at its next use
	shown    map[string]string  // by saved name: the name its player showed when its file was read (closedShown)
}

// A staged profile is what Stage read or made, without the lobby's state lock, for the next Get of an account, which
// takes it under that lock while the file it came from reads as it did (a login looks its account up before it waits
// for the lock): the profile as LoadOrCreate would give it, and the line it would log; for a new account (isNew) the
// profile file too, beside its path where no list of accounts looks, for Get to rename into place.
type staged struct {
	ready      bool   // false while Stage works on it
	path       string // the profile file of the name Stage was given: a Get of the key in another letter case does not take it
	isNew      bool
	profile    *Profile
	note       string
	file       string // a new account's profile file; "" for an account that has one
	read       []byte // the profile file as read, or for a new account the template file
	noTemplate bool   // a new account's template file did not read
}

// drop removes the file of a staged profile no Get takes.
func (s *staged) drop() {
	if s.file != "" {
		_ = os.Remove(s.file)
	}
}

// savedAge is how long the list of saved names stands in for the folder: the lobby reads it under its state lock, per friend of a
// player who logs in, and a slow disk must not hold every player for that. An account the Registry makes or removes changes the list at
// once. Only another program writes the folder besides (a profile put back by hand, a tool): a file it adds or takes away shows in the
// list within this time, and a lookup that finds nothing reads the folder first (eachSaved, Get).
const savedAge = 5 * time.Second

// NewRegistry keeps profiles in directory, creating it. log may be nil.
func NewRegistry(directory, template string, log logx.Logger) (*Registry, error) {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, err
	}
	bot := Default()
	bot.PlayerName, bot.Level, bot.EndorsementScore = BotName, 250, EndorsementScoreOf(5)
	return &Registry{
		directory: directory,
		template:  template,
		log:       log,
		Bot:       &Account{Name: BotName, ID: ID(BotName), Profile: bot, Virtual: true, Status: 1},
		byName:    map[string]*Account{},
		staged:    map[string]*staged{},
		shown:     map[string]string{},
	}, nil
}

// pathFor is the profile file for a name, keeping only characters that are safe in a file name.
func (r *Registry) pathFor(name string) string {
	var safe []rune
	for _, c := range name {
		if unicode.IsLetter(c) || unicode.IsNumber(c) || c == '-' || c == '_' || c == ' ' {
			safe = append(safe, c)
		}
	}
	file := strings.TrimSpace(string(safe))
	if file == "" {
		file = "player"
	}
	return filepath.Join(r.directory, file+".json")
}

// Errors of Get.
var (
	ErrBadName = errors.New("accounts: not an account name")
	ErrIDTaken = errors.New("accounts: another account has this name's id")
)

// maxNameRunes is the longest account name.
const maxNameRunes = 64

// reservedFileNames are names Windows keeps for devices, with any extension.
var reservedFileNames = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

func init() {
	for i := 1; i <= 9; i++ {
		reservedFileNames[fmt.Sprintf("com%d", i)] = true
		reservedFileNames[fmt.Sprintf("lpt%d", i)] = true
	}
}

// hexRunLimit is the run of hex digits the audit log takes for a key, a salt or a verifier, and refuses.
const hexRunLimit = 32

// ValidName reports whether a name, its surrounding spaces taken off, can be an account: 1 to 64 letters, digits,
// '-', '_' and spaces, so that it is its own file name and no two names but ones that differ in letter case share
// a file; not a name Windows keeps for a device, not the bot's, and without 32 hex digits in a row, which the audit
// log would refuse in every admin act on the account.
func ValidName(name string) error {
	name = strings.TrimSpace(name)
	n, run := 0, 0
	for _, c := range name {
		if !(unicode.IsLetter(c) || unicode.IsNumber(c) || c == '-' || c == '_' || c == ' ') {
			return fmt.Errorf("%w: %q", ErrBadName, name)
		}
		n++
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' {
			run++
		} else {
			run = 0
		}
		if run >= hexRunLimit {
			return fmt.Errorf("%w: %q holds %d hex digits in a row", ErrBadName, name, hexRunLimit)
		}
	}
	if n == 0 || n > maxNameRunes || reservedFileNames[strings.ToLower(name)] || strings.EqualFold(name, BotName) {
		return fmt.Errorf("%w: %q", ErrBadName, name)
	}
	return nil
}

// The length of a retail BattleTag's name (Blizzard support article 26963).
const (
	minNewNameRunes = 3
	maxNewNameRunes = 12
)

// ValidNewName reports whether a name can be given now, to a new account or later as an account's new name: a valid
// name (ValidName) a retail BattleTag could have, 3 to 12 letters, accented ones too, and digits, starting with a
// letter. Accounts made before this rule keep their names: ValidName alone opens the ones that exist.
func ValidNewName(name string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	runes := []rune(name)
	ok := len(runes) >= minNewNameRunes && len(runes) <= maxNewNameRunes
	for i, c := range runes {
		ok = ok && (nameLetter(c) || i > 0 && c >= '0' && c <= '9')
	}
	if !ok {
		return fmt.Errorf("%w: %q is not 3 to 12 letters and digits starting with a letter, as a BattleTag", ErrBadName, name)
	}
	return nil
}

// NewAccountName reports whether an account can be made with a name now: ValidNewName, or ValidName alone for a name
// whose profile is saved from before, so that a profile kept without its password can be given one again.
func (r *Registry) NewAccountName(name string) error {
	if slices.ContainsFunc(r.AllSaved(), func(saved string) bool { return SameName(saved, name) }) {
		return ValidName(name)
	}
	return ValidNewName(name)
}

// nameLetter is a letter a new name can hold: not a modifier letter, a full-width form or a Hangul filler, which show
// blank or as another letter.
func nameLetter(c rune) bool {
	return unicode.IsLetter(c) && !unicode.Is(unicode.Lm, c) && !(c >= 0xFF00 && c <= 0xFFEF) &&
		c != 0x115F && c != 0x1160 && c != 0x3164
}

// Get returns the account for a name, creating its profile file on first use. It refuses a name that is not
// valid (ValidName) and one whose id another account has.
func (r *Registry) Get(name string) (*Account, error) {
	if err := ValidName(name); err != nil {
		return nil, err
	}
	k := key(name)
	r.mu.Lock()
	if account, ok := r.byName[k]; ok {
		r.mu.Unlock()
		return account, nil
	}
	r.mu.Unlock()
	login := strings.TrimSpace(name)
	id := ID(login)
	names := r.AllSaved()
	if !slices.ContainsFunc(names, func(saved string) bool { return SameName(saved, login) }) {
		// a new account: its id is held against the folder as it is, not as it was listed
		r.forgetSaved()
		names = r.AllSaved()
	}
	for _, saved := range names {
		if !SameName(saved, login) && ID(saved) == id {
			return nil, fmt.Errorf("%w: %q and %q", ErrIDTaken, login, saved)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if account, ok := r.byName[k]; ok {
		return account, nil
	}
	path := r.pathFor(name)
	_, statErr := os.Stat(path)
	isNew := os.IsNotExist(statErr)
	profile := r.takeStaged(k, path, isNew)
	if profile == nil {
		if isNew {
			if template, err := os.ReadFile(r.template); err == nil {
				if err := fileutil.WriteAtomic(path, template, 0o644); err != nil {
					return nil, err
				}
			}
		}
		var err error
		if profile, err = LoadOrCreate(path, r.log); err != nil {
			return nil, err
		}
		if isNew {
			// Only a new profile takes the account name; after that the nickname is the player's own.
			profile.PlayerName = login
			if err := profile.Save(path); err != nil {
				return nil, err
			}
		}
	}
	created, err := creationTime(path)
	if err != nil {
		return nil, err
	}
	account := &Account{Name: login, ID: id, Profile: profile, Path: path, Created: created, Status: 1}
	r.byName[k] = account
	if isNew {
		r.savedAt = time.Time{}
	}
	return account, nil
}

// AllSaved lists the names of every saved profile plus the accounts opened this run. A file whose name is not a
// valid account name is left out. The profiles are as the folder was at most savedAge ago.
func (r *Registry) AllSaved() []string {
	names := map[string]bool{}
	r.mu.Lock()
	r.refreshSavedLocked()
	for _, name := range r.saved {
		names[name] = true
	}
	for _, a := range r.byName {
		names[a.Name] = true
	}
	r.mu.Unlock()
	out := make([]string, 0, len(names))
	for n := range names {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// KnownID checks the account list without opening a profile or refreshing a current list on a miss.
func (r *Registry) KnownID(id uint64) bool {
	if id == r.Bot.ID {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refreshSavedLocked()
	if r.savedIDs == nil {
		r.indexSavedIDsLocked()
	}
	return r.savedIDs[id] != ""
}

func (r *Registry) refreshSavedLocked() {
	if time.Since(r.savedAt) < savedAge {
		return
	}
	files, _ := filepath.Glob(filepath.Join(r.directory, "*.json"))
	r.saved = r.saved[:0]
	for _, file := range files {
		if name := strings.TrimSuffix(filepath.Base(file), ".json"); ValidName(name) == nil {
			r.saved = append(r.saved, name)
		}
	}
	r.savedIDs = nil
	r.savedAt = time.Now()
}

func (r *Registry) indexSavedIDsLocked() {
	r.savedIDs = make(map[uint64]string, len(r.saved)+len(r.byName))
	remember := func(name string) {
		id := ID(name)
		if previous, found := r.savedIDs[id]; found && !SameName(previous, name) {
			r.savedIDs[id] = ""
			return
		}
		r.savedIDs[id] = name
	}
	for _, name := range r.saved {
		remember(name)
	}
	for _, account := range r.byName {
		remember(account.Name)
	}
}

// Stage readies, without the lobby's state lock, what the next Get of a name opens: it reads the profile file, or for a new
// account makes the profile from the template, in a file beside its path that no list of accounts reads. That Get takes
// it under the lock while the profile file (or the template) reads as Stage read it, and does its own work otherwise, so
// nothing shows in the lists of accounts or the profile files before it, and it ends as it would have. A name that is not
// valid or is open, a file that does not read as a profile, one saved before the unlocks-reset marker and a write that
// fails are left to Get. Unstage drops what no Get took.
func (r *Registry) Stage(name string) {
	if ValidName(name) != nil {
		return
	}
	k := key(name)
	mine := &staged{}
	r.mu.Lock()
	_, open := r.byName[k]
	reserved := !open && r.staged[k] == nil
	var read *staged
	if reserved {
		r.staged[k] = mine
		// The files are read under mu, as every other read of them is: on Windows a file open here cannot be replaced, and
		// the writes that replace them run under mu (Get, SetTemplateEvents) or only once the account is open (Save).
		read = r.stageRead(r.pathFor(name))
	}
	r.mu.Unlock()
	if !reserved {
		return
	}
	s := r.stage(name, read)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.staged[k] != mine || s == nil { // a Get or an Unstage came first, or there is nothing to keep
		if r.staged[k] == mine {
			delete(r.staged, k)
		}
		if s != nil {
			s.drop()
		}
		return
	}
	s.ready = true
	r.staged[k] = s
}

// stageRead is what Stage reads for a profile file at path, with mu held: the file, or for a new account the template; nil
// when the file is there but does not read.
func (r *Registry) stageRead(path string) *staged {
	info, err := os.Stat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		return &staged{path: path, read: raw}
	} else if !os.IsNotExist(err) {
		return nil
	}
	s := &staged{path: path, isNew: true, file: path + ".staged"}
	raw, err := os.ReadFile(r.template)
	s.read, s.noTemplate = raw, err != nil
	return s
}

// stage is what Stage keeps for a name from what stageRead read, or nil: the profile as LoadOrCreate would make it, and for
// a new account its file, written beside its path.
func (r *Registry) stage(name string, s *staged) *staged {
	if s == nil {
		return nil
	}
	if !s.isNew {
		p := &Profile{}
		if json.Unmarshal(s.read, p) != nil || !p.UnlocksResetV2 {
			return nil
		}
		held := holdBalances(p)
		s.profile, s.note = p, loadedNote(p, s.path)+held
		return s
	}
	if s.noTemplate {
		s.profile = New()
		s.note = createdNote(s.profile, s.path)
	} else {
		p := &Profile{}
		if json.Unmarshal(s.read, p) != nil {
			return nil
		}
		if !p.UnlocksResetV2 { // as load clears the unlocks of the template's copy
			p.UnlockedItems = []any{}
		}
		s.profile, s.note = p, loadedNote(p, s.path)
	}
	s.profile.PlayerName = strings.TrimSpace(name)
	data, err := s.profile.encode()
	if err != nil || fileutil.WriteAtomic(s.file, data, 0o644) != nil {
		return nil
	}
	return s
}

// takeStaged is the profile Stage readied for the key while the files still read as Stage read them, with mu held (Get):
// a new account's file goes to path, and the line LoadOrCreate would have logged is logged. Otherwise it is nil, and what
// Stage left is dropped.
func (r *Registry) takeStaged(k, path string, isNew bool) *Profile {
	s := r.staged[k]
	delete(r.staged, k)
	if s == nil || !s.ready {
		return nil
	}
	source := path
	if isNew {
		source = r.template
	}
	read, err := os.ReadFile(source)
	same := s.path == path && s.isNew == isNew && (s.noTemplate && err != nil || !s.noTemplate && err == nil && bytes.Equal(read, s.read))
	if !same || isNew && os.Rename(s.file, path) != nil {
		s.drop()
		return nil
	}
	infof(r.log, "%s", s.note)
	return s.profile
}

// Unstage drops what Stage readied for a name that no Get took.
func (r *Registry) Unstage(name string) {
	k := key(name)
	r.mu.Lock()
	s := r.staged[k]
	delete(r.staged, k)
	r.mu.Unlock()
	if s != nil && s.ready {
		s.drop()
	}
}

// forgetSaved has the next AllSaved read the folder.
func (r *Registry) forgetSaved() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.savedAt = time.Time{}
}

// eachSaved visits the saved names until visit stops it: those listed and, when none of them was the one, those of a fresh read of the
// folder, so that the list hides no profile another program put there.
func (r *Registry) eachSaved(visit func(name string) (stop bool, err error)) error {
	seen := map[string]bool{}
	for range 2 {
		for _, name := range r.AllSaved() {
			if seen[name] {
				continue
			}
			seen[name] = true
			if stop, err := visit(name); stop || err != nil {
				return err
			}
		}
		r.forgetSaved()
	}
	return nil
}

// ByBattleTag returns the account with this BattleTag (any letter case), or nil.
func (r *Registry) ByBattleTag(tag string) (*Account, error) {
	wanted := strings.ToLower(strings.TrimSpace(tag))
	if !strings.Contains(wanted, "#") {
		return nil, nil
	}
	if strings.ToLower(r.Bot.BattleTag()) == wanted {
		return r.Bot, nil
	}
	var found *Account
	err := r.eachSaved(func(name string) (bool, error) {
		account, err := r.Get(name)
		if err != nil {
			return false, err
		}
		if strings.ToLower(account.BattleTag()) == wanted {
			found = account
			return true, nil
		}
		return false, nil
	})
	return found, err
}

// Shown returns the saved account whose player shows this name (any letter case), but for the account with the id except; nil if
// none. It opens no account but that one.
func (r *Registry) Shown(name string, except uint64) (*Account, error) {
	return r.byShown(func(saved, shown string) bool { return SameName(shown, name) && ID(saved) != except })
}

// Tagged is ByBattleTag for a saved account, and opens no other one.
func (r *Registry) Tagged(tag string) (*Account, error) {
	tag = strings.TrimSpace(tag)
	return r.byShown(func(saved, shown string) bool { return strings.EqualFold(BattleTag(shown, ID(saved)), tag) })
}

// byShown is the first saved account that fits, by its name and the one its player shows.
func (r *Registry) byShown(fits func(saved, shown string) bool) (*Account, error) {
	var found *Account
	err := r.eachSaved(func(saved string) (bool, error) {
		r.mu.Lock()
		account := r.byName[key(saved)]
		r.mu.Unlock()
		shown := ""
		if account != nil {
			shown = account.Profile.PlayerName
		} else {
			shown = r.closedShown(saved)
		}
		if !fits(saved, shown) {
			return false, nil
		}
		var err error
		found, err = r.Get(saved)
		return true, err
	})
	return found, err
}

// closedShown is the name in the profile file of an account that is not open, "" for a file that does not read. The file is read once:
// only an open account's player gets another name.
func (r *Registry) closedShown(saved string) string {
	r.mu.Lock()
	shown, known := r.shown[saved]
	r.mu.Unlock()
	if known {
		return shown
	}
	var p struct {
		PlayerName string `json:"player_name"`
	}
	raw, err := os.ReadFile(r.pathFor(saved))
	if err != nil || json.Unmarshal(raw, &p) != nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.shown[saved] = p.PlayerName
	return p.PlayerName
}

// ReadShown reads the names the saved accounts' players show, so that no lookup under the lobby's state lock has thousands of files to
// read. It runs beside the lobby, until ctx ends.
func (r *Registry) ReadShown(ctx context.Context) {
	for _, saved := range r.AllSaved() {
		if ctx.Err() != nil {
			return
		}
		r.closedShown(saved)
	}
}

// FreeName is a new name like this one that no player shows: its start with the first number from 2 on that is free.
func (r *Registry) FreeName(name string) (string, error) {
	runes := []rune(name)
	for n := 2; ; n++ {
		number := strconv.Itoa(n)
		free := string(runes[:min(len(runes), maxNewNameRunes-len(number))]) + number
		if holder, err := r.Shown(free, 0); err != nil || holder == nil {
			return free, err
		}
	}
}

// ByID returns the account with this id: the bot, an account opened this run, or a saved one; nil if none.
func (r *Registry) ByID(accountLo uint64) (*Account, error) {
	if accountLo == r.Bot.ID {
		return r.Bot, nil
	}
	r.mu.Lock()
	for _, a := range r.byName {
		if a.ID == accountLo {
			r.mu.Unlock()
			return a, nil
		}
	}
	r.mu.Unlock()
	var found *Account
	err := r.eachSaved(func(name string) (bool, error) {
		if ID(name) != accountLo {
			return false, nil
		}
		var err error
		found, err = r.Get(name)
		return true, err
	})
	return found, err
}

// ProfileOf is an account's profile for reading, and makes no account: the live profile of an open account, which the caller
// reads under the lobby's state lock, else the saved one, else what a new account would start with.
func (r *Registry) ProfileOf(name string) (*Profile, error) {
	if err := ValidName(name); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if account, ok := r.byName[key(name)]; ok {
		return account.Profile, nil
	}
	raw, err := os.ReadFile(r.pathFor(name))
	if errors.Is(err, os.ErrNotExist) {
		return r.templateLocked()
	}
	if err != nil {
		return nil, err
	}
	p := New()
	if err := p.UnmarshalJSON(raw); err != nil {
		return nil, fmt.Errorf("the profile of %s: %w", name, err)
	}
	return p, nil
}

// Template is the profile a new account copies.
func (r *Registry) Template() (*Profile, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.templateLocked()
}

// templateLocked is Template for a caller that holds r.mu.
func (r *Registry) templateLocked() (*Profile, error) {
	p := New()
	raw, err := os.ReadFile(r.template)
	switch {
	case err == nil:
		if err := p.UnmarshalJSON(raw); err != nil {
			return nil, fmt.Errorf("%s: %w", r.template, err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	return p, nil
}

// SetTemplateEvents sets the events of the template profile, which every account made afterwards starts with. Without
// a template file, one is made from a new profile.
func (r *Registry) SetTemplateEvents(events []string) error {
	return r.changeTemplate(func(p *Profile) { p.Events = events })
}

// SetTemplateLevel sets the level every account made afterwards starts at, as SetTemplateEvents sets the events.
func (r *Registry) SetTemplateLevel(level int) error {
	return r.changeTemplate(func(p *Profile) { p.SetLevel(level) })
}

func (r *Registry) changeTemplate(change func(*Profile)) error {
	r.mu.Lock() // a new account copies the template under the lock too
	defer r.mu.Unlock()
	p, err := r.templateLocked()
	if err != nil {
		return err
	}
	change(p)
	return p.Save(r.template)
}

// ChangeClosed changes the profile of a saved account that is not open in its file alone, so that it does not stay in memory. open
// says that the account is open: nothing is done then, as its live profile is the one to change. change reports whether the
// profile is another one now.
func (r *Registry) ChangeClosed(name string, change func(*Profile) bool) (open bool, err error) {
	r.mu.Lock() // no one opens the account meanwhile
	defer r.mu.Unlock()
	if _, open := r.byName[key(name)]; open {
		return true, nil
	}
	path := r.pathFor(name)
	p, err := load(path, nil)
	if err != nil || !change(p) {
		return false, err
	}
	return false, p.Save(path)
}

// Remove forgets an account and moves its profile aside, to a name no list of accounts reads, so that it can be put back by
// hand. It returns the moved file's name, "" when the account had no file. Call it under the lobby's state lock: a session
// that ends saves under the same lock.
func (r *Registry) Remove(name string, now time.Time) (string, error) {
	if err := ValidName(name); err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if account, ok := r.byName[key(name)]; ok {
		account.writing.Lock()
		account.writeLater() // the content a SaveLater took goes into the file before it is moved aside
		account.Path = ""    // a session that has still to end saves nothing
		account.writing.Unlock()
		delete(r.byName, key(name))
	}
	r.savedAt = time.Time{}
	path := r.pathFor(name)
	aside := path + ".removed-" + now.UTC().Format("20060102T150405Z")
	if err := os.Rename(path, aside); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return filepath.Base(aside), nil
}

// Unfriend takes an account's name out of every other saved profile's friends and friend requests, and its avoids, avoiders
// and players met (avoid.go), and returns how many profiles had it in their friends. Without it a removed account that others still list would be made again, with a new profile, the next
// time that account's friends are looked up. Call it under the lobby's state lock.
func (r *Registry) Unfriend(name string) (int, error) {
	count := 0
	for _, other := range r.AllSaved() {
		if SameName(other, name) {
			continue
		}
		account, err := r.Get(other)
		if err != nil {
			return count, err
		}
		p := account.Profile
		friends, requests := dropName(p.Friends, name), dropName(p.FriendRequests, name)
		unfriended := len(friends) < len(p.Friends) || len(requests) < len(p.FriendRequests)
		if !p.dropAvoidsOf(name) && !unfriended {
			continue
		}
		p.Friends, p.FriendRequests = friends, requests
		if err := account.Save(); err != nil {
			return count, err
		}
		if unfriended {
			count++
		}
	}
	return count, nil
}

// dropName is the names without the account's, in a new list.
func dropName(names []string, name string) []string {
	kept := make([]string, 0, len(names))
	for _, n := range names {
		if !SameName(n, name) {
			kept = append(kept, n)
		}
	}
	return kept
}
