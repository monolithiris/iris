// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"crypto/md5"
	"errors"
	"fmt"
)

// ManifestRecord identifies one content variant, including assets stored in bundles.
type ManifestRecord struct {
	GUID       uint64
	Size       uint32
	Flags      uint8
	ContentKey [16]byte
}

// Records returns one asset type's metadata in GUID order. A GUID in another
// manifest can name different content; callers select the manifest before reading.
func (m *Manifest) Records(typ uint16) []ManifestRecord {
	var out []ManifestRecord
	for _, r := range m.records {
		if AssetType(r.guid) == typ {
			out = append(out, ManifestRecord{r.guid, r.size, r.flags, r.ckey})
		}
	}
	return out
}

// ManifestAssetBytes reads the exact content variant in m, including bundled
// assets. It does not substitute another region or a localized manifest.
// Like AssetBytes, callers serialize access to an Install's bundle caches.
func (in *Install) ManifestAssetBytes(m *Manifest, guid uint64) ([]byte, error) {
	if m == nil {
		return nil, failf("asset %016X has no selected manifest", guid)
	}
	r, ok := m.find(guid)
	if !ok {
		return nil, failf("%s has no %016X", m.name, guid)
	}
	if r.flags&bundled == 0 {
		raw, err := in.Read(r.ckey)
		if err != nil {
			return nil, fmt.Errorf("reading %016X from %s: %w", guid, m.name, err)
		}
		return checkedManifestAsset(m, r, raw)
	}
	bg, err := in.manifestBundle(m, guid)
	if err != nil {
		return nil, err
	}
	b, err := in.Bundle(m, bg)
	if err != nil {
		return nil, fmt.Errorf("reading bundle %016X for %016X from %s: %w", bg, guid, m.name, err)
	}
	raw, ok := b.Get(guid)
	if !ok {
		return nil, failf("bundle %016X from %s has no %016X", bg, m.name, guid)
	}
	return checkedManifestAsset(m, r, raw)
}

func checkedManifestAsset(m *Manifest, r record, raw []byte) ([]byte, error) {
	if uint64(len(raw)) != uint64(r.size) || md5.Sum(raw) != r.ckey {
		return nil, failf("asset %016X from %s differs from its size or content key", r.guid, m.name)
	}
	return raw, nil
}

func (in *Install) manifestBundle(m *Manifest, guid uint64) (uint64, error) {
	// The prefix keeps exact-manifest observations separate from language fallback.
	label := "manifest:" + m.name
	key := BundleAsset{guid, label}
	if bg := in.bundleLookup[key]; bg != 0 {
		return bg, nil
	}
	if in.bundleLookup == nil {
		in.bundleLookup = map[BundleAsset]uint64{}
	}
	if in.readBundles == nil {
		in.readBundles = map[BundleAsset]bool{}
	}
	var unavailable error
	missing := 0
	for _, r := range m.records {
		if AssetType(r.guid) != 0x09C || r.flags&bundled != 0 {
			continue
		}
		bundleKey := BundleAsset{r.guid, label}
		if in.readBundles[bundleKey] {
			continue
		}
		raw, err := in.Read(r.ckey)
		if errors.Is(err, ErrNotLocal) || errors.Is(err, errKeyUnavailable) {
			missing++
			if unavailable == nil {
				unavailable = fmt.Errorf("bundle %016X: %w", r.guid, err)
			}
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("reading bundle %016X from %s: %w", r.guid, m.name, err)
		}
		guids, err := bundleNames(raw)
		if err != nil {
			return 0, fmt.Errorf("reading bundle %016X from %s: %w", r.guid, m.name, err)
		}
		in.readBundles[bundleKey] = true
		for _, g := range guids {
			in.bundleLookup[BundleAsset{g, label}] = r.guid
		}
		if bg := in.bundleLookup[key]; bg != 0 {
			return bg, nil
		}
	}
	if unavailable != nil {
		return 0, fmt.Errorf("locating %016X in %s: %d bundles unavailable; first failure: %w", guid, m.name, missing, unavailable)
	}
	return 0, failf("no bundle in %s contains %016X", m.name, guid)
}
