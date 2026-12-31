// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"fmt"
	"math"
	"openwatch/internal/game/animset"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/game/stu/stuname"
)

// layout are the editor's fields of a graph item, which a runtime does not need.
var layout = map[string]bool{"m_pos": true, "m_displayName": true, "m_comment": true, stuname.M_autoComment: true}

// nodeKeys are the node fields that become keys of the node record.
var nodeKeys = []struct{ field, key string }{
	{"m_uniqueID", "uid"}, {stuname.M_indexInNodesArray, "rid"}, {stuname.M_remoteSyncIndex, "remote"}, {stuname.M_indexInStatesArray, "state"},
	{"m_clientOnly", "client_only"}, {"m_serverOnly", "server_only"},
}

// lists are the root fields that list nodes by position.
var lists = []struct{ field, key string }{{"m_states", "states"}, {"m_entries", "entries"}, {"m_remoteSyncNodes", "remote"}}

// view reads the fields of one asset's instances by name.
type view struct {
	clipPlay map[uint64]animset.ClipPlay
	params   []uint32 // the blend set's parameter list (animset.Set.Params) while its trees are read
	m        *Mapper
	doc      *stu.Doc
	stack    map[*stu.Instance]bool
	path     []pathStep // the instances being walked and the field each leads down by, outermost first

	nodes  map[*stu.Instance]int // a node's position in m_items
	items  map[*stu.Instance]int // another item's position in m_items
	owners map[*stu.Instance][]owner
	names  map[*stu.Instance]string
	Issues []string
}

// pathStep is one owner on the way down to an instance: its class and the field the walk followed.
type pathStep struct {
	class *schema.Class
	field uint32
}

type owner struct {
	node int
	path string
}

func (m *Mapper) newView(doc *stu.Doc) *view {
	return &view{m: m, doc: doc, stack: map[*stu.Instance]bool{}, nodes: map[*stu.Instance]int{},
		items: map[*stu.Instance]int{}, owners: map[*stu.Instance][]owner{}, names: map[*stu.Instance]string{}}
}

// field is a field of an instance by name (the value as decoded; nil when it is absent or null).
func (v *view) field(inst *stu.Instance, name string) any {
	if inst == nil || inst.Class == nil {
		return nil
	}
	for _, f := range v.m.reg.Fields(inst.Class) {
		if f.Name == name {
			return inst.Fields[f.Hash]
		}
	}
	return nil
}

// fieldValue is a field's value in the generic form, the default when the asset does not hold it.
func (v *view) fieldValue(inst *stu.Instance, name string) any {
	if inst == nil || inst.Class == nil {
		return nil
	}
	for _, f := range v.m.reg.Fields(inst.Class) {
		if f.Name == name {
			if raw, ok := inst.Fields[f.Hash]; ok {
				return v.value(raw)
			}
			return v.defaultOf(f)
		}
	}
	return nil
}

func (v *view) instance(inst *stu.Instance, name string) *stu.Instance {
	x, _ := v.field(inst, name).(*stu.Instance)
	return x
}

func (v *view) list(inst *stu.Instance, name string) []any {
	x, _ := v.field(inst, name).([]any)
	return x
}

func (v *view) isPlug(inst *stu.Instance) bool {
	if inst == nil || inst.Class == nil {
		return false
	}
	var links, parent bool
	for _, f := range v.m.reg.Fields(inst.Class) {
		switch f.Name {
		case "m_links":
			links = true
		case "m_parentNode":
			parent = true
		}
	}
	return links && parent
}

// value is a field's value in the generic form.
func (v *view) value(x any) any {
	switch t := x.(type) {
	case nil:
		return nil
	case stu.AssetRef:
		if t.GUID == 0 {
			return nil
		}
		return guidText(t.GUID)
	case stu.EnumValue:
		return t.Value
	case stu.Struct:
		return structObject(t)
	case stu.HashMap:
		return v.hashMap(t)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			if ref, ok := e.(stu.AssetRef); ok && ref.GUID == 0 {
				out[i] = guidText(0) // an array holds the empty reference as itself
				continue
			}
			out[i] = v.value(e)
		}
		return out
	case *stu.Instance:
		return v.object(t)
	}
	return scalar(x)
}

