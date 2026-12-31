// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package replays

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// The client stores comments and report reasons in a 512-byte NUL-terminated buffer.
	maxFeedbackBytes = 511
	// Reports outlive the replay. The index holds the newest reports up to this limit.
	maxLinkReports = 1024
)

var (
	ErrFeedbackText   = errors.New("invalid replay feedback text")
	ErrFeedbackClosed = errors.New("the replay feedback writer is closing")
)

func validFeedback(text string) bool {
	return len(text) <= maxFeedbackBytes && utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

// Note is one account's comment on a replay.
type Note struct {
	Match [2]uint64
	Text  string
}

// SetNote replaces an account's personal comment or clears it when text is empty.
func (s *Store) SetNote(match [2]uint64, account uint64, text string) error {
	if !validFeedback(text) {
		return ErrFeedbackText
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.feedbackClosed {
		return ErrFeedbackClosed
	}
	e := s.entries[match]
	if e == nil || account == 0 || !e.Has(account) && !e.Imported(account) {
		return ErrNoReplay
	}
	if e.Notes[account] == text {
		return nil
	}
	// Entry copies hold the old map while this update is under way.
	e.Notes = maps.Clone(e.Notes)
	if text == "" {
		delete(e.Notes, account)
	} else {
		if e.Notes == nil {
			e.Notes = make(map[uint64]string)
		}
		e.Notes[account] = text
	}
	s.changedLocked()
	return nil
}

// NotesOf returns the account's comments on stored replays, newest match first.
func (s *Store) NotesOf(account uint64) []Note {
	s.mu.Lock()
	defer s.mu.Unlock()
	var notes []Note
	for _, e := range s.sortedLocked() {
		if text := e.Notes[account]; text != "" {
			notes = append(notes, Note{Match: e.Match, Text: text})
		}
	}
	return notes
}

type linkReport struct {
	Match    [2]uint64 `json:"match"`
	Code     string    `json:"code"`
	Reporter uint64    `json:"reporter"`
	Reason   string    `json:"reason"`
	At       time.Time `json:"at"`
}

// ReportLink records a report of a share code. The account can report a code it has without importing it.
func (s *Store) ReportLink(code string, account uint64, reason string, now time.Time) error {
	if !validFeedback(reason) {
		return ErrFeedbackText
	}
	code = NormalCode(code)
	if account == 0 || len(code) != CodeLength {
		return ErrNoReplay
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.feedbackClosed {
		return ErrFeedbackClosed
	}
	match, ok := s.codes[codeKey(code)]
	if !ok {
		return ErrNoReplay
	}
	if slices.ContainsFunc(s.linkReports, func(r linkReport) bool { return r.Match == match && r.Reporter == account }) {
		return nil
	}
	if len(s.linkReports) >= maxLinkReports {
		s.linkReports = slices.Delete(s.linkReports, 0, len(s.linkReports)-maxLinkReports+1)
	}
	s.linkReports = append(s.linkReports, linkReport{Match: match, Code: s.entries[match].Code, Reporter: account,
		Reason: reason, At: now.UTC()})
	s.changedLocked()
	return nil
}
