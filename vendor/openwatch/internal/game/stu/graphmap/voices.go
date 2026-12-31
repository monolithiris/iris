// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// The voice data of comms.go. A voice set (05F) is read as a list of lines, each the list [key, stimulus, weight, rank, flags, criteria,
// length in ms], and a stimulus (078) as a record; internal/game/comms reads both forms.
const (
	TypeVoiceSet      = 0x7A0 // 05F
	voiceComponent    = "STUVoiceSetComponent"
	voiceDefinition   = "m_voiceDefinition"
	voiceKeys         = "m_voiceLineGuids"
	voiceInstances    = "m_voiceLineInstances"
	voiceRuntime      = "m_voiceLineRuntime"
	voiceCriteriaRoot = stuname.STUCriteriaContainer_Embed
)

// A line's flags, and below them the kinds of the criteria by class: the numbers are those of the package comms.
const (
	lineCriteria     = 1
	lineConversation = 2
	lineResourceKey  = 4
	lineInactive     = 8
)

var criteriaKinds = map[string]int{
	stuname.STUCriteria_XOfY: 1, "STUCriteria_Statescript": 2, "STUCriteria_Team": 3, "STUCriteria_OnMap": 4,
	stuname.STUCriteria_SubjectMatter: 5, "STUCriteria_SubjectMatterIsGender": 6}

// voiceSetOf is the voice set the definition's STUVoiceSetComponent names, 0 for none.
func (v *view) voiceSetOf() uint64 { return v.ref(v.component(voiceComponent), voiceDefinition) }

// SpeakerSet is the voice set a definition's STUVoiceSetComponent names, 0 for none.
func (m *Mapper) SpeakerSet(src Source, definition uint64) (uint64, error) {
	doc, err := m.decode(src, definition)
	if err != nil || len(doc.Instances) == 0 {
		return 0, err
	}
	return m.newView(doc).voiceSetOf(), nil
}

// ThemeSet is the set a body worn with the skin theme (0A6) speaks with in place of set: the theme's m_runtimeOverrides entry
// for it (voiceOverrides); set itself when the theme replaces none, or for theme 0. The client's voice component resolves its
// definition's set through the entity's GUID remap before it holds it.
func (m *Mapper) ThemeSet(src Source, theme, set uint64) uint64 {
	if theme == 0 {
		return set
	}
	doc, err := m.decode(src, theme)
	if err != nil || len(doc.Instances) == 0 {
		return set
	}
	v := m.newView(doc)
	overrides, _ := v.field(doc.Instances[0], "m_runtimeOverrides").(stu.HashMap)
	for _, e := range overrides {
		if e.Key == set && e.Value != nil {
			if to := toUint(v.field(e.Value, "m_overrideAssetGUID")); to != 0 {
				return to
			}
		}
	}
	return set
}

// SetLines are a voice set's line keys by stimulus, in the set's order: what the client looks a 27500's line up in, the
// speaker's own set, which the end-to-end check holds what the server sent against.
func (m *Mapper) SetLines(src Source, set uint64) (map[uint64][]uint64, error) {
	lines, err := m.voiceSet(src, set)
	if err != nil {
		return nil, err
	}
	keys := map[uint64][]uint64{}
	for _, line := range lines {
		cells := line.([]any)
		stimulus := cells[1].(uint64)
		keys[stimulus] = append(keys[stimulus], cells[0].(uint64))
	}
	return keys, nil
}

// setGender is a voice set's m_gender (STUVoiceDefinitionGender; 0 when it does not read). The client answers an entity's
// gender with its voice component's, which is STUVoiceSet's
// m_gender offset: HYPOTHESIS that the component holds its set's.
func (m *Mapper) setGender(src Source, set uint64) int {
	doc, err := m.decode(src, set)
	if err != nil || len(doc.Instances) == 0 {
		return 0
	}
	return int(m.newView(doc).number(doc.Instances[0], "m_gender", 0))
}

// voiceSet is a voice set's lines in their order. Line i has the key i of m_voiceLineGuids; its stimulus, its m_weight (1 when absent)
// and its rank (m_criteriaCountOffset) come from the line's runtime. The flags say that it has criteria, that its
// m_voiceConversations is not empty, that it names a resource key, and that its m_active is 0.
func (m *Mapper) voiceSet(src Source, guid uint64) ([]any, error) {
	doc, err := m.decode(src, guid)
	if err != nil {
		return nil, err
	}
	if len(doc.Instances) == 0 {
		return nil, fmt.Errorf("no instance")
	}
	v, root := m.newView(doc), doc.Instances[0]
	keys, instances := v.list(root, voiceKeys), v.list(root, voiceInstances)
	if len(keys) != len(instances) {
		return nil, fmt.Errorf("%d lines and %d keys", len(instances), len(keys))
	}
	lines := make([]any, 0, len(keys))
	for i, k := range keys {
		inst := asInstance(instances[i])
		runtime := v.instance(inst, voiceRuntime)
		if runtime == nil {
			return nil, fmt.Errorf("a line without %s", voiceRuntime)
		}
		flags := 0
		if v.instance(runtime, "m_criteria") != nil {
			flags |= lineCriteria
		}
		if len(v.list(runtime, stuname.M_voiceConversations)) > 0 {
			flags |= lineConversation
		}
		if v.ref(inst, "m_resourceKey") != 0 {
			flags |= lineResourceKey
		}
		if v.number(runtime, "m_active", 1) == 0 {
			flags |= lineInactive
		}
		lines = append(lines, []any{toUint(k), v.ref(runtime, "m_stimulus"), v.number(runtime, "m_weight", 1),
			int(v.number(runtime, stuname.M_criteriaCountOffset, 0)), flags, v.criteria(v.instance(runtime, "m_criteria")), v.lineMS(inst)})
	}
	return lines, nil
}

