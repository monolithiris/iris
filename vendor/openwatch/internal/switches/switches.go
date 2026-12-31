// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package switches is the game server's test and experiment switches. All are off until the local admin surface sets
// one; nothing else writes them. The match asks for a switch on every command of every player, so a read takes no
// lock: the values are an immutable map behind an atomic pointer, replaced whole by each change.
package switches

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

// MaxValue is the longest value a switch takes, in bytes.
const MaxValue = 4096

// Errors of Set.
var (
	// ErrUnknown is a name that is not a switch.
	ErrUnknown = errors.New("switches: no such switch")
	// ErrValue is a value a switch does not take: too long, not UTF-8, or with a control character.
	ErrValue = errors.New("switches: the value is refused")
)

// Switch is a switch and its value ("" when it is not set).
type Switch struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Set is the switches that exist and the values set. Make one with New.
type Set struct {
	names  map[string]bool
	mu     sync.Mutex // makes the changes take turns
	values atomic.Pointer[map[string]string]
}

// New returns the switches of these names, none of them set.
func New(names []string) *Set {
	s := &Set{names: map[string]bool{}}
	for _, name := range names {
		s.names[name] = true
	}
	none := map[string]string{}
	s.values.Store(&none)
	return s
}

// Lookup is the value of a switch: "" when it is not set or is no switch. It is safe for concurrent use.
func (s *Set) Lookup(name string) string { return (*s.values.Load())[name] }

// Set gives a switch a value, trimmed; "" takes it off. A name that is not a switch is refused (ErrUnknown), and so is a
// value longer than MaxValue bytes, not UTF-8 or holding a control character (ErrValue); a refusal changes nothing.
func (s *Set) Set(name, value string) error {
	if !s.names[name] {
		return fmt.Errorf("%w: %q", ErrUnknown, name)
	}
	value = strings.TrimSpace(value)
	switch {
	case len(value) > MaxValue:
		return fmt.Errorf("%w: %s takes at most %d bytes, not %d", ErrValue, name, MaxValue, len(value))
	case !utf8.ValidString(value):
		return fmt.Errorf("%w: the value of %s is not UTF-8", ErrValue, name)
	case strings.IndexFunc(value, unicode.IsControl) >= 0:
		return fmt.Errorf("%w: the value of %s holds a control character", ErrValue, name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := *s.values.Load()
	next := make(map[string]string, len(now)+1)
	for k, v := range now {
		next[k] = v
	}
	if value == "" {
		delete(next, name)
	} else {
		next[name] = value
	}
	s.values.Store(&next)
	return nil
}

// List is every switch with its value, by name.
func (s *Set) List() []Switch {
	values := *s.values.Load()
	out := make([]Switch, 0, len(s.names))
	for name := range s.names {
		out = append(out, Switch{Name: name, Value: values[name]})
	}
	slices.SortFunc(out, func(a, b Switch) int { return strings.Compare(a.Name, b.Name) })
	return out
}
