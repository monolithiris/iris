// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package codecs holds the frame payload layouts for statescript state classes, from
// data/statescript_codecs_174.json.
//
// Per state class (STU hash): whether it is an StEC class (X then StAc, else A), whether it uses a bare placeholder
// state, its codec name, and the layout of its payload (property block fields followed by state reader fields).
// A layout is a list of ops, read in order, all bits LSB first:
// - bits n, f32, w_u16, var_b, signed_var, entity_id, value (a tagged value), link (the shared linked-state field);
// - if c then else: c is H, !H, full, H&full, a field read before (non-zero), !field or valid:field (a valid entity);
// - repeat count body: count is a field read before or a number; the items are lists of fields.
//
// H = an owner frame, full = a full frame (a delta reads with full = 0).
package codecs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// File is the table's name in the data folder.
const File = "statescript_codecs_174.json"

// Op is one step of a layout.
type Op struct {
	Op    string          `json:"op"`
	F     string          `json:"f"`
	N     int             `json:"n"`
	C     string          `json:"c"`
	Then  []Op            `json:"then"`
	Else  []Op            `json:"else"`
	Body  []Op            `json:"body"`
	Count json.RawMessage `json:"count"`
}

// Codec is one state class's reader.
type Codec struct {
	Hash      string // the node class's STU hash, 8 hex digits
	Name      string // the class name the graph data uses
	Codec     string // the payload's name (the same name = the same layout); "" when none
	Layout    []Op
	HasLayout bool // false: not read to the end in the client code
	STEC      bool
	Status    string // VERIFIED or UNVERIFIED
}

// Verified reports whether the layout was read to the end in the client code.
func (c *Codec) Verified() bool { return c.Status == "VERIFIED" && c.HasLayout }

// Empty reports whether the payload has no fields.
func (c *Codec) Empty() bool { return c.HasLayout && len(c.Layout) == 0 }

// Table is the codecs by class name, hash and "STU_" + hash.
type Table struct {
	index       map[string]*Codec
	stec        map[string]bool
	placeholder map[string]bool
}

// Load reads the table from the data folder.
func Load(dataDir string) (*Table, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, File))
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

// Parse reads the table's JSON.
func Parse(raw []byte) (*Table, error) {
	var file struct {
		Classes map[string]struct {
			Name        string          `json:"name"`
			Codec       *string         `json:"codec"`
			Layout      json.RawMessage `json:"layout"`
			STEC        bool            `json:"stec"`
			Status      string          `json:"status"`
			Placeholder bool            `json:"placeholder"`
		} `json:"classes"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	t := &Table{index: map[string]*Codec{}, stec: map[string]bool{}, placeholder: map[string]bool{}}
	for key, entry := range file.Classes {
		c := &Codec{Hash: key, Name: entry.Name, STEC: entry.STEC, Status: entry.Status}
		if entry.Codec != nil {
			c.Codec = *entry.Codec
		}
		if string(entry.Layout) != "null" && len(entry.Layout) > 0 {
			c.HasLayout = true
			if err := json.Unmarshal(entry.Layout, &c.Layout); err != nil {
				return nil, fmt.Errorf("codecs: layout of %s: %w", key, err)
			}
		}
		t.index[key], t.index[entry.Name], t.index["STU_"+key] = c, c, c
		if c.STEC {
			t.stec[c.Name] = true
		}
		if entry.Placeholder {
			t.placeholder[entry.Name] = true
		}
	}
	return t, nil
}

// Codec is the codec of a node class by its graph-data name or its hash; nil when there is none.
func (t *Table) Codec(class string) *Codec { return t.index[class] }

// EachClass calls fn with every name Codec knows.
func (t *Table) EachClass(fn func(class string)) {
	for class := range t.index {
		fn(class)
	}
}

// STECClasses are the names of the classes that are StEC.
func (t *Table) STECClasses() map[string]bool { return t.stec }

// IsSTEC reports whether a node class is StEC.
func (t *Table) IsSTEC(class string) bool { return t.stec[class] }

// Placeholder reports whether the state class uses a bare placeholder state on the client.
func (t *Table) Placeholder(class string) bool { return t.placeholder[class] }
