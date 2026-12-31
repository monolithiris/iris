// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package jsonx has the one thing encoding/json does not: reading a JSON object with its keys in file order.
// Some data files hold entries whose order matters ("the first one wins" rules depend on it).
package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Member is one key of an Object with its raw value.
type Member struct {
	Key   string
	Value json.RawMessage
}

// Object is a JSON object whose members stay in the order they were written.
type Object []Member

// UnmarshalJSON reads an object, or null (an empty Object).
func (o *Object) UnmarshalJSON(data []byte) error {
	*o = nil
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return errors.New("jsonx: not an object")
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		name, ok := key.(string)
		if !ok {
			return fmt.Errorf("jsonx: bad key %v", key)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return err
		}
		*o = append(*o, Member{Key: name, Value: value})
	}
	_, err := dec.Token() // the closing brace
	return err
}

// Get returns the value of a key.
func (o Object) Get(key string) (json.RawMessage, bool) {
	for _, m := range o {
		if m.Key == key {
			return m.Value, true
		}
	}
	return nil, false
}

// ReadFile reads a JSON file into v. A missing file leaves v alone and returns false, as the data files
// are optional.
func ReadFile(path string, v any) (bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	return true, nil
}
