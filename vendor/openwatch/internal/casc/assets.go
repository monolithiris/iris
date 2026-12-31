// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"

	"openwatch/internal/game/guidname"
)

var errAssetMissing = errors.New("asset is absent")

func (in *Install) resourceGraph() (*resourceGraph, error) {
	raw, err := in.ReadFile(rootGraph)
	if err != nil {
		return nil, err
	}
	return parseResourceGraph(raw, rootGraph, in.Build)
}

func (in *Install) assetRecord(guid uint64, language string) (record, *Manifest, error) {
	shared, err := in.Manifest(RootManifest)
	if err != nil {
		return record{}, nil, err
	}
	name := textManifest(language)
	localized := in.manifest[name]
	if localized == nil && in.Files != nil {
		if _, _, present := in.Files.find(name); present {
			localized, err = in.Manifest(name)
			if err != nil {
				return record{}, nil, err
			}
		}
	}
	if localized != nil {
		if r, ok := localized.find(guid); ok {
			return r, localized, nil
		}
	}
	if r, ok := shared.find(guid); ok {
		return r, shared, nil
	}
	return record{}, nil, fmt.Errorf("%w: asset %016X in language %s: %w", ErrCasc, guid, language, errAssetMissing)
}

func (in *Install) bundleGUID(guid uint64, graph *resourceGraph) (uint64, bool) {
	if guid == guidname.DataLobbySettings || guid == guidname.MapCatalogSceneTemplate {
		return guidname.BundleSettings, true
	}
	section := graph.types.section(AssetType(guid))
	if section == nil {
		return 0, false
	}
	for _, b := range section.bundles {
		i := sort.Search(len(b.assets), func(i int) bool { return b.assets[i] >= guid })
		if i < len(b.assets) && b.assets[i] == guid {
			return b.guid, true
		}
	}
	return 0, false
}

func (in *Install) assetData(guid uint64, language string, graph *resourceGraph) ([]byte, error) {
	r, _, err := in.assetRecord(guid, language)
	if err != nil {
		return nil, err
	}
	if r.flags&bundled == 0 {
		return in.Read(r.ckey)
	}
	bg, ok := in.bundleGUID(guid, graph)
	if !ok {
		bg, err = in.findBundle(guid, language)
		if err != nil {
			return nil, err
		}
	}
	br, _, err := in.assetRecord(bg, language)
	if err != nil {
		return nil, err
	}
	raw, err := in.Read(br.ckey)
	if err != nil {
		return nil, err
	}
	b, err := in.readBundle(raw, language)
	if err != nil {
		return nil, err
	}
	content, ok := b.Get(guid)
	if !ok {
		return nil, failf("bundle %016X has no %016X", bg, guid)
	}
	if md5.Sum(content) != r.ckey {
		return nil, failf("bundled asset %016X checksum mismatch", guid)
	}
	return content, nil
}

func (in *Install) readBundle(raw []byte, language string) (*Bundle, error) {
	var lookupErr error
	b, err := parseBundle(raw, func(g uint64) int {
		r, _, err := in.assetRecord(g, language)
		if err != nil {
			lookupErr = err
			return -1
		}
		return int(r.size)
	})
	if lookupErr != nil {
		return nil, lookupErr
	}
	return b, err
}

func (in *Install) findBundle(guid uint64, language string) (uint64, error) {
	key := BundleAsset{guid, language}
	if g := in.bundleLookup[key]; g != 0 {
		return g, nil
	}
	if in.bundleLookup == nil {
		in.bundleLookup = map[BundleAsset]uint64{}
		in.readBundles = map[BundleAsset]bool{}
	}
	root, err := in.Manifest(RootManifest)
	if err != nil {
		return 0, err
	}
	text, err := in.Manifest(textManifest(language))
	if err != nil {
		return 0, err
	}
	for _, m := range []*Manifest{text, root} {
		for _, entry := range m.records {
			if AssetType(entry.guid) != 0x09C || entry.flags&bundled != 0 {
				continue
			}
			bundleKey := BundleAsset{entry.guid, language}
			if in.readBundles[bundleKey] {
				continue
			}
			in.readBundles[bundleKey] = true
			raw, err := in.Read(entry.ckey)
			if errors.Is(err, ErrNotLocal) || errors.Is(err, errKeyUnavailable) {
				continue
			}
			if err != nil {
				return 0, err
			}
			guids, err := bundleNames(raw)
			if err != nil {
				return 0, err
			}
			for _, g := range guids {
				in.bundleLookup[BundleAsset{g, language}] = entry.guid
			}
			if g := in.bundleLookup[key]; g != 0 {
				return g, nil
			}
		}
	}
	return 0, failf("no local bundle contains %016X", guid)
}

func bundleNames(raw []byte) ([]uint64, error) {
	if len(raw) < 5 {
		return nil, failf("bundle header is cut short")
	}
	n, width := int(binary.LittleEndian.Uint32(raw)), int(raw[4])
	if width < 1 || width > 8 || n > (len(raw)-5)/(8+width) {
		return nil, failf("invalid bundle directory")
	}
	guids := make([]uint64, n)
	for i := range guids {
		guids[i] = binary.LittleEndian.Uint64(raw[5+i*(8+width):])
	}
	return guids, nil
}

// AssetBytes reads a shared or localized asset, including indexed bundled strings.
func (in *Install) AssetBytes(guid uint64, language string) ([]byte, error) {
	g, err := in.sharedGraph()
	if err != nil {
		return nil, fmt.Errorf("reading resource graph: %w", err)
	}
	return in.assetData(guid, language, g)
}

// sharedGraph is the resource graph for reading assets, parsed once while the root names the same file: parsing it
// takes long. Callers only read it.
func (in *Install) sharedGraph() (*resourceGraph, error) {
	if in.Files == nil {
		return in.resourceGraph()
	}
	_, key, ok := in.Files.find(rootGraph)
	if !ok {
		return in.resourceGraph()
	}
	in.readGraph.Lock()
	defer in.readGraph.Unlock()
	if in.readGraph.graph != nil && in.readGraph.key == key {
		return in.readGraph.graph, nil
	}
	g, err := in.resourceGraph()
	if err != nil {
		return nil, err
	}
	in.readGraph.key, in.readGraph.graph = key, g
	return g, nil
}
