// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamedata

import (
	"fmt"
	"slices"
	"sync"

	"openwatch/internal/casc"
)

// language is the locale whose text and speech manifests the data is read with, beside the root manifest.
const language = "enUS"

// manifests are the content manifests the data is read from, in the order an asset is looked for: the locale's text
// and speech manifests, then the root manifest. The voice sets (07A) are only in the speech manifest, which
// Install.AssetBytes does not read.
var manifests = []string{
	"Win_SPWin_RDEV_L" + language + "_text_EExt.cmf",
	"Win_SPWin_RDEV_L" + language + "_speech_EExt.cmf",
	casc.RootManifest,
}

// bundleType is the asset type of a bundle: a file that holds many assets (09C).
const bundleType = 0x09C

// keptBundles is how many decoded bundles a Source keeps: the assets of one bundle are usually read together.
const keptBundles = 8

// Source is the install as graphmap reads it (graphmap.Source), over internal/casc. It reads an asset by its GUID, lists the GUIDs of
// a type over all the manifests, loose or in a bundle, and gives a loose asset's content key, by which the collision library reads
// a map object's model. Which bundle holds an asset is worked out once, when the Source is opened, so a read never searches the
// bundles; a loose asset is looked up in the manifests. The install's caches have no lock of their own: every read of it is under
// mu, and so many goroutines can share a Source.
type Source struct {
	mu        sync.Mutex
	in        *casc.Install
	manifests []*casc.Manifest
	bundled   map[uint64]place        // the assets bundles hold, by GUID: the first manifest's bundle that holds one
	bundles   map[uint64]*casc.Bundle // decoded bundles kept for their next read, at most keptBundles
	text      map[string]*Source
	// Unread counts the bundles that did not read, for want of a block's key in the install's keyring. Their assets are in no list,
	// and to read one is an error.
	Unread int
}

// place is where a bundled asset sits: the manifest and the bundle.
type place struct {
	m      *casc.Manifest
	bundle uint64
}

// OpenSource opens the install at root, the folder with .build.info and data\casc, and indexes the assets of its manifests.
func OpenSource(root string) (*Source, error) {
	in, err := casc.OpenInstall(root)
	if err != nil {
		return nil, err
	}
	s := &Source{in: in, bundled: map[uint64]place{}, bundles: map[uint64]*casc.Bundle{}}
	for _, name := range manifests {
		if err := s.addManifest(name); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Source) addManifest(name string) error {
	m, err := s.in.Manifest(name)
	if err != nil {
		return fmt.Errorf("gamedata: manifest %s: %w", name, err)
	}
	s.manifests = append(s.manifests, m)
	for _, b := range m.Assets(bundleType) {
		bundle, err := s.in.Bundle(m, b)
		if err != nil {
			s.Unread++
			continue
		}
		for _, g := range bundle.GUIDs() {
			if _, seen := s.bundled[g]; !seen {
				s.bundled[g] = place{m: m, bundle: b}
			}
		}
	}
	return nil
}

// OpenLocalized reads a string from the exact locale's text manifest.
func (s *Source) OpenLocalized(guid uint64, locale string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	source := s.text[locale]
	if source == nil {
		source = &Source{in: s.in, bundled: map[uint64]place{}, bundles: map[uint64]*casc.Bundle{}}
		if err := source.addManifest("Win_SPWin_RDEV_L" + locale + "_text_EExt.cmf"); err != nil {
			return nil, err
		}
		if s.text == nil {
			s.text = map[string]*Source{}
		}
		s.text[locale] = source
	}
	return source.Open(guid)
}

// Install is the install the Source reads.
func (s *Source) Install() *casc.Install { return s.in }

// Has says whether a manifest gives the asset, loose or in a bundle.
func (s *Source) Has(guid uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.bundled[guid]; ok {
		return true
	}
	for _, m := range s.manifests {
		if _, ok := m.ContentKey(guid); ok {
			return true
		}
	}
	return false
}

// Open is the content of an asset, loose or in a bundle.
func (s *Source) Open(guid uint64) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.bundled[guid]
	if !ok {
		for _, m := range s.manifests {
			if content, err := s.in.Asset(m, guid); err == nil {
				return content, nil
			}
		}
		return nil, fmt.Errorf("gamedata: no manifest gives %016X", guid)
	}
	b := s.bundles[p.bundle]
	if b == nil {
		var err error
		if b, err = s.in.Bundle(p.m, p.bundle); err != nil {
			return nil, err
		}
		if len(s.bundles) >= keptBundles {
			clear(s.bundles)
		}
		s.bundles[p.bundle] = b
	}
	content, ok := b.Get(guid)
	if !ok {
		return nil, fmt.Errorf("gamedata: bundle %016X does not hold %016X", p.bundle, guid)
	}
	return content, nil
}

// CKey is the content key of an asset the install stores as a file of its own, which Install.Read takes; false for one in a
// bundle or in no manifest.
func (s *Source) CKey(guid uint64) ([16]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.bundled[guid]; ok {
		return [16]byte{}, false
	}
	for _, m := range s.manifests {
		if key, ok := m.ContentKey(guid); ok {
			return key, true
		}
	}
	return [16]byte{}, false
}

// All lists, in order, every GUID the manifests give, loose or in a bundle (a whole-install scan, as a reference index).
func (s *Source) All() []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []uint64
	for g := range s.bundled {
		out = append(out, g)
	}
	for _, m := range s.manifests {
		out = append(out, m.All()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// OfType lists, in order, the GUIDs whose stored type (bits 48 to 59 as the GUID holds them) is typ.
func (s *Source) OfType(typ uint64) []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []uint64
	for g := range s.bundled {
		if g>>48&0xFFF == typ {
			out = append(out, g)
		}
	}
	for _, m := range s.manifests {
		out = append(out, m.Assets(casc.AssetType(typ<<48))...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
