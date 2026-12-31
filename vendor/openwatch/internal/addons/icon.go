// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxIconBytes = 256 << 10
	maxIconSide  = 512
)

// icon is the manifest's icon as a cleaned slash path, or why it is not used. Neither makes the add-on unusable.
func (a *addon) icon() (icon, why string) {
	if a.Icon == "" {
		return "", ""
	}
	if err := checkIcon(a.dir, a.Icon); err != nil {
		return "", err.Error()
	}
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(a.Icon))), ""
}

func checkIcon(folder, rel string) error {
	if !filepath.IsLocal(rel) {
		return errors.New("its path is not inside the add-on's folder")
	}
	if !strings.EqualFold(filepath.Ext(rel), ".png") {
		return errors.New("it is not a .png file")
	}
	file, err := fileIn(folder, rel)
	if err != nil {
		return err
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return err
	} else if info.Size() > maxIconBytes {
		return fmt.Errorf("it has %d bytes, more than %d", info.Size(), maxIconBytes)
	}
	// The signature, then the first chunk: u32 length, "IHDR", u32 width, u32 height, big endian.
	var head [24]byte
	if n, _ := io.ReadFull(f, head[:]); n < 8 || !bytes.Equal(head[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return errors.New("it is not a PNG picture")
	} else if n < len(head) || string(head[12:16]) != "IHDR" {
		return errors.New("its PNG header is damaged")
	}
	width, height := binary.BigEndian.Uint32(head[16:]), binary.BigEndian.Uint32(head[20:])
	if width != height || width < 1 || width > maxIconSide {
		return fmt.Errorf("it is %d x %d pixels, not square with 1 to %d", width, height, maxIconSide)
	}
	return nil
}
