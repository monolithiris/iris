// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"fmt"
	"math/bits"

	"openwatch/internal/game/guidname"
)

// Context is where the client is when it receives a frame: in the front end (menus, lobby) or in a match.
type Context int

const (
	FrontEnd Context = iota
	Match
)

func (c Context) String() string {
	if c == Match {
		return "match"
	}
	return "front end"
}

// Package group identifiers as the wire GUID's top twelve bits.
const (
	groupHero = 0x02E // asset type 075
	groupMode = 0x023 // asset type 0C5
	groupUI   = 0x06E // asset type 077
)

// KeptUIPackages are the UI (077) packages retained during an active match context; front-end-only UI packages
// (such as queue card packages) are released upon entering a match.
var KeptUIPackages = []uint64{guidname.PackageUI29, guidname.PackageUICA, guidname.PackageUIE6, guidname.PackageUI79, guidname.PackageUI65, guidname.PackageUI17}

// Residency tracks whether an asset is loaded by a resident package in a given context:
// - UI (077) packages: only KeptUIPackages remain loaded during a match;
// - game mode (0C5) packages: only the active match mode remains loaded;
// - heroes (075): unpicked hero packages are reported via HeroOnly;
// - other asset types and unpackaged assets are not restricted.
type Residency struct {
	// Reach is per asset the packages that load it (casc.Install.PackageReach).
	Reach map[uint64][]uint64
	kept  map[uint64]bool
}

// NewResidency is the residency over the install's package reach.
func NewResidency(reach map[uint64][]uint64) *Residency {
	kept := map[uint64]bool{}
	for _, p := range KeptUIPackages {
		kept[key(p)] = true
	}
	return &Residency{Reach: reach, kept: kept}
}

// State is what a client holds so far: its context, the match's mode sent and the heroes picked (component 75 field 0).
type State struct {
	Context Context
	Mode    uint64
	Heroes  map[uint64]bool
}

func group(guid uint64) uint64 { return guid >> 52 } // the wire's top twelve bits (catalog.IsType)

// key is a GUID without bits 32..47: a package's GUID carries a flag there (0C5:16's package is 0x0230010000000016) that
// the asset it is named after lacks.
func key(guid uint64) uint64 { return guid &^ 0xFFFF00000000 }

func (r *Residency) held(s State, pkg uint64) bool {
	if s.Context != Match {
		return true
	}
	switch group(pkg) {
	case groupUI:
		return r.kept[key(pkg)]
	case groupMode:
		return s.Mode == 0 || key(pkg) == key(s.Mode)
	}
	return true
}

// Resident reports whether the client holds the asset in the state: refused only when packages load it and none of them
// is held.
func (r *Residency) Resident(s State, guid uint64) (bool, string) {
	pkgs := r.Reach[guid]
	if len(pkgs) == 0 {
		return true, ""
	}
	for _, p := range pkgs {
		if r.held(s, p) {
			return true, ""
		}
	}
	return false, fmt.Sprintf("only package(s) %s load it and the client does not hold them in a %s", names(pkgs), s.Context)
}

// HeroOnly reports an asset that only hero packages of heroes nobody picked yet load (empty when held otherwise).
func (r *Residency) HeroOnly(s State, guid uint64) string {
	pkgs := r.Reach[guid]
	if len(pkgs) == 0 || s.Context != Match {
		return ""
	}
	for _, p := range pkgs {
		// a hero's own GUID (rosters, var 066E) is held: the stock live hero select shows every hero from it
		if group(p) != groupHero || s.Heroes[key(p)] || key(p) == key(guid) {
			return ""
		}
	}
	return fmt.Sprintf("only hero package(s) %s load it, none picked so far", names(pkgs))
}

func names(pkgs []uint64) string {
	out := ""
	for i, p := range pkgs {
		if i == 4 {
			return out + fmt.Sprintf(" +%d", len(pkgs)-4)
		}
		if i > 0 {
			out += " "
		}
		out += fmt.Sprintf("%03X:%X", uint16(bits.Reverse16(uint16(p>>48&0xFFF))>>4)+1, p&0xFFFFFFFFFFFF)
	}
	return out
}
