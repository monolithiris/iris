// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

// A server that crashed after a good while comes back; one that exits cleanly does not. Catches: a crash leaving everyone out until
// someone restarts the host by hand.
func TestACrashedServerIsStartedAgain(t *testing.T) {
	waitWas, quickWas := restartWait, quickExit
	restartWait, quickExit = time.Millisecond, 0
	t.Cleanup(func() { restartWait, quickExit = waitWas, quickWas })
	codes := []int{2, 2, 2, 2, 0}
	runs := 0
	got := supervise(context.Background(), func(context.Context) int {
		runs++
		return codes[runs-1]
	}, io.Discard)
	if got != 0 || runs != len(codes) {
		t.Fatalf("exit %d after %d runs", got, runs)
	}
}

// A server that cannot start is not started for ever, and its operator is told. Catches: a taken port spinning unseen.
func TestAServerThatCannotStartIsGivenUpOn(t *testing.T) {
	waitWas := restartWait
	restartWait = time.Millisecond
	t.Cleanup(func() { restartWait = waitWas })
	runs := 0
	var said bytes.Buffer
	got := supervise(context.Background(), func(context.Context) int {
		runs++
		return 1
	}, &said)
	if got != 1 || runs != quickExits {
		t.Fatalf("exit %d after %d runs", got, runs)
	}
	if !strings.Contains(said.String(), "not starting it again") {
		t.Fatalf("said %q", said.String())
	}
}

// A stop is not a crash, whatever code it ends with.
func TestAStoppedHostStartsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	runs := 0
	got := supervise(ctx, func(context.Context) int {
		runs++
		cancel()
		return 1
	}, io.Discard)
	if got != 1 || runs != 1 {
		t.Fatalf("exit %d after %d runs", got, runs)
	}
}

// The server process stops when the host's end of its input closes. Catches: a killed host leaving a server that holds the ports.
func TestAServerStopsWhenItsInputCloses(t *testing.T) {
	read, write := io.Pipe()
	ctx := stopsWithInput(context.Background(), read)
	if ctx.Err() != nil {
		t.Fatal("stopped before its input closed")
	}
	write.Close()
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
}
