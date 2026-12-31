// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
)

// What the admin acts share: how they read their arguments, and what follows a change that every client is shown.

// forAccount is an act on the account that the argument name gives, spelled as the request has it.
func forAccount(act func(name string, args map[string]string) (any, error)) admin.Act {
	return func(args map[string]string) (any, error) {
		account, invalid := argName(args)
		if invalid != nil {
			return nil, invalid
		}
		return act(account, args)
	}
}

// word is an argument that is one of a few fixed words.
func word(text string) string { return strings.ToLower(strings.TrimSpace(text)) }

// fieldsArg reads the argument fields: names from allowed with commas between them, or all. The result has true for each name.
func fieldsArg(text string, allowed []string) (map[string]bool, error) {
	want := map[string]bool{}
	for part := range strings.SplitSeq(text, ",") {
		switch name := word(part); {
		case name == "":
		case name == "all":
			for _, f := range allowed {
				want[f] = true
			}
		case slices.Contains(allowed, name):
			want[name] = true
		case len(allowed) == 0:
			return nil, fmt.Errorf("fields has %q; the only word it takes here is all", part)
		default:
			return nil, fmt.Errorf("fields has %q; it takes %s, or all", part, strings.Join(allowed, ", "))
		}
	}
	return want, nil
}

// numberArg reads a whole number from low to high; what names it in the error.
func numberArg(what, text string, low, high int) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("%s is %q, not a whole number from %d to %d", what, text, low, high)
	}
	return n, nil
}

// limitArg reads how many lines or entries an act answers with.
func limitArg(text string) (int, error) {
	if strings.TrimSpace(text) == "" {
		return 100, nil
	}
	return numberArg("limit", text, 1, 1000)
}

// notKept is the error of a change that holds until the server ends but could not be written for the next start. Clients and
// docs/DESIGN.md know its first words, which the matchmaker writes too.
func notKept(err error) error { return fmt.Errorf("set, but not kept for the next start: %w", err) }

// pushToAll sends every logged-in client its state again after a change that holds for everybody, and says how many got it. The
// caller holds the lobby's state lock.
func (srv *Server) pushToAll() int {
	pushed := 0
	for _, session := range srv.lobby.Sessions() {
		if session.LoggedIn() {
			session.PushState(nil)
			pushed++
		}
	}
	return pushed
}

// connectedNames are the names of the connected accounts, by account number.
func (srv *Server) connectedNames() map[uint64]string {
	names := map[uint64]string{}
	for _, session := range srv.lobby.Sessions() {
		if account := session.Account(); account != nil {
			names[account.ID] = account.Name
		}
	}
	return names
}

// checkKnown refuses a name that no password record and no profile has. Accounts.Get would make an account of a typing error.
func (srv *Server) checkKnown(name string) error {
	if srv.security != nil && srv.security.passwords != nil && len(srv.security.passwords.Spellings(name)) > 0 {
		return nil
	}
	account, err := srv.lobby.Accounts.ByID(accounts.ID(name))
	if err != nil {
		return err
	}
	if account == nil || !accounts.SameName(account.Name, name) {
		return fmt.Errorf("no account is called %q: openwatch admin accounts lists them", name)
	}
	return nil
}

// locked runs a step under the lobby's state lock, which is not reentrant.
func (srv *Server) locked(step func() error) error {
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	return step()
}

// keepAndPush writes the operator's choices and sends every client its state again, also when the write fails, because the
// change holds then too. The caller holds the lobby's state lock.
func (srv *Server) keepAndPush() (pushed int, err error) {
	err = srv.kept.save()
	pushed = srv.pushToAll()
	if err != nil {
		err = notKept(err)
	}
	return pushed, err
}
