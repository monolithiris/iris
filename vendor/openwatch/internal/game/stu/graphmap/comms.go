// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"fmt"
	"sort"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// The assets of the communication tables but for the voice sets and stimuli (voices.go): the wheel's options (096), and the unlocks
// (0A5) the emotes and voice lines come from.
const (
	effectVoiceChunk  = "ECVS"
	emoteUnlock       = "STUUnlock_Emote"
	optionCategory    = stuname.STUConfigVarEnumeration
	optionClass       = stuname.STUInputLogicalButton
	targetTagClass    = "STUTargetTagComponent"
	targetTagListName = "m_targetTags"
	typeOption        = 0x096
	typeUnlock        = 0x0A5
	voiceLineEffect   = stuname.M_voiceLineStimulusEffect
	voiceLineUnlock   = "STUUnlock_VoiceLine"
)

// Comms is the data behind the wheel, the emotes and the voice lines, ids and numbers only, in the form internal/game/comms parses
// (comms.Parse): the graph data's section "comms".
//   - "options": each asset of type 096 and class STUInputLogicalButton: "button" is its m_logicalButton, "categories" the m_id of
//     each typed identifier of its m_categories in the asset's order, empty ones left out;
//   - "emotes" and "blend_sets": each emote unlock's (0A5, STUUnlock_Emote) animation alias, m_emote, and its blend-tree set,
//     m_emoteBlendTreeSet;
//   - "unlocks": each voice-line unlock's (0A5, STUUnlock_VoiceLine) voice stimulus, which its effect names
//     (m_voiceLineStimulusEffect, effectStimulus);
//   - "unlock_tags": every unlock (0A5, any STUUnlock) whose m_targetTags (STUUnlock +0x98) lists a tag, and that list, which
//     STUConfigVarDoesUnlockHaveTag tests (client 0xCEB4D0: the unlock's +0x98 entries against the config var's tag);
//   - "bodies": the voice set of every entity definition of the install whose STUVoiceSetComponent names one: the playable bodies,
//     the announcer (the game mode's entity) and the map objects that speak are among them;
//   - "tags": the target tags of every entity definition that has them (targetTags of models.go: the playable bodies', the
//     made entities' and the pets'), which the entity filters' tag lists and the target searches test;
//   - "sets" and "stimuli": the lines of every set "bodies" names, of the sets graphs put on bodies (graphVoiceSets) and of the
//     skin themes' replacement sets, and the stimuli those lines name (voices.go);
//   - "genders": each of those sets' m_gender (setGender), the gender a line's STUCriteria_SubjectMatterIsGender asks of its
//     subject;
//   - "voice_overrides": skin theme -> a hero's set -> the theme's (voiceOverrides);
//   - "conversations": stimulus -> the conversations (0D0) the kept lines name (conversation).
//
// bodies are the playable ones. A voice set of theirs that does not read is an error, for that hero would be silent; another
// speaker's is an issue, and the speaker is left out.
//
// The reading of the options, the unlocks and the effects' ECVS chunk comes from LeSqueed (upstream PR 63, BuildComms). Sets, stimuli
// and criteria are read in voices.go; which set and tags a body has comes from its definition's component map, as the rest of a
// definition does.
func (m *Mapper) Comms(src Source, bodies map[uint64]bool) (Object, []string, error) {
	var issues []string
	options := Object{}
	for _, g := range src.OfType(StoredType(typeOption)) {
		doc, err := m.decode(src, g)
		if err != nil || len(doc.Instances) == 0 || doc.Instances[0].Class == nil || doc.Instances[0].Class.Name != optionClass {
			continue
		}
		v := m.newView(doc)
		root := doc.Instances[0]
		button := v.number(root, "m_logicalButton", -1)
		if button < 0 {
			issues = append(issues, fmt.Sprintf("wheel option %016X: m_logicalButton is not a number", g))
			continue
		}
		categories := []any{}
		for _, item := range v.list(root, "m_categories") {
			typed := v.instance(asInstance(item), "m_value")
			if typed == nil || typed.Class == nil || typed.Class.Name != optionCategory {
				return nil, nil, fmt.Errorf("wheel option %016X: an element of m_categories is not a typed identifier", g)
			}
			if id := v.ref(typed, "m_id"); id != 0 {
				categories = append(categories, guidText(id))
			}
		}
		options[guidText(g)] = Object{"button": int(button), "categories": categories}
	}
	emotes, blendSets, unlocks, unlockTags := Object{}, Object{}, Object{}, Object{}
	for _, g := range src.OfType(StoredType(typeUnlock)) {
		doc, err := m.decode(src, g)
		if err != nil || len(doc.Instances) == 0 || doc.Instances[0].Class == nil {
			continue
		}
		v := m.newView(doc)
		root := doc.Instances[0]
		var listed []uint64
		for _, item := range v.list(root, targetTagListName) {
			if ref, ok := item.(stu.AssetRef); ok && ref.GUID != 0 {
				listed = append(listed, ref.GUID)
			}
		}
		if len(listed) > 0 {
			unlockTags[guidText(g)] = identifiers(listed)
		}
		switch root.Class.Name {
		case emoteUnlock:
			alias := v.ref(root, "m_emote")
			if alias == 0 {
				issues = append(issues, fmt.Sprintf("emote unlock %016X names no m_emote", g))
				continue
			}
			emotes[guidText(g)] = guidText(alias)
			if set := v.ref(root, "m_emoteBlendTreeSet"); set != 0 {
				blendSets[guidText(g)] = guidText(set)
			}
		case voiceLineUnlock:
			stimulus, err := effectStimulus(src, v.ref(root, voiceLineEffect))
			if err != nil {
				issues = append(issues, fmt.Sprintf("voice-line unlock %016X: %v", g, err))
				continue
			}
			unlocks[guidText(g)] = guidText(stimulus)
		}
	}

	speakers := map[uint64]uint64{} // definition -> its voice set
	tags := Object{}
	defs := src.OfType(TypeEntity)
	sort.Slice(defs, func(i, j int) bool { return defs[i] < defs[j] })
	for _, g := range defs {
		doc, err := m.decode(src, g)
		if err != nil || len(doc.Instances) == 0 {
			continue
		}
		v := m.newView(doc)
		if set := v.voiceSetOf(); set != 0 {
			speakers[g] = set
		}
		// every definition's target tags, the made entities' and the pets' with the bodies', after LeSqueed's vm-casc-parser
		// commit 354504ce (MEASURED there: 328 definitions have the component, 12 with the barrier tag 0x3A)
		if carried := v.targetTags(); len(carried) > 0 {
			tags[guidText(g)] = identifiers(carried)
		}
	}
	setOwners := map[uint64][]uint64{} // voice set -> the definitions that speak from it
	for definition, set := range speakers {
		setOwners[set] = append(setOwners[set], definition)
	}
	wanted := map[uint64]bool{}
	for set := range setOwners {
		wanted[set] = true
	}
	for _, set := range graphVoiceSets {
		wanted[set] = true
	}
	overrides := Object{}
	for theme, by := range m.voiceOverrides(src, setOwners) {
		o := Object{}
		for from, to := range by {
			o[guidText(from)] = guidText(to)
			wanted[to] = true
		}
		overrides[guidText(theme)] = o
	}
	order := make([]uint64, 0, len(wanted))
	for set := range wanted {
		order = append(order, set)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	sets, genders := Object{}, Object{}
	stimuli := map[uint64]bool{}
	convs := map[uint64]bool{}
	for _, set := range order {
		lines, err := m.voiceSet(src, set)
		if err != nil {
			for _, definition := range setOwners[set] {
				if bodies[definition] {
					return nil, nil, fmt.Errorf("the voice set %016X of the playable body %016X: %w", set, definition, err)
				}
				delete(speakers, definition)
			}
			issues = append(issues, fmt.Sprintf("voice set %016X: %v", set, err))
			continue
		}
		m.lineConversations(src, set, convs)
		for _, line := range lines {
			cells := line.([]any)
			key, stimulus := cells[0].(uint64), cells[1].(uint64)
			if stimulus != 0 {
				stimuli[stimulus] = true
			}
			cells[0], cells[1] = guidText(key), guidText(stimulus)
		}
		sets[guidText(set)] = lines
		if g := m.setGender(src, set); g != 0 {
			genders[guidText(set)] = g
		}
	}
	records := Object{}
	for _, s := range sortedKeys(stimuli) {
		rec, err := m.stimulus(src, s)
		if err != nil {
			issues = append(issues, fmt.Sprintf("voice stimulus %016X: %v", s, err))
			continue
		}
		records[guidText(s)] = rec
	}
	conversations := map[string][]any{}
	for _, c := range sortedKeys(convs) {
		stimulus, o, err := m.conversation(src, c)
		if err != nil {
			issues = append(issues, fmt.Sprintf("conversation %016X: %v", c, err))
			continue
		}
		conversations[guidText(stimulus)] = append(conversations[guidText(stimulus)], o)
	}
	named := Object{}
	for definition, set := range speakers {
		named[guidText(definition)] = guidText(set)
	}
	return Object{"options": options, "emotes": emotes, "blend_sets": blendSets, "unlocks": unlocks, "unlock_tags": unlockTags, "bodies": named,
		"tags": tags, "sets": sets, "genders": genders, "stimuli": records, "voice_overrides": overrides, "conversations": conversations}, issues, nil
}

// voiceOverrides are the skin themes (0A6) whose runtime overrides put another voice set in place of one of the sets: theme ->
// set -> its replacement. A theme that does not decode overrides none.
func (m *Mapper) voiceOverrides(src Source, sets map[uint64][]uint64) map[uint64]map[uint64]uint64 {
	out := map[uint64]map[uint64]uint64{}
	for _, g := range src.OfType(StoredType(0x0A6)) {
		doc, err := m.decode(src, g)
		if err != nil || len(doc.Instances) == 0 {
			continue
		}
		v := m.newView(doc)
		overrides, _ := v.field(doc.Instances[0], "m_runtimeOverrides").(stu.HashMap)
		for _, e := range overrides {
			if sets[e.Key] == nil || e.Value == nil {
				continue
			}
			to := toUint(v.field(e.Value, stuname.M_overrideAssetGUID))
			if to == 0 || to == e.Key {
				continue
			}
			if out[g] == nil {
				out[g] = map[uint64]uint64{}
			}
			out[g][e.Key] = to
		}
	}
	return out
}

// graphVoiceSets are overrides used by the Archives body graphs, by the stadium announcers
// of mode graph 0xF9D (positions 257, 258 and 279) and by the narrator of Junkenstein's Revenge (0xC8C n240).
var graphVoiceSets = []uint64{
	guidname.VoiceSetReyes, guidname.VoiceSetUprising, guidname.VoiceSetSetDressing,
	0x07A0000000000138, 0x07A0000000000175, 0x07A00000000001BA,
	0x07A000000000013B,
}

// conversation is a conversation's stimulus and its record: {"conversation", "weight", "tree" (its m_criteria), "lines": the
// line keys in the order of their m_lineNumber}. Each line is said by the speaker whose set holds its key (Retribution's banter:
// 0x0D0...194, stimulus 0x971, four lines of four sets).
func (m *Mapper) conversation(src Source, guid uint64) (uint64, Object, error) {
	doc, err := m.decode(src, guid)
	if err != nil {
		return 0, nil, err
	}
	if len(doc.Instances) == 0 {
		return 0, nil, fmt.Errorf("no instance")
	}
	v := m.newView(doc)
	root := doc.Instances[0]
	type step struct {
		order float64
		key   uint64
	}
	var steps []step
	for _, item := range v.list(root, stuname.M_voiceConversationLines) {
		line := asInstance(item)
		steps = append(steps, step{v.number(line, stuname.M_lineNumber, 0), v.ref(line, stuname.M_line)})
	}
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].order < steps[j].order })
	keys := []any{}
	for _, st := range steps {
		keys = append(keys, guidText(st.key))
	}
	return v.ref(root, "m_stimulus"), Object{"conversation": guidText(guid), "weight": v.number(root, "m_weight", 1),
		"tree": v.criteria(v.instance(root, "m_criteria")), "lines": keys}, nil
}