// hashMap is a hash map field: the data files keep only that there is one ({"$": "map"}), as 's dump of it did.
func (v *view) hashMap(hm stu.HashMap) any {
	if !v.m.Maps {
		return Object{"$": "map"}
	}
	entries := make([]any, len(hm))
	for i, e := range hm {
		entries[i] = Object{"key": guidText(e.Key), "value": v.object(e.Value)}
	}
	return Object{"$": "map", "entries": entries}
}

// object is an instance in the generic form: a node or an item of the graph as its position, a plug with its links,
// any other instance as {"$": class, fields}.
func (v *view) object(inst *stu.Instance) any {
	if inst == nil || inst.Class == nil {
		return nil
	}
	if p, ok := v.nodes[inst]; ok {
		return Object{"node": p}
	}
	if p, ok := v.items[inst]; ok {
		return Object{"item": p}
	}
	if v.isPlug(inst) {
		return v.plug(inst)
	}
	if v.stack[inst] {
		v.Issues = append(v.Issues, "reference cycle through "+inst.Class.Name)
		return nil
	}
	v.stack[inst] = true
	defer delete(v.stack, inst)
	out := Object{"$": inst.Class.Name}
	v.fields(inst, nil, out)
	return out
}

// fields puts the fields of an instance, all of its class's with the value the asset gives or the default, into out.
func (v *view) fields(inst *stu.Instance, skip map[string]bool, out Object) {
	for _, f := range v.m.reg.Fields(inst.Class) {
		if skip[f.Name] {
			continue
		}
		raw, present := inst.Fields[f.Hash]
		if !present {
			if d, ok := v.pathDefault(inst.Class, f); ok {
				out[f.Name] = d
				continue
			}
			out[f.Name] = v.defaultOf(f)
			continue
		}
		v.path = append(v.path, pathStep{inst.Class, f.Hash})
		out[f.Name] = v.value(raw)
		v.path = v.path[:len(v.path)-1]
	}
}

// pathDefault is the default an owner of the instance being walked, of class c, gives its absent field f, as the client's loader
// asks it (schema.PathDefault): the outermost owner first, the first that has one for the classes held on the way (schema.PathHolds) wins.
func (v *view) pathDefault(c *schema.Class, f schema.Field) (any, bool) {
	if f.Array || len(v.path) == 0 {
		return nil, false
	}
	hashes := make([]uint32, 0, len(v.path)+1)
	for i, step := range v.path {
		hashes = hashes[:0]
		holds := true
		for k, s := range v.path[i:] {
			hashes = append(hashes, s.field)
			held := c
			if next := i + k + 1; next < len(v.path) {
				held = v.path[next].class
			}
			holds = holds && v.m.reg.PathHolds(step.class, schema.PathHash(hashes), held)
		}
		if !holds {
			continue
		}
		hashes = append(hashes, f.Hash)
		raw := v.m.reg.PathDefault(step.class, schema.PathHash(hashes))
		if raw == nil {
			continue
		}
		if len(raw) == refDefaultSize {
			// the function wrote an asset reference's GUID at +8 and nothing at +0: only a reference field reads it
			if strings.HasPrefix(f.Type, "teStructuredDataAssetRef") {
				return v.value(stu.AssetRef{GUID: binary.LittleEndian.Uint64(raw[8:])}), true
			}
			continue
		}
		if d, ok := v.rawScalar(f.Type, raw); ok {
			return d, true
		}
	}
	return nil, false
}

