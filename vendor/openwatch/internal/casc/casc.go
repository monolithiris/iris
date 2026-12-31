// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package casc provides read-only access to the local CASC storage of the user's own game installation:
// reading map collision, navigation, model rigs, and graph assets from local archives without modifying any file on disk.
//
// Reading:
// - the local index data\casc\data\XX*.idx of bucket XX (the 9 first bytes of the encoding key xored together,
// folded to 4 bits; the newest version of each bucket wins), whose 18-byte entries are {9 bytes
// of the key, 5 bytes big endian archive << 30 | offset, u32 size};
// - the archive data.NNN at that offset: a 30-byte header {the key reversed, u32 size, ...} and the file in BLTE
// form: 'BLTE', u32 header size, then blocks that are stored ('N') or zlib ('Z').
//
// The content key is the MD5 of the file, which checks what was read.
package casc

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	indexVersion       = 7
	entrySize          = 18 // bytes per index entry
	keySize            = 9  // bytes of the encoding key the index keeps
	archiveEntryHeader = 30
	maxBLTEPlain       = 512 << 20
)

// ErrCasc is the error of a storage that cannot give a file.
var ErrCasc = errors.New("casc")

// ErrNotLocal means the install's indexes contain no locally readable copy of a file.
var ErrNotLocal = errors.New("file is not local")

func failf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrCasc, fmt.Sprintf(format, args...))
}

// GameRoot is the install folder holding local data/casc/data next to the client executable.
func GameRoot(executable string) (string, error) {
	dir := filepath.Dir(executable)
	for {
		if info, err := os.Stat(filepath.Join(dir, "data", "casc", "data")); err == nil && info.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", failf("no game data next to %s", executable)
		}
		dir = parent
	}
}

// InGameFolder is the game's folder that dir lies in, "" when it lies outside it. The game's folder is the install
// the game's executable sits in when the install's data is there, and else the folder of the executable. Nothing in
// the game's folder may be written to.
func InGameFolder(game, dir string) string {
	folder := filepath.Dir(game)
	if install, err := GameRoot(game); err == nil {
		folder = install
	}
	if withinFolder(folder, dir) {
		return folder
	}
	return ""
}

