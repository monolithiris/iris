// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package catalog is what the lobby knows about the game's content: loot box types, items, the client's unlock
// and preload lists, events, maps, heroes and regions. Each file is one kind of content.
package catalog

import "fmt"

// BoxType describes one loot box type supported by the client.
type BoxType struct {
	ID       int
	Name     string // the official name
	Label    string // a short name
	Event    int    // event pool the box draws from: 0 base items, 1-6 the seasonal events
	Legend   bool   // always contains a legendary item
	Starter  int    // how many a new profile starts with
	HeroName string // a hero's box: its items are that hero's own (credits can drop too)
}

// BoxTypes lists the box types in the order new profiles are given them.
var BoxTypes = []BoxType{
	{ID: 0, Name: "Standard", Label: "Standard", Starter: 50},
	{ID: 1, Name: "Summer Games", Label: "Summer Games", Event: 1, Starter: 10},
	{ID: 2, Name: "Halloween Terror", Label: "Halloween", Event: 2, Starter: 10},
	{ID: 3, Name: "Winter Wonderland", Label: "Winter Wonderland", Event: 3, Starter: 10},
	{ID: 4, Name: "Lunar New Year", Label: "Lunar New Year", Event: 4, Starter: 10},
	{ID: 5, Name: "Archives", Label: "Archives", Event: 5, Starter: 10},
	{ID: 6, Name: "Anniversary", Label: "Anniversary", Event: 6, Starter: 10},
	{ID: 7, Name: "Golden", Label: "Golden", Legend: true, Starter: 10},
	{ID: 9, Name: "Legendary Anniversary", Label: "Legendary Anniversary", Event: 6, Legend: true, Starter: 10},
	{ID: 10, Name: "Wrecking Ball", Label: "Ram", HeroName: "Wrecking Ball"},
	{ID: 12, Name: "Legendary", Label: "Legendary", Legend: true, Starter: 10},
}

// Box is one loot box a player owns, as saved in the profile.
type Box struct {
	ID   int    `json:"id"`
	Type int    `json:"type"`
	Name string `json:"name"`
}

// Box returns the box type with this id.
func BoxTypeByID(id int) (BoxType, bool) {
	for _, t := range BoxTypes {
		if t.ID == id {
			return t, true
		}
	}
	return BoxType{}, false
}

// BoxName is the official name of a box type, or "Type N" for one the catalog does not know.
func BoxName(boxType int) string {
	if t, ok := BoxTypeByID(boxType); ok {
		return t.Name
	}
	return fmt.Sprintf("Type %d", boxType)
}

// StarterBoxes returns a new profile's boxes, numbered from firstID, and the next free box id.
func StarterBoxes(firstID int) ([]Box, int) {
	boxes := []Box{}
	next := firstID
	for _, t := range BoxTypes {
		for range t.Starter {
			boxes = append(boxes, Box{ID: next, Type: t.ID, Name: t.Name})
			next++
		}
	}
	return boxes, next
}