// refDefaultSize is the size of a table entry the client's default function wrote as an asset reference: the reference is 16
// bytes with its GUID at +8 (STUConfigVarGetHeroIcon's default function: the
// identifier evaluator reads the GUID at +8 of the reference), and the bytes at +0 are not written.
const refDefaultSize = 16

// rawScalar is a scalar field's value from the bytes the client writes for it, read as the field's own type.
func (v *view) rawScalar(t string, raw []byte) (any, bool) {
	need := map[string]int{"float": 4, "double": 8, "byte": 1, "sbyte": 1, "bool": 1, "short": 2, "ushort": 2, "int": 4,
		"uint": 4, "long": 8, "ulong": 8}[t]
	if e, ok := v.m.reg.Enum(t); ok {
		need = map[string]int{"byte": 1, "sbyte": 1, "short": 2, "ushort": 2, "int": 4, "uint": 4, "long": 8, "ulong": 8}[e.Base]
		t = e.Base
	}
	if need == 0 || len(raw) < need {
		return nil, false
	}
	switch t {
	case "float":
		return float32Value(math.Float32frombits(binary.LittleEndian.Uint32(raw))), true
	case "double":
		return math.Float64frombits(binary.LittleEndian.Uint64(raw)), true
	case "bool":
		return raw[0] != 0, true
	case "byte":
		return int64(raw[0]), true
	case "sbyte":
		return int64(int8(raw[0])), true
	case "short":
		return int64(int16(binary.LittleEndian.Uint16(raw))), true
	case "ushort":
		return int64(binary.LittleEndian.Uint16(raw)), true
	case "int":
		return int64(int32(binary.LittleEndian.Uint32(raw))), true
	case "uint":
		return int64(binary.LittleEndian.Uint32(raw)), true
	case "long":
		return int64(binary.LittleEndian.Uint64(raw)), true
	}
	return binary.LittleEndian.Uint64(raw), true
}

// fieldsOf is fields for the named fields only; for all of them when only is nil.
func (v *view) fieldsOf(inst *stu.Instance, only []string) Object {
	out := Object{}
	v.fields(inst, nil, out)
	if only == nil {
		return out
	}
	some := Object{}
	for _, name := range only {
		if x, ok := out[name]; ok {
			some[name] = x
		}
	}
	return some
}

// defaultOf is the value of a field the asset does not hold: its initializer, else its type's zero value.
func (v *view) defaultOf(f schema.Field) any {
	if f.Array {
		return nil
	}
	if f.Default != nil {
		return v.convertDefault(f)
	}
	return v.zeroOf(f.Type)
}

func (v *view) zeroOf(t string) any {
	if z := zeroStruct(t); z != nil {
		return z
	}
	switch t {
	case "teString":
		return nil
	case "float", "double":
		return 0
	}
	if _, ok := v.m.reg.Enum(t); ok {
		return 0
	}
	switch t {
	case "byte", "sbyte", "short", "ushort", "int", "uint", "long", "ulong", "bool":
		return 0
	}
	return nil
}

func (v *view) convertDefault(f schema.Field) any {
	switch d := f.Default.(type) {
	case string: // a GUID or a 64-bit integer, in hex
		n, err := strconv.ParseUint(d, 0, 64)
		if err != nil {
			return nil
		}
		if strings.HasPrefix(f.Type, "teStructuredDataAssetRef") {
			if n == 0 {
				return nil
			}
			return guidText(n)
		}
		return n
	case []any:
		raw := make([]byte, 0, 4*len(d))
		for _, x := range d {
			n, _ := x.(float64)
			raw = binary.LittleEndian.AppendUint32(raw, math.Float32bits(float32(n)))
		}
		return structObject(stu.Struct{Type: f.Type, Raw: raw})
	case float64:
		switch f.Type {
		case "float":
			return float32Value(float32(d))
		case "double":
			return d
		}
		return int64(d)
	}
	return f.Default
}

