// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// IsPlug reports whether a value is a plug: an object with a class and links.
func IsPlug(v any) bool {
	o, ok := v.(data.Object)
	if !ok {
		return false
	}
	_, hasClass := o["$"]
	_, hasLinks := o["links"]
	return hasClass && hasLinks
}

// FieldAt is the value at a field path such as "m_onBeginPlug", "m_transitionPlug[0]" or "m_content.m_parentVM";
// nil when it is not there.
func FieldAt(fields data.Object, path string) any {
	if plainName(path) { // nearly every read: one field by its name
		return fields[path]
	}
	var value any = fields
	for more := true; more; {
		var part string
		part, path, more = strings.Cut(path, ".")
		name, indexes, ok := pathPart(part)
		obj, isObject := value.(data.Object)
		if !ok || !isObject {
			return nil
		}
		value = obj[name]
		for indexes != "" {
			end := strings.IndexByte(indexes, ']')
			n, _ := strconv.Atoi(indexes[1:end]) // too many digits: the largest int, past any list
			list, ok := value.(data.List)
			if !ok || n >= len(list) {
				return nil
			}
			value = list[n]
			indexes = indexes[end+1:]
		}
	}
	return value
}

// pathPart cuts one part of a field path, a name of ASCII letters, digits and underscores followed by any number of [digits], into
// the name and the indexes; false for anything else. A path is read every time a node's field is asked for, so no regexp here.
// plainName reports whether a path is one name with no index, which pathPart takes whole.
func plainName(path string) bool {
	if path == "" {
		return false
	}
	for i := 0; i < len(path); i++ {
		if !isWordByte(path[i]) {
			return false
		}
	}
	return true
}

func pathPart(part string) (name, indexes string, ok bool) {
	i := 0
	for i < len(part) && isWordByte(part[i]) {
		i++
	}
	if i == 0 {
		return "", "", false
	}
	name, indexes = part[:i], part[i:]
	for rest := indexes; rest != ""; {
		if rest[0] != '[' {
			return "", "", false
		}
		d := 1
		for d < len(rest) && '0' <= rest[d] && rest[d] <= '9' {
			d++
		}
		if d == 1 || d == len(rest) || rest[d] != ']' {
			return "", "", false
		}
		rest = rest[d+1:]
	}
	return name, indexes, true
}

func isWordByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func collectPlugs(value any, path string, out map[string]data.Object) {
	switch x := value.(type) {
	case data.Object:
		if IsPlug(x) {
			out[path] = x
			return
		}
		for key, item := range x {
			if key != "$" {
				next := key
				if path != "" {
					next = path + "." + key
				}
				collectPlugs(item, next, out)
			}
		}
	case data.List:
		for i, item := range x {
			collectPlugs(item, path+"["+strconv.Itoa(i)+"]", out)
		}
	}
}

// SyncVar is an m_syncVars entry.
type SyncVar struct {
	Index int // the entry's position in m_syncVars
	Var   int // the variable id (the .01C identifier's index); NoVar for padding
	Scope int // InstanceScope or EntityScope
	Flag  int // m_highResolution
}

// NoVar is the Var of a padding sync var entry (null in the data).
const NoVar = -1

// HasPresenceBit reports whether the entry has a bit in a full frame's per-instance variable list.
func (s SyncVar) HasPresenceBit() bool { return s.Var != NoVar && s.Scope == InstanceScope }

// Link is one link of a plug: the target node's position (-1: a node the extraction could not read) and the input plug's
// field path in that node.
type Link struct {
	Pos   int
	Input string
}

