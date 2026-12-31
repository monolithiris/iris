// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"errors"
	"io"
)

// maxSecretLine is the longest line a password is read from; the password rule allows 1024 bytes.
const maxSecretLine = 1024

var errNoConsole = errors.New("there is no console to type the password into: run this in a console window, or give --password-stdin")

// readSecretLine reads one line, without its line ending, one byte at a time so that nothing past it is taken.
func readSecretLine(r io.Reader) ([]byte, error) {
	line := make([]byte, 0, 64)
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				break
			}
			if len(line) > maxSecretLine { // room for the password and a carriage return
				clear(line)
				return nil, errTooLong
			}
			line = append(line, b[0])
			continue
		}
		if err == io.EOF && len(line) > 0 {
			break
		}
		if err != nil {
			clear(line)
			return nil, err
		}
	}
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	if len(line) > maxSecretLine {
		clear(line)
		return nil, errTooLong
	}
	if len(line) == 0 {
		return nil, errors.New("no password was given")
	}
	return line, nil
}

var errTooLong = errors.New("the password is longer than 1024 bytes")

// readPassword reads a password: from standard input's first line when fromStdin, else typed at the console with its
// echo off. It is never taken from a command line or the environment. The caller clears it once it is used.
var readPassword = func(prompt string, fromStdin bool, stdin io.Reader, out io.Writer) ([]byte, error) {
	if fromStdin {
		return readSecretLine(stdin)
	}
	return readConsoleSecret(prompt, out)
}
