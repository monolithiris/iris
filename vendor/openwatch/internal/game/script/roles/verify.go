// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package roles

import (
	"fmt"
	"sort"
	"strings"

	"openwatch/internal/game/stu/schema"
)

// Level is how serious a finding is.
type Level int

// The levels of a finding.
const (
	// OK: the entry holds by structure.
	OK Level = iota
	// Ambiguous: the entry holds but other classes have the same structure, so structure alone does not pin the role; the
	// entry's evidence (client code, a measurement) is what it rests on, and a new game version needs that evidence again.
	Ambiguous
	// Unused: the entry holds by structure but no node of the install's graphs uses the class (or a field of it).
	Unused
	// Broken: the table and the schema disagree; the entry must be fixed for this version.
	Broken
)

func (l Level) String() string {
	return [...]string{"ok", "ambiguous", "unused", "BROKEN"}[l]
}

// Finding is the result of checking one role.
type Finding struct {
	Role    string
	Level   Level
	Class   string
	Message string
}

// Usage is what the install's graphs hold: how many nodes (and nested config objects) of each class, and how many of them
// set each field.
type Usage struct {
	Classes map[string]int
	Fields  map[string]map[string]int
}

// CollectUsage counts the classes of the nodes a caller walks: each calls visit with a node's class and fields, and the
// config objects nested in the fields are counted too.
func CollectUsage(walk func(visit func(class string, fields map[string]any))) Usage {
	u := Usage{Classes: map[string]int{}, Fields: map[string]map[string]int{}}
	var count func(v any)
	note := func(class string, fields map[string]any) {
		u.Classes[class]++
		set := u.Fields[class]
		if set == nil {
			set = map[string]int{}
			u.Fields[class] = set
		}
		for name, value := range fields {
			if name != "$" && value != nil {
				set[name]++
			}
		}
	}
	count = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if class, ok := x["$"].(string); ok {
				note(class, x)
			}
			for _, value := range x {
				count(value)
			}
		case []any:
			for _, value := range x {
				count(value)
			}
		}
	}
	walk(func(class string, fields map[string]any) {
		if class != "" {
			note(class, fields)
		}
		for _, value := range fields {
			count(value)
		}
	})
	return u
}

// signature is what structure says of a class in one version: its parent, size and own fields' types in order.
func signature(reg *schema.Registry, c *schema.Class, withSize bool) string {
	var b strings.Builder
	b.WriteString(c.Parent)
	b.WriteByte('|')
	if withSize {
		fmt.Fprintf(&b, "%d", c.Size)
	}
	for _, f := range c.Fields {
		fmt.Fprintf(&b, "|%s", f.Type)
		if f.Array {
			b.WriteString("[]")
		}
	}
	return b.String()
}

// Verify checks every role against the schema (and the graphs' usage, when given) and returns one finding per role, in
// role order. A role passes when its class exists and its parent, family, size, own field count and fields (name, type,
// array) are as the table says.
func (t *Table) Verify(reg *schema.Registry, usage *Usage) []Finding {
	bySignature := map[string][]string{}
	for _, c := range reg.Classes {
		bySignature[signature(reg, c, false)] = append(bySignature[signature(reg, c, false)], c.Name)
	}
	var out []Finding
	for _, name := range t.Names() {
		r := t.Roles[name]
		out = append(out, t.verifyRole(reg, usage, bySignature, name, r))
	}
	return out
}