// Node is one node of a graph. Fields holds every field the file keeps, in the generic form above.
type Node struct {
	Pos        int
	Class      string
	UID        int
	RID        int
	Remote     int
	State      int // the m_states index, NoState for a node that is not a state
	ClientOnly bool
	ServerOnly bool
	// RemoteListed is membership in the graph's remote node list.
	RemoteListed bool
	// MirrorsController reports a listed node whose m_value expression reads the controller.
	MirrorsController bool
	Fields            data.Object
	// ClassID is the class's number (ClassID), for lookups by class a tick does many of; 0 for a node not read from a record.
	ClassID int32
	// read once by newNode (ClassID set): HasField45216F79 is whether the node has a presenter's screen, Truthy91FED9B3 the stack's flag
	HasField45216F79, Truthy91FED9B3 bool
	// read once by newNode (ClassID set), as the node's own fields hold them (HidesModel, GameMessage)
	hidesModel, hasGameMessage bool
	gameMessage                uint64
	// read once by newNode (ClassID set): the m_proxyUniqueID section number (Section) and m_isState (IsState)
	section int
	isState bool
	// read once by newNode (ClassID set): the links of the node's own plugs (PlugLinks) and m_exclusiveStateIndices (Exclusive)
	plugs     []nodePlug
	exclusive []int
}

type nodePlug struct {
	field string
	links []Link
}

func plugsOf(fields data.Object) []nodePlug {
	var out []nodePlug
	for field, value := range fields {
		if IsPlug(value) {
			out = append(out, nodePlug{field, LinksOf(value.(data.Object))})
		}
	}
	return out
}

func exclusiveOf(fields data.Object) []int {
	var out []int
	for _, index := range data.Lst(fields[stuname.M_exclusiveStateIndices]) {
		out = append(out, data.Int(index))
	}
	return out
}

// PlugLinks are the links of the plug at a field path, and whether there is a plug. The slice is the node's: callers only read it.
func (n *Node) PlugLinks(path string) (links []Link, plug bool) {
	for i := range n.plugs {
		if n.plugs[i].field == path {
			return n.plugs[i].links, true
		}
	}
	if n.ClassID != 0 && plainName(path) {
		return nil, false
	}
	value := n.Field(path)
	if !IsPlug(value) {
		return nil, false
	}
	return LinksOf(value.(data.Object)), true
}

// Exclusive are the m_states indexes of m_exclusiveStateIndices: the states the node's begin ends. Callers only read it.
func (n *Node) Exclusive() []int {
	if n.ClassID == 0 {
		return exclusiveOf(n.Fields)
	}
	return n.exclusive
}

// HidesModel is the truth of the node's own m_hideModel field (the Set Invisible state's), not evaluated.
func (n *Node) HidesModel() bool {
	if n.ClassID == 0 {
		return data.Truthy(n.Fields[stuname.M_hideModel])
	}
	return n.hidesModel
}

// GameMessage is the node's m_gameMessage: has whether it holds a config var there, and the message when that is a constant
// (0: an expression picks it).
func (n *Node) GameMessage() (message uint64, has bool) {
	if n.ClassID == 0 {
		return gameMessageOf(n.Fields)
	}
	return n.gameMessage, n.hasGameMessage
}

func gameMessageOf(fields data.Object) (uint64, bool) {
	if cfg, ok := fields["m_gameMessage"].(data.Object); ok {
		return data.GUID(cfg["m_gameMessage"]), true
	}
	return 0, false
}

// Presenter reports whether the node is a HUD presenter (UXPresenter, STUStatescriptStateUXHealth: a screen m_content and its condition m_tuxViewModel).
func (n *Node) Presenter() bool {
	has := n.HasField45216F79
	if n.ClassID == 0 {
		_, has = n.Fields[stuname.M_content]
	}
	return has || n.Class == "STUStatescriptStateUXPresenter"
}

// StackFlag91FED9B3 is the truth of the stack state's m_subCommandFrameAccuracy.
func (n *Node) StackFlag91FED9B3() bool {
	if n.ClassID == 0 {
		return data.Truthy(n.Fields[stuname.M_subCommandFrameAccuracy])
	}
	return n.Truthy91FED9B3
}

// classIDs numbers the classes as records name them; number 0 is no class.
var classIDs = struct {
	sync.RWMutex
	byName map[string]int32
	names  []string
}{byName: map[string]int32{}, names: []string{""}}