// plug is a plug: its fields and its links, each the [node position, input plug path] it leads to.
func (v *view) plug(inst *stu.Instance) any {
	out := Object{"$": inst.Class.Name}
	v.fields(inst, map[string]bool{"m_links": true, "m_parentNode": true}, out)
	links := []any{}
	for _, l := range v.list(inst, "m_links") {
		link, _ := l.(*stu.Instance)
		links = append(links, v.target(link))
	}
	out["links"] = links
	return out
}

// target is the [node position, input plug path] a link enters; [nil, name] when the plug belongs to no node.
func (v *view) target(link *stu.Instance) []any {
	plug := v.instance(link, "m_inputPlug")
	if plug == nil {
		v.Issues = append(v.Issues, "a link without an input plug")
		return []any{nil, nil}
	}
	owners := v.owners[plug]
	parent := v.instance(plug, "m_parentNode")
	if parent != nil {
		if position, ok := v.nodes[parent]; ok {
			for _, o := range owners {
				if o.node == position {
					return []any{position, o.path}
				}
			}
			return []any{position, v.plugName(plug)}
		}
	}
	if parent == nil && len(owners) > 0 {
		return []any{owners[0].node, owners[0].path}
	}
	v.Issues = append(v.Issues, "a link into "+plug.Class.Name+" of no known node")
	return []any{nil, v.plugName(plug)}
}

func (v *view) plugName(plug *stu.Instance) string {
	if n, ok := v.names[plug]; ok {
		return n
	}
	return "m_inputPlug"
}

// plugsIn visits every plug a node or one of its sub-objects holds, with the field path to it.
func (v *view) plugsIn(inst *stu.Instance, prefix string, yield func(path string, plug *stu.Instance)) {
	if inst == nil || inst.Class == nil {
		return
	}
	for _, f := range v.m.reg.Fields(inst.Class) {
		val, ok := inst.Fields[f.Hash]
		if !ok {
			continue
		}
		v.plugsBelow(val, prefix+f.Name, yield)
	}
}

func (v *view) plugsBelow(x any, path string, yield func(string, *stu.Instance)) {
	switch t := x.(type) {
	case []any:
		for n, e := range t {
			v.plugsBelow(e, path+"["+strconv.Itoa(n)+"]", yield)
		}
	case *stu.Instance:
		if t == nil || t.Class == nil {
			return
		}
		if _, isNode := v.nodes[t]; isNode {
			return
		}
		if _, isItem := v.items[t]; isItem {
			return
		}
		if v.isPlug(t) {
			yield(path, t)
			return
		}
		v.plugsIn(t, path+".", yield)
	}
}

