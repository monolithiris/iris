// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"math"
	"sort"
	"sync"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// Payload is a state's payload as the runtime gives it: field names to values (bool, int, float64, Vec3, nil).
type Payload = map[string]any

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int:
		return x != 0
	case float64:
		return x != 0
	}
	return true
}

func getBool(p Payload, key string) bool { return truthy(p[key]) }

func getInt(p Payload, key string, def int) int {
	switch x := p[key].(type) {
	case int:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case float64:
		return int(x)
	}
	return def
}

func getFloat(p Payload, key string, def float64) float64 {
	switch x := p[key].(type) {
	case float64:
		return x
	case int:
		return float64(x)
	}
	return def
}

// Writers are the codecs the encoder has a payload writer for.
func hasWriter(codec string) bool {
	switch codec {
	case "none", "switch", "stack", "anim", "chase", "button", "ability", "targets", "volley", "subscript",
		"message", "send", "link", "hits", "flags13", "frames", "counter2", "pulser":
		return true
	}
	return byLayout(codec)
}

// byLayout are the codecs written by their layout in the table, from a payload in the layout's own field names (see
// layoutFields).
func byLayout(codec string) bool {
	switch codec {
	case "linked_target", "start", "time16+s64", "none+u8", "shockwave", "blink", "two_bits", "two_vectors+s64",
		"861D9015", "value_slot", "stack_counter", "none+u16", "bit", "239B1E64", "63B7ADFD":
		return true
	}
	return false
}

// WithheldReason says why the server does not send the states of a codec the encoder writes, false for one it sends.
func WithheldReason(codec string) (string, bool) {
	reason, ok := withheld[codec]
	return reason, ok
}

// withheld is read-only: the codecs whose payload holds a value the runtime does not give, where the value it would
// send in its place changes what the client does with its own.
//
// The value slot is sent: the time scale STUStatescriptStateScaleTime, the slow motion of a Control round's end (0xEC2 pos 149) and of a
// match's (0x181E pos 0). Its mirror (0xc87670) puts the word in the state's begin tick (+0x1c8) when "which" is 1 and in its
// end tick (+0x1cc) when it is 0, and its enter (0xc87310) and exit (0xc874c0) keep that tick when a mirrored one is pending
// (0x1b70180 -> instance vt+0xe8 = 0x99b850: the record the client is applying names this state, READ), so the server's
// ticks, in the client's clock (nodes/gamespeed.go, runtime.Component.ClockOffset), are the client's.
//
// The single bit is sent. It is STUStatescriptStateUXFadePresenter's and says that the fade is on its way out: the mirror 0xad7050
// stores it at +0x470, the enter (0xad73d0) clears it, and the update (0xad76d0) sets it by itself once fade-in and hold are
// over, then fades out and ends the state. The runtime keeps no such flag and always sends 0, a fade that starts, so the
// client plays the whole fade by its own clock.
//
// The none+u16 is sent: its one class is STUStatescriptStateGenerateMoveToFollowFlightPath (the spectator camera's flight, 0D08
// n2), whose field m_index is the word +0xA4 of its mover-modifier block (+0x1C0) that its begin (0xD2E350) sets 0: the point
// of the path it heads for (INFERRED from the begin and the field's name; nodes.followFlightPath gives it).
var withheld = map[string]string{
	"two_bits":      "the delayed switch's side, which the runtime does not model: the client would take the false side",
	"stack_counter": "its stack sides: every state of it is client-only",
	"239B1E64":      "its value and flag, whose meaning is not read: every state of it is server-only",
	"63B7ADFD":      "its value and two bits, whose meaning is not read: every state of it is client-only",
}

