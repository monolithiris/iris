// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
)

// Install is a game install's active build, opened for reading its assets: the build config, the encoding table,
// the root and the manifests it names.
type Install struct {
	Root         string
	Build        uint32
	Storage      *Storage
	Info         *buildInfo
	Config       []byte
	Encoding     *encodingTable
	Files        *rootFile
	manifest     map[string]*Manifest
	bundleLookup map[BundleAsset]uint64
	locations    map[[keySize]byte]place
	readBundles  map[BundleAsset]bool
	readGraph    struct {
		sync.Mutex
		key   [16]byte
		graph *resourceGraph
	}
}

// OpenInstall opens the active build of the install in folder root.
func OpenInstall(root string) (*Install, error) { return OpenBuild(root, "") }

// OpenBuild opens the build of the install in folder root whose config has this key (32 hex digits), whichever build is
// active; "" is the active one. The original build stays readable after a patch: a patch adds a config, archives and newer
// indexes of its own and changes .build.info last, so the original config still names an encoding table whose files are all
// in the newest indexes. The other columns of .build.info, such as the keyring and the version, belong to the install, not to
// a build, and are taken as they are.
func OpenBuild(root, buildKey string) (*Install, error) {
	storage, err := Open(root)
	if err != nil {
		return nil, err
	}
	info, err := readBuildInfo(root)
	if err != nil {
		return nil, err
	}
	if buildKey != "" {
		if _, err := storage.configPath(buildKey); err != nil {
			return nil, err
		}
		// Only in memory: the file on disk keeps its active build.
		info.lines = strings.Split(string(info.withBuildKey(strings.ToLower(buildKey))), "\n")
	}
	build, err := info.build()
	if err != nil {
		return nil, err
	}
	config, err := storage.readConfig(info.activeBuildKey())
	if err != nil {
		return nil, err
	}
	if storage.keys, err = installKeys(storage, info); err != nil {
		return nil, err
	}
	holdKeys(storage.keys)
	in := &Install{Root: root, Build: build, Storage: storage, Info: info, Config: config, manifest: map[string]*Manifest{}}
	keys := parseConfig(config)
	if len(keys["encoding"]) != 2 || len(keys["root"]) != 1 {
		return nil, failf("the build config names no encoding table or root")
	}
	ckey, err := hexKey(keys["encoding"][0])
	if err != nil {
		return nil, err
	}
	ekey, err := hexKey(keys["encoding"][1])
	if err != nil {
		return nil, err
	}
	raw, err := storage.Read(ekey[:], ckey[:])
	if err != nil {
		return nil, err
	}
	if in.Encoding, err = parseEncoding(raw); err != nil {
		return nil, err
	}
	in.locations = map[[keySize]byte]place{}
	for bucket := range 16 {
		path, err := storage.index(bucket)
		if err != nil {
			return nil, err
		}
		index, err := readIndexFile(path)
		if err != nil {
			return nil, err
		}
		for _, entry := range index.entries {
			in.locations[[keySize]byte(entry[:keySize])] = entryPlace(entry)
		}
	}
	rootKey, err := hexKey(keys["root"][0])
	if err != nil {
		return nil, err
	}
	if raw, err = in.Read(rootKey); err != nil {
		return nil, err
	}
	in.Files = parseRoot(raw)
	return in, nil
}

func hexKey(text string) ([16]byte, error) {
	b, err := hex.DecodeString(text)
	if err != nil || len(b) != 16 {
		return [16]byte{}, failf("invalid content or encoding key %q", text)
	}
	return [16]byte(b), nil
}

// Read is the file with this content key.
func (in *Install) Read(ckey [16]byte) ([]byte, error) {
	entry, ok := in.Encoding.lookup(ckey)
	if !ok {
		return nil, failf("%x is not in the encoding table", ckey)
	}
	location, ok := in.locations[[keySize]byte(entry.ekey[:keySize])]
	if !ok {
		return nil, fmt.Errorf("%w: %w", ErrCasc, ErrNotLocal)
	}
	return in.Storage.readLocated(location, entry.ekey[:], ckey[:])
}

// ReadEncoded is the file with this encoding key, for key tables that name files so (the maps' collision). It looks the key
// up in what the open read of the indexes, where Storage.Read reads a bucket's index again for every file.
func (in *Install) ReadEncoded(ekey []byte) ([]byte, error) {
	if len(ekey) < keySize {
		return nil, failf("an encoding key of %d bytes, shorter than the index's %d", len(ekey), keySize)
	}
	location, ok := in.locations[[keySize]byte(ekey[:keySize])]
	if !ok {
		return nil, fmt.Errorf("%w: key %x: %w", ErrCasc, ekey, ErrNotLocal)
	}
	return in.Storage.readLocated(location, ekey, nil)
}

// ReadFile is a file the root names.
func (in *Install) ReadFile(name string) ([]byte, error) {
	_, ckey, ok := in.Files.find(name)
	if !ok {
		return nil, failf("the root names no %s", name)
	}
	return in.Read(ckey)
}

// Manifest is a content manifest the root names, read once.
func (in *Install) Manifest(name string) (*Manifest, error) {
	if m := in.manifest[name]; m != nil {
		return m, nil
	}
	raw, err := in.ReadFile(name)
	if err != nil {
		return nil, err
	}
	m, err := parseManifest(raw, name, in.Build)
	if err != nil {
		return nil, err
	}
	in.manifest[name] = m
	return m, nil
}

// Asset is a loose asset of a manifest.
func (in *Install) Asset(m *Manifest, guid uint64) ([]byte, error) {
	r, ok := m.find(guid)
	if !ok {
		return nil, failf("%s has no %016X", m.name, guid)
	}
	if r.flags&bundled != 0 {
		return nil, failf("%016X lives in a bundle", guid)
	}
	return in.Read(r.ckey)
}

// Bundle is a bundle of a manifest, its assets' sizes taken from that manifest.
func (in *Install) Bundle(m *Manifest, guid uint64) (*Bundle, error) {
	raw, err := in.Asset(m, guid)
	if err != nil {
		return nil, err
	}
	return parseBundle(raw, func(g uint64) int {
		r, _ := m.find(g)
		return int(r.size)
	})
}

// ReadRootManifestRaw reads the raw encrypted bytes of RootManifest from the local install at root
// without decrypting it. Used strictly during local client profile preparation to verify a candidate
// 512-byte manifest table against the user's own installation.
func ReadRootManifestRaw(root string) ([]byte, error) {
	in, err := OpenInstall(root)
	if err != nil {
		return nil, err
	}
	return in.ReadFile(RootManifest)
}
