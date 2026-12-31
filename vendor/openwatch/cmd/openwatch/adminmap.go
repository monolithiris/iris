// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"openwatch/internal/game/mapinfo"
)

// formatMapReply writes the replies of map.objects, map.volumes and map.routes for a person: a line per object, box or route
// stop, with places as X,Y,Z that teleport and bot-teleport take as they are. Any other act is not formatted here.
func formatMapReply(act string, raw json.RawMessage) (string, bool) {
	var b strings.Builder
	switch act {
	case "map.objects":
		var r mapinfo.ObjectsReply
		if json.Unmarshal(raw, &r) != nil {
			return "", false
		}
		fmt.Fprintf(&b, "map %s: %d objects", r.Map, len(r.Objects))
		for _, o := range r.Objects {
			id := fmt.Sprintf("p%d", o.Placeable)
			if o.Entity != "" {
				id = o.Entity
			}
			fmt.Fprintf(&b, "\n%-8s %-12s %s  %s", o.Kind, id, mapPlace(o.Position), o.Label)
			if len(o.Teams) > 0 {
				fmt.Fprintf(&b, "  teams %s", mapInts(o.Teams))
			}
			if o.Modes != nil {
				fmt.Fprintf(&b, "  modes %s", strings.Join(*o.Modes, ","))
			}
		}
	case "map.volumes":
		var r mapinfo.VolumesReply
		if json.Unmarshal(raw, &r) != nil {
			return "", false
		}
		fmt.Fprintf(&b, "map %s: %d volumes", r.Map, len(r.Volumes))
		for _, v := range r.Volumes {
			hurt := fmt.Sprintf("amount %g", v.Amount)
			if v.Lethal {
				hurt = "lethal"
			}
			fmt.Fprintf(&b, "\nvolume p%-6d %s  %s  %d boxes", v.Placeable, v.Identifier, hurt, len(v.Boxes))
			for _, x := range v.Boxes {
				shape := x.Shape
				if shape == "" {
					shape = "box"
				}
				fmt.Fprintf(&b, "\n  %-8s centre %s  half %s", shape, mapPlace(x.Centre), mapPlace(x.Half))
			}
		}
	case "map.routes":
		var r mapinfo.RoutesReply
		if json.Unmarshal(raw, &r) != nil {
			return "", false
		}
		fmt.Fprintf(&b, "map %s: %d routes", r.Map, len(r.Routes))
		for _, rt := range r.Routes {
			fmt.Fprintf(&b, "\n%-8s p%-6d %d points", rt.Kind, rt.Placeable, len(rt.Points))
			if n := len(rt.Points); n > 0 {
				fmt.Fprintf(&b, "  from %s to %s", mapPlace(rt.Points[0]), mapPlace(rt.Points[n-1]))
			}
			for _, s := range rt.Stops {
				end := ""
				if s.End {
					end = " (end)"
				}
				fmt.Fprintf(&b, "\n  stop %-2s phase %d at %.1f m  %s  p%d%s", s.Letter, s.Phase, s.Distance, mapPlace(s.Position), s.Placeable, end)
			}
		}
	default:
		return "", false
	}
	return b.String(), true
}

// place writes a point as X,Y,Z to the centimetre, as teleport takes it.
func mapPlace(p [3]float64) string { return fmt.Sprintf("%.2f,%.2f,%.2f", p[0], p[1], p[2]) }

func mapInts(v []int) string {
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = fmt.Sprint(n)
	}
	return strings.Join(parts, ",")
}