func withinFolder(dir, path string) bool {
	dir, err1 := filepath.Abs(dir)
	path, err2 := filepath.Abs(path)
	if err1 != nil || err2 != nil {
		return true
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func bucket(key []byte) int {
	value := byte(0)
	for _, b := range key[:keySize] {
		value ^= b
	}
	return int(value&0xF) ^ int(value>>4)
}

// BLTE is the content of a BLTE-encoded file.
func BLTE(data []byte) ([]byte, error) {
	return decodeBLTE(data, nil)
}

func decodeBLTE(data []byte, keys map[uint64][]byte) ([]byte, error) {
	if len(data) < 8 || string(data[:4]) != "BLTE" {
		return nil, failf("not a BLTE file")
	}
	header := binary.BigEndian.Uint32(data[4:])
	var sizes []int
	var plainSizes []int
	position := 8
	if header == 0 {
		sizes = []int{len(data) - 8}
	} else {
		if len(data) < 12 {
			return nil, failf("blte header runs past the file")
		}
		count := int(data[9])<<16 | int(data[10])<<8 | int(data[11])
		if data[8] != 0x0F || count == 0 || int(header) != 12+24*count || int(header) > len(data) {
			return nil, failf("invalid BLTE block table")
		}
		for n := 0; n < count; n++ {
			at := 12 + 24*n
			if at+4 > len(data) {
				return nil, failf("blte block table runs past the file")
			}
			sizes = append(sizes, int(binary.BigEndian.Uint32(data[at:])))
			plainSizes = append(plainSizes, int(binary.BigEndian.Uint32(data[at+4:])))
		}
		position = int(header)
	}
	var out bytes.Buffer
	for index, size := range sizes {
		if size < 1 || position > len(data)-size {
			return nil, failf("blte block runs past the file")
		}
		end := position + size
		block := data[position:end]
		position += size
		if header != 0 {
			sum := md5.Sum(block)
			if !bytes.Equal(sum[:], data[12+24*index+8:12+24*index+24]) {
				return nil, failf("blte block %d checksum mismatch", index)
			}
		}
		if len(block) > 0 && block[0] == 'E' {
			var err error
			block, err = decryptBlock(block, index, keys)
			if err != nil {
				return nil, err
			}
		}
		if len(block) == 0 {
			return nil, failf("empty BLTE block")
		}
		before := out.Len()
		switch block[0] {
		case 'N':
			if len(block)-1 > maxBLTEPlain-out.Len() {
				return nil, failf("blte content exceeds %d bytes", maxBLTEPlain)
			}
			out.Write(block[1:])
		case 'Z':
			r, err := zlib.NewReader(bytes.NewReader(block[1:]))
			if err != nil {
				return nil, failf("blte block: %v", err)
			}
			_, err = io.Copy(&out, io.LimitReader(r, int64(maxBLTEPlain-out.Len()+1)))
			if closed := r.Close(); err == nil {
				err = closed
			}
			if err != nil {
				return nil, failf("blte block: %v", err)
			}
			if out.Len() > maxBLTEPlain {
				return nil, failf("blte content exceeds %d bytes", maxBLTEPlain)
			}
		case 'F': // a whole BLTE file inside the block
			inner, err := decodeBLTE(block[1:], keys)
			if err != nil {
				return nil, err
			}
			if len(inner) > maxBLTEPlain-out.Len() {
				return nil, failf("blte content exceeds %d bytes", maxBLTEPlain)
			}
			out.Write(inner)
		default:
			return nil, failf("blte block of mode %q", block[:1])
		}
		if header != 0 && out.Len()-before != plainSizes[index] {
			return nil, failf("blte block %d decoded size %d, want %d", index, out.Len()-before, plainSizes[index])
		}
	}
	if position != len(data) {
		return nil, failf("blte file has %d trailing bytes", len(data)-position)
	}
	return out.Bytes(), nil
}

// Storage is the local storage of one game install.
type Storage struct {
	keys               map[uint64][]byte
	root, data, config string
}

// Open opens the storage under an install folder.
func Open(root string) (*Storage, error) {
	data := filepath.Join(root, "data", "casc", "data")
	if info, err := os.Stat(data); err != nil || !info.IsDir() {
		return nil, failf("no %s", data)
	}
	return &Storage{root: root, data: data, config: filepath.Join(root, "data", "casc", "config")}, nil
}

// index is the newest index file of a bucket.
func (s *Storage) index(number int) (string, error) {
	files, _ := filepath.Glob(filepath.Join(s.data, fmt.Sprintf("%02x*.idx", number)))
	if len(files) == 0 {
		return "", failf("no index %02x in %s", number, s.data)
	}
	best, bestVersion := "", int64(-1)
	for _, f := range files {
		stem := strings.TrimSuffix(filepath.Base(f), ".idx")
		version, err := strconv.ParseInt(stem[2:], 16, 64)
		if err != nil {
			continue
		}
		if version > bestVersion {
			best, bestVersion = f, version
		}
	}
	if best == "" {
		return "", failf("no index %02x in %s", number, s.data)
	}
	return best, nil
}

// Locate is the archive number, offset and size of the file with this encoding key.
func (s *Storage) Locate(ekey []byte) (archive, offset, size int, err error) {
	if len(ekey) < keySize {
		return 0, 0, 0, failf("an encoding key of %d bytes, shorter than the index's %d", len(ekey), keySize)
	}
	number := bucket(ekey)
	path, err := s.index(number)
	if err != nil {
		return 0, 0, 0, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, 0, err
	}
	if len(raw) < 40 {
		return 0, 0, 0, failf("index %02x is damaged", number)
	}
	version, bucketNo := binary.LittleEndian.Uint16(raw[8:]), int(raw[10])
	// version, bucket, extra bytes, size bytes, offset bytes, key bytes
	if int(version) != indexVersion || bucketNo != number || raw[11] != 0 || raw[12] != 4 || raw[13] != 5 || raw[14] != keySize {
		return 0, 0, 0, failf("unknown index layout")
	}
	entries := int(binary.LittleEndian.Uint32(raw[32:]))
	wanted := ekey[:keySize]
	for position := 40; position < 40+entries-entries%entrySize; position += entrySize {
		if position+entrySize > len(raw) {
			break
		}
		if !bytes.Equal(raw[position:position+keySize], wanted) {
			continue
		}
		high := int(raw[position+9])
		low := binary.BigEndian.Uint32(raw[position+10:])
		archive = high<<2 | int(low>>30)
		offset = int(low & 0x3FFFFFFF)
		size = int(binary.LittleEndian.Uint32(raw[position+14:]))
		info, err := os.Stat(filepath.Join(s.data, fmt.Sprintf("data.%03d", archive)))
		if err == nil && info.Mode().IsRegular() && int64(offset) < info.Size() {
			return archive, offset, size, nil
		}
	}
	return 0, 0, 0, fmt.Errorf("%w: key %x: %w", ErrCasc, ekey, ErrNotLocal)
}

// Read is the file with this encoding key; with a content key the MD5 of what was read is checked.
func (s *Storage) Read(ekey, ckey []byte) ([]byte, error) {
	archive, offset, size, err := s.Locate(ekey)
	if err != nil {
		return nil, err
	}
	return s.readLocated(place{archive, offset, size}, ekey, ckey)
}

func (s *Storage) readLocated(p place, ekey, ckey []byte) ([]byte, error) {
	file, err := os.Open(filepath.Join(s.data, fmt.Sprintf("data.%03d", p.archive)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %w", ErrCasc, ErrNotLocal)
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if p.offset < 0 || p.size < archiveEntryHeader || int64(p.offset) > info.Size()-int64(p.size) {
		return nil, failf("archive entry at %d with size %d exceeds its file", p.offset, p.size)
	}
	record := make([]byte, p.size)
	if _, err := file.ReadAt(record, int64(p.offset)); err != nil {
		return nil, err
	}
	if int(binary.LittleEndian.Uint32(record[16:])) != p.size {
		return nil, failf("archive entry of %x is damaged", ekey)
	}
	content, err := decodeBLTE(record[30:], s.keys)
	if err != nil {
		return nil, err
	}
	if ckey != nil {
		if sum := md5.Sum(content); !bytes.Equal(sum[:], ckey) {
			return nil, failf("%x does not match its content key", ekey)
		}
	}
	return content, nil
}
