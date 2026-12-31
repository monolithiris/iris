// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package launcher starts the user's own client executable against the server. It validates the executable, starts it
// suspended, loads the DLL into it, asks the DLL to put the network policy (and optional Win32 settings redirection and
// runtime-configured relay) in force, and lets the client run only when that succeeds. No bytes in the client's
// executable image are modified.
//
// Everything that touches Windows goes through the Process and System interfaces (process.go); windows.go is the
// implementation and unit tests of Launch use a fake.
package launcher

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"openwatch/internal/fileutil"
)

const minPreferredClientSize = 10 << 20 // 10 MiB

// Identity is what an executable must match: its size and its SHA-256 in lower-case hex.
type Identity struct {
	Size   int64
	SHA256 string
}

var (
	defaultIdentityMu sync.RWMutex
	defaultIdentity   Identity
)

// SetDefaultIdentity sets the default client executable identity configured at runtime.
func SetDefaultIdentity(id Identity) {
	defaultIdentityMu.Lock()
	defaultIdentity = id
	defaultIdentityMu.Unlock()
}

// DefaultIdentity returns the default client executable identity configured at runtime.
func DefaultIdentity() Identity {
	defaultIdentityMu.RLock()
	id := defaultIdentity
	defaultIdentityMu.RUnlock()
	return id
}

// WrongExecutableError says in what way a file is not the expected client executable.
type WrongExecutableError struct {
	Path   string
	Reason string
}

func (e *WrongExecutableError) Error() string {
	return fmt.Sprintf("%s is not the expected client executable: %s", e.Path, e.Reason)
}

func checkPE64(file *os.File) error {
	var dos [64]byte
	if _, err := file.ReadAt(dos[:], 0); err != nil {
		return errors.New("it is not a 64-bit PE executable")
	}
	if dos[0] != 'M' || dos[1] != 'Z' {
		return errors.New("it is not a 64-bit PE executable")
	}
	peOffset := int64(binary.LittleEndian.Uint32(dos[60:64]))
	if peOffset < 64 {
		return errors.New("it is not a 64-bit PE executable")
	}
	var hdr [26]byte // 4-byte PE\0\0 signature + 20-byte COFF header + 2-byte optional header magic
	if _, err := file.ReadAt(hdr[:], peOffset); err != nil {
		return errors.New("it is not a 64-bit PE executable")
	}
	if hdr[0] != 'P' || hdr[1] != 'E' || hdr[2] != 0 || hdr[3] != 0 {
		return errors.New("it is not a 64-bit PE executable")
	}
	if magic := binary.LittleEndian.Uint16(hdr[24:26]); magic != 0x20b {
		return errors.New("it is not a 64-bit PE executable")
	}
	return nil
}

func isPE64File(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	return checkPE64(file) == nil
}

// CheckExecutable validates that path is a regular 64-bit PE file and, when want specifies Size or SHA256,
// verifies exact size and SHA-256. It writes nothing.
func CheckExecutable(path string, want Identity) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return &WrongExecutableError{path, "it is not a file"}
	}
	if err := checkPE64(file); err != nil {
		return &WrongExecutableError{path, err.Error()}
	}
	if want.Size > 0 || want.SHA256 != "" {
		if want.Size > 0 && info.Size() != want.Size {
			return &WrongExecutableError{path, fmt.Sprintf("it is %d bytes, not %d", info.Size(), want.Size)}
		}
		if want.SHA256 != "" {
			hash := sha256.New()
			if _, err := io.Copy(hash, file); err != nil {
				return err
			}
			if got := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(got, want.SHA256) {
				return &WrongExecutableError{path, fmt.Sprintf("its SHA-256 is %s, not %s", got, want.SHA256)}
			}
		}
	}
	return nil
}

func excludedHelperName(lowerName string) bool {
	for _, word := range []string{"launcher", "browser", "error", "crash"} {
		if strings.Contains(lowerName, word) {
			return true
		}
	}
	return false
}

func findClientInDir(dir string, minSize, exactSize int64) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	var bestPath string
	var bestSize int64 = -1
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		lower := strings.ToLower(entry.Name())
		if !strings.HasSuffix(lower, ".exe") || excludedHelperName(lower) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		size := info.Size()
		if exactSize > 0 && size != exactSize {
			continue
		}
		if size < minSize {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		if !isPE64File(full) {
			continue
		}
		if exactSize > 0 {
			return full, true
		}
		if size > bestSize {
			bestSize = size
			bestPath = full
		}
	}
	return bestPath, bestPath != ""
}

// FindExecutable resolves the client executable from given or rememberedFile. A directory is searched under _retail_
// first and then the directory itself for a valid 64-bit PE client executable, skipping helper executables.
func FindExecutable(given, rememberedFile string) (string, error) {
	path := given
	if path == "" && rememberedFile != "" {
		if data, err := os.ReadFile(rememberedFile); err == nil {
			path = strings.TrimSpace(string(data))
		}
	}
	if path == "" {
		return "", errors.New("the client executable is not known yet: pass its path with --game")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return absolute, nil
	}
	dirs := []string{filepath.Join(absolute, "_retail_"), absolute}
	if wantSize := DefaultIdentity().Size; wantSize > 0 {
		for _, dir := range dirs {
			if found, ok := findClientInDir(dir, 0, wantSize); ok {
				return found, nil
			}
		}
	}
	for _, dir := range dirs {
		if found, ok := findClientInDir(dir, minPreferredClientSize+1, 0); ok {
			return found, nil
		}
	}
	for _, dir := range dirs {
		if found, ok := findClientInDir(dir, 0, 0); ok {
			return found, nil
		}
	}
	return "", fmt.Errorf("%s holds no client executable", absolute)
}

// Remember keeps the path of the client's executable in the file, for the next start. It is not the client's folder it
// writes to.
func Remember(file, path string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return fileutil.WriteAtomic(file, []byte(path+"\n"), 0o644)
}
