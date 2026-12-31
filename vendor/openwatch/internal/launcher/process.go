// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import "time"

// Process is a game that has been started suspended: not one instruction of its own has run, so the DLL can be loaded
// and its policy initialized before anything in the client executes.
type Process interface {
	PID() int
	// Alloc makes read-write memory in the game and returns its address (used for the DLL path and OWSB request block).
	Alloc(n int) (uint64, error)
	// ReadMemory reads n bytes from allocated memory in the game (used to read back the OWSB answer).
	ReadMemory(address uint64, n int) ([]byte, error)
	// WriteMemory writes data to allocated read-write memory in the game (used for the DLL path and OWSB request block).
	WriteMemory(address uint64, data []byte) error
	// LoadLibrary loads the DLL into the game and returns the DLL's base address there.
	LoadLibrary(path string, timeout time.Duration) (uint64, error)
	// Call runs the function at entry in a new thread of the game, with the argument, and returns the thread's exit code.
	Call(entry, argument uint64, timeout time.Duration) (uint32, error)
	// Resume lets the game run.
	Resume() error
	// Kill ends the game.
	Kill() error
	// Wait waits for the game to end and returns its exit code; exited is false when the time ran out first. A negative
	// timeout waits as long as it takes.
	Wait(timeout time.Duration) (code uint32, exited bool, err error)
	// Close releases the launcher's handles to the game; the game goes on.
	Close() error
}

// jobReporter is what a Process may also be: one that knows whether the game ends with the launcher. JobError is nil when
// it does, and otherwise says why not.
type jobReporter interface{ JobError() error }

// System starts games.
type System interface {
	// Start starts the program suspended, with the arguments after its name, in the folder dir.
	Start(path string, args []string, dir string) (Process, error)
}
