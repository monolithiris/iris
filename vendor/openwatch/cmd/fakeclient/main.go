// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command fakeclient is an offline smoke test of the lobby: it starts a lobby server with every handler on a free
// loopback port, signs a made-up account in, and plays the client's side against it: the handshake with the
// sign-in's keys, the protocol announcement, the login (or one replayed from an optional client log) and a few
// requests, strictly decoding every message the server sends back. The profiles go in a temporary folder.
//
//	go run ./cmd/fakeclient [--data-dir data] [--log client.log] [--account Tester]
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"openwatch/internal/catalog"
	"openwatch/internal/fakeclient"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/paths"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	fs := flag.NewFlagSet("fakeclient", flag.ContinueOnError)
	log := fs.String("log", "", "optional independently captured client log to replay the announcement and login of")
	account := fs.String("account", "Tester", "the made-up account to sign in")
	dataDir := fs.String("data-dir", "", "the data folder (default: the one above the working directory)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := smoke(*dataDir, *account, *log); err != nil {
		fmt.Fprintln(os.Stderr, "fakeclient:", err)
		return 1
	}
	return 0
}

func smoke(data, account, log string) error {
	if data == "" {
		var err error
		if data, err = paths.FindData(); err != nil {
			return err
		}
	}
	dir, err := os.MkdirTemp("", "fakeclient")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	maps, err := catalog.LoadGameMaps(data, nil) // the lobby alone: the Practice Range is its one map
	if err != nil {
		return err
	}
	rules, err := matchmaker.LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		return err
	}
	l, err := lobbytest.Start(lobbytest.Options{DataDir: data, Dir: dir, Register: func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), maps, rules, matchmaker.Settings{})
		s.Matchmaker = mm
		handlers.Register(s, mm)
	}})
	if err != nil {
		return err
	}
	defer l.Close()
	signIn, err := l.SignIn(account)
	if err != nil {
		return err
	}
	schemas, err := fakeclient.LoadSchemas(data)
	if err != nil {
		return err
	}
	summary, err := fakeclient.Run(fakeclient.Options{Addr: l.Addr, SignIn: signIn, Log: log, Schemas: schemas}, os.Stdout)
	if err != nil {
		return err
	}
	if summary.Bad() || !summary.LoggedIn {
		return fmt.Errorf("login reached %v, %d login and %d reply messages failed to decode", summary.LoggedIn, summary.LoginBad, summary.ReplyBad)
	}
	return nil
}
