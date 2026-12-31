// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package fileutil

import (
	"os"
	"time"
)

// SharedWait is how long ReadShared tries again while another process holds the file.
const SharedWait = time.Second

// ReadShared reads a file that another process may hold for a moment without letting it be read (on Windows, a scanner
// that opens each new file): while the file is in use it tries again, for at most SharedWait.
func ReadShared(path string) ([]byte, error) {
	deadline := time.Now().Add(SharedWait)
	for {
		data, err := os.ReadFile(path)
		if err == nil || !inUse(err) || time.Now().After(deadline) {
			return data, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}
