// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
)

// mapBarredAt is where a map's 002 asset holds the height of the client's query (barred.Height): the map's load
// copies the world record from the asset at +0xF0 and the query reads the record's +0x114.
const mapBarredAt = 0xF0 + 0x114

const (
	TypeMapHeader = 0x790 // 09F: a map's header
	TypeText      = 0xDE0 // 07C: a text: two header bytes, the text in UTF-8 and a zero
)

// MapNames are what the install's map headers (STUMapHeader, 09F) name each map by, by map GUID (the 0x08... one): "event", the text
// of a header's m_overrideName ("Hanamura (Winter)", where its m_displayName is the base map's "Hanamura"), and "file", its
// m_mapName, the map's path in the game's sources ("Maps\London\London - Kings Row - Archives"). A header that names neither gives
// none, and a text the install does not hold is left out.
func (m *Mapper) MapNames(src Source) (Object, []string) {
	out := Object{}
	var issues []string
	headers := src.OfType(TypeMapHeader)
	sort.Slice(headers, func(i, j int) bool { return headers[i] < headers[j] })
	for _, h := range headers {
		doc, err := m.decode(src, h)
		if err != nil || len(doc.Instances) == 0 {
			issues = append(issues, fmt.Sprintf("map header %016X: %v", h, err))
			continue
		}
		v := m.newView(doc)
		head := doc.Instances[0]
		mapGUID := v.ref(head, "m_map")
		if mapGUID == 0 {
			continue
		}
		rec := Object{}
		if name := text(src, v.ref(head, "m_overrideName")); name != "" {
			rec["event"] = name
		}
		if file, _ := v.field(head, "m_mapName").(string); file != "" {
			rec["file"] = file
		}
		if raw, err := src.Open(mapGUID); err == nil && len(raw) >= mapBarredAt+4 {
			rec["barred"] = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[mapBarredAt:])))
		}
		if len(rec) > 0 {
			out[guidText(mapGUID)] = rec
		}
	}
	return out, issues
}

// MapMusic is the asset each map header (STUMapHeader, 09F) names in m_musicTease, by the header's GUID: what the client's
// STUConfigVarGetMapTease answers for a map (makes the header's GUID from the map's index, loads it as an STUMapHeader and reads
// the asset at +0x80, m_musicTease's reference). A header without one is left out.
func (m *Mapper) MapMusic(src Source) (map[string]string, []string) {
	out := map[string]string{}
	var issues []string
	for _, h := range src.OfType(TypeMapHeader) {
		doc, err := m.decode(src, h)
		if err != nil || len(doc.Instances) == 0 {
			issues = append(issues, fmt.Sprintf("map header %016X: %v", h, err))
			continue
		}
		if music := m.newView(doc).ref(doc.Instances[0], "m_musicTease"); music != 0 {
			out[guidText(h)] = guidText(music)
		}
	}
	return out, issues
}

// text is a text asset's text; "" when it is not one or the install does not hold it.
func text(src Source, g uint64) string {
	if g == 0 || g>>48 != TypeText {
		return ""
	}
	raw, err := src.Open(g)
	if err != nil || len(raw) < 2 {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(raw[2:]), "\x00"))
}
