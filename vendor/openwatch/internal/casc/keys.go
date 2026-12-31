// SPDX-FileCopyrightText: Copyright (c) 2020 overtools
// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: MIT AND LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

var errKeyUnavailable = errors.New("asset key is unavailable")

// heldKeys tracks key names declared in the local installation's own .build.info keyring.
var heldKeys struct {
	sync.Mutex
	names map[uint64]bool
}

func holdKeys(keys map[uint64][]byte) {
	heldKeys.Lock()
	defer heldKeys.Unlock()
	if heldKeys.names == nil {
		heldKeys.names = map[uint64]bool{}
	}
	for id := range keys {
		heldKeys.names[id] = true
	}
}

// ResourceKeyHeld reports whether the opened local installation's keyring declares name; name 0 always passes.
// known is false while no installation has been opened in this process.
func ResourceKeyHeld(name uint64) (held, known bool) {
	if name == 0 {
		return true, true
	}
	heldKeys.Lock()
	defer heldKeys.Unlock()
	if heldKeys.names == nil {
		return false, false
	}
	return heldKeys.names[name], true
}

// installKeys reads the local installation's own keyring config referenced by its active .build.info row.
// No keys are shipped, logged, or persisted.
func installKeys(s *Storage, info *buildInfo) (map[uint64][]byte, error) {
	name := info.column("Keyring")
	if name == "" {
		return nil, nil
	}
	raw, err := s.readConfig(name)
	if err != nil {
		return nil, fmt.Errorf("the install's keyring: %w", err)
	}
	keys := map[uint64][]byte{}
	for field, values := range parseConfig(raw) {
		rest, ok := strings.CutPrefix(field, "key-")
		if !ok || len(values) == 0 {
			continue
		}
		id, err := strconv.ParseUint(rest, 16, 64)
		if err != nil {
			continue
		}
		key, err := hex.DecodeString(values[0])
		if err != nil || len(key) != 16 {
			continue
		}
		keys[id] = key
	}
	return keys, nil
}

func decryptBlock(raw []byte, index int, keys map[uint64][]byte) ([]byte, error) {
	// E, u8 key name size (8), key name u64, u8 IV size (4), IV[4], S, ciphertext.
	if len(raw) < 16 || raw[0] != 'E' || raw[1] != 8 || raw[10] != 4 || raw[15] != 'S' {
		return nil, failf("invalid encrypted BLTE block %d", index)
	}
	id := uint64(0)
	for i := 7; i >= 0; i-- {
		id = id<<8 | uint64(raw[2+i])
	}
	key := keys[id]
	if len(key) == 0 {
		return nil, fmt.Errorf("%w: encrypted BLTE block %d: %w", ErrCasc, index, errKeyUnavailable)
	}
	var nonce [8]byte
	copy(nonce[:], raw[11:15])
	for i := range 4 {
		nonce[i] ^= byte(uint32(index) >> (8 * i))
	}
	return salsa20(raw[16:], key, nonce)
}