// Encoder writes frames by what the client reads for each state class (the codec table).
type Encoder struct {
	Codecs *codecs.Table
	// FamilyOf, when not nil, answers Family: for tests that need the encoder as it was before a class got its
	// payload writer.
	FamilyOf func(class string) string
	// families is what Family answers for every class of the table, made once: the table does not change, and a capture asks
	// for every state on and every timer waiting, every frame. Read-only once made.
	families     map[string]string
	familiesOnce sync.Once
	// familyByID and stecByID are Family and Codecs.IsSTEC by class number (graph.ClassID) for the classes numbered when families was made.
	familyByID []string
	stecByID   []bool
}

// Family is the payload writer of a state class the server sends: its codec in the client's table, "unknown" when we
// have no writer for it (or the table has no verified layout) or the class is withheld.
func (e *Encoder) Family(class string) string {
	if e.FamilyOf != nil {
		return e.FamilyOf(class)
	}
	e.familiesOnce.Do(e.loadFamilies)
	if family, ok := e.families[class]; ok {
		return family
	}
	return "unknown" // the table does not name it
}

func (e *Encoder) loadFamilies() {
	e.families = map[string]string{}
	e.Codecs.EachClass(func(class string) { e.families[class] = e.familyInTable(class) })
	names := graph.ClassNames()
	e.familyByID, e.stecByID = make([]string, len(names)), make([]bool, len(names))
	for id, name := range names {
		family, ok := e.families[name]
		if !ok {
			family = "unknown"
		}
		e.familyByID[id], e.stecByID[id] = family, e.Codecs.IsSTEC(name)
	}
}

// FamilyOfNode is Family of a node's class.
func (e *Encoder) FamilyOfNode(n *graph.Node) string {
	if e.FamilyOf == nil {
		e.familiesOnce.Do(e.loadFamilies)
		if id := n.ClassID; id > 0 && int(id) < len(e.familyByID) {
			return e.familyByID[id]
		}
	}
	return e.Family(n.Class)
}

// STECOfNode is Codecs.IsSTEC of a node's class.
func (e *Encoder) STECOfNode(n *graph.Node) bool {
	if e.FamilyOf == nil {
		e.familiesOnce.Do(e.loadFamilies)
		if id := n.ClassID; id > 0 && int(id) < len(e.stecByID) {
			return e.stecByID[id]
		}
	}
	return e.Codecs.IsSTEC(n.Class)
}

func (e *Encoder) familyInTable(class string) string {
	kind := e.Writable(class)
	if _, ok := withheld[kind]; ok {
		return "unknown"
	}
	return kind
}

// Writable is the codec of a class the encoder can write, sent or withheld; "unknown" when it cannot.
func (e *Encoder) Writable(class string) string {
	item := e.Codecs.Codec(class)
	if item == nil || !item.Verified() || !hasWriter(item.Codec) {
		return "unknown"
	}
	return item.Codec
}

// Sendable reports whether a state of this class can go into an owner frame: one whose payload we cannot write only
// when it is off and not an StEC class (an StEC state carries its payload when it is off too).
func (e *Encoder) Sendable(class string, active bool) bool {
	return e.SendableAs(e.Family(class), class, active)
}

// SendableAs is Sendable for a caller that already holds the class's Family.
func (e *Encoder) SendableAs(family, class string, active bool) bool {
	return family != "unknown" || (!active && !e.Codecs.IsSTEC(class))
}

// writeSignedU16 is sign(1) then w_u16: instance ids and instance steps.
func writeSignedU16(out *bits.Writer, value int) {
	out.Bit(value < 0)
	out.WU16(uint64(abs(value)))
}

