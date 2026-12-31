// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

// A crash of one process takes every match and the lobby with it, and a fatal error of the Go runtime (out of memory, a data race on a
// map) cannot be recovered from inside. So `openwatch host` only watches: the server is a second process of the same program, and a
// new one comes up when it dies. Accounts are on disk; matches and sessions are gone, and players log in again.

var (
	// restartWait is how long a dead server's ports and players get before the next start.
	restartWait = 2 * time.Second
	// quickExit is how soon after its start a server's exit says it cannot start (a taken port, a bad install), not that it crashed.
	quickExit = time.Minute
)

// quickExits is how many quick exits in a row end the watching: the host's operator has to look.
const quickExits = 3

// serverStopWait is how long a server told to stop may take before it is killed: longer than its own wait for its matches (stopGrace).
const serverStopWait = 30 * time.Second

// supervise runs the server over and over until it exits cleanly, ctx ends, or it keeps failing right after its start, and returns
// the last exit code.
func supervise(ctx context.Context, run func(context.Context) int, stderr io.Writer) int {
	quick := 0
	for {
		began := time.Now()
		code := run(ctx)
		if code == 0 || ctx.Err() != nil {
			return code
		}
		ran := time.Since(began).Round(time.Second)
		if ran < quickExit {
			quick++
		} else {
			quick = 0
		}
		if quick >= quickExits {
			fmt.Fprintf(stderr, "openwatch host: the server exited with code %d after %s, %d times in a row; not starting it again, see logs/\n", code, ran, quick)
			return code
		}
		fmt.Fprintf(stderr, "openwatch host: the server exited with code %d after %s; starting it again, see logs/\n", code, ran)
		select {
		case <-time.After(restartWait):
		case <-ctx.Done():
			return code
		}
	}
}

// runServerProcess runs one server process with the host's arguments and returns its exit code. The process stops when its standard
// input closes (stopsWithInput): at ctx's end, and also when this process is killed, so a kill of the host never leaves a server behind.
func runServerProcess(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "openwatch host: %v\n", err)
		return 1
	}
	cmd := exec.CommandContext(ctx, self, append([]string{"host", "--supervised"}, args...)...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		fmt.Fprintf(stderr, "openwatch host: %v\n", err)
		return 1
	}
	cmd.Cancel, cmd.WaitDelay = input.Close, serverStopWait
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "openwatch host: %v\n", err)
		return 1
	}
	_ = cmd.Wait() // the exit code says it all, and ctx's end makes an error of a clean stop
	return cmd.ProcessState.ExitCode()
}

// stopsWithInput is ctx, ended also when input closes.
func stopsWithInput(ctx context.Context, input io.Reader) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		_, _ = io.Copy(io.Discard, input)
		cancel()
	}()
	return ctx
}
