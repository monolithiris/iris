// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

// Command openwatch is the OpenWatch server and the launcher of the user's own game.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"openwatch/internal/version"
)

const usage = `usage: openwatch <command> [options]

commands:
  play      start the server and the game on this PC
  serve     start the server only, on 127.0.0.1
  host      start an IPv4 server for players on other PCs
  join      sign in to a server with a password and start the game against it
  admin     the local admin surface of a running server
  friend-bot  sign in a test client for Friends, Join Game and Spectate
  account   manage the accounts of this PC's server
  addons    list the optional add-ons and switch them on or off, with or without a running server
  client    prepare or check the local client profile from your game install
  data      make the data pack the server reads from your game's install, or say what one holds
  policy    make the clean-install policy of a game install, or check an install against one
  license   print license, copyright, and non-affiliation notice
  version   print the commit and license summary
`

const cliLicenseNotice = `OpenWatch - Copyright (C) 2026 OpenWatch Team (TripleFault, Logo2K, glorp, LeSqueed, Arend, Boi, Bogu, coolekuh, ecksdee, Xref, JessicaBoom, Snappy, WorldMapperusV, and contributors)
License: OpenWatch Snapshot License, Version 1.0 (LicenseRef-OpenWatch-Snapshot-1.0),
  source-available (non-commercial), except where third-party components are marked.
See LICENSE, NOTICE, and LICENSES/ for complete terms and third-party notices.
Warranty: Provided AS IS, WITHOUT WARRANTY OF ANY KIND (see LICENSE Section 9).
Hosting: Set --source-url to the Corresponding Source of this build (required
  for all public servers under LICENSE Section 2). No monetization or paywalls
  (LICENSE Section 3).
Non-affiliation: Independent compatibility project; NOT affiliated with or
  endorsed by Blizzard Entertainment, Inc.
  All original Overwatch logos, artwork, and trademarks belong to Blizzard
  Entertainment, Inc. The OpenWatch mark is our own community project mark.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "__docker-entry":
		return runDockerEntry(args[1:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, "openwatch", version.Full())
		fmt.Fprintln(stdout, "Copyright (C) 2026 OpenWatch Team | OpenWatch Snapshot License v1.0 (LicenseRef-OpenWatch-Snapshot-1.0; NO WARRANTY)")
		return 0
	case "license", "--license":
		fmt.Fprint(stdout, cliLicenseNotice)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "play":
		return runPlay(args[1:], stdout, stderr)
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serve(ctx, args[1:], stdout, stderr)
	case "host":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runServer(ctx, args[1:], stdout, stderr, true)
	case "join":
		return runJoin(args[1:], os.Stdin, stdout, stderr)
	case "friend-bot":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runFriendBot(ctx, args[1:], os.Stdin, stdout, stderr)
	case "admin":
		return runAdmin(args[1:], os.Stdin, stdout, stderr)
	case "addons":
		return runAddons(args[1:], stdout, stderr)
	case "client":
		return runClient(args[1:], stdout, stderr)
	case "data":
		return runData(args[1:], stdout, stderr)
	case "policy":
		return runPolicy(args[1:], stdout, stderr)
	case "account":
		return runAccount(args[1:], os.Stdin, stdout, stderr)
	}
	fmt.Fprintf(stderr, "openwatch: unknown command %q\n\n%s", args[0], usage)
	return 2
}