// writeSignedVar is sign(1) then w_var: the volley's times.
func writeSignedVar(out *bits.Writer, value int) {
	out.Bit(value < 0)
	out.VarB(uint64(abs(value)))
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// WriteCount is 0 / 1 0 / 1 1 0 / 1 1 1 + w_u16.
func WriteCount(out *bits.Writer, value int) {
	switch value {
	case 0:
		out.Bit(false)
	case 1:
		out.Bits(0b01, 2)
	case 2:
		out.Bits(0b011, 3)
	default:
		out.Bits(0b111, 3)
		out.WU16(uint64(value))
	}
}

// WriteMask is a mask over size entries.
func WriteMask(out *bits.Writer, size int, chosen map[int]bool) {
	if len(chosen) == 0 {
		writeEmptyMask(out, size)
		return
	}
	if size <= 8 {
		for index := 0; index < size; index++ {
			out.Bit(chosen[index])
		}
		return
	}
	groups := ((size - 1) >> 3) + 1
	present := make([]bool, groups)
	for g := range present {
		for index := 8 * g; index < min(size, 8*g+8); index++ {
			present[g] = present[g] || chosen[index]
		}
	}
	for _, flag := range present {
		out.Bit(flag)
	}
	for g := 0; g < groups; g++ {
		if present[g] {
			for index := 8 * g; index < min(size, 8*g+8); index++ {
				out.Bit(chosen[index])
			}
		}
	}
}

// writeEmptyMask is WriteMask with nothing chosen: a mask of up to 8 bits, or the groups' presence bits.
func writeEmptyMask(out *bits.Writer, size int) {
	if size > 8 {
		size = ((size - 1) >> 3) + 1
	}
	for range size {
		out.Bit(false)
	}
}

// writeMaskOf is WriteMask of a flag per index, chosen of them on.
func writeMaskOf(out *bits.Writer, set []bool, chosen int) {
	if chosen == 0 {
		writeEmptyMask(out, len(set))
		return
	}
	if len(set) <= 8 {
		for _, on := range set {
			out.Bit(on)
		}
		return
	}
	var present [32]bool // a group per 8 of up to 256; a longer mask has its own
	var groups []bool
	if n := ((len(set) - 1) >> 3) + 1; n <= len(present) {
		groups = present[:n]
	} else {
		groups = make([]bool, n)
	}
	for index, on := range set {
		if on {
			groups[index>>3] = true
		}
	}
	for _, flag := range groups {
		out.Bit(flag)
	}
	for g, flag := range groups {
		if flag {
			for _, on := range set[8*g : min(len(set), 8*g+8)] {
				out.Bit(on)
			}
		}
	}
}

func isInteger(v float64) bool { return !math.IsInf(v, 0) && !math.IsNaN(v) && v == math.Trunc(v) }

// ValueSendable reports whether WriteValue has a form for a variable's value: a map only when each key is one the client's
// 16-bit key holds (mapKey: a small int; an identifier's low word only in a Workshop parameter, ClientValue's form, the client
// keeping its own for every other identifier-keyed map: lineup.go) and none is 0 (writeMap's table has no empty slot), and no
// array or map that holds a value with no form. A frame leaves such a value out; the client keeps what its own graphs set.
func ValueSendable(value any) bool {
	switch v := value.(type) {
	case expr.Map:
		parameter := v.Get(expr.Asset{GUID: workshopValueKey}) != nil
		for _, item := range v.Items {
			if _, identifier := item.Key.(expr.Asset); identifier && !parameter {
				return false
			}
			if k, ok := mapKey(item.Key); !ok || k == 0 || !ValueSendable(item.Value) {
				return false
			}
		}
	case expr.Array:
		for _, item := range v {
			if !ValueSendable(item) {
				return false
			}
		}
	}
	return true
}

// WriteValue is a tagged value, in the smallest tag that keeps its type.
func WriteValue(out *bits.Writer, value any) error {
	switch v := value.(type) {
	case *expr.ClientText: // read as it is (not through STUConfigVarGetCGLogicValue, clientArg): the server's text
		return WriteValue(out, v.Text)
	case nil:
		out.Bits(15, 4)
		out.Bits(3, 3)
	case bool:
		out.Bits(0, 4)
		out.Bit(v)
	case int:
		writeInt(out, v)
	case float64:
		switch {
		case isInteger(v) && v >= 0 && v < 16:
			out.Bits(5, 4)
			out.Bits(uint64(v), 4)
		case isInteger(v) && v >= -128 && v < 128:
			out.Bits(6, 4)
			out.Signed(int64(v), 8)
		default:
			out.Bits(8, 4)
			out.Bits(uint64(f32bits(v)), 32)
		}
	case expr.Map:
		return writeMap(out, v)
	case expr.Array:
		out.Bits(15, 4)
		out.Bits(6, 3) // an array, its count only
		out.WU16(uint64(len(v)))
		out.Bit(false) // not keyed
		if len(v) > 0 {
			out.Bit(false) // every element tagged
			for _, item := range v {
				if err := WriteValue(out, item); err != nil {
					return err
				}
			}
		}
	case expr.Half4: // tag 15, sub-tag 0: four 16-bit words the reader stores as type 8 (0xD57DE0: type 8 set, then 4 x 16 bits)
		out.Bits(15, 4)
		out.Bits(0, 3)
		for _, half := range v {
			out.Bits(uint64(half), 16)
		}
	case expr.Color: // tag 15, sub-tag 1: 32 bits the reader hands the colour setter (0xD57DE0 case 0xd581ad -> 0xF67010)
		out.Bits(15, 4)
		out.Bits(1, 3)
		out.Bits(uint64(v), 32)
	case string:
		out.Bits(15, 4)
		out.Bits(2, 3)
		for _, b := range []byte(v) {
			out.Bits(uint64(b), 8)
		}
		out.Bits(0, 8)
	default:
		return writeObject(out, value)
	}
	return out.Err()
}

func writeInt(out *bits.Writer, value int) {
	switch {
	case value >= 0 && value < 16:
		out.Bits(1, 4)
		out.Bits(uint64(value), 4)
	case value >= -128 && value < 128:
		out.Bits(2, 4)
		out.Signed(int64(value), 8)
	case value >= -32768 && value < 32768:
		out.Bits(3, 4)
		out.Signed(int64(value), 16)
	default:
		out.Bits(4, 4)
		out.Signed(int64(value), 32)
	}
}

func writeObject(out *bits.Writer, value any) error {
	switch v := value.(type) {
	case expr.Asset:
		Asset(v.GUID).Write(out)
	case expr.Entity:
		out.Bits(13, 4)
		out.Bit(v.ID != 0)
		if v.ID != 0 {
			out.Bits(uint64(v.ID), 32)
		}
	case expr.Handle:
		out.Bits(14, 4)
		out.Bits(uint64(v.Kind&7), 3)
		out.VarB(uint64(v.Instance))
		out.WU16(uint64(v.State))
		out.WU16(uint64(v.Extra))
	case expr.Vec3:
		out.Bits(12, 4)
		parts := [3]float64{v.X, v.Y, v.Z}
		for _, part := range parts {
			out.Bit(part != 0)
		}
		for _, part := range parts {
			if part != 0 {
				out.Bits(uint64(f32bits(part)), 32)
			}
		}
	default:
		return errf("cannot send the value %v", value)
	}
	return out.Err()
}

// Binding is a state whose output a variable takes while it is active: a Stack entry.
type Binding struct {
	Instance int
	State    int // m_states index
	Slot     int
	Priority float64
	Above    bool
	// Dynamic is flag A (the entry's +0x29, read by 0xA0D4F0): the bound state's output changes with time, so the client's
	// resolver 0x1BA70B0 sets the variable's flag 0x2 and its readers (0x1BA30B0) resolve it again every frame. Clear,
	// the resolved copy (+0x60) is taken once and kept: the HUD's cooldown stayed at its full length (cd3, cvr lines
	// fl 0x992 -> 0x980 at the first confirmation, Practice Range 2026-10-31). Framed is the bit after it (+0x2A): set,
	// once a frame (the resolver's stamp +0xA4); clear, at every read.
	Dynamic bool
	Framed  bool
}

// WriteBindings is a variable's binding list. A state of the variable's own instance takes the short form (bit 0: the
// client takes the instance from the variable's bag, client routine); any other names its instance. place gives a bound
// state's number and its width: an owner frame's is its m_states index (graph +0x170), an H = 0 frame's its place in
// m_remoteSyncNodes (graph +0x174; 0xA0D4F0, the frame's byte +0x4C).
func WriteBindings(out *bits.Writer, bindings []Binding, own int, place func(instance, state int) (index, width int, ok bool)) error {
	WriteCount(out, len(bindings))
	for _, item := range bindings {
		WriteCount(out, 0) // no path
		if item.Instance == own {
			out.Bit(false)
		} else {
			out.Bit(true)
			writeSignedU16(out, item.Instance)
		}
		index, width, ok := place(item.Instance, item.State)
		if !ok {
			return errf("a binding names state %d of instance %d, which has no place for it", item.State, item.Instance)
		}
		out.Bits(uint64(index), width)
		if item.Slot != 0 {
			out.Bit(true)
			out.VarB(uint64(item.Slot))
		} else {
			out.Bit(false)
		}
		if item.Priority == 0 && item.Above {
			out.Bit(false) // weight 0, above
		} else {
			out.Bit(true)
			if isInteger(item.Priority) {
				out.Bit(true)
				out.Bit(item.Priority < 0)
				out.VarB(uint64(math.Abs(item.Priority)))
			} else {
				out.Bit(false)
				out.Bits(uint64(f32bits(item.Priority)), 32)
			}
			out.Bit(item.Above)
		}
		out.Bit(item.Dynamic) // flag A
		if item.Dynamic {
			out.Bit(item.Framed)
		}
	}
	return out.Err()
}

func sortedKeys[V any](m map[int]V) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

// writeMap is a map (type 13) as the client's container reader takes it (CODE 0xd57430, sub-tag 6 with the keyed bit): the count,
// keyed, the untagged bit (false: every value tagged), then the table's slots in order, the first one without and every later
// one with a presence bit, each a 16-bit key and a tagged value. The client keeps the slots as they come and looks a key up in
// them as an open-addressed table (0xf683e0: slot key % count, then the next slots until the key or an empty slot, key 0). The
// table goes full (count = items, placed by that probe), so slot 0 holds an item and no lookup meets an empty slot.
func writeMap(out *bits.Writer, m expr.Map) error {
	slots := mapSlots(m)
	if slots == nil {
		return errf("cannot send the map %v", m)
	}
	out.Bits(15, 4)
	out.Bits(6, 3)
	out.WU16(uint64(len(slots)))
	out.Bit(true) // keyed
	if len(slots) > 0 {
		out.Bit(false) // every value tagged
		for i, item := range slots {
			if i > 0 {
				out.Bit(true) // present
			}
			k, _ := mapKey(item.Key)
			out.Bits(uint64(k), 16)
			if err := WriteValue(out, item.Value); err != nil {
				return err
			}
		}
	}
	return out.Err()
}

// mapSlots places a map's items in a full open-addressed table (key % len, then the next free slot); nil for a key the wire
// cannot carry (mapKey) or a repeated one.
func mapSlots(m expr.Map) []expr.MapItem {
	n := len(m.Items)
	slots := make([]expr.MapItem, n)
	used := make([]bool, n)
	for _, item := range m.Items {
		k, ok := mapKey(item.Key)
		if !ok || k == 0 {
			return nil
		}
		i := int(k) % n
		for used[i] {
			if pk, _ := mapKey(slots[i].Key); pk == k {
				return nil
			}
			i = (i + 1) % n
		}
		slots[i], used[i] = item, true
	}
	return slots
}

// mapKey is the 16-bit wire key of a map key: an identifier's low word (the client compares the low 32 bits, 0xf683e0, and
// reads 16, 0xd57430), or a small int.
func mapKey(key expr.Value) (uint16, bool) {
	switch k := key.(type) {
	case expr.Asset:
		return uint16(k.GUID), k.GUID&0xFFFF == k.GUID&0xFFFFFFFF
	case int:
		return uint16(k), k >= 0 && k <= 0xFFFF
	}
	return 0, false
}