// ClassID is a class's number, given it the first time it is asked for. Safe for concurrent use.
func ClassID(class string) int32 {
	classIDs.RLock()
	id, ok := classIDs.byName[class]
	classIDs.RUnlock()
	if ok {
		return id
	}
	classIDs.Lock()
	defer classIDs.Unlock()
	if id, ok = classIDs.byName[class]; ok {
		return id
	}
	id = int32(len(classIDs.names))
	classIDs.byName[class] = id
	classIDs.names = append(classIDs.names, class)
	return id
}

// ClassNames are the classes numbered so far, by number. The slice is the caller's.
func ClassNames() []string {
	classIDs.RLock()
	defer classIDs.RUnlock()
	return slices.Clone(classIDs.names)
}

func newNode(record data.Object) *Node {
	n := &Node{
		Pos: data.Int(record["pos"]), Class: data.Str(record["class"]), UID: data.Int(record["uid"]),
		RID: data.Int(record["rid"]), Remote: data.Int(record["remote"]), State: NoState,
		ClientOnly: data.Truthy(record["client_only"]), ServerOnly: data.Truthy(record["server_only"]),
		Fields: data.Obj(record["fields"]),
	}
	n.ClassID = ClassID(n.Class)
	_, n.HasField45216F79 = n.Fields[stuname.M_content]
	n.Truthy91FED9B3 = data.Truthy(n.Fields[stuname.M_subCommandFrameAccuracy])
	n.hidesModel = data.Truthy(n.Fields[stuname.M_hideModel])
	n.gameMessage, n.hasGameMessage = gameMessageOf(n.Fields)
	n.section = data.Int(n.Fields[stuname.M_proxyUniqueID])
	n.isState = data.Truthy(n.Fields[stuname.M_isState])
	n.plugs, n.exclusive = plugsOf(n.Fields), exclusiveOf(n.Fields)
	if record["state"] != nil {
		n.State = data.Int(record["state"])
	}
	return n
}

// MessageID is the game message a message entry or a message-sending node names; 0 when it names none.
func (n *Node) MessageID() uint64 {
	message, _ := n.GameMessage()
	return message
}

// String names the node for logs.
func (n *Node) String() string { return fmt.Sprintf("<Node pos %d rid %d %s>", n.Pos, n.RID, n.Class) }

// IsState reports whether the node is a state.
func (n *Node) IsState() bool {
	if n.ClassID == 0 {
		return data.Truthy(n.Fields[stuname.M_isState])
	}
	return n.isState
}

// Section is the number of the section the node belongs to (its own m_proxyUniqueID, runtime.SectionField), 0 for none.
func (n *Node) Section() int {
	if n.ClassID == 0 {
		return data.Int(n.Fields[stuname.M_proxyUniqueID])
	}
	return n.section
}

// IsAction reports whether the node is an action.
func (n *Node) IsAction() bool { return data.Truthy(n.Fields[stuname.M_isAction]) }

// IsNetworked is neither client-only nor server-only: the kind of state a frame carries.
func (n *Node) IsNetworked() bool { return !n.ClientOnly && !n.ServerOnly }

// Field is the value at a field path.
func (n *Node) Field(path string) any { return FieldAt(n.Fields, path) }

// Plugs is every plug of the node by field path.
func (n *Node) Plugs() map[string]data.Object {
	out := map[string]data.Object{}
	collectPlugs(n.Fields, "", out)
	return out
}

// Links are the (target node position, input plug path) of a plug's links, in order; nil for no such plug.
func (n *Node) Links(path string) []Link {
	links, _ := n.PlugLinks(path)
	return links
}

// LinksOf are the links of a plug object.
func LinksOf(plug data.Object) []Link {
	var out []Link
	for _, item := range data.Lst(plug["links"]) {
		pair := data.Lst(item)
		link := Link{Pos: -1}
		if len(pair) > 0 && pair[0] != nil {
			link.Pos = data.Int(pair[0])
		}
		if len(pair) > 1 {
			link.Input = data.Str(pair[1])
		}
		out = append(out, link)
	}
	return out
}
