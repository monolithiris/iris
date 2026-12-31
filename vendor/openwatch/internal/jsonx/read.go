// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jsonx

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
)

// maxData is the most a data file may hold once unpacked: the largest of them is a few megabytes.
const maxData = 64 << 20

// ReadBytes reads a data file: the file itself, or when it is not there the same name with ".gz" added, unpacked. The
// shipped data are gzip files (their names end in .json.gz); a plain file beside them wins, so that a table made on this
// PC for a test can stand in. When neither is there the error is the plain file's, os.ErrNotExist.
func ReadBytes(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return raw, err
	}
	f, zerr := os.Open(path + ".gz")
	if zerr != nil {
		if errors.Is(zerr, os.ErrNotExist) {
			return nil, err
		}
		return nil, zerr
	}
	defer f.Close()
	r, zerr := gzip.NewReader(f)
	if zerr != nil {
		return nil, fmt.Errorf("%s.gz: %w", path, zerr)
	}
	defer r.Close()
	out, zerr := io.ReadAll(io.LimitReader(r, maxData+1))
	if zerr != nil {
		return nil, fmt.Errorf("%s.gz: %w", path, zerr)
	}
	if len(out) > maxData {
		return nil, fmt.Errorf("%s.gz: over %d bytes", path, maxData)
	}
	return out, nil
}