func (t *Table) verifyRole(reg *schema.Registry, usage *Usage, bySignature map[string][]string, name string, r Role) Finding {
	broken := func(format string, args ...any) Finding {
		msg := fmt.Sprintf(format, args...)
		return Finding{Role: name, Level: Broken, Class: r.Class, Message: msg + t.candidates(reg, r, bySignature)}
	}
	c, ok := reg.ByName(r.Class)
	if !ok {
		return broken("class %s is not in the schema", r.Class)
	}
	if r.Parent != "" && c.Parent != r.Parent {
		return broken("parent is %q, the table says %q", c.Parent, r.Parent)
	}
	if r.Family != "" {
		fam, ok := t.Roles[r.Family]
		if !ok {
			return broken("family role %s is not in the table", r.Family)
		}
		if c.Parent != fam.Class {
			return broken("parent is %q, family %s is %q", c.Parent, r.Family, fam.Class)
		}
	}
	if r.Size != 0 && int(c.Size) != r.Size {
		return broken("size is %d, the table says %d", c.Size, r.Size)
	}
	if r.OwnFields != nil && len(c.Fields) != *r.OwnFields {
		return broken("%d own fields, the table says %d", len(c.Fields), *r.OwnFields)
	}
	all := reg.Fields(c)
	own := map[string]bool{}
	for _, f := range c.Fields {
		own[f.Name] = true
	}
	fieldNames := make([]string, 0, len(r.Fields))
	for role := range r.Fields {
		fieldNames = append(fieldNames, role)
	}
	sort.Strings(fieldNames)
	for _, role := range fieldNames {
		want := r.Fields[role]
		var found *schema.Field
		for i := range all {
			if all[i].Name == want.Name {
				found = &all[i]
			}
		}
		switch {
		case found == nil:
			return broken("field %s (%s) is not in the class", want.Name, role)
		case found.Type != want.Type || found.Array != want.Array:
			return broken("field %s (%s) is %s%s, the table says %s%s", want.Name, role, found.Type, arr(found.Array), want.Type, arr(want.Array))
		case !want.Inherited && !own[want.Name]:
			return broken("field %s (%s) is inherited, the table says it is the class's own", want.Name, role)
		case want.Inherited && own[want.Name]:
			return broken("field %s (%s) is the class's own, the table says inherited", want.Name, role)
		}
	}
	f := Finding{Role: name, Level: OK, Class: r.Class, Message: "structure holds"}
	if usage != nil && !r.Abstract {
		if usage.Classes[r.Class] == 0 {
			f.Level, f.Message = Unused, "no node of the install's graphs uses the class"
		} else {
			f.Message = fmt.Sprintf("structure holds; %d uses in the graphs", usage.Classes[r.Class])
			for _, role := range fieldNames {
				want := r.Fields[role]
				if !want.Inherited && usage.Fields[r.Class][want.Name] == 0 {
					f.Message += fmt.Sprintf("; no use sets %s (%s)", want.Name, role)
				}
			}
		}
	}
	if others := without(bySignature[signature(reg, c, false)], r.Class); len(others) > 0 {
		if f.Level == OK {
			f.Level = Ambiguous
		}
		f.Message += fmt.Sprintf("; %d other classes share the structure (%s): the role rests on its evidence, not on structure",
			len(others), preview(others))
	}
	return f
}

func arr(a bool) string {
	if a {
		return "[]"
	}
	return ""
}

func without(names []string, drop string) []string {
	var out []string
	for _, n := range names {
		if n != drop {
			out = append(out, n)
		}
	}
	return out
}

func preview(names []string) string {
	sort.Strings(names)
	if len(names) > 4 {
		return strings.Join(names[:4], ", ") + ", ..."
	}
	return strings.Join(names, ", ")
}

// candidates names the schema's classes that have the structure the role's fields describe: what to look at when the
// role's class is gone in a new version. It is a lead, not an answer: classes that share a structure cannot be told apart
// here.
func (t *Table) candidates(reg *schema.Registry, r Role, bySignature map[string][]string) string {
	var types []string
	names := make([]string, 0, len(r.Fields))
	for role := range r.Fields {
		names = append(names, role)
	}
	sort.Strings(names)
	for _, role := range names {
		if f := r.Fields[role]; !f.Inherited {
			types = append(types, f.Type+arr(f.Array))
		}
	}
	if len(types) == 0 {
		return ""
	}
	var found []string
	for _, c := range reg.Classes {
		if r.Parent != "" && !strings.HasPrefix(r.Parent, "STU_") && c.Parent != r.Parent {
			continue
		}
		if r.OwnFields != nil && len(c.Fields) != *r.OwnFields {
			continue
		}
		// the class's own fields hold every type the role names, as often as it names it
		have := map[string]int{}
		for _, f := range c.Fields {
			have[f.Type+arr(f.Array)]++
		}
		ok := true
		for _, want := range types {
			if have[want]--; have[want] < 0 {
				ok = false
				break
			}
		}
		if ok {
			found = append(found, c.Name)
		}
	}
	if len(found) == 0 {
		return "; no class has these field types"
	}
	return fmt.Sprintf("; candidates by structure (%d): %s", len(found), preview(found))
}