// stimulus is a voice stimulus's record: the identifiers its STUCriteria_Statescript criteria name, in the asset's order and each once;
// all its criteria as a tree; its priority (50 when absent); its chance (m_probabilityRandomChance, 1 when absent); the shortest and
// the longest wait in seconds before it speaks again (m_coolDownInSecMin and Max); and whether that wait is the team's
// (m_coolDownIsGlobal).
func (m *Mapper) stimulus(src Source, guid uint64) (Object, error) {
	doc, err := m.decode(src, guid)
	if err != nil {
		return nil, err
	}
	if len(doc.Instances) == 0 {
		return nil, fmt.Errorf("no instance")
	}
	v, root := m.newView(doc), doc.Instances[0]
	criteria := []any{}
	seen := map[uint64]bool{}
	for _, inst := range doc.Instances {
		if inst == nil || inst.Class == nil || inst.Class.Name != "STUCriteria_Statescript" {
			continue
		}
		if id := v.ref(inst, "m_identifier"); id != 0 && !seen[id] {
			seen[id] = true
			criteria = append(criteria, guidText(id))
		}
	}
	return Object{
		"criteria": criteria,
		"tree":     v.criteria(v.instance(root, "m_criteria")),
		"priority": int(v.number(root, "m_priority", 50)),
		"chance":   v.number(root, stuname.M_probabilityRandomChance, 1),
		"cooldown": []any{v.number(root, stuname.M_coolDownInSecMin, 0), v.number(root, stuname.M_coolDownInSecMax, 0)},
		"per_team": int(v.number(root, stuname.M_coolDownIsGlobal, 0)),
	}, nil
}

// criteria is a criterion as internal/game/comms reads it, nil for none or for one of no known class: {"k": its kind, "w": its
// m_requiredCount (1 when absent)}, and "u": 1 when m_notActive is set. The other keys are the kind's:
//   - 1: "c", a list of criteria, and "n" (m_amount), how many of them have to hold;
//   - 2: "id", a statescript identifier;
//   - 3: "team";
//   - 4: "map";
//   - 5: "hero", from m_subjectMatter;
//   - 6: "gender".
//
// Kind 0 is any other class. A container stands for the criterion it holds.
func (v *view) criteria(inst *stu.Instance) any {
	if inst == nil || inst.Class == nil {
		return nil
	}
	if inst.Class.Name == voiceCriteriaRoot {
		return v.criteria(v.instance(inst, "m_criteria"))
	}
	kind := criteriaKinds[inst.Class.Name]
	node := Object{"k": kind, "w": int(v.number(inst, stuname.M_requiredCount, 1))}
	if v.number(inst, stuname.M_notActive, 0) != 0 {
		node["u"] = 1
	}
	switch kind {
	case 1:
		node["n"] = int(v.number(inst, "m_amount", 0))
		children := []any{}
		for _, c := range v.list(inst, "m_criteria") {
			child, _ := c.(*stu.Instance)
			children = append(children, v.criteria(child))
		}
		node["c"] = children
	case 2:
		node["id"] = guidText(v.ref(inst, "m_identifier"))
	case 3:
		node["team"] = int(v.number(inst, "m_team", 0))
	case 4:
		node["map"] = guidText(v.ref(inst, "m_map"))
	case 5:
		node["hero"] = guidText(v.ref(inst, stuname.M_subjectMatter))
	case 6:
		node["gender"] = int(v.number(inst, "m_gender", 0))
	}
	return node
}

// toUint is a decoded integer or an asset reference's GUID as a uint64; 0 for anything else.
func toUint(x any) uint64 {
	switch t := x.(type) {
	case uint64:
		return t
	case int64:
		return uint64(t)
	case int:
		return uint64(t)
	case stu.AssetRef:
		return t.GUID
	}
	return 0
}

// lineMS is a voice line's length in ms (the comms table's seventh cell, comms.Line.Seconds): m_duration of the entry of the
// line's sounds m_audioLocalizationRuntime.m_localeDurations that names no locale (m_locale 0), 0 for none. From main (tools/extract_game_comms.py
// line_length); a VoiceLine state lasts that long (nodes.voiceLine).
func (v *view) lineMS(inst *stu.Instance) int {
	sounds := v.instance(inst, stuname.M_audioLocalizationRuntime)
	for _, e := range v.list(sounds, stuname.M_localeDurations) {
		entry, _ := e.(*stu.Instance)
		if entry == nil || toFloat(v.fieldValue(entry, "m_locale"), 0) != 0 {
			continue
		}
		return int(v.number(entry, stuname.M_duration_2B98273A, 0))
	}
	return 0
}
