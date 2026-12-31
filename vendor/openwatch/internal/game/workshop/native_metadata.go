// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"math"
	"slices"

	"openwatch/internal/jamcodec"
)

type NativeScript struct {
	Tree        *Tree                            `json:"tree"`
	Prepared    *PreparedProgram                 `json:"prepared,omitempty"`
	GlobalVars  map[int]string                   `json:"globalVars,omitempty"`
	PlayerVars  map[int]string                   `json:"playerVars,omitempty"`
	Subroutines map[int]string                   `json:"subroutines,omitempty"`
	Workshop    map[string]NativeWorkshopSetting `json:"workshop,omitempty"`
	// Canned are the texts of the built-in strings the rules name by index, so a match without the install's texts has them.
	Canned map[uint64]string `json:"canned,omitempty"`
	// Text reads a string of the install; CompileNative puts each built-in string it reads into Canned.
	Text func(guid uint64) (string, error) `json:"-"`
}

// maxSubroutines is the most subroutine slots a client sends (MEASURED: a live upload of 2026-12-21 has 100, so not 32).
const maxSubroutines = 128

type NativeWorkshopSettingKind int32

const (
	NativeWorkshopToggle NativeWorkshopSettingKind = 0
	NativeWorkshopNumber NativeWorkshopSettingKind = 2
	NativeWorkshopCombo  NativeWorkshopSettingKind = 3
	NativeWorkshopHero   NativeWorkshopSettingKind = 5
)

type NativeWorkshopSetting struct {
	Kind   NativeWorkshopSettingKind `json:"kind"`
	Number float32                   `json:"number,omitempty"`
	Hero   uint16                    `json:"hero,omitempty"`
}

// NativeScriptFromParts reads the declarations, settings and extensions (into tree) in a complete batch of 40806, 40905, or 24012 rows.
func NativeScriptFromParts(tree *Tree, rows []jamcodec.Message) (*NativeScript, error) {
	script := &NativeScript{Tree: tree}
	// 6CC0D0 and 6D11F0 append each name to its own array, including empty slots. B71110 and B70BD0 identify the arrays.
	declarations := [...]struct {
		field string
		limit int
		names *map[int]string
	}{
		{"+0x128", 128, &script.GlobalVars},
		{"+0x128", 128, &script.PlayerVars},
		{"+0x150", maxSubroutines, &script.Subroutines},
	}
	var slots [len(declarations)]int
	for i, row := range rows {
		kind, ok := jamcodec.Uint(row["+0x1D0"])
		if !ok && row["+0x1D0"] != nil {
			return nil, fmt.Errorf("workshop: malformed native row %d kind", i+1)
		}
		switch kind {
		case 0:
		case 1:
			return nil, fmt.Errorf("workshop: native row %d has unsupported rule data (kind 1)", i+1)
		case 2, 3, 4:
			decl := declarations[kind-2]
			slot := slots[kind-2]
			name, ok := jamcodec.MessageAt(row, decl.field)["+0x0"].(string)
			if !ok || slot >= decl.limit {
				return nil, fmt.Errorf("workshop: malformed native declaration kind %d at slot %d", kind, slot)
			}
			slots[kind-2]++
			if name != "" {
				if *decl.names == nil {
					*decl.names = make(map[int]string)
				}
				(*decl.names)[slot] = name
			}
		case 5:
			name, setting, err := nativeWorkshopSetting(jamcodec.MessageAt(row, "+0x178"))
			if err != nil {
				return nil, fmt.Errorf("workshop: native row %d: %w", i+1, err)
			}
			if _, ok := script.Workshop[name]; ok {
				return nil, fmt.Errorf("workshop: duplicate native setting %q", name)
			}
			if script.Workshop == nil {
				script.Workshop = make(map[string]NativeWorkshopSetting)
			}
			script.Workshop[name] = setting
		case 6:
			// B76720 writes the Workshop extensions, each once, into the array sent as kind 6 by 6D42D0.
			id, ok := jamcodec.Uint(row["+0x1C8"])
			if !ok || id == 0 || id > math.MaxUint32 {
				return nil, fmt.Errorf("workshop: native row %d has a malformed Workshop extension", i+1)
			}
			if slices.Contains(tree.Extensions, uint32(id)) {
				continue
			}
			if len(tree.Extensions) == maxExtensions {
				return nil, fmt.Errorf("workshop: more than %d Workshop extensions", maxExtensions)
			}
			tree.Extensions = append(tree.Extensions, uint32(id))
		default:
			return nil, fmt.Errorf("workshop: unknown native row %d kind %d", i+1, kind)
		}
	}
	return script, nil
}

func nativeWorkshopSetting(row jamcodec.Message) (string, NativeWorkshopSetting, error) {
	// B7B180 writes the setting name at +0x28 and the numeric override into the first float at +0x0.
	name := jamcodec.StringAt(row, "+0x28")
	if name == "" {
		return "", NativeWorkshopSetting{}, fmt.Errorf("native Workshop setting has no name")
	}
	kind, ok := jamcodec.Int(row["+0xC"])
	if !ok || kind < 0 || kind > math.MaxInt32 {
		return "", NativeWorkshopSetting{}, fmt.Errorf("native Workshop setting %q has an invalid kind", name)
	}
	setting := NativeWorkshopSetting{Kind: NativeWorkshopSettingKind(kind)}
	if setting.Kind == NativeWorkshopHero {
		heroes := jamcodec.ListAt(row, "+0x10")
		if len(heroes) == 1 {
			if hero, ok := jamcodec.Uint(heroes[0]); ok && hero > 0 && hero <= math.MaxUint16 {
				setting.Hero = uint16(hero)
				return name, setting, nil
			}
		}
		return "", NativeWorkshopSetting{}, fmt.Errorf("native Workshop setting %q needs a single hero ID", name)
	}
	number, ok := jamcodec.Float(jamcodec.MessageAt(row, "+0x0")["+0x0"])
	if !ok || math.IsNaN(number) || math.Abs(number) > math.MaxFloat32 {
		return "", NativeWorkshopSetting{}, fmt.Errorf("native Workshop setting %q has an invalid number", name)
	}
	switch setting.Kind {
	case NativeWorkshopToggle:
		if number != 0 && number != 1 {
			return "", NativeWorkshopSetting{}, fmt.Errorf("native Workshop setting %q has an invalid toggle value", name)
		}
	case NativeWorkshopNumber:
	case NativeWorkshopCombo:
		if number < 0 || number > math.MaxInt32 || number != math.Trunc(number) {
			return "", NativeWorkshopSetting{}, fmt.Errorf("native Workshop setting %q has an invalid combo index", name)
		}
	default:
		return "", NativeWorkshopSetting{}, fmt.Errorf("native Workshop setting %q has unsupported kind %d", name, kind)
	}
	setting.Number = float32(number)
	return name, setting, nil
}
