// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package launcher

import (
	"errors"
	"io"
)

type nopJobCloser struct{}

func (nopJobCloser) Close() error { return nil }

type unsupported struct{}

// NewSystem is the launcher's view of the system it runs on: only Windows can start the game.
func NewSystem() System { return unsupported{} }

// UserLocale is the user's language as a game code: not known here.
func UserLocale() string { return "" }

// EndWithThisProcessHandle ties a helper process to this one: not here, where the launcher does not run.
func EndWithThisProcessHandle(int) (io.Closer, error) { return nopJobCloser{}, nil }

// EndWithThisProcess ties a process to this one: not here, where the launcher does not run.
func EndWithThisProcess(int) error { return nil }

func (unsupported) Start(string, []string, string) (Process, error) {
	return nil, errors.New("the launcher needs Windows")
}
