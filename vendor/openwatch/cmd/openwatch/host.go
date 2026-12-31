// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

const hostUsage = `usage: openwatch host --source-url URL [options]

Runs the server for IPv4 players on this PC or other PCs. Only the password
sign-in TCP 13726, lobby TCP 13724 and game UDP 13730 listen on --bind (default
0.0.0.0). Login and admin services remain on loopback. Joiners reuse the host
they dial; forward the same public and internal port numbers. --advertise is
ignored. --source-url names the source of this server and is shown to joining
players.
Ctrl+C stops the server. If it crashes it is started again, unless it fails three
times in a row within a minute of starting.

The game's data comes from where serve takes it: from the pack that --pack names and nothing else, or, without
--pack, from the server's own data pack (local/cache and local/collision).

options:
`
