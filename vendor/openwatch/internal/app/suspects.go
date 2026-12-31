// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"os"
	"time"

	"openwatch/internal/admin"
	"openwatch/internal/game/aimstat"
	"openwatch/internal/logx"
)

// openAimBook opens the players' summed aim statistics (aimstat.Book). A file that cannot be read is put aside and a new book begun.
func openAimBook(path string, log logx.Logger) *aimstat.Book {
	book, err := aimstat.OpenBook(path, time.Now())
	if err != nil {
		log.Warnf("[anti-cheat] the aim book starts empty, the old one is kept as %s.bad: %v", path, err)
		if err := os.Rename(path, path+".bad"); err != nil {
			log.Warnf("[anti-cheat] %v", err)
		}
	}
	return book
}

// reportAim adds an ended match to the book and names each new suspect in the log and to the admins in the lobby. It bans nobody.
func (srv *Server) reportAim(match string, all []aimstat.Summary) {
	go func() { // off the match's goroutine: the book is written to disk
		found, err := srv.aim.Add(match, all, time.Now())
		if err != nil {
			srv.log.Warnf("[anti-cheat] the aim book: %v", err)
		}
		for _, s := range found {
			if srv.security.passwords.Banned(s.Name) {
				continue
			}
			srv.log.Warnf("[anti-cheat] %s (match %s; openwatch admin suspects)", s, match)
			srv.lobby.LockState()
			for _, sess := range srv.lobby.Sessions() {
				if acc := sess.Account(); acc != nil && srv.security.passwords.Admin(acc.Name) {
					srv.lobby.Notice(acc.ID, "Anti-cheat: "+s.String())
				}
			}
			srv.lobby.UnlockState()
		}
	}()
}

type suspectRow struct {
	aimstat.Suspect
	Banned  bool `json:"banned"`
	InLobby bool `json:"in_lobby"`
}

func (srv *Server) registerSuspectActs(a *admin.Server) {
	a.Handle("suspects", func(map[string]string) (any, error) {
		rows := []suspectRow{}
		for _, s := range srv.aim.Suspects() {
			rows = append(rows, suspectRow{s, srv.security.passwords.Banned(s.Name), srv.lobby.InLobby(s.Name)})
		}
		return map[string]any{"suspects": rows}, nil
	})
}
