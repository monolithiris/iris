// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows"
)

// launcherGameArgs uses Windows quoting without running a shell.
func launcherGameArgs(raw string) ([]string, error) {
	var command strings.Builder
	command.WriteString("client.exe ")
	quoted, backslashes := false, 0
	for _, r := range raw {
		if r == '"' && backslashes%2 == 0 {
			quoted = !quoted
		}
		if (r == '\r' || r == '\n') && !quoted {
			r = ' '
		}
		command.WriteRune(r)
		if r == '\\' {
			backslashes++
		} else {
			backslashes = 0
		}
	}
	if quoted {
		return nil, errors.New("close the double quote in launch arguments")
	}
	parsed, err := windows.DecomposeCommandLine(command.String())
	if err != nil {
		return nil, err
	}
	rest := parsed[1:]
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") && strings.HasSuffix(strings.ToLower(rest[0]), ".exe") {
		rest = rest[1:]
	}
	var args []string
	for _, arg := range rest {
		name, _, _ := strings.Cut(arg, "=")
		if strings.EqualFold(name, "--tank_Locale") {
			// The game's text language is explicit, so omit the automatic one.
			args = append(args, "--locale=none")
			break
		}
	}
	for _, arg := range rest {
		args = append(args, "--game-arg="+arg)
	}
	return args, nil
}
