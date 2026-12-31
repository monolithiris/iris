// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package main

import "io"

// readConsoleSecret has no console without echo here.
func readConsoleSecret(string, io.Writer) ([]byte, error) { return nil, errNoConsole }