// lineConversations adds the conversations a set's lines name (m_voiceConversations) to convs.
func (m *Mapper) lineConversations(src Source, set uint64, convs map[uint64]bool) {
	doc, err := m.decode(src, set)
	if err != nil || len(doc.Instances) == 0 {
		return
	}
	v := m.newView(doc)
	for _, item := range v.list(doc.Instances[0], voiceInstances) {
		runtime := v.instance(asInstance(item), voiceRuntime)
		if runtime == nil {
			continue
		}
		for _, c := range v.list(runtime, stuname.M_voiceConversations) {
			if r, ok := c.(stu.AssetRef); ok && r.GUID != 0 {
				convs[r.GUID] = true
			}
		}
	}
}

func sortedKeys(m map[uint64]bool) []uint64 {
	out := make([]uint64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// targetTags are the target tags a definition gives its entities (its STUTargetTagComponent's m_targetTags), nil for one without the
// component.
func (v *view) targetTags() []uint64 {
	var tags []uint64
	for _, item := range v.list(v.component(targetTagClass), targetTagListName) {
		if ref, ok := item.(stu.AssetRef); ok && ref.GUID != 0 {
			tags = append(tags, ref.GUID)
		}
	}
	return tags
}

// effectStimulus is the voice stimulus an effect (file type 00D) plays: the first eight bytes of its first ECVS chunk that has as many.
func effectStimulus(src Source, effect uint64) (uint64, error) {
	if effect == 0 {
		return 0, fmt.Errorf("no %s", voiceLineEffect)
	}
	blob, err := src.Open(effect)
	if err != nil {
		return 0, fmt.Errorf("its effect %016X: %w", effect, err)
	}
	payloads, err := chunkPayloads(blob, effectVoiceChunk)
	if err != nil {
		return 0, fmt.Errorf("its effect %016X: %w", effect, err)
	}
	for _, payload := range payloads {
		if len(payload) >= 8 {
			if stimulus := binary.LittleEndian.Uint64(payload); stimulus != 0 {
				return stimulus, nil
			}
			break
		}
	}
	return 0, fmt.Errorf("its effect %016X names no voice stimulus", effect)
}

// chunkPayloads are the payloads of a chunked file's chunks of one name, depth first: after the file's 16-byte header
// each chunk is an id (its four letters reversed), its size with its children, its own data's size and two u16, then
// its data and its children.
func chunkPayloads(blob []byte, name string) ([][]byte, error) {
	var found [][]byte
	var walk func(at, end int) error
	walk = func(at, end int) error {
		for at+16 <= end {
			id := binary.LittleEndian.Uint32(blob[at:])
			size := int(int32(binary.LittleEndian.Uint32(blob[at+4:])))
			dataSize := int(int32(binary.LittleEndian.Uint32(blob[at+8:])))
			body := at + 16
			if size < dataSize || dataSize < 0 || body+size > end {
				return fmt.Errorf("a chunk at %d runs past its parent", at)
			}
			if string([]byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)}) == name {
				found = append(found, blob[body:body+dataSize])
			}
			if err := walk(body+dataSize, body+size); err != nil {
				return err
			}
			at = body + size
		}
		return nil
	}
	if len(blob) < 16 {
		return nil, fmt.Errorf("a chunked file shorter than its header")
	}
	return found, walk(16, len(blob))
}