// Graph is a 01B graph asset as the record the runtime reads.
func (m *Mapper) Graph(index int, doc *stu.Doc) (Object, []string, error) {
	if len(doc.Instances) == 0 || doc.Instances[0].Class == nil {
		return nil, nil, fmt.Errorf("graph %04X has no root instance", index)
	}
	root := doc.Instances[0]
	v := m.newView(doc)
	graph := v.instance(root, "m_graph")
	var itemList []any
	if graph != nil {
		itemList = v.list(graph, "m_items")
	}
	nodeList := v.list(root, "m_nodes")
	known := map[*stu.Instance]bool{}
	for _, n := range nodeList {
		if inst, ok := n.(*stu.Instance); ok && inst != nil && inst.Class != nil {
			known[inst] = true
		}
	}
	for pos, it := range itemList {
		inst, ok := it.(*stu.Instance)
		if !ok || inst == nil || inst.Class == nil {
			continue
		}
		if known[inst] {
			v.nodes[inst] = pos
		} else {
			v.items[inst] = pos
		}
	}
	for _, n := range nodeList {
		inst, ok := n.(*stu.Instance)
		if !ok || inst == nil {
			continue
		}
		pos, isNode := v.nodes[inst]
		if !isNode {
			continue
		}
		v.plugsIn(inst, "", func(path string, plug *stu.Instance) {
			v.owners[plug] = append(v.owners[plug], owner{pos, path})
		})
	}

	// header: the root's scalar fields that are set; fields: the object and array fields that are set, but those the
	// record keeps in its own keys.
	header := Object{}
	skip := map[string]bool{"m_graph": true, "m_nodes": true, "m_syncVars": true}
	for _, l := range lists {
		skip[l.field] = true
	}
	fields := Object{}
	for _, f := range m.reg.Fields(root.Class) {
		raw, present := root.Fields[f.Hash]
		kind := m.kindOf(f.Type, f.Array)
		if kind == scalarField {
			if !present {
				if d := v.defaultOf(f); d != nil {
					header[f.Name] = d
				}
				continue
			}
			if val := v.value(raw); val != nil {
				header[f.Name] = val
			}
			continue
		}
		if skip[f.Name] || !present || raw == nil {
			continue
		}
		fields[f.Name] = v.value(raw)
	}
	// nodes in m_items order
	type placed struct {
		pos  int
		inst *stu.Instance
	}
	var order []placed
	for inst, pos := range v.nodes {
		order = append(order, placed{pos, inst})
	}
	sort.Slice(order, func(i, j int) bool { return order[i].pos < order[j].pos })
	nodes := make([]any, 0, len(order))
	for _, p := range order {
		nodes = append(nodes, v.node(p.pos, p.inst))
	}
	containers := Object{}
	for inst, pos := range v.items {
		containers[strconv.Itoa(pos)] = inst.Class.Name
	}
	unknown := []any{}
	for rid, n := range nodeList {
		if inst, ok := n.(*stu.Instance); !ok || inst == nil || inst.Class == nil {
			unknown = append(unknown, rid)
		}
	}
	rec := Object{
		"index": index, "header": header, "fields": fields, "items": len(itemList), "containers": containers,
		"nodes": nodes, "unknown_nodes": unknown, "sync_vars": v.syncVars(root),
	}
	for _, l := range lists {
		out := []any{}
		for _, e := range v.list(root, l.field) {
			inst, _ := e.(*stu.Instance)
			if pos, ok := v.nodes[inst]; ok && inst != nil {
				out = append(out, pos)
			} else {
				out = append(out, nil)
			}
		}
		rec[l.key] = out
	}
	return rec, v.Issues, nil
}

func (v *view) node(pos int, inst *stu.Instance) Object {
	rec := Object{"pos": pos, "class": inst.Class.Name}
	skip := map[string]bool{}
	for k := range layout {
		skip[k] = true
	}
	for _, nk := range nodeKeys {
		rec[nk.key] = v.fieldValue(inst, nk.field)
		skip[nk.field] = true
	}
	fields := Object{}
	v.fields(inst, skip, fields)
	rec["fields"] = fields
	return rec
}

func (v *view) syncVars(root *stu.Instance) []any {
	out := []any{}
	for _, e := range v.list(root, "m_syncVars") {
		inst, _ := e.(*stu.Instance)
		var variable any
		if ref, ok := v.field(inst, stuname.M_decl).(stu.AssetRef); ok && ref.GUID != 0 {
			variable = int64(ref.GUID & 0xFFFFFFFFFFFF)
		}
		out = append(out, []any{variable, v.fieldValue(inst, stuname.M_bagType), v.fieldValue(inst, stuname.M_highResolution)})
	}
	return out
}

type fieldKind uint8

const (
	scalarField fieldKind = iota
	objectField
)

// kindOf says whether a field is a scalar (kept in a graph's header) or an object or array.
func (m *Mapper) kindOf(t string, array bool) fieldKind {
	if array {
		return objectField
	}
	switch t {
	case "byte", "sbyte", "short", "ushort", "int", "uint", "long", "ulong", "float", "double", "bool":
		return scalarField
	}
	if _, ok := m.reg.Enum(t); ok {
		return scalarField
	}
	return objectField
}
