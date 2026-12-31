// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"sort"
	"strconv"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/props"
)

// AimSheets are the aim sheets every set's aim grids pose a body with (animset.Set.AimClips: the clips an item with an aim
// node lists beyond its tree's own), by clip file GUID, so a server without an install poses an aimed bone as one with it
// (aimsheet.Reader; Reinhardt's barrier hold, set 0x44 item 119, poses his bone 0x8C by 0x94D). Each sheet is the clip's frame
// count (props.SheetOf) and, by bone, only its rows (props.Sheet.Rows: the straight-ahead frames, the only ones Sheet.At blends;
// a bone without rows is never posed by the sheet): each row's frame number and the bone's local translation and rotation there. A clip of one frame is
// no sheet and is left out, as aimsheet leaves it out. Then each set keeps its items' lists (Tree.Listed) only for the items
// that hold an aim node (animset.Set.KeepAimListed): the rest are never read.
func AimSheets(src Source, sets map[string]*animset.Set) (Object, []string) {
	clips := map[uint64]bool{}
	for _, s := range sets {
		for _, c := range s.AimClips() {
			clips[props.ClipGUID(c)] = true
		}
	}
	files := make([]uint64, 0, len(clips))
	for c := range clips {
		files = append(files, c)
	}
	sort.Slice(files, func(i, j int) bool { return files[i] < files[j] })
	out := Object{}
	var issues []string
	for _, file := range files {
		raw, err := src.Open(file)
		var clip *props.Clip
		if err == nil {
			clip, err = props.ReadClip(raw)
		}
		if err != nil {
			issues = append(issues, fmt.Sprintf("aim clip %016X: %v", file, err))
			continue
		}
		sheet := props.SheetOf(clip)
		if len(sheet.Frames) <= 1 {
			continue
		}
		byBone := Object{}
		for bone := range sheet.Bones() {
			var kept []any
			rows := sheet.Rows(bone)
			for _, r := range rows { // every row: dropping repeats reorders rows of equal pitch, and At then differs in the last bits
				p := sheet.Frames[r.Frame][bone]
				row := Object{"f": r.Frame}
				if p.HasPosition {
					row["p"] = vecValue(p.Position)
				}
				row["q"] = []any{float32Value(p.Rotation[0]), float32Value(p.Rotation[1]), float32Value(p.Rotation[2]), float32Value(p.Rotation[3])}
				kept = append(kept, row)
			}
			if len(kept) > 0 {
				byBone[strconv.FormatUint(uint64(bone), 10)] = kept
			}
		}
		if len(byBone) == 0 {
			continue
		}
		out[guidText(file)] = Object{"frames": len(sheet.Frames), "rows": byBone}
	}
	for _, s := range sets {
		s.KeepAimListed()
	}
	return out, issues
}
