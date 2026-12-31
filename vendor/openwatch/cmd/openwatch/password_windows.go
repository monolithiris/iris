// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows

package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

var setConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

const enableEchoInput = 0x4

// readConsoleSecret reads one line typed at the console with its echo off, so that a password is never shown. It
// refuses when standard input is not a console. The echo comes back however the read ends, a Ctrl+C included, as the
// console's mode outlives this program.
func readConsoleSecret(prompt string, out io.Writer) ([]byte, error) {
	h := syscall.Handle(os.Stdin.Fd())
	var mode uint32
	if err := syscall.GetConsoleMode(h, &mode); err != nil {
		return nil, errNoConsole
	}
	if r, _, err := setConsoleMode.Call(uintptr(h), uintptr(mode&^enableEchoInput)); r == 0 {
		return nil, fmt.Errorf("the console's echo could not be turned off: %w", err)
	}
	restore := func() { setConsoleMode.Call(uintptr(h), uintptr(mode)) }
	defer restore()
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	defer signal.Stop(interrupted)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-interrupted:
			restore()
			fmt.Fprintln(out)
			os.Exit(130)
		case <-done:
		}
	}()
	fmt.Fprint(out, prompt)
	line, err := readSecretLine(os.Stdin)
	fmt.Fprintln(out)
	return line, err
}
