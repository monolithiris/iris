// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package roles is the version table of the statescript VM: which class and which field plays each role that generic code
// needs (the movement mod, the change of velocity, the movement facts' state, a gate on elapsed time, ...).
//
// Class and field hashes change with every game version. They live in one data file, data/statescript_roles_174.json,
// read once here, and the node classes register by role, not by hash. Each entry also says how to check it by structure
// (parent class, field names and types, own field count) and what its evidence is; Verify compares the table with an
// install's schema and graphs and reports exactly the entries that no longer hold, which is how a new game version is
// brought in.
package roles

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	shipped "openwatch/data"
)

// File is the data file of the table; a new game version names its own.
const File = "statescript_roles_174.json"

// Field is one field a role names.
type Field struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Array     bool   `json:"array,omitempty"`
	Inherited bool   `json:"inherited,omitempty"` // declared by a parent class, not by the role's own
}

// Role is one entry of the table.
type Role struct {
	Class  string `json:"class"`
	Kind   string `json:"kind"`
	Parent string `json:"parent,omitempty"` // the class name the schema must give as the class's parent
	// Family is the role whose class must be this class's parent (a member of a family of siblings).
	Family string `json:"family,omitempty"`
	// Abstract says the class is a base or a family no node is made of: its uses in the graphs are not checked.
	Abstract  bool              `json:"abstract,omitempty"`
	Size      int               `json:"size,omitempty"`
	OwnFields *int              `json:"own_fields,omitempty"`
	Fields    map[string]Field  `json:"fields,omitempty"`
	Attrs     map[string]string `json:"attrs,omitempty"`
	Evidence  string            `json:"evidence"`
}

// Table is the parsed file.
type Table struct {
	Game  string          `json:"game"`
	Note  string          `json:"note"`
	Roles map[string]Role `json:"roles"`
}

// Parse reads a table's JSON.
func Parse(raw []byte) (*Table, error) {
	var t Table
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("roles: %w", err)
	}
	if len(t.Roles) == 0 {
		return nil, fmt.Errorf("roles: no roles")
	}
	for name, r := range t.Roles {
		if r.Class == "" {
			return nil, fmt.Errorf("roles: %s has no class", name)
		}
	}
	return &t, nil
}

// Load reads the table from a data folder (a tool checking another version's file; the code uses Default).
func Load(dataDir string) (*Table, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, File))
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

var (
	once    sync.Once
	builtin *Table
)

// Default is the table the build ships (data/statescript_roles_174.json), read once. A table that does not parse is a
// broken build and stops the program.
func Default() *Table {
	once.Do(func() {
		t, err := Parse(shipped.StatescriptRoles)
		if err != nil {
			panic(err)
		}
		builtin = t
	})
	return builtin
}

// Class is the class that plays the role; a role the table does not have is a broken build and panics.
func (t *Table) Class(role string) string {
	r, ok := t.Roles[role]
	if !ok {
		panic("roles: no role " + role)
	}
	return r.Class
}

// Field is the name of the field a role names, as the node's data holds it.
func (t *Table) Field(role, field string) string {
	r, ok := t.Roles[role]
	if !ok {
		panic("roles: no role " + role)
	}
	f, ok := r.Fields[field]
	if !ok {
		panic("roles: role " + role + " has no field " + field)
	}
	return f.Name
}

// Attr is the number a role's attribute holds (a parameter id of an evaluator, a constant that is not a field); a role or an
// attribute the table does not have, or a value that is not a number, is a broken build and panics.
func (t *Table) Attr(role, attr string) int {
	r, ok := t.Roles[role]
	if !ok {
		panic("roles: no role " + role)
	}
	text, ok := r.Attrs[attr]
	if !ok {
		panic("roles: role " + role + " has no attribute " + attr)
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		panic("roles: attribute " + attr + " of " + role + " is no number: " + text)
	}
	return n
}

// Member is one role of a family with its class and attributes.
type Member struct {
	Role  string
	Class string
	Attrs map[string]string
}

// Members are the roles whose names start with prefix + ".", in name order (the family a prefix names).
func (t *Table) Members(prefix string) []Member {
	var out []Member
	for name, r := range t.Roles {
		if rest, ok := strings.CutPrefix(name, prefix+"."); ok && !strings.Contains(rest, ".") {
			out = append(out, Member{Role: name, Class: r.Class, Attrs: r.Attrs})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Role < out[j].Role })
	return out
}

// Names are the role names in order.
func (t *Table) Names() []string {
	out := make([]string, 0, len(t.Roles))
	for name := range t.Roles {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
